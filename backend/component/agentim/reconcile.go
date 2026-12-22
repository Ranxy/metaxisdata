package agentim

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// maxExpirePendingPerPass bounds how many expired pending bindings one reconcile
// pass revokes and notifies.
const maxExpirePendingPerPass = 100

// GroupClientFunc returns the channel adapter for one channel. The runner
// caches adapters per channel; tests return a fake.
type GroupClientFunc func(ctx context.Context, channel *store.QualityAgentChannelMessage) (ch.Adapter, error)

// Reconciler keeps group bindings aligned with the chats the bot is actually
// in: it creates bindings for chats the bot joined while the service was down,
// revokes bindings for chats that are gone, external or dissolved, and expires
// pending bindings whose approval window elapsed.
type Reconciler struct {
	*groupBindingHooks
	loadSettings func(ctx context.Context) (dataquality.Settings, error)
	now          func() time.Time
}

// NewReconciler builds the group reconciler over the store.
func NewReconciler(stores *store.Store) *Reconciler {
	return &Reconciler{
		groupBindingHooks: &groupBindingHooks{store: stores},
		loadSettings: func(ctx context.Context) (dataquality.Settings, error) {
			return dataquality.LoadSettings(ctx, stores)
		},
		now: func() time.Time { return time.Now().UTC() },
	}
}

// SetGroupBindingNotifier wires the owner notifications for binding changes.
// Nil disables notifications.
func (r *Reconciler) SetGroupBindingNotifier(notifier GroupBindingNotifier) {
	r.notifier = notifier
}

// SetMetrics wires the binding and unread-backlog instruments. Nil disables
// instrumentation.
func (r *Reconciler) SetMetrics(m *metrics.Metrics) {
	r.metrics = m
}

// Reconcile runs one pass over the workspace's channels: each enabled bound
// channel is reconciled against the chats its bot is in, pending bindings past
// their approval window expire, and the unread backlog gauge is refreshed. A
// channel failure does not stop the others.
func (r *Reconciler) Reconcile(ctx context.Context, channels []*store.QualityAgentChannelMessage, clientFor GroupClientFunc) error {
	var errs []error
	for _, channel := range channels {
		if channel == nil ||
			channel.Status != storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED ||
			channel.AgentID <= 0 {
			continue
		}
		if clientFor == nil {
			errs = append(errs, errors.New("agentim: no group client is available to reconcile bindings"))
			break
		}
		api, err := clientFor(ctx, channel)
		if err != nil {
			errs = append(errs, fmt.Errorf("agentim: build the chat client for channel %d: %w", channel.ID, err))
			continue
		}
		if err := r.ReconcileChannel(ctx, channel, api); err != nil {
			errs = append(errs, fmt.Errorf("agentim: reconcile channel %d: %w", channel.ID, err))
		}
	}
	if err := r.ExpirePending(ctx); err != nil {
		errs = append(errs, err)
	}
	if err := r.refreshUnreadMetrics(ctx, channels); err != nil {
		slog.Warn("failed to refresh the group unread metric", log.WithError(err))
	}
	return errors.Join(errs...)
}

