// Package agentimrunner runs the quality agents' external channel bridge: it
// opens enabled channels' provider long connections, consumes the inbound event
// inbox and drains the outbound queue. The runtime is gated by the workspace
// quality_agent_im_enabled switch; turning it off stops connections and
// processing while retaining stored data.
package agentimrunner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/runner"
	"github.com/Ranxy/metaxisdata/backend/store"

	// Register the Feishu adapter so channel.Open can build it in production.
	_ "github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
)

const (
	tickInterval = 2 * time.Second
	// eventLease bounds how long a claimed event may stay PROCESSING after a
	// crash before another pass reclaims it.
	eventLease = 2 * time.Minute
	// eventClaimLimit bounds how many events one pass handles.
	eventClaimLimit = 20
	// maxEventAttempts is the automatic retry budget of one event.
	maxEventAttempts int32 = 6
	// connectionRetryDelay prevents a broken credential from reconnecting in a
	// tight loop.
	connectionRetryDelay = 30 * time.Second
	// defaultReconcileInterval bounds how stale a group binding can get before
	// the periodic GET /im/v1/chats pass corrects it.
	defaultReconcileInterval = 10 * time.Minute
	// defaultCleanupInterval is how often terminal channel rows past their
	// retention cutoff are deleted.
	defaultCleanupInterval = time.Hour
	// cleanupBatch bounds one retention delete; a pass loops while a table keeps
	// returning full batches, up to cleanupMaxBatches.
	cleanupBatch      = 1000
	cleanupMaxBatches = 10
)

// Runner drives the channel bridge. It is the only owner of the long
// connections in this process.
type Runner struct {
	store        *store.Store
	bridge       *agentim.Bridge
	outbox       *agentim.OutboxWorker
	reconciler   *agentim.Reconciler
	metrics      *metrics.Metrics
	loadSettings func(ctx context.Context) (dataquality.Settings, error)
	now          func() time.Time
	tick         time.Duration

	reconcileInterval time.Duration
	cleanupInterval   time.Duration
	lastReconcile     time.Time
	lastCleanup       time.Time
	adapterFactory    agentim.AdapterFactory
	adapters          map[int64]cachedAdapter

	mu          sync.Mutex
	connections map[int64]*longConnection
	retryAfter  map[int64]time.Time
	notify      chan struct{}
	wg          sync.WaitGroup
}

type longConnection struct {
	cancel    context.CancelFunc
	appID     string
	updatedAt time.Time
}

type cachedAdapter struct {
	appID     string
	provider  ch.Provider
	updatedAt time.Time
	adapter   ch.Adapter
}

// NewRunner builds the channel runner over the store and the owner-lane
// handler.
func NewRunner(stores *store.Store, handler agentim.OwnerChannelHandler) *Runner {
	return &Runner{
		store:      stores,
		bridge:     agentim.NewBridge(stores, handler),
		outbox:     agentim.NewOutboxWorker(stores),
		reconciler: agentim.NewReconciler(stores),
		loadSettings: func(ctx context.Context) (dataquality.Settings, error) {
			return dataquality.LoadSettings(ctx, stores)
		},
		now:               func() time.Time { return time.Now().UTC() },
		tick:              tickInterval,
		reconcileInterval: defaultReconcileInterval,
		cleanupInterval:   defaultCleanupInterval,
		adapterFactory:    ch.Open,
		adapters:          map[int64]cachedAdapter{},
		connections:       map[int64]*longConnection{},
		retryAfter:        map[int64]time.Time{},
		notify:            make(chan struct{}, 1),
	}
}

// SetAdapterFactory replaces the channel-adapter factory used by the outbox,
// event normalization and group metadata, for tests and alternate transports.
// The per-channel caches are dropped so the next pass rebuilds adapters.
func (r *Runner) SetAdapterFactory(factory agentim.AdapterFactory) {
	if factory == nil {
		return
	}
	r.adapterFactory = factory
	r.adapters = map[int64]cachedAdapter{}
	r.outbox.SetAdapterFactory(factory)
}

// SetFileStore wires the file storage backend used to upload delivered files
// and report artifacts to the provider. Nil makes file rows fail while text
// delivery continues.
func (r *Runner) SetFileStore(registry *filestore.Registry) {
	r.outbox.SetFileStore(registry)
}

// SetReconcileInterval overrides how often bindings are reconciled against
// the provider. Zero disables periodic reconciliation; tests use a short interval.
func (r *Runner) SetReconcileInterval(interval time.Duration) {
	r.reconcileInterval = interval
}

