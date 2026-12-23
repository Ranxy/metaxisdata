//go:build integration

package qualityagent

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	apiv1 "github.com/Ranxy/metaxisdata/backend/api/v1"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/channeltest"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// A non-Feishu adapter drives the bridge, the outbox and reconciliation over
// the neutral channel contract: the room source and transcript idempotency key
// follow the adapter's provider id, cards are sent and updated as CardSpec, and
// a card callback reaches the handler without any Feishu import.
func TestQualityAgentNeutralAdapterDrivesBridgeOutboxCardsAndReconcile(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	active, err := testEnv.Store.UpdateQualityAgentState(ctx, fixture.agent.agent.ID, store.QualityAgentStateActive)
	require.NoError(t, err)
	fixture.agent.agent = active

	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	bridge := agentim.NewBridge(testEnv.Store, service)
	adapter := channeltest.New().WithProvider(ch.Provider("fake"))

	chatID := fmt.Sprintf("oc_it_neutral_%d", fixtureSequence.Add(1))
	messageID := fmt.Sprintf("om_it_neutral_%d", fixtureSequence.Add(1))
	sender := channelSender(fixture.openID, fixture.ownerUnionID)
	sender.Key.Provider = ch.Provider("fake")
	event := &ch.Event{
		EventID:   "evt_" + messageID,
		EventType: "im.message.receive_v1",
		AppID:     fixture.channel.AppID,
		Issuer:    imChannelIssuer,
		Kind:      ch.EventMessage,
		Message: &ch.MessageEvent{
			MessageID:   messageID,
			ChatID:      chatID,
			ChatType:    ch.ChatTypeDirect,
			MessageType: "text",
			Text:        "hello neutral adapter",
			Sender:      sender,
		},
	}
	outcome, err := bridge.Process(ctx, fixture.channel, event, adapter)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, outcome.Reason)

	rooms, err := testEnv.Store.ListQualityAgentRoomMessages(ctx, &store.FindQualityAgentRoomMessage{
		ConversationID: fixture.conversation.ID, Limit: 20,
	})
	require.NoError(t, err)
	var ownerRoom *store.QualityAgentRoomMessage
	for _, room := range rooms {
		if room.ExternalMessageID == messageID {
			ownerRoom = room
		}
	}
	require.NotNil(t, ownerRoom)
	require.Equal(t, "FAKE", ownerRoom.Source, "the room source follows the adapter provider, not a hardcoded label")

	transcript, err := testEnv.Store.GetQualityAgentTranscriptMessageByRoomMessageID(ctx, ownerRoom.ID)
	require.NoError(t, err)
	require.NotNil(t, transcript)
	require.Equal(t, fmt.Sprintf("fake:%d:%s", fixture.channel.ID, messageID), transcript.IdempotencyKey,
		"the transcript idempotency key is scoped by the adapter provider")

	worker := agentim.NewOutboxWorker(testEnv.Store)
	worker.SetAdapterFactory(outboundAdapterFactory(adapter))
	worker.SetSendInterval(0)
	cardContent, err := json.Marshal(ch.CardSpec{Title: "Neutral card", Tone: ch.CardToneInfo, Lines: []string{"one line"}})
	require.NoError(t, err)
	updateContent, err := json.Marshal(ch.CardSpec{Title: "Neutral card updated", Tone: ch.CardToneSuccess, Lines: []string{"done"}})
	require.NoError(t, err)
	outboxChatID := fmt.Sprintf("oc_it_neutral_outbox_%d", fixtureSequence.Add(1))
	for _, input := range []*store.CreateQualityAgentOutboundMessageInput{
		{
			ChannelID:      fixture.channel.ID,
			ExternalChatID: outboxChatID,
			Kind:           storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT,
			Content:        "neutral outbox text",
			IdempotencyKey: fmt.Sprintf("it-neutral-text-%d", fixtureSequence.Add(1)),
		},
		{
			ChannelID:      fixture.channel.ID,
			ExternalChatID: outboxChatID,
			Kind:           storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD,
			Content:        string(cardContent),
			IdempotencyKey: fmt.Sprintf("it-neutral-card-%d", fixtureSequence.Add(1)),
		},
		{
			ChannelID:         fixture.channel.ID,
			ExternalChatID:    outboxChatID,
			ReplyToExternalID: "om_it_neutral_card",
			Kind:              storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD_UPDATE,
			Content:           string(updateContent),
			IdempotencyKey:    fmt.Sprintf("it-neutral-card-update-%d", fixtureSequence.Add(1)),
		},
	} {
		_, err := testEnv.Store.EnqueueQualityAgentOutboundMessage(ctx, input)
		require.NoError(t, err)
	}
	require.NoError(t, worker.Process(ctx))

	var sawText, sawCard bool
	for _, request := range adapter.Sends() {
		if request.ChatID != outboxChatID {
			continue
		}
		if request.Card == nil && request.File == nil && request.Text == "neutral outbox text" {
			sawText = true
		}
		if request.Card != nil && request.Card.Title == "Neutral card" {
			sawCard = true
		}
	}
	require.True(t, sawText, "the outbox sends neutral text through the adapter")
	require.True(t, sawCard, "the outbox renders a neutral CardSpec through the adapter")
	updates := adapter.CardUpdates()
	require.Len(t, updates, 1)
	require.Equal(t, "om_it_neutral_card", updates[0].MessageID)
	require.Equal(t, "Neutral card updated", updates[0].Card.Title)

	handler := &recordingCardHandler{}
	cardBridge := agentim.NewBridge(testEnv.Store, nil)
	cardBridge.SetCardActionHandler(handler)
	cardEvent := &ch.Event{
		EventID:   "evt_it_neutral_card",
		EventType: "card.action.trigger",
		AppID:     fixture.channel.AppID,
		Issuer:    imChannelIssuer,
		Kind:      ch.EventCardAction,
		Card: &ch.CardAction{
			Operator:    channelSender(fixture.openID, fixture.ownerUnionID),
			ChatID:      outboxChatID,
			MessageID:   "om_it_neutral_card",
			ActionValue: map[string]any{"decision": "approve"},
		},
	}
	outcome, err = cardBridge.Process(ctx, fixture.channel, cardEvent, adapter)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, outcome.Reason)
	require.Len(t, handler.actions, 1)
	require.Equal(t, "approve", handler.actions[0].ActionValue["decision"])
	require.Equal(t, fixture.openID, handler.actions[0].Operator.ChannelLocalID)

	group := newGroupFixture(t)
	reconcileAdapter := channeltest.New().WithProvider(ch.Provider("fake"))
	reconcileAdapter.SetChats(ch.ChatInfo{
		ChatID: group.chatID,
		Name:   "Neutral reconcile",
		Mode:   "group",
		Owner:  channelSender(group.ownerOpenID, ""),
	})
	reconciler := agentim.NewReconciler(testEnv.Store)
	require.NoError(t, reconciler.ReconcileChannel(ctx, group.channel, reconcileAdapter))
	updated, err := testEnv.Store.GetQualityAgentConversationByID(ctx, group.conversation.ID)
	require.NoError(t, err)
	require.NotNil(t, updated)
	require.Equal(t, "Neutral reconcile", updated.Title)
}

