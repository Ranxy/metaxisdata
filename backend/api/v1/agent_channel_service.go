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
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/component/imidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	qualityAgentChannelPrefix      = "qualityAgentChannels/"
	qualityAgentGroupBindingPrefix = "groupBindings/"
)

// AgentChannelTester checks one channel's credentials through the compiled-in
// adapter. It is an interface so the API tests never reach the network and the
// server can wire the real adapter.
type AgentChannelTester interface {
	BotInfo(ctx context.Context) (botName, botOpenID string, err error)
}

// AgentChannelTesterFactory builds a tester for one provider and app credential
// pair. The provider is chosen by the stored channel; there is no default.
type AgentChannelTesterFactory func(provider ch.Provider, appID, appSecret string) AgentChannelTester

// AgentChannelService implements AgentChannelService: channel credentials,
// agent binding, self-service identity linking and the owner's link codes.
type AgentChannelService struct {
	v1connect.UnimplementedAgentChannelServiceHandler
	store         *store.Store
	iam           PermissionChecker
	testerFactory AgentChannelTesterFactory
	metrics       *metrics.Metrics
}

// NewAgentChannelService creates the service.
func NewAgentChannelService(stores *store.Store, iamChecker PermissionChecker) *AgentChannelService {
	return &AgentChannelService{store: stores, iam: iamChecker}
}

// SetTesterFactory wires the credential test. Without it, testing a
// channel answers FailedPrecondition instead of pretending success.
func (s *AgentChannelService) SetTesterFactory(factory AgentChannelTesterFactory) {
	s.testerFactory = factory
}

// NewChannelTester builds a credential tester backed by one provider adapter
// from the channel registry. The caller chooses the provider; the test itself
// remains provider-neutral.
func NewChannelTester(provider ch.Provider, appID, appSecret string) AgentChannelTester {
	return &channelTester{provider: provider, appID: appID, appSecret: appSecret}
}

type channelTester struct {
	provider  ch.Provider
	appID     string
	appSecret string
}

func (t *channelTester) BotInfo(ctx context.Context) (string, string, error) {
	adapter, err := ch.Open(t.provider, ch.Credentials{AppID: t.appID, AppSecret: t.appSecret})
	if err != nil {
		return "", "", err
	}
	info, err := adapter.BotInfo(ctx)
	if err != nil {
		return "", "", err
	}
	return info.DisplayName, info.ChannelLocalID, nil
}

// SetMetrics wires the group-binding lifecycle counters. Nil disables
// instrumentation.
func (s *AgentChannelService) SetMetrics(m *metrics.Metrics) {
	s.metrics = m
}

