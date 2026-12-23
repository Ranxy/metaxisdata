//go:build integration

package qualityagent

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

type groupFixture struct {
	agent        *draftAgent
	owner        *store.UserMessage
	channel      *store.QualityAgentChannelMessage
	ownerOpenID  string
	ownerUnionID string
	binding      *store.QualityAgentGroupBindingMessage
	conversation *store.QualityAgentConversationMessage
	chatID       string
}

// newGroupFixture builds an active agent with one enabled, bound Feishu channel,
// a linked owner identity and one auto-approved group binding.
func newGroupFixture(t *testing.T) *groupFixture {
	t.Helper()
	ctx := context.Background()
	agent := newDraftAgent(t)
	owner := newIntegrationMember(t, "group-owner", "Group Owner")
	ownerID := int32(owner.ID)
	agent.agent.OwnerPrincipalID = &ownerID
	updated, err := testEnv.Store.UpdateQualityAgentConfig(ctx, agent.agent)
	require.NoError(t, err)
	agent.agent = updated
	agent.agent, err = testEnv.Store.UpdateQualityAgentState(ctx, agent.agent.ID, store.QualityAgentStateActive)
	require.NoError(t, err)

	sequence := fixtureSequence.Add(1)
	channel, err := testEnv.Store.CreateQualityAgentChannel(ctx, &store.CreateQualityAgentChannelInput{
		WorkspaceID: agent.env.workspaceID,
		Provider:    storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		DisplayName: fmt.Sprintf("Integration group Feishu %d", sequence),
		AppID:       fmt.Sprintf("cli_it_group_%d", sequence),
		AppSecret:   "it-group-secret",
		Status:      storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = testEnv.Store.DeleteQualityAgentChannel(context.Background(), channel.ResourceID)
	})
	require.NoError(t, testEnv.Store.SetQualityAgentChannelBotIdentity(ctx, channel.ResourceID, "ou_it_group_bot", "IT Group Bot"))
	require.NoError(t, testEnv.Store.BindQualityAgentChannel(ctx, channel.ID, agent.agent.ID, &ownerID))
	channel = ensureChannelIssuer(t, channel)
	require.Equal(t, agent.agent.ID, channel.AgentID)

	ownerOpenID := fmt.Sprintf("ou_it_group_owner_%d", sequence)
	ownerUnionID := fmt.Sprintf("on_it_group_owner_%d", sequence)
	linkChannelAccount(t, channel, ownerID, ownerOpenID, ownerUnionID)

	chatID := fmt.Sprintf("oc_it_group_%d", sequence)
	binding, created, err := testEnv.Store.CreateQualityAgentGroupBinding(ctx, &store.CreateQualityAgentGroupBindingInput{
		WorkspaceID:       agent.env.workspaceID,
		AgentID:           agent.agent.ID,
		ChannelID:         channel.ID,
		ExternalChatID:    chatID,
		ExternalChatMode:  "group",
		ExternalTenantKey: "tenant_it",
		Title:             "Integration group",
		AddedByExternalID: ownerOpenID,
		AutoApprove:       true,
		ApprovedBy:        &ownerID,
	})
	require.NoError(t, err)
	require.True(t, created)
	require.NotNil(t, binding)
	conversation, err := testEnv.Store.GetQualityAgentConversationByID(ctx, binding.ConversationID)
	require.NoError(t, err)
	require.NotNil(t, conversation)
	return &groupFixture{
		agent:        agent,
		owner:        owner,
		channel:      channel,
		ownerOpenID:  ownerOpenID,
		ownerUnionID: ownerUnionID,
		binding:      binding,
		conversation: conversation,
		chatID:       chatID,
	}
}

func (*groupFixture) addMember(t *testing.T, label string) *store.UserMessage {
	t.Helper()
	return newIntegrationMember(t, "group-"+label, "Group "+label)
}

func roomMessageInput(conversationID int64, workspaceID string, kind storepb.QualityAgentRoomSenderKind, principalID *int32, externalID, content string, mentionedBot bool, threadRoot *int64) *store.CreateQualityAgentRoomMessageInput {
	return &store.CreateQualityAgentRoomMessageInput{
		WorkspaceID:         workspaceID,
		ConversationID:      conversationID,
		SenderKind:          kind,
		SenderPrincipalID:   principalID,
		SenderExternalID:    "ou_sender",
		SenderName:          "Sender",
		Content:             content,
		Mentions:            &storepb.QualityAgentRoomMentionList{},
		MentionedBot:        mentionedBot,
		Source:              "FEISHU",
		ExternalMessageID:   externalID,
		ThreadRootMessageID: threadRoot,
	}
}

