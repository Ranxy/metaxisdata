// Package agentim holds the quality agents' external-channel bridge: inbound
// owner direct messages and group messages, identity linking, group binding
// lifecycle, outbound delivery and the pieces the runner needs to connect a
// provider application.
package agentim

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/imidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// guidanceWindow suppresses repeated "link your account" or "owner only"
	// replies to one sender in one chat.
	guidanceWindow = 10 * time.Minute
	// maxGuidanceText bounds a user-facing refusal; the product detail stays in
	// the UI.
	maxGuidanceText = 500
	// linkAttemptLimit bounds failed "link <code>" attempts from one sender on
	// one channel within linkAttemptWindow. The 50-bit code and 10-minute TTL
	// are the primary defense; this bounds online guessing and noisy retries.
	linkAttemptLimit  = 5
	linkAttemptWindow = 10 * time.Minute
	// maxDisplayNameBytes bounds an interpolated product display name.
	maxDisplayNameBytes = 256
)

type linkAttemptState struct {
	failures int
	start    time.Time
}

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
	handler        OwnerChannelHandler
	cardHandler    CardActionHandler
	now            func() time.Time
	loadSettings   func(ctx context.Context) (dataquality.Settings, error)
	linkAttemptsMu sync.Mutex
	linkAttempts   map[string]linkAttemptState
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
		linkAttempts: map[string]linkAttemptState{},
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

// Process handles one accepted event. adapter is the channel adapter that
// delivered it; group lifecycle events need its chat metadata, while direct and
// group messages need it only for adapter-driven source and idempotency labels.
// Process returns an error only when the event should be retried; a permanent
// refusal is recorded as ignored after the user has been told what to do.
func (b *Bridge) Process(ctx context.Context, channel *store.QualityAgentChannelMessage, event *ch.Event, adapter ch.Adapter) (EventOutcome, error) {
	if channel == nil || event == nil {
		return EventOutcome{Ignored: true, Reason: "missing channel or event"}, nil
	}
	if event.AppID != "" && channel.AppID != "" && event.AppID != channel.AppID {
		return EventOutcome{Ignored: true, Reason: "event belongs to another app"}, nil
	}
	eventIssuer := strings.TrimSpace(event.Issuer)
	if eventIssuer != "" && channel.TenantKey != "" && eventIssuer != channel.TenantKey {
		slog.Warn("ignoring an IM event whose issuer disagrees with the frozen channel issuer",
			"channel", channel.ResourceID)
		b.metrics.CountAgentChannelEvent(metrics.AgentChannelEventIdentityConflict)
		return EventOutcome{Ignored: true, Reason: "event belongs to another tenant"}, nil
	}
	// Freeze the channel's issuer from the first authenticated event. A channel
	// is one provider app and belongs to one issuer; BotInfo may not return an
	// issuer, so an event is the only trustworthy source. Update the
	// in-memory snapshot as well: the runner reuses it for this batch.
	if b.store != nil && eventIssuer != "" && channel.TenantKey == "" {
		issuer, issuerErr := b.store.EnsureQualityAgentChannelIssuer(ctx, channel.ID, eventIssuer)
		if issuerErr != nil {
			if errors.Is(issuerErr, store.ErrQualityAgentChannelIssuerMismatch) {
				slog.Warn("ignoring an IM event whose issuer disagrees with the stored channel issuer",
					"channel", channel.ResourceID)
				b.metrics.CountAgentChannelEvent(metrics.AgentChannelEventIdentityConflict)
				return EventOutcome{Ignored: true, Reason: "event belongs to another tenant"}, nil
			}
			return EventOutcome{}, issuerErr
		}
		if issuer != "" {
			channel.TenantKey = issuer
		}
	}
	switch event.Kind {
	case ch.EventMessage:
		if event.Message == nil {
			return EventOutcome{Ignored: true, Reason: "message event has no body"}, nil
		}
		return b.processMessage(ctx, channel, event, adapter)
	case ch.EventChatLifecycle:
		return b.processChatLifecycle(ctx, channel, event, adapter)
	case ch.EventCardAction:
		if event.Card == nil {
			return EventOutcome{Ignored: true, Reason: "card action has no body"}, nil
		}
		if !adapterCapabilities(adapter).Cards {
			return EventOutcome{Ignored: true, Reason: "the channel provider does not support cards"}, nil
		}
		if b.cardHandler == nil {
			return EventOutcome{Ignored: true, Reason: "card actions are not enabled"}, nil
		}
		return b.cardHandler.HandleCardAction(ctx, channel, event.Card)
	case ch.EventUnknown:
		return EventOutcome{Ignored: true, Reason: "event type is not handled in this batch"}, nil
	default:
		return EventOutcome{Ignored: true, Reason: "event type is not handled in this batch"}, nil
	}
}

