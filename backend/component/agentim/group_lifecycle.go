package agentim

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Ranxy/metaxisdata/backend/component/externalidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// qualityAgentLinkIsOwner reports whether the verified sender is the agent's
// current active owner. It resolves through the shared account/alias layer, so
// a deleted owner or an inactive binding never matches, and a cross-agent
// account is recognized when the event carries its stable key. Alias-only chat
// metadata (unionID empty) requires an existing channel alias.
func qualityAgentLinkIsOwner(ctx context.Context, stores *store.Store, channel *store.QualityAgentChannelMessage, openID, unionID, issuer string, agent *store.QualityAgentMessage) (bool, error) {
	if stores == nil || channel == nil || agent == nil || agent.OwnerPrincipalID == nil || strings.TrimSpace(openID) == "" {
		return false, nil
	}
	resolution, err := stores.ResolveExternalIdentity(ctx, &store.ExternalResolveInput{
		Channel: channel,
		Sender:  imSenderForOpenID(channel, openID, unionID, firstNonEmptyString(issuer, channel.TenantKey)),
	})
	if err != nil || resolution == nil {
		return false, err
	}
	return resolution.Status == externalidentity.StatusLinked && resolution.PrincipalID == *agent.OwnerPrincipalID, nil
}

// notifyBinding tells the agent's owner that a binding changed state. The
// notification service dedupes by binding state/reason, so a retried event does
// not notify twice.
func (h *groupBindingHooks) notifyBinding(ctx context.Context, agent *store.QualityAgentMessage, binding *store.QualityAgentGroupBindingMessage, state, reason string) error {
	if h == nil || h.notifier == nil || binding == nil || agent == nil {
		return nil
	}
	notice := GroupBindingNotice{
		AgentID:           binding.AgentID,
		AgentName:         agent.DisplayName,
		BindingResourceID: binding.ResourceID,
		ChatTitle:         binding.ChatTitle,
		State:             state,
		Reason:            reason,
	}
	if agent.OwnerPrincipalID != nil {
		notice.OwnerPrincipalID = *agent.OwnerPrincipalID
	}
	return h.notifier.NotifyQualityAgentGroupBinding(ctx, notice)
}

// enqueueWelcome queues one short group welcome inside the outbox. The binding
// resource id is the idempotency key, so a retried event or reconcile pass
// cannot welcome the group twice.
func (h *groupBindingHooks) enqueueWelcome(ctx context.Context, channelID int64, agentName string, binding *store.QualityAgentGroupBindingMessage) error {
	if h == nil || binding == nil {
		return nil
	}
	_, err := h.store.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ConversationID:        &binding.ConversationID,
		ConversationBindingID: &binding.ID,
		ChannelID:             channelID,
		ExternalChatID:        binding.ChatID,
		Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT,
		Content:               groupWelcomeText(agentName),
		IdempotencyKey:        groupWelcomeKey(binding.ResourceID),
	})
	return err
}

// EnqueueGroupWelcome queues the one-time welcome message for an active group
// binding. The binding resource id is the idempotency key, so the bot-added
// path, the reconciler and an approval path cannot welcome the same binding
// twice.
func EnqueueGroupWelcome(ctx context.Context, stores *store.Store, channelID int64, agentName string, binding *store.QualityAgentGroupBindingMessage) error {
	return (&groupBindingHooks{store: stores}).enqueueWelcome(ctx, channelID, agentName, binding)
}

// revokeByChat revokes whichever live binding a chat has and tells its owner.
// The notification is sent before the revoke commits: a retry then still finds
// the live binding and can deliver the notice the notification service dedupes.
func (h *groupBindingHooks) revokeByChat(ctx context.Context, channelID int64, chatID, reason string) (*store.QualityAgentGroupBindingMessage, error) {
	binding, err := h.store.GetQualityAgentGroupBindingByChat(ctx, channelID, chatID)
	if err != nil || binding == nil {
		return nil, err
	}
	agent, err := h.store.GetQualityAgentByID(ctx, binding.AgentID)
	if err != nil {
		return nil, err
	}
	if err := h.notifyBinding(ctx, agent, binding, bindingStateRevoked, reason); err != nil {
		return nil, err
	}
	revoked, changed, err := h.store.RevokeQualityAgentGroupBindingByChat(ctx, channelID, chatID, groupRevokeReasonText(reason))
	if err != nil {
		return nil, err
	}
	if revoked == nil {
		revoked = binding
	}
	if changed {
		h.metrics.CountAgentGroupBinding(metrics.AgentGroupBindingRevoked)
	}
	return revoked, nil
}

