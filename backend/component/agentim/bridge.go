// Package agentim holds the quality agents' external-channel bridge: inbound
// owner direct messages and group messages, identity linking, group binding
// lifecycle, outbound delivery and the pieces the runner needs to connect a
// Feishu application.
package agentim

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// guidanceWindow suppresses repeated "link your account" or "owner only"
	// replies to one sender in one chat.
	guidanceWindow = 10 * time.Minute
	// maxGuidanceText bounds a user-facing refusal; the product detail stays in
	// the UI.
	maxGuidanceText = 500
)

// EventOutcome says whether the bridge handled a channel event or deliberately
// ignored it. An ignored event is terminal; an error is retried by the runner.
type EventOutcome struct {
	Ignored bool
	Reason  string
}

// groupBindingHooks carries the side effects the live bridge and the reconciler
// share when a group binding is created or revoked: owner notifications, the
// group welcome and the lifecycle counters.
type groupBindingHooks struct {
	store    *store.Store
	notifier GroupBindingNotifier
	metrics  *metrics.Metrics
}

// Bridge processes normalized channel events: owner direct messages, group
// messages and group chat lifecycle events.
type Bridge struct {
	*groupBindingHooks
	handler      OwnerChannelHandler
	cardHandler  CardActionHandler
	now          func() time.Time
	loadSettings func(ctx context.Context) (dataquality.Settings, error)
}

// NewBridge builds the inbound bridge over the store and the owner-lane
// handler.
func NewBridge(stores *store.Store, handler OwnerChannelHandler) *Bridge {
	return &Bridge{
		groupBindingHooks: &groupBindingHooks{store: stores},
		handler:           handler,
		now:               func() time.Time { return time.Now().UTC() },
		loadSettings: func(ctx context.Context) (dataquality.Settings, error) {
			return dataquality.LoadSettings(ctx, stores)
		},
	}
}

// SetGroupBindingNotifier wires the owner notifications for group-binding
// lifecycle changes. Nil disables notifications.
func (b *Bridge) SetGroupBindingNotifier(notifier GroupBindingNotifier) {
	b.notifier = notifier
}

// SetMetrics wires the group message, binding and outbound counters. Nil
// disables instrumentation.
func (b *Bridge) SetMetrics(m *metrics.Metrics) {
	b.metrics = m
}

// SetCardActionHandler wires the owner-facing card callback decider. Nil
// ignores card callbacks; product approval remains the authority.
func (b *Bridge) SetCardActionHandler(handler CardActionHandler) {
	b.cardHandler = handler
}

// Process handles one accepted event. api is the chat-metadata client for the
// channel; group lifecycle events need it, while direct and group messages work
// without it. Process returns an error only when the event should be retried; a
// permanent refusal is recorded as ignored after the user has been told what to
// do.
func (b *Bridge) Process(ctx context.Context, channel *store.QualityAgentChannelMessage, event *feishu.Event, api GroupAPI) (EventOutcome, error) {
	if channel == nil || event == nil {
		return EventOutcome{Ignored: true, Reason: "missing channel or event"}, nil
	}
	if event.AppID != "" && channel.AppID != "" && event.AppID != channel.AppID {
		return EventOutcome{Ignored: true, Reason: "event belongs to another app"}, nil
	}
	if event.TenantKey != "" && channel.TenantKey != "" && event.TenantKey != channel.TenantKey {
		return EventOutcome{Ignored: true, Reason: "event belongs to another tenant"}, nil
	}
	switch event.Kind {
	case feishu.EventMessage:
		if event.Message == nil {
			return EventOutcome{Ignored: true, Reason: "message event has no body"}, nil
		}
		return b.processMessage(ctx, channel, event)
	case feishu.EventChatLifecycle:
		return b.processChatLifecycle(ctx, channel, event, api)
	case feishu.EventCardAction:
		if event.Card == nil {
			return EventOutcome{Ignored: true, Reason: "card action has no body"}, nil
		}
		if b.cardHandler == nil {
			return EventOutcome{Ignored: true, Reason: "card actions are not enabled"}, nil
		}
		return b.cardHandler.HandleCardAction(ctx, channel, event.Card)
	case feishu.EventUnknown:
		return EventOutcome{Ignored: true, Reason: "event type is not handled in this batch"}, nil
	default:
		return EventOutcome{Ignored: true, Reason: "event type is not handled in this batch"}, nil
	}
}

