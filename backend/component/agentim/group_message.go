package agentim

import (
	"context"
	"strings"

	"github.com/Ranxy/metaxisdata/backend/component/imidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// processGroupMessage handles one human message in a bound group chat. It
// mirrors the store's eligibility and relevance SQL so room history, unread
// work and wake hints agree: full_room keeps every human message, relevant_only
// keeps only what wakes the agent, and only relevant messages wake the collab
// lane.
func (b *Bridge) processGroupMessage(ctx context.Context, channel *store.QualityAgentChannelMessage, event *ch.Event, adapter ch.Adapter) (EventOutcome, error) {
	message := event.Message
	if message.MessageID == "" {
		b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageIgnored)
		return EventOutcome{Ignored: true, Reason: "message has no id"}, nil
	}
	if message.ChatID == "" {
		b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageIgnored)
		return EventOutcome{Ignored: true, Reason: "message has no chat id"}, nil
	}
	if message.Sender.ChannelLocalID == "" {
		b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageIgnored)
		return EventOutcome{Ignored: true, Reason: "message has no sender"}, nil
	}
	if channel.AgentID == 0 {
		b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageIgnored)
		return EventOutcome{Ignored: true, Reason: "channel is not bound to an agent"}, nil
	}
	text := strings.TrimSpace(message.Text)
	if text == "" {
		// V1 reads text and rich-text messages only; an image or file carries no
		// readable content to store or answer.
		b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageIgnored)
		return EventOutcome{Ignored: true, Reason: "message has no text"}, nil
	}
	binding, err := b.store.GetQualityAgentGroupBindingByChat(ctx, channel.ID, message.ChatID)
	if err != nil {
		return EventOutcome{}, err
	}
	if binding == nil {
		return b.groupRefusal(ctx, channel, message, groupGuidanceNotEnabled)
	}
	now := b.now()
	if err := b.store.TouchQualityAgentGroupBindingEvent(ctx, binding.ConversationID, now); err != nil {
		return EventOutcome{}, err
	}
	agent, err := b.store.GetQualityAgentByID(ctx, binding.AgentID)
	if err != nil {
		return EventOutcome{}, err
	}
	if agent == nil {
		b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageIgnored)
		return EventOutcome{Ignored: true, Reason: "bound agent no longer exists"}, nil
	}
	switch binding.Status {
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE:
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING:
		return b.groupRefusal(ctx, channel, message, groupGuidancePending)
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED:
		return b.groupRefusal(ctx, channel, message, groupGuidanceSuspended)
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED,
		storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_UNSPECIFIED:
		return b.groupRefusal(ctx, channel, message, groupGuidanceNotEnabled)
	default:
		return b.groupRefusal(ctx, channel, message, groupGuidanceNotEnabled)
	}
	switch agent.State {
	case store.QualityAgentStateActive:
	case store.QualityAgentStateDisabled:
		return b.groupRefusal(ctx, channel, message, groupGuidanceDisabled)
	case store.QualityAgentStateDraft, store.QualityAgentStatePaused:
		return b.groupRefusal(ctx, channel, message, groupGuidancePaused)
	default:
		return b.groupRefusal(ctx, channel, message, groupGuidancePaused)
	}
	provider := providerForChannel(channel, adapter)
	sender, err := b.resolveGroupSender(ctx, channel, binding, message, event.Issuer)
	if err != nil {
		return EventOutcome{}, err
	}
	// Thread linkage is resolved before the relevance decision: a reply whose
	// root is unknown is stored as a top-level message, so it must be judged by
	// the top-level rule.
	threadRootID, rootAuthoredByAgent, err := b.resolveGroupThreadRoot(ctx, binding, message)
	if err != nil {
		return EventOutcome{}, err
	}
	inThread := threadRootID != nil
	if !sender.Eligible {
		// An external sender is never relevant: full_room keeps the message as
		// history, relevant_only drops it, and a mention gets one guidance. An
		// untrusted sender must not be able to subscribe the agent to a thread.
		if groupMessageStored(false, binding.StoragePolicy) {
			if _, err := b.insertGroupRoomMessage(ctx, channel, binding.ConversationID, sender, message, text, threadRootID, provider); err != nil {
				return EventOutcome{}, err
			}
			b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageStored)
		}
		return b.groupRefusal(ctx, channel, message, sender.Guidance)
	}
	subscribed := false
	if inThread {
		subscribed, err = b.ensureGroupThreadSubscription(ctx, binding, agent.ID, message, *threadRootID, rootAuthoredByAgent)
		if err != nil {
			return EventOutcome{}, err
		}
	}
	ownerSender := sender.PrincipalID != nil && agent.OwnerPrincipalID != nil && *sender.PrincipalID == *agent.OwnerPrincipalID
	relevant := groupMessageRelevant(true, message.MentionedBot, inThread, subscribed, ownerSender, binding.WakePolicy)
	if !groupMessageStored(relevant, binding.StoragePolicy) {
		b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageIgnored)
		return EventOutcome{Ignored: true, Reason: "message is not relevant under the binding policy"}, nil
	}
	if _, err := b.insertGroupRoomMessage(ctx, channel, binding.ConversationID, sender, message, text, threadRootID, provider); err != nil {
		return EventOutcome{}, err
	}
	b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageStored)
	if !relevant {
		return EventOutcome{}, nil
	}
	b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageRelevant)
	if err := b.store.WakeQualityAgentCollabSession(ctx, channel.WorkspaceID, agent.ID, now); err != nil {
		return EventOutcome{}, err
	}
	return EventOutcome{}, nil
}