func (b *Bridge) processChatLifecycle(ctx context.Context, channel *store.QualityAgentChannelMessage, event *ch.Event, adapter ch.Adapter) (EventOutcome, error) {
	chat := event.Chat
	if chat == nil {
		return EventOutcome{Ignored: true, Reason: "chat lifecycle event has no body"}, nil
	}
	if chat.ChatID == "" {
		return EventOutcome{Ignored: true, Reason: "chat lifecycle event has no chat id"}, nil
	}
	switch chat.Kind {
	case ch.ChatLifecycleBotAdded:
		return b.processBotAdded(ctx, channel, event, chat, adapter)
	case ch.ChatLifecycleBotRemoved:
		return b.revokeByChatOutcome(ctx, channel, chat.ChatID, bindingReasonRemoved)
	case ch.ChatLifecycleDisbanded:
		return b.revokeByChatOutcome(ctx, channel, chat.ChatID, bindingReasonDissolved)
	case ch.ChatLifecycleUpdated:
		return b.processChatUpdated(ctx, channel, event, chat, adapter)
	case ch.ChatLifecycleUserAdded, ch.ChatLifecycleUserRemoved, ch.ChatLifecycleUserWithdrawn:
		if !adapterCapabilities(adapter).MembershipEvents {
			return EventOutcome{Ignored: true, Reason: "the channel provider does not deliver membership events"}, nil
		}
		return b.processChatMembership(ctx, channel, event, chat, adapter)
	default:
		return EventOutcome{Ignored: true, Reason: "chat lifecycle event is not handled"}, nil
	}
}

// processBotAdded binds the group the bot was added to. An external or
// dissolved chat is a hard reject; the binding is active immediately only when
// the operator or the chat's owner is the agent's linked owner.
func (b *Bridge) processBotAdded(ctx context.Context, channel *store.QualityAgentChannelMessage, event *ch.Event, chat *ch.ChatLifecycle, api ch.Adapter) (EventOutcome, error) {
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
	if api == nil {
		return EventOutcome{}, errors.New("agentim: a chat client is required to verify the group")
	}
	var info *ch.ChatInfo
	if api.Capabilities().ChatMetadata {
		info, err = api.ChatInfo(ctx, chat.ChatID)
		if err != nil {
			reason, fatal := groupChatUnavailableReason(err)
			if !fatal {
				return EventOutcome{}, fmt.Errorf("agentim: read chat info for %s: %w", chat.ChatID, err)
			}
			return b.rejectGroupChat(ctx, channel, chat.ChatID, reason)
		}
	}
	if reason := chatRejectReason(info, chat); reason != "" {
		return b.rejectGroupChat(ctx, channel, chat.ChatID, reason)
	}
	issuer := firstNonEmptyString(event.Issuer, channel.TenantKey)
	operatorOwner, err := qualityAgentLinkIsOwner(ctx, b.store, channel, chat.Operator.ChannelLocalID, chat.Operator.Key.Subject, issuer, agent)
	if err != nil {
		return EventOutcome{}, err
	}
	chatOwnerOwner := false
	if info != nil {
		chatOwnerOwner, err = qualityAgentLinkIsOwner(ctx, b.store, channel, info.Owner.ChannelLocalID, "", issuer, agent)
		if err != nil {
			return EventOutcome{}, err
		}
	}
	autoApprove := operatorOwner || chatOwnerOwner
	if !api.Capabilities().ExternalChatFlag {
		// Without an authoritative external flag the server cannot prove the chat
		// is internal, so it never binds automatically: the owner still decides.
		autoApprove = false
	}
	var approvedBy *int32
	if autoApprove && agent.OwnerPrincipalID != nil {
		value := *agent.OwnerPrincipalID
		approvedBy = &value
	}
	title, mode := chatTitleAndMode(info, chat)
	binding, created, err := b.store.CreateQualityAgentGroupBinding(ctx, &store.CreateQualityAgentGroupBindingInput{
		WorkspaceID:       channel.WorkspaceID,
		AgentID:           agent.ID,
		ChannelID:         channel.ID,
		ExternalChatID:    chat.ChatID,
		ExternalChatMode:  mode,
		ExternalTenantKey: issuer,
		Title:             title,
		AddedByExternalID: chat.Operator.ChannelLocalID,
		AutoApprove:       autoApprove,
		ApprovedBy:        approvedBy,
		PendingTTL:        store.DefaultQualityAgentGroupBindingTTL,
	})
	if err != nil {
		return EventOutcome{}, err
	}
	if created {
		switch binding.Status {
		case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING:
			b.metrics.CountAgentGroupBinding(metrics.AgentGroupBindingPending)
		case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE:
			b.metrics.CountAgentGroupBinding(metrics.AgentGroupBindingActive)
		case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED,
			storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED,
			storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_UNSPECIFIED:
		default:
		}
	}
	if autoApprove && binding.Status == storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING {
		// A reconcile pass may have bound the chat as pending before this event
		// was processed; the owner adding the bot still activates it.
		promoted, _, promoteErr := b.promotePendingBinding(ctx, agent, binding)
		if promoteErr != nil {
			return EventOutcome{}, promoteErr
		}
		if promoted != nil {
			binding = promoted
		}
	}
	// The notification and the welcome are idempotent, so a retried event
	// delivers whichever step failed after the binding was committed.
	switch binding.Status {
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING:
		if err := b.notifyBinding(ctx, agent, binding, bindingStatePending, bindingReasonAwaitingApproval); err != nil {
			return EventOutcome{}, err
		}
		return EventOutcome{}, nil
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE:
		if err := b.notifyBinding(ctx, agent, binding, bindingStateActive, bindingReasonApproved); err != nil {
			return EventOutcome{}, err
		}
		if err := b.enqueueWelcome(ctx, channel.ID, agent.DisplayName, binding); err != nil {
			return EventOutcome{}, err
		}
		return EventOutcome{}, nil
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED:
		return EventOutcome{Ignored: true, Reason: "group binding is suspended"}, nil
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED,
		storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_UNSPECIFIED:
		return EventOutcome{Ignored: true, Reason: "group binding is revoked"}, nil
	default:
		return EventOutcome{Ignored: true, Reason: "group binding is not pending or active"}, nil
	}
}