func TestQualityAgentGroupBindingLifecycleStore(t *testing.T) {
	ctx := context.Background()
	fixture := newGroupFixture(t)
	agentID := fixture.agent.agent.ID
	workspaceID := fixture.agent.env.workspaceID

	pending, created, err := testEnv.Store.CreateQualityAgentGroupBinding(ctx, &store.CreateQualityAgentGroupBindingInput{
		WorkspaceID:       workspaceID,
		AgentID:           agentID,
		ChannelID:         fixture.channel.ID,
		ExternalChatID:    fixture.chatID + "_pending",
		ExternalChatMode:  "group",
		ExternalTenantKey: "tenant_it",
		Title:             "Pending group",
		AddedByExternalID: "ou_other",
		AutoApprove:       false,
		PendingTTL:        time.Hour,
	})
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING, pending.Status)
	require.NotNil(t, pending.ExpiresAt)
	require.Equal(t, "group", pending.ChatType)
	require.Equal(t, "Pending group", pending.ChatTitle)

	// Repeating the same observation is idempotent and never steals the chat.
	again, createdAgain, err := testEnv.Store.CreateQualityAgentGroupBinding(ctx, &store.CreateQualityAgentGroupBindingInput{
		WorkspaceID:    workspaceID,
		AgentID:        agentID,
		ChannelID:      fixture.channel.ID,
		ExternalChatID: fixture.chatID + "_pending",
		Title:          "Duplicate title",
		AutoApprove:    true,
	})
	require.NoError(t, err)
	require.False(t, createdAgain)
	require.Equal(t, pending.ID, again.ID)
	require.Equal(t, "Pending group", again.ChatTitle)

	listed, err := testEnv.Store.ListQualityAgentGroupBindings(ctx, &store.FindQualityAgentGroupBinding{AgentID: agentID})
	require.NoError(t, err)
	require.Len(t, listed, 2)
	require.Equal(t, pending.ID, listed[0].ID, "pending bindings sort first")
	byChannel, err := testEnv.Store.ListQualityAgentGroupBindingsByChannel(ctx, fixture.channel.ID, false)
	require.NoError(t, err)
	require.Len(t, byChannel, 2)

	approved, changed, err := testEnv.Store.ApproveQualityAgentGroupBinding(ctx, agentID, pending.ResourceID, int32(fixture.owner.ID))
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, approved.Status)
	require.NotNil(t, approved.ApprovedAt)
	require.Nil(t, approved.ExpiresAt)
	_, changed, err = testEnv.Store.ApproveQualityAgentGroupBinding(ctx, agentID, pending.ResourceID, int32(fixture.owner.ID))
	require.NoError(t, err)
	require.False(t, changed)

	wake := storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY
	storage := storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY
	allow := true
	updated, err := testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentID, pending.ResourceID, &store.UpdateQualityAgentGroupBindingInput{
		WakePolicy:    &wake,
		StoragePolicy: &storage,
		AllowGuests:   &allow,
	})
	require.NoError(t, err)
	require.Equal(t, wake, updated.WakePolicy)
	require.Equal(t, storage, updated.StoragePolicy)
	require.True(t, updated.AllowGuests)

	suspended, changed, err := testEnv.Store.SuspendQualityAgentGroupBinding(ctx, agentID, pending.ResourceID)
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED, suspended.Status)
	_, changed, err = testEnv.Store.SuspendQualityAgentGroupBinding(ctx, agentID, pending.ResourceID)
	require.NoError(t, err)
	require.False(t, changed)

	resumed, changed, err := testEnv.Store.ApproveQualityAgentGroupBinding(ctx, agentID, pending.ResourceID, int32(fixture.owner.ID))
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, resumed.Status)

	revoked, changed, err := testEnv.Store.RevokeQualityAgentGroupBinding(ctx, agentID, pending.ResourceID)
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED, revoked.Status)
	_, changed, err = testEnv.Store.RevokeQualityAgentGroupBinding(ctx, agentID, pending.ResourceID)
	require.NoError(t, err)
	require.False(t, changed)
	archived, err := testEnv.Store.GetQualityAgentConversationByID(ctx, pending.ConversationID)
	require.NoError(t, err)
	require.NotNil(t, archived.ArchivedAt, "revoking archives the room")
	_, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentID, pending.ResourceID, &store.UpdateQualityAgentGroupBindingInput{WakePolicy: &wake})
	require.Error(t, err, "a revoked binding cannot be updated")
	_, _, err = testEnv.Store.ApproveQualityAgentGroupBinding(ctx, agentID, pending.ResourceID, int32(fixture.owner.ID))
	require.Error(t, err, "a revoked binding cannot be approved")

	listed, err = testEnv.Store.ListQualityAgentGroupBindings(ctx, &store.FindQualityAgentGroupBinding{AgentID: agentID})
	require.NoError(t, err)
	require.Len(t, listed, 1, "revoked bindings are excluded by default")
	listed, err = testEnv.Store.ListQualityAgentGroupBindings(ctx, &store.FindQualityAgentGroupBinding{AgentID: agentID, IncludeInactive: true})
	require.NoError(t, err)
	require.Len(t, listed, 2)
	live, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, fixture.channel.ID, fixture.chatID+"_pending")
	require.NoError(t, err)
	require.Nil(t, live, "a revoked chat has no live binding")

	// A pending binding whose TTL elapsed is revoked by the expiry sweep.
	expiring, _, err := testEnv.Store.CreateQualityAgentGroupBinding(ctx, &store.CreateQualityAgentGroupBindingInput{
		WorkspaceID:    workspaceID,
		AgentID:        agentID,
		ChannelID:      fixture.channel.ID,
		ExternalChatID: fixture.chatID + "_expiring",
		Title:          "Expiring group",
		AutoApprove:    false,
		PendingTTL:     time.Hour,
	})
	require.NoError(t, err)
	_, err = testEnv.Store.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_conversation_binding SET expires_at = NOW() - INTERVAL '1 minute' WHERE id = $1`, expiring.ID)
	require.NoError(t, err)
	expired, err := testEnv.Store.ExpireQualityAgentPendingGroupBindings(ctx, time.Now().UTC(), 100)
	require.NoError(t, err)
	var expiredIDs []int64
	for _, item := range expired {
		expiredIDs = append(expiredIDs, item.ID)
	}
	require.Contains(t, expiredIDs, expiring.ID)
	revokedExpiring, err := testEnv.Store.GetQualityAgentGroupBinding(ctx, agentID, expiring.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED, revokedExpiring.Status)
}

func TestQualityAgentGroupRoomRelevanceAndAckGuard(t *testing.T) {
	ctx := context.Background()
	fixture := newGroupFixture(t)
	agentID := fixture.agent.agent.ID
	member := fixture.addMember(t, "member")
	ownerID := int32(fixture.owner.ID)
	memberID := int32(member.ID)

	// Default binding: full_room, wake_policy ALL, guests off.
	_, err := testEnv.Store.UpsertQualityAgentRoomCursor(ctx, agentID, fixture.conversation.ID, 0)
	require.NoError(t, err)
	for index, message := range []struct {
		kind      storepb.QualityAgentRoomSenderKind
		principal *int32
		content   string
		mention   bool
	}{
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &ownerID, "owner hello", false},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &memberID, "member hello", false},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &memberID, "bot please", true},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL, nil, "outsider", false},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_SYSTEM, nil, "member joined", false},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT, nil, "agent reply", false},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST, nil, "guest hello", false},
	} {
		input := roomMessageInput(fixture.conversation.ID, fixture.agent.env.workspaceID, message.kind, message.principal,
			fmt.Sprintf("om_all_%d", index+1), message.content, message.mention, nil)
		_, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, input)
		require.NoError(t, err)
	}
	rooms, err := testEnv.Store.ListQualityAgentUnreadGroupRooms(ctx, agentID, false, 10)
	require.NoError(t, err)
	require.Len(t, rooms, 1)
	require.Equal(t, fixture.conversation.ID, rooms[0].Conversation.ID)
	require.Equal(t, int32(3), rooms[0].UnreadCount, "only eligible human top-level messages are relevant")
	require.Equal(t, int64(3), rooms[0].LatestVersion)
	require.Equal(t, int64(0), rooms[0].ProcessedVersion)
	messages, err := testEnv.Store.ListQualityAgentUnreadGroupMessages(ctx, agentID, fixture.conversation.ID, 0, false, 10)
	require.NoError(t, err)
	require.Len(t, messages, 3)
	require.Equal(t, "owner hello", messages[0].Content)

	// Guests join the relevant set only when both switches allow it.
	_, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentID, fixture.binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{AllowGuests: boolPointer(true)})
	require.NoError(t, err)
	rooms, err = testEnv.Store.ListQualityAgentUnreadGroupRooms(ctx, agentID, true, 10)
	require.NoError(t, err)
	require.Equal(t, int32(4), rooms[0].UnreadCount)

	// Non-owner messages do not wake under owner_all; mentions still do.
	ownerAll := storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_OWNER_ALL
	_, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentID, fixture.binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{WakePolicy: &ownerAll})
	require.NoError(t, err)
	messages, err = testEnv.Store.ListQualityAgentUnreadGroupMessages(ctx, agentID, fixture.conversation.ID, 0, false, 10)
	require.NoError(t, err)
	var contents []string
	for _, message := range messages {
		contents = append(contents, message.Content)
	}
	require.ElementsMatch(t, []string{"owner hello", "bot please"}, contents)

	mentionOnly := storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY
	_, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentID, fixture.binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{WakePolicy: &mentionOnly})
	require.NoError(t, err)
	messages, err = testEnv.Store.ListQualityAgentUnreadGroupMessages(ctx, agentID, fixture.conversation.ID, 0, false, 10)
	require.NoError(t, err)
	require.Len(t, messages, 1)
	require.Equal(t, "bot please", messages[0].Content)

	// A subscribed thread's replies stay relevant without another mention.
	rootInput := roomMessageInput(fixture.conversation.ID, fixture.agent.env.workspaceID,
		storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &memberID, "om_thread_root", "thread root", false, nil)
	root, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, rootInput)
	require.NoError(t, err)
	require.NoError(t, testEnv.Store.AddQualityAgentThreadParticipant(ctx, fixture.conversation.ID, root.ID, agentID))
	for _, message := range []struct {
		kind      storepb.QualityAgentRoomSenderKind
		principal *int32
		external  string
	}{
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &memberID, "om_thread_reply_1"},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT, nil, "om_thread_agent"},
		{storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_SYSTEM, nil, "om_thread_system"},
	} {
		input := roomMessageInput(fixture.conversation.ID, fixture.agent.env.workspaceID, message.kind, message.principal,
			message.external, "thread reply", false, &root.ID)
		_, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, input)
		require.NoError(t, err)
	}
	threads, err := testEnv.Store.ListQualityAgentGroupThreadUpdates(ctx, agentID, false)
	require.NoError(t, err)
	require.Len(t, threads, 1)
	require.Equal(t, root.ID, threads[0].ThreadRootMessageID)
	require.Equal(t, int32(1), threads[0].NewReplyCount)
	require.Equal(t, "thread root", func() string {
		message, err := testEnv.Store.GetQualityAgentRoomMessageByID(ctx, root.ID)
		require.NoError(t, err)
		return message.Content
	}())
	unreadRoom, err := testEnv.Store.ListQualityAgentUnreadGroupRooms(ctx, agentID, false, 10)
	require.NoError(t, err)
	require.Len(t, unreadRoom, 1)
	require.True(t, unreadRoom[0].UnreadCount >= 2, "mention plus subscribed thread reply")

	// The ack guard refuses to skip the unread thread.
	ack, err := testEnv.Store.AckQualityAgentRoom(ctx, agentID, fixture.conversation.ID, root.RoomVersion+1, false)
	require.NoError(t, err)
	require.NotEmpty(t, ack.PendingThreads)
	require.Equal(t, root.ID, ack.PendingThreads[0].ThreadRootMessageID)
	cursor, found, err := testEnv.Store.GetQualityAgentRoomCursor(ctx, agentID, fixture.conversation.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Zero(t, cursor, "a refused ack must not advance the seeded cursor")

	threadCursor, err := testEnv.Store.AckQualityAgentThread(ctx, agentID, fixture.conversation.ID, root.ID, root.RoomVersion+1)
	require.NoError(t, err)
	require.Equal(t, root.RoomVersion+1, threadCursor)
	// The thread is now caught up; only the mention remains unread.
	ack, err = testEnv.Store.AckQualityAgentRoom(ctx, agentID, fixture.conversation.ID, root.RoomVersion+1, false)
	require.NoError(t, err)
	require.Empty(t, ack.PendingThreads)
	require.Equal(t, root.RoomVersion+1, ack.ProcessedVersion)
	unreadRoom, err = testEnv.Store.ListQualityAgentUnreadGroupRooms(ctx, agentID, false, 10)
	require.NoError(t, err)
	require.Empty(t, unreadRoom, "ack_room with the thread caught up clears the room")
	hasUnread, err := testEnv.Store.HasQualityAgentUnreadGroupWork(ctx, agentID, false)
	require.NoError(t, err)
	require.False(t, hasUnread)

	// Resolving a first reply without thread_id uses the referenced message.
	rootWithExt := roomMessageInput(fixture.conversation.ID, fixture.agent.env.workspaceID,
		storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &ownerID, "om_known_root", "known root", false, nil)
	knownRoot, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, rootWithExt)
	require.NoError(t, err)
	resolved, err := testEnv.Store.ResolveQualityAgentThreadRoot(ctx, fixture.conversation.ID, "", "om_known_root", "om_known_root")
	require.NoError(t, err)
	require.NotNil(t, resolved)
	require.Equal(t, knownRoot.ID, *resolved)
	firstReply := roomMessageInput(fixture.conversation.ID, fixture.agent.env.workspaceID,
		storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &ownerID, "om_first_reply", "first reply", false, resolved)
	_, err = testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, firstReply)
	require.NoError(t, err)
	resolved, err = testEnv.Store.ResolveQualityAgentThreadRoot(ctx, fixture.conversation.ID, "omt_known", "om_first_reply", "om_first_reply")
	require.NoError(t, err)
	require.NotNil(t, resolved)
	require.Equal(t, knownRoot.ID, *resolved)
}

func boolPointer(value bool) *bool { return &value }

func TestQualityAgentRoomReplyOutboxAndThreadRoot(t *testing.T) {
	ctx := context.Background()
	fixture := newGroupFixture(t)
	member := fixture.addMember(t, "member")
	ownerID := int32(fixture.owner.ID)
	memberID := int32(member.ID)
	agentID := fixture.agent.agent.ID

	rootInput := roomMessageInput(fixture.conversation.ID, fixture.agent.env.workspaceID,
		storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &ownerID, "om_reply_root", "should the stale check run?", false, nil)
	root, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, rootInput)
	require.NoError(t, err)
	room, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, roomMessageInput(
		fixture.conversation.ID, fixture.agent.env.workspaceID,
		storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &memberID, "om_reply_second", "and what about nulls?", false, nil))
	require.NoError(t, err)

	collab, err := testEnv.Store.EnsureQualityAgentCollabSession(ctx, fixture.agent.env.workspaceID, agentID)
	require.NoError(t, err)
	require.NotNil(t, collab)

	// A stale base_version writes nothing and returns the newer messages.
	stale, err := testEnv.Store.ReplyQualityAgentRoom(ctx, &store.QualityAgentRoomReplyInput{
		AgentID:              agentID,
		ConversationID:       fixture.conversation.ID,
		BaseVersion:          root.RoomVersion,
		ReplyToRoomMessageID: &root.ID,
		Content:              "too late",
		TranscriptSessionID:  collab.ID,
		TranscriptWake:       1,
		TranscriptTurn:       1,
	})
	require.NoError(t, err)
	require.True(t, stale.Conflict)
	require.Equal(t, room.RoomVersion, stale.CurrentVersion)
	require.Len(t, stale.NewMessages, 1)
	require.Equal(t, "and what about nulls?", stale.NewMessages[0].Content)
	outbound, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, fmt.Sprintf("room-reply:%d", stale.CurrentVersion+1))
	require.NoError(t, err)
	require.Empty(t, outbound)

	// A fresh reply writes the room row, advances the cursor, subscribes the
	// thread and queues the thread reply in one transaction.
	replied, err := testEnv.Store.ReplyQualityAgentRoom(ctx, &store.QualityAgentRoomReplyInput{
		AgentID:              agentID,
		ConversationID:       fixture.conversation.ID,
		BaseVersion:          room.RoomVersion,
		ReplyToRoomMessageID: &root.ID,
		Content:              "I will run the check now.",
		TranscriptSessionID:  collab.ID,
		TranscriptWake:       1,
		TranscriptTurn:       1,
		SenderName:           "Agent",
	})
	require.NoError(t, err)
	require.False(t, replied.Conflict)
	require.NotNil(t, replied.RoomMessage)
	require.Equal(t, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT, replied.RoomMessage.SenderKind)
	require.Equal(t, room.RoomVersion+1, replied.RoomMessage.RoomVersion)
	require.NotNil(t, replied.RoomMessage.ThreadRootMessageID)
	require.Equal(t, root.ID, *replied.RoomMessage.ThreadRootMessageID)
	require.Equal(t, replied.RoomMessage.RoomVersion, replied.ProcessedVersion)
	cursor, found, err := testEnv.Store.GetQualityAgentRoomCursor(ctx, agentID, fixture.conversation.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, replied.RoomMessage.RoomVersion, cursor)

	outbound, err = testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, fmt.Sprintf("room-reply:%d", replied.RoomMessage.ID))
	require.NoError(t, err)
	require.Len(t, outbound, 1)
	require.Equal(t, "om_reply_root", outbound[0].ReplyToExternalID)
	require.True(t, outbound[0].ReplyInThread)
	require.Equal(t, fixture.conversation.ID, *outbound[0].ConversationID)
	require.Equal(t, fixture.binding.ID, *outbound[0].ConversationBindingID)
	require.Equal(t, fixture.chatID, outbound[0].ExternalChatID)

	participant, err := testEnv.Store.IsQualityAgentThreadParticipant(ctx, fixture.conversation.ID, root.ID, agentID)
	require.NoError(t, err)
	require.True(t, participant)

	transcript, err := testEnv.Store.GetQualityAgentTranscriptMessageByRoomMessageID(ctx, replied.RoomMessage.ID)
	require.NoError(t, err)
	require.NotNil(t, transcript)
	require.Equal(t, storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_CONVERSATION, transcript.Audience)
	require.Equal(t, "I will run the check now.", transcript.Content)

	// Replying consumed the room up to the reply version; the thread has no
	// unread replies, so a following ack does not block.
	ack, err := testEnv.Store.AckQualityAgentRoom(ctx, agentID, fixture.conversation.ID, replied.RoomMessage.RoomVersion, false)
	require.NoError(t, err)
	require.Empty(t, ack.PendingThreads)
	require.Equal(t, replied.RoomMessage.RoomVersion, ack.ProcessedVersion)
}

// A group reply can carry generated files: the text row and each file row share
// the reply target and thread, and the outbox uploads/sends the file after the
// text. The file is delivered to Feishu only and is not attached to the product
// transcript.
func TestQualityAgentGroupFileReplyQueuesFiles(t *testing.T) {
	ctx := context.Background()
	fixture := newGroupFixture(t)
	collab, err := testEnv.Store.EnsureQualityAgentCollabSession(ctx, fixture.agent.env.workspaceID, fixture.agent.agent.ID)
	require.NoError(t, err)
	require.NotNil(t, collab)

	data := []byte("issue,severity\n#1,ERROR\n")
	sum := sha256.Sum256(data)
	file, err := testEnv.Store.CreateQualityAgentFile(ctx, &store.CreateQualityAgentFileInput{
		WorkspaceID:    fixture.agent.env.workspaceID,
		AgentID:        fixture.agent.agent.ID,
		SessionID:      collab.ID,
		DisplayName:    "issues.csv",
		ContentType:    "text/csv",
		SizeBytes:      int64(len(data)),
		SHA256:         sum[:],
		BlobStore:      filestore.BackendPostgres,
		IdempotencyKey: fmt.Sprintf("it-group-reply-file-%d", fixtureSequence.Add(1)),
	})
	require.NoError(t, err)
	require.NoError(t, testEnv.Store.PutFileBlob(ctx, file.BlobKey, data))
	require.NoError(t, testEnv.Store.MarkQualityAgentFileReady(ctx, file.ID, time.Now().UTC()))

	ownerID := int32(fixture.owner.ID)
	request, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, roomMessageInput(
		fixture.conversation.ID, fixture.agent.env.workspaceID,
		storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &ownerID,
		"om_group_file_req", "please export the issues", true, nil))
	require.NoError(t, err)

	_, err = testEnv.Store.ReplyQualityAgentRoom(ctx, &store.QualityAgentRoomReplyInput{
		AgentID:             fixture.agent.agent.ID,
		ConversationID:      fixture.conversation.ID,
		BaseVersion:         request.RoomVersion,
		Content:             "A top-level reply cannot carry files.",
		TranscriptSessionID: collab.ID,
		Files:               []*store.QualityAgentFile{file},
	})
	require.ErrorContains(t, err, "reply to the requesting member")

	replied, err := testEnv.Store.ReplyQualityAgentRoom(ctx, &store.QualityAgentRoomReplyInput{
		AgentID:              fixture.agent.agent.ID,
		ConversationID:       fixture.conversation.ID,
		BaseVersion:          request.RoomVersion,
		ReplyToRoomMessageID: &request.ID,
		Content:              "See the attached CSV.",
		TranscriptSessionID:  collab.ID,
		TranscriptWake:       1,
		TranscriptTurn:       1,
		SenderName:           "Agent",
		Files:                []*store.QualityAgentFile{file},
	})
	require.NoError(t, err)
	require.False(t, replied.Conflict)
	require.NotNil(t, replied.RoomMessage)

	textRows, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, fmt.Sprintf("room-reply:%d", replied.RoomMessage.ID))
	require.NoError(t, err)
	require.Len(t, textRows, 1)
	require.Equal(t, "om_group_file_req", textRows[0].ReplyToExternalID)
	require.True(t, textRows[0].ReplyInThread)
	require.Equal(t, storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT, textRows[0].Kind)

	fileRows, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, fmt.Sprintf("room-reply:%d:file:0", replied.RoomMessage.ID))
	require.NoError(t, err)
	require.Len(t, fileRows, 1)
	require.Equal(t, storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_FILE, fileRows[0].Kind)
	require.Equal(t, file.ResourceID, fileRows[0].Content)
	require.Nil(t, fileRows[0].RoomMessageID, "a file row must not own the room message external id")
	require.Equal(t, textRows[0].ReplyToExternalID, fileRows[0].ReplyToExternalID)
	require.Equal(t, textRows[0].ReplyInThread, fileRows[0].ReplyInThread)
	require.NotNil(t, fileRows[0].TranscriptMessageID)

	// A group file has no product attachment; the pending file message is its
	// reference, so the orphan sweep and reclaimer must leave it alone until the
	// outbox row reaches a terminal state.
	prunable, err := testEnv.Store.ListQualityAgentFilesForPrune(ctx, time.Now().Add(time.Hour), time.Now().Add(time.Hour), 1000)
	require.NoError(t, err)
	for _, candidate := range prunable {
		require.NotEqual(t, file.ID, candidate.ID, "a file referenced by a pending file message must not be pruned")
	}
	reclaimed, err := testEnv.Store.ReclaimUnreferencedQualityAgentFile(ctx, file.ID)
	require.NoError(t, err)
	require.Nil(t, reclaimed, "a file referenced by a pending file message must not be reclaimed")

	client := &fakeOutboundClient{}
	worker := newOutboxFileWorker(t, client)
	require.NoError(t, worker.Process(ctx))
	sent := client.messages()
	require.Len(t, sent, 2)
	require.Equal(t, "post", sent[0].kind)
	require.Equal(t, "file", sent[1].kind)
	require.True(t, sent[1].inThread)
	uploads := client.uploadedFiles()
	require.Len(t, uploads, 1)
	require.Equal(t, "issues.csv", uploads[0].name)
	require.Equal(t, data, uploads[0].data)
	require.Equal(t, uploads[0].fileKey, sent[1].fileKey)

	// Once the file message is terminal, the temporary group file row is no
	// longer protected and can be reclaimed after its orphan grace.
	reclaimed, err = testEnv.Store.ReclaimUnreferencedQualityAgentFile(ctx, file.ID)
	require.NoError(t, err)
	require.NotNil(t, reclaimed, "a terminal file message no longer protects the temporary group file row")
}

// A deterministic group message whose outbox row ended FAILED or CANCELLED must
// get a fresh delivery attempt when the same idempotency key is retried; the
// room message is reused rather than duplicated.
func TestQualityAgentGroupAgentMessageRequeuesTerminalOutboxRow(t *testing.T) {
	ctx := context.Background()
	fixture := newGroupFixture(t)
	key := fmt.Sprintf("it-share-retry-%d", fixtureSequence.Add(1))
	input := &store.CreateQualityAgentGroupAgentMessageInput{
		WorkspaceID:    fixture.agent.env.workspaceID,
		ConversationID: fixture.conversation.ID,
		Content:        "Report: retry me",
		IdempotencyKey: key,
	}
	room, err := testEnv.Store.CreateQualityAgentGroupAgentMessage(ctx, input)
	require.NoError(t, err)
	rows, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, key)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NotNil(t, rows[0].RoomMessageID)
	require.Equal(t, room.ID, *rows[0].RoomMessageID)
	rowID := rows[0].ID

	for _, terminal := range []storepb.QualityAgentOutboundState{
		storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_FAILED,
		storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_CANCELLED,
	} {
		_, err := testEnv.Store.GetDB().ExecContext(ctx, `
			UPDATE quality_agent_outbound_message
			SET state = $2, attempts = 5, last_error = 'terminal', next_attempt_at = NOW() - INTERVAL '1 hour', updated_at = NOW()
			WHERE id = $1`, rowID, int16(terminal))
		require.NoError(t, err)

		again, err := testEnv.Store.CreateQualityAgentGroupAgentMessage(ctx, input)
		require.NoError(t, err)
		require.Equal(t, room.ID, again.ID, "the retry reuses the room message")
		rows, err = testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, key)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_PENDING, rows[0].State)
		require.Equal(t, int32(0), rows[0].Attempts)
		require.Empty(t, rows[0].LastError)
	}

	client := &fakeOutboundClient{}
	worker := newOutboxFileWorker(t, client)
	for range 5 {
		require.NoError(t, worker.Process(ctx))
		rows, err = testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, key)
		require.NoError(t, err)
		if rows[0].State == storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT {
			break
		}
	}
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, rows[0].State)
	delivered := false
	for _, message := range client.messages() {
		if message.chatID == fixture.chatID && message.kind == "post" {
			delivered = true
		}
	}
	require.True(t, delivered, "the requeued report share reaches the group")

	// A delivered row is not requeued.
	again, err := testEnv.Store.CreateQualityAgentGroupAgentMessage(ctx, input)
	require.NoError(t, err)
	require.Equal(t, room.ID, again.ID)
	rows, err = testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, key)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, rows[0].State)
}

// A deterministic message split into chunks requeues every terminal chunk while
// leaving an already sent chunk alone; the room message stays one row.
func TestQualityAgentGroupAgentMessageRequeuesEveryTerminalChunk(t *testing.T) {
	ctx := context.Background()
	fixture := newGroupFixture(t)
	key := fmt.Sprintf("it-share-retry-long-%d", fixtureSequence.Add(1))
	input := &store.CreateQualityAgentGroupAgentMessageInput{
		WorkspaceID:    fixture.agent.env.workspaceID,
		ConversationID: fixture.conversation.ID,
		Content:        strings.Repeat("long report line\n", 220),
		IdempotencyKey: key,
	}
	room, err := testEnv.Store.CreateQualityAgentGroupAgentMessage(ctx, input)
	require.NoError(t, err)
	rows, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, key)
	require.NoError(t, err)
	require.Greater(t, len(rows), 1, "the long share is chunked")
	require.NotNil(t, rows[0].RoomMessageID)
	for _, row := range rows {
		require.Equal(t, room.ID, *row.RoomMessageID)
	}

	_, err = testEnv.Store.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_outbound_message
		SET state = CASE WHEN chunk_index = 0 THEN $3::smallint ELSE $2::smallint END,
			attempts = 5,
			last_error = CASE WHEN chunk_index = 0 THEN '' ELSE 'terminal' END,
			updated_at = NOW()
		WHERE idempotency_key = $1`, key,
		int16(storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_FAILED),
		int16(storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT))
	require.NoError(t, err)

	again, err := testEnv.Store.CreateQualityAgentGroupAgentMessage(ctx, input)
	require.NoError(t, err)
	require.Equal(t, room.ID, again.ID, "the retry reuses the room message")
	rows, err = testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, key)
	require.NoError(t, err)
	require.Greater(t, len(rows), 1)
	for _, row := range rows {
		if row.ChunkIndex == 0 {
			require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, row.State,
				"an already sent chunk is not requeued")
			continue
		}
		require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_PENDING, row.State)
		require.Equal(t, int32(0), row.Attempts)
		require.Empty(t, row.LastError)
	}
}

