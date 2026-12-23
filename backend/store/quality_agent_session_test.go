package store

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// The wake claim is the one predicate that decides "running": it must only take an
// archived-free session whose wake is due and whose lease is free, and it must not
// claim two workers for the same row.
func TestClaimDueQualityAgentSessionsQueryPinsTheWakePredicate(t *testing.T) {
	t.Parallel()

	for _, fragment := range []string{
		"archived_at IS NULL",
		"next_wake_at IS NOT NULL",
		"next_wake_at <= $1",
		"lease_until IS NULL OR lease_until <= $1",
		"blocked_code = ANY($6)",
		"FOR UPDATE SKIP LOCKED",
	} {
		require.Contains(t, claimDueQualityAgentSessionsQuery, fragment)
	}
	requirePlaceholdersMatchArgs(t, claimDueQualityAgentSessionsQuery, []any{
		time.Now(), time.Now(), int16(1), 2, int16(3), []string{"token-budget"}, int16(2),
	})
}

// A context sample is observability, not a lifecycle mutation: it must not bump the
// revision a human CAS compares, must not reorder the list through updated_at, and
// must never write an archived session.
func TestUpdateQualityAgentSessionContextUsageKeepsStateUntouched(t *testing.T) {
	t.Parallel()

	require.Contains(t, updateQualityAgentSessionContextUsageQuery, "context_usage = $2")
	require.Contains(t, updateQualityAgentSessionContextUsageQuery, "archived_at IS NULL")
	require.NotContains(t, updateQualityAgentSessionContextUsageQuery, "revision")
	require.NotContains(t, updateQualityAgentSessionContextUsageQuery, "updated_at")
	requirePlaceholdersMatchArgs(t, updateQualityAgentSessionContextUsageQuery, []any{"res", []byte(`{}`)})
}

// The activity snapshot is observability: it must not bump the revision a human CAS
// compares or reorder the list through updated_at, and it must carry the exact lease
// the wake claimed so an orphaned wake cannot repaint a re-claimed session.
func TestSetQualityAgentSessionActivityKeepsStateUntouched(t *testing.T) {
	t.Parallel()

	require.Contains(t, setQualityAgentSessionActivityQuery, "activity_state = $2")
	require.Contains(t, setQualityAgentSessionActivityQuery, "archived_at IS NULL")
	require.Contains(t, setQualityAgentSessionActivityQuery, "lease_until = $6")
	require.NotContains(t, setQualityAgentSessionActivityQuery, "revision")
	require.NotContains(t, setQualityAgentSessionActivityQuery, "updated_at")
	requirePlaceholdersMatchArgs(t, setQualityAgentSessionActivityQuery,
		[]any{"res", int16(3), "get_table_context", int32(2), time.Unix(1000, 0).UTC(), time.Unix(2000, 0).UTC()})
}

// The heartbeat is monotonic so a tick that raced the release cannot move the clock
// backwards, and it is scoped to the owned lease like the phase write.
func TestHeartbeatQualityAgentSessionActivityIsMonotonic(t *testing.T) {
	t.Parallel()

	require.Contains(t, heartbeatQualityAgentSessionActivityQuery, "activity_at = $2")
	require.Contains(t, heartbeatQualityAgentSessionActivityQuery, "lease_until = $3")
	require.Contains(t, heartbeatQualityAgentSessionActivityQuery, "activity_at IS NULL OR activity_at < $2")
	require.NotContains(t, heartbeatQualityAgentSessionActivityQuery, "revision")
	require.NotContains(t, heartbeatQualityAgentSessionActivityQuery, "updated_at")
	requirePlaceholdersMatchArgs(t, heartbeatQualityAgentSessionActivityQuery,
		[]any{"res", time.Unix(1000, 0).UTC(), time.Unix(2000, 0).UTC()})
}

// The background digest counts target sessions only and uses the literal role so the
// partial index on the leased target set applies.
func TestCountRunningQualityAgentSubagentsQueryIsScopedToTargets(t *testing.T) {
	t.Parallel()

	require.Contains(t, countRunningQualityAgentSubagentsQuery, "agent_id = $1")
	require.Contains(t, countRunningQualityAgentSubagentsQuery, "role = 2")
	require.Contains(t, countRunningQualityAgentSubagentsQuery, "lease_until > $2")
	require.Contains(t, countRunningQualityAgentSubagentsQuery, "archived_at IS NULL")
	requirePlaceholdersMatchArgs(t, countRunningQualityAgentSubagentsQuery,
		[]any{int64(1), time.Unix(1000, 0).UTC()})
}

