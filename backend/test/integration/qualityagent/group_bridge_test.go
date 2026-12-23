//go:build integration

package qualityagent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	apiv1 "github.com/Ranxy/metaxisdata/backend/api/v1"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/channeltest"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func groupMessageEvent(chatID, messageID, openID, text string, mentionedBot bool, threadID, rootID, parentID string) *ch.Event {
	return &ch.Event{
		EventID:   "evt_" + messageID,
		EventType: "im.message.receive_v1",
		Issuer:    imChannelIssuer,
		Kind:      ch.EventMessage,
		Message: &ch.MessageEvent{
			MessageID:    messageID,
			ChatID:       chatID,
			ChatType:     ch.ChatTypeGroup,
			MessageType:  "text",
			Text:         text,
			ThreadID:     threadID,
			RootID:       rootID,
			ParentID:     parentID,
			Sender:       channelSender(openID, ""),
			MentionedBot: mentionedBot,
		},
	}
}

func groupLifecycleEvent(eventID string, kind ch.ChatLifecycleKind, chatID, operatorOpenID string, chat *ch.ChatLifecycle) *ch.Event {
	lifecycle := &ch.ChatLifecycle{Kind: kind, ChatID: chatID, Operator: channelSender(operatorOpenID, "")}
	if chat != nil {
		*lifecycle = *chat
		lifecycle.Kind = kind
		lifecycle.ChatID = chatID
		if lifecycle.Operator.ChannelLocalID == "" {
			lifecycle.Operator = channelSender(operatorOpenID, lifecycle.Operator.Key.Subject)
		}
	}
	return &ch.Event{
		EventID:   eventID,
		EventType: string(kind),
		Issuer:    imChannelIssuer,
		Kind:      ch.EventChatLifecycle,
		Chat:      lifecycle,
	}
}

// fakeGroupChatAPI is a channeltest adapter scripted with chat metadata.
type fakeGroupChatAPI struct {
	*channeltest.Fake
}

func newFakeGroupChatAPI(chats ...ch.ChatInfo) *fakeGroupChatAPI {
	adapter := channeltest.New().WithProvider(ch.ProviderFeishu)
	adapter.SetChats(chats...)
	return &fakeGroupChatAPI{Fake: adapter}
}

func (f *fakeGroupChatAPI) setChat(info ch.ChatInfo) {
	f.AddChat(info)
}

type fakeGroupBindingNotifier struct {
	mu      sync.Mutex
	notices []agentim.GroupBindingNotice
}

func (f *fakeGroupBindingNotifier) NotifyQualityAgentGroupBinding(_ context.Context, notice agentim.GroupBindingNotice) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notices = append(f.notices, notice)
	return nil
}

func (f *fakeGroupBindingNotifier) snapshot() []agentim.GroupBindingNotice {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]agentim.GroupBindingNotice(nil), f.notices...)
}

