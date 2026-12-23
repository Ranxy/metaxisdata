package v1

import (
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/component/externalidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// ExternalAccountService manages the external accounts a product user has
// linked to their account. The read and management calls serve both a user
// acting on their own account and an administrator acting for another user, so
// their handlers scope the query to the caller and authorize the widen
// themselves (users.get for reads, users.update for changes); the conflict list
// carries the admin-only permission annotation.
type ExternalAccountService struct {
	v1connect.UnimplementedExternalAccountServiceHandler
	store *store.Store
	iam   PermissionChecker
}

// NewExternalAccountService creates the external account service.
func NewExternalAccountService(stores *store.Store, iamChecker PermissionChecker) *ExternalAccountService {
	return &ExternalAccountService{store: stores, iam: iamChecker}
}

// ListExternalAccounts lists a user's active external accounts and the
// providers a link code can currently be redeemed on. A user may read their own;
// reading another user's requires users.get or users.update.
func (s *ExternalAccountService) ListExternalAccounts(ctx context.Context, req *connect.Request[v1pb.ListExternalAccountsRequest]) (*connect.Response[v1pb.ListExternalAccountsResponse], error) {
	caller, ok := GetUserFromContext(ctx)
	if !ok || caller == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	targetID, err := common.GetUserID(req.Msg.GetParent())
	if err != nil {
		return nil, connectErrorInvalid("invalid user name %q", req.Msg.GetParent())
	}
	allowed, err := s.callerCanReadUser(ctx, caller, targetID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("reading another user's linked accounts requires metaxisdata.users.get"))
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	accounts, err := s.store.ListExternalAccountsByPrincipal(ctx, int32(targetID))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list the external accounts"))
	}
	providers, err := s.store.ListLinkableExternalProviders(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list the linkable providers"))
	}
	response := &v1pb.ListExternalAccountsResponse{}
	for _, account := range accounts {
		response.ExternalAccounts = append(response.ExternalAccounts, externalAccountToV1(workspaceID, account))
	}
	for _, provider := range providers {
		response.LinkableProviders = append(response.LinkableProviders, v1pb.ExternalProvider(provider))
	}
	return connect.NewResponse(response), nil
}

// UpdateExternalAccount toggles one account's sign-in or Agent recognition
// capability. A user may change their own accounts; another user's require
// users.update. Disabling the last way to sign in is refused.
func (s *ExternalAccountService) UpdateExternalAccount(ctx context.Context, req *connect.Request[v1pb.UpdateExternalAccountRequest]) (*connect.Response[v1pb.ExternalAccount], error) {
	caller, ok := GetUserFromContext(ctx)
	if !ok || caller == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	account := req.Msg.GetExternalAccount()
	if account == nil {
		return nil, connectErrorInvalid("an external account is required")
	}
	targetID, resourceID, err := common.ParseExternalAccountName(account.GetName())
	if err != nil {
		return nil, connectErrorInvalid("invalid external account name %q", account.GetName())
	}
	if err := s.requireManageUser(ctx, caller, targetID); err != nil {
		return nil, err
	}
	paths := req.Msg.GetUpdateMask().GetPaths()
	if len(paths) == 0 {
		return nil, connectErrorInvalid("an update mask is required")
	}
	updateLogin, updateRecognition := false, false
	for _, path := range paths {
		switch path {
		case "login_enabled":
			updateLogin = true
		case "recognition_enabled":
			updateRecognition = true
		default:
			return nil, connectErrorInvalid("unsupported update mask path %q", path)
		}
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	var current *store.ExternalAccountMessage
	// Apply sign-in before recognition. Each path is its own transaction, and
	// the last-login guard must run while the account still holds its recognition
	// state, so a refused multi-path update changes nothing.
	if updateLogin {
		current, err = s.store.SetExternalAccountLogin(ctx, &store.SetExternalAccountLoginInput{
			PrincipalID: int32(targetID),
			ResourceID:  resourceID,
			Enabled:     account.GetLoginEnabled(),
		})
		if err != nil {
			return nil, externalAccountStoreError(err)
		}
		if current == nil {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("the external account was not found"))
		}
	}
	if updateRecognition {
		current, err = s.store.SetExternalAccountRecognition(ctx, &store.SetExternalAccountRecognitionInput{
			PrincipalID: int32(targetID),
			ResourceID:  resourceID,
			Enabled:     account.GetRecognitionEnabled(),
		})
		if err != nil {
			return nil, externalAccountStoreError(err)
		}
		if current == nil {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("the external account was not found"))
		}
	}
	return connect.NewResponse(externalAccountToV1(workspaceID, current)), nil
}