// STALE is a derived display state, never a stored one; and an activity write must
// name the lease it owns, because a zero lease cannot guard the row.
func TestSetQualityAgentSessionActivityRejectsAnUnstoredPhaseOrMissingLease(t *testing.T) {
	t.Parallel()

	stores := &Store{}
	_, err := stores.SetQualityAgentSessionActivity(context.Background(), "res",
		storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_UNSPECIFIED, "", 0,
		time.Now(), time.Now())
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))

	_, err = stores.SetQualityAgentSessionActivity(context.Background(), "res",
		storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING, "", 1,
		time.Now(), time.Time{})
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
}

// Only transient budgets may wake a blocked session on their own; a person-action
// blocker must stay parked until someone resumes it.
func TestRetryableSessionBlockedCodes(t *testing.T) {
	t.Parallel()

	codes := retryableSessionBlockedCodes()
	require.ElementsMatch(t, []string{"token-budget", "wake-budget", "internal-error", "concurrency-limit"}, codes)
	// A person-action blocker and an escalated restart must stay parked.
	require.NotContains(t, codes, "needs-human")
	require.NotContains(t, codes, "restart-limit")
	require.True(t, QualityAgentSessionBlockedCodeRetryable("token-budget"))
	require.True(t, QualityAgentSessionBlockedCodeRetryable("concurrency-limit"))
	require.False(t, QualityAgentSessionBlockedCodeRetryable("needs-human"))
}

func TestCreateQualityAgentSessionRejectsIncompleteInput(t *testing.T) {
	t.Parallel()

	stores := &Store{}
	for _, input := range []*CreateQualityAgentSessionInput{
		nil,
		{WorkspaceID: "ws"},
		{AgentID: 1},
		// A target work thread needs a target: the kind defaults to one, so a
		// workspace and agent alone do not identify a session.
		{WorkspaceID: "ws", AgentID: 1},
		// A collab session is agent-wide and carries no target.
		{WorkspaceID: "ws", AgentID: 1, Role: storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB, TargetGUID: "target"},
	} {
		_, err := stores.CreateQualityAgentSession(context.Background(), input)
		require.Error(t, err)
		require.Equal(t, common.Invalid, common.ErrorCode(err))
	}
}

func TestAppendQualityAgentTranscriptMessageRejectsMissingSession(t *testing.T) {
	t.Parallel()

	stores := &Store{}
	_, err := stores.AppendQualityAgentTranscriptMessage(context.Background(), nil)
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))

	_, err = stores.AppendQualityAgentTranscriptMessage(context.Background(), &QualityAgentTranscriptMessage{WorkspaceID: "ws"})
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
}

func TestUpdateQualityAgentSessionProgressRejectsNilResult(t *testing.T) {
	t.Parallel()

	stores := &Store{}
	_, err := stores.UpdateQualityAgentSessionProgress(context.Background(), "session", nil)
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
}

// fakeScanner fills the scan destinations from a positional value slice so the
// JSONB and enum decoding can be exercised without PostgreSQL.
type fakeScanner struct {
	values []any
}

func (f *fakeScanner) Scan(dest ...any) error {
	if len(dest) != len(f.values) {
		return fmt.Errorf("fakeScanner: %d destinations but %d values", len(dest), len(f.values))
	}
	for i, target := range dest {
		destination := reflect.ValueOf(target)
		if destination.Kind() != reflect.Pointer {
			return fmt.Errorf("fakeScanner: destination %T is not a pointer", target)
		}
		value := reflect.ValueOf(f.values[i])
		if !value.IsValid() {
			continue
		}
		if !value.Type().AssignableTo(destination.Elem().Type()) {
			return fmt.Errorf("fakeScanner: value %d has type %s, destination wants %s",
				i, value.Type(), destination.Elem().Type())
		}
		destination.Elem().Set(value)
	}
	return nil
}

func sessionScanValues(engineState, contextUsage []byte) []any {
	return []any{
		int64(7), "res", "ws", "target-guid", int16(1), "instances/i/databases/d", int64(3),
		int32(42), int16(1), "", "", int32(4), int32(9), "summary text", int64(11),
		int64(12), engineState, (*time.Time)(nil), (*time.Time)(nil), int32(0),
		time.Unix(1000, 0).UTC(), time.Unix(2000, 0).UTC(), (*time.Time)(nil),
		int16(1), int16(2), sql.NullInt64{}, "", sql.NullTime{}, contextUsage, (*time.Time)(nil),
		int16(storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE), "", int32(0), (*time.Time)(nil),
		int64(17),
	}
}

