// Package agentimrunner runs the quality agents' external channel bridge: it
// opens enabled channels' Feishu long connections, consumes the inbound event
// inbox and drains the outbound queue. The runtime is gated by the workspace
// quality_agent_im_enabled switch; turning it off stops connections and
// processing while retaining stored data.
package agentimrunner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"sync"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
	"github.com/Ranxy/metaxisdata/backend/runner"
	"github.com/Ranxy/metaxisdata/backend/store"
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
)

// Runner drives the channel bridge. It is the only owner of the long
// connections in this process.
type Runner struct {
	store        *store.Store
	bridge       *agentim.Bridge
	outbox       *agentim.OutboxWorker
	metrics      *metrics.Metrics
	loadSettings func(ctx context.Context) (dataquality.Settings, error)
	now          func() time.Time
	tick         time.Duration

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

// NewRunner builds the channel runner over the store and the owner-lane
// handler.
func NewRunner(stores *store.Store, handler agentim.OwnerChannelHandler) *Runner {
	return &Runner{
		store:  stores,
		bridge: agentim.NewBridge(stores, handler),
		outbox: agentim.NewOutboxWorker(stores),
		loadSettings: func(ctx context.Context) (dataquality.Settings, error) {
			return dataquality.LoadSettings(ctx, stores)
		},
		now:         func() time.Time { return time.Now().UTC() },
		tick:        tickInterval,
		connections: map[int64]*longConnection{},
		retryAfter:  map[int64]time.Time{},
		notify:      make(chan struct{}, 1),
	}
}

// SetOutboxClientFactory replaces the outbound client, for tests.
func (r *Runner) SetOutboxClientFactory(factory agentim.OutboundClientFactory) {
	r.outbox.SetClientFactory(factory)
}

// SetMetrics wires the channel event and outbound delivery counters. Nil
// disables instrumentation.
func (r *Runner) SetMetrics(m *metrics.Metrics) {
	r.metrics = m
	r.outbox.SetMetrics(m)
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
	r.processEvents(ctx, channels)
	if err := r.outbox.Process(ctx); err != nil {
		slog.Warn("failed to process the agent outbound queue", log.WithError(err))
	}
}

func (r *Runner) listChannels(ctx context.Context) ([]*store.QualityAgentChannelMessage, error) {
	workspaceID, err := r.store.GetWorkspaceID(ctx)
	if err != nil {
		return nil, err
	}
	return r.store.ListQualityAgentChannels(ctx, workspaceID)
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
		secret, err := r.store.GetQualityAgentChannelSecret(ctx, channel.ID)
		if err != nil {
			_ = r.store.SetQualityAgentChannelError(ctx, channel.ID, err.Error())
			r.setRetryAfter(id)
			continue
		}
		connectionCtx, cancel := context.WithCancel(ctx)
		connection := &longConnection{cancel: cancel, appID: channel.AppID, updatedAt: channel.UpdatedAt}
		r.mu.Lock()
		r.connections[id] = connection
		delete(r.retryAfter, id)
		r.mu.Unlock()
		cfg := feishu.Config{
			AppID:     channel.AppID,
			AppSecret: secret,
			BotOpenID: channel.BotOpenID,
			OnReady: func() {
				// A successful (re)connection clears the previous failure; the
				// update leaves updated_at alone so the runner does not restart
				// the connection it just stabilized.
				_ = r.store.SetQualityAgentChannelError(context.Background(), channel.ID, "")
			},
		}
		r.wg.Go(func() {
			runErr := feishu.RunLongConnection(connectionCtx, cfg, func(eventCtx context.Context, event *feishu.Event) {
				r.acceptEvent(eventCtx, channel.ID, event)
			})
			if runErr != nil && connectionCtx.Err() == nil {
				slog.Warn("the Feishu long connection stopped",
					slog.Int64("channel", channel.ID), log.WithError(runErr))
				_ = r.store.SetQualityAgentChannelError(context.Background(), channel.ID, runErr.Error())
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
}

// acceptEvent persists one raw event inside the SDK callback and signals the
// loop. It performs no parsing beyond indexing fields, so the ACK stays well
// inside Feishu's three-second window.
func (r *Runner) acceptEvent(ctx context.Context, channelID int64, event *feishu.Event) {
	if event == nil {
		return
	}
	eventID := channelEventID(event)
	if eventID == "" {
		slog.Warn("dropped a channel event with no id", slog.Int64("channel", channelID))
		return
	}
	input := &store.AcceptQualityAgentChannelEventInput{
		ChannelID: channelID,
		EventID:   eventID,
		EventType: event.EventType,
		Payload:   agentim.SanitizeEventPayload(event.Raw),
	}
	if event.Message != nil {
		input.ExternalMessageID = event.Message.MessageID
		input.ExternalChatID = event.Message.ChatID
		input.ExternalOpenID = event.Message.SenderOpenID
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
func channelEventID(event *feishu.Event) string {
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
	normalized, err := feishu.Normalize(event.EventType, event.Payload, channel.BotOpenID)
	if err != nil {
		_ = r.store.FinishQualityAgentChannelEvent(ctx, event.ID,
			storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_IGNORED,
			"malformed event: "+err.Error(), r.now())
		r.metrics.CountAgentChannelEvent(metrics.AgentChannelEventMalformed)
		return
	}
	outcome, processErr := r.bridge.Process(ctx, channel, normalized)
	if processErr != nil {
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