func (b *Bridge) processMessage(ctx context.Context, channel *store.QualityAgentChannelMessage, event *feishu.Event) (EventOutcome, error) {
	message := event.Message
	if message.SenderType != "user" {
		return EventOutcome{Ignored: true, Reason: "bot message"}, nil
	}
	switch message.ChatType {
	case "p2p":
		return b.processDirectMessage(ctx, channel, event)
	case "group":
		return b.processGroupMessage(ctx, channel, event)
	default:
		return EventOutcome{Ignored: true, Reason: "chat type is not handled"}, nil
	}
}

// processDirectMessage handles the owner DM lane: a link command or the owner's
// conversation message.
func (b *Bridge) processDirectMessage(ctx context.Context, channel *store.QualityAgentChannelMessage, event *feishu.Event) (EventOutcome, error) {
	message := event.Message
	text := strings.TrimSpace(message.Text)
	if text == "" {
		return EventOutcome{Ignored: true, Reason: "message has no text"}, nil
	}
	if message.MessageID == "" {
		return EventOutcome{Ignored: true, Reason: "message has no id"}, nil
	}
	if channel.AgentID == 0 {
		return EventOutcome{Ignored: true, Reason: "channel is not bound to an agent"}, nil
	}
	agent, err := b.store.GetQualityAgentByID(ctx, channel.AgentID)
	if err != nil {
		return EventOutcome{}, err
	}
	if agent == nil {
		return EventOutcome{Ignored: true, Reason: "bound agent no longer exists"}, nil
	}
	if code, ok := parseQualityAgentLinkCommand(text); ok {
		return b.processLinkCommand(ctx, channel, agent, message, event.TenantKey, code)
	}
	identity, err := b.store.GetQualityAgentExternalIdentity(ctx, channel.ID, message.SenderOpenID)
	if err != nil {
		return EventOutcome{}, err
	}
	if identity == nil {
		return b.guide(ctx, channel, message.ChatID, message.SenderOpenID, "unlinked",
			"Your Feishu account is not linked to metaxisdata yet. Open metaxisdata, generate a link code for this channel, then send `link <code>` here.")
	}
	sender, err := b.store.GetUserByID(ctx, int(identity.PrincipalID))
	if err != nil {
		return EventOutcome{}, err
	}
	if sender == nil || sender.MemberDeleted || sender.Type != storepb.PrincipalType_END_USER {
		return b.guide(ctx, channel, message.ChatID, message.SenderOpenID, "inactive",
			"Your linked metaxisdata account is no longer active. Contact an administrator, or link an active account again.")
	}
	if agent.OwnerPrincipalID == nil || *agent.OwnerPrincipalID != identity.PrincipalID {
		return b.guide(ctx, channel, message.ChatID, message.SenderOpenID, "not-owner",
			"This bot only chats privately with the agent's owner. Use it in a group, or ask the owner to handle this.")
	}
	if agent.State == store.QualityAgentStateDisabled {
		return b.guide(ctx, channel, message.ChatID, message.SenderOpenID, "disabled",
			"This agent is disabled and can no longer answer.")
	}
	return b.processOwnerMessage(ctx, channel, agent, identity, message, event.TenantKey, text)
}

// processLinkCommand consumes a "link <code>" DM, creates the identity mapping
// and, when the caller is the current owner, activates the owner DM's p2p
// binding so mirroring can start from the next message.
func (b *Bridge) processLinkCommand(ctx context.Context, channel *store.QualityAgentChannelMessage, agent *store.QualityAgentMessage, message *feishu.MessageEvent, tenantKey, code string) (EventOutcome, error) {
	if code == "" {
		return b.guide(ctx, channel, message.ChatID, message.SenderOpenID, "link-invalid",
			"To link your account, send `link <code>` with the code from metaxisdata.")
	}
	identity, err := b.store.GetQualityAgentExternalIdentity(ctx, channel.ID, message.SenderOpenID)
	if err != nil {
		return EventOutcome{}, err
	}
	if identity == nil {
		identity, err = b.store.ConsumeQualityAgentLinkCode(ctx, channel.ID, code, message.SenderOpenID, message.SenderUnionID, tenantKey, "")
		if err != nil {
			switch {
			case errors.Is(err, store.ErrQualityAgentLinkCodeExpired):
				return b.guide(ctx, channel, message.ChatID, message.SenderOpenID, "link-expired",
					"That link code has expired. Generate a new code in metaxisdata and send `link <code>` again.")
			case errors.Is(err, store.ErrQualityAgentIdentityConflict):
				return b.guide(ctx, channel, message.ChatID, message.SenderOpenID, "link-conflict",
					"This Feishu account is already linked to another metaxisdata user. Unlink it there first.")
			case errors.Is(err, store.ErrQualityAgentLinkCodeInvalid):
				return b.guide(ctx, channel, message.ChatID, message.SenderOpenID, "link-invalid",
					"That link code is not valid. Generate a new code in metaxisdata and send `link <code>` again.")
			default:
				return EventOutcome{}, err
			}
		}
	}
	confirmation := "Your Feishu account is linked. Direct messages to this bot are only for the agent's owner; use the bot in a group."
	owned := agent.OwnerPrincipalID != nil && *agent.OwnerPrincipalID == identity.PrincipalID
	var (
		conversationID *int64
		bindingID      *int64
	)
	if owned {
		conversation, err := b.store.EnsureOwnerConversation(ctx, channel.WorkspaceID, agent.ID)
		if err != nil {
			return EventOutcome{}, err
		}
		binding, err := b.store.EnsureQualityAgentP2PBinding(ctx, &store.EnsureQualityAgentP2PBindingInput{
			ConversationID: conversation.ID,
			ChannelID:      channel.ID,
			ExternalChatID: message.ChatID,
			TenantKey:      tenantKey,
		})
		if err != nil {
			return EventOutcome{}, err
		}
		conversationValue := conversation.ID
		bindingValue := binding.ID
		conversationID = &conversationValue
		bindingID = &bindingValue
		confirmation = fmt.Sprintf("Your Feishu account is linked. You can now chat with %s here.", agent.DisplayName)
	}
	if err := b.enqueueDirect(ctx, channel.ID, message.ChatID, confirmation,
		fmt.Sprintf("link-confirm:%d:%s", channel.ID, message.MessageID), conversationID, bindingID); err != nil {
		return EventOutcome{}, err
	}
	return EventOutcome{}, nil
}

