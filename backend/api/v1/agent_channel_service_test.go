package v1

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestValidateQualityAgentChannelCredentials(t *testing.T) {
	t.Parallel()

	displayName, appID, secret, err := validateQualityAgentChannelCredentials(" Feishu ", " cli_1 ", " s3cret ")
	require.NoError(t, err)
	require.Equal(t, "Feishu", displayName)
	require.Equal(t, "cli_1", appID)
	require.Equal(t, "s3cret", secret)

	for _, testCase := range []struct {
		name, display, app, secret string
	}{
		{"no name", "", "cli_1", "s"},
		{"no app", "Feishu", "", "s"},
		{"no secret", "Feishu", "cli_1", " "},
	} {
		_, _, _, err := validateQualityAgentChannelCredentials(testCase.display, testCase.app, testCase.secret)
		require.Error(t, err, testCase.name)
	}
}

func TestParseQualityAgentChannelName(t *testing.T) {
	t.Parallel()

	workspace, id, err := parseQualityAgentChannelName("workspaces/ws-1/qualityAgentChannels/ch-1")
	require.NoError(t, err)
	require.Equal(t, "ws-1", workspace)
	require.Equal(t, "ch-1", id)
	_, _, err = parseQualityAgentChannelName("workspaces/ws-1/qualityAgents/a")
	require.Error(t, err)
}

func TestQualityAgentChannelViewIsWriteOnlyAndCarriesBinding(t *testing.T) {
	t.Parallel()

	now := time.Unix(1000, 0).UTC()
	boundBy, owner := int32(7), int32(9)
	service := NewAgentChannelService(nil, nil)
	view := service.channelToV1("ws-1", &store.QualityAgentChannelMessage{
		ResourceID:      "ch-1",
		DisplayName:     "Feishu app",
		AppID:           "cli_1",
		HasAppSecret:    true,
		BotOpenID:       "ou_bot",
		BotName:         "Bot",
		TenantKey:       "tenant",
		Status:          storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED,
		AgentID:         5,
		AgentResourceID: "agent-1",
		BoundBy:         &boundBy,
		BoundAt:         &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}, &store.ExternalChannelLink{
		PrincipalID: owner,
		DisplayName: "Owner",
	})
	require.Equal(t, "workspaces/ws-1/qualityAgentChannels/ch-1", view.GetName())
	require.True(t, view.GetHasAppSecret())
	require.Equal(t, "workspaces/ws-1/qualityAgents/agent-1", view.GetAgent())
	require.Equal(t, "users/7", view.GetBoundBy())
	require.True(t, view.GetCallerLinked())
	require.Equal(t, "Owner", view.GetCallerDisplayName())
	require.Equal(t, v1pb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED, view.GetStatus())
	require.Equal(t, timestamppb.New(now), view.GetBoundAt())
}

func TestConvertQualityAgentOwnershipNotification(t *testing.T) {
	t.Parallel()

	notification := &storepb.Notification{
		Type:     storepb.NotificationType_NOTIFICATION_TYPE_QUALITY_AGENT_OWNERSHIP,
		Severity: storepb.NotificationSeverity_NOTIFICATION_SEVERITY_INFO,
		Detail: &storepb.Notification_QualityAgentOwnership{
			QualityAgentOwnership: &storepb.QualityAgentOwnershipDetail{
				Agent:             "workspaces/ws/qualityAgents/a",
				AgentName:         "Agent",
				PreviousOwnerName: "Old",
				NewOwnerName:      "New",
			},
		},
	}
	view := convertToV1Notification(notification, "ws")
	require.Equal(t, v1pb.NotificationType_NOTIFICATION_TYPE_QUALITY_AGENT_OWNERSHIP, view.GetType())
	require.NotNil(t, view.GetQualityAgentOwnership())
	require.Equal(t, "Agent", view.GetQualityAgentOwnership().GetAgentName())
	require.Equal(t, "Old", view.GetQualityAgentOwnership().GetPreviousOwnerName())
	require.Equal(t, "New", view.GetQualityAgentOwnership().GetNewOwnerName())
}