// ReconcileChannel aligns one channel's bindings with the chats its bot is in.
// A ListChats failure returns before any revoke: a failed listing is not
// evidence that the bot left every group.
func (r *Reconciler) ReconcileChannel(ctx context.Context, channel *store.QualityAgentChannelMessage, api ch.Adapter) error {
	if channel == nil {
		return errors.New("agentim: a channel is required to reconcile group bindings")
	}
	if api == nil {
		return errors.New("agentim: a chat client is required to reconcile group bindings")
	}
	if !api.Capabilities().ChatList {
		// Reconciliation is only a backstop for providers that can list chats. A
		// provider without that capability keeps its event-driven bindings; a
		// missing list must never be read as every chat being gone.
		return nil
	}
	externalFlag := api.Capabilities().ExternalChatFlag
	chats, err := api.ListChats(ctx)
	if err != nil {
		return fmt.Errorf("agentim: list chats for channel %d: %w", channel.ID, err)
	}
	bindings, err := r.store.ListQualityAgentGroupBindingsByChannel(ctx, channel.ID, true)
	if err != nil {
		return err
	}
	live := map[string]*store.QualityAgentGroupBindingMessage{}
	known := map[string]bool{}
	for _, binding := range bindings {
		known[binding.ChatID] = true
		if binding.Status == storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED {
			continue
		}
		if existing, ok := live[binding.ChatID]; !ok || binding.ID > existing.ID {
			live[binding.ChatID] = binding
		}
	}
	present := map[string]bool{}
	for i := range chats {
		chat := chats[i]
		if chat.ChatID == "" {
			continue
		}
		present[chat.ChatID] = true
		binding := live[chat.ChatID]
		if reason := chatRejectReason(&chat, nil); reason != "" {
			if binding != nil {
				if _, err := r.revokeByChat(ctx, channel.ID, chat.ChatID, reason); err != nil {
					return err
				}
			}
			continue
		}
		if binding == nil {
			if known[chat.ChatID] {
				// A revoked binding for a chat the bot is still in is left revoked:
				// an owner's revoke or an earlier externalization must not be undone
				// by the next reconcile pass.
				continue
			}
			if err := r.createBindingForChat(ctx, channel, chat, externalFlag); err != nil {
				return err
			}
			continue
		}
		if binding.Status == storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING && chat.Owner.ChannelLocalID != "" {
			promoted, promoteErr := r.promoteOwnerPendingBinding(ctx, channel, binding, chat.Owner.ChannelLocalID, externalFlag)
			if promoteErr != nil {
				return promoteErr
			}
			if promoted != nil {
				binding = promoted
			}
		}
		title, mode := chatTitleAndMode(&chat, nil)
		if _, err := r.store.UpdateQualityAgentGroupChatMetadata(ctx, binding.ConversationID, title, mode); err != nil {
			return err
		}
	}
	for chatID := range live {
		if present[chatID] {
			continue
		}
		if _, err := r.revokeByChat(ctx, channel.ID, chatID, bindingReasonRemoved); err != nil {
			return err
		}
	}
	return nil
}

// promoteOwnerPendingBinding activates a pending binding whose chat is owned by
// the agent's linked owner: adding the bot from the owner's account must not
// wait for approval even when an earlier reconcile pass created the binding.
func (r *Reconciler) promoteOwnerPendingBinding(ctx context.Context, channel *store.QualityAgentChannelMessage, binding *store.QualityAgentGroupBindingMessage, chatOwnerOpenID string, externalFlag bool) (*store.QualityAgentGroupBindingMessage, error) {
	if !externalFlag {
		return nil, nil
	}
	agent, err := r.store.GetQualityAgentByID(ctx, binding.AgentID)
	if err != nil || agent == nil {
		return nil, err
	}
	owner, err := qualityAgentLinkIsOwner(ctx, r.store, channel, chatOwnerOpenID, "", channel.TenantKey, agent)
	if err != nil || !owner {
		return nil, err
	}
	promoted, changed, err := r.promotePendingBinding(ctx, agent, binding)
	if err != nil || !changed {
		return nil, err
	}
	if err := r.notifyBinding(ctx, agent, promoted, bindingStateActive, bindingReasonApproved); err != nil {
		return nil, err
	}
	if err := r.enqueueWelcome(ctx, channel.ID, agent.DisplayName, promoted); err != nil {
		return nil, err
	}
	return promoted, nil
}