// processOwnerMessage pre-inserts the room message, resolves a quoted ask and
// hands the turn to the API service's owner-lane handler.
func (b *Bridge) processOwnerMessage(ctx context.Context, channel *store.QualityAgentChannelMessage, agent *store.QualityAgentMessage, identity *store.QualityAgentExternalIdentityMessage, message *feishu.MessageEvent, tenantKey, text string) (EventOutcome, error) {
	conversation, err := b.store.EnsureOwnerConversation(ctx, channel.WorkspaceID, agent.ID)
	if err != nil {
		return EventOutcome{}, err
	}
	if _, err := b.store.EnsureQualityAgentP2PBinding(ctx, &store.EnsureQualityAgentP2PBindingInput{
		ConversationID: conversation.ID,
		ChannelID:      channel.ID,
		ExternalChatID: message.ChatID,
		TenantKey:      tenantKey,
	}); err != nil {
		return EventOutcome{}, err
	}
	principalID := identity.PrincipalID
	room, err := b.store.CreateQualityAgentRoomMessageBumpVersion(ctx, &store.CreateQualityAgentRoomMessageInput{
		WorkspaceID:       channel.WorkspaceID,
		ConversationID:    conversation.ID,
		SenderKind:        storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER,
		SenderPrincipalID: &principalID,
		SenderExternalID:  message.SenderOpenID,
		SenderName:        identity.DisplayName,
		Content:           text,
		Mentions:          qualityAgentMentions(message.Mentions),
		MentionedBot:      message.MentionedBot,
		Source:            "FEISHU",
		ExternalMessageID: message.MessageID,
		ExternalThreadID:  message.ThreadID,
		ExternalRootID:    message.RootID,
		ExternalReplyTo:   message.ParentID,
	})
	if err != nil {
		return EventOutcome{}, err
	}
	existing, err := b.store.GetQualityAgentTranscriptMessageByRoomMessageID(ctx, room.ID)
	if err != nil {
		return EventOutcome{}, err
	}
	if existing != nil {
		// A previous attempt committed the turn but did not mark the event.
		return EventOutcome{}, nil
	}
	replyToAsk, err := b.resolveQuotedAsk(ctx, channel.ID, agent.ID, message)
	if err != nil {
		return EventOutcome{}, err
	}
	_, receiveErr := b.handler.ReceiveOwnerChannelMessage(ctx, OwnerChannelMessage{
		AgentID:           agent.ID,
		PrincipalID:       identity.PrincipalID,
		Content:           text,
		ReplyToAsk:        replyToAsk,
		RoomMessageID:     room.ID,
		ExternalMessageID: message.MessageID,
		SenderExternalID:  message.SenderOpenID,
		IdempotencyKey:    fmt.Sprintf("feishu:%d:%s", channel.ID, message.MessageID),
	})
	if receiveErr == nil {
		return EventOutcome{}, nil
	}
	// A permanent refusal on a Feishu turn (hourly budget, a closed or
	// multi-part ask) must reach the owner as a short message instead of
	// retrying forever. A storage or concurrency error is retried.
	code := connect.CodeOf(receiveErr)
	switch code {
	case connect.CodeFailedPrecondition, connect.CodeInvalidArgument,
		connect.CodePermissionDenied, connect.CodeResourceExhausted, connect.CodeAlreadyExists:
		reply := "I could not accept that message. Open metaxisdata to continue this conversation."
		switch code {
		case connect.CodeResourceExhausted:
			reply = "The agent reached its hourly message limit. Please try again later."
		case connect.CodePermissionDenied:
			reply = "Only the agent's owner may send direct messages to this bot."
		case connect.CodeInvalidArgument:
			reply = "I could not accept that message: " + truncateGuidance(receiveErr.Error())
		default:
		}
		if guideErr := b.enqueueDirect(ctx, channel.ID, message.ChatID, reply,
			fmt.Sprintf("owner-error:%d:%s", channel.ID, message.MessageID), nil, nil); guideErr != nil {
			return EventOutcome{}, guideErr
		}
		return EventOutcome{Ignored: true, Reason: "owner message refused: " + receiveErr.Error()}, nil
	default:
		return EventOutcome{}, receiveErr
	}
}