// resolveGroupSender resolves the channel sender against the identity
// links and the binding's guest switches. The workspace guest switch is only
// read when the sender is unlinked and the binding allows guests.
func (b *Bridge) resolveGroupSender(ctx context.Context, channel *store.QualityAgentChannelMessage, binding *store.QualityAgentGroupBindingMessage, message *ch.MessageEvent, issuer string) (groupSender, error) {
	resolution, err := b.store.ResolveImIdentity(ctx, &store.ImResolveInput{
		Channel: channel,
		Sender:  imSenderForMessage(channel, message, issuer),
	})
	if err != nil {
		return groupSender{}, err
	}
	switch resolution.Status {
	case imidentity.StatusLinked:
		principalID := resolution.PrincipalID
		return classifyGroupSender(true, &principalID, resolution.DisplayName, true, binding.AllowGuests, false), nil
	case imidentity.StatusInactive:
		principalID := resolution.PrincipalID
		return classifyGroupSender(true, &principalID, resolution.DisplayName, false, binding.AllowGuests, false), nil
	case imidentity.StatusConflict:
		// A conflict must never fall through to the guest switch: the sender
		// may already be a linked member and the keys disagree.
		b.metrics.CountAgentChannelEvent(metrics.AgentChannelEventIdentityConflict)
		return groupSender{
			Kind:     storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_EXTERNAL,
			Guidance: groupGuidanceConflict,
		}, nil
	case imidentity.StatusUnlinked:
	default:
	}
	guestReadOnly := false
	if binding.AllowGuests {
		settings, settingsErr := b.loadSettings(ctx)
		if settingsErr != nil {
			return groupSender{}, settingsErr
		}
		guestReadOnly = settings.GuestReadOnly()
	}
	return classifyGroupSender(false, nil, "", false, binding.AllowGuests, guestReadOnly), nil
}