func (b *Bridge) processMessage(ctx context.Context, channel *store.QualityAgentChannelMessage, event *ch.Event, adapter ch.Adapter) (EventOutcome, error) {
	message := event.Message
	if message.Sender.Kind != ch.SenderHuman {
		return EventOutcome{Ignored: true, Reason: "bot message"}, nil
	}
	caps := adapterCapabilities(adapter)
	switch message.ChatType {
	case ch.ChatTypeDirect:
		if !caps.DirectMessage {
			return EventOutcome{Ignored: true, Reason: "the channel provider does not support direct messages"}, nil
		}
		return b.processDirectMessage(ctx, channel, event, adapter)
	case ch.ChatTypeGroup:
		if !caps.GroupChats {
			return EventOutcome{Ignored: true, Reason: "the channel provider does not support group chats"}, nil
		}
		return b.processGroupMessage(ctx, channel, event, adapter)
	default:
		return EventOutcome{Ignored: true, Reason: "chat type is not handled"}, nil
	}
}

// processDirectMessage handles the owner DM lane: a link command or the owner's
// conversation message.
func (b *Bridge) processDirectMessage(ctx context.Context, channel *store.QualityAgentChannelMessage, event *ch.Event, adapter ch.Adapter) (EventOutcome, error) {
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
		return b.processLinkCommand(ctx, channel, agent, message, event.Issuer, code)
	}
	resolution, err := b.store.ResolveImIdentity(ctx, &store.ImResolveInput{
		Channel: channel,
		Sender:  imSenderForMessage(channel, message, event.Issuer),
	})
	if err != nil {
		return EventOutcome{}, err
	}
	switch resolution.Status {
	case imidentity.StatusUnlinked:
		return b.guide(ctx, channel, message.ChatID, message.Sender.ChannelLocalID, "unlinked",
			"Your IM account is not linked to metaxisdata yet. Open metaxisdata, go to Linked IM accounts, generate a link code, then send `link <code>` here.")
	case imidentity.StatusInactive:
		return b.guide(ctx, channel, message.ChatID, message.Sender.ChannelLocalID, "inactive",
			"Your linked metaxisdata account is no longer active. Contact an administrator, or link an active account again.")
	case imidentity.StatusConflict:
		b.metrics.CountAgentChannelEvent(metrics.AgentChannelEventIdentityConflict)
		return b.guide(ctx, channel, message.ChatID, message.Sender.ChannelLocalID, "conflict",
			"I could not verify your linked account. Ask an administrator to review the identity conflict in metaxisdata, then try again.")
	case imidentity.StatusLinked:
	default:
		return EventOutcome{Ignored: true, Reason: "unknown identity status"}, nil
	}
	if agent.OwnerPrincipalID == nil || *agent.OwnerPrincipalID != resolution.PrincipalID {
		return b.guide(ctx, channel, message.ChatID, message.Sender.ChannelLocalID, "not-owner",
			"This bot only chats privately with the agent's owner. Use it in a group, or ask the owner to handle this.")
	}
	if agent.State == store.QualityAgentStateDisabled {
		return b.guide(ctx, channel, message.ChatID, message.Sender.ChannelLocalID, "disabled",
			"This agent is disabled and can no longer answer.")
	}
	return b.processOwnerMessage(ctx, channel, agent, resolution, message, event.Issuer, text, adapter)
}