func TestQualityAgentImRetentionCleanupStore(t *testing.T) {
	ctx := context.Background()
	fixture := newGroupFixture(t)
	agentID := fixture.agent.agent.ID
	workspaceID := fixture.agent.env.workspaceID
	memberID := int32(fixture.addMember(t, "retention").ID)

	// One processed top-level message, one unread top-level message, one thread
	// root and one subscribed thread reply.
	rootInput := roomMessageInput(fixture.conversation.ID, workspaceID,
		storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &memberID, "om_ret_root", "root", false, nil)
	root, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, rootInput)
	require.NoError(t, err)
	_, err = testEnv.Store.UpsertQualityAgentRoomCursor(ctx, agentID, fixture.conversation.ID, root.RoomVersion)
	require.NoError(t, err)
	require.NoError(t, testEnv.Store.AddQualityAgentThreadParticipant(ctx, fixture.conversation.ID, root.ID, agentID))
	processed := roomMessageInput(fixture.conversation.ID, workspaceID,
		storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &memberID, "om_ret_processed", "processed", false, nil)
	processedRow, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, processed)
	require.NoError(t, err)
	_, err = testEnv.Store.UpsertQualityAgentRoomCursor(ctx, agentID, fixture.conversation.ID, processedRow.RoomVersion)
	require.NoError(t, err)
	reply := roomMessageInput(fixture.conversation.ID, workspaceID,
		storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &memberID, "om_ret_reply", "unread reply", false, &root.ID)
	replyRow, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, reply)
	require.NoError(t, err)
	unread := roomMessageInput(fixture.conversation.ID, workspaceID,
		storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, &memberID, "om_ret_unread", "unread top-level", false, nil)
	unreadRow, err := testEnv.Store.CreateQualityAgentRoomMessageBumpVersion(ctx, unread)
	require.NoError(t, err)

	_, err = testEnv.Store.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_room_message SET created_at = NOW() - INTERVAL '120 days'
		WHERE id = ANY($1)`, []int64{root.ID, processedRow.ID, replyRow.ID, unreadRow.ID})
	require.NoError(t, err)
	cutoff := time.Now().UTC().Add(-90 * 24 * time.Hour)
	deleted, err := testEnv.Store.DeleteQualityAgentRoomMessagesBefore(ctx, workspaceID, cutoff, 100)
	require.NoError(t, err)
	require.Positive(t, deleted)
	for _, retained := range []int64{root.ID, replyRow.ID, unreadRow.ID} {
		message, err := testEnv.Store.GetQualityAgentRoomMessageByID(ctx, retained)
		require.NoError(t, err)
		require.NotNil(t, message, "unread work and the subscribed thread root/reply must survive retention")
	}
	message, err := testEnv.Store.GetQualityAgentRoomMessageByID(ctx, processedRow.ID)
	require.NoError(t, err)
	require.Nil(t, message, "a processed top-level message older than the cutoff is removed")

	// Inbox: processed/ignored and exhausted FAILED rows age out; a retryable
	// FAILED row and a RECEIVED row stay.
	channelEventIDs := make([]int64, 0, 5)
	for index, status := range []storepb.QualityAgentChannelEventStatus{
		storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_PROCESSED,
		storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_IGNORED,
		storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_FAILED,
		storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_FAILED,
		storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_RECEIVED,
	} {
		accepted, _, err := testEnv.Store.AcceptQualityAgentChannelEvent(ctx, &store.AcceptQualityAgentChannelEventInput{
			ChannelID: fixture.channel.ID,
			EventID:   fmt.Sprintf("evt_ret_%d_%d", fixtureSequence.Add(1), index),
			EventType: "im.message.receive_v1",
			Payload:   []byte(`{}`),
		})
		require.NoError(t, err)
		channelEventIDs = append(channelEventIDs, accepted.ID)
		attempts := 1
		if index == 2 {
			attempts = int(store.QualityAgentEventMaxAttempts)
		}
		_, err = testEnv.Store.GetDB().ExecContext(ctx, `
			UPDATE quality_agent_channel_event
			SET status = $2, attempts = $3, processed_at = NOW() - INTERVAL '120 days', updated_at = NOW() - INTERVAL '120 days'
			WHERE id = $1`, accepted.ID, int16(status), attempts)
		require.NoError(t, err)
	}
	deleted, err = testEnv.Store.DeleteQualityAgentChannelEventsBefore(ctx, cutoff, 100)
	require.NoError(t, err)
	require.GreaterOrEqual(t, deleted, int64(3))
	for index, id := range channelEventIDs {
		var count int
		err := testEnv.Store.GetDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM quality_agent_channel_event WHERE id = $1`, id).Scan(&count)
		require.NoError(t, err)
		switch index {
		case 0, 1, 2:
			require.Zero(t, count, "terminal event %d should be swept", index)
		case 3:
			require.Equal(t, 1, count, "a FAILED event below the retry ceiling is not terminal")
		case 4:
			require.Equal(t, 1, count, "a RECEIVED event is not terminal")
		default:
		}
	}

	// Outbox: terminal rows age out; pending rows stay.
	conversationID := fixture.conversation.ID
	sent, err := testEnv.Store.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ConversationID:        &conversationID,
		ChannelID:             fixture.channel.ID,
		ConversationBindingID: &fixture.binding.ID,
		ExternalChatID:        fixture.chatID,
		Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT,
		Content:               "sent long ago",
		IdempotencyKey:        "it_ret_sent",
	})
	require.NoError(t, err)
	pending, err := testEnv.Store.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ConversationID:        &conversationID,
		ChannelID:             fixture.channel.ID,
		ConversationBindingID: &fixture.binding.ID,
		ExternalChatID:        fixture.chatID,
		Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT,
		Content:               "still pending",
		IdempotencyKey:        "it_ret_pending",
	})
	require.NoError(t, err)
	_, err = testEnv.Store.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_outbound_message SET state = 3, updated_at = NOW() - INTERVAL '120 days' WHERE id = $1`, sent[0].ID)
	require.NoError(t, err)
	_, err = testEnv.Store.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_outbound_message SET updated_at = NOW() - INTERVAL '120 days' WHERE id = $1`, pending[0].ID)
	require.NoError(t, err)
	deleted, err = testEnv.Store.DeleteQualityAgentOutboundMessagesBefore(ctx, cutoff, 100)
	require.NoError(t, err)
	require.Positive(t, deleted)
	var sentLeft, pendingLeft int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM quality_agent_outbound_message WHERE id = $1`, sent[0].ID).Scan(&sentLeft))
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `SELECT COUNT(*) FROM quality_agent_outbound_message WHERE id = $1`, pending[0].ID).Scan(&pendingLeft))
	require.Zero(t, sentLeft)
	require.Equal(t, 1, pendingLeft)
}

func TestQualityAgentCollabSessionAndCountersStore(t *testing.T) {
	ctx := context.Background()
	fixture := newGroupFixture(t)
	agentID := fixture.agent.agent.ID
	workspaceID := fixture.agent.env.workspaceID

	collab, err := testEnv.Store.EnsureQualityAgentCollabSession(ctx, workspaceID, agentID)
	require.NoError(t, err)
	require.NotNil(t, collab)
	require.Equal(t, storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB, collab.Role)
	require.Equal(t, int16(3), collab.Kind)
	require.Zero(t, collab.ConversationID)
	again, err := testEnv.Store.EnsureQualityAgentCollabSession(ctx, workspaceID, agentID)
	require.NoError(t, err)
	require.Equal(t, collab.ID, again.ID)

	// The collab wake hint makes the group lane due without touching a running
	// lease. A retryable block is advanced so the runner re-checks it; a
	// non-retryable block stays parked.
	require.NoError(t, testEnv.Store.WakeQualityAgentCollabSession(ctx, workspaceID, agentID, time.Now().UTC()))
	due, err := testEnv.Store.GetQualityAgentCollabSession(ctx, agentID)
	require.NoError(t, err)
	require.NotNil(t, due.NextWakeAt)
	require.False(t, due.NextWakeAt.After(time.Now().UTC().Add(time.Second)))

	future := time.Now().UTC().Add(time.Hour)
	blocked, applied, err := testEnv.Store.UpdateQualityAgentSessionState(ctx, collab.ResourceID, due.Revision,
		storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED,
		"token-budget", "the workspace reached its monthly agent token limit", &future)
	require.NoError(t, err)
	require.True(t, applied)
	require.NotNil(t, blocked)
	require.NoError(t, testEnv.Store.WakeQualityAgentCollabSession(ctx, workspaceID, agentID, time.Now().UTC()))
	retried, err := testEnv.Store.GetQualityAgentCollabSession(ctx, agentID)
	require.NoError(t, err)
	require.Equal(t, "token-budget", retried.BlockedCode)
	require.NotNil(t, retried.NextWakeAt)
	require.False(t, retried.NextWakeAt.After(time.Now().UTC().Add(time.Second)))

	guarded, applied, err := testEnv.Store.UpdateQualityAgentSessionState(ctx, collab.ResourceID, retried.Revision,
		storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED,
		"wake-guard", "this subagent exceeded its wake guard", nil)
	require.NoError(t, err)
	require.True(t, applied)
	require.NotNil(t, guarded)
	require.NoError(t, testEnv.Store.WakeQualityAgentCollabSession(ctx, workspaceID, agentID, time.Now().UTC()))
	parked, err := testEnv.Store.GetQualityAgentCollabSession(ctx, agentID)
	require.NoError(t, err)
	require.Equal(t, "wake-guard", parked.BlockedCode)
	require.Nil(t, parked.NextWakeAt, "a non-retryable block is not advanced")

	lead, err := testEnv.Store.GetQualityAgentConversation(ctx, agentID)
	require.NoError(t, err)
	leadDue, err := testEnv.Store.HasDueQualityAgentLeadSession(ctx, agentID, time.Now().UTC())
	require.NoError(t, err)
	require.False(t, leadDue, "a fresh lead session has no scheduled wake")
	_, err = testEnv.Store.AdvanceQualityAgentSessionWake(ctx, lead.ResourceID, time.Now().UTC())
	require.NoError(t, err)
	leadDue, err = testEnv.Store.HasDueQualityAgentLeadSession(ctx, agentID, time.Now().UTC())
	require.NoError(t, err)
	require.True(t, leadDue)

	since := time.Now().UTC().Add(-time.Hour)
	beforeTokens, err := testEnv.Store.SumQualityAgentWorkspaceTokensSince(ctx, workspaceID, since)
	require.NoError(t, err)
	_, err = testEnv.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID:      collab.ID,
		WorkspaceID:    workspaceID,
		Wake:           1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE,
		Content:        "group wake",
		Tokens:         120,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
		IdempotencyKey: "collab-wake:1",
	})
	require.NoError(t, err)
	wakes, err := testEnv.Store.CountQualityAgentSessionWakesSinceForSession(ctx, collab.ID, since)
	require.NoError(t, err)
	require.Equal(t, int64(1), wakes)
	afterTokens, err := testEnv.Store.SumQualityAgentWorkspaceTokensSince(ctx, workspaceID, since)
	require.NoError(t, err)
	require.Equal(t, int64(120), afterTokens-beforeTokens, "the workspace limit includes group-lane spend")
}