func TestQualityAgentIMSwitchesResolveFromTheWorkspaceSetting(t *testing.T) {
	t.Parallel()

	resolved := resolveDataQualitySetting(&storepb.WorkspaceProfileSetting{
		DataQuality: &storepb.DataQualitySetting{
			QualityAgentImEnabled: true,
			FeishuGuestReadOnly:   true, //nolint:staticcheck // legacy dual-read
		},
	})
	converted := convertDataQualitySetting(resolved)
	require.True(t, converted.GetQualityAgentImEnabled())
	require.True(t, converted.GetFeishuGuestReadOnly())
	require.True(t, converted.GetImGuestReadOnly(), "the legacy Feishu field maps to the neutral switch too")

	defaults := convertDataQualitySetting(resolveDataQualitySetting(&storepb.WorkspaceProfileSetting{}))
	require.False(t, defaults.GetQualityAgentImEnabled())
	require.False(t, defaults.GetFeishuGuestReadOnly())
	require.False(t, defaults.GetImGuestReadOnly())
}

func TestParseQualityAgentGroupBindingName(t *testing.T) {
	t.Parallel()

	workspace, agentID, bindingID, err := parseQualityAgentGroupBindingName("workspaces/ws-1/qualityAgents/a-1/groupBindings/gb-1")
	require.NoError(t, err)
	require.Equal(t, "ws-1", workspace)
	require.Equal(t, "a-1", agentID)
	require.Equal(t, "gb-1", bindingID)

	_, _, _, err = parseQualityAgentGroupBindingName("workspaces/ws-1/qualityAgents/a-1")
	require.Error(t, err)
	_, _, _, err = parseQualityAgentGroupBindingName("workspaces/ws-1/qualityAgents/a-1/groupBindings")
	require.Error(t, err)
}

