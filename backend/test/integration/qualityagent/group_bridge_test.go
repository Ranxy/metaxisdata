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
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func groupMessageEvent(chatID, messageID, openID, text string, mentionedBot bool, threadID, rootID, parentID string) *feishu.Event {
	return &feishu.Event{
		EventID:   "evt_" + messageID,
		EventType: "im.message.receive_v1",
		Kind:      feishu.EventMessage,
		Message: &feishu.MessageEvent{
			MessageID:    messageID,
			ChatID:       chatID,
			ChatType:     "group",
			MessageType:  "text",
			Text:         text,
			ThreadID:     threadID,
			RootID:       rootID,
			ParentID:     parentID,
			SenderOpenID: openID,
			SenderType:   "user",
			MentionedBot: mentionedBot,
		},
	}
}

func groupLifecycleEvent(eventID, eventType, chatID, operatorOpenID string, chat *feishu.ChatLifecycle) *feishu.Event {
	lifecycle := &feishu.ChatLifecycle{EventType: eventType, ChatID: chatID, OperatorOpenID: operatorOpenID}
	if chat != nil {
		*lifecycle = *chat
		lifecycle.EventType = eventType
		lifecycle.ChatID = chatID
		if lifecycle.OperatorOpenID == "" {
			lifecycle.OperatorOpenID = operatorOpenID
		}
	}
	return &feishu.Event{
		EventID:   eventID,
		EventType: eventType,
		Kind:      feishu.EventChatLifecycle,
		Chat:      lifecycle,
	}
}

type fakeGroupChatAPI struct {
	mu      sync.Mutex
	chats   []feishu.ChatInfo
	infos   map[string]feishu.ChatInfo
	listErr error
}

func newFakeGroupChatAPI(chats ...feishu.ChatInfo) *fakeGroupChatAPI {
	api := &fakeGroupChatAPI{infos: map[string]feishu.ChatInfo{}}
	for _, chat := range chats {
		api.chats = append(api.chats, chat)
		api.infos[chat.ChatID] = chat
	}
	return api
}

func (f *fakeGroupChatAPI) setChat(info feishu.ChatInfo) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.infos[info.ChatID] = info
	f.chats = nil
	for _, chat := range f.infos {
		f.chats = append(f.chats, chat)
	}
}

func (f *fakeGroupChatAPI) ChatInfo(_ context.Context, chatID string) (*feishu.ChatInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	info, ok := f.infos[chatID]
	if !ok {
		return nil, &feishu.APIError{HTTPStatus: http.StatusNotFound, Code: 230002, Msg: "the bot is not in the chat"}
	}
	value := info
	return &value, nil
}

