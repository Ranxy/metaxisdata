package v1

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// "Running" is derived from the lease: a dead lease renders idle whatever phase the
// row still holds, and a live one renders the stored phase.
func TestConvertQualityAgentSessionActivityFollowsTheLease(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	require.Equal(t, v1pb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE,
		convertQualityAgentSessionActivity(nil, now).GetState())

	expired := now.Add(-time.Minute)
	require.Equal(t, v1pb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE,
		convertQualityAgentSessionActivity(&store.QualityAgentSessionMessage{
			LeaseUntil:    &expired,
			ActivityState: storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING,
		}, now).GetState())

	live := now.Add(time.Minute)
	heartbeat := now.Add(-time.Second)
	activity := convertQualityAgentSessionActivity(&store.QualityAgentSessionMessage{
		LeaseUntil:     &live,
		ActivityState:  storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_ACTING,
		ActivityDetail: "get_table_context",
		ActivityTurn:   2,
		ActivityAt:     &heartbeat,
	}, now)
	require.Equal(t, v1pb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_ACTING, activity.GetState())
	require.Equal(t, "get_table_context", activity.GetDetail())
	require.Equal(t, int32(2), activity.GetTurn())
	require.Equal(t, heartbeat, activity.GetHeartbeatTime().AsTime())

	// A claimed wake always writes a phase; an unspecified one is still running.
	require.Equal(t, v1pb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_STARTING,
		convertQualityAgentSessionActivity(&store.QualityAgentSessionMessage{
			LeaseUntil: &live,
			ActivityAt: &heartbeat,
		}, now).GetState())
}

// A slow model call keeps its heartbeat fresh; only a heartbeat older than the
// threshold turns a running session into unresponsive, and the last tool survives as
// context for the reader.
func TestConvertQualityAgentSessionActivityMarksAStaleHeartbeat(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	live := now.Add(5 * time.Minute)
	old := now.Add(-qualityAgentSessionStaleAfter - time.Second)
	activity := convertQualityAgentSessionActivity(&store.QualityAgentSessionMessage{
		LeaseUntil:     &live,
		ActivityState:  storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING,
		ActivityDetail: "list_issues",
		ActivityAt:     &old,
	}, now)
	require.Equal(t, v1pb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_STALE, activity.GetState())
	require.Equal(t, "list_issues", activity.GetDetail())

	// Exactly at the threshold is still fresh: the boundary belongs to the deadline.
	fresh := now.Add(-qualityAgentSessionStaleAfter)
	require.Equal(t, v1pb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING,
		convertQualityAgentSessionActivity(&store.QualityAgentSessionMessage{
			LeaseUntil:    &live,
			ActivityState: storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING,
			ActivityAt:    &fresh,
		}, now).GetState())

	// A leased row without any heartbeat is unresponsive, not idle.
	require.Equal(t, v1pb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_STALE,
		convertQualityAgentSessionActivity(&store.QualityAgentSessionMessage{
			LeaseUntil:    &live,
			ActivityState: storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_STARTING,
		}, now).GetState())
}

// Pending is the gap before the claim tick: due, enabled, unleased and runnable. A
// parked lead is blocked, not queued, and a runtime that is off cannot start anything.
func TestQualityAgentActivityPending(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	due := now.Add(-time.Second)
	future := now.Add(time.Minute)
	lease := now.Add(time.Minute)
	archived := now.Add(-time.Hour)
	enabled := storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED

	for _, tc := range []struct {
		name          string
		conversation  *store.QualityAgentSessionMessage
		runnerEnabled bool
		want          bool
	}{
		{name: "runtime off", conversation: &store.QualityAgentSessionMessage{State: enabled, NextWakeAt: &due}, runnerEnabled: false},
		{name: "no conversation", conversation: nil, runnerEnabled: true},
		{name: "archived", conversation: &store.QualityAgentSessionMessage{State: enabled, NextWakeAt: &due, ArchivedAt: &archived}, runnerEnabled: true},
		{name: "blocked", conversation: &store.QualityAgentSessionMessage{State: storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED, BlockedCode: "needs-human", NextWakeAt: &due}, runnerEnabled: true},
		{name: "retryable block due", conversation: &store.QualityAgentSessionMessage{State: storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED, BlockedCode: "token-budget", NextWakeAt: &due}, runnerEnabled: true, want: true},
		{name: "leased", conversation: &store.QualityAgentSessionMessage{State: enabled, NextWakeAt: &due, LeaseUntil: &lease}, runnerEnabled: true},
		{name: "not due", conversation: &store.QualityAgentSessionMessage{State: enabled, NextWakeAt: &future}, runnerEnabled: true},
		{name: "no schedule", conversation: &store.QualityAgentSessionMessage{State: enabled}, runnerEnabled: true},
		{name: "due and unleased", conversation: &store.QualityAgentSessionMessage{State: enabled, NextWakeAt: &due}, runnerEnabled: true, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, qualityAgentActivityPending(tc.conversation, now, tc.runnerEnabled))
		})
	}
}

// A retryably blocked session is claimed again without clearing the code first, so a
// queued or running retry still carries the old block. Report it only while parked.
func TestQualityAgentBlockedOnlyWhileParked(t *testing.T) {
	t.Parallel()

	blocked := &store.QualityAgentSessionMessage{
		BlockedCode:   "token-budget",
		BlockedReason: "the hourly token budget is spent",
	}
	code, reason := qualityAgentBlocked(blocked, false, false)
	require.Equal(t, "token-budget", code)
	require.Equal(t, "the hourly token budget is spent", reason)

	code, reason = qualityAgentBlocked(blocked, true, false)
	require.Empty(t, code, "a running retry is not parked")
	require.Empty(t, reason)
	code, reason = qualityAgentBlocked(blocked, false, true)
	require.Empty(t, code, "a queued retry is not parked")
	require.Empty(t, reason)
	code, reason = qualityAgentBlocked(nil, false, false)
	require.Empty(t, code)
	require.Empty(t, reason)
}

// The converter casts the stored enum directly, the same contract the session state
// already relies on. Pin the numbers by name so a renumber on either side fails, and
// keep STALE out of the stored vocabulary.
func TestQualityAgentActivityEnumValuesMatchTheStore(t *testing.T) {
	t.Parallel()

	for value, name := range storepb.QualityAgentActivityState_name {
		v1Value, ok := v1pb.QualityAgentActivityState_value[name]
		require.Truef(t, ok, "the v1 enum is missing %s", name)
		require.Equalf(t, value, v1Value, "%s must keep the same number in both enums", name)
	}
	require.NotContains(t, storepb.QualityAgentActivityState_name,
		"QUALITY_AGENT_ACTIVITY_STATE_STALE", "STALE is a derived API state, never stored")
}
