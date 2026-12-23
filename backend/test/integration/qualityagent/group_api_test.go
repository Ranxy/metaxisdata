//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	apiv1 "github.com/Ranxy/metaxisdata/backend/api/v1"
	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/component/notification"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// TestQualityAgentGroupBindingAndConversationAPI exercises the B3 group APIs
// over HTTP: owner-or-admin access, binding lifecycle and policy validation,
// read-only conversations and room messages, the dual guest switch and the
// pending-binding notification.
func TestQualityAgentGroupBindingAndConversationAPI(t *testing.T) {
	ctx := context.Background()
	fixture := newGroupFixture(t)
	httpClient := &http.Client{Timeout: 30 * time.Second}
	channels := v1connect.NewAgentChannelServiceClient(httpClient, testEnv.BaseURL)
	im := v1connect.NewQualityAgentImServiceClient(httpClient, testEnv.BaseURL)
	notifications := v1connect.NewNotificationServiceClient(httpClient, testEnv.BaseURL)
	settings := v1connect.NewSettingServiceClient(httpClient, testEnv.BaseURL)
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)

	const password = "Integration-Password-1!"
	sequence := fixtureSequence.Add(1)
	createMember := func(label string) (int32, string) {
		email := fmt.Sprintf("itqa-group-api-%s-%d@example.com", label, sequence)
		created, err := users.CreateUser(ctx, withToken(testEnv.AdminToken(), &v1pb.CreateUserRequest{
			User: &v1pb.User{
				Email:    email,
				Title:    "Group API " + label,
				Password: password,
				UserType: v1pb.UserType_END_USER,
			},
		}))
		require.NoError(t, err)
		id, err := common.GetUserID(created.Msg.GetName())
		require.NoError(t, err)
		token, err := testEnv.LoginAs(ctx, email, password)
		require.NoError(t, err)
		return int32(id), token
	}
	ownerID, ownerToken := createMember("owner")
	_, outsiderToken := createMember("outsider")

	// The fixture's owner becomes the caller-visible owner so its tokens can
	// exercise owner access; the original linked identity stays only as data.
	fixture.agent.agent.OwnerPrincipalID = &ownerID
	updated, err := testEnv.Store.UpdateQualityAgentConfig(ctx, fixture.agent.agent)
	require.NoError(t, err)
	fixture.agent.agent = updated
	agentName := common.FormatWorkspace(fixture.agent.env.workspaceID) + "/qualityAgents/" + fixture.agent.agent.ResourceID
	workspaceName := common.FormatWorkspace(fixture.agent.env.workspaceID)

	// A pending binding for a second chat.
	pending, created, err := testEnv.Store.CreateQualityAgentGroupBinding(ctx, &store.CreateQualityAgentGroupBindingInput{
		WorkspaceID:       fixture.agent.env.workspaceID,
		AgentID:           fixture.agent.agent.ID,
		ChannelID:         fixture.channel.ID,
		ExternalChatID:    fixture.chatID + "_pending",
		ExternalChatMode:  "group",
		ExternalTenantKey: "tenant_it",
		Title:             "Pending room",
		AddedByExternalID: "ou_pending_operator",
		AutoApprove:       false,
		PendingTTL:        time.Hour,
	})
	require.NoError(t, err)
	require.True(t, created)
	pendingName := agentName + "/groupBindings/" + pending.ResourceID
	activeName := agentName + "/groupBindings/" + fixture.binding.ResourceID

	// Reads and mutations are owner-or-admin.
	listed, err := channels.ListQualityAgentGroupBindings(ctx, withToken(ownerToken, &v1pb.ListQualityAgentGroupBindingsRequest{Parent: agentName}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetQualityAgentGroupBindings(), 2)
	require.Equal(t, pendingName, listed.Msg.GetQualityAgentGroupBindings()[0].GetName(), "pending bindings sort first")
	_, err = channels.ListQualityAgentGroupBindings(ctx, withToken(outsiderToken, &v1pb.ListQualityAgentGroupBindingsRequest{Parent: agentName}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	adminListed, err := channels.ListQualityAgentGroupBindings(ctx, withToken(testEnv.AdminToken(), &v1pb.ListQualityAgentGroupBindingsRequest{Parent: agentName, IncludeInactive: true}))
	require.NoError(t, err)
	require.Len(t, adminListed.Msg.GetQualityAgentGroupBindings(), 2)

	got, err := channels.GetQualityAgentGroupBinding(ctx, withToken(ownerToken, &v1pb.GetQualityAgentGroupBindingRequest{Name: pendingName}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING, got.Msg.GetStatus())
	require.Equal(t, "Pending room", got.Msg.GetChatTitle())
	require.Equal(t, common.FormatWorkspace(fixture.agent.env.workspaceID)+"/qualityAgentChannels/"+fixture.channel.ResourceID, got.Msg.GetChannel())
	_, err = channels.GetQualityAgentGroupBinding(ctx, withToken(outsiderToken, &v1pb.GetQualityAgentGroupBindingRequest{Name: pendingName}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	_, err = channels.ApproveQualityAgentGroupBinding(ctx, withToken(outsiderToken, &v1pb.ApproveQualityAgentGroupBindingRequest{Name: pendingName}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	approved, err := channels.ApproveQualityAgentGroupBinding(ctx, withToken(ownerToken, &v1pb.ApproveQualityAgentGroupBindingRequest{Name: pendingName}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, approved.Msg.GetStatus())
	require.Equal(t, common.FormatWorkspace(fixture.agent.env.workspaceID)+"/qualityAgents/"+fixture.agent.agent.ResourceID, approved.Msg.GetAgent())

	// Policy update mask validation.
	edited, err := channels.UpdateQualityAgentGroupBinding(ctx, withToken(ownerToken, &v1pb.UpdateQualityAgentGroupBindingRequest{
		GroupBinding: &v1pb.QualityAgentGroupBinding{
			Name:          pendingName,
			WakePolicy:    v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY,
			StoragePolicy: v1pb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY,
			Policy:        v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_READ_ONLY,
			AllowGuests:   true,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"wake_policy", "storage_policy", "policy", "allow_guests"}},
	}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY, edited.Msg.GetWakePolicy())
	require.Equal(t, v1pb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY, edited.Msg.GetStoragePolicy())
	require.Equal(t, v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_READ_ONLY, edited.Msg.GetPolicy())
	require.True(t, edited.Msg.GetAllowGuests())

	collaborate, err := channels.UpdateQualityAgentGroupBinding(ctx, withToken(ownerToken, &v1pb.UpdateQualityAgentGroupBindingRequest{
		GroupBinding: &v1pb.QualityAgentGroupBinding{
			Name:   pendingName,
			Policy: v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_COLLABORATE,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"policy"}},
	}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_COLLABORATE, collaborate.Msg.GetPolicy())
	_, err = channels.UpdateQualityAgentGroupBinding(ctx, withToken(ownerToken, &v1pb.UpdateQualityAgentGroupBindingRequest{
		GroupBinding: &v1pb.QualityAgentGroupBinding{Name: pendingName},
		UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"chat_title"}},
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = channels.UpdateQualityAgentGroupBinding(ctx, withToken(outsiderToken, &v1pb.UpdateQualityAgentGroupBindingRequest{
		GroupBinding: &v1pb.QualityAgentGroupBinding{Name: pendingName, AllowGuests: true},
		UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"allow_guests"}},
	}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	suspended, err := channels.SuspendQualityAgentGroupBinding(ctx, withToken(ownerToken, &v1pb.SuspendQualityAgentGroupBindingRequest{Name: pendingName}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED, suspended.Msg.GetStatus())
	resumed, err := channels.ApproveQualityAgentGroupBinding(ctx, withToken(ownerToken, &v1pb.ApproveQualityAgentGroupBindingRequest{Name: pendingName}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, resumed.Msg.GetStatus())
	revoked, err := channels.RevokeQualityAgentGroupBinding(ctx, withToken(ownerToken, &v1pb.RevokeQualityAgentGroupBindingRequest{Name: pendingName}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED, revoked.Msg.GetStatus())
	afterRevoke, err := channels.ListQualityAgentGroupBindings(ctx, withToken(ownerToken, &v1pb.ListQualityAgentGroupBindingsRequest{Parent: agentName}))
	require.NoError(t, err)
	require.Len(t, afterRevoke.Msg.GetQualityAgentGroupBindings(), 1, "revoked bindings are hidden by default")

	// Seed the active group room with three relevant owner-visible messages.
	member := newIntegrationMember(t, "group-api-member", "Group API Member")
	memberID := int32(member.ID)
	for index := range 3 {
		principal := &memberID
		if index == 0 {
			principal = &ownerID
		}
		_, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, roomMessageInput(
			fixture.conversation.ID, fixture.agent.env.workspaceID,
			storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, principal,
			fmt.Sprintf("om_group_api_%d", index+1), fmt.Sprintf("message %d", index+1), index == 2, nil))
		require.NoError(t, err)
	}
	conversations, err := im.ListQualityAgentConversations(ctx, withToken(ownerToken, &v1pb.ListQualityAgentConversationsRequest{Parent: agentName}))
	require.NoError(t, err)
	var groupConversation *v1pb.QualityAgentConversation
	var ownerConversation *v1pb.QualityAgentConversation
	for _, conversation := range conversations.Msg.GetQualityAgentConversations() {
		switch conversation.GetKind() {
		case v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP:
			if conversation.GetBinding().GetName() == activeName {
				groupConversation = conversation
			}
		case v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_OWNER_DM:
			ownerConversation = conversation
		default:
		}
	}
	require.NotNil(t, groupConversation, "the active group room is listed")
	require.NotNil(t, ownerConversation, "the owner direct-message room is listed")
	require.Equal(t, "Integration group", groupConversation.GetTitle())
	require.Equal(t, activeName, groupConversation.GetBinding().GetName())
	require.Equal(t, v1pb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, groupConversation.GetBinding().GetStatus())
	require.Equal(t, int32(3), groupConversation.GetUnreadCount())
	require.Equal(t, int64(3), groupConversation.GetVersion())
	require.Equal(t, int64(0), groupConversation.GetProcessedVersion())
	require.NotNil(t, groupConversation.GetLastMessage())
	require.Equal(t, "message 3", groupConversation.GetLastMessage().GetContent())
	require.Nil(t, ownerConversation.GetBinding(), "an owner room without a p2p binding has no binding")

	_, err = im.ListQualityAgentConversations(ctx, withToken(outsiderToken, &v1pb.ListQualityAgentConversationsRequest{Parent: agentName}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	groupOnly, err := im.ListQualityAgentConversations(ctx, withToken(ownerToken, &v1pb.ListQualityAgentConversationsRequest{
		Parent: agentName, Kind: v1pb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP,
	}))
	require.NoError(t, err)
	require.Len(t, groupOnly.Msg.GetQualityAgentConversations(), 1)
	adminConversations, err := im.ListQualityAgentConversations(ctx, withToken(testEnv.AdminToken(), &v1pb.ListQualityAgentConversationsRequest{Parent: agentName}))
	require.NoError(t, err)
	require.NotEmpty(t, adminConversations.Msg.GetQualityAgentConversations())

	conversationName := common.FormatWorkspace(fixture.agent.env.workspaceID) + "/qualityAgents/" + fixture.agent.agent.ResourceID + "/conversations/" + fixture.conversation.ResourceID
	single, err := im.GetQualityAgentConversation(ctx, withToken(ownerToken, &v1pb.GetQualityAgentConversationRequest{Name: conversationName}))
	require.NoError(t, err)
	require.Equal(t, conversationName, single.Msg.GetName())
	require.Equal(t, int32(3), single.Msg.GetUnreadCount())
	_, err = im.GetQualityAgentConversation(ctx, withToken(outsiderToken, &v1pb.GetQualityAgentConversationRequest{Name: conversationName}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// Room messages: latest page, offset page, after_version and before_version.
	latest, err := im.ListQualityAgentRoomMessages(ctx, withToken(ownerToken, &v1pb.ListQualityAgentRoomMessagesRequest{
		Parent: conversationName, PageSize: 2,
	}))
	require.NoError(t, err)
	require.Len(t, latest.Msg.GetQualityAgentRoomMessages(), 2)
	require.Equal(t, int64(2), latest.Msg.GetQualityAgentRoomMessages()[0].GetRoomVersion())
	require.Equal(t, int64(3), latest.Msg.GetQualityAgentRoomMessages()[1].GetRoomVersion())
	require.NotEmpty(t, latest.Msg.GetNextPageToken(), "a full page carries the next page token")
	require.Contains(t, latest.Msg.GetQualityAgentRoomMessages()[0].GetName(), conversationName+"/roomMessages/")
	older, err := im.ListQualityAgentRoomMessages(ctx, withToken(ownerToken, &v1pb.ListQualityAgentRoomMessagesRequest{
		Parent: conversationName, PageSize: 2, PageToken: latest.Msg.GetNextPageToken(),
	}))
	require.NoError(t, err)
	require.Len(t, older.Msg.GetQualityAgentRoomMessages(), 1)
	require.Equal(t, int64(1), older.Msg.GetQualityAgentRoomMessages()[0].GetRoomVersion())
	afterV2, err := im.ListQualityAgentRoomMessages(ctx, withToken(ownerToken, &v1pb.ListQualityAgentRoomMessagesRequest{
		Parent: conversationName, AfterVersion: 2,
	}))
	require.NoError(t, err)
	require.Len(t, afterV2.Msg.GetQualityAgentRoomMessages(), 1)
	require.Equal(t, int64(3), afterV2.Msg.GetQualityAgentRoomMessages()[0].GetRoomVersion())
	require.Equal(t, common.FormatUserUID(int(memberID)), afterV2.Msg.GetQualityAgentRoomMessages()[0].GetSender())
	beforeV2, err := im.ListQualityAgentRoomMessages(ctx, withToken(ownerToken, &v1pb.ListQualityAgentRoomMessagesRequest{
		Parent: conversationName, BeforeVersion: 2,
	}))
	require.NoError(t, err)
	require.Len(t, beforeV2.Msg.GetQualityAgentRoomMessages(), 1)
	require.Equal(t, int64(1), beforeV2.Msg.GetQualityAgentRoomMessages()[0].GetRoomVersion())
	require.Equal(t, "Sender", beforeV2.Msg.GetQualityAgentRoomMessages()[0].GetSenderName())
	_, err = im.ListQualityAgentRoomMessages(ctx, withToken(outsiderToken, &v1pb.ListQualityAgentRoomMessagesRequest{Parent: conversationName}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// Guest messages count only when the workspace switch and the binding both allow them.
	originalSettings, err := settings.GetWorkspaceProfileSetting(ctx, withToken(testEnv.AdminToken(), &v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	originalQuality, ok := proto.Clone(originalSettings.Msg.GetDataQuality()).(*v1pb.DataQualitySetting)
	require.True(t, ok)
	t.Cleanup(func() {
		_, _ = settings.UpdateWorkspaceProfileSetting(context.Background(), withToken(testEnv.AdminToken(),
			&v1pb.UpdateWorkspaceProfileSettingRequest{
				Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: originalQuality},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
			}))
	})
	writeGuestSwitch := func(enabled bool) {
		next, cloneOK := proto.Clone(originalQuality).(*v1pb.DataQualitySetting)
		require.True(t, cloneOK)
		next.FeishuGuestReadOnly = enabled //nolint:staticcheck // legacy dual-read
		_, updateErr := settings.UpdateWorkspaceProfileSetting(ctx, withToken(testEnv.AdminToken(),
			&v1pb.UpdateWorkspaceProfileSettingRequest{
				Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: next},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
			}))
		require.NoError(t, updateErr)
	}
	_, err = channels.UpdateQualityAgentGroupBinding(ctx, withToken(ownerToken, &v1pb.UpdateQualityAgentGroupBindingRequest{
		GroupBinding: &v1pb.QualityAgentGroupBinding{Name: activeName, AllowGuests: true},
		UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"allow_guests"}},
	}))
	require.NoError(t, err)
	_, err = testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, roomMessageInput(
		fixture.conversation.ID, fixture.agent.env.workspaceID,
		storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST, nil,
		"om_group_api_guest", "guest question", false, nil))
	require.NoError(t, err)
	writeGuestSwitch(false)
	settingsOff, err := im.GetQualityAgentConversation(ctx, withToken(ownerToken, &v1pb.GetQualityAgentConversationRequest{Name: conversationName}))
	require.NoError(t, err)
	require.Equal(t, int32(3), settingsOff.Msg.GetUnreadCount(), "a guest message is not unread while the workspace switch is off")
	writeGuestSwitch(true)
	settingsOn, err := im.GetQualityAgentConversation(ctx, withToken(ownerToken, &v1pb.GetQualityAgentConversationRequest{Name: conversationName}))
	require.NoError(t, err)
	require.Equal(t, int32(4), settingsOn.Msg.GetUnreadCount(), "a guest message wakes when both switches allow guests")
	writeGuestSwitch(false)

	// The group binding notification is delivered to the owner's inbox.
	notifier := notification.New(testEnv.Store)
	defer notifier.Close()
	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, notifier)
	require.NoError(t, service.NotifyQualityAgentGroupBinding(ctx, agentim.GroupBindingNotice{
		AgentID:           fixture.agent.agent.ID,
		OwnerPrincipalID:  ownerID,
		AgentName:         fixture.agent.agent.DisplayName,
		BindingResourceID: fixture.binding.ResourceID,
		ChatTitle:         "Integration group",
		State:             "pending",
		Reason:            "awaiting_approval",
	}))
	inbox, err := notifications.ListNotifications(ctx, withToken(ownerToken, &v1pb.ListNotificationsRequest{Parent: workspaceName}))
	require.NoError(t, err)
	var groupNotice *v1pb.Notification
	for _, item := range inbox.Msg.GetNotifications() {
		if item.GetType() == v1pb.NotificationType_NOTIFICATION_TYPE_QUALITY_AGENT_GROUP_BINDING {
			groupNotice = item
		}
	}
	require.NotNil(t, groupNotice, "the owner receives the group binding notification")
	detail := groupNotice.GetQualityAgentGroupBinding()
	require.NotNil(t, detail)
	require.Equal(t, agentName, detail.GetAgent())
	require.Equal(t, activeName, detail.GetGroupBinding())
	require.Equal(t, "Integration group", detail.GetChatTitle())
	require.Equal(t, "pending", detail.GetState())
	require.Equal(t, "awaiting_approval", detail.GetReason())
}