func (f *fakeGroupChatAPI) ListChats(_ context.Context) ([]feishu.ChatInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	return append([]feishu.ChatInfo(nil), f.chats...), nil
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
	worker.SetClientFactory(func(_, _ string) agentim.OutboundClient { return client })
	worker.SetSendInterval(0)

	agentID := fixture.agent.agent.ID
	channel := fixture.channel
	conversationID := fixture.conversation.ID
	member := fixture.addMember(t, "bridge-member")
	memberOpenID := fmt.Sprintf("ou_it_group_member_%d", fixtureSequence.Add(1))
	memberLink, err := testEnv.Store.CreateQualityAgentLinkCode(ctx, fixture.agent.env.workspaceID, channel.ID, int32(member.ID))
	require.NoError(t, err)
	_, err = testEnv.Store.ConsumeQualityAgentLinkCode(ctx, channel.ID, memberLink.Code, memberOpenID, "on_it_group_member", "tenant_it", "Group Member")
	require.NoError(t, err)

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
	// gets one rate-limited guidance.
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
	// The same sender mentioning again inside the bucket is deduplicated.
	strangerAgain := groupMessageEvent(fixture.chatID, "om_bridge_stranger_3", "ou_bridge_stranger", "stranger mention again", true, "", "", "")
	_, err = bridge.Process(ctx, channel, strangerAgain, nil)
	require.NoError(t, err)
	require.NoError(t, worker.Process(ctx))
	require.Len(t, client.messages(), len(sent), "guidance is rate-limited per sender and window")
	var unboundOutbound int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quality_agent_outbound_message
		WHERE channel_id = $1 AND external_chat_id = $2 AND conversation_id IS NULL`,
		channel.ID, fixture.chatID).Scan(&unboundOutbound))
	require.Equal(t, 1, unboundOutbound)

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
		next.FeishuGuestReadOnly = enabled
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
	worker.SetClientFactory(func(_, _ string) agentim.OutboundClient { return client })
	worker.SetSendInterval(0)

	ownerOpenID := fixture.ownerOpenID
	newOwnedChat := "oc_it_life_owned"
	newPendingChat := "oc_it_life_pending"
	externalChat := "oc_it_life_external"
	api := newFakeGroupChatAPI(
		feishu.ChatInfo{ChatID: fixture.chatID, Name: "Integration group", ChatMode: "group", OwnerID: ownerOpenID, ChatStatus: "normal"},
		feishu.ChatInfo{ChatID: newOwnedChat, Name: "Owner created group", ChatMode: "group", OwnerID: ownerOpenID, ChatStatus: "normal"},
		feishu.ChatInfo{ChatID: newPendingChat, Name: "Member created group", ChatMode: "group", OwnerID: "ou_life_other_owner", ChatStatus: "normal"},
		feishu.ChatInfo{ChatID: externalChat, Name: "External group", ChatMode: "group", External: true, ChatStatus: "normal"},
	)

	// The owner adds the bot to a new group: the binding activates and a welcome
	// is queued once.
	botAdded := groupLifecycleEvent("evt_life_add_owned", "im.chat.member.bot.added_v1", newOwnedChat, ownerOpenID, nil)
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
	botAddedPending := groupLifecycleEvent("evt_life_add_pending", "im.chat.member.bot.added_v1", newPendingChat, "ou_life_other_owner", nil)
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
	botAddedExternal := groupLifecycleEvent("evt_life_add_external", "im.chat.member.bot.added_v1", externalChat, ownerOpenID, nil)
	outcome, err = bridge.Process(ctx, channel, botAddedExternal, api)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	require.Contains(t, outcome.Reason, "external")
	externalBinding, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, channel.ID, externalChat)
	require.NoError(t, err)
	require.Nil(t, externalBinding)

	// A chat that becomes external is revoked immediately.
	api.setChat(feishu.ChatInfo{ChatID: newPendingChat, Name: "Member created group", ChatMode: "group", External: true, ChatStatus: "normal"})
	updatedExternal := groupLifecycleEvent("evt_life_ext", "im.chat.updated_v1", newPendingChat, "ou_life_other_owner", nil)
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
	api.setChat(feishu.ChatInfo{ChatID: newOwnedChat, Name: "Owner created group v2", ChatMode: "group", OwnerID: ownerOpenID, ChatStatus: "normal"})
	renamed := groupLifecycleEvent("evt_life_rename", "im.chat.updated_v1", newOwnedChat, ownerOpenID, nil)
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
	added := groupLifecycleEvent("evt_life_member", "im.chat.member.user.added_v1", newOwnedChat, ownerOpenID,
		&feishu.ChatLifecycle{AddedUserOpenIDs: []string{"ou_life_new_member"}})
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
	removed := groupLifecycleEvent("evt_life_bot_removed", "im.chat.member.bot.deleted_v1", newOwnedChat, "ou_life_other_owner", nil)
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
		feishu.ChatInfo{ChatID: reconcileFixture.chatID, Name: "Integration group", ChatMode: "group", OwnerID: reconcileFixture.ownerOpenID, ChatStatus: "normal"},
		feishu.ChatInfo{ChatID: ownerReconcileChat, Name: "Reconciled owner group", ChatMode: "group", OwnerID: reconcileFixture.ownerOpenID, ChatStatus: "normal"},
		feishu.ChatInfo{ChatID: pendingReconcileChat, Name: "Reconciled pending group", ChatMode: "group", OwnerID: "ou_reconcile_other", ChatStatus: "normal"},
		feishu.ChatInfo{ChatID: externalReconcileChat, Name: "Reconciled external group", ChatMode: "group", External: true, ChatStatus: "normal"},
	)
	reconcileNotifier := &fakeGroupBindingNotifier{}
	reconciler := agentim.NewReconciler(testEnv.Store)
	reconciler.SetGroupBindingNotifier(reconcileNotifier)
	err = reconciler.Reconcile(ctx, []*store.QualityAgentChannelMessage{reconcileFixture.channel},
		func(context.Context, *store.QualityAgentChannelMessage) (agentim.GroupAPI, error) {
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
	reconcileAPI.mu.Lock()
	reconcileAPI.listErr = errors.New("temporary outage")
	reconcileAPI.mu.Unlock()
	err = reconciler.Reconcile(ctx, []*store.QualityAgentChannelMessage{reconcileFixture.channel},
		func(context.Context, *store.QualityAgentChannelMessage) (agentim.GroupAPI, error) {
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