// DeleteExternalAccount removes one account's sign-in and recognition
// capabilities and every identifier it owns. A user may delete their own
// accounts; another user's require users.update. Deleting the last way to sign
// in is refused.
func (s *ExternalAccountService) DeleteExternalAccount(ctx context.Context, req *connect.Request[v1pb.DeleteExternalAccountRequest]) (*connect.Response[emptypb.Empty], error) {
	caller, ok := GetUserFromContext(ctx)
	if !ok || caller == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	targetID, resourceID, err := common.ParseExternalAccountName(req.Msg.GetName())
	if err != nil {
		return nil, connectErrorInvalid("invalid external account name %q", req.Msg.GetName())
	}
	if err := s.requireManageUser(ctx, caller, targetID); err != nil {
		return nil, err
	}
	deleted, err := s.store.DeleteExternalAccount(ctx, &store.DeleteExternalAccountInput{
		PrincipalID: int32(targetID),
		ResourceID:  resourceID,
	})
	if err != nil {
		return nil, externalAccountStoreError(err)
	}
	if deleted == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("the external account was not found"))
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

// CreateLinkCode creates a provider-level one-time code for the caller. Only the
// user may create a code for their own account; the provider must have an
// enabled channel bound to an agent that can redeem it.
func (s *ExternalAccountService) CreateLinkCode(ctx context.Context, req *connect.Request[v1pb.CreateLinkCodeRequest]) (*connect.Response[v1pb.ExternalLinkCode], error) {
	caller, ok := GetUserFromContext(ctx)
	if !ok || caller == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	targetID, err := common.GetUserID(req.Msg.GetParent())
	if err != nil {
		return nil, connectErrorInvalid("invalid user name %q", req.Msg.GetParent())
	}
	if targetID != caller.ID {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("only the user may create a link code for their own account"))
	}
	provider := storepb.ExternalProvider(req.Msg.GetProvider())
	if !externalidentity.SupportedProvider(provider) {
		return nil, connectErrorInvalid("unsupported external provider")
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	providers, err := s.store.ListLinkableExternalProviders(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list the linkable providers"))
	}
	if !slices.Contains(providers, provider) {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("no enabled agent channel is bound for this provider"))
	}
	created, err := s.store.CreateExternalLinkCode(ctx, &store.CreateExternalLinkCodeInput{
		WorkspaceID: workspaceID,
		PrincipalID: int32(caller.ID),
		Provider:    provider,
	})
	if err != nil {
		return nil, externalAccountStoreError(err)
	}
	return connect.NewResponse(&v1pb.ExternalLinkCode{
		Code:        created.Code,
		LinkCommand: "link " + created.Code,
		ExpiresAt:   timestamppb.New(created.ExpiresAt),
		Provider:    v1pb.ExternalProvider(created.Provider),
	}), nil
}

// ListExternalIdentityConflicts lists identity conflicts found while resolving
// channel events. The permission is declared on the RPC.
func (s *ExternalAccountService) ListExternalIdentityConflicts(ctx context.Context, req *connect.Request[v1pb.ListExternalIdentityConflictsRequest]) (*connect.Response[v1pb.ListExternalIdentityConflictsResponse], error) {
	tokens, err := common.GetNameParentTokens(req.Msg.GetParent(), common.WorkspacePrefix)
	if err != nil {
		return nil, connectErrorInvalid("invalid workspace name %q", req.Msg.GetParent())
	}
	workspaceID, err := resolveQualityAgentWorkspace(ctx, s.store, tokens[0])
	if err != nil {
		return nil, err
	}
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), 500, 50)
	if err != nil {
		return nil, err
	}
	rows, err := s.store.ListExternalIdentityConflicts(ctx, workspaceID, offset.limit+1, offset.offset)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list the identity conflicts"))
	}
	page, nextPageToken, err := paginate(rows, offset)
	if err != nil {
		return nil, err
	}
	response := &v1pb.ListExternalIdentityConflictsResponse{NextPageToken: nextPageToken}
	for _, row := range page {
		response.Conflicts = append(response.Conflicts, externalIdentityConflictToV1(workspaceID, row))
	}
	return connect.NewResponse(response), nil
}

// callerCanReadUser reports whether the caller may read targetID's linked
// accounts. A user may read their own; another user's accounts need users.get
// or users.update. A nil checker is a focused-test/internal caller and is
// treated as an administrator, like AgentChannelService.callerIsAdmin.
func (s *ExternalAccountService) callerCanReadUser(ctx context.Context, caller *store.UserMessage, targetID int) (bool, error) {
	if caller == nil {
		return false, nil
	}
	if caller.ID == targetID {
		return true, nil
	}
	allowed, err := s.hasPermission(ctx, caller, permission.UsersGet)
	if err != nil || allowed {
		return allowed, err
	}
	return s.hasPermission(ctx, caller, permission.UsersUpdate)
}