// SetCleanupInterval overrides how often retention cleanup runs. Zero disables
// cleanup.
func (r *Runner) SetCleanupInterval(interval time.Duration) {
	r.cleanupInterval = interval
}

// SetSendInterval overrides the per-chat outbound send spacing. Zero disables
// it, which tests want.
func (r *Runner) SetSendInterval(interval time.Duration) {
	r.outbox.SetSendInterval(interval)
}

// SetGroupBindingNotifier wires the owner notifications for group-binding
// lifecycle changes to both the live bridge and the reconciler. Nil disables
// notifications.
func (r *Runner) SetGroupBindingNotifier(notifier agentim.GroupBindingNotifier) {
	r.bridge.SetGroupBindingNotifier(notifier)
	r.reconciler.SetGroupBindingNotifier(notifier)
}

// SetCardActionHandler wires the parsed card callback handler. Nil leaves card
// callbacks ignored; product approval remains the authority.
func (r *Runner) SetCardActionHandler(handler agentim.CardActionHandler) {
	r.bridge.SetCardActionHandler(handler)
}

// SetMetrics wires the channel event and outbound delivery counters. Nil
// disables instrumentation.
func (r *Runner) SetMetrics(m *metrics.Metrics) {
	r.metrics = m
	r.bridge.SetMetrics(m)
	r.outbox.SetMetrics(m)
	r.reconciler.SetMetrics(m)
}

// Name identifies the runner in logs.
func (*Runner) Name() string {
	return "agentim"
}

// Run drives the loop until ctx is cancelled, then closes all connections.
func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(runner.Jitter(r.tick))
	defer ticker.Stop()
	defer r.stopAllConnections()
	for {
		r.runOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-r.notify:
		}
	}
}

func (r *Runner) runOnce(ctx context.Context) {
	settings, err := r.loadSettings(ctx)
	if err != nil {
		slog.Warn("failed to load the data quality settings for the channel runner", log.WithError(err))
		return
	}
	if !settings.QualityAgentIMEnabled {
		r.stopAllConnections()
		return
	}
	channels, err := r.listChannels(ctx)
	if err != nil {
		slog.Warn("failed to list the agent channels", log.WithError(err))
		return
	}
	r.reconcileConnections(ctx, channels)
	r.observeConnectionMetrics()
	r.processEvents(ctx, channels)
	if err := r.outbox.Process(ctx); err != nil {
		slog.Warn("failed to process the agent outbound queue", log.WithError(err))
	}
	r.reconcileBindings(ctx, channels)
	r.runRetentionCleanup(ctx, settings)
}

// reconcileBindings runs the periodic group reconciler when its interval
// elapsed. A failed pass is logged and retried on the next interval; a failed
// listing never revokes a binding.
func (r *Runner) reconcileBindings(ctx context.Context, channels []*store.QualityAgentChannelMessage) {
	now := r.now()
	if !intervalDue(r.lastReconcile, now, r.reconcileInterval) {
		return
	}
	r.lastReconcile = now
	if err := r.reconciler.Reconcile(ctx, channels, r.adapterFor); err != nil {
		slog.Warn("failed to reconcile group bindings", log.WithError(err))
	}
}

// runRetentionCleanup deletes terminal channel rows past their retention cutoff
// when the cleanup interval elapsed. Unread work and pending outbound rows are
// never removed by the store queries.
func (r *Runner) runRetentionCleanup(ctx context.Context, settings dataquality.Settings) {
	now := r.now()
	if !intervalDue(r.lastCleanup, now, r.cleanupInterval) {
		return
	}
	r.lastCleanup = now
	roomBefore, eventBefore, outboundBefore := settings.QualityAgentRetentionCutoffs(now)
	workspaceID, err := r.store.GetWorkspaceID(ctx)
	if err != nil {
		slog.Warn("failed to resolve the workspace for retention cleanup", log.WithError(err))
		return
	}
	drainCleanup(func() (int64, error) {
		return r.store.DeleteQualityAgentRoomMessagesBefore(ctx, workspaceID, roomBefore, cleanupBatch)
	}, "room messages")
	drainCleanup(func() (int64, error) {
		return r.store.DeleteQualityAgentChannelEventsBefore(ctx, eventBefore, cleanupBatch)
	}, "channel events")
	drainCleanup(func() (int64, error) {
		return r.store.DeleteQualityAgentOutboundMessagesBefore(ctx, outboundBefore, cleanupBatch)
	}, "outbound messages")
}

