package v1

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const qualityAgentChannelPrefix = "qualityAgentChannels/"

// AgentChannelTester checks one channel's credentials against Feishu. It is an
// interface so the API tests never reach the network and the server can wire
// the real adapter.
type AgentChannelTester interface {
	BotInfo(ctx context.Context) (botName, botOpenID string, err error)
}

// AgentChannelTesterFactory builds a tester for one app credential pair.
type AgentChannelTesterFactory func(appID, appSecret string) AgentChannelTester

// AgentChannelService implements AgentChannelService: channel credentials,
// agent binding, self-service identity linking and the owner's link codes.
type AgentChannelService struct {
	v1connect.UnimplementedAgentChannelServiceHandler
	store         *store.Store
	iam           PermissionChecker
	testerFactory AgentChannelTesterFactory
}

// NewAgentChannelService creates the service.
func NewAgentChannelService(stores *store.Store, iamChecker PermissionChecker) *AgentChannelService {
	return &AgentChannelService{store: stores, iam: iamChecker}
}

// SetTesterFactory wires the Feishu credential test. Without it, testing a
// channel answers FailedPrecondition instead of pretending success.
func (s *AgentChannelService) SetTesterFactory(factory AgentChannelTesterFactory) {
	s.testerFactory = factory
}

// CreateQualityAgentChannel creates a disabled Feishu channel. It must be
// tested before it can be enabled.
func (s *AgentChannelService) CreateQualityAgentChannel(ctx context.Context, req *connect.Request[v1pb.CreateQualityAgentChannelRequest]) (*connect.Response[v1pb.QualityAgentChannel], error) {
	workspaceID, err := s.workspaceID(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	channel := req.Msg.GetChannel()
	if channel == nil {
		return nil, connectErrorInvalid("a channel is required")
	}
	provider := channel.GetProvider()
	if provider == v1pb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED {
		provider = v1pb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU
	}
	if provider != v1pb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU {
		return nil, connectErrorInvalid("only the Feishu provider is supported")
	}
	if channel.GetStatus() == v1pb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("create the channel disabled, test it, then enable it"))
	}
	displayName, appID, secret, err := validateQualityAgentChannelCredentials(channel.GetDisplayName(), channel.GetAppId(), req.Msg.GetAppSecret())
	if err != nil {
		return nil, err
	}
	created, err := s.store.CreateQualityAgentChannel(ctx, &store.CreateQualityAgentChannelInput{
		WorkspaceID: workspaceID,
		Provider:    storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		DisplayName: displayName,
		AppID:       appID,
		AppSecret:   secret,
		Status:      storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_DISABLED,
		CreatedBy:   principalIDPointer(currentUserID(ctx)),
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(s.channelToV1(workspaceID, created, nil)), nil
}

// ListQualityAgentChannels lists the workspace's channels with the caller's own
// link state.
func (s *AgentChannelService) ListQualityAgentChannels(ctx context.Context, req *connect.Request[v1pb.ListQualityAgentChannelsRequest]) (*connect.Response[v1pb.ListQualityAgentChannelsResponse], error) {
	workspaceID, err := s.workspaceID(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	channels, err := s.store.ListQualityAgentChannels(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	identities, err := s.store.ListQualityAgentExternalIdentitiesByPrincipal(ctx, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	response := &v1pb.ListQualityAgentChannelsResponse{}
	for _, channel := range channels {
		response.QualityAgentChannels = append(response.QualityAgentChannels, s.channelToV1(workspaceID, channel, identities[channel.ID]))
	}
	return connect.NewResponse(response), nil
}

// GetQualityAgentChannel reads one channel.
func (s *AgentChannelService) GetQualityAgentChannel(ctx context.Context, req *connect.Request[v1pb.GetQualityAgentChannelRequest]) (*connect.Response[v1pb.QualityAgentChannel], error) {
	workspaceID, resourceID, err := s.channelResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	channel, err := s.fetchChannel(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	identities, err := s.store.ListQualityAgentExternalIdentitiesByPrincipal(ctx, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(s.channelToV1(workspaceID, channel, identities[channel.ID])), nil
}

// UpdateQualityAgentChannel applies a masked channel update. Enabling requires
// a tested bot identity, and changing the app credentials forces a new test.
func (s *AgentChannelService) UpdateQualityAgentChannel(ctx context.Context, req *connect.Request[v1pb.UpdateQualityAgentChannelRequest]) (*connect.Response[v1pb.QualityAgentChannel], error) {
	channel := req.Msg.GetChannel()
	if channel == nil {
		return nil, connectErrorInvalid("a channel is required")
	}
	workspaceID, resourceID, err := s.channelResourceID(ctx, channel.GetName())
	if err != nil {
		return nil, err
	}
	current, err := s.fetchChannel(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	paths := req.Msg.GetUpdateMask().GetPaths()
	if len(paths) == 0 {
		paths = []string{"display_name", "app_id", "status"}
		if req.Msg.GetAppSecret() != "" {
			paths = append(paths, "app_secret")
		}
	}
	update := &store.UpdateQualityAgentChannelInput{ResourceID: resourceID}
	appIDChanged := false
	secretChanged := false
	for _, path := range paths {
		switch path {
		case "display_name":
			value := strings.TrimSpace(channel.GetDisplayName())
			if value == "" || len(value) > maxQualityAgentNameBytes {
				return nil, connectErrorInvalid("a channel needs a display name (max %d bytes)", maxQualityAgentNameBytes)
			}
			update.DisplayName = &value
		case "app_id":
			value := strings.TrimSpace(channel.GetAppId())
			if value == "" || len(value) > 200 {
				return nil, connectErrorInvalid("an app id is required (max 200 bytes)")
			}
			update.AppID = &value
			appIDChanged = value != current.AppID
		case "app_secret":
			if strings.TrimSpace(req.Msg.GetAppSecret()) == "" {
				return nil, connectErrorInvalid("app_secret is required when its update mask path is set")
			}
			value := strings.TrimSpace(req.Msg.GetAppSecret())
			if len(value) > 512 {
				return nil, connectErrorInvalid("the app secret is too long")
			}
			update.AppSecret = &value
			secretChanged = true
		case "status":
			status := channel.GetStatus()
			if status == v1pb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_UNSPECIFIED {
				return nil, connectErrorInvalid("a channel status is required")
			}
			converted := storepb.QualityAgentChannelStatus(status)
			update.Status = &converted
		default:
			return nil, connectErrorInvalid("unsupported update mask path %q", path)
		}
	}
	if update.Status != nil && *update.Status == storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED {
		if appIDChanged || secretChanged {
			return nil, connect.NewError(connect.CodeFailedPrecondition,
				errors.New("test the changed credentials before enabling the channel"))
		}
		if current.BotOpenID == "" {
			return nil, connect.NewError(connect.CodeFailedPrecondition,
				errors.New("test the channel before enabling it"))
		}
	}
	if (appIDChanged || secretChanged) &&
		current.Status == storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED &&
		(update.Status == nil || *update.Status == storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED) {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("disable the channel before changing its credentials, then test and enable it again"))
	}
	updated, err := s.store.UpdateQualityAgentChannel(ctx, update)
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("the channel was not found"))
	}
	identities, err := s.store.ListQualityAgentExternalIdentitiesByPrincipal(ctx, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(s.channelToV1(workspaceID, updated, identities[updated.ID])), nil
}

// DeleteQualityAgentChannel removes a channel and its bindings.
func (s *AgentChannelService) DeleteQualityAgentChannel(ctx context.Context, req *connect.Request[v1pb.DeleteQualityAgentChannelRequest]) (*connect.Response[emptypb.Empty], error) {
	_, resourceID, err := s.channelResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	if err := s.store.DeleteQualityAgentChannel(ctx, resourceID); err != nil {
		return nil, err
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

// TestQualityAgentChannel reads the bot identity with the stored credentials.
func (s *AgentChannelService) TestQualityAgentChannel(ctx context.Context, req *connect.Request[v1pb.TestQualityAgentChannelRequest]) (*connect.Response[v1pb.QualityAgentChannel], error) {
	workspaceID, resourceID, err := s.channelResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	channel, err := s.fetchChannel(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if s.testerFactory == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("channel testing is not configured on this server"))
	}
	secret, err := s.store.GetQualityAgentChannelSecret(ctx, channel.ID)
	if err != nil {
		return nil, err
	}
	tester := s.testerFactory(channel.AppID, secret)
	botName, botOpenID, testErr := tester.BotInfo(ctx)
	if testErr != nil {
		_ = s.store.SetQualityAgentChannelError(ctx, channel.ID, testErr.Error())
		return nil, connect.NewError(connect.CodeUnavailable,
			errors.WithMessage(testErr, "the Feishu credential test failed"))
	}
	if err := s.store.SetQualityAgentChannelBotIdentity(ctx, resourceID, botOpenID, botName, channel.TenantKey); err != nil {
		return nil, err
	}
	updated, err := s.fetchChannel(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	identities, err := s.store.ListQualityAgentExternalIdentitiesByPrincipal(ctx, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(s.channelToV1(workspaceID, updated, identities[updated.ID])), nil
}

// BindQualityAgentChannel binds a channel to an agent. The agent's owner or an
// administrator may bind; a channel already owned by another agent is a
// conflict, not an implicit steal.
func (s *AgentChannelService) BindQualityAgentChannel(ctx context.Context, req *connect.Request[v1pb.BindQualityAgentChannelRequest]) (*connect.Response[v1pb.QualityAgentChannel], error) {
	workspaceID, channelResourceID, err := s.channelResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	channel, err := s.fetchChannel(ctx, channelResourceID)
	if err != nil {
		return nil, err
	}
	agentWorkspace, agentResourceID, err := parseQualityAgentName(req.Msg.GetAgent())
	if err != nil {
		return nil, connectErrorInvalid("invalid agent name: %v", err)
	}
	if agentWorkspace != workspaceID {
		return nil, connectErrorInvalid("the agent belongs to another workspace")
	}
	agent, err := s.fetchAgent(ctx, agentResourceID)
	if err != nil {
		return nil, err
	}
	if channel.AgentID > 0 && channel.AgentID != agent.ID {
		return nil, connect.NewError(connect.CodeAlreadyExists,
			errors.New("the channel is already bound to another agent"))
	}
	if err := s.requireAgentOwnerOrAdmin(ctx, agent); err != nil {
		return nil, err
	}
	if err := s.store.BindQualityAgentChannel(ctx, channel.ID, agent.ID, principalIDPointer(currentUserID(ctx))); err != nil {
		return nil, err
	}
	updated, err := s.fetchChannel(ctx, channelResourceID)
	if err != nil {
		return nil, err
	}
	identities, err := s.store.ListQualityAgentExternalIdentitiesByPrincipal(ctx, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(s.channelToV1(workspaceID, updated, identities[updated.ID])), nil
}

// UnbindQualityAgentChannel removes the channel's agent binding and revokes its
// live conversation bindings and pending outbound messages.
func (s *AgentChannelService) UnbindQualityAgentChannel(ctx context.Context, req *connect.Request[v1pb.UnbindQualityAgentChannelRequest]) (*connect.Response[v1pb.QualityAgentChannel], error) {
	workspaceID, channelResourceID, err := s.channelResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	channel, err := s.fetchChannel(ctx, channelResourceID)
	if err != nil {
		return nil, err
	}
	if channel.AgentID > 0 {
		agent, agentErr := s.store.GetQualityAgentByID(ctx, channel.AgentID)
		if agentErr != nil {
			return nil, agentErr
		}
		if agent == nil {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("the bound agent was not found"))
		}
		if err := s.requireAgentOwnerOrAdmin(ctx, agent); err != nil {
			return nil, err
		}
	} else if admin, adminErr := s.callerIsAdmin(ctx); adminErr != nil || !admin {
		if adminErr != nil {
			return nil, adminErr
		}
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("only an administrator may unbind an unbound channel"))
	}
	if err := s.store.UnbindQualityAgentChannel(ctx, channel.ID); err != nil {
		return nil, err
	}
	updated, err := s.fetchChannel(ctx, channelResourceID)
	if err != nil {
		return nil, err
	}
	identities, err := s.store.ListQualityAgentExternalIdentitiesByPrincipal(ctx, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(s.channelToV1(workspaceID, updated, identities[updated.ID])), nil
}

// CreateQualityAgentLinkCode makes a one-time direct-message link code for the
// calling member. It is self-service: any member with the baseline agent read
// permission may link their own Feishu identity.
func (s *AgentChannelService) CreateQualityAgentLinkCode(ctx context.Context, req *connect.Request[v1pb.CreateQualityAgentLinkCodeRequest]) (*connect.Response[v1pb.QualityAgentLinkCode], error) {
	_, resourceID, err := s.channelResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	channel, err := s.fetchChannel(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	created, err := s.store.CreateQualityAgentLinkCode(ctx, workspaceID, channel.ID, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1pb.QualityAgentLinkCode{
		Channel:     common.FormatWorkspace(workspaceID) + "/" + qualityAgentChannelPrefix + channel.ResourceID,
		Code:        created.Code,
		ExpiresAt:   timestamppb.New(created.ExpiresAt),
		LinkCommand: "link " + created.Code,
	}), nil
}

// UnlinkQualityAgentIdentity revokes the caller's own identity link.
func (s *AgentChannelService) UnlinkQualityAgentIdentity(ctx context.Context, req *connect.Request[v1pb.UnlinkQualityAgentIdentityRequest]) (*connect.Response[emptypb.Empty], error) {
	_, resourceID, err := s.channelResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	channel, err := s.fetchChannel(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.UnlinkQualityAgentIdentity(ctx, channel.ID, int32(currentUserID(ctx))); err != nil {
		return nil, err
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

// helpers -------------------------------------------------------------------

func (s *AgentChannelService) workspaceID(ctx context.Context, parent string) (string, error) {
	parent = strings.TrimSpace(parent)
	if parent == "" {
		return "", connectErrorInvalid("parent is required")
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return "", connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	if parent != "workspaces/-" && parent != common.FormatWorkspace(workspaceID) {
		return "", connect.NewError(connect.CodeNotFound, errors.Errorf("workspace %q not found", parent))
	}
	return workspaceID, nil
}

func (s *AgentChannelService) channelResourceID(ctx context.Context, name string) (string, string, error) {
	workspace, resourceID, err := parseQualityAgentChannelName(name)
	if err != nil {
		return "", "", connectErrorInvalid("%v", err)
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return "", "", connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	if !isCurrentWorkspace(workspace, workspaceID) {
		return "", "", connect.NewError(connect.CodeNotFound, errors.Errorf("workspace %q not found", common.FormatWorkspace(workspace)))
	}
	return workspaceID, resourceID, nil
}

func parseQualityAgentChannelName(name string) (string, string, error) {
	tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, qualityAgentChannelPrefix)
	if err != nil {
		return "", "", errors.Wrap(err, "invalid quality agent channel name")
	}
	return tokens[0], tokens[1], nil
}

func (s *AgentChannelService) fetchChannel(ctx context.Context, resourceID string) (*store.QualityAgentChannelMessage, error) {
	channel, err := s.store.GetQualityAgentChannelByResourceID(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if channel == nil {
		return nil, connect.NewError(connect.CodeNotFound,
			errors.Errorf("quality agent channel %q not found", resourceID))
	}
	return channel, nil
}

func (s *AgentChannelService) fetchAgent(ctx context.Context, resourceID string) (*store.QualityAgentMessage, error) {
	agent, err := s.store.GetQualityAgentByResourceID(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, connect.NewError(connect.CodeNotFound,
			errors.Errorf("quality agent %q not found", resourceID))
	}
	return agent, nil
}

func (s *AgentChannelService) callerIsAdmin(ctx context.Context) (bool, error) {
	if s.iam == nil {
		return true, nil
	}
	user, ok := GetUserFromContext(ctx)
	if !ok || user == nil {
		return false, nil
	}
	return s.iam.CheckPermission(ctx, permission.DataQualityAgentsManage, user)
}

func (s *AgentChannelService) requireAgentOwnerOrAdmin(ctx context.Context, agent *store.QualityAgentMessage) error {
	if agent == nil {
		return connect.NewError(connect.CodeNotFound, errors.New("the agent was not found"))
	}
	if agent.OwnerPrincipalID != nil && int32(currentUserID(ctx)) == *agent.OwnerPrincipalID {
		return nil
	}
	admin, err := s.callerIsAdmin(ctx)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to check the caller permission"))
	}
	if !admin {
		return connect.NewError(connect.CodePermissionDenied,
			errors.New("only the agent's owner or an administrator may manage its channel"))
	}
	return nil
}

func (*AgentChannelService) channelToV1(workspaceID string, channel *store.QualityAgentChannelMessage, identity *store.QualityAgentExternalIdentityMessage) *v1pb.QualityAgentChannel {
	if channel == nil {
		return nil
	}
	view := &v1pb.QualityAgentChannel{
		Name:         common.FormatWorkspace(workspaceID) + "/" + qualityAgentChannelPrefix + channel.ResourceID,
		Provider:     v1pb.QualityAgentChannelProvider(channel.Provider),
		DisplayName:  channel.DisplayName,
		AppId:        channel.AppID,
		HasAppSecret: channel.HasAppSecret,
		BotOpenId:    channel.BotOpenID,
		BotName:      channel.BotName,
		TenantKey:    channel.TenantKey,
		Status:       v1pb.QualityAgentChannelStatus(channel.Status),
		LastError:    channel.LastError,
		CreateTime:   timestamppb.New(channel.CreatedAt),
		UpdateTime:   timestamppb.New(channel.UpdatedAt),
	}
	if channel.AgentID > 0 {
		view.Agent = common.FormatWorkspace(workspaceID) + "/" + qualityAgentPrefix + channel.AgentResourceID
	}
	if channel.BoundBy != nil {
		view.BoundBy = common.FormatUserUID(int(*channel.BoundBy))
	}
	if channel.BoundAt != nil {
		view.BoundAt = timestamppb.New(*channel.BoundAt)
	}
	if channel.LastEventAt != nil {
		view.LastEventAt = timestamppb.New(*channel.LastEventAt)
	}
	if identity != nil {
		view.CallerLinked = true
		view.CallerDisplayName = identity.DisplayName
	}
	return view
}

func validateQualityAgentChannelCredentials(displayName, appID, secret string) (string, string, string, error) {
	displayName = strings.TrimSpace(displayName)
	if displayName == "" || len(displayName) > maxQualityAgentNameBytes {
		return "", "", "", connectErrorInvalid("a channel needs a display name (max %d bytes)", maxQualityAgentNameBytes)
	}
	appID = strings.TrimSpace(appID)
	if appID == "" || len(appID) > 200 {
		return "", "", "", connectErrorInvalid("an app id is required (max 200 bytes)")
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return "", "", "", connectErrorInvalid("an app secret is required")
	}
	if len(secret) > 512 {
		return "", "", "", connectErrorInvalid("the app secret is too long")
	}
	return displayName, appID, secret, nil
}