// createBindingForChat binds a chat the bot is in but the product has no live
// binding for. The chat's linked owner auto-approves it; anything else waits for
// approval.
func (r *Reconciler) createBindingForChat(ctx context.Context, channel *store.QualityAgentChannelMessage, chat ch.ChatInfo, externalFlag bool) error {
	agent, err := r.store.GetQualityAgentByID(ctx, channel.AgentID)
	if err != nil || agent == nil {
		return err
	}
	chatOwnerOwner := false
	if externalFlag {
		var err error
		chatOwnerOwner, err = qualityAgentLinkIsOwner(ctx, r.store, channel, chat.Owner.ChannelLocalID, "", channel.TenantKey, agent)
		if err != nil {
			return err
		}
	}
	var approvedBy *int32
	if chatOwnerOwner && agent.OwnerPrincipalID != nil {
		value := *agent.OwnerPrincipalID
		approvedBy = &value
	}
	title, mode := chatTitleAndMode(&chat, nil)
	binding, created, err := r.store.CreateQualityAgentGroupBinding(ctx, &store.CreateQualityAgentGroupBindingInput{
		WorkspaceID:       channel.WorkspaceID,
		AgentID:           agent.ID,
		ChannelID:         channel.ID,
		ExternalChatID:    chat.ChatID,
		ExternalChatMode:  mode,
		ExternalTenantKey: channel.TenantKey,
		Title:             title,
		AutoApprove:       chatOwnerOwner,
		ApprovedBy:        approvedBy,
		PendingTTL:        store.DefaultQualityAgentGroupBindingTTL,
	})
	if err != nil {
		return err
	}
	if !created {
		return nil
	}
	switch binding.Status {
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING:
		r.metrics.CountAgentGroupBinding(metrics.AgentGroupBindingPending)
		return r.notifyBinding(ctx, agent, binding, bindingStatePending, bindingReasonAwaitingApproval)
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE:
		r.metrics.CountAgentGroupBinding(metrics.AgentGroupBindingActive)
		if err := r.notifyBinding(ctx, agent, binding, bindingStateActive, bindingReasonApproved); err != nil {
			return err
		}
		return r.enqueueWelcome(ctx, channel.ID, agent.DisplayName, binding)
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED,
		storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED,
		storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_UNSPECIFIED:
		return nil
	default:
		return nil
	}
}

// ExpirePending revokes pending bindings whose approval window elapsed and
// notifies their owners. A notification failure is logged: the binding is
// already revoked and the next pass cannot find it again.
func (r *Reconciler) ExpirePending(ctx context.Context) error {
	revoked, err := r.store.ExpireQualityAgentPendingGroupBindings(ctx, r.now(), maxExpirePendingPerPass)
	if err != nil {
		return err
	}
	for _, binding := range revoked {
		r.metrics.CountAgentGroupBinding(metrics.AgentGroupBindingExpired)
		agent, agentErr := r.store.GetQualityAgentByID(ctx, binding.AgentID)
		if agentErr != nil {
			slog.Warn("failed to read the agent of an expired group binding",
				slog.Int64("binding", binding.ID), log.WithError(agentErr))
			continue
		}
		if notifyErr := r.notifyBinding(ctx, agent, binding, bindingStateRevoked, bindingReasonExpired); notifyErr != nil {
			slog.Warn("failed to notify the owner of an expired group binding",
				slog.Int64("binding", binding.ID), log.WithError(notifyErr))
		}
	}
	return nil
}

// refreshUnreadMetrics sums the relevant unread group backlog of the active
// agents so the gauge reflects what the collab lane still has to drain.
func (r *Reconciler) refreshUnreadMetrics(ctx context.Context, channels []*store.QualityAgentChannelMessage) error {
	if r.metrics == nil {
		return nil
	}
	settings, err := r.loadSettings(ctx)
	if err != nil {
		return err
	}
	includeGuests := settings.GuestReadOnly()
	agents := map[int64]bool{}
	for _, channel := range channels {
		if channel != nil && channel.AgentID > 0 {
			agents[channel.AgentID] = true
		}
	}
	total := 0
	for agentID := range agents {
		rooms, err := r.store.ListQualityAgentUnreadGroupRooms(ctx, agentID, includeGuests, 200)
		if err != nil {
			return err
		}
		for _, room := range rooms {
			total += int(room.UnreadCount)
		}
	}
	r.metrics.SetAgentGroupUnreadMessages(total)
	return nil
}