// intervalDue reports whether a periodic task whose last run was last is due at
// now. A zero interval disables the task; a zero last run means it never ran.
func intervalDue(last, now time.Time, interval time.Duration) bool {
	if interval <= 0 {
		return false
	}
	return last.IsZero() || now.Sub(last) >= interval
}

// drainCleanup runs one cleanup query until it deletes a partial batch or hits
// cleanupMaxBatches, so one pass drains a backlog without holding long locks.
func drainCleanup(deleteBatch func() (int64, error), label string) {
	for range cleanupMaxBatches {
		deleted, err := deleteBatch()
		if err != nil {
			slog.Warn("failed to delete expired channel rows",
				slog.String("table", label), log.WithError(err))
			return
		}
		if deleted < cleanupBatch {
			return
		}
	}
}

func (r *Runner) listChannels(ctx context.Context) ([]*store.QualityAgentChannelMessage, error) {
	workspaceID, err := r.store.GetWorkspaceID(ctx)
	if err != nil {
		return nil, err
	}
	return r.store.ListQualityAgentChannels(ctx, workspaceID)
}

// adapterFor returns the channel adapter for one channel, reusing the cached
// adapter until the channel's app id, provider or credential row changes.
func (r *Runner) adapterFor(ctx context.Context, channel *store.QualityAgentChannelMessage) (ch.Adapter, error) {
	if channel == nil || channel.ID <= 0 {
		return nil, errors.New("agentim: a channel is required to build a channel adapter")
	}
	if adapter, ok := lookupCachedAdapter(r.adapters, channel); ok {
		return adapter, nil
	}
	provider := agentim.ChannelProvider(channel.Provider)
	secret, err := r.store.GetQualityAgentChannelSecret(ctx, channel.ID)
	if err != nil {
		return nil, err
	}
	adapter, err := r.adapterFactory(provider, ch.Credentials{
		AppID:     channel.AppID,
		AppSecret: secret,
		BotID:     channel.BotOpenID,
	})
	if err != nil {
		return nil, err
	}
	r.adapters[channel.ID] = cachedAdapter{
		appID:     channel.AppID,
		provider:  provider,
		updatedAt: channel.UpdatedAt,
		adapter:   adapter,
	}
	return adapter, nil
}

// lookupCachedAdapter returns the cached adapter while the channel's app id,
// provider and credential row are unchanged.
func lookupCachedAdapter(cache map[int64]cachedAdapter, channel *store.QualityAgentChannelMessage) (ch.Adapter, bool) {
	if channel == nil {
		return nil, false
	}
	cached, ok := cache[channel.ID]
	provider := agentim.ChannelProvider(channel.Provider)
	if !ok || cached.appID != channel.AppID || cached.provider != provider || !cached.updatedAt.Equal(channel.UpdatedAt) {
		return nil, false
	}
	return cached.adapter, true
}

