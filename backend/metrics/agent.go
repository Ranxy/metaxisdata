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
	}
}

func (m agentMetrics) collectors() []prometheus.Collector {
	collectors := []prometheus.Collector{m.calls, m.duration, m.resultLen}
	collectors = append(collectors, m.cases.collectors()...)
	collectors = append(collectors, m.owner.collectors()...)
	return append(collectors, m.channelEvents, m.channelOutbound)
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