// promotePendingBinding activates a pending binding because the agent's linked
// owner added the bot or owns the chat. It is the only pending-to-active path
// the bridge owns; an explicit owner approval goes through the API instead.
func (h *groupBindingHooks) promotePendingBinding(ctx context.Context, agent *store.QualityAgentMessage, binding *store.QualityAgentGroupBindingMessage) (*store.QualityAgentGroupBindingMessage, bool, error) {
	if h == nil || agent == nil || agent.OwnerPrincipalID == nil || binding == nil ||
		binding.Status != storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING {
		return binding, false, nil
	}
	updated, changed, err := h.store.ApproveQualityAgentGroupBinding(ctx, agent.ID, binding.ResourceID, *agent.OwnerPrincipalID)
	if err != nil || updated == nil {
		return binding, false, err
	}
	if changed {
		h.metrics.CountAgentGroupBinding(metrics.AgentGroupBindingApproved)
	}
	return updated, changed, nil
}

// rejectGroupChat enforces the external/dissolved guard: no binding is created,
// a stale live binding is revoked, and the owner is told when one existed.
func (b *Bridge) rejectGroupChat(ctx context.Context, channel *store.QualityAgentChannelMessage, chatID, reason string) (EventOutcome, error) {
	if _, err := b.revokeByChat(ctx, channel.ID, chatID, reason); err != nil {
		return EventOutcome{}, err
	}
	b.metrics.CountAgentGroupBinding(metrics.AgentGroupBindingRejectedExternal)
	b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageRejected)
	return EventOutcome{Ignored: true, Reason: "group chat rejected: " + reason}, nil
}

// revokeByChatOutcome revokes a chat's live binding on a lifecycle event and
// marks the event ignored when there was nothing to revoke.
func (b *Bridge) revokeByChatOutcome(ctx context.Context, channel *store.QualityAgentChannelMessage, chatID, reason string) (EventOutcome, error) {
	binding, err := b.revokeByChat(ctx, channel.ID, chatID, reason)
	if err != nil {
		return EventOutcome{}, err
	}
	if binding == nil {
		return EventOutcome{Ignored: true, Reason: "no live group binding"}, nil
	}
	return EventOutcome{}, nil
}

