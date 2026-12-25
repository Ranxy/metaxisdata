package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"

	"connectrpc.com/connect"
	"connectrpc.com/grpcreflect"
	grpcruntime "github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/api/auth"
	"github.com/Ranxy/metaxisdata/backend/api/oauth"
	apiv1 "github.com/Ranxy/metaxisdata/backend/api/v1"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/common/stacktrace"
	"github.com/Ranxy/metaxisdata/backend/component/audit"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentrunner"
	"github.com/Ranxy/metaxisdata/backend/component/dbfactory"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	"github.com/Ranxy/metaxisdata/backend/component/iam"
	"github.com/Ranxy/metaxisdata/backend/component/linkpreview"
	llmcomp "github.com/Ranxy/metaxisdata/backend/component/llm"
	"github.com/Ranxy/metaxisdata/backend/component/notification"
	reportcomponent "github.com/Ranxy/metaxisdata/backend/component/report"
	"github.com/Ranxy/metaxisdata/backend/component/state"
	"github.com/Ranxy/metaxisdata/backend/component/tools/quality"
	"github.com/Ranxy/metaxisdata/backend/config"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/mcp"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/runner/qualityrunner"
	"github.com/Ranxy/metaxisdata/backend/runner/schemasync"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// maxConnectRequestBytes caps what one ConnectRPC request may carry. Echo's
// transport-level body limit (100M) stays as a backstop, but every audited
// call is serialized into a ledger that is never pruned, so each handler needs a
// bound of its own — the general limit was far too generous to be one.
const maxConnectRequestBytes = 4 << 20

// maxDataQualityRequestBytes caps what a DataQualityService request may carry.
// A rule config is bounded (at most 200 accepted values, at most 8 KiB of custom
// SQL) and the service returns results rather than accepting them, so a quarter
// of the general limit is still generous.
const maxDataQualityRequestBytes = 1 << 20

// maxAuthServiceRequestBytes caps what an AuthService request may carry. The
// service holds credentials and the short device login fields, and two of its
// endpoints are anonymous, so the general request limit is still far too
// generous here.
const maxAuthServiceRequestBytes = 64 << 10

// maxUserServiceRequestBytes caps what a UserService request may carry. It is
// generous for the single-user RPCs (an address, a display name, a password) and
// still bounds the anonymous, audited CreateUser together with BatchGetUsers,
// the one call the audit-log CSV export feeds a whole ledger's worth of names.
const maxUserServiceRequestBytes = 64 << 10

// mcpEndpointTimeout bounds one MCP request. A tool call queries the registry, so
// it gets more room than an OAuth protocol endpoint, but not an unbounded wait:
// the route sits outside the Connect interceptor chain.
const mcpEndpointTimeout = 60 * time.Second