func TestScanQualityAgentSessionDecodesStateAndEngineState(t *testing.T) {
	t.Parallel()

	message, err := scanQualityAgentSession(&fakeScanner{values: sessionScanValues(
		[]byte(`{"done":["gap-a"],"blockedRounds":2,"blockedCode":"needs-data"}`),
		[]byte(`{"usedTokens":1200,"contextWindow":64000,"compactionTriggerTokens":48000,"model":"m","wake":3,"turn":1,"estimated":true}`),
	)})
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED, message.State)
	require.Equal(t, storepb.MetaType(1), message.TargetType)
	require.Equal(t, int32(42), message.AgentPrincipalID)
	require.ElementsMatch(t, []string{"gap-a"}, message.EngineState.GetDone())
	require.Equal(t, int32(2), message.EngineState.GetBlockedRounds())
	require.Equal(t, "needs-data", message.EngineState.GetBlockedCode())
	require.Equal(t, int64(17), message.ConversationID)
	require.Nil(t, message.NextWakeAt)
	require.Equal(t, int32(1200), message.ContextUsage.GetUsedTokens())
	require.Equal(t, int32(64000), message.ContextUsage.GetContextWindow())
	require.Equal(t, int32(48000), message.ContextUsage.GetCompactionTriggerTokens())
	require.Equal(t, "m", message.ContextUsage.GetModel())
	require.Equal(t, int32(3), message.ContextUsage.GetWake())
	require.Equal(t, int32(1), message.ContextUsage.GetTurn())
	require.True(t, message.ContextUsage.GetEstimated())
}

func TestScanQualityAgentSessionAcceptsEmptyContextUsage(t *testing.T) {
	t.Parallel()

	message, err := scanQualityAgentSession(&fakeScanner{values: sessionScanValues([]byte("{}"), []byte("{}"))})
	require.NoError(t, err)
	require.Nil(t, message.ContextUsage)
}

// COLLAB is the group lane's session: it is neither a LEAD nor a target SUBAGENT,
// so Kind must carry the third value instead of collapsing to SUBAGENT.
func TestScanQualityAgentSessionMapsCollabRoleToKindThree(t *testing.T) {
	t.Parallel()

	values := sessionScanValues([]byte("{}"), []byte("{}"))
	values[24] = int16(storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB)
	values[len(values)-1] = int64(5)
	message, err := scanQualityAgentSession(&fakeScanner{values: values})
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB, message.Role)
	require.Equal(t, int16(3), message.Kind)
	require.Equal(t, int64(5), message.ConversationID)
}

func TestScanQualityAgentSessionReadIncludesLastActivity(t *testing.T) {
	t.Parallel()

	lastActivity := time.Unix(3000, 0).UTC()
	values := append(sessionScanValues([]byte("{}"), []byte("{}")), &lastActivity)
	message, err := scanQualityAgentSessionRead(&fakeScanner{values: values})
	require.NoError(t, err)
	require.NotNil(t, message.LastActivityAt)
	require.Equal(t, lastActivity, *message.LastActivityAt)
	require.Empty(t, message.EngineState.GetDone())
}

func messageScanValues(toolCalls []byte) []any {
	return []any{
		int64(9), int64(7), "ws", int64(15), int32(2), int32(1),
		int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL),
		"the answer", "the reasoning", toolCalls, "call-1", "get_target_summary", "", int32(120),
		"", false, "wake:2:turn:1", sql.NullInt64{}, "", int16(1), int16(1), "",
		sql.NullInt64{}, "", sql.NullInt32{},
		time.Unix(4000, 0).UTC(),
	}
}

func TestScanQualityAgentTranscriptDecodesToolCalls(t *testing.T) {
	t.Parallel()

	message, err := scanQualityAgentTranscript(&fakeScanner{values: messageScanValues([]byte(`{"toolCalls":[{"id":"call-1","name":"get_target_summary","arguments":"{}"}]}`))})
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT, message.Role)
	require.Equal(t, storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL, message.Origin)
	require.Len(t, message.ToolCalls.GetToolCalls(), 1)
	require.Equal(t, "get_target_summary", message.ToolCalls.GetToolCalls()[0].GetName())
	require.Equal(t, "the reasoning", message.Reasoning)
	require.Equal(t, int32(120), message.Tokens)
}

