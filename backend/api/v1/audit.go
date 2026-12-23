package v1

import (
	"context"
	"log/slog"
	"reflect"
	"time"

	"connectrpc.com/connect"
	pkgerrors "github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/Ranxy/metaxisdata/backend/common"
	clog "github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/audit"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

type AuditInterceptor struct {
	store *store.Store
	// trustedProxies are the peer IPs/CIDRs whose forwarding headers may be
	// believed. Empty means the connection address is the client address.
	trustedProxies []string
}

func NewAuditInterceptor(store *store.Store, trustedProxies []string) *AuditInterceptor {
	return &AuditInterceptor{store: store, trustedProxies: trustedProxies}
}

func (in *AuditInterceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		authCtx, ok := common.GetAuthContextFromContext(ctx)
		if !ok || !authCtx.Audit {
			return next(ctx, req)
		}

		requestMessage, ok := req.Any().(proto.Message)
		if !ok {
			return next(ctx, req)
		}
		if shouldSkipAudit(requestMessage) {
			return next(ctx, req)
		}

		startTime := time.Now()
		// A handler can record audit-only detail (the row a delete removed) that
		// the request and response messages cannot carry.
		ctx = audit.WithDetailRecorder(ctx)
		resp, err := next(ctx, req)
		if auditErr := in.createAuditLog(ctx, req, resp, err, startTime); auditErr != nil {
			slog.Error("failed to persist audit log", "method", req.Spec().Procedure, clog.WithError(auditErr))
		}
		return resp, err
	}
}

func (*AuditInterceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return func(ctx context.Context, spec connect.Spec) connect.StreamingClientConn {
		return next(ctx, spec)
	}
}

func (in *AuditInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		authCtx, ok := common.GetAuthContextFromContext(ctx)
		if !ok || !authCtx.Audit {
			return next(ctx, conn)
		}

		startTime := time.Now()
		// The request arrives through the wrapped connection, and the handler
		// reports its outcome through the context, so the row written below can
		// carry what a unary row carries. The parent stays the resolved
		// workspace: a request's own parent may be "workspaces/-", which the
		// audit search would then fail to scope.
		recorder := audit.NewStreamRecorder()
		streamCtx := audit.WithStreamRecorder(ctx, recorder)
		streamCtx = audit.WithDetailRecorder(streamCtx)
		err := next(streamCtx, &recordingStreamingHandlerConn{StreamingHandlerConn: conn, recorder: recorder})
		auditCtx, cancel := audit.Context(ctx)
		defer cancel()
		workspaceID, workspaceErr := in.store.GetWorkspaceID(auditCtx)
		if workspaceErr == nil {
			requestStruct, requestMap := audit.MarshalAuditMessage(recorder.Request())
			requestStruct = audit.AttachDetail(streamCtx, requestStruct)
			responseStruct, responseMap := audit.MarshalAuditResult(recorder.Result())
			auditLog := &storepb.AuditLog{
				Parent:          common.FormatWorkspace(workspaceID),
				Method:          conn.Spec().Procedure,
				Resource:        audit.ResolveResource(requestMap, responseMap),
				User:            audit.ResolveActor(ctx, requestMap, responseMap),
				Severity:        audit.MapSeverity(err),
				Request:         requestStruct,
				Response:        responseStruct,
				Status:          audit.BuildAuditStatus(err),
				LatencyMs:       time.Since(startTime).Milliseconds(),
				RequestMetadata: streamingRequestMetadata(conn, in.trustedProxies),
			}
			if auditLog.Resource == "" {
				auditLog.Resource = auditLog.User
			}
			if _, createErr := in.store.CreateAuditLog(auditCtx, auditLog); createErr != nil {
				slog.Error("failed to persist stream audit log", "method", conn.Spec().Procedure, clog.WithError(createErr))
			}
		}
		return err
	}
}

// recordingStreamingHandlerConn captures the request message an audited stream
// receives. connect receives a server-streaming request through the handler
// connection before the service method runs, so wrapping Receive is the one
// place that sees what was asked for without changing every handler.
type recordingStreamingHandlerConn struct {
	connect.StreamingHandlerConn
	recorder *audit.StreamRecorder
}

func (c *recordingStreamingHandlerConn) Receive(message any) error {
	if err := c.StreamingHandlerConn.Receive(message); err != nil {
		return err
	}
	c.recorder.RecordRequest(message)
	return nil
}

// streamingRequestMetadata is the request metadata of a streaming call. It is a
// function of its own so a test can pin the peer address: this branch used to
// pass "" and the column address then stayed empty on every audited stream, which
// would have given a future streaming method rows with no origin at all.
func streamingRequestMetadata(conn connect.StreamingHandlerConn, trustedProxies []string) *storepb.AuditRequestMetadata {
	return audit.BuildRequestMetadata(conn.RequestHeader(), conn.Peer().Addr, trustedProxies)
}

