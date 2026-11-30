package metrics

import (
	"strings"

	"github.com/prometheus/client_golang/prometheus"
)

// ownerMetrics instruments the agent's owner-visible publication channel: what it
// published and what the publication policy refused.
//
// The agent wakes many times per investigation, so the channel's health is not only
// how much it says but whether the runtime had to stop it. A refused publication is
// the observation that the prompt is asking for a message the policy will not
// deliver, the same way a refused write is for the delegation.
type ownerMetrics struct {
	messages *prometheus.CounterVec
	refused  *prometheus.CounterVec
}

func newOwnerMetrics() ownerMetrics {
	return ownerMetrics{
		messages: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "owner_messages_total",
			Help:      "Owner-visible messages the agent engine wrote, by intent; runner-generated notes are not counted.",
		}, []string{"intent"}),
		refused: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "agent",
			Name:      "owner_write_refused_total",
			Help:      "Agent owner publications the runtime refused before writing, by reason.",
		}, []string{"reason"}),
	}
}

func (m ownerMetrics) collectors() []prometheus.Collector {
	return []prometheus.Collector{m.messages, m.refused}
}

// ObserveAgentOwnerMessage records one owner-visible message an agent wrote. A nil
// Metrics records nothing.
func (m *Metrics) ObserveAgentOwnerMessage(intent string) {
	if m == nil {
		return
	}
	m.Agent.owner.messages.WithLabelValues(agentOwnerIntentLabel(intent)).Inc()
}

// ObserveAgentOwnerMessageRefused records one owner publication the runtime refused.
func (m *Metrics) ObserveAgentOwnerMessageRefused(reason string) {
	if m == nil {
		return
	}
	m.Agent.owner.refused.WithLabelValues(agentOwnerRefusalLabel(reason)).Inc()
}

// agentOwnerIntentLabel renders one publication intent for a metric label. The
// vocabulary is the closed set the engine writes, so an unknown value collapses to
// "other" and the label stays bounded.
func agentOwnerIntentLabel(intent string) string {
	switch strings.ToLower(strings.TrimSpace(intent)) {
	case "message", "question", "notice", "report", "answer":
		return strings.ToLower(strings.TrimSpace(intent))
	default:
		return "other"
	}
}

// agentOwnerRefusalLabel renders one refusal reason for a metric label.
func agentOwnerRefusalLabel(reason string) string {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "quiet-window", "one-per-wake":
		return strings.ToLower(strings.TrimSpace(reason))
	default:
		return "other"
	}
}