// A provider that cannot report whether a chat is external never auto-approves
// a group binding, even when the operator is the agent's linked owner. The
// binding waits for the owner's explicit approval in the product.
func TestQualityAgentGroupBindingWithoutExternalFlagWaitsForApproval(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	caps := channeltest.DefaultCapabilities()
	caps.ExternalChatFlag = false
	adapter := channeltest.New().WithProvider(ch.Provider("fake")).WithCapabilities(caps)
	chatID := fmt.Sprintf("oc_it_no_external_%d", fixtureSequence.Add(1))
	adapter.AddChat(ch.ChatInfo{ChatID: chatID, Name: "No external flag group"})

	bridge := agentim.NewBridge(testEnv.Store, nil)
	event := &ch.Event{
		EventID:   fmt.Sprintf("evt_it_no_external_%d", fixtureSequence.Add(1)),
		EventType: "im.chat.member.bot.added_v1",
		AppID:     fixture.channel.AppID,
		Issuer:    imChannelIssuer,
		Kind:      ch.EventChatLifecycle,
		Chat: &ch.ChatLifecycle{
			Kind:     ch.ChatLifecycleBotAdded,
			ChatID:   chatID,
			Operator: channelSender(fixture.openID, fixture.ownerUnionID),
		},
	}
	outcome, err := bridge.Process(ctx, fixture.channel, event, adapter)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, outcome.Reason)
	binding, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, fixture.channel.ID, chatID)
	require.NoError(t, err)
	require.NotNil(t, binding)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING, binding.Status)
	require.Nil(t, binding.ApprovedBy, "the server cannot prove the chat is internal, so it does not auto-approve")
}

type recordingCardHandler struct {
	actions []*ch.CardAction
}

func (h *recordingCardHandler) HandleCardAction(_ context.Context, _ *store.QualityAgentChannelMessage, action *ch.CardAction) (agentim.EventOutcome, error) {
	h.actions = append(h.actions, action)
	return agentim.EventOutcome{}, nil
}
