//go:build integration

package qualityagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	apiv1 "github.com/Ranxy/metaxisdata/backend/api/v1"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/store"
)

type fakeOutboundMessage struct {
	chatID   string
	replyTo  string
	text     string
	fileKey  string
	inThread bool
	kind     string
}

type fakeUpload struct {
	name    string
	data    []byte
	fileKey string
}

type fakeOutboundClient struct {
	mu        sync.Mutex
	sent      []fakeOutboundMessage
	uploads   []fakeUpload
	updates   []fakeCardUpdate
	nextID    int
	nextFile  int
	err       error
	uploadErr error
}

type fakeCardUpdate struct {
	messageID string
	card      string
}

func (*fakeOutboundClient) Provider() ch.Provider { return ch.ProviderFeishu }

func (*fakeOutboundClient) Capabilities() ch.Capabilities {
	return ch.Capabilities{
		DirectMessage: true, GroupChats: true, Threads: true, Mentions: true, RichText: true,
		Cards: true, CardUpdate: true, Files: true, ChatMetadata: true, ChatList: true,
		ExternalChatFlag: true, ChatDissolvedFlag: true, MembershipEvents: true, InboundConnection: true,
	}
}

func (*fakeOutboundClient) BotInfo(context.Context) (ch.BotIdentity, error) {
	return ch.BotIdentity{Provider: ch.ProviderFeishu, ChannelLocalID: "ou_it_bot", DisplayName: "IT Bot"}, nil
}

func (*fakeOutboundClient) Normalize(string, []byte, ch.BotIdentity) (*ch.Event, error) {
	return nil, errors.New("the test adapter does not normalize raw events")
}

func (*fakeOutboundClient) SanitizeRaw(raw []byte) []byte { return raw }

func (*fakeOutboundClient) Start(ctx context.Context, _ func(context.Context, *ch.Event)) error {
	<-ctx.Done()
	return ctx.Err()
}

func (*fakeOutboundClient) ChatInfo(context.Context, string) (*ch.ChatInfo, error) {
	return nil, errors.New("the test adapter has no chat metadata")
}

func (*fakeOutboundClient) ListChats(context.Context) ([]ch.ChatInfo, error) {
	return nil, errors.New("the test adapter has no chat metadata")
}

func (f *fakeOutboundClient) Send(_ context.Context, request ch.SendRequest) (string, error) {
	if request.File != nil {
		f.mu.Lock()
		if f.uploadErr != nil {
			err := f.uploadErr
			f.mu.Unlock()
			return "", err
		}
		if f.err != nil {
			err := f.err
			f.mu.Unlock()
			return "", err
		}
		f.nextFile++
		fileKey := fmt.Sprintf("file_v2_it_%d", f.nextFile)
		f.uploads = append(f.uploads, fakeUpload{name: request.File.Name, data: append([]byte(nil), request.File.Data...), fileKey: fileKey})
		f.mu.Unlock()
		return f.record(request.ChatID, request.ReplyTo, "", fileKey, request.InThread, "file")
	}
	if request.Card != nil {
		cardJSON, err := json.Marshal(request.Card)
		if err != nil {
			return "", err
		}
		return f.record(request.ChatID, request.ReplyTo, string(cardJSON), "", request.InThread, "card")
	}
	return f.record(request.ChatID, request.ReplyTo, request.Text, "", request.InThread, "post")
}

func (f *fakeOutboundClient) record(chatID, replyTo, text, fileKey string, inThread bool, kind string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	f.nextID++
	f.sent = append(f.sent, fakeOutboundMessage{chatID: chatID, replyTo: replyTo, text: text, fileKey: fileKey, inThread: inThread, kind: kind})
	return fmt.Sprintf("om_it_out_%d", f.nextID), nil
}

func (f *fakeOutboundClient) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeOutboundClient) setUploadErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.uploadErr = err
}

func (f *fakeOutboundClient) UpdateCard(_ context.Context, update ch.CardUpdate) error {
	cardJSON, err := json.Marshal(update.Card)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.updates = append(f.updates, fakeCardUpdate{messageID: update.MessageID, card: string(cardJSON)})
	return nil
}

func (f *fakeOutboundClient) messages() []fakeOutboundMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeOutboundMessage(nil), f.sent...)
}

func (f *fakeOutboundClient) uploadedFiles() []fakeUpload {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeUpload(nil), f.uploads...)
}

func (f *fakeOutboundClient) cardUpdates() []fakeCardUpdate {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeCardUpdate(nil), f.updates...)
}

func p2pEvent(channel *store.QualityAgentChannelMessage, openID, chatID, messageID, text string) *ch.Event {
	return &ch.Event{
		EventID:   "evt_" + messageID,
		EventType: "im.message.receive_v1",
		AppID:     channel.AppID,
		Issuer:    imChannelIssuer,
		Kind:      ch.EventMessage,
		Message: &ch.MessageEvent{
			MessageID:   messageID,
			ChatID:      chatID,
			ChatType:    ch.ChatTypeDirect,
			MessageType: "text",
			Text:        text,
			Sender:      channelSender(openID, ""),
		},
	}
}