// resolveQuotedAsk maps a Feishu quote reply to the open ask whose message the
// owner replied to. A quote that names anything else is ordinary conversation.
func (b *Bridge) resolveQuotedAsk(ctx context.Context, channelID, agentID int64, message *feishu.MessageEvent) (string, error) {
	for _, externalID := range []string{message.ParentID, message.RootID} {
		if externalID == "" {
			continue
		}
		outbound, err := b.store.GetQualityAgentOutboundMessageByExternalMessageID(ctx, channelID, externalID)
		if err != nil {
			return "", err
		}
		if outbound == nil || outbound.TranscriptMessageID == nil {
			continue
		}
		transcript, err := b.store.GetQualityAgentTranscriptMessageByID(ctx, *outbound.TranscriptMessageID)
		if err != nil {
			return "", err
		}
		if transcript == nil {
			continue
		}
		ask, err := b.store.GetOpenQualityAgentAskByMessageSeq(ctx, transcript.SessionID, transcript.Seq)
		if err != nil {
			return "", err
		}
		if ask != nil && ask.AgentID == agentID {
			return dataquality.AskName(ask), nil
		}
	}
	return "", nil
}

// guide sends a rate-limited refusal or instruction on the owner DM lane and
// marks the event terminal.
func (b *Bridge) guide(ctx context.Context, channel *store.QualityAgentChannelMessage, chatID, openID, kind, text string) (EventOutcome, error) {
	key := fmt.Sprintf("guidance:%d:%s:%s:%d", channel.ID, openID, kind, guidanceBucket(b.now()))
	if err := b.enqueueDirect(ctx, channel.ID, chatID, text, key, nil, nil); err != nil {
		return EventOutcome{}, err
	}
	return EventOutcome{Ignored: true, Reason: kind}, nil
}

// enqueueDirect queues one message with no conversation binding. Link
// confirmations carry the owner conversation when one exists; refusals and
// link errors are sent straight to the chat.
func (b *Bridge) enqueueDirect(ctx context.Context, channelID int64, chatID, text, key string, conversationID, bindingID *int64) error {
	_, err := b.store.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ConversationID:        conversationID,
		ConversationBindingID: bindingID,
		ChannelID:             channelID,
		ExternalChatID:        chatID,
		Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT,
		Content:               text,
		IdempotencyKey:        key,
	})
	return err
}

// parseQualityAgentLinkCommand recognizes the direct-message command. The
// second return is empty when the sender used the "link" verb without a code;
// ok is false when the text is ordinary conversation.
func parseQualityAgentLinkCommand(text string) (code string, ok bool) {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 || !strings.EqualFold(fields[0], "link") {
		return "", false
	}
	if len(fields) != 2 {
		return "", true
	}
	return strings.ToUpper(fields[1]), true
}

func qualityAgentMentions(mentions []feishu.Mention) *storepb.QualityAgentRoomMentionList {
	result := &storepb.QualityAgentRoomMentionList{}
	for _, mention := range mentions {
		result.Mentions = append(result.Mentions, &storepb.QualityAgentRoomMention{
			Key:           mention.Key,
			OpenId:        mention.OpenID,
			Name:          mention.Name,
			MentionedType: mention.MentionedType,
		})
	}
	return result
}

func truncateGuidance(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= maxGuidanceText {
		return value
	}
	runes := []rune(value)
	if len(runes) <= maxGuidanceText {
		return value
	}
	return string(runes[:maxGuidanceText]) + "…"
}