// reconcileConnections starts one long connection per enabled bound channel and
// stops connections whose channel was disabled, unbound or removed.
func (r *Runner) reconcileConnections(ctx context.Context, channels []*store.QualityAgentChannelMessage) {
	desired := map[int64]*store.QualityAgentChannelMessage{}
	for _, channel := range channels {
		if channel.Status == storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED && channel.AgentID > 0 {
			desired[channel.ID] = channel
		}
	}
	r.mu.Lock()
	for id, connection := range r.connections {
		channel := desired[id]
		if channel == nil || connection.appID != channel.AppID || !connection.updatedAt.Equal(channel.UpdatedAt) {
			connection.cancel()
			delete(r.connections, id)
		}
	}
	r.mu.Unlock()
	for id, channel := range desired {
		r.mu.Lock()
		_, running := r.connections[id]
		notBefore, backedOff := r.retryAfter[id]
		r.mu.Unlock()
		if running || (backedOff && r.now().Before(notBefore)) {
			continue
		}
		adapter, err := r.adapterFor(ctx, channel)
		if err != nil {
			_ = r.store.SetQualityAgentChannelError(ctx, channel.ID, err.Error())
			r.setRetryAfter(id)
			continue
		}
		if !adapter.Capabilities().InboundConnection {
			_ = r.store.SetQualityAgentChannelError(ctx, channel.ID, "the provider does not support an inbound connection")
			r.setRetryAfter(id)
			continue
		}
		connectionCtx, cancel := context.WithCancel(ctx)
		connection := &longConnection{cancel: cancel, appID: channel.AppID, updatedAt: channel.UpdatedAt}
		r.mu.Lock()
		r.connections[id] = connection
		delete(r.retryAfter, id)
		r.mu.Unlock()
		channelID := channel.ID
		if hooks, ok := adapter.(ch.ConnectionHooks); ok {
			hooks.SetConnectionHooks(ch.ConnectionCallbacks{
				OnReady: func() {
					// A successful (re)connection clears the previous failure; the
					// update leaves updated_at alone so the runner does not restart
					// the connection it just stabilized.
					_ = r.store.SetQualityAgentChannelError(context.Background(), channelID, "")
					slog.Info("the channel long connection is ready", slog.Int64("channel", channelID))
				},
				OnError: func(err error) {
					if err != nil {
						_ = r.store.SetQualityAgentChannelError(context.Background(), channelID, err.Error())
					}
				},
			})
		}
		r.wg.Go(func() {
			runErr := adapter.Start(connectionCtx, func(eventCtx context.Context, event *ch.Event) {
				r.acceptEvent(eventCtx, channelID, adapter, event)
			})
			if runErr != nil && connectionCtx.Err() == nil {
				slog.Warn("the channel long connection stopped",
					slog.Int64("channel", channelID), log.WithError(runErr))
				_ = r.store.SetQualityAgentChannelError(context.Background(), channelID, runErr.Error())
			}
			r.connectionStopped(id, connection)
		})
	}
}

func (r *Runner) connectionStopped(channelID int64, connection *longConnection) {
	connection.cancel()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.connections[channelID] == connection {
		delete(r.connections, channelID)
		r.retryAfter[channelID] = r.now().Add(connectionRetryDelay)
	}
}

func (r *Runner) setRetryAfter(channelID int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.retryAfter[channelID] = r.now().Add(connectionRetryDelay)
}

func (r *Runner) stopAllConnections() {
	r.mu.Lock()
	for id, connection := range r.connections {
		connection.cancel()
		delete(r.connections, id)
	}
	r.mu.Unlock()
	r.wg.Wait()
	r.metrics.SetAgentChannelConnections(0)
}

func (r *Runner) observeConnectionMetrics() {
	r.mu.Lock()
	count := len(r.connections)
	r.mu.Unlock()
	r.metrics.SetAgentChannelConnections(count)
}

// acceptEvent persists one raw event inside the adapter callback and signals the
// loop. It performs no parsing beyond indexing fields, so the ACK stays well
// inside the provider's acknowledgement window.
func (r *Runner) acceptEvent(ctx context.Context, channelID int64, adapter ch.Adapter, event *ch.Event) {
	if event == nil {
		return
	}
	eventID := channelEventID(event)
	if eventID == "" {
		slog.Warn("dropped a channel event with no id", slog.Int64("channel", channelID))
		return
	}
	payload := event.Raw
	if adapter != nil {
		payload = adapter.SanitizeRaw(event.Raw)
	}
	input := &store.AcceptQualityAgentChannelEventInput{
		ChannelID: channelID,
		EventID:   eventID,
		EventType: event.EventType,
		Payload:   payload,
	}
	if event.Message != nil {
		input.ExternalMessageID = event.Message.MessageID
		input.ExternalChatID = event.Message.ChatID
		input.ExternalOpenID = event.Message.Sender.ChannelLocalID
	}
	accepted, created, err := r.store.AcceptQualityAgentChannelEvent(ctx, input)
	if err != nil {
		r.metrics.CountAgentChannelEvent(metrics.AgentChannelEventAcceptError)
		slog.Warn("failed to persist a channel event",
			slog.Int64("channel", channelID), slog.String("event_id", eventID), log.WithError(err))
		return
	}
	if accepted != nil {
		_ = r.store.TouchQualityAgentChannelEvent(ctx, channelID, accepted.ReceivedAt)
	}
	if created {
		r.metrics.CountAgentChannelEvent(metrics.AgentChannelEventReceived)
		select {
		case r.notify <- struct{}{}:
		default:
		}
	} else {
		r.metrics.CountAgentChannelEvent(metrics.AgentChannelEventDuplicate)
	}
}

