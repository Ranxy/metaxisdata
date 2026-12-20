package metrics

import "strings"

// Agent-channel event result labels.
const (
	AgentChannelEventReceived    = "received"
	AgentChannelEventDuplicate   = "duplicate"
	AgentChannelEventProcessed   = "processed"
	AgentChannelEventIgnored     = "ignored"
	AgentChannelEventMalformed   = "malformed"
	AgentChannelEventFailed      = "failed"
	AgentChannelEventAcceptError = "accept_error"
)

// Agent-channel outbound outcome and kind labels.
const (
	AgentChannelOutboundSent      = "sent"
	AgentChannelOutboundRetry     = "retry"
	AgentChannelOutboundFailed    = "failed"
	AgentChannelOutboundCancelled = "cancelled"

	AgentChannelKindText = "text"
	AgentChannelKindCard = "card"
)

// CountAgentChannelEvent records one inbound event result. A nil Metrics
// records nothing.
func (m *Metrics) CountAgentChannelEvent(result string) {
	if m == nil {
		return
	}
	m.Agent.channelEvents.WithLabelValues(agentChannelEventLabel(result)).Inc()
}

// CountAgentChannelOutbound records one outbound chunk result. A nil Metrics
// records nothing.
func (m *Metrics) CountAgentChannelOutbound(kind, outcome string) {
	if m == nil {
		return
	}
	m.Agent.channelOutbound.WithLabelValues(agentChannelKindLabel(kind), agentChannelOutcomeLabel(outcome)).Inc()
}

func agentChannelEventLabel(result string) string {
	switch value := strings.ToLower(strings.TrimSpace(result)); value {
	case AgentChannelEventReceived, AgentChannelEventDuplicate, AgentChannelEventProcessed,
		AgentChannelEventIgnored, AgentChannelEventMalformed, AgentChannelEventFailed, AgentChannelEventAcceptError:
		return value
	default:
		return "other"
	}
}

func agentChannelKindLabel(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case AgentChannelKindText, AgentChannelKindCard:
		return strings.ToLower(strings.TrimSpace(kind))
	default:
		return "other"
	}
}

func agentChannelOutcomeLabel(outcome string) string {
	switch value := strings.ToLower(strings.TrimSpace(outcome)); value {
	case AgentChannelOutboundSent, AgentChannelOutboundRetry, AgentChannelOutboundFailed, AgentChannelOutboundCancelled:
		return value
	default:
		return "other"
	}
}