// An absent tool-call payload leaves an empty list rather than a nil pointer a
// caller would have to guard: the JSONB column has a default, and a row written
// by an older build still reads.
func TestScanQualityAgentTranscriptAcceptsEmptyJSONB(t *testing.T) {
	t.Parallel()

	for _, raw := range [][]byte{nil, []byte(`{}`)} {
		message, err := scanQualityAgentTranscript(&fakeScanner{values: messageScanValues(raw)})
		require.NoError(t, err)
		require.NotNil(t, message.ToolCalls)
		require.Empty(t, message.ToolCalls.GetToolCalls())
	}
}

// The transcript row keeps the product principal who spoke an owner-lane
// ASK/CHANNEL row; rows without one scan as nil.
func TestScanQualityAgentTranscriptReadsTheSpeakerPrincipal(t *testing.T) {
	t.Parallel()

	values := messageScanValues(nil)
	values[25] = sql.NullInt32{Int32: 7, Valid: true}
	message, err := scanQualityAgentTranscript(&fakeScanner{values: values})
	require.NoError(t, err)
	require.NotNil(t, message.SenderPrincipalID)
	require.Equal(t, int32(7), *message.SenderPrincipalID)
}

// A message to the lead coalesces by a minute so parallel subagent reports land in
// one wake; a message to a target session wakes it at once. The lead is the only
// conversation where a per-message wake would become a per-message owner update.
func TestQualityAgentDeliveryCoalescesLeadWakes(t *testing.T) {
	t.Parallel()

	now := time.Unix(20_000, 0).UTC()
	require.Equal(t, now.Add(leadWakeCoalesceDelay), qualityAgentDeliveryWakeAt(
		storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD, now))
	require.Equal(t, now, qualityAgentDeliveryWakeAt(
		storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT, now))
}

// The release path asks whether a real input arrived during the wake. The runtime's
// own deferred-publication notice is not new work: counting it would wake the lead
// immediately, consume the notice before the window opens, and drop the withheld
// conclusion.
func TestMaxQualityAgentInputSeqExcludesTheDeferredOwnerUpdateNotice(t *testing.T) {
	t.Parallel()

	require.Contains(t, maxQualityAgentInputSeqAfterQuery, "idempotency_key NOT LIKE $9")
	requirePlaceholdersMatchArgs(t, maxQualityAgentInputSeqAfterQuery,
		[]any{int64(1), int64(2), int16(2), int16(2), int16(3), int16(7), int16(8), int16(9),
			QualityAgentDeferredOwnerUpdateKeyPrefix + "%"})
}

// The coalesced instant is what the delivery writes; the query must keep an earlier
// due time so a wake the runner already scheduled is not delayed.
func TestDeliverQualityAgentMessageQueryPinsTheCoalescedWake(t *testing.T) {
	t.Parallel()

	for _, fragment := range []string{
		"next_wake_at = LEAST(COALESCE(next_wake_at, $2), $2)",
		"archived_at IS NULL",
	} {
		require.Contains(t, deliverQualityAgentMessageQuery, fragment)
	}
	requirePlaceholdersMatchArgs(t, deliverQualityAgentMessageQuery, []any{int64(1), time.Now()})
}

// The quiet window reads the newest model-authored owner chat row: the owner's own
// message, a withdrawal notice, a published report and a runner note must not reset it,
// and the audience index (session_id, audience, seq) is the read's dependency.
func TestLatestQualityAgentOwnerChatMessageQueryPinsTheChatRows(t *testing.T) {
	t.Parallel()

	for _, fragment := range []string{
		"role = $2",
		"audience = $3",
		"origin = $4",
		"intent IN ($5, $6, $7)",
		"ORDER BY seq DESC LIMIT 1",
	} {
		require.Contains(t, latestQualityAgentOwnerChatMessageQuery, fragment)
	}
	requirePlaceholdersMatchArgs(t, latestQualityAgentOwnerChatMessageQuery,
		[]any{int64(1), int16(2), int16(1), int16(5), int16(1), int16(3), int16(4)})
}

// The retryable-block clear runs before the lease release, so it must not touch the
// lease or the next wake: a state write there would leave the release with no row to
// update and the failed wake's retry (or the next idle look) would never be scheduled.
func TestClearRetryableBlockQueryKeepsTheLease(t *testing.T) {
	t.Parallel()

	require.Contains(t, clearQualityAgentSessionRetryableBlockQuery, "blocked_code = ''")
	setClause, _, found := strings.Cut(clearQualityAgentSessionRetryableBlockQuery, "RETURNING")
	require.True(t, found)
	require.NotContains(t, setClause, "lease_until")
	require.NotContains(t, setClause, "next_wake_at")
	requirePlaceholdersMatchArgs(t, clearQualityAgentSessionRetryableBlockQuery,
		[]any{"session-1", int16(1), int32(2), int16(3)})
}
