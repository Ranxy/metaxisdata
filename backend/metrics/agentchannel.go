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
	// AgentChannelEventIdentityConflict counts a rejected event whose issuer,
	// provider or linked identity disagreed with the channel's frozen facts.
	AgentChannelEventIdentityConflict = "identity_conflict"
)

// Agent-channel outbound outcome and kind labels.
const (
	AgentChannelOutboundSent      = "sent"
	AgentChannelOutboundRetry     = "retry"
	AgentChannelOutboundFailed    = "failed"
	AgentChannelOutboundCancelled = "cancelled"

	AgentChannelKindText       = "text"
	AgentChannelKindCard       = "card"
	AgentChannelKindCardUpdate = "card_update"
	AgentChannelKindFile       = "file"
)

// Agent group-lane outcome labels.
const (
	AgentGroupMessageStored   = "stored"
	AgentGroupMessageRelevant = "relevant"
	AgentGroupMessageIgnored  = "ignored"
	AgentGroupMessageGuidance = "guidance"
	AgentGroupMessageRefused  = "refused"
	AgentGroupMessageSystem   = "system"
	AgentGroupMessageRejected = "rejected"
	AgentGroupMessageOther    = "other"

	AgentGroupBindingPending          = "pending"
	AgentGroupBindingActive           = "active"
	AgentGroupBindingApproved         = "approved"
	AgentGroupBindingSuspended        = "suspended"
	AgentGroupBindingRevoked          = "revoked"
	AgentGroupBindingRejectedExternal = "rejected_external"
	AgentGroupBindingExpired          = "expired"
	AgentGroupBindingOther            = "other"

	AgentCollabWakeStarted       = "started"
	AgentCollabWakeDrained       = "drained"
	AgentCollabWakeIdle          = "idle"
	AgentCollabWakeFailed        = "failed"
	AgentCollabWakeBudgetBlocked = "budget_blocked"
	AgentCollabWakeOther         = "other"

	// Action approval lifecycle events.
	AgentActionApprovalCreated   = "created"
	AgentActionApprovalExisting  = "existing"
	AgentActionApprovalApproved  = "approved"
	AgentActionApprovalDenied    = "denied"
	AgentActionApprovalExpired   = "expired"
	AgentActionApprovalCancelled = "cancelled"
	AgentActionApprovalExecuted  = "executed"
	AgentActionApprovalFailed    = "failed"
	AgentActionApprovalStale     = "stale"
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

// CountAgentGroupMessage records one inbound group message outcome. A nil
// Metrics records nothing.
func (m *Metrics) CountAgentGroupMessage(outcome string) {
	if m == nil {
		return
	}
	m.Agent.groupMessages.WithLabelValues(agentGroupMessageLabel(outcome)).Inc()
}

// CountAgentGroupBinding records one group binding lifecycle transition.
func (m *Metrics) CountAgentGroupBinding(action string) {
	if m == nil {
		return
	}
	m.Agent.groupBindings.WithLabelValues(agentGroupBindingLabel(action)).Inc()
}

// CountAgentCollabWake records one group-lane wake result.
func (m *Metrics) CountAgentCollabWake(result string) {
	if m == nil {
		return
	}
	m.Agent.collabWakes.WithLabelValues(agentCollabWakeLabel(result)).Inc()
}

// ObserveAgentCollabBatch records the rooms and unread messages one group-lane
// wake processed.
func (m *Metrics) ObserveAgentCollabBatch(rooms, messages int) {
	if m == nil {
		return
	}
	m.Agent.collabBatchRooms.Observe(float64(rooms))
	m.Agent.collabBatchMsgs.Observe(float64(messages))
}

// ObserveAgentRoomCursorLag records how many relevant messages a room was
// behind when the group lane looked at it.
func (m *Metrics) ObserveAgentRoomCursorLag(messages int) {
	if m == nil {
		return
	}
	m.Agent.roomCursorLag.Observe(float64(messages))
}

// SetAgentGroupUnreadMessages records the relevant unread group backlog the
// last reconcile pass observed.
func (m *Metrics) SetAgentGroupUnreadMessages(count int) {
	if m == nil {
		return
	}
	m.Agent.groupUnreadMsgs.Set(float64(count))
}

// CountAgentActionApproval records one action approval lifecycle event.
func (m *Metrics) CountAgentActionApproval(event string) {
	if m == nil {
		return
	}
	m.Agent.actionApprovals.WithLabelValues(agentActionApprovalLabel(event)).Inc()
}

// SetAgentActionApprovalsPending records the pending approval backlog observed
// by the approval runner.
func (m *Metrics) SetAgentActionApprovalsPending(count int) {
	if m == nil {
		return
	}
	m.Agent.actionApprovalsPending.Set(float64(count))
}

// SetAgentChannelConnections records how many long connections this process
// currently holds.
func (m *Metrics) SetAgentChannelConnections(count int) {
	if m == nil {
		return
	}
	m.Agent.channelConnections.Set(float64(count))
}

// SetAgentOutboundPending records the outbox backlog observed after a pass.
func (m *Metrics) SetAgentOutboundPending(count int) {
	if m == nil {
		return
	}
	m.Agent.outboxPending.Set(float64(count))
}

func agentGroupMessageLabel(outcome string) string {
	switch value := strings.ToLower(strings.TrimSpace(outcome)); value {
	case AgentGroupMessageStored, AgentGroupMessageRelevant, AgentGroupMessageIgnored,
		AgentGroupMessageGuidance, AgentGroupMessageRefused, AgentGroupMessageSystem,
		AgentGroupMessageRejected:
		return value
	default:
		return AgentGroupMessageOther
	}
}

func agentGroupBindingLabel(action string) string {
	switch value := strings.ToLower(strings.TrimSpace(action)); value {
	case AgentGroupBindingPending, AgentGroupBindingActive, AgentGroupBindingApproved,
		AgentGroupBindingSuspended, AgentGroupBindingRevoked,
		AgentGroupBindingRejectedExternal, AgentGroupBindingExpired:
		return value
	default:
		return AgentGroupBindingOther
	}
}

func agentCollabWakeLabel(result string) string {
	switch value := strings.ToLower(strings.TrimSpace(result)); value {
	case AgentCollabWakeStarted, AgentCollabWakeDrained, AgentCollabWakeIdle,
		AgentCollabWakeFailed, AgentCollabWakeBudgetBlocked:
		return value
	default:
		return AgentCollabWakeOther
	}
}

func agentActionApprovalLabel(event string) string {
	switch value := strings.ToLower(strings.TrimSpace(event)); value {
	case AgentActionApprovalCreated, AgentActionApprovalExisting, AgentActionApprovalApproved,
		AgentActionApprovalDenied, AgentActionApprovalExpired, AgentActionApprovalCancelled,
		AgentActionApprovalExecuted, AgentActionApprovalFailed, AgentActionApprovalStale:
		return value
	default:
		return "other"
	}
}

func agentChannelEventLabel(result string) string {
	switch value := strings.ToLower(strings.TrimSpace(result)); value {
	case AgentChannelEventReceived, AgentChannelEventDuplicate, AgentChannelEventProcessed,
		AgentChannelEventIgnored, AgentChannelEventMalformed, AgentChannelEventFailed,
		AgentChannelEventAcceptError, AgentChannelEventIdentityConflict:
		return value
	default:
		return "other"
	}
}

func agentChannelKindLabel(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case AgentChannelKindText, AgentChannelKindCard, AgentChannelKindCardUpdate, AgentChannelKindFile:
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