// requireManageUser authorizes a capability change or deletion: the user may
// act on their own accounts, and anyone else needs users.update.
func (s *ExternalAccountService) requireManageUser(ctx context.Context, caller *store.UserMessage, targetID int) error {
	if caller == nil {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	if caller.ID == targetID {
		return nil
	}
	allowed, err := s.hasPermission(ctx, caller, permission.UsersUpdate)
	if err != nil {
		return err
	}
	if !allowed {
		return connect.NewError(connect.CodePermissionDenied,
			errors.New("changing another user's linked accounts requires metaxisdata.users.update"))
	}
	return nil
}

func (s *ExternalAccountService) hasPermission(ctx context.Context, caller *store.UserMessage, perm permission.Permission) (bool, error) {
	if s.iam == nil {
		return true, nil
	}
	if caller == nil {
		return false, nil
	}
	granted, err := s.iam.CheckPermission(ctx, perm, caller)
	if err != nil {
		return false, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to check the caller permission"))
	}
	return granted, nil
}

// externalAccountStoreError maps the store's errors: the last-login guard is a
// failed precondition, and validation, conflicts and missing rows keep their
// application codes.
func externalAccountStoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrLastLoginMethod) {
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	switch common.ErrorCode(err) {
	case common.Invalid:
		return connect.NewError(connect.CodeInvalidArgument, err)
	case common.NotFound:
		return connect.NewError(connect.CodeNotFound, err)
	case common.Conflict:
		return connect.NewError(connect.CodeAlreadyExists, err)
	case common.NotAuthorized:
		return connect.NewError(connect.CodePermissionDenied, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}

func externalAccountToV1(workspaceID string, account *store.ExternalAccountMessage) *v1pb.ExternalAccount {
	if account == nil {
		return nil
	}
	displayName := strings.TrimSpace(account.DisplayName)
	if displayName == "" {
		displayName = strings.TrimSpace(account.PrincipalName)
	}
	view := &v1pb.ExternalAccount{
		Name:               common.FormatExternalAccount(int(account.PrincipalID), account.ResourceID),
		Provider:           v1pb.ExternalProvider(account.Provider),
		DisplayName:        displayName,
		Status:             v1pb.ExternalAccountStatus(account.Status),
		LoginEnabled:       account.LoginEnabled,
		RecognitionEnabled: account.RecognitionEnabled,
		LoginSource:        v1pb.ExternalLoginSource(account.LoginSource),
		RecognitionSource:  v1pb.ExternalRecognitionSource(account.RecognitionSource),
		LinkedAt:           timestamppb.New(account.LinkedAt),
	}
	if account.Provider == storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP {
		view.Idp = common.FormatIdentityProviderUID(account.Issuer)
	}
	if account.LoginLinkedAt != nil {
		view.LoginLinkedAt = timestamppb.New(*account.LoginLinkedAt)
	}
	if account.RecognitionLinkedAt != nil {
		view.RecognitionLinkedAt = timestamppb.New(*account.RecognitionLinkedAt)
	}
	for _, channel := range account.RecognizedChannels {
		view.RecognizedChannels = append(view.RecognizedChannels, &v1pb.ExternalAccountChannel{
			Channel:            common.FormatWorkspace(workspaceID) + "/" + qualityAgentChannelPrefix + channel.ChannelResourceID,
			ChannelDisplayName: channel.ChannelDisplayName,
			BotName:            channel.BotName,
			Agent:              externalAccountAgentName(workspaceID, channel),
			AgentDisplayName:   channel.AgentDisplayName,
		})
	}
	return view
}

func externalAccountAgentName(workspaceID string, channel store.ExternalAccountChannel) string {
	if channel.AgentID <= 0 || channel.AgentResourceID == "" {
		return ""
	}
	return common.FormatWorkspace(workspaceID) + "/" + qualityAgentPrefix + channel.AgentResourceID
}

func externalIdentityConflictToV1(workspaceID string, conflict *store.ExternalIdentityConflictMessage) *v1pb.ExternalIdentityConflict {
	if conflict == nil {
		return nil
	}
	view := &v1pb.ExternalIdentityConflict{
		Kind:        v1pb.ExternalIdentityConflictKind(conflict.Kind),
		AliasKind:   conflict.AliasKind,
		Reason:      conflict.Reason,
		Occurrences: conflict.Occurrences,
		FirstSeenAt: timestamppb.New(conflict.FirstSeenAt),
		LastSeenAt:  timestamppb.New(conflict.LastSeenAt),
	}
	if conflict.ChannelResourceID != "" {
		view.Channel = common.FormatWorkspace(workspaceID) + "/" + qualityAgentChannelPrefix + conflict.ChannelResourceID
	}
	if conflict.PrincipalID != nil && *conflict.PrincipalID > 0 {
		view.Principal = common.FormatUserUID(int(*conflict.PrincipalID))
	}
	return view
}