func (in *AuditInterceptor) createAuditLog(ctx context.Context, req connect.AnyRequest, resp connect.AnyResponse, err error, startTime time.Time) error {
	auditCtx, cancel := audit.Context(ctx)
	defer cancel()

	workspaceID, workspaceErr := in.store.GetWorkspaceID(auditCtx)
	if workspaceErr != nil {
		return pkgerrors.Wrap(workspaceErr, "failed to get workspace id for audit log")
	}

	requestMessage, ok := req.Any().(proto.Message)
	if !ok {
		return pkgerrors.New("failed to cast request to proto.Message")
	}
	requestStruct, requestMap := audit.MarshalAuditMessage(redactAuditRequest(requestMessage))
	requestStruct = audit.AttachDetail(ctx, requestStruct)

	var responseMessage proto.Message
	if !isNilConnectValue(resp) {
		responseMessage, ok = resp.Any().(proto.Message)
		if !ok {
			responseMessage = nil
		}
	}
	responseStruct, responseMap := audit.MarshalAuditMessage(redactAuditResponse(responseMessage))

	auditLog := &storepb.AuditLog{
		Parent:          audit.ResolveParent(common.FormatWorkspace(workspaceID), requestMap, responseMap),
		Method:          req.Spec().Procedure,
		Resource:        audit.ResolveResource(requestMap, responseMap),
		User:            audit.ResolveActor(ctx, requestMap, responseMap),
		Severity:        audit.MapSeverity(err),
		Request:         requestStruct,
		Response:        responseStruct,
		Status:          audit.BuildAuditStatus(err),
		LatencyMs:       time.Since(startTime).Milliseconds(),
		RequestMetadata: audit.BuildRequestMetadata(req.Header(), req.Peer().Addr, in.trustedProxies),
	}

	if auditLog.Resource == "" {
		auditLog.Resource = auditLog.User
	}

	_, createErr := in.store.CreateAuditLog(auditCtx, auditLog)
	return createErr
}

// redactAuditResponse strips product prose from the response copy the ledger
// stores. The request-side field redaction cannot see these: a conversation reply
// is named message_body in the request but content in the response. The
// work-session list branch is defence in depth for a future audited caller; the
// product reads are deliberately un-audited. The handler still returns the
// original, unmodified response.
func redactAuditResponse(message proto.Message) proto.Message {
	switch response := message.(type) {
	case *v1pb.CompleteOAuthResponse:
		cloned, ok := proto.Clone(response).(*v1pb.CompleteOAuthResponse)
		if !ok {
			return message
		}
		// The test outcome reports the raw provider identity (Feishu union_id /
		// open_id, generic subject) which must not enter the permanent ledger. The
		// login outcome keeps the user's product identity but drops its email and
		// phone, and the account choice's token is redacted generically as a "token"
		// field; its provider email claim is cleared, as is the raw identity data in
		// the test outcome.
		if test := cloned.GetTest(); test != nil {
			test.UserInfo = nil
		}
		if login := cloned.GetLogin(); login != nil {
			stripAuditUserContact(login.User)
			if login.GetAccountChoice() != nil {
				login.GetAccountChoice().Email = ""
			}
		}
		return cloned
	case *v1pb.CreateAccountFromOAuthResponse:
		cloned, ok := proto.Clone(response).(*v1pb.CreateAccountFromOAuthResponse)
		if !ok {
			return message
		}
		stripAuditUserContact(cloned.User)
		return cloned
	case *v1pb.QualityAgentSessionMessage:
		cloned, ok := proto.Clone(response).(*v1pb.QualityAgentSessionMessage)
		if !ok {
			return message
		}
		cloned.Content = ""
		cloned.Reasoning = ""
		cloned.ToolCalls = nil
		return cloned
	case *v1pb.QualityAgentSession:
		cloned, ok := proto.Clone(response).(*v1pb.QualityAgentSession)
		if !ok {
			return message
		}
		cloned.BlockedReason = ""
		return cloned
	case *v1pb.ListQualityAgentSessionMessagesResponse:
		cloned, ok := proto.Clone(response).(*v1pb.ListQualityAgentSessionMessagesResponse)
		if !ok {
			return message
		}
		for _, item := range cloned.QualityAgentSessionMessages {
			item.Content = ""
			item.Reasoning = ""
			item.ToolCalls = nil
		}
		return cloned
	default:
		return message
	}
}

// stripAuditUserContact drops the contact fields of a user embedded in an
// OAuth audit response: the permanent ledger records who acted, not the
// provider email claim or phone number.
func stripAuditUserContact(user *v1pb.User) {
	if user == nil {
		return
	}
	user.Email = ""
	user.Phone = ""
}

// redactAuditRequest strips request fields the generic field-name redactor
// cannot see. The OAuth state is a server-issued single-use flow handle, and the
// design keeps state out of the permanent ledger; the authorization code is
// already redacted generically because the field is named code. The handler still
// receives the original, unmodified request.
func redactAuditRequest(message proto.Message) proto.Message {
	switch request := message.(type) {
	case *v1pb.CompleteOAuthRequest:
		cloned, ok := proto.Clone(request).(*v1pb.CompleteOAuthRequest)
		if !ok {
			return message
		}
		cloned.State = ""
		return cloned
	default:
		return message
	}
}

func shouldSkipAudit(message proto.Message) bool {
	if message == nil {
		return false
	}
	field := message.ProtoReflect().Descriptor().Fields().ByName(protoreflect.Name("validate_only"))
	if field == nil {
		return false
	}
	return message.ProtoReflect().Get(field).Bool()
}

func isNilConnectValue(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