func configureGrpcRouters(
	ctx context.Context,
	e *echo.Echo,
	stores *store.Store,
	profile *config.Profile,
	stateCfg *state.State,
	secret string,
	dbFactory *dbfactory.DBFactory,
	schemaSync *schemasync.Syncer,
	qualityRunner *qualityrunner.Runner,
	llmRegistry *llmcomp.Registry,
	suggester *dataquality.Suggester,
	llmQuota *dataquality.LLMQuota,
	lineageAnalyzer *lineage.Analyzer,
	notifier *notification.Service,
	sessionEngine *agentrunner.Engine,
	m *metrics.Metrics,
	fileStore *filestore.Registry,
	onLinkPreviewServices func(*apiv1.ReportService, *iam.Manager, *linkpreview.StatusBoard),
	onDataQualityService func(*apiv1.DataQualityService),
) error {
	// Note: the gateway response modifier takes the token duration on server startup. If the value is changed,
	// the user has to restart the server to take the latest value.
	gatewayModifier := auth.GatewayResponseModifier{}
	mux := grpcruntime.NewServeMux(
		grpcruntime.WithMarshalerOption(grpcruntime.MIMEWildcard, &grpcruntime.JSONPb{
			MarshalOptions: protojson.MarshalOptions{},
			//nolint:forbidigo
			UnmarshalOptions: protojson.UnmarshalOptions{},
		}),
		grpcruntime.WithForwardResponseOption(gatewayModifier.Modify),
		grpcruntime.WithRoutingErrorHandler(func(ctx context.Context, sm *grpcruntime.ServeMux, m grpcruntime.Marshaler, w http.ResponseWriter, r *http.Request, httpStatus int) {
			err := &grpcruntime.HTTPStatusError{
				HTTPStatus: httpStatus,
				Err:        connect.NewError(connect.CodeNotFound, errors.Errorf("gateway routing error %d: request method %v, URI %v", httpStatus, r.Method, r.RequestURI)),
			}
			grpcruntime.DefaultHTTPErrorHandler(ctx, sm, m, w, r, err)
		}),
	)

	iamManager := iam.NewManager(stores)
	scopedAuthorizer := iam.NewScopedAuthorizer(iamManager, stores)
	userService := apiv1.NewUserService(stores, iamManager, scopedAuthorizer, profile)
	authService := apiv1.NewAuthService(stores, secret, profile, stateCfg)
	auditLogService := apiv1.NewAuditLogService(stores)
	notificationService := apiv1.NewNotificationService(stores, notifier)
	instanceService := apiv1.NewInstanceService(stores, dbFactory, schemaSync, stateCfg)
	databaseService := apiv1.NewDatabaseService(stores, schemaSync)
	lineageService := apiv1.NewLineageService(stores, lineageAnalyzer)
	openLineageService := apiv1.NewOpenLineageService(stores)
	applicationService := apiv1.NewApplicationService(stores)
	// Manual executions are planned by the API and queued to the quality runner;
	// when it is absent they are still planned PENDING rather than dropped.
	dataQualityService := apiv1.NewDataQualityService(stores, dbFactory, qualityRunner, suggester, llmQuota, stateCfg, m, iamManager, notifier)
	dataQualityService.SetFileStore(fileStore)
	dataQualityService.SetAuthorizer(scopedAuthorizer)
	// The agent's lead session transcript is a developer read; it is served only
	// while the process runtime debug switch is on.
	dataQualityService.SetRuntimeDebug(&profile.RuntimeDebug)
	if onDataQualityService != nil {
		onDataQualityService(dataQualityService)
	}
	agentChannelService := apiv1.NewAgentChannelService(stores, iamManager)
	agentChannelService.SetMetrics(m)
	agentChannelService.SetTesterFactory(apiv1.NewChannelTester)
	qualityAgentImService := apiv1.NewQualityAgentImService(stores, iamManager)
	qualityAgentImService.SetMetrics(m)
	if sessionEngine != nil {
		sessionEngine.SetAdoption(dataQualityService.AdoptQualitySuggestions)
		sessionEngine.SetOwnerAdoption(dataQualityService.AdoptQualitySuggestionsForOwner)
		sessionEngine.SetEvidence(dataQualityService)
		sessionEngine.SetRun(func(ctx context.Context, agentPrincipalID int32, caseResourceID string) (quality.RunOutcome, error) {
			result, err := dataQualityService.RunAgentCheck(ctx, agentPrincipalID, caseResourceID)
			if err != nil {
				return quality.RunOutcome{}, err
			}
			return quality.RunOutcome{CheckNumber: result.CheckNumber, ExecutionNumber: result.ExecutionNumber, State: result.State}, nil
		})
		sessionEngine.SetRevise(func(ctx context.Context, agentPrincipalID int32, caseResourceID, field, value string) (quality.RevisionOutcome, error) {
			result, err := dataQualityService.ReviseAgentField(ctx, agentPrincipalID, caseResourceID, field, value)
			if err != nil {
				return quality.RevisionOutcome{}, err
			}
			return quality.RevisionOutcome{
				CheckNumber:     result.CheckNumber,
				Field:           result.Field,
				From:            result.From,
				To:              result.To,
				Revision:        result.Revision,
				ExecutionNumber: result.ExecutionNumber,
				State:           result.State,
			}, nil
		})
		sessionEngine.SetEscalate(func(ctx context.Context, agentPrincipalID int32, caseResourceID, reason string) (quality.EscalationOutcome, error) {
			result, err := dataQualityService.EscalateAgentCase(ctx, agentPrincipalID, caseResourceID, reason)
			if err != nil {
				return quality.EscalationOutcome{}, err
			}
			return quality.EscalationOutcome{CheckNumber: result.CheckNumber, State: result.State, Reason: result.Reason}, nil
		})
		sessionEngine.SetFlag(func(ctx context.Context, agentPrincipalID int32, draftResourceID, concern string) (quality.FlagOutcome, error) {
			result, err := dataQualityService.FlagAgentProposal(ctx, agentPrincipalID, draftResourceID, concern)
			if err != nil {
				return quality.FlagOutcome{}, err
			}
			return quality.FlagOutcome{DraftNumber: result.DraftNumber, Concern: result.Concern, State: result.State}, nil
		})
		sessionEngine.SetWithdraw(func(ctx context.Context, agentPrincipalID int32, draftResourceID, reason string) (quality.WithdrawOutcome, error) {
			result, err := dataQualityService.WithdrawAgentDraft(ctx, agentPrincipalID, draftResourceID, reason)
			if err != nil {
				return quality.WithdrawOutcome{}, err
			}
			return quality.WithdrawOutcome{DraftNumber: result.DraftNumber, Reason: result.Reason, State: result.State}, nil
		})
		sessionEngine.SetPropose(func(ctx context.Context, agentPrincipalID int32, caseResourceID, field, value, rationale string) (quality.ProposalOutcome, error) {
			result, err := dataQualityService.ProposeAgentRevision(ctx, agentPrincipalID, caseResourceID, field, value, rationale)
			if err != nil {
				return quality.ProposalOutcome{}, err
			}
			return quality.ProposalOutcome{
				CheckNumber: result.CheckNumber,
				Field:       result.Field,
				Value:       result.Value,
				Effect:      result.Effect,
				State:       result.State,
			}, nil
		})
		sessionEngine.SetControl(func(ctx context.Context, agentPrincipalID int32, caseResourceID, action string) (quality.ControlOutcome, error) {
			result, err := dataQualityService.ControlAgentCheck(ctx, agentPrincipalID, caseResourceID, action)
			if err != nil {
				return quality.ControlOutcome{}, err
			}
			return quality.ControlOutcome{
				CheckNumber: result.CheckNumber,
				State:       result.State,
				Revision:    result.Revision,
				Reason:      result.Reason,
			}, nil
		})
		sessionEngine.SetActionApproval(dataQualityService.RequestQualityAgentActionApproval)
	}
	llmService := apiv1.NewLLMService(stores, llmRegistry)
	explainSQLService := apiv1.NewExplainSQLService(stores, llmRegistry, lineageAnalyzer, m, iamManager)
	settingService := apiv1.NewSettingService(stores, profile)
	environmentService := apiv1.NewEnvironmentService(stores)
	roleService := apiv1.NewRoleService(stores)
	groupService := apiv1.NewGroupService(stores)
	iamService := apiv1.NewIamService(stores, scopedAuthorizer)
	oauthService := apiv1.NewOAuthService(stores, profile, stateCfg)
	identityProviderService := apiv1.NewIdentityProviderService(stores, stateCfg)
	connectedAppService := apiv1.NewConnectedAppService(stores, iamManager, stateCfg)
	externalAccountService := apiv1.NewExternalAccountService(stores, iamManager)
	reportComponent := reportcomponent.NewService(stores, fileStore)
	reportComponent.SetMetrics(m)
	reportService := apiv1.NewReportService(stores, reportComponent, iamManager, stateCfg, notifier, m)
	// The quality export renderer is the one SaveQualityReport stores, so a saved
	// report and a downloaded one cannot differ.
	reportService.SetQualityReportSource(dataQualityService)
	linkPreviewStatus := linkpreview.NewStatusBoard()
	identityProviderService.SetLinkPreviewStatus(linkPreviewStatus)
	if onLinkPreviewServices != nil {
		onLinkPreviewServices(reportService, iamManager, linkPreviewStatus)
	}

	onPanic := func(_ context.Context, s connect.Spec, _ http.Header, p any) error {
		stack := stacktrace.TakeStacktrace(20 /* n */, 5 /* skip */)
		// keep a multiline stack
		slog.Error("v1 server panic error", "method", s.Procedure, log.WithError(errors.Errorf("error: %v\n%s", p, stack)))
		// Panic details (internal file paths, function names, line numbers) are
		// only safe to hand back in debug mode; otherwise they help a caller map
		// the server internals. The full stack is always logged above.
		if profile.RuntimeDebug.Load() {
			return connect.NewError(connect.CodeInternal, errors.Errorf("error: %v\n%s", p, stack))
		}
		return connect.NewError(connect.CodeInternal, errors.New("internal server error"))
	}

	handlerOpts := connect.WithHandlerOptions(
		connect.WithInterceptors(
			// First is outermost: the metrics interceptor sees every call,
			// including the ones Auth/Throttle/ACL refuse, and the code the client
			// actually received because ErrorMapping is innermost.
			apiv1.NewMetricsInterceptor(m),
			apiv1.NewDebugInterceptor(),
			auth.New(stores, secret, stateCfg, profile),
			// After auth so it can tell a signed-in caller from an anonymous one,
			// before audit so a request refused by the budget leaves no ledger row.
			apiv1.NewThrottleInterceptor(stateCfg, profile.TrustedProxies),
			// The same rule for a signed-in caller: the methods that write a
			// permanent ledger row or reach an LLM are bounded per principal,
			// again before audit so a refusal is not itself recorded.
			apiv1.NewPrincipalThrottleInterceptor(stateCfg),
			apiv1.NewAuditInterceptor(stores, profile.TrustedProxies),
			// Bounds the handler and everything it drives. It sits inside audit so
			// the ledger records the DeadlineExceeded the caller actually received,
			// and outside ACL so a rejected call still runs under the bound.
			apiv1.NewDeadlineInterceptor(connectUnaryTimeout, connectLongUnaryMethods),
			apiv1.NewACLInterceptor(iamManager, scopedAuthorizer),
			// Innermost, so the audit interceptor records the status the client
			// actually received.
			apiv1.NewErrorMappingInterceptor(),
		),
		// A handler may narrow this further; a later option wins. The request is
		// read before the interceptor chain runs, so an oversized body answers
		// ResourceExhausted without reaching the handler or the audit ledger.
		connect.WithReadMaxBytes(maxConnectRequestBytes),
		connect.WithRecover(onPanic),
	)

	connectHandlers := make(map[string]http.Handler)

	userPath, userHandler := v1connect.NewUserServiceHandler(userService, handlerOpts, connect.WithReadMaxBytes(maxUserServiceRequestBytes))
	connectHandlers[userPath] = userHandler
	// AuthService carries only credentials and the short device login fields,
	// and two of its endpoints are anonymous. The general body limit is far too
	// generous for it: an unauthenticated caller could otherwise make the server
	// buffer a huge request per call.
	authPath, authHandler := v1connect.NewAuthServiceHandler(authService, handlerOpts, connect.WithReadMaxBytes(maxAuthServiceRequestBytes))
	connectHandlers[authPath] = authHandler
	auditLogPath, auditLogHandler := v1connect.NewAuditLogServiceHandler(auditLogService, handlerOpts)
	connectHandlers[auditLogPath] = auditLogHandler
	notificationPath, notificationHandler := v1connect.NewNotificationServiceHandler(notificationService, handlerOpts)
	connectHandlers[notificationPath] = notificationHandler
	instancePath, instanceHandler := v1connect.NewInstanceServiceHandler(instanceService, handlerOpts)
	connectHandlers[instancePath] = instanceHandler
	databasePath, databaseHandler := v1connect.NewDatabaseServiceHandler(databaseService, handlerOpts)
	connectHandlers[databasePath] = databaseHandler
	lineagePath, lineageHandler := v1connect.NewLineageServiceHandler(lineageService, handlerOpts)
	connectHandlers[lineagePath] = lineageHandler
	openLineagePath, openLineageHandler := v1connect.NewOpenLineageServiceHandler(openLineageService, handlerOpts)
	connectHandlers[openLineagePath] = openLineageHandler
	applicationPath, applicationHandler := v1connect.NewApplicationServiceHandler(applicationService, handlerOpts)
	connectHandlers[applicationPath] = applicationHandler
	dataQualityPath, dataQualityHandler := v1connect.NewDataQualityServiceHandler(dataQualityService, handlerOpts, connect.WithReadMaxBytes(maxDataQualityRequestBytes))
	connectHandlers[dataQualityPath] = dataQualityHandler
	agentChannelPath, agentChannelHandler := v1connect.NewAgentChannelServiceHandler(agentChannelService, handlerOpts)
	connectHandlers[agentChannelPath] = agentChannelHandler
	qualityAgentImPath, qualityAgentImHandler := v1connect.NewQualityAgentImServiceHandler(qualityAgentImService, handlerOpts)
	connectHandlers[qualityAgentImPath] = qualityAgentImHandler
	llmPath, llmHandler := v1connect.NewLLMServiceHandler(llmService, handlerOpts)
	connectHandlers[llmPath] = llmHandler
	explainSQLPath, explainSQLHandler := v1connect.NewExplainSQLServiceHandler(explainSQLService, handlerOpts)
	connectHandlers[explainSQLPath] = explainSQLHandler
	settingPath, settingHandler := v1connect.NewSettingServiceHandler(settingService, handlerOpts)
	connectHandlers[settingPath] = settingHandler
	environmentPath, environmentHandler := v1connect.NewEnvironmentServiceHandler(environmentService, handlerOpts)
	connectHandlers[environmentPath] = environmentHandler
	rolePath, roleHandler := v1connect.NewRoleServiceHandler(roleService, handlerOpts)
	connectHandlers[rolePath] = roleHandler
	groupPath, groupHandler := v1connect.NewGroupServiceHandler(groupService, handlerOpts)
	connectHandlers[groupPath] = groupHandler
	iamPath, iamHandler := v1connect.NewIamServiceHandler(iamService, handlerOpts)
	connectHandlers[iamPath] = iamHandler
	oauthPath, oauthHandler := v1connect.NewOAuthServiceHandler(oauthService, handlerOpts)
	connectHandlers[oauthPath] = oauthHandler
	identityProviderPath, identityProviderHandler := v1connect.NewIdentityProviderServiceHandler(identityProviderService, handlerOpts)
	connectHandlers[identityProviderPath] = identityProviderHandler
	connectedAppPath, connectedAppHandler := v1connect.NewConnectedAppServiceHandler(connectedAppService, handlerOpts)
	connectHandlers[connectedAppPath] = connectedAppHandler
	externalAccountPath, externalAccountHandler := v1connect.NewExternalAccountServiceHandler(externalAccountService, handlerOpts, connect.WithReadMaxBytes(maxUserServiceRequestBytes))
	connectHandlers[externalAccountPath] = externalAccountHandler
	reportPath, reportHandler := v1connect.NewReportServiceHandler(reportService, handlerOpts)
	connectHandlers[reportPath] = reportHandler
	// grpc reflection handlers.
	reflector := grpcreflect.NewStaticReflector(
		v1connect.AuthServiceName,
		v1connect.AuditLogServiceName,
		v1connect.NotificationServiceName,
		v1connect.UserServiceName,
		v1connect.InstanceServiceName,
		v1connect.DatabaseServiceName,
		v1connect.LineageServiceName,
		v1connect.OpenLineageServiceName,
		v1connect.LLMServiceName,
		v1connect.ExplainSQLServiceName,
		v1connect.SettingServiceName,
		v1connect.EnvironmentServiceName,
		v1connect.RoleServiceName,
		v1connect.GroupServiceName,
		v1connect.IamServiceName,
		v1connect.OAuthServiceName,
		v1connect.ApplicationServiceName,
		v1connect.IdentityProviderServiceName,
		v1connect.ConnectedAppServiceName,
		v1connect.ExternalAccountServiceName,
		v1connect.DataQualityServiceName,
		v1connect.AgentChannelServiceName,
		v1connect.QualityAgentImServiceName,
		v1connect.ReportServiceName,
	)
	reflectPath, reflectHandler := grpcreflect.NewHandlerV1(reflector, connect.WithReadMaxBytes(maxConnectRequestBytes))
	connectHandlers[reflectPath] = reflectHandler

	reflectAlphaPath, reflectAlphaHandler := grpcreflect.NewHandlerV1Alpha(reflector, connect.WithReadMaxBytes(maxConnectRequestBytes))
	connectHandlers[reflectAlphaPath] = reflectAlphaHandler

	// REST gateway proxy.
	grpcEndpoint := fmt.Sprintf(":%d", profile.Port)
	grpcConn, err := grpc.NewClient(
		grpcEndpoint,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(
			// Bound both directions: the gateway used to accept 100MB while
			// sending without any matching ceiling.
			grpc.MaxCallRecvMsgSize(100*1024*1024),
			grpc.MaxCallSendMsgSize(100*1024*1024),
		),
	)
	if err != nil {
		return err
	}
	// The gateway connection is lazy, but it still owns a client channel. Close
	// it when the server context is cancelled (signal or post-shutdown).
	context.AfterFunc(ctx, func() { _ = grpcConn.Close() })

	if err := v1pb.RegisterAuthServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterAuditLogServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterUserServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterInstanceServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterDatabaseServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterLineageServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterOpenLineageServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterLLMServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterExplainSQLServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterSettingServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterEnvironmentServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterRoleServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterGroupServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterIamServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterOAuthServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterIdentityProviderServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterConnectedAppServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterExternalAccountServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterReportServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterDataQualityServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterAgentChannelServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}
	if err := v1pb.RegisterQualityAgentImServiceHandler(ctx, mux, grpcConn); err != nil {
		return err
	}

	// Register OpenLineage event ingestion HTTP handler (plain REST, not ConnectRPC).
	olHandler := apiv1.NewOpenLineageHandler(stores, profile.TrustedProxies, lineageAnalyzer, notifier, m)
	olGroup := e.Group("/api/v1/lineage")
	// Ingestion skips the Connect interceptor chain, so it carries its own rate
	// limit and deadline: a valid key could otherwise drive unbounded concurrent
	// ingestion with no time bound. Key-less requests are budgeted per resolved
	// client address, so the same trusted-proxy rules as the audit record apply.
	olGroup.Use(openLineageIngestionMiddleware(profile.TrustedProxies, m))
	olHandler.RegisterRoutes(olGroup)

	// Application SQL ingestion, also plain REST: the producers are applications, not
	// browsers, and they authenticate with a key the workspace issued for them. It sits
	// under /api/v1 alongside the OpenLineage route because the ConnectRPC gateway owns
	// /v1/*. Unlike OpenLineage ingestion it carries no rate limit, which is a recorded
	// decision rather than an oversight: a report deduplicates into rows counted by
	// distinct statement, so the storage it can add is bounded by what the application
	// contains. See docs/security-posture.md.
	appSQLHandler := apiv1.NewApplicationSQLHandler(stores, lineageAnalyzer, schemaSync)
	appSQLHandler.RegisterRoutes(e.Group("/api/v1/applicationSql"))

	// The OAuth 2.1 authorization server behind the MCP endpoint. Its routes are
	// plain HTTP because OAuth clients do not speak ConnectRPC, so they sit
	// outside the interceptor chain and carry their own authentication, rate
	// limits and error rendering. Everything they publish is disabled while
	// mcp_enabled is off, and unusable until external_url is configured.
	//
	// This authenticator is a second instance of the same rules the interceptor
	// uses, built from the same store, secret and state: it exists because the
	// interceptor owns its own instance, and the rules themselves live in one
	// place.
	tokenAuthenticator := auth.NewTokenAuthenticator(stores, stores, secret, stateCfg)
	oauthServer := oauth.NewServer(oauth.ServerConfig{
		Stores:         stores,
		State:          stateCfg,
		Tokens:         tokenAuthenticator,
		Mode:           profile.Mode,
		Secret:         secret,
		TrustedProxies: profile.TrustedProxies,
		Endpoints:      oauth.WorkspaceEndpoints(stores),
	})
	e.GET("/.well-known/oauth-protected-resource", echo.WrapHandler(oauth.ProtectedResourceHandler(stores)))
	// RFC 9728 also defines the path-insertion form; clients try both.
	e.GET("/.well-known/oauth-protected-resource/*", echo.WrapHandler(oauth.ProtectedResourceHandler(stores)))
	e.GET("/.well-known/oauth-authorization-server", echo.WrapHandler(oauth.AuthServerMetadataHandler(stores)))
	// The browser flow is anonymous by design (the user may not be signed in yet)
	// and each request reads or writes the pending-request store, so it carries the
	// same ceiling as the endpoints that mint credentials. The four routes share
	// one per-address budget: the ceiling is for the anonymous OAuth surface as a
	// whole, and four separate buckets would let one address drive it four-fold.
	oauthLimiter := oauthEndpointMiddleware(profile.TrustedProxies)
	e.GET("/oauth/authorize", echo.WrapHandler(oauthServer.Audited(oauthServer.AuthorizeHandler())), oauthLimiter)
	e.GET("/oauth/authorize/complete", echo.WrapHandler(oauthServer.Audited(oauthServer.CompletionHandler())), oauthLimiter)
	e.POST("/oauth/token", echo.WrapHandler(oauthServer.Audited(oauthServer.TokenHandler())), oauthLimiter)
	e.POST("/oauth/register", echo.WrapHandler(oauthServer.Audited(oauth.RegisterHandler(stores))), oauthLimiter)

	// The MCP endpoint itself. Stateless, so it keeps no session and works behind
	// a load balancer, and wrapped in the standard library's cross-origin
	// protection: the SDK applies none by default, and a page that can post here
	// with a client's token would be a cross-site tool execution. The tools call
	// the same service instances the ConnectRPC API mounts, so a tool and its RPC
	// cannot answer differently.
	mcpServer := mcp.NewServer(mcp.Config{
		Instances:         instanceService,
		Databases:         databaseService,
		Lineage:           lineageService,
		Principals:        userService,
		Quality:           dataQualityService,
		Checker:           iamManager,
		CallLimiter:       stateCfg.MCPCallLimiter,
		SourceCallLimiter: stateCfg.MCPSourceCallLimiter,
		Stores:            stores,
		TrustedProxies:    profile.TrustedProxies,
		Metrics:           m,
		Endpoints:         oauth.WorkspaceEndpoints(stores),
	})
	mcpHandler := http.NewCrossOriginProtection().Handler(mcpServer.Handler(tokenAuthenticator))
	// This endpoint sits outside the Connect interceptor chain, so it carries its
	// own time bound: a hung store call must not hold a request open forever.
	mcpRoute := echo.WrapHandler(http.TimeoutHandler(mcpHandler, mcpEndpointTimeout, `{"error":"temporarily_unavailable","error_description":"the request timed out"}`))
	e.Any("/mcp", mcpRoute)
	e.Any("/mcp/*", mcpRoute)

	// The gateway reads and parses the whole body before it forwards anything, so
	// the per-handler ConnectRPC cap only rejects the message once it is already
	// buffered. Bound the body here too, so the REST form of an anonymous call
	// cannot be buffered at request size either.
	e.Any("/v1/*", echo.WrapHandler(gatewayPeerMiddleware(http.MaxBytesHandler(mux, maxConnectRequestBytes))))

	// Register Connect RPC handlers
	for path, handler := range connectHandlers {
		e.Any(path+"*", echo.WrapHandler(handler))
	}

	return nil
}

// gatewayPeerMiddleware stamps the outer request's peer address for the REST
// gateway. The gateway answers /v1/* by dialing the server's own port, so the
// Connect handler sees a loopback peer and would otherwise record every REST
// request as 127.0.0.1. The stamp carries a proof only this process can produce
// (audit.StampGatewayPeer), because a caller that reaches the Connect handler
// directly can send a stamp of its own; both headers are overwritten rather than
// appended, so even the gateway path keeps only the value written here.
func gatewayPeerMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		audit.StampGatewayPeer(r.Header, r.RemoteAddr)
		next.ServeHTTP(w, r)
	})
}