func TestQualityAgentGroupBindingToV1(t *testing.T) {
	t.Parallel()

	now := time.Unix(1000, 0).UTC()
	approvedAt := now.Add(time.Minute)
	expiresAt := now.Add(time.Hour)
	lastEventAt := now.Add(2 * time.Minute)
	approvedBy := int32(9)
	binding := &store.QualityAgentGroupBindingMessage{
		ID:                5,
		ResourceID:        "gb-1",
		AgentID:           3,
		ChannelID:         4,
		ChannelResourceID: "ch-1",
		ChannelDisplay:    "Feishu app",
		ConversationID:    6,
		ChatID:            "oc_1",
		ChatTitle:         "Data team",
		ChatMode:          "group",
		ChatType:          "group",
		TenantKey:         "tenant",
		Status:            storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE,
		Policy:            storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_READ_ONLY,
		WakePolicy:        storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY,
		StoragePolicy:     storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_FULL_ROOM,
		AllowGuests:       true,
		AddedByExternalID: "ou_1",
		ApprovedBy:        &approvedBy,
		ApprovedAt:        &approvedAt,
		ExpiresAt:         &expiresAt,
		LastEventAt:       &lastEventAt,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	view := qualityAgentGroupBindingToV1("ws-1", "a-1", binding)
	require.Equal(t, "workspaces/ws-1/qualityAgents/a-1/groupBindings/gb-1", view.GetName())
	require.Equal(t, "workspaces/ws-1/qualityAgents/a-1", view.GetAgent())
	require.Equal(t, "workspaces/ws-1/qualityAgentChannels/ch-1", view.GetChannel())
	require.Equal(t, "Feishu app", view.GetChannelDisplayName())
	require.Equal(t, "oc_1", view.GetChatId())
	require.Equal(t, "Data team", view.GetChatTitle())
	require.Equal(t, "group", view.GetChatMode())
	require.Equal(t, "group", view.GetChatType())
	require.Equal(t, v1pb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, view.GetStatus())
	require.Equal(t, v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_READ_ONLY, view.GetPolicy())
	require.Equal(t, v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY, view.GetWakePolicy())
	require.Equal(t, v1pb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_FULL_ROOM, view.GetStoragePolicy())
	require.True(t, view.GetAllowGuests())
	require.Equal(t, "ou_1", view.GetAddedByExternalId())
	require.Equal(t, "users/9", view.GetApprovedBy())
	require.Equal(t, timestamppb.New(approvedAt), view.GetApprovedAt())
	require.Equal(t, timestamppb.New(expiresAt), view.GetExpiresAt())
	require.Equal(t, timestamppb.New(lastEventAt), view.GetLastEventAt())
	require.Equal(t, timestamppb.New(now), view.GetCreateTime())
	require.Equal(t, timestamppb.New(now), view.GetUpdateTime())

	// A p2p binding backs the owner direct message: it has no resource name, but the
	// chat and policy remain visible.
	p2p := qualityAgentGroupBindingToV1("ws-1", "a-1", &store.QualityAgentGroupBindingMessage{
		ChatID:    "oc_dm",
		ChatType:  "p2p",
		Status:    storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE,
		CreatedAt: now,
		UpdatedAt: now,
	})
	require.Empty(t, p2p.GetName())
	require.Equal(t, "workspaces/ws-1/qualityAgents/a-1", p2p.GetAgent())
	require.Equal(t, "oc_dm", p2p.GetChatId())
	require.Equal(t, "p2p", p2p.GetChatType())
	require.Empty(t, p2p.GetChannel())
	require.Empty(t, p2p.GetApprovedBy())
	require.Nil(t, p2p.GetApprovedAt())
	require.Nil(t, qualityAgentGroupBindingToV1("ws-1", "a-1", nil))
}

func TestQualityAgentGroupBindingUpdateValidation(t *testing.T) {
	t.Parallel()

	t.Run("an empty mask changes nothing", func(t *testing.T) {
		t.Parallel()
		update, err := parseQualityAgentGroupBindingUpdate(&v1pb.QualityAgentGroupBinding{}, nil)
		require.NoError(t, err)
		require.Nil(t, update)
	})
	t.Run("read only policy", func(t *testing.T) {
		t.Parallel()
		update, err := parseQualityAgentGroupBindingUpdate(&v1pb.QualityAgentGroupBinding{
			Policy: v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_READ_ONLY,
		}, []string{"policy"})
		require.NoError(t, err)
		require.NotNil(t, update.Policy)
		require.Equal(t, storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_READ_ONLY, *update.Policy)
	})
	t.Run("collaboration is accepted", func(t *testing.T) {
		t.Parallel()
		update, err := parseQualityAgentGroupBindingUpdate(&v1pb.QualityAgentGroupBinding{
			Policy: v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_COLLABORATE,
		}, []string{"policy"})
		require.NoError(t, err)
		require.NotNil(t, update.Policy)
		require.Equal(t, storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_COLLABORATE, *update.Policy)
	})
	t.Run("policy is required", func(t *testing.T) {
		t.Parallel()
		_, err := parseQualityAgentGroupBindingUpdate(&v1pb.QualityAgentGroupBinding{}, []string{"policy"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
	t.Run("wake policy", func(t *testing.T) {
		t.Parallel()
		for value, want := range map[v1pb.QualityAgentConversationWakePolicy]storepb.QualityAgentConversationWakePolicy{
			v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL:          storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL,
			v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_OWNER_ALL:    storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_OWNER_ALL,
			v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY: storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY,
		} {
			update, err := parseQualityAgentGroupBindingUpdate(&v1pb.QualityAgentGroupBinding{WakePolicy: value}, []string{"wake_policy"})
			require.NoError(t, err, value.String())
			require.Equal(t, want, *update.WakePolicy, value.String())
		}
		_, err := parseQualityAgentGroupBindingUpdate(&v1pb.QualityAgentGroupBinding{}, []string{"wake_policy"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
	t.Run("storage policy", func(t *testing.T) {
		t.Parallel()
		for value, want := range map[v1pb.QualityAgentConversationStoragePolicy]storepb.QualityAgentConversationStoragePolicy{
			v1pb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_FULL_ROOM:     storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_FULL_ROOM,
			v1pb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY: storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY,
		} {
			update, err := parseQualityAgentGroupBindingUpdate(&v1pb.QualityAgentGroupBinding{StoragePolicy: value}, []string{"storage_policy"})
			require.NoError(t, err, value.String())
			require.Equal(t, want, *update.StoragePolicy, value.String())
		}
		_, err := parseQualityAgentGroupBindingUpdate(&v1pb.QualityAgentGroupBinding{}, []string{"storage_policy"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
	t.Run("allow guests can be turned off", func(t *testing.T) {
		t.Parallel()
		update, err := parseQualityAgentGroupBindingUpdate(&v1pb.QualityAgentGroupBinding{AllowGuests: false}, []string{"allow_guests"})
		require.NoError(t, err)
		require.NotNil(t, update.AllowGuests)
		require.False(t, *update.AllowGuests)
	})
	t.Run("unknown path", func(t *testing.T) {
		t.Parallel()
		_, err := parseQualityAgentGroupBindingUpdate(&v1pb.QualityAgentGroupBinding{}, []string{"chat_title"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
	t.Run("multiple paths", func(t *testing.T) {
		t.Parallel()
		update, err := parseQualityAgentGroupBindingUpdate(&v1pb.QualityAgentGroupBinding{
			Policy:        v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_READ_ONLY,
			WakePolicy:    v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_OWNER_ALL,
			StoragePolicy: v1pb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY,
			AllowGuests:   true,
		}, []string{"policy", "wake_policy", "storage_policy", "allow_guests"})
		require.NoError(t, err)
		require.NotNil(t, update.Policy)
		require.NotNil(t, update.WakePolicy)
		require.NotNil(t, update.StoragePolicy)
		require.NotNil(t, update.AllowGuests)
		require.True(t, *update.AllowGuests)
	})
}

// A revoked binding cannot be approved, updated or suspended; the store reports that
// as a lifecycle conflict, which the API answers as FailedPrecondition rather than
// letting the generic mapper turn it into AlreadyExists.
func TestQualityAgentGroupBindingStoreError(t *testing.T) {
	t.Parallel()

	require.Nil(t, qualityAgentGroupBindingStoreError(nil))
	require.Equal(t, connect.CodeFailedPrecondition,
		connect.CodeOf(qualityAgentGroupBindingStoreError(common.Errorf(common.Conflict, "revoked"))))
	require.Equal(t, connect.CodeNotFound,
		connect.CodeOf(qualityAgentGroupBindingStoreError(common.Errorf(common.NotFound, "missing"))))
	require.Equal(t, connect.CodeInvalidArgument,
		connect.CodeOf(qualityAgentGroupBindingStoreError(common.Errorf(common.Invalid, "bad"))))
	internal := common.Errorf(common.Internal, "boom")
	require.Equal(t, internal, qualityAgentGroupBindingStoreError(internal),
		"an unexpected store error passes through for the error-mapping interceptor")
}

func TestRequireQualityAgentOwnerOrAdmin(t *testing.T) {
	t.Parallel()

	member := &fakeChecker{}
	admin := &fakeChecker{granted: map[permission.Permission]bool{permission.DataQualityAgentsManage: true}}
	ctxFor := func(id int) context.Context {
		return context.WithValue(context.Background(), common.UserContextKey, &store.UserMessage{ID: id})
	}
	owner := int32(7)
	owned := &store.QualityAgentMessage{ID: 1, OwnerPrincipalID: &owner}
	ownerless := &store.QualityAgentMessage{ID: 2}

	t.Run("the owner passes without the manage permission", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, NewAgentChannelService(nil, member).requireAgentOwnerOrAdmin(ctxFor(7), owned))
		require.NoError(t, NewQualityAgentImService(nil, member).requireAgentOwnerOrAdmin(ctxFor(7), owned))
	})
	t.Run("a non-owner member is refused", func(t *testing.T) {
		t.Parallel()
		err := NewAgentChannelService(nil, member).requireAgentOwnerOrAdmin(ctxFor(8), owned)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		err = NewQualityAgentImService(nil, member).requireAgentOwnerOrAdmin(ctxFor(8), owned)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	})
	t.Run("an administrator acts on another owner's agent", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, NewAgentChannelService(nil, admin).requireAgentOwnerOrAdmin(ctxFor(8), owned))
		require.NoError(t, NewQualityAgentImService(nil, admin).requireAgentOwnerOrAdmin(ctxFor(8), owned))
	})
	t.Run("an ownerless agent is administrator only", func(t *testing.T) {
		t.Parallel()
		err := NewAgentChannelService(nil, member).requireAgentOwnerOrAdmin(ctxFor(7), ownerless)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		require.NoError(t, NewAgentChannelService(nil, admin).requireAgentOwnerOrAdmin(ctxFor(8), ownerless))
		require.NoError(t, NewQualityAgentImService(nil, admin).requireAgentOwnerOrAdmin(ctxFor(8), ownerless))
	})
	t.Run("a checker failure is an internal error", func(t *testing.T) {
		t.Parallel()
		failing := &fakeChecker{err: common.Errorf(common.Internal, "boom")}
		err := NewAgentChannelService(nil, failing).requireAgentOwnerOrAdmin(ctxFor(8), owned)
		require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	})
	t.Run("a nil iam disables the check", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, NewAgentChannelService(nil, nil).requireAgentOwnerOrAdmin(ctxFor(8), owned))
		require.NoError(t, NewQualityAgentImService(nil, nil).requireAgentOwnerOrAdmin(ctxFor(8), owned))
	})
}

func TestQualityAgentGroupBindingNoticeDetailAndDedupeKey(t *testing.T) {
	t.Parallel()

	agent := &store.QualityAgentMessage{ResourceID: "a-1", DisplayName: "Agent A"}
	notice := agentim.GroupBindingNotice{
		AgentID:           3,
		AgentName:         "Agent A",
		BindingResourceID: "gb-1",
		ChatTitle:         "Data team",
		State:             " pending ",
		Reason:            " awaiting_approval ",
	}
	detail := qualityAgentGroupBindingNoticeDetail("ws-1", agent, notice)
	require.Equal(t, "workspaces/ws-1/qualityAgents/a-1", detail.GetAgent())
	require.Equal(t, "Agent A", detail.GetAgentName())
	require.Equal(t, "workspaces/ws-1/qualityAgents/a-1/groupBindings/gb-1", detail.GetGroupBinding())
	require.Equal(t, "Data team", detail.GetChatTitle())
	require.Equal(t, "pending", detail.GetState())
	require.Equal(t, "awaiting_approval", detail.GetReason())
	require.Equal(t, "dqagent:group-binding:gb-1:pending:awaiting_approval", qualityAgentGroupBindingNoticeDedupeKey(notice))

	// A full resource name is kept verbatim, and a missing display name falls back
	// to the agent's own name.
	full := qualityAgentGroupBindingNoticeDetail("ws-1", agent, agentim.GroupBindingNotice{
		AgentName:         "",
		BindingResourceID: "workspaces/ws-1/qualityAgents/a-1/groupBindings/gb-1",
		State:             "revoked",
		Reason:            "removed",
	})
	require.Equal(t, "workspaces/ws-1/qualityAgents/a-1/groupBindings/gb-1", full.GetGroupBinding())
	require.Equal(t, "Agent A", full.GetAgentName())
	require.NotEqual(t, qualityAgentGroupBindingNoticeDedupeKey(notice), qualityAgentGroupBindingNoticeDedupeKey(agentim.GroupBindingNotice{
		BindingResourceID: "gb-1",
		State:             "revoked",
		Reason:            "removed",
	}), "a later transition is a new notice")

	empty := qualityAgentGroupBindingNoticeDetail("ws-1", agent, agentim.GroupBindingNotice{})
	require.Empty(t, empty.GetGroupBinding())
}

// Notices are best effort: with no notifier or no agent there is nothing to deliver
// and no store query to run.
func TestNotifyQualityAgentGroupBindingIsNoopWithoutNotifierOrAgent(t *testing.T) {
	t.Parallel()

	service := &DataQualityService{}
	require.NoError(t, service.NotifyQualityAgentGroupBinding(context.Background(), agentim.GroupBindingNotice{}))
	require.NoError(t, service.NotifyQualityAgentGroupBinding(context.Background(), agentim.GroupBindingNotice{AgentID: 5}))
}