// CreateQualityAgentChannel creates a disabled channel for an explicitly
// requested, compiled-in provider. It must be tested before it can be enabled.
func (s *AgentChannelService) CreateQualityAgentChannel(ctx context.Context, req *connect.Request[v1pb.CreateQualityAgentChannelRequest]) (*connect.Response[v1pb.QualityAgentChannel], error) {
	workspaceID, err := s.workspaceID(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	channel := req.Msg.GetChannel()
	if channel == nil {
		return nil, connectErrorInvalid("a channel is required")
	}
	// The v1 and store provider enums share values; the cast is the conversion,
	// as with the status and day-of-week enums.
	storeProvider := storepb.QualityAgentChannelProvider(channel.GetProvider())
	provider := agentim.ChannelProvider(storeProvider)
	if provider == "" {
		return nil, connectErrorInvalid("a channel provider is required")
	}
	if _, ok := ch.Lookup(provider); !ok {
		return nil, connectErrorInvalid("the channel provider %q is not supported by this server", provider)
	}
	storedProvider, ok := agentim.StoreChannelProvider(provider)
	if !ok {
		return nil, connectErrorInvalid("the channel provider %q is not supported by this server", provider)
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
		Provider:    storedProvider,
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
	links, err := s.store.ListImChannelLinksByPrincipal(ctx, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	response := &v1pb.ListQualityAgentChannelsResponse{}
	for _, channel := range channels {
		response.QualityAgentChannels = append(response.QualityAgentChannels, s.channelToV1(workspaceID, channel, links[channel.ID]))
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
	links, err := s.store.ListImChannelLinksByPrincipal(ctx, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(s.channelToV1(workspaceID, channel, links[channel.ID])), nil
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
	links, err := s.store.ListImChannelLinksByPrincipal(ctx, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(s.channelToV1(workspaceID, updated, links[updated.ID])), nil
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
	provider := agentim.ChannelProvider(channel.Provider)
	if provider == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("the channel has no provider configured"))
	}
	if _, ok := ch.Lookup(provider); !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.Errorf("the channel provider %q is not available on this server", provider))
	}
	tester := s.testerFactory(provider, channel.AppID, secret)
	botName, botOpenID, testErr := tester.BotInfo(ctx)
	if testErr != nil {
		_ = s.store.SetQualityAgentChannelError(ctx, channel.ID, testErr.Error())
		return nil, connect.NewError(connect.CodeUnavailable,
			errors.WithMessage(testErr, "the channel credential test failed"))
	}
	if err := s.store.SetQualityAgentChannelBotIdentity(ctx, resourceID, botOpenID, botName); err != nil {
		return nil, err
	}
	updated, err := s.fetchChannel(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	links, err := s.store.ListImChannelLinksByPrincipal(ctx, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(s.channelToV1(workspaceID, updated, links[updated.ID])), nil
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
	links, err := s.store.ListImChannelLinksByPrincipal(ctx, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(s.channelToV1(workspaceID, updated, links[updated.ID])), nil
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
	links, err := s.store.ListImChannelLinksByPrincipal(ctx, int32(currentUserID(ctx)))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(s.channelToV1(workspaceID, updated, links[updated.ID])), nil
}

// CreateQualityAgentLinkCode is the deprecated channel-scoped compatibility
// wrapper. It creates a provider-level code narrowed to this channel and issuer;
// prefer ImAccountService.CreateImLinkCode.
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
	provider := imidentity.ProviderFromChannel(channel.Provider)
	if !imidentity.SupportedProvider(provider) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("this channel's provider does not support link codes yet"))
	}
	targetChannelID := channel.ID
	created, err := s.store.CreateImLinkCode(ctx, &store.CreateImLinkCodeInput{
		WorkspaceID:     workspaceID,
		PrincipalID:     int32(currentUserID(ctx)),
		Provider:        provider,
		TargetChannelID: &targetChannelID,
		TargetIssuer:    channel.TenantKey,
	})
	if err != nil {
		if errors.Is(err, store.ErrImLinkCodeRateLimited) {
			return nil, connect.NewError(connect.CodeResourceExhausted, err)
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to create the link code"))
	}
	return connect.NewResponse(&v1pb.QualityAgentLinkCode{
		Channel:     common.FormatWorkspace(workspaceID) + "/" + qualityAgentChannelPrefix + channel.ResourceID,
		Code:        created.Code,
		ExpiresAt:   timestamppb.New(created.ExpiresAt),
		LinkCommand: "link " + created.Code,
	}), nil
}

// UnlinkQualityAgentIdentity is the deprecated channel-scoped compatibility
// wrapper. The revoke is account-level: it removes every channel alias of the
// caller's account recognized on this channel. Prefer
// ImAccountService.UnlinkImAccount.
func (s *AgentChannelService) UnlinkQualityAgentIdentity(ctx context.Context, req *connect.Request[v1pb.UnlinkQualityAgentIdentityRequest]) (*connect.Response[emptypb.Empty], error) {
	_, resourceID, err := s.channelResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	channel, err := s.fetchChannel(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if _, err := s.store.UnlinkImAccountForChannel(ctx, channel.ID, int32(currentUserID(ctx))); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to unlink the IM account"))
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

// ListQualityAgentGroupBindings lists the agent's group chat bindings. Revoked
// bindings stay out unless include_inactive asks for the history; the optional
// channel filter accepts either the channel's resource name or its bare id.
func (s *AgentChannelService) ListQualityAgentGroupBindings(ctx context.Context, req *connect.Request[v1pb.ListQualityAgentGroupBindingsRequest]) (*connect.Response[v1pb.ListQualityAgentGroupBindingsResponse], error) {
	workspaceID, agentResourceID, err := s.agentResourceID(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	agent, err := s.fetchAgent(ctx, agentResourceID)
	if err != nil {
		return nil, err
	}
	if err := s.requireAgentOwnerOrAdmin(ctx, agent); err != nil {
		return nil, err
	}
	find := &store.FindQualityAgentGroupBinding{
		AgentID:         agent.ID,
		IncludeInactive: req.Msg.GetIncludeInactive(),
	}
	if channel := strings.TrimSpace(req.Msg.GetChannel()); channel != "" {
		channelResourceID, err := s.channelFilterResourceID(ctx, channel)
		if err != nil {
			return nil, err
		}
		channel, err := s.fetchChannel(ctx, channelResourceID)
		if err != nil {
			return nil, err
		}
		find.ChannelID = &channel.ID
	}
	bindings, err := s.store.ListQualityAgentGroupBindings(ctx, find)
	if err != nil {
		return nil, err
	}
	response := &v1pb.ListQualityAgentGroupBindingsResponse{}
	for _, binding := range bindings {
		response.QualityAgentGroupBindings = append(response.QualityAgentGroupBindings, qualityAgentGroupBindingToV1(workspaceID, agent.ResourceID, binding))
	}
	return connect.NewResponse(response), nil
}

// GetQualityAgentGroupBinding reads one group chat binding.
func (s *AgentChannelService) GetQualityAgentGroupBinding(ctx context.Context, req *connect.Request[v1pb.GetQualityAgentGroupBindingRequest]) (*connect.Response[v1pb.QualityAgentGroupBinding], error) {
	workspaceID, agent, bindingResourceID, err := s.groupBindingForRequest(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	binding, err := s.store.GetQualityAgentGroupBinding(ctx, agent.ID, bindingResourceID)
	if err != nil {
		return nil, qualityAgentGroupBindingStoreError(err)
	}
	if binding == nil {
		return nil, qualityAgentGroupBindingNotFound(bindingResourceID)
	}
	return connect.NewResponse(qualityAgentGroupBindingToV1(workspaceID, agent.ResourceID, binding)), nil
}

// ApproveQualityAgentGroupBinding activates a pending binding or resumes a
// suspended one, recording the caller as the approver.
func (s *AgentChannelService) ApproveQualityAgentGroupBinding(ctx context.Context, req *connect.Request[v1pb.ApproveQualityAgentGroupBindingRequest]) (*connect.Response[v1pb.QualityAgentGroupBinding], error) {
	workspaceID, agent, bindingResourceID, err := s.groupBindingForRequest(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	updated, changed, err := s.store.ApproveQualityAgentGroupBinding(ctx, agent.ID, bindingResourceID, int32(currentUserID(ctx)))
	if err != nil {
		return nil, qualityAgentGroupBindingStoreError(err)
	}
	if updated == nil {
		return nil, qualityAgentGroupBindingNotFound(bindingResourceID)
	}
	if changed {
		s.metrics.CountAgentGroupBinding(metrics.AgentGroupBindingApproved)
	}
	if updated.Status == storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE {
		// The approval is committed; the welcome is queued under a per-binding
		// idempotency key, so a retry or the bot-added path cannot welcome the group
		// twice. A failure is returned so the caller's retry delivers the welcome.
		if err := agentim.EnqueueGroupWelcome(ctx, s.store, updated.ChannelID, agent.DisplayName, updated); err != nil {
			return nil, errors.Wrap(err, "failed to queue the group welcome")
		}
	}
	return connect.NewResponse(qualityAgentGroupBindingToV1(workspaceID, agent.ResourceID, updated)), nil
}

// UpdateQualityAgentGroupBinding applies a masked policy change. An empty mask
// names nothing to change and returns the stored binding unchanged.
func (s *AgentChannelService) UpdateQualityAgentGroupBinding(ctx context.Context, req *connect.Request[v1pb.UpdateQualityAgentGroupBindingRequest]) (*connect.Response[v1pb.QualityAgentGroupBinding], error) {
	groupBinding := req.Msg.GetGroupBinding()
	if groupBinding == nil {
		return nil, connectErrorInvalid("a group binding is required")
	}
	workspaceID, agent, bindingResourceID, err := s.groupBindingForRequest(ctx, groupBinding.GetName())
	if err != nil {
		return nil, err
	}
	update, err := parseQualityAgentGroupBindingUpdate(groupBinding, req.Msg.GetUpdateMask().GetPaths())
	if err != nil {
		return nil, err
	}
	if update == nil {
		current, err := s.store.GetQualityAgentGroupBinding(ctx, agent.ID, bindingResourceID)
		if err != nil {
			return nil, qualityAgentGroupBindingStoreError(err)
		}
		if current == nil {
			return nil, qualityAgentGroupBindingNotFound(bindingResourceID)
		}
		return connect.NewResponse(qualityAgentGroupBindingToV1(workspaceID, agent.ResourceID, current)), nil
	}
	updated, err := s.store.UpdateQualityAgentGroupBinding(ctx, agent.ID, bindingResourceID, update)
	if err != nil {
		return nil, qualityAgentGroupBindingStoreError(err)
	}
	if updated == nil {
		return nil, qualityAgentGroupBindingNotFound(bindingResourceID)
	}
	return connect.NewResponse(qualityAgentGroupBindingToV1(workspaceID, agent.ResourceID, updated)), nil
}

// SuspendQualityAgentGroupBinding pauses a live binding; messages are no longer
// stored or processed and queued outbound replies are cancelled.
func (s *AgentChannelService) SuspendQualityAgentGroupBinding(ctx context.Context, req *connect.Request[v1pb.SuspendQualityAgentGroupBindingRequest]) (*connect.Response[v1pb.QualityAgentGroupBinding], error) {
	workspaceID, agent, bindingResourceID, err := s.groupBindingForRequest(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	updated, changed, err := s.store.SuspendQualityAgentGroupBinding(ctx, agent.ID, bindingResourceID)
	if err != nil {
		return nil, qualityAgentGroupBindingStoreError(err)
	}
	if updated == nil {
		return nil, qualityAgentGroupBindingNotFound(bindingResourceID)
	}
	if changed {
		s.metrics.CountAgentGroupBinding(metrics.AgentGroupBindingSuspended)
	}
	return connect.NewResponse(qualityAgentGroupBindingToV1(workspaceID, agent.ResourceID, updated)), nil
}

// RevokeQualityAgentGroupBinding ends a binding: the room is archived and the bot
// must be added again to bind the chat anew.
func (s *AgentChannelService) RevokeQualityAgentGroupBinding(ctx context.Context, req *connect.Request[v1pb.RevokeQualityAgentGroupBindingRequest]) (*connect.Response[v1pb.QualityAgentGroupBinding], error) {
	workspaceID, agent, bindingResourceID, err := s.groupBindingForRequest(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	updated, changed, err := s.store.RevokeQualityAgentGroupBinding(ctx, agent.ID, bindingResourceID)
	if err != nil {
		return nil, qualityAgentGroupBindingStoreError(err)
	}
	if updated == nil {
		return nil, qualityAgentGroupBindingNotFound(bindingResourceID)
	}
	if changed {
		s.metrics.CountAgentGroupBinding(metrics.AgentGroupBindingRevoked)
	}
	return connect.NewResponse(qualityAgentGroupBindingToV1(workspaceID, agent.ResourceID, updated)), nil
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

func parseQualityAgentGroupBindingName(name string) (string, string, string, error) {
	tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, qualityAgentPrefix, qualityAgentGroupBindingPrefix)
	if err != nil {
		return "", "", "", errors.Wrap(err, "invalid quality agent group binding name")
	}
	return tokens[0], tokens[1], tokens[2], nil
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
	return requireQualityAgentOwnerOrAdmin(ctx, s.iam, agent,
		"only the agent's owner or an administrator may manage its channel")
}

// requireQualityAgentOwnerOrAdmin is the owner-or-admin gate shared by the channel
// and room-view services. agents.get is a workspace baseline permission, so the ACL
// interceptor alone cannot express "owner of this row"; an ownerless agent (no owner
// or a deleted one) is open only to administrators. A nil iam disables IAM for
// internal callers and focused tests, the same way callerIsAdmin does.
func requireQualityAgentOwnerOrAdmin(ctx context.Context, iam PermissionChecker, agent *store.QualityAgentMessage, denied string) error {
	if agent == nil {
		return connect.NewError(connect.CodeNotFound, errors.New("the agent was not found"))
	}
	if agent.OwnerPrincipalID != nil && int32(currentUserID(ctx)) == *agent.OwnerPrincipalID {
		return nil
	}
	admin := iam == nil
	if iam != nil {
		if user, ok := GetUserFromContext(ctx); ok && user != nil {
			granted, err := iam.CheckPermission(ctx, permission.DataQualityAgentsManage, user)
			if err != nil {
				return connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to check the caller permission"))
			}
			admin = granted
		}
	}
	if !admin {
		return connect.NewError(connect.CodePermissionDenied, errors.New(denied))
	}
	return nil
}

// agentResourceID resolves an agent parent name to the canonical workspace and the
// agent resource id.
func (s *AgentChannelService) agentResourceID(ctx context.Context, name string) (string, string, error) {
	workspace, resourceID, err := parseQualityAgentName(name)
	if err != nil {
		return "", "", connectErrorInvalid("%v", err)
	}
	workspaceID, err := resolveQualityAgentWorkspace(ctx, s.store, workspace)
	if err != nil {
		return "", "", err
	}
	return workspaceID, resourceID, nil
}

// resolveQualityAgentWorkspace validates the workspace segment of an agent-family
// resource name and returns the deployment's workspace id. "workspaces/-" is
// resolved to it as well, matching the agent family's wildcard handling.
func resolveQualityAgentWorkspace(ctx context.Context, stores *store.Store, workspace string) (string, error) {
	workspaceID, err := stores.GetWorkspaceID(ctx)
	if err != nil {
		return "", connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	if workspace != "-" && !isCurrentWorkspace(workspace, workspaceID) {
		return "", connect.NewError(connect.CodeNotFound, errors.Errorf("workspace %q not found", common.FormatWorkspace(workspace)))
	}
	return workspaceID, nil
}

// groupBindingForRequest parses a group binding name, proves its workspace and
// agent, and enforces the owner-or-admin rule.
func (s *AgentChannelService) groupBindingForRequest(ctx context.Context, name string) (string, *store.QualityAgentMessage, string, error) {
	workspace, agentResourceID, bindingResourceID, err := parseQualityAgentGroupBindingName(name)
	if err != nil {
		return "", nil, "", connectErrorInvalid("%v", err)
	}
	workspaceID, err := resolveQualityAgentWorkspace(ctx, s.store, workspace)
	if err != nil {
		return "", nil, "", err
	}
	agent, err := s.fetchAgent(ctx, agentResourceID)
	if err != nil {
		return "", nil, "", err
	}
	if err := s.requireAgentOwnerOrAdmin(ctx, agent); err != nil {
		return "", nil, "", err
	}
	return workspaceID, agent, bindingResourceID, nil
}

// channelFilterResourceID accepts the channel filter as a full channel resource
// name or as its bare resource id.
func (s *AgentChannelService) channelFilterResourceID(ctx context.Context, channel string) (string, error) {
	channel = strings.TrimSpace(channel)
	if strings.Contains(channel, "/") {
		_, resourceID, err := s.channelResourceID(ctx, channel)
		if err != nil {
			return "", err
		}
		return resourceID, nil
	}
	return channel, nil
}

func qualityAgentGroupBindingNotFound(resourceID string) error {
	return connect.NewError(connect.CodeNotFound, errors.Errorf("quality agent group binding %q not found", resourceID))
}

// qualityAgentGroupBindingStoreError maps the store's lifecycle conflicts onto
// FailedPrecondition: a revoked binding cannot be approved, updated or suspended.
func qualityAgentGroupBindingStoreError(err error) error {
	if err == nil {
		return nil
	}
	switch common.ErrorCode(err) {
	case common.Conflict:
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case common.NotFound:
		return connect.NewError(connect.CodeNotFound, err)
	case common.Invalid:
		return connect.NewError(connect.CodeInvalidArgument, err)
	default:
		return err
	}
}

// parseQualityAgentGroupBindingUpdate validates the masked policy update of one
// group binding. Nil means the mask named nothing to change; the caller returns the
// stored binding unchanged. READ_ONLY and COLLABORATE are both accepted.
func parseQualityAgentGroupBindingUpdate(binding *v1pb.QualityAgentGroupBinding, paths []string) (*store.UpdateQualityAgentGroupBindingInput, error) {
	if binding == nil {
		return nil, connectErrorInvalid("a group binding is required")
	}
	update := &store.UpdateQualityAgentGroupBindingInput{}
	for _, path := range paths {
		switch path {
		case "policy":
			policy, err := qualityAgentGroupBindingPolicyFromV1(binding.GetPolicy())
			if err != nil {
				return nil, err
			}
			update.Policy = &policy
		case "wake_policy":
			wakePolicy, err := qualityAgentGroupBindingWakePolicyFromV1(binding.GetWakePolicy())
			if err != nil {
				return nil, err
			}
			update.WakePolicy = &wakePolicy
		case "storage_policy":
			storagePolicy, err := qualityAgentGroupBindingStoragePolicyFromV1(binding.GetStoragePolicy())
			if err != nil {
				return nil, err
			}
			update.StoragePolicy = &storagePolicy
		case "allow_guests":
			allowGuests := binding.GetAllowGuests()
			update.AllowGuests = &allowGuests
		default:
			return nil, connectErrorInvalid("unsupported update mask path %q", path)
		}
	}
	if update.Policy == nil && update.WakePolicy == nil && update.StoragePolicy == nil && update.AllowGuests == nil {
		return nil, nil
	}
	return update, nil
}

func qualityAgentGroupBindingPolicyFromV1(value v1pb.QualityAgentConversationPolicy) (storepb.QualityAgentConversationBindingPolicy, error) {
	switch value {
	case v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_READ_ONLY:
		return storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_READ_ONLY, nil
	case v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_COLLABORATE:
		return storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_COLLABORATE, nil
	case v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_UNSPECIFIED:
		return 0, connectErrorInvalid("a policy is required")
	default:
		return 0, connectErrorInvalid("unknown conversation policy")
	}
}

func qualityAgentGroupBindingWakePolicyFromV1(value v1pb.QualityAgentConversationWakePolicy) (storepb.QualityAgentConversationWakePolicy, error) {
	switch value {
	case v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL:
		return storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL, nil
	case v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_OWNER_ALL:
		return storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_OWNER_ALL, nil
	case v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY:
		return storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY, nil
	case v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_UNSPECIFIED:
		return 0, connectErrorInvalid("a wake policy is required")
	default:
		return 0, connectErrorInvalid("unknown wake policy")
	}
}

func qualityAgentGroupBindingStoragePolicyFromV1(value v1pb.QualityAgentConversationStoragePolicy) (storepb.QualityAgentConversationStoragePolicy, error) {
	switch value {
	case v1pb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_FULL_ROOM:
		return storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_FULL_ROOM, nil
	case v1pb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY:
		return storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY, nil
	case v1pb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_UNSPECIFIED:
		return 0, connectErrorInvalid("a storage policy is required")
	default:
		return 0, connectErrorInvalid("unknown storage policy")
	}
}

func (*AgentChannelService) channelToV1(workspaceID string, channel *store.QualityAgentChannelMessage, link *store.ImChannelLink) *v1pb.QualityAgentChannel {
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
	if link != nil {
		view.CallerLinked = true
		view.CallerDisplayName = link.DisplayName
	}
	return view
}

// qualityAgentResourceName renders an agent resource name.
func qualityAgentResourceName(workspaceID, agentResourceID string) string {
	return common.FormatWorkspace(workspaceID) + "/" + qualityAgentPrefix + agentResourceID
}

// qualityAgentGroupBindingName renders a group binding resource name.
func qualityAgentGroupBindingName(workspaceID, agentResourceID, bindingResourceID string) string {
	return qualityAgentResourceName(workspaceID, agentResourceID) + "/" + qualityAgentGroupBindingPrefix + bindingResourceID
}

// qualityAgentGroupBindingToV1 renders one group binding. A p2p binding (carried by
// the owner direct message) is not addressable as a group binding, so its Name stays
// empty while the chat and policy fields remain visible.
func qualityAgentGroupBindingToV1(workspaceID, agentResourceID string, binding *store.QualityAgentGroupBindingMessage) *v1pb.QualityAgentGroupBinding {
	if binding == nil {
		return nil
	}
	view := &v1pb.QualityAgentGroupBinding{
		Agent:              qualityAgentResourceName(workspaceID, agentResourceID),
		ChannelDisplayName: binding.ChannelDisplay,
		ChatId:             binding.ChatID,
		ChatTitle:          binding.ChatTitle,
		ChatMode:           binding.ChatMode,
		ChatType:           binding.ChatType,
		Status:             v1pb.QualityAgentConversationBindingStatus(binding.Status),
		Policy:             v1pb.QualityAgentConversationPolicy(binding.Policy),
		WakePolicy:         v1pb.QualityAgentConversationWakePolicy(binding.WakePolicy),
		StoragePolicy:      v1pb.QualityAgentConversationStoragePolicy(binding.StoragePolicy),
		AllowGuests:        binding.AllowGuests,
		AddedByExternalId:  binding.AddedByExternalID,
		CreateTime:         timestamppb.New(binding.CreatedAt),
		UpdateTime:         timestamppb.New(binding.UpdatedAt),
	}
	if binding.ResourceID != "" {
		view.Name = qualityAgentGroupBindingName(workspaceID, agentResourceID, binding.ResourceID)
	}
	if binding.ChannelResourceID != "" {
		view.Channel = common.FormatWorkspace(workspaceID) + "/" + qualityAgentChannelPrefix + binding.ChannelResourceID
	}
	if binding.ApprovedBy != nil && *binding.ApprovedBy > 0 {
		view.ApprovedBy = common.FormatUserUID(int(*binding.ApprovedBy))
	}
	if binding.ApprovedAt != nil {
		view.ApprovedAt = timestamppb.New(*binding.ApprovedAt)
	}
	if binding.ExpiresAt != nil {
		view.ExpiresAt = timestamppb.New(*binding.ExpiresAt)
	}
	if binding.LastEventAt != nil {
		view.LastEventAt = timestamppb.New(*binding.LastEventAt)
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

var _ agentim.GroupBindingNotifier = (*DataQualityService)(nil)

// NotifyQualityAgentGroupBinding tells an agent's owner that a bound group chat
// awaits approval or was suspended or revoked. It is the product side of
// agentim.GroupBindingNotifier; a missing notifier or owner is a no-op so a channel
// lifecycle event never fails on an inbox write.
func (s *DataQualityService) NotifyQualityAgentGroupBinding(ctx context.Context, notice agentim.GroupBindingNotice) error {
	if s.notifier == nil || notice.AgentID <= 0 {
		return nil
	}
	agent, err := s.store.GetQualityAgentByID(ctx, notice.AgentID)
	if err != nil {
		return errors.Wrap(err, "failed to read the quality agent")
	}
	if agent == nil {
		return nil
	}
	ownerID := notice.OwnerPrincipalID
	if ownerID <= 0 && agent.OwnerPrincipalID != nil {
		ownerID = *agent.OwnerPrincipalID
	}
	if ownerID <= 0 {
		return nil
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	return s.notifier.SendQualityAgentGroupBinding(ctx, ownerID,
		qualityAgentGroupBindingNoticeDedupeKey(notice),
		qualityAgentGroupBindingNoticeDetail(workspaceID, agent, notice))
}

// qualityAgentGroupBindingNoticeDetail builds the stored payload of one group
// binding notice. BindingResourceID is the bare store resource id; a full resource
// name is accepted as well and kept verbatim.
func qualityAgentGroupBindingNoticeDetail(workspaceID string, agent *store.QualityAgentMessage, notice agentim.GroupBindingNotice) *storepb.QualityAgentGroupBindingDetail {
	agentName := qualityAgentResourceName(workspaceID, agent.ResourceID)
	binding := strings.TrimSpace(notice.BindingResourceID)
	groupBinding := ""
	if binding != "" {
		if strings.HasPrefix(binding, common.WorkspacePrefix) {
			groupBinding = binding
		} else {
			groupBinding = qualityAgentGroupBindingName(workspaceID, agent.ResourceID, binding)
		}
	}
	displayName := strings.TrimSpace(notice.AgentName)
	if displayName == "" {
		displayName = agent.DisplayName
	}
	return &storepb.QualityAgentGroupBindingDetail{
		Agent:        agentName,
		AgentName:    displayName,
		GroupBinding: groupBinding,
		ChatTitle:    notice.ChatTitle,
		State:        strings.TrimSpace(notice.State),
		Reason:       strings.TrimSpace(notice.Reason),
	}
}

// qualityAgentGroupBindingNoticeDedupeKey makes one notice per binding state
// transition: a repeated reconcile pass carrying the same transition is suppressed
// by the notification's dedupe key, while a later transition (pending -> active ->
// revoked) writes its own message.
func qualityAgentGroupBindingNoticeDedupeKey(notice agentim.GroupBindingNotice) string {
	return "dqagent:group-binding:" + strings.TrimSpace(notice.BindingResourceID) + ":" +
		strings.TrimSpace(notice.State) + ":" + strings.TrimSpace(notice.Reason)
}