// processLinkCommand consumes a "link <code>" DM, creates the identity mapping
// and, when the caller is the current owner, activates the owner DM's p2p
// binding so mirroring can start from the next message.
func (b *Bridge) processLinkCommand(ctx context.Context, channel *store.QualityAgentChannelMessage, agent *store.QualityAgentMessage, message *ch.MessageEvent, tenantKey, code string) (EventOutcome, error) {
	if code == "" {
		return b.guide(ctx, channel, message.ChatID, message.Sender.ChannelLocalID, "link-invalid",
			"To link your account, send `link <code>` with the code from metaxisdata.")
	}
	if b.linkAttemptBlocked(channel.ID, message.Sender.ChannelLocalID) {
		return b.guide(ctx, channel, message.ChatID, message.Sender.ChannelLocalID, "link-rate-limited",
			"Too many link attempts. Wait a few minutes, generate a new code in metaxisdata, and try again.")
	}
	linked, err := b.store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  imSenderForMessage(channel, message, tenantKey),
		Code:    code,
	})
	if err != nil {
		var (
			guidanceKind string
			text         string
		)
		switch {
		case errors.Is(err, store.ErrImLinkCodeExpired):
			guidanceKind, text = "link-expired",
				"That link code has expired. Generate a new code in metaxisdata and send `link <code>` again."
		case errors.Is(err, store.ErrImIdentityConflict):
			guidanceKind, text = "link-conflict",
				"This IM account is already linked to another metaxisdata user. Unlink it there first, or ask an administrator."
		case errors.Is(err, store.ErrImLinkCodeProviderMismatch), errors.Is(err, store.ErrImLinkCodeInvalid):
			guidanceKind, text = "link-invalid",
				"That link code is not valid. Generate a new code in metaxisdata and send `link <code>` again."
		default:
			return EventOutcome{}, err
		}
		b.recordLinkFailure(channel.ID, message.Sender.ChannelLocalID)
		return b.guide(ctx, channel, message.ChatID, message.Sender.ChannelLocalID, guidanceKind, text)
	}
	b.clearLinkFailures(channel.ID, message.Sender.ChannelLocalID)
	owned := agent.OwnerPrincipalID != nil && *agent.OwnerPrincipalID == linked.PrincipalID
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
			TenantKey:      firstNonEmptyString(tenantKey, channel.TenantKey),
		})
		if err != nil {
			return EventOutcome{}, err
		}
		conversationValue := conversation.ID
		bindingValue := binding.ID
		conversationID = &conversationValue
		bindingID = &bindingValue
	}
	provider := imProviderLabel(imidentity.ProviderFromChannel(channel.Provider))
	verb := "linked"
	if linked.Outcome == store.ImLinkConsumeAlreadyLinked {
		verb = "already linked"
	}
	confirmation := fmt.Sprintf("Your %s account is %s to metaxisdata account %s.",
		provider, verb, quoteDisplayName(linked.PrincipalName))
	if owned {
		agentName := quoteDisplayName(agent.DisplayName)
		if strings.TrimSpace(agent.DisplayName) == "" {
			agentName = "the agent"
		}
		confirmation += fmt.Sprintf(" You can now chat with %s here.", agentName)
	} else {
		confirmation += " Direct messages to this bot are only for the agent's owner; use the bot in a group."
	}
	if linked.LinkedNow && b.store != nil {
		if auditor, ok := b.handler.(ImLinkAuditor); ok && auditor != nil {
			if auditErr := auditor.RecordImLinkAudit(ctx, ImLinkAuditEvent{
				ChannelID:         channel.ID,
				ChannelResourceID: channel.ResourceID,
				WorkspaceID:       channel.WorkspaceID,
				PrincipalID:       linked.PrincipalID,
				AccountResourceID: linked.AccountResourceID,
				Provider:          imidentity.ProviderFromChannel(channel.Provider),
			}); auditErr != nil {
				slog.Warn("failed to record the IM link audit", "error", auditErr)
			}
		}
	}
	if err := b.enqueueDirect(ctx, channel.ID, message.ChatID, confirmation,
		fmt.Sprintf("link-confirm:%d:%s", channel.ID, message.MessageID), conversationID, bindingID); err != nil {
		return EventOutcome{}, err
	}
	return EventOutcome{}, nil
}