// channelEventID uses the header id, then the message id, then a content hash so
// a retried event without an id is still deduplicated.
func channelEventID(event *ch.Event) string {
	if event.EventID != "" {
		return event.EventID
	}
	if event.Message != nil && event.Message.MessageID != "" {
		return "message:" + event.Message.MessageID
	}
	if len(event.Raw) > 0 {
		sum := sha256.Sum256(event.Raw)
		return "raw:" + hex.EncodeToString(sum[:8])
	}
	return ""
}

// processEvents claims and handles due inbox rows. A malformed or unsupported
// event is terminal; a transient processing failure retries with backoff.
func (r *Runner) processEvents(ctx context.Context, channels []*store.QualityAgentChannelMessage) {
	byID := make(map[int64]*store.QualityAgentChannelMessage, len(channels))
	for _, channel := range channels {
		byID[channel.ID] = channel
	}
	now := r.now()
	if _, err := r.store.RecoverStaleQualityAgentChannelEvents(ctx, now, eventLease); err != nil {
		slog.Warn("failed to recover stale channel events", log.WithError(err))
		return
	}
	events, err := r.store.ClaimQualityAgentChannelEvents(ctx, now, eventClaimLimit, maxEventAttempts)
	if err != nil {
		slog.Warn("failed to claim channel events", log.WithError(err))
		return
	}
	for _, event := range events {
		r.processEvent(ctx, event, byID[event.ChannelID])
	}
}

func (r *Runner) processEvent(ctx context.Context, event *store.QualityAgentChannelEventMessage, channel *store.QualityAgentChannelMessage) {
	if channel == nil || channel.AgentID == 0 ||
		channel.Status != storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED {
		_ = r.store.FinishQualityAgentChannelEvent(ctx, event.ID,
			storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_IGNORED,
			"channel is no longer enabled or bound", r.now())
		r.metrics.CountAgentChannelEvent(metrics.AgentChannelEventIgnored)
		return
	}
	adapter, err := r.adapterFor(ctx, channel)
	if err != nil {
		r.failChannelEvent(ctx, event, err)
		return
	}
	normalized, err := adapter.Normalize(event.EventType, event.Payload, ch.BotIdentity{
		Provider:       adapter.Provider(),
		ChannelLocalID: channel.BotOpenID,
	})
	if err != nil {
		_ = r.store.FinishQualityAgentChannelEvent(ctx, event.ID,
			storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_IGNORED,
			"malformed event: "+err.Error(), r.now())
		r.metrics.CountAgentChannelEvent(metrics.AgentChannelEventMalformed)
		return
	}
	outcome, processErr := r.bridge.Process(ctx, channel, normalized, adapter)
	if processErr != nil {
		r.failChannelEvent(ctx, event, processErr)
		return
	}
	status := storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_PROCESSED
	reason := ""
	if outcome.Ignored {
		status = storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_IGNORED
		reason = outcome.Reason
	}
	_ = r.store.FinishQualityAgentChannelEvent(ctx, event.ID, status, reason, r.now())
	if outcome.Ignored {
		r.metrics.CountAgentChannelEvent(metrics.AgentChannelEventIgnored)
	} else {
		r.metrics.CountAgentChannelEvent(metrics.AgentChannelEventProcessed)
	}
}

// failChannelEvent records one processing failure on the event row, retrying
// with backoff until the automatic attempt budget is exhausted.
func (r *Runner) failChannelEvent(ctx context.Context, event *store.QualityAgentChannelEventMessage, processErr error) {
	attempts := event.Attempts
	if attempts >= maxEventAttempts {
		_ = r.store.FinishQualityAgentChannelEvent(ctx, event.ID,
			storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_FAILED,
			processErr.Error(), r.now())
		r.metrics.CountAgentChannelEvent(metrics.AgentChannelEventFailed)
		slog.Warn("a channel event failed permanently",
			slog.Int64("event", event.ID), slog.Int64("channel", event.ChannelID), log.WithError(processErr))
		return
	}
	_ = r.store.FinishQualityAgentChannelEvent(ctx, event.ID,
		storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_FAILED,
		processErr.Error(), r.now().Add(eventRetryBackoff(attempts)))
	r.metrics.CountAgentChannelEvent(metrics.AgentChannelEventFailed)
}

func eventRetryBackoff(attempts int32) time.Duration {
	switch attempts {
	case 1:
		return time.Minute
	case 2:
		return 5 * time.Minute
	case 3:
		return 15 * time.Minute
	case 4:
		return time.Hour
	default:
		return 6 * time.Hour
	}
}
