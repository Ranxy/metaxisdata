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
	"github.com/Ranxy/metaxisdata/backend/component/imidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const imUnlinkReasonMaxBytes = 512

// ImAccountService manages the IM accounts a product user has linked to their
// account. No method carries a permission annotation: the same call serves a
// user managing their own account and an administrator acting for another user,
// so each handler scopes its query and authorizes the widen itself (the
// ConnectedAppService pattern). The widen checks use users.get for reading
// another user's accounts and users.update for unlinking them.
type ImAccountService struct {
	v1connect.UnimplementedImAccountServiceHandler
	store *store.Store
	iam   PermissionChecker
}

// NewImAccountService creates the user-level IM account service.
func NewImAccountService(stores *store.Store, iamChecker PermissionChecker) *ImAccountService {
	return &ImAccountService{store: stores, iam: iamChecker}
}

// ListImAccounts lists a user's active linked IM accounts. A user may read
// their own; reading another user's requires users.get or users.update.
func (s *ImAccountService) ListImAccounts(ctx context.Context, req *connect.Request[v1pb.ListImAccountsRequest]) (*connect.Response[v1pb.ListImAccountsResponse], error) {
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
			errors.New("reading another user's linked IM accounts requires metaxisdata.users.get"))
	}
	accounts, err := s.store.ListImAccountsByPrincipal(ctx, int32(targetID))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list the IM accounts"))
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	providers, err := s.store.ListLinkableImProviders(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list the linkable IM providers"))
	}
	response := &v1pb.ListImAccountsResponse{}
	for _, account := range accounts {
		response.ImAccounts = append(response.ImAccounts, imAccountToV1(workspaceID, account))
	}
	for _, provider := range providers {
		response.AvailableProviders = append(response.AvailableProviders, v1pb.ImProvider(provider))
	}
	return connect.NewResponse(response), nil
}

// CreateImLinkCode creates a provider-level code for the caller. An
// administrator cannot create a code on another user's behalf.
func (s *ImAccountService) CreateImLinkCode(ctx context.Context, req *connect.Request[v1pb.CreateImLinkCodeRequest]) (*connect.Response[v1pb.ImLinkCode], error) {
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
	provider := req.Msg.GetProvider()
	if !imidentity.SupportedProvider(storepb.ImProvider(provider)) {
		return nil, connectErrorInvalid("unsupported IM provider")
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	providers, err := s.store.ListLinkableImProviders(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list the linkable IM providers"))
	}
	if !slices.Contains(providers, storepb.ImProvider(provider)) {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("no enabled agent channel is bound for this provider"))
	}
	created, err := s.store.CreateImLinkCode(ctx, &store.CreateImLinkCodeInput{
		WorkspaceID: workspaceID,
		PrincipalID: int32(caller.ID),
		Provider:    storepb.ImProvider(provider),
	})
	if err != nil {
		if errors.Is(err, store.ErrImLinkCodeRateLimited) {
			return nil, connect.NewError(connect.CodeResourceExhausted, err)
		}
		if common.ErrorCode(err) == common.Invalid {
			return nil, connectErrorInvalid("%s", err.Error())
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to create the IM link code"))
	}
	return connect.NewResponse(&v1pb.ImLinkCode{
		Code:        created.Code,
		LinkCommand: "link " + created.Code,
		ExpiresAt:   timestamppb.New(created.ExpiresAt),
		Provider:    v1pb.ImProvider(created.Provider),
	}), nil
}

// UnlinkImAccount revokes one account and every channel alias it owns. The
// caller may unlink their own; unlinking another user's requires users.update
// and a reason.
func (s *ImAccountService) UnlinkImAccount(ctx context.Context, req *connect.Request[v1pb.UnlinkImAccountRequest]) (*connect.Response[emptypb.Empty], error) {
	caller, ok := GetUserFromContext(ctx)
	if !ok || caller == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	targetUserID, accountID, err := common.ParseImAccountName(req.Msg.GetName())
	if err != nil {
		return nil, connectErrorInvalid("invalid IM account name %q", req.Msg.GetName())
	}
	reason := strings.TrimSpace(req.Msg.GetReason())
	if targetUserID != caller.ID {
		allowed, permErr := s.hasPermission(ctx, caller, permission.UsersUpdate)
		if permErr != nil {
			return nil, permErr
		}
		if !allowed {
			return nil, connect.NewError(connect.CodePermissionDenied,
				errors.New("unlinking another user's IM account requires metaxisdata.users.update"))
		}
		if reason == "" {
			return nil, connectErrorInvalid("a reason is required to unlink another user's IM account")
		}
		if len(reason) > imUnlinkReasonMaxBytes {
			return nil, connectErrorInvalid("the reason is too long (max %d bytes)", imUnlinkReasonMaxBytes)
		}
	}
	account, err := s.store.UnlinkImAccount(ctx, &store.UnlinkImAccountInput{
		PrincipalID:       int32(targetUserID),
		AccountResourceID: accountID,
	})
	if err != nil {
		if common.ErrorCode(err) == common.NotFound {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("the IM account was not found"))
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to unlink the IM account"))
	}
	if account == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("the IM account was not found"))
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

// ListImIdentityConflicts lists migration and runtime identity conflicts for
// administrator inspection. The permission is declared on the RPC.
func (s *ImAccountService) ListImIdentityConflicts(ctx context.Context, req *connect.Request[v1pb.ListImIdentityConflictsRequest]) (*connect.Response[v1pb.ListImIdentityConflictsResponse], error) {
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
	rows, err := s.store.ListImIdentityConflicts(ctx, workspaceID, offset.limit+1, offset.offset)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list the identity conflicts"))
	}
	page, nextPageToken, err := paginate(rows, offset)
	if err != nil {
		return nil, err
	}
	response := &v1pb.ListImIdentityConflictsResponse{NextPageToken: nextPageToken}
	for _, row := range page {
		response.Conflicts = append(response.Conflicts, imIdentityConflictToV1(workspaceID, row))
	}
	return connect.NewResponse(response), nil
}

