package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// agentMetrics instruments model-facing tool executions on every surface: the
// built-in agent products and the MCP endpoint. Labels stay bounded: the tool
// names come from a static whitelist and the product is the spec or surface name.
type agentMetrics struct {
	calls     *prometheus.CounterVec
	duration  *prometheus.HistogramVec
	resultLen *prometheus.HistogramVec
	// cases instruments the agent's work items: opened, where they end up, and the writes the
	// delegation refused.
	cases caseMetrics
	// owner instruments the owner-visible publication channel: what the agent said and what the
	// publication policy refused.
	owner ownerMetrics
	// channels instruments the external agent channels: inbound events by result and
	// outbound deliveries by message kind and outcome.
	channelEvents   *prometheus.CounterVec
	channelOutbound *prometheus.CounterVec
	// The group lane: stored/ignored messages, binding transitions, COLLAB wakes,
	// per-turn batch size, unread backlog and cursor lag.
	groupMessages    *prometheus.CounterVec
	groupBindings    *prometheus.CounterVec
	collabWakes      *prometheus.CounterVec
	collabBatchRooms prometheus.Histogram
	collabBatchMsgs  prometheus.Histogram
	roomCursorLag    prometheus.Histogram
	groupUnreadMsgs  prometheus.Gauge
	// Action approvals: created/decided/executed outcomes and the pending backlog.
	actionApprovals        *prometheus.CounterVec
	actionApprovalsPending prometheus.Gauge
	// External channel health: open long connections and undelivered outbox rows.
	channelConnections prometheus.Gauge
	outboxPending      prometheus.Gauge
}

func newAgentMetrics() agentMetrics {
	return agentMetrics{
		calls: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "tool_calls_total",
			Help:      "Tool executions by product, tool and outcome.",
		}, []string{"product", "tool", "outcome"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "tool_call_duration_seconds",
			Help:      "Tool execution duration in seconds, by product and tool.",
			Buckets:   []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30},
		}, []string{"product", "tool"}),
		resultLen: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "tool_result_bytes",
			Help:      "Model-visible tool result size in bytes, by product and tool.",
			Buckets:   []float64{64, 256, 1024, 4096, 8192, 16384, 65536},
		}, []string{"product", "tool"}),
		cases: newCaseMetrics(),
		owner: newOwnerMetrics(),
		channelEvents: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "channel_events_total",
			Help:      "Inbound agent-channel events by processing result.",
		}, []string{"result"}),
		channelOutbound: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "channel_outbound_total",
			Help:      "Outbound agent-channel deliveries by message kind and outcome.",
		}, []string{"kind", "outcome"}),
		groupMessages: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "group_messages_total",
			Help:      "Inbound group messages by processing outcome.",
		}, []string{"outcome"}),
		groupBindings: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "group_bindings_total",
			Help:      "Group binding lifecycle transitions by action.",
		}, []string{"action"}),
		collabWakes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "collab_wakes_total",
			Help:      "Group-lane (COLLAB) wakes by result.",
		}, []string{"result"}),
		collabBatchRooms: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "collab_batch_rooms",
			Help:      "Rooms included in one group-lane wake batch.",
			Buckets:   []float64{1, 2, 3, 4, 5, 6, 10, 20},
		}),
		collabBatchMsgs: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "collab_batch_messages",
			Help:      "Unread messages included in one group-lane wake batch.",
			Buckets:   []float64{1, 2, 3, 4, 5, 6, 10, 20, 50},
		}),
		roomCursorLag: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "room_cursor_lag_messages",
			Help:      "Unread relevant messages behind the newest room version when a group lane wakes.",
			Buckets:   []float64{1, 2, 3, 5, 10, 20, 50, 100, 500},
		}),
		groupUnreadMsgs: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "group_unread_messages",
			Help:      "Relevant unread group messages observed by the last reconcile pass.",
		}),
		actionApprovals: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "action_approvals_total",
			Help:      "Action approval lifecycle events (created, approved, denied, executed, failed, stale, expired, cancelled).",
		}, []string{"event"}),
		actionApprovalsPending: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "action_approvals_pending",
			Help:      "Pending action approvals observed by the last approval runner pass.",
		}),
		channelConnections: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "channel_connections",
			Help:      "Open Feishu long connections held by this process.",
		}),
		outboxPending: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "channel_outbound_pending",
			Help:      "Agent-channel outbound rows still pending or sending after the last outbox pass.",
		}),
	}
}

func (m agentMetrics) collectors() []prometheus.Collector {
	collectors := []prometheus.Collector{m.calls, m.duration, m.resultLen}
	collectors = append(collectors, m.cases.collectors()...)
	collectors = append(collectors, m.owner.collectors()...)
	collectors = append(collectors, m.channelEvents, m.channelOutbound, m.groupMessages,
		m.groupBindings, m.collabWakes, m.collabBatchRooms, m.collabBatchMsgs,
		m.roomCursorLag, m.groupUnreadMsgs, m.actionApprovals, m.actionApprovalsPending,
		m.channelConnections, m.outboxPending)
	return collectors
}

// ObserveAgentToolCall records one tool execution. A nil Metrics records nothing.
func (m *Metrics) ObserveAgentToolCall(product, tool, outcome string, duration time.Duration, resultBytes int) {
	if m == nil {
		return
	}
	m.Agent.calls.WithLabelValues(product, tool, outcome).Inc()
	m.Agent.duration.WithLabelValues(product, tool).Observe(duration.Seconds())
	m.Agent.resultLen.WithLabelValues(product, tool).Observe(float64(resultBytes))
}