// processChatUpdated syncs chat metadata and revokes the binding when the chat
// became external or dissolved. A rename into an active room leaves a system
// note; the event id makes the note idempotent across retries.
func (b *Bridge) processChatUpdated(ctx context.Context, channel *store.QualityAgentChannelMessage, event *ch.Event, chat *ch.ChatLifecycle, api ch.Adapter) (EventOutcome, error) {
	provider := providerForChannel(channel, api)
	info, unavailable, err := fetchLifecycleChatInfo(ctx, chat.ChatID, api)
	if err != nil {
		return EventOutcome{}, err
	}
	if unavailable != "" {
		return b.revokeByChatOutcome(ctx, channel, chat.ChatID, unavailable)
	}
	if reason := chatRejectReason(info, chat); reason != "" {
		return b.revokeByChatOutcome(ctx, channel, chat.ChatID, reason)
	}
	binding, err := b.store.GetQualityAgentGroupBindingByChat(ctx, channel.ID, chat.ChatID)
	if err != nil {
		return EventOutcome{}, err
	}
	if binding == nil {
		return EventOutcome{Ignored: true, Reason: "no live group binding"}, nil
	}
	title, mode := chatTitleAndMode(info, chat)
	storedTitle := groupEffectiveTitle(title)
	// The note is written before the metadata update so a retry after a failed
	// update still finds the old title and the event id keeps the note unique.
	if storedTitle != "" && storedTitle != binding.ChatTitle {
		if err := b.insertGroupSystemMessage(ctx, channel, binding, event.EventID, groupRenameSystemText(storedTitle), provider); err != nil {
			return EventOutcome{}, err
		}
	}
	if _, err := b.store.UpdateQualityAgentGroupChatMetadata(ctx, binding.ConversationID, title, mode); err != nil {
		return EventOutcome{}, err
	}
	return EventOutcome{}, nil
}

// processChatMembership rechecks externalization on a member change and, for an
// active binding, records a system note. Member open_ids are never stored.
func (b *Bridge) processChatMembership(ctx context.Context, channel *store.QualityAgentChannelMessage, event *ch.Event, chat *ch.ChatLifecycle, api ch.Adapter) (EventOutcome, error) {
	provider := providerForChannel(channel, api)
	info, unavailable, err := fetchLifecycleChatInfo(ctx, chat.ChatID, api)
	if err != nil {
		return EventOutcome{}, err
	}
	if unavailable != "" {
		return b.revokeByChatOutcome(ctx, channel, chat.ChatID, unavailable)
	}
	if reason := chatRejectReason(info, chat); reason != "" {
		return b.revokeByChatOutcome(ctx, channel, chat.ChatID, reason)
	}
	binding, err := b.store.GetQualityAgentGroupBindingByChat(ctx, channel.ID, chat.ChatID)
	if err != nil {
		return EventOutcome{}, err
	}
	if binding == nil {
		return EventOutcome{Ignored: true, Reason: "no live group binding"}, nil
	}
	if binding.Status != storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE {
		return EventOutcome{Ignored: true, Reason: "group binding is not active"}, nil
	}
	content := groupMembershipSystemText(chat.Kind, len(chat.AddedUsers), len(chat.RemovedUsers))
	if content == "" {
		return EventOutcome{Ignored: true, Reason: "membership event has no member change"}, nil
	}
	if err := b.insertGroupSystemMessage(ctx, channel, binding, event.EventID, content, provider); err != nil {
		return EventOutcome{}, err
	}
	return EventOutcome{}, nil
}

// fetchLifecycleChatInfo reads the chat behind a lifecycle event when a chat
// client is available. A permanent failure returns the reason to revoke with; a
// transient failure is returned as an error so the event is retried.
func fetchLifecycleChatInfo(ctx context.Context, chatID string, api ch.Adapter) (*ch.ChatInfo, string, error) {
	if api == nil || !api.Capabilities().ChatMetadata {
		return nil, "", nil
	}
	info, err := api.ChatInfo(ctx, chatID)
	if err == nil {
		return info, "", nil
	}
	reason, fatal := groupChatUnavailableReason(err)
	if fatal {
		return nil, reason, nil
	}
	return nil, "", fmt.Errorf("agentim: read chat info for %s: %w", chatID, err)
}

// insertGroupSystemMessage writes one SYSTEM room row. The event id is the
// external message id so a retried event reuses the existing row; an event
// without an id is skipped rather than risking a duplicate note.
func (b *Bridge) insertGroupSystemMessage(ctx context.Context, channel *store.QualityAgentChannelMessage, binding *store.QualityAgentGroupBindingMessage, eventID, content string, provider ch.Provider) error {
	key := groupSystemMessageKey(eventID)
	if key == "" || content == "" {
		return nil
	}
	if _, err := b.store.CreateQualityAgentRoomMessageBumpVersion(ctx, &store.CreateQualityAgentRoomMessageInput{
		WorkspaceID:       channel.WorkspaceID,
		ConversationID:    binding.ConversationID,
		SenderKind:        storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_SYSTEM,
		Content:           content,
		Mentions:          &storepb.QualityAgentRoomMentionList{},
		Source:            providerSource(provider),
		ExternalMessageID: key,
	}); err != nil {
		return err
	}
	b.metrics.CountAgentGroupMessage(metrics.AgentGroupMessageSystem)
	return nil
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