// resolveGroupThreadRoot maps a reply onto the canonical thread root room
// message and reports whether the agent authored that root. A nil root means
// the reply is stored as a top-level message.
func (b *Bridge) resolveGroupThreadRoot(ctx context.Context, binding *store.QualityAgentGroupBindingMessage, message *ch.MessageEvent) (*int64, bool, error) {
	if message.ThreadID == "" && message.RootID == "" && message.ParentID == "" {
		return nil, false, nil
	}
	rootID, err := b.store.ResolveQualityAgentThreadRoot(ctx, binding.ConversationID, message.ThreadID, message.RootID, message.ParentID)
	if err != nil || rootID == nil {
		return nil, false, err
	}
	root, err := b.store.GetQualityAgentRoomMessageByID(ctx, *rootID)
	if err != nil {
		return nil, false, err
	}
	authoredByAgent := root != nil &&
		root.SenderKind == storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT
	return rootID, authoredByAgent, nil
}

// ensureGroupThreadSubscription subscribes the agent before the reply is
// inserted, so the reply's room version is beyond the seeded cursor and the
// mention or agent-rooted reply starts unread.
func (b *Bridge) ensureGroupThreadSubscription(ctx context.Context, binding *store.QualityAgentGroupBindingMessage, agentID int64, message *ch.MessageEvent, threadRootID int64, rootAuthoredByAgent bool) (bool, error) {
	if message.MentionedBot || rootAuthoredByAgent {
		if err := b.store.AddQualityAgentThreadParticipant(ctx, binding.ConversationID, threadRootID, agentID); err != nil {
			return false, err
		}
		return true, nil
	}
	return b.store.IsQualityAgentThreadParticipant(ctx, binding.ConversationID, threadRootID, agentID)
}

// insertGroupRoomMessage appends one human message to the group room. The
// external message id makes a retried event return the existing row.
func (b *Bridge) insertGroupRoomMessage(ctx context.Context, channel *store.QualityAgentChannelMessage, conversationID int64, sender groupSender, message *ch.MessageEvent, text string, threadRootID *int64, provider ch.Provider) (*store.QualityAgentRoomMessage, error) {
	return b.store.CreateQualityAgentRoomMessageBumpVersion(ctx, &store.CreateQualityAgentRoomMessageInput{
		WorkspaceID:         channel.WorkspaceID,
		ConversationID:      conversationID,
		SenderKind:          sender.Kind,
		SenderPrincipalID:   sender.PrincipalID,
		SenderExternalID:    message.Sender.ChannelLocalID,
		SenderName:          sender.DisplayName,
		Content:             text,
		Mentions:            qualityAgentMentions(message.Mentions),
		MentionedBot:        message.MentionedBot,
		Source:              providerSource(provider),
		ExternalMessageID:   message.MessageID,
		ExternalThreadID:    message.ThreadID,
		ExternalRootID:      message.RootID,
		ExternalReplyTo:     message.ParentID,
		ThreadRootMessageID: threadRootID,
	})
}

// groupRefusal answers an unknown, pending, suspended or inactive group: nothing
// is stored or woken, and a mention gets one rate-limited guidance.
func (b *Bridge) groupRefusal(ctx context.Context, channel *store.QualityAgentChannelMessage, message *ch.MessageEvent, kind string) (EventOutcome, error) {
	b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageRefused)
	if message.MentionedBot {
		return b.groupGuidance(ctx, channel, message, kind)
	}
	return EventOutcome{Ignored: true, Reason: kind}, nil
}

// groupGuidance queues one rate-limited guidance reply into the group chat.
func (b *Bridge) groupGuidance(ctx context.Context, channel *store.QualityAgentChannelMessage, message *ch.MessageEvent, kind string) (EventOutcome, error) {
	text := groupGuidanceText(kind)
	if text == "" {
		return EventOutcome{Ignored: true, Reason: kind}, nil
	}
	key := groupGuidanceKey(channel.ID, message.ChatID, message.Sender.ChannelLocalID, kind, b.now())
	if err := b.enqueueDirect(ctx, channel.ID, message.ChatID, text, key, nil, nil); err != nil {
		return EventOutcome{}, err
	}
	b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageGuidance)
	return EventOutcome{Ignored: true, Reason: "guidance: " + kind}, nil
}