// The owner DM bridge is exercised through the real API handler and a fake
// Feishu client: link command, owner question, agent reply, quoted ask answer,
// and the unlinked guidance.
func TestQualityAgentOwnerBridgeEndToEnd(t *testing.T) {
	ctx := context.Background()
	fixture := newChannelFixture(t)
	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	bridge := agentim.NewBridge(testEnv.Store, service)
	worker := agentim.NewOutboxWorker(testEnv.Store)
	client := &fakeOutboundClient{}
	worker.SetAdapterFactory(outboundAdapterFactory(client))

	// A one-time code sent to the bot links a new Feishu identity, updates the
	// owner DM's p2p binding and confirms by direct message.
	ownerID := int32(fixture.owner.ID)
	code, err := testEnv.Store.CreateImLinkCode(ctx, &store.CreateImLinkCodeInput{
		WorkspaceID:     fixture.agent.env.workspaceID,
		PrincipalID:     ownerID,
		Provider:        storepb.ImProvider_IM_PROVIDER_FEISHU,
		TargetChannelID: &fixture.channel.ID,
		TargetIssuer:    "tenant_it",
	})
	require.NoError(t, err)
	const (
		p2pOpenID = "ou_it_bridge_owner"
		p2pChatID = "oc_it_bridge_p2p"
	)
	linkEvent := p2pEvent(fixture.channel, p2pOpenID, p2pChatID, "om_it_bridge_link", "link "+code.Code)
	linkEvent.Message.Sender.Key.Subject = fixture.ownerUnionID
	outcome, err := bridge.Process(ctx, fixture.channel, linkEvent, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, "the link command was ignored: %s", outcome.Reason)
	links, err := testEnv.Store.ListImChannelLinksByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.Contains(t, links, fixture.channel.ID)
	require.Equal(t, ownerID, links[fixture.channel.ID].PrincipalID)
	accounts, err := testEnv.Store.ListImAccountsByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.Len(t, accounts, 1, "linking the same stable account adds an alias, not a second account")
	binding, err := testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, fixture.conversation.ID)
	require.NoError(t, err)
	require.NotNil(t, binding)
	require.Equal(t, p2pChatID, binding.ExternalChatID)
	require.NoError(t, worker.Process(ctx))
	sent := client.messages()
	require.Len(t, sent, 1)
	require.Equal(t, p2pChatID, sent[0].chatID)
	require.Equal(t, "post", sent[0].kind)
	require.Contains(t, sent[0].text, "linked")
	require.Contains(t, sent[0].text, "Channel Owner", "the receipt names the linked product account")

	// An owner question enters the LEAD conversation with origin CHANNEL and the
	// pre-inserted room link; no echo is queued.
	question := p2pEvent(fixture.channel, p2pOpenID, p2pChatID, "om_it_bridge_question", "How are the checks?")
	question.Message.Text = "How are the checks?"
	outcome, err = bridge.Process(ctx, fixture.channel, question, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, "the owner question was ignored: %s", outcome.Reason)
	lead, err := testEnv.Store.GetQualityAgentConversation(ctx, fixture.agent.agent.ID)
	require.NoError(t, err)
	messages, err := testEnv.Store.ListQualityAgentTranscriptMessages(ctx, &store.FindQualityAgentTranscriptMessage{
		SessionID: lead.ID, Limit: 50, NewestFirst: true,
	})
	require.NoError(t, err)
	var ownedQuestion *store.QualityAgentTranscriptMessage
	for _, message := range messages {
		if message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL {
			ownedQuestion = message
			break
		}
	}
	require.NotNil(t, ownedQuestion)
	require.Equal(t, "How are the checks?", ownedQuestion.Content)
	require.NotNil(t, ownedQuestion.RoomMessageID)
	require.NotNil(t, lead.NextWakeAt, "the owner message must make the lead due")
	// The product conversation read must include the Feishu-origin owner turn:
	// the two surfaces show the same conversation.
	frontOffice, err := testEnv.Store.ListQualityAgentTranscriptMessages(ctx, &store.FindQualityAgentTranscriptMessage{
		SessionID:       lead.ID,
		FrontOfficeOnly: true,
		Limit:           50,
	})
	require.NoError(t, err)
	visibleFromFeishu := false
	for _, message := range frontOffice {
		if message.ID == ownedQuestion.ID {
			visibleFromFeishu = true
		}
	}
	require.True(t, visibleFromFeishu, "a Feishu-origin owner message must appear in the product conversation")
	questionOutbox, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx,
		fmt.Sprintf("feishu:%d:om_it_bridge_question", fixture.channel.ID))
	require.NoError(t, err)
	require.Empty(t, questionOutbox, "a Feishu question does not echo")

	// A model reply is room history and reaches Feishu; the external id is stored
	// on both the outbox row and the room message.
	reply, err := testEnv.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID:      lead.ID,
		WorkspaceID:    fixture.agent.env.workspaceID,
		Wake:           lead.WakeCount + 2,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content:        "Everything is passing.",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "it-bridge-reply",
	})
	require.NoError(t, err)
	require.NotNil(t, reply.RoomMessageID)
	require.NoError(t, worker.Process(ctx))
	sent = client.messages()
	require.Len(t, sent, 2)
	require.Equal(t, p2pChatID, sent[1].chatID)
	require.Equal(t, "Everything is passing.", sent[1].text)
	require.Equal(t, "post", sent[1].kind)
	replyOutbox, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx,
		fmt.Sprintf("owner-outbox:%d", reply.ID))
	require.NoError(t, err)
	require.Len(t, replyOutbox, 1)
	require.Equal(t, storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT, replyOutbox[0].State)
	require.Equal(t, "om_it_out_2", replyOutbox[0].ExternalMessageID)
	var roomExternalID string
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx,
		`SELECT external_message_id FROM quality_agent_room_message WHERE id = $1`,
		*reply.RoomMessageID).Scan(&roomExternalID))
	require.Equal(t, "om_it_out_2", roomExternalID)

	// A quoted ask answer is routed to the open ask: the question card is sent,
	// the owner quotes it and answers in natural language, and the ask closes.
	ask, err := testEnv.Store.CreateQualityAgentAskAtomic(ctx, &store.QualityAgentAskMessage{
		WorkspaceID: fixture.agent.env.workspaceID,
		AgentID:     fixture.agent.agent.ID,
		Kind:        store.QualityAgentAskKindQuestion,
		Title:       "Pause the check?",
		Question:    "Should I pause the check?",
		Questions: []*storepb.QualityAgentAskQuestion{{
			Id:       "q1",
			Question: "Should I pause the check?",
		}},
	}, lead, &store.QualityAgentTranscriptMessage{
		Wake:           lead.WakeCount + 3,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content:        "Should I pause the check?",
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_QUESTION,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "it-bridge-ask-question",
	}, nil, time.Now().UTC())
	require.NoError(t, err)
	require.NoError(t, worker.Process(ctx))
	sent = client.messages()
	require.Len(t, sent, 3)
	require.Equal(t, "Should I pause the check?", sent[2].text)
	require.Equal(t, "post", sent[2].kind)
	// Find the ask's outbox row through the room message; its external id is the
	// message the owner quotes.
	var askExternalID string
	err = testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT external_message_id FROM quality_agent_outbound_message
		WHERE transcript_message_id = (
			SELECT id FROM quality_agent_message
			WHERE session_id = $1 AND intent = $2 ORDER BY id DESC LIMIT 1
		)`, lead.ID, int16(storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_QUESTION)).Scan(&askExternalID)
	require.NoError(t, err)
	require.Equal(t, "om_it_out_3", askExternalID)

	answerEvent := p2pEvent(fixture.channel, p2pOpenID, p2pChatID, "om_it_bridge_answer", "Yes, pause it.")
	answerEvent.Message.ParentID = askExternalID
	outcome, err = bridge.Process(ctx, fixture.channel, answerEvent, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, "the quoted answer was ignored: %s", outcome.Reason)
	answered, err := testEnv.Store.GetQualityAgentAskByResourceID(ctx, ask.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentAskStatusResolved, answered.Status,
		"an ask without outstanding requests resolves once answered")
	lead, err = testEnv.Store.GetQualityAgentConversation(ctx, fixture.agent.agent.ID)
	require.NoError(t, err)
	answerMessages, err := testEnv.Store.ListQualityAgentTranscriptMessages(ctx, &store.FindQualityAgentTranscriptMessage{
		SessionID: lead.ID, Limit: 10, NewestFirst: true,
	})
	require.NoError(t, err)
	var answerRow *store.QualityAgentTranscriptMessage
	for _, message := range answerMessages {
		if message.Intent == storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER {
			answerRow = message
			break
		}
	}
	require.NotNil(t, answerRow)
	require.Equal(t, storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL, answerRow.Origin)
	require.Equal(t, dataquality.AskName(answered), answerRow.ReplyTo)
	answerOutbox, err := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx,
		fmt.Sprintf("owner-outbox:%d", answerRow.ID))
	require.NoError(t, err)
	require.Empty(t, answerOutbox, "a Feishu answer does not echo")

	// An unlinked sender gets one short instruction and no access.
	stranger := p2pEvent(fixture.channel, "ou_it_stranger", "oc_it_stranger", "om_it_stranger", "show me everything")
	outcome, err = bridge.Process(ctx, fixture.channel, stranger, nil)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	require.Equal(t, "unlinked", outcome.Reason)
	require.NoError(t, worker.Process(ctx))
	sent = client.messages()
	require.Len(t, sent, 4)
	require.Equal(t, "oc_it_stranger", sent[3].chatID)
	require.Contains(t, sent[3].text, "link")
}
