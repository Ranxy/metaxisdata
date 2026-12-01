package qualityrunner

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The event message carries the identifiers and numbers a conclusion must cite, and no
// sample rows.
func TestExecutionEventContentCitesTheExecution(t *testing.T) {
	t.Parallel()

	failed := &ruleExecution{
		result: &store.QualityExecutionMessage{ID: 123, Number: 4339, TargetGUID: "target", Status: storepb.QualityStatus_QUALITY_STATUS_FAIL, FailedRows: 12},
		head:   &store.QualityRuleMessage{Title: "orders row count", Number: 42},
	}
	content := executionEventContent(failed)
	require.Contains(t, content, "#4339", "the event cites the run's number")
	require.Contains(t, content, "#42", "and the check's number")
	require.Contains(t, content, "orders row count")
	require.Contains(t, content, "12 failed rows")
	require.Contains(t, content, "[event]")

	errored := &ruleExecution{
		result: &store.QualityExecutionMessage{ID: 7, Number: 4340, Status: storepb.QualityStatus_QUALITY_STATUS_ERROR, ErrorCode: "NO_READ_ONLY_SOURCE"},
	}
	content = executionEventContent(errored)
	require.Contains(t, content, "#4340")
	require.Contains(t, content, "NO_READ_ONLY_SOURCE")
	require.Contains(t, content, "ERROR")
}

// A transient block still collects the event; an archived or needs-human session does not.
func TestSessionAcceptsAgentEvents(t *testing.T) {
	t.Parallel()

	require.True(t, sessionAcceptsAgentEvents(&store.QualityAgentSessionMessage{
		State: storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED,
	}))
	require.True(t, sessionAcceptsAgentEvents(&store.QualityAgentSessionMessage{
		State:       storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED,
		BlockedCode: "token-budget",
	}))
	require.False(t, sessionAcceptsAgentEvents(&store.QualityAgentSessionMessage{
		State:       storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED,
		BlockedCode: "needs-human",
	}))
	require.False(t, sessionAcceptsAgentEvents(&store.QualityAgentSessionMessage{
		State: storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ARCHIVED,
	}))
}
