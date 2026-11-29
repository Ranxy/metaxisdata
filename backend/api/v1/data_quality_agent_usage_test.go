package v1

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The usage report fills a day with no messages as an honest zero, splits the lead
// from the subagents, and takes today's totals from the last bucket.
func TestQualityAgentUsageFromDaysFillsGapsAndSplitsRoles(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 29, 18, 0, 0, 0, time.UTC)
	window := dataquality.AgentUsageWindow{
		Dates: []string{"2026-11-27", "2026-11-28", "2026-11-29"},
	}
	usage := qualityAgentUsageFromDays(window, "Asia/Shanghai", now, []*store.QualityAgentUsageDayRow{
		{Date: "2026-11-28", TotalTokens: 300, SubagentTokens: 200, Wakes: 2, ActiveSessions: 2},
		{Date: "2026-11-29", TotalTokens: 50, SubagentTokens: 40, Wakes: 1, ActiveSessions: 1},
	})
	require.Equal(t, int32(3), usage.GetDays())
	require.Equal(t, "Asia/Shanghai", usage.GetTimeZone())
	require.Equal(t, now, usage.GetObservedAt().AsTime())
	require.Len(t, usage.GetDaily(), 3)

	require.Equal(t, "2026-11-27", usage.GetDaily()[0].GetDate())
	require.Zero(t, usage.GetDaily()[0].GetTotalTokens(), "a day with no messages is a zero, not a gap")

	require.Equal(t, int64(300), usage.GetDaily()[1].GetTotalTokens())
	require.Equal(t, int64(100), usage.GetDaily()[1].GetLeadTokens())
	require.Equal(t, int64(200), usage.GetDaily()[1].GetSubagentTokens())
	require.Equal(t, int32(2), usage.GetDaily()[1].GetWakes())
	require.Equal(t, int32(2), usage.GetDaily()[1].GetActiveSessions())

	today := usage.GetToday()
	require.NotNil(t, today)
	require.Equal(t, int64(50), today.GetTotalTokens())
	require.Equal(t, int64(10), today.GetLeadTokens())
	require.Equal(t, int64(40), today.GetSubagentTokens())
	require.Equal(t, int32(1), today.GetWakes())
	require.Equal(t, int32(1), today.GetActiveSessions())
}

// Running is derived from the lease, a subagent carries its model-facing name, and the
// lead does not. The session name is the identity the Team page links to.
func TestConvertQualityAgentUsageSessionToV1(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 29, 18, 0, 0, 0, time.UTC)
	live := now.Add(time.Minute)
	heartbeat := now.Add(-30 * time.Second)
	lead := convertQualityAgentUsageSessionToV1("ws", &store.QualityAgentUsageSessionRow{
		Session: &store.QualityAgentSessionMessage{
			ResourceID: "lead-1",
			// The lead conversation has no target; the session constraint forbids one.
			TargetGUID:       "",
			TargetType:       storepb.MetaType(0),
			Role:             storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD,
			State:            storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED,
			LeaseUntil:       &live,
			ActivityAt:       &heartbeat,
			AgentPrincipalID: 7,
		},
		TodayTokens: 120,
		TodayWakes:  3,
	}, now)
	require.Equal(t, "workspaces/ws/qualityAgentSessions/lead-1", lead.GetSession())
	require.Equal(t, int64(120), lead.GetTodayTokens())
	require.Equal(t, int32(3), lead.GetTodayWakes())
	require.True(t, lead.GetRunning())
	require.Equal(t, heartbeat, lead.GetLastActivityTime().AsTime())
	require.Empty(t, lead.GetSubagentName())
	require.NotNil(t, lead.GetTarget())

	subagent := convertQualityAgentUsageSessionToV1("ws", &store.QualityAgentUsageSessionRow{
		Session: &store.QualityAgentSessionMessage{
			ResourceID:   "sub-1",
			Role:         storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT,
			SubagentName: "orders",
			State:        storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED,
			BlockedCode:  "token-budget",
		},
	}, now)
	require.Equal(t, "orders", subagent.GetSubagentName())
	require.Equal(t, "token-budget", subagent.GetBlockedCode())
	require.False(t, subagent.GetRunning(), "a session without a lease is not running")
	require.Nil(t, subagent.GetLastActivityTime())
}