// processOwnerMessage pre-inserts the room message, resolves a quoted ask and
// hands the turn to the API service's owner-lane handler.
func (b *Bridge) processOwnerMessage(ctx context.Context, channel *store.QualityAgentChannelMessage, agent *store.QualityAgentMessage, resolution *imidentity.Resolution, message *ch.MessageEvent, tenantKey, text string, adapter ch.Adapter) (EventOutcome, error) {
	provider := providerForChannel(channel, adapter)
	conversation, err := b.store.EnsureOwnerConversation(ctx, channel.WorkspaceID, agent.ID)
	if err != nil {
		return EventOutcome{}, err
	}
	if _, err := b.store.EnsureQualityAgentP2PBinding(ctx, &store.EnsureQualityAgentP2PBindingInput{
		ConversationID: conversation.ID,
		ChannelID:      channel.ID,
		ExternalChatID: message.ChatID,
		TenantKey:      firstNonEmptyString(tenantKey, channel.TenantKey),
	}); err != nil {
		return EventOutcome{}, err
	}
	principalID := resolution.PrincipalID
	room, err := b.store.CreateQualityAgentRoomMessageBumpVersion(ctx, &store.CreateQualityAgentRoomMessageInput{
		WorkspaceID:       channel.WorkspaceID,
		ConversationID:    conversation.ID,
		SenderKind:        storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER,
		SenderPrincipalID: &principalID,
		SenderExternalID:  message.Sender.ChannelLocalID,
		SenderName:        resolution.DisplayName,
		Content:           text,
		Mentions:          qualityAgentMentions(message.Mentions),
		MentionedBot:      message.MentionedBot,
		Source:            providerSource(provider),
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
		PrincipalID:       resolution.PrincipalID,
		Content:           text,
		ReplyToAsk:        replyToAsk,
		RoomMessageID:     room.ID,
		ExternalMessageID: message.MessageID,
		SenderExternalID:  message.Sender.ChannelLocalID,
		IdempotencyKey:    providerMessageKey(provider, channel.ID, message.MessageID),
	})
	if receiveErr == nil {
		return EventOutcome{}, nil
	}
	// A permanent refusal on a channel turn (hourly budget, a closed or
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

// resolveQuotedAsk maps a provider quote reply to the open ask whose message the
// owner replied to. A quote that names anything else is ordinary conversation.
func (b *Bridge) resolveQuotedAsk(ctx context.Context, channelID, agentID int64, message *ch.MessageEvent) (string, error) {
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

func qualityAgentMentions(mentions []ch.Mention) *storepb.QualityAgentRoomMentionList {
	result := &storepb.QualityAgentRoomMentionList{}
	for _, mention := range mentions {
		result.Mentions = append(result.Mentions, &storepb.QualityAgentRoomMention{
			Key:           mention.Key,
			OpenId:        mention.User.ChannelLocalID,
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

// quoteDisplayName bounds and quotes an untrusted product display name so it
// cannot look like a system or authority line in a DM.
func quoteDisplayName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return `""`
	}
	return fmt.Sprintf("%q", common.TruncateUTF8Bytes(name, maxDisplayNameBytes))
}

func linkAttemptKey(channelID int64, openID string) string {
	return fmt.Sprintf("%d:%s", channelID, openID)
}

func (b *Bridge) clock() time.Time {
	if b.now != nil {
		return b.now()
	}
	return time.Now().UTC()
}

func (b *Bridge) linkAttemptBlocked(channelID int64, openID string) bool {
	key := linkAttemptKey(channelID, openID)
	b.linkAttemptsMu.Lock()
	defer b.linkAttemptsMu.Unlock()
	state, ok := b.linkAttempts[key]
	if !ok {
		return false
	}
	if b.clock().Sub(state.start) >= linkAttemptWindow {
		delete(b.linkAttempts, key)
		return false
	}
	return state.failures >= linkAttemptLimit
}

func (b *Bridge) recordLinkFailure(channelID int64, openID string) {
	key := linkAttemptKey(channelID, openID)
	now := b.clock()
	b.linkAttemptsMu.Lock()
	defer b.linkAttemptsMu.Unlock()
	if b.linkAttempts == nil {
		b.linkAttempts = map[string]linkAttemptState{}
	}
	state, ok := b.linkAttempts[key]
	if !ok || now.Sub(state.start) >= linkAttemptWindow {
		b.linkAttempts[key] = linkAttemptState{failures: 1, start: now}
		return
	}
	state.failures++
	b.linkAttempts[key] = state
}

func (b *Bridge) clearLinkFailures(channelID int64, openID string) {
	key := linkAttemptKey(channelID, openID)
	b.linkAttemptsMu.Lock()
	defer b.linkAttemptsMu.Unlock()
	delete(b.linkAttempts, key)
}
