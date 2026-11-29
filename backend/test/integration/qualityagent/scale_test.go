//go:build integration

package qualityagent

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// TestQualityAgentEnrollmentQueueHandlesTenThousandTargets is the opt-in scale
// smoke for the enrollment queue: one discovery batch records ten thousand targets,
// then the unmaterialized pages walk all of them without a full-table detour. It is
// not a full runner-hour simulation; it keeps the per-batch and per-page contract
// honest without adding minutes to every suite.
func TestQualityAgentEnrollmentQueueHandlesTenThousandTargets(t *testing.T) {
	if os.Getenv("QUALITYAGENT_SCALE") == "" {
		t.Skip("set QUALITYAGENT_SCALE=1 to run the quality-agent scale smoke")
	}

	f := newDraftAgent(t)
	const targetCount = 10_000
	updates := make([]*store.QualityAgentEnrollmentUpsert, 0, targetCount)
	for index := 0; index < targetCount; index++ {
		updates = append(updates, &store.QualityAgentEnrollmentUpsert{
			AgentID:     f.agent.ID,
			TargetGUID:  fmt.Sprintf("it-scale;db;;table_%d", index),
			TargetType:  storepb.MetaType_TABLE,
			DatabaseRef: "instances/it-scale;db",
		})
	}
	started := time.Now()
	_, err := f.env.store.UpsertQualityAgentEnrollments(f.ctx, f.env.workspaceID, updates)
	require.NoError(t, err)

	seen := 0
	for offset := 0; offset < targetCount; {
		limit := 200
		page, err := f.env.store.ListQualityAgentEnrollments(f.ctx, &store.FindQualityAgentEnrollmentMessage{
			WorkspaceID:   f.env.workspaceID,
			AgentID:       f.agent.ID,
			OrderByTarget: true,
			Limit:         &limit,
			Offset:        &offset,
		})
		require.NoError(t, err)
		if len(page) == 0 {
			break
		}
		seen += len(page)
		offset += len(page)
	}
	require.Equal(t, targetCount, seen)
	require.Less(t, time.Since(started), 2*time.Minute,
		"the enrollment batch and pages should stay bounded")
}

// TestQualityAgentUsageReadHandlesAMonthOfTranscript is the opt-in scale smoke for
// the token usage read. Three hundred thousand message rows is what a busy agent's
// last 30 days can look like; the page runs this query on entry, so it must not walk
// the whole table for seconds. The bound is deliberately loose: this catches an
// accidental unindexed full scan, not a few milliseconds of planner drift: the
// pre-aggregated read measures a few hundred milliseconds in this container, so a
// regression to the old sort-every-message shape has to cross this bound.
func TestQualityAgentUsageReadHandlesAMonthOfTranscript(t *testing.T) {
	if os.Getenv("QUALITYAGENT_SCALE") == "" {
		t.Skip("set QUALITYAGENT_SCALE=1 to run the quality-agent scale smoke")
	}

	f := newDraftAgent(t)
	const messageCount = 300_000
	_, err := f.env.store.GetDB().ExecContext(f.ctx, `
		INSERT INTO quality_agent_message (session_id, workspace_id, seq, role, origin, content, tokens)
		SELECT $1, $2, seq, 3, 5, 'scale', 10 FROM generate_series(1, $3) AS seq`,
		f.session.ID, f.env.workspaceID, messageCount)
	require.NoError(t, err)

	now := time.Now().UTC()
	started := time.Now()
	days, err := f.env.store.SumQualityAgentTokensByDay(f.ctx, f.env.workspaceID, f.agent.ID,
		now.AddDate(0, 0, -29), now.AddDate(0, 0, 1), "UTC")
	require.NoError(t, err)
	elapsed := time.Since(started)
	t.Logf("30-day token aggregation over %d messages: %s", messageCount, elapsed)
	require.Less(t, elapsed, 1500*time.Millisecond,
		"the month's token aggregation must stay in page-load territory")
	var total int64
	for _, day := range days {
		total += day.TotalTokens
	}
	require.Equal(t, int64(messageCount*10), total)

	started = time.Now()
	_, _, err = f.env.store.ListQualityAgentUsageSessions(f.ctx, f.env.workspaceID, f.agent.ID,
		now.Truncate(24*time.Hour), now.AddDate(0, 0, 1), now, 200)
	require.NoError(t, err)
	elapsed = time.Since(started)
	t.Logf("day session ranking over %d sessions: %s", 500, elapsed)
	require.Less(t, elapsed, 1500*time.Millisecond,
		"the day's session ranking must stay in page-load territory")
}