func TestQualityAgentGroupMessageBridgeEndToEnd(t *testing.T) {
	ctx := context.Background()
	fixture := newGroupFixture(t)
	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	bridge := agentim.NewBridge(testEnv.Store, service)
	notifier := &fakeGroupBindingNotifier{}
	bridge.SetGroupBindingNotifier(notifier)
	worker := agentim.NewOutboxWorker(testEnv.Store)
	client := &fakeOutboundClient{}
	worker.SetAdapterFactory(outboundAdapterFactory(client))
	worker.SetSendInterval(0)

	agentID := fixture.agent.agent.ID
	channel := fixture.channel
	conversationID := fixture.conversation.ID
	member := fixture.addMember(t, "bridge-member")
	memberOpenID := fmt.Sprintf("ou_it_group_member_%d", fixtureSequence.Add(1))
	memberUnionID := fmt.Sprintf("on_it_group_member_%d", fixtureSequence.Add(1))
	linkChannelAccount(t, channel, int32(member.ID), memberOpenID, memberUnionID)

	unread := func(includeGuests bool) []*store.QualityAgentRoomMessage {
		messages, listErr := testEnv.Store.ListQualityAgentUnreadGroupMessages(ctx, agentID, conversationID, 0, includeGuests, 100)
		require.NoError(t, listErr)
		return messages
	}
	roomMessage := func(externalID string) *store.QualityAgentRoomMessage {
		message, findErr := testEnv.Store.GetQualityAgentRoomMessageByExternalMessageID(ctx, conversationID, externalID)
		require.NoError(t, findErr)
		return message
	}

	// Top-level owner and member messages wake the group lane under wake_policy all.
	ownerEvent := groupMessageEvent(fixture.chatID, "om_bridge_owner_1", fixture.ownerOpenID, "owner asks about checks", false, "", "", "")
	outcome, err := bridge.Process(ctx, channel, ownerEvent, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, "owner group message was ignored: %s", outcome.Reason)
	ownerMessage := roomMessage("om_bridge_owner_1")
	require.NotNil(t, ownerMessage)
	require.Equal(t, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER, ownerMessage.SenderKind)
	require.NotNil(t, ownerMessage.SenderPrincipalID)
	require.Equal(t, int32(fixture.owner.ID), *ownerMessage.SenderPrincipalID)
	collab, err := testEnv.Store.GetQualityAgentCollabSession(ctx, agentID)
	require.NoError(t, err)
	require.NotNil(t, collab, "a relevant group message must create the collab session")
	require.NotNil(t, collab.NextWakeAt)
	require.False(t, collab.NextWakeAt.After(time.Now().UTC().Add(time.Second)))

	memberEvent := groupMessageEvent(fixture.chatID, "om_bridge_member_1", memberOpenID, "member asks about nulls", false, "", "", "")
	outcome, err = bridge.Process(ctx, channel, memberEvent, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored)
	require.Len(t, unread(false), 2)

	// mention_only keeps plain messages as history but only a mention wakes.
	mentionOnly := storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY
	_, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentID, fixture.binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{WakePolicy: &mentionOnly})
	require.NoError(t, err)
	plain := groupMessageEvent(fixture.chatID, "om_bridge_plain_1", memberOpenID, "plain history", false, "", "", "")
	outcome, err = bridge.Process(ctx, channel, plain, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored)
	require.NotNil(t, roomMessage("om_bridge_plain_1"), "full_room keeps a non-relevant message")
	require.Empty(t, unread(false), "narrowing to mention_only makes the earlier top-level messages non-relevant")
	mention := groupMessageEvent(fixture.chatID, "om_bridge_mention_1", memberOpenID, "hey bot", true, "", "", "")
	outcome, err = bridge.Process(ctx, channel, mention, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored)
	require.Len(t, unread(false), 1)

	// relevant_only drops a plain message and keeps a mention.
	relevantOnly := storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY
	_, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentID, fixture.binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{StoragePolicy: &relevantOnly})
	require.NoError(t, err)
	dropped := groupMessageEvent(fixture.chatID, "om_bridge_dropped_1", memberOpenID, "dropped plain", false, "", "", "")
	outcome, err = bridge.Process(ctx, channel, dropped, nil)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	require.Nil(t, roomMessage("om_bridge_dropped_1"), "relevant_only drops a non-relevant message")
	require.Len(t, unread(false), 1)
	kept := groupMessageEvent(fixture.chatID, "om_bridge_kept_1", memberOpenID, "kept mention", true, "", "", "")
	outcome, err = bridge.Process(ctx, channel, kept, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored)
	require.NotNil(t, roomMessage("om_bridge_kept_1"))
	require.Len(t, unread(false), 2)

	// A retried event reuses the existing room row.
	beforeRetry := len(unread(false))
	outcome, err = bridge.Process(ctx, channel, kept, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored)
	require.Len(t, unread(false), beforeRetry)

	// Restore full_room + wake_policy all for the external, guest and thread cases.
	all := storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_ALL
	fullRoom := storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_FULL_ROOM
	_, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentID, fixture.binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{WakePolicy: &all, StoragePolicy: &fullRoom})
	require.NoError(t, err)

	// An unlinked member is EXTERNAL: history only, never wakes, and a mention
	// gets one short guidance.
	strangerPlain := groupMessageEvent(fixture.chatID, "om_bridge_stranger_1", "ou_bridge_stranger", "stranger plain", false, "", "", "")
	outcome, err = bridge.Process(ctx, channel, strangerPlain, nil)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	strangerMessage := roomMessage("om_bridge_stranger_1")
	require.NotNil(t, strangerMessage)
	require.Equal(t, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL, strangerMessage.SenderKind)
	strangerMention := groupMessageEvent(fixture.chatID, "om_bridge_stranger_2", "ou_bridge_stranger", "stranger mention", true, "", "", "")
	outcome, err = bridge.Process(ctx, channel, strangerMention, nil)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	require.Contains(t, outcome.Reason, "guidance")
	require.NoError(t, worker.Process(ctx))
	sent := client.messages()
	require.NotEmpty(t, sent)
	last := sent[len(sent)-1]
	require.Equal(t, fixture.chatID, last.chatID)
	require.Contains(t, last.text, "link")
	// A later mention from the same sender gets its own guidance: the outbox key
	// names the source message, so only a retried event is deduplicated.
	strangerAgain := groupMessageEvent(fixture.chatID, "om_bridge_stranger_3", "ou_bridge_stranger", "stranger mention again", true, "", "", "")
	outcome, err = bridge.Process(ctx, channel, strangerAgain, nil)
	require.NoError(t, err)
	require.Contains(t, outcome.Reason, "guidance")
	require.NoError(t, worker.Process(ctx))
	require.Len(t, client.messages(), len(sent)+1, "a later message gets its own guidance")
	require.Contains(t, client.messages()[len(sent)].text, "link")
	var unboundOutbound int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quality_agent_outbound_message
		WHERE channel_id = $1 AND external_chat_id = $2 AND conversation_id IS NULL`,
		channel.ID, fixture.chatID).Scan(&unboundOutbound))
	require.Equal(t, 2, unboundOutbound)

	// Guests wake only when the binding and the workspace switch both allow it.
	allowGuests := true
	_, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentID, fixture.binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{AllowGuests: &allowGuests})
	require.NoError(t, err)
	settingsClient := v1connect.NewSettingServiceClient(&http.Client{Timeout: 30 * time.Second}, testEnv.BaseURL)
	currentSettings, err := settingsClient.GetWorkspaceProfileSetting(ctx, withToken(testEnv.AdminToken(), &v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	originalQuality := currentSettings.Msg.GetDataQuality()
	if originalQuality == nil {
		originalQuality = &v1pb.DataQualitySetting{}
	}
	originalClone, ok := proto.Clone(originalQuality).(*v1pb.DataQualitySetting)
	require.True(t, ok)
	originalQuality = originalClone
	t.Cleanup(func() {
		_, _ = settingsClient.UpdateWorkspaceProfileSetting(context.Background(), withToken(testEnv.AdminToken(),
			&v1pb.UpdateWorkspaceProfileSettingRequest{
				Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: originalQuality},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
			}))
	})
	setGuestSwitch := func(enabled bool) {
		next, cloneOK := proto.Clone(originalQuality).(*v1pb.DataQualitySetting)
		require.True(t, cloneOK)
		next.FeishuGuestReadOnly = enabled //nolint:staticcheck // legacy dual-read
		_, updateErr := settingsClient.UpdateWorkspaceProfileSetting(ctx, withToken(testEnv.AdminToken(),
			&v1pb.UpdateWorkspaceProfileSettingRequest{
				Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: next},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
			}))
		require.NoError(t, updateErr)
	}
	setGuestSwitch(false)
	guestOff := groupMessageEvent(fixture.chatID, "om_bridge_guest_off", "ou_bridge_guest", "guest without switch", false, "", "", "")
	outcome, err = bridge.Process(ctx, channel, guestOff, nil)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	guestOffMessage := roomMessage("om_bridge_guest_off")
	require.NotNil(t, guestOffMessage)
	require.Equal(t, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL, guestOffMessage.SenderKind)
	setGuestSwitch(true)
	guestOn := groupMessageEvent(fixture.chatID, "om_bridge_guest_on", "ou_bridge_guest", "guest with switch", false, "", "", "")
	outcome, err = bridge.Process(ctx, channel, guestOn, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, "guest message was ignored: %s", outcome.Reason)
	guestOnMessage := roomMessage("om_bridge_guest_on")
	require.NotNil(t, guestOnMessage)
	require.Equal(t, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_GUEST, guestOnMessage.SenderKind)
	require.Contains(t, func() []string {
		var contents []string
		for _, message := range unread(true) {
			contents = append(contents, message.Content)
		}
		return contents
	}(), "guest with switch")
	setGuestSwitch(false)

	// A thread reply without thread_id resolves through its root message; a
	// mention subscribes the thread before insert so the reply is unread.
	_, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentID, fixture.binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{WakePolicy: &mentionOnly})
	require.NoError(t, err)
	rootMessage := roomMessage("om_bridge_owner_1")
	require.NotNil(t, rootMessage)
	threadReply := groupMessageEvent(fixture.chatID, "om_bridge_thread_1", memberOpenID, "thread question", true, "", "om_bridge_owner_1", "om_bridge_owner_1")
	outcome, err = bridge.Process(ctx, channel, threadReply, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, "thread reply was ignored: %s", outcome.Reason)
	threadRow := roomMessage("om_bridge_thread_1")
	require.NotNil(t, threadRow)
	require.NotNil(t, threadRow.ThreadRootMessageID)
	require.Equal(t, rootMessage.ID, *threadRow.ThreadRootMessageID)
	subscribed, err := testEnv.Store.IsQualityAgentThreadParticipant(ctx, conversationID, rootMessage.ID, agentID)
	require.NoError(t, err)
	require.True(t, subscribed)
	followUp := groupMessageEvent(fixture.chatID, "om_bridge_thread_2", memberOpenID, "follow up without mention", false, "omt_bridge", "om_bridge_owner_1", "om_bridge_thread_1")
	outcome, err = bridge.Process(ctx, channel, followUp, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, "thread follow-up was ignored: %s", outcome.Reason)
	followUpRow := roomMessage("om_bridge_thread_2")
	require.NotNil(t, followUpRow)
	require.NotNil(t, followUpRow.ThreadRootMessageID)
	require.Equal(t, rootMessage.ID, *followUpRow.ThreadRootMessageID)
	threads, err := testEnv.Store.ListQualityAgentGroupThreadUpdates(ctx, agentID, false)
	require.NoError(t, err)
	require.Len(t, threads, 1)
	require.GreaterOrEqual(t, threads[0].NewReplyCount, int32(2))

	// A pending binding processes nothing and answers a mention with guidance.
	pending, _, err := testEnv.Store.CreateQualityAgentGroupBinding(ctx, &store.CreateQualityAgentGroupBindingInput{
		WorkspaceID:    fixture.agent.env.workspaceID,
		AgentID:        agentID,
		ChannelID:      channel.ID,
		ExternalChatID: fixture.chatID + "_pending_bridge",
		Title:          "Pending bridge group",
		AutoApprove:    false,
		PendingTTL:     time.Hour,
	})
	require.NoError(t, err)
	pendingMention := groupMessageEvent(fixture.chatID+"_pending_bridge", "om_bridge_pending_1", fixture.ownerOpenID, "pending mention", true, "", "", "")
	outcome, err = bridge.Process(ctx, channel, pendingMention, nil)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	pendingMessages, err := testEnv.Store.ListQualityAgentRoomMessages(ctx, &store.FindQualityAgentRoomMessage{ConversationID: pending.ConversationID})
	require.NoError(t, err)
	require.Empty(t, pendingMessages, "a pending binding stores no room messages")

	// A paused agent stores nothing and wakes nobody.
	_, err = testEnv.Store.UpdateQualityAgentState(ctx, agentID, store.QualityAgentStatePaused)
	require.NoError(t, err)
	pausedEvent := groupMessageEvent(fixture.chatID, "om_bridge_paused_1", memberOpenID, "paused agent", true, "", "", "")
	beforePaused := len(unread(false))
	outcome, err = bridge.Process(ctx, channel, pausedEvent, nil)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	require.Contains(t, outcome.Reason, "suspended")
	require.Nil(t, roomMessage("om_bridge_paused_1"))
	require.Len(t, unread(false), beforePaused)
	_, err = testEnv.Store.UpdateQualityAgentState(ctx, agentID, store.QualityAgentStateActive)
	require.NoError(t, err)

	// An agent reply queued through store.ReplyQualityAgentRoom is delivered in
	// the message's thread and records its external id on the room row.
	collab, err = testEnv.Store.EnsureQualityAgentCollabSession(ctx, fixture.agent.env.workspaceID, agentID)
	require.NoError(t, err)
	current, err := testEnv.Store.GetQualityAgentConversationByID(ctx, conversationID)
	require.NoError(t, err)
	replyTo := rootMessage.ID
	replied, err := testEnv.Store.ReplyQualityAgentRoom(ctx, &store.QualityAgentRoomReplyInput{
		AgentID:              agentID,
		ConversationID:       conversationID,
		BaseVersion:          current.Version,
		ReplyToRoomMessageID: &replyTo,
		Content:              "Here is the answer from the group lane.",
		TranscriptSessionID:  collab.ID,
		TranscriptWake:       1,
		TranscriptTurn:       1,
		SenderName:           "Agent",
	})
	require.NoError(t, err)
	require.False(t, replied.Conflict)
	require.NoError(t, worker.Process(ctx))
	sent = client.messages()
	replySent := sent[len(sent)-1]
	require.Equal(t, rootMessage.ExternalMessageID, replySent.replyTo)
	require.True(t, replySent.inThread)
	require.Equal(t, "Here is the answer from the group lane.", replySent.text)
	var recordedExternalID string
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx,
		`SELECT external_message_id FROM quality_agent_room_message WHERE id = $1`, replied.RoomMessage.ID).Scan(&recordedExternalID))
	require.NotEmpty(t, recordedExternalID)
}

func TestQualityAgentGroupLifecycleAndReconcileEndToEnd(t *testing.T) {
	ctx := context.Background()
	fixture := newGroupFixture(t)
	agentID := fixture.agent.agent.ID
	channel := fixture.channel
	workspaceID := fixture.agent.env.workspaceID
	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	bridge := agentim.NewBridge(testEnv.Store, service)
	notifier := &fakeGroupBindingNotifier{}
	bridge.SetGroupBindingNotifier(notifier)
	worker := agentim.NewOutboxWorker(testEnv.Store)
	client := &fakeOutboundClient{}
	worker.SetAdapterFactory(outboundAdapterFactory(client))
	worker.SetSendInterval(0)

	ownerOpenID := fixture.ownerOpenID
	newOwnedChat := "oc_it_life_owned"
	newPendingChat := "oc_it_life_pending"
	externalChat := "oc_it_life_external"
	api := newFakeGroupChatAPI(
		ch.ChatInfo{ChatID: fixture.chatID, Name: "Integration group", Mode: "group", Owner: channelSender(ownerOpenID, "")},
		ch.ChatInfo{ChatID: newOwnedChat, Name: "Owner created group", Mode: "group", Owner: channelSender(ownerOpenID, "")},
		ch.ChatInfo{ChatID: newPendingChat, Name: "Member created group", Mode: "group", Owner: channelSender("ou_life_other_owner", "")},
		ch.ChatInfo{ChatID: externalChat, Name: "External group", Mode: "group", External: true},
	)

	// The owner adds the bot to a new group: the binding activates and a welcome
	// is queued once.
	botAdded := groupLifecycleEvent("evt_life_add_owned", ch.ChatLifecycleBotAdded, newOwnedChat, ownerOpenID, nil)
	outcome, err := bridge.Process(ctx, channel, botAdded, api)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, "bot added was ignored: %s", outcome.Reason)
	owned, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, channel.ID, newOwnedChat)
	require.NoError(t, err)
	require.NotNil(t, owned)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, owned.Status)
	require.NoError(t, worker.Process(ctx))
	sent := client.messages()
	require.Len(t, sent, 1)
	require.Equal(t, newOwnedChat, sent[0].chatID)
	require.Contains(t, sent[0].text, fixture.agent.agent.DisplayName)
	require.Len(t, notifier.snapshot(), 1)
	require.Equal(t, "active", notifier.snapshot()[0].State)
	require.Equal(t, "approved", notifier.snapshot()[0].Reason)
	// A repeated event does not duplicate the welcome.
	_, err = bridge.Process(ctx, channel, botAdded, api)
	require.NoError(t, err)
	require.NoError(t, worker.Process(ctx))
	require.Len(t, client.messages(), 1)

	// Someone else adds the bot: the binding waits for the owner's approval.
	botAddedPending := groupLifecycleEvent("evt_life_add_pending", ch.ChatLifecycleBotAdded, newPendingChat, "ou_life_other_owner", nil)
	outcome, err = bridge.Process(ctx, channel, botAddedPending, api)
	require.NoError(t, err)
	require.False(t, outcome.Ignored)
	pending, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, channel.ID, newPendingChat)
	require.NoError(t, err)
	require.NotNil(t, pending)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING, pending.Status)
	var pendingNotices []agentim.GroupBindingNotice
	for _, notice := range notifier.snapshot() {
		if notice.BindingResourceID == pending.ResourceID {
			pendingNotices = append(pendingNotices, notice)
		}
	}
	require.Len(t, pendingNotices, 1)
	require.Equal(t, "pending", pendingNotices[0].State)
	require.Equal(t, "awaiting_approval", pendingNotices[0].Reason)

	// An external group is a hard reject: no binding is created.
	botAddedExternal := groupLifecycleEvent("evt_life_add_external", ch.ChatLifecycleBotAdded, externalChat, ownerOpenID, nil)
	outcome, err = bridge.Process(ctx, channel, botAddedExternal, api)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	require.Contains(t, outcome.Reason, "external")
	externalBinding, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, channel.ID, externalChat)
	require.NoError(t, err)
	require.Nil(t, externalBinding)

	// A chat that becomes external is revoked immediately.
	api.setChat(ch.ChatInfo{ChatID: newPendingChat, Name: "Member created group", Mode: "group", External: true})
	updatedExternal := groupLifecycleEvent("evt_life_ext", ch.ChatLifecycleUpdated, newPendingChat, "ou_life_other_owner", nil)
	outcome, err = bridge.Process(ctx, channel, updatedExternal, api)
	require.NoError(t, err)
	require.False(t, outcome.Ignored)
	revoked, err := testEnv.Store.GetQualityAgentGroupBinding(ctx, agentID, pending.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED, revoked.Status)
	notices := notifier.snapshot()
	require.Equal(t, "revoked", notices[len(notices)-1].State)
	require.Equal(t, "external", notices[len(notices)-1].Reason)

	// A rename writes a SYSTEM note and updates the room title.
	api.setChat(ch.ChatInfo{ChatID: newOwnedChat, Name: "Owner created group v2", Mode: "group", Owner: channelSender(ownerOpenID, "")})
	renamed := groupLifecycleEvent("evt_life_rename", ch.ChatLifecycleUpdated, newOwnedChat, ownerOpenID, nil)
	outcome, err = bridge.Process(ctx, channel, renamed, api)
	require.NoError(t, err)
	require.False(t, outcome.Ignored)
	conversation, err := testEnv.Store.GetQualityAgentConversationByID(ctx, owned.ConversationID)
	require.NoError(t, err)
	require.Equal(t, "Owner created group v2", conversation.Title)
	renameNote, err := testEnv.Store.GetQualityAgentRoomMessageByExternalMessageID(ctx, owned.ConversationID, "system:evt_life_rename")
	require.NoError(t, err)
	require.NotNil(t, renameNote)
	require.Equal(t, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_SYSTEM, renameNote.SenderKind)
	require.Contains(t, renameNote.Content, "Owner created group v2")

	// A membership change writes a SYSTEM note without waking the agent.
	added := groupLifecycleEvent("evt_life_member", ch.ChatLifecycleUserAdded, newOwnedChat, ownerOpenID,
		&ch.ChatLifecycle{AddedUsers: []ch.Sender{channelSender("ou_life_new_member", "")}})
	outcome, err = bridge.Process(ctx, channel, added, api)
	require.NoError(t, err)
	require.False(t, outcome.Ignored)
	membershipNote, err := testEnv.Store.GetQualityAgentRoomMessageByExternalMessageID(ctx, owned.ConversationID, "system:evt_life_member")
	require.NoError(t, err)
	require.NotNil(t, membershipNote)
	require.Equal(t, storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_SYSTEM, membershipNote.SenderKind)
	unread, err := testEnv.Store.ListQualityAgentUnreadGroupMessages(ctx, agentID, owned.ConversationID, 0, false, 20)
	require.NoError(t, err)
	require.Empty(t, unread, "system notes never wake the agent")

	// Removing the bot revokes the binding and archives the room.
	removed := groupLifecycleEvent("evt_life_bot_removed", ch.ChatLifecycleBotRemoved, newOwnedChat, "ou_life_other_owner", nil)
	outcome, err = bridge.Process(ctx, channel, removed, api)
	require.NoError(t, err)
	require.False(t, outcome.Ignored)
	afterRemove, err := testEnv.Store.GetQualityAgentGroupBinding(ctx, agentID, owned.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED, afterRemove.Status)
	notices = notifier.snapshot()
	require.Equal(t, "revoked", notices[len(notices)-1].State)
	require.Equal(t, "removed", notices[len(notices)-1].Reason)

	// Reconcile: a live binding whose chat is gone is revoked, chats the bot is
	// in are bound (active when the owner owns the chat, pending otherwise), and
	// an external chat is not bound.
	reconcileFixture := newGroupFixture(t)
	removedChat := reconcileFixture.chatID + "_reconcile_removed"
	stale, _, err := testEnv.Store.CreateQualityAgentGroupBinding(ctx, &store.CreateQualityAgentGroupBindingInput{
		WorkspaceID:    workspaceID,
		AgentID:        reconcileFixture.agent.agent.ID,
		ChannelID:      reconcileFixture.channel.ID,
		ExternalChatID: removedChat,
		Title:          "Soon removed",
		AutoApprove:    true,
	})
	require.NoError(t, err)
	ownerReconcileChat := reconcileFixture.chatID + "_reconcile_owned"
	pendingReconcileChat := reconcileFixture.chatID + "_reconcile_pending"
	externalReconcileChat := reconcileFixture.chatID + "_reconcile_external"
	reconcileAPI := newFakeGroupChatAPI(
		ch.ChatInfo{ChatID: reconcileFixture.chatID, Name: "Integration group", Mode: "group", Owner: channelSender(reconcileFixture.ownerOpenID, "")},
		ch.ChatInfo{ChatID: ownerReconcileChat, Name: "Reconciled owner group", Mode: "group", Owner: channelSender(reconcileFixture.ownerOpenID, "")},
		ch.ChatInfo{ChatID: pendingReconcileChat, Name: "Reconciled pending group", Mode: "group", Owner: channelSender("ou_reconcile_other", "")},
		ch.ChatInfo{ChatID: externalReconcileChat, Name: "Reconciled external group", Mode: "group", External: true},
	)
	reconcileNotifier := &fakeGroupBindingNotifier{}
	reconciler := agentim.NewReconciler(testEnv.Store)
	reconciler.SetGroupBindingNotifier(reconcileNotifier)
	err = reconciler.Reconcile(ctx, []*store.QualityAgentChannelMessage{reconcileFixture.channel},
		func(context.Context, *store.QualityAgentChannelMessage) (ch.Adapter, error) {
			return reconcileAPI, nil
		})
	require.NoError(t, err)
	gone, err := testEnv.Store.GetQualityAgentGroupBinding(ctx, reconcileFixture.agent.agent.ID, stale.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED, gone.Status)
	reconciledOwner, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, reconcileFixture.channel.ID, ownerReconcileChat)
	require.NoError(t, err)
	require.NotNil(t, reconciledOwner)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, reconciledOwner.Status)
	reconciledPending, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, reconcileFixture.channel.ID, pendingReconcileChat)
	require.NoError(t, err)
	require.NotNil(t, reconciledPending)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING, reconciledPending.Status)
	reconciledExternal, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, reconcileFixture.channel.ID, externalReconcileChat)
	require.NoError(t, err)
	require.Nil(t, reconciledExternal)
	var activeNotice, removedNotice bool
	for _, notice := range reconcileNotifier.snapshot() {
		if notice.BindingResourceID == reconciledOwner.ResourceID && notice.State == "active" {
			activeNotice = true
		}
		if notice.BindingResourceID == stale.ResourceID && notice.State == "revoked" {
			removedNotice = true
		}
	}
	require.True(t, activeNotice)
	require.True(t, removedNotice)

	// A ListChats failure must not revoke anything.
	reconcileAPI.SetListChatsError(errors.New("temporary outage"))
	err = reconciler.Reconcile(ctx, []*store.QualityAgentChannelMessage{reconcileFixture.channel},
		func(context.Context, *store.QualityAgentChannelMessage) (ch.Adapter, error) {
			return reconcileAPI, nil
		})
	require.Error(t, err)
	stillOwner, err := testEnv.Store.GetQualityAgentGroupBinding(ctx, reconcileFixture.agent.agent.ID, reconciledOwner.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, stillOwner.Status)
	_, err = testEnv.Store.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_conversation_binding SET expires_at = NOW() - INTERVAL '1 minute' WHERE id = $1`, reconciledPending.ID)
	require.NoError(t, err)
	require.NoError(t, reconciler.ExpirePending(ctx))
	expired, err := testEnv.Store.GetQualityAgentGroupBinding(ctx, reconcileFixture.agent.agent.ID, reconciledPending.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED, expired.Status)
}