// callerCanReadUser reports whether the caller may read targetID's linked
// accounts. A user may read their own; another user's accounts need users.get
// or users.update. A nil checker is a focused-test/internal caller and is
// treated as an administrator, like AgentChannelService.callerIsAdmin.
func (s *ImAccountService) callerCanReadUser(ctx context.Context, caller *store.UserMessage, targetID int) (bool, error) {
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

func (s *ImAccountService) hasPermission(ctx context.Context, caller *store.UserMessage, perm permission.Permission) (bool, error) {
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

func imAccountToV1(workspaceID string, account *store.ImAccountMessage) *v1pb.ImAccount {
	if account == nil {
		return nil
	}
	displayName := strings.TrimSpace(account.DisplayName)
	if displayName == "" {
		displayName = strings.TrimSpace(account.PrincipalName)
	}
	view := &v1pb.ImAccount{
		Name:        common.FormatImAccount(int(account.PrincipalID), account.ResourceID),
		Provider:    v1pb.ImProvider(account.Provider),
		DisplayName: displayName,
		LinkMethod:  v1pb.ImAccountLinkMethod(account.LinkMethod),
		Status:      v1pb.ImAccountStatus(account.Status),
		LinkedAt:    timestamppb.New(account.LinkedAt),
	}
	for _, channel := range account.RecognizedChannels {
		view.RecognizedChannels = append(view.RecognizedChannels, &v1pb.ImAccountChannel{
			Channel:            common.FormatWorkspace(workspaceID) + "/" + qualityAgentChannelPrefix + channel.ChannelResourceID,
			ChannelDisplayName: channel.ChannelDisplayName,
			BotName:            channel.BotName,
			Agent:              imAccountAgentName(workspaceID, channel),
			AgentDisplayName:   channel.AgentDisplayName,
		})
	}
	return view
}

func imAccountAgentName(workspaceID string, channel store.ImAccountChannel) string {
	if channel.AgentID <= 0 || channel.AgentResourceID == "" {
		return ""
	}
	return common.FormatWorkspace(workspaceID) + "/" + qualityAgentPrefix + channel.AgentResourceID
}

func imIdentityConflictToV1(workspaceID string, conflict *store.ImIdentityConflictMessage) *v1pb.ImIdentityConflict {
	if conflict == nil {
		return nil
	}
	view := &v1pb.ImIdentityConflict{
		Kind:           v1pb.ImIdentityConflictKind(conflict.Kind),
		LegacyIdentity: conflict.LegacyIdentityResourceID,
		TenantKey:      conflict.TenantKey,
		UnionId:        conflict.UnionID,
		Reason:         conflict.Reason,
		CreateTime:     timestamppb.New(conflict.FirstSeenAt),
	}
	if conflict.ChannelResourceID != "" {
		view.Channel = common.FormatWorkspace(workspaceID) + "/" + qualityAgentChannelPrefix + conflict.ChannelResourceID
	}
	if conflict.PrincipalID != nil && *conflict.PrincipalID > 0 {
		view.Principal = common.FormatUserUID(int(*conflict.PrincipalID))
	}
	return view
}
