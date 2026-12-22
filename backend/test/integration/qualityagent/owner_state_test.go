//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
)

// The owner three-state stays intact: an active owner makes the agent read-only
// for administrators, a deleted owner pointer is also read-only (CanSendOwnerDm
// false and SendQualityAgentMessage refused), and only an actually empty owner
// pointer lets an administrator speak.
func TestQualityAgentOwnerThreeStatePermissionsAndAdminSend(t *testing.T) {
	ctx := context.Background()
	f := newHTTPAgentFixture(t)

	// Active owner: an administrator can read but not speak.
	activeView, err := f.dataQuality.GetQualityAgent(ctx, withToken(f.adminToken, &v1pb.GetQualityAgentRequest{Name: f.agentName}))
	require.NoError(t, err)
	require.True(t, activeView.Msg.GetViewerPermissions().GetCanReadConversation())
	require.False(t, activeView.Msg.GetViewerPermissions().GetCanSendOwnerDm(), "an active owner's agent is read-only for administrators")
	_, err = f.dataQuality.SendQualityAgentMessage(ctx, withToken(f.adminToken, &v1pb.SendQualityAgentMessageRequest{
		Name:        f.agentName,
		MessageBody: "administrator must not speak for an active owner",
	}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// Deleted owner pointer: still read-only for administrators; the owner pointer
	// is not empty, so the ownerless-admin fallback must not apply.
	_, err = f.users.DeleteUser(ctx, withToken(f.adminToken, &v1pb.DeleteUserRequest{Name: f.ownerName}))
	require.NoError(t, err)
	deletedView, err := f.dataQuality.GetQualityAgent(ctx, withToken(f.adminToken, &v1pb.GetQualityAgentRequest{Name: f.agentName}))
	require.NoError(t, err)
	require.True(t, deletedView.Msg.GetViewerPermissions().GetCanReadConversation())
	require.False(t, deletedView.Msg.GetViewerPermissions().GetCanSendOwnerDm(), "a deleted owner pointer is read-only for administrators")
	_, err = f.dataQuality.ListQualityAgentConversationMessages(ctx, withToken(f.adminToken,
		&v1pb.ListQualityAgentConversationMessagesRequest{Parent: f.agentName, PageSize: 10}))
	require.NoError(t, err, "an administrator may still read the conversation")
	_, err = f.dataQuality.SendQualityAgentMessage(ctx, withToken(f.adminToken, &v1pb.SendQualityAgentMessageRequest{
		Name:        f.agentName,
		MessageBody: "administrator must not speak when the owner was deleted",
	}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// Empty owner pointer: the administrator is the ownerless fallback and may send.
	current, err := testEnv.Store.GetQualityAgentByID(ctx, f.agent.ID)
	require.NoError(t, err)
	require.NotNil(t, current)
	current.OwnerPrincipalID = nil
	current, err = testEnv.Store.UpdateQualityAgentConfig(ctx, current)
	require.NoError(t, err)
	require.Nil(t, current.OwnerPrincipalID)
	ownerlessView, err := f.dataQuality.GetQualityAgent(ctx, withToken(f.adminToken, &v1pb.GetQualityAgentRequest{Name: f.agentName}))
	require.NoError(t, err)
	require.True(t, ownerlessView.Msg.GetViewerPermissions().GetCanReadConversation())
	require.True(t, ownerlessView.Msg.GetViewerPermissions().GetCanSendOwnerDm(), "an empty owner pointer lets an administrator speak")
	_, err = f.dataQuality.SendQualityAgentMessage(ctx, withToken(f.adminToken, &v1pb.SendQualityAgentMessageRequest{
		Name:        f.agentName,
		MessageBody: "ownerless administrator message",
	}))
	require.NoError(t, err, "an administrator may send to an agent with no owner pointer")
}

// A deleted owner's still-active IM identity must not auto-approve a group:
// neither the bot-added operator path nor the chat-owner path matches, so the
// binding stays pending. The old qualityAgentLinkIsOwner compared principal ids
// without checking that the principal is still active.
func TestQualityAgentDeletedOwnerCannotAutoApproveGroup(t *testing.T) {
	ctx := context.Background()
	f := newGroupFixture(t)
	// Delete the principal directly, leaving the linked account and alias active.
	// This is the state the old resolver treated as the owner.
	_, err := testEnv.Store.GetDB().ExecContext(ctx, `UPDATE principal SET deleted = TRUE WHERE id = $1`, f.owner.ID)
	require.NoError(t, err)

	botAddedChat := fmt.Sprintf("oc_it_deleted_owner_%d", fixtureSequence.Add(1))
	reconcileChat := fmt.Sprintf("oc_it_deleted_owner_reconcile_%d", fixtureSequence.Add(1))
	api := newFakeGroupChatAPI(
		feishu.ChatInfo{ChatID: f.chatID, Name: "Integration group", ChatMode: "group", OwnerID: f.ownerOpenID, ChatStatus: "normal"},
		feishu.ChatInfo{ChatID: botAddedChat, Name: "Deleted owner group", ChatMode: "group", OwnerID: f.ownerOpenID, ChatStatus: "normal"},
		feishu.ChatInfo{ChatID: reconcileChat, Name: "Deleted owner reconcile", ChatMode: "group", OwnerID: f.ownerOpenID, ChatStatus: "normal"},
	)
	bridge := agentim.NewBridge(testEnv.Store, nil)
	event := groupLifecycleEvent(fmt.Sprintf("evt_deleted_owner_%d", fixtureSequence.Add(1)),
		"im.chat.member.bot.added_v1", botAddedChat, f.ownerOpenID,
		&feishu.ChatLifecycle{OperatorUnionID: f.ownerUnionID})
	outcome, err := bridge.Process(ctx, f.channel, event, api)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, "bot added was ignored: %s", outcome.Reason)
	binding, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, f.channel.ID, botAddedChat)
	require.NoError(t, err)
	require.NotNil(t, binding)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING, binding.Status)
	require.Nil(t, binding.ApprovedBy, "a deleted owner must not auto-approve a binding")

	reconciler := agentim.NewReconciler(testEnv.Store)
	require.NoError(t, reconciler.ReconcileChannel(ctx, f.channel, api))
	reconciled, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, f.channel.ID, reconcileChat)
	require.NoError(t, err)
	require.NotNil(t, reconciled)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING, reconciled.Status)
	require.Nil(t, reconciled.ApprovedBy, "reconcile must not auto-approve for a deleted owner")
}
