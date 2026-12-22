package qualitysessionrunner

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentrunner"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// fakeStore is the in-memory slice of the store the runner tests need.
type fakeStore struct {
	agent            *store.QualityAgentMessage
	claimed          []*store.QualityAgentSessionMessage
	tokensSpent      int64
	sessionWakes     int64
	unreadGroupWork  bool
	lastUnreadGuests bool
	leadDue          bool
	manualResumed    int
	pendingInputSeq  int64
	progress         []*store.QualityAgentSessionWakeResult
	states           []storepb.QualityAgentSessionState
	blockedCodes     []string
	nextWakes        []*time.Time
	releasedWakes    []*time.Time
	// leaseCleared models the store's state write, which nulls the lease; a release
	// afterwards matches no row.
	leaseCleared         bool
	claimedLimit         int
	databases            []string
	caseAction           *time.Time
	enrollment           *store.QualityAgentEnrollmentMessage
	parkedEnrollment     string
	enrollmentNextReview time.Time
	blockedSessions      []*store.QualityAgentSessionMessage
	mu                   sync.Mutex
	activities           []storepb.QualityAgentActivityState
	heartbeats           int
	heartbeatCh          chan struct{}
	heartbeatFalse       bool
	heartbeatStop        chan struct{}
}

func (f *fakeStore) SetQualityAgentSessionActivity(_ context.Context, _ string, state storepb.QualityAgentActivityState, _ string, _ int32, _, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.activities = append(f.activities, state)
	return true, nil
}

func (f *fakeStore) HeartbeatQualityAgentSessionActivity(context.Context, string, time.Time, time.Time) (bool, error) {
	f.mu.Lock()
	f.heartbeats++
	notify := f.heartbeatCh
	stop := f.heartbeatStop
	f.mu.Unlock()
	if notify != nil {
		select {
		case notify <- struct{}{}:
		default:
		}
	}
	if f.heartbeatFalse && stop != nil {
		select {
		case stop <- struct{}{}:
		default:
		}
		return false, nil
	}
	return true, nil
}

func (f *fakeStore) heartbeatCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.heartbeats
}

func (f *fakeStore) activityStates() []storepb.QualityAgentActivityState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]storepb.QualityAgentActivityState{}, f.activities...)
}

func (f *fakeStore) ListQualityAgentSessionsByBlockedCode(context.Context, string, int) ([]*store.QualityAgentSessionMessage, error) {
	return f.blockedSessions, nil
}

func (*fakeStore) ResetStaleQualityAgentSessionLeases(context.Context, time.Time, int32) (int64, error) {
	return 0, nil
}

func (f *fakeStore) ClaimDueQualityAgentSessions(_ context.Context, _ time.Time, _ time.Duration, limit int) ([]*store.QualityAgentSessionMessage, error) {
	f.claimedLimit = limit
	return f.claimed, nil
}

func (f *fakeStore) GetQualityAgentByID(context.Context, int64) (*store.QualityAgentMessage, error) {
	return f.agent, nil
}

func (f *fakeStore) UpdateQualityAgentSessionProgress(_ context.Context, _ string, result *store.QualityAgentSessionWakeResult) (*store.QualityAgentSessionMessage, error) {
	f.progress = append(f.progress, result)
	return &store.QualityAgentSessionMessage{ResourceID: "session-1", Revision: 5}, nil
}

func (*fakeStore) RecordQualityAgentReview(context.Context, string, time.Time, time.Time) (bool, error) {
	return true, nil
}

func (f *fakeStore) UpdateQualityAgentSessionState(_ context.Context, _ string, _ int32, state storepb.QualityAgentSessionState, code, _ string, nextWake *time.Time) (*store.QualityAgentSessionMessage, bool, error) {
	f.states = append(f.states, state)
	f.blockedCodes = append(f.blockedCodes, code)
	f.nextWakes = append(f.nextWakes, nextWake)
	// A state write clears the lease in the SQL; model that so a release afterwards is
	// the no-op it would be in the store.
	f.leaseCleared = true
	return &store.QualityAgentSessionMessage{ResourceID: "session-1"}, true, nil
}

// ClearQualityAgentSessionRetryableBlock returns a blocked session to ENABLED without
// touching its lease, which is what lets the following release schedule the next wake.
func (f *fakeStore) ClearQualityAgentSessionRetryableBlock(_ context.Context, _ string, _ int32) (*store.QualityAgentSessionMessage, bool, error) {
	f.states = append(f.states, storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED)
	return &store.QualityAgentSessionMessage{ResourceID: "session-1"}, true, nil
}

func (f *fakeStore) ReleaseQualityAgentSessionLease(_ context.Context, _ string, nextWake *time.Time) (bool, error) {
	if f.leaseCleared {
		return false, nil
	}
	f.releasedWakes = append(f.releasedWakes, nextWake)
	return true, nil
}

func (f *fakeStore) SumQualityAgentWorkspaceTokensSince(context.Context, string, time.Time) (int64, error) {
	return f.tokensSpent, nil
}

func (f *fakeStore) CountQualityAgentSessionWakesSinceForSession(context.Context, int64, time.Time) (int64, error) {
	return f.sessionWakes, nil
}

func (f *fakeStore) HasQualityAgentUnreadGroupWork(_ context.Context, _ int64, includeGuests bool) (bool, error) {
	f.lastUnreadGuests = includeGuests
	return f.unreadGroupWork, nil
}

func (f *fakeStore) HasDueQualityAgentLeadSession(context.Context, int64, time.Time) (bool, error) {
	return f.leadDue, nil
}

func (f *fakeStore) ListQualityAgentDatabases(context.Context, int64) ([]string, error) {
	return f.databases, nil
}

// caseAction is the earliest next look among the agent's open cases.
func (f *fakeStore) EarliestOpenQualityAgentCaseActionAt(context.Context, int64) (*time.Time, error) {
	return f.caseAction, nil
}

func (*fakeStore) DeferQualityAgentCases(context.Context, int64, time.Time, time.Time) (int64, error) {
	return 0, nil
}

func (f *fakeStore) ClearQualityAgentSessionManualResume(context.Context, string) error {
	f.manualResumed++
	return nil
}

func (f *fakeStore) MaxQualityAgentInputSeqAfter(_ context.Context, _ int64, afterSeq int64) (int64, error) {
	if f.pendingInputSeq > afterSeq {
		return f.pendingInputSeq, nil
	}
	return 0, nil
}

func (f *fakeStore) GetQualityAgentEnrollmentByTarget(context.Context, string, int64, string) (*store.QualityAgentEnrollmentMessage, error) {
	return f.enrollment, nil
}

func (f *fakeStore) UpdateQualityAgentEnrollmentAfterTriage(_ context.Context, resourceID string, nextReviewAt time.Time) (*store.QualityAgentEnrollmentMessage, bool, error) {
	f.parkedEnrollment = resourceID
	f.enrollmentNextReview = nextReviewAt
	if f.enrollment == nil {
		return nil, false, nil
	}
	return f.enrollment, true, nil
}

// fakeEngine reports one fixed outcome.
type fakeEngine struct {
	outcome     agentrunner.Outcome
	err         error
	called      int
	skipModel   bool
	reviewed    int
	reviewWake  *time.Time
	wakeStarted chan struct{}
	wakeGate    chan struct{}
	// options is the last wake's options, so a test can assert what the runner
	// resolved from the workspace settings.
	options agentrunner.Options
	// onWake lets a test observe the wake as it runs, for example to make the
	// workspace spend cross the limit between the pre-check and a model turn.
	onWake func(context.Context, agentrunner.Options)
}

func (f *fakeEngine) Wake(ctx context.Context, _ *store.QualityAgentSessionMessage, options agentrunner.Options) (agentrunner.Outcome, error) {
	f.called++
	f.options = options
	if f.onWake != nil {
		f.onWake(ctx, options)
	}
	if f.wakeStarted != nil {
		close(f.wakeStarted)
	}
	if f.wakeGate != nil {
		<-f.wakeGate
	}
	return f.outcome, f.err
}

func (f *fakeEngine) NeedsModel(context.Context, *store.QualityAgentSessionMessage) (bool, error) {
	return !f.skipModel, nil
}

func (f *fakeEngine) Review(context.Context, *store.QualityAgentSessionMessage) agentrunner.Outcome {
	f.reviewed++
	return agentrunner.Outcome{NextWakeAt: f.reviewWake}
}

func testSession() *store.QualityAgentSessionMessage {
	// A claimed session always carries the lease the claim returned; the runner's
	// activity writes and heartbeat use it as their ownership token.
	lease := time.Unix(20_000, 0).UTC()
	return &store.QualityAgentSessionMessage{
		ID:          1,
		ResourceID:  "session-1",
		WorkspaceID: "ws",
		TargetGUID:  "target-1",
		DatabaseRef: "instances/i1/databases/d1",
		AgentID:     3,
		Kind:        1,
		Revision:    4,
		State:       storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED,
		LeaseUntil:  &lease,
	}
}

func testSettings() dataquality.Settings {
	return dataquality.Settings{AgentRunnerEnabled: true}
}

func testRunner(stores *fakeStore, engine Waker) *Runner {
	runner := &Runner{
		store:        stores,
		engine:       engine,
		loadSettings: func(context.Context) (dataquality.Settings, error) { return testSettings(), nil },
		now:          func() time.Time { return time.Unix(10_000, 0).UTC() },
		tick:         time.Second,
	}
	stores.agent = &store.QualityAgentMessage{
		ID:    3,
		State: store.QualityAgentStateActive,
	}
	stores.databases = []string{"instances/i1/databases/d1"}
	return runner
}

// A finished triage parks the queue row until its review, so the target does not wake
// and re-triage every idle interval.
func TestHostParksTheEnrollmentAfterTriage(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{enrollment: &store.QualityAgentEnrollmentMessage{ResourceID: "enr-1"}}
	engine := &fakeEngine{outcome: agentrunner.Outcome{TriageComplete: true}}
	runner := testRunner(stores, engine)
	session := testSession()
	session.Mode = storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_TRIAGE

	runner.host(context.Background(), session, dataquality.Settings{})

	require.Equal(t, "enr-1", stores.parkedEnrollment)
	require.WithinDuration(t,
		time.Unix(10_000, 0).Add(dataquality.DefaultAgentRunnerDormantReviewDays*24*time.Hour),
		stores.enrollmentNextReview, time.Second)
}

// Before spending a wake the runner checks that the session may still run: the agent
// must be active, the database still in scope, and the workspace monthly token limit
// unspent. A refusal parks the session with its stable code and consumes no wake.
func TestHostParksASessionItMayNotRun(t *testing.T) {
	t.Parallel()

	nextHour := time.Unix(10_000, 0).UTC().Truncate(time.Hour).Add(time.Hour)
	for _, tc := range []struct {
		name     string
		prepare  func(*fakeStore)
		wantCode string
		wantWake *time.Time
	}{
		{
			name:     "the agent is not active",
			prepare:  func(f *fakeStore) { f.agent.State = store.QualityAgentStatePaused },
			wantCode: "agent-disabled",
		},
		{
			name:     "the database left the agent's scope",
			prepare:  func(f *fakeStore) { f.databases = []string{"instances/other/databases/d9"} },
			wantCode: "out-of-scope",
		},
		{
			name:     "the workspace monthly token limit is spent",
			prepare:  func(f *fakeStore) { f.tokensSpent = dataquality.DefaultAgentMonthlyTokenLimit + 1 },
			wantCode: "token-budget",
			wantWake: &nextHour,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stores := &fakeStore{}
			engine := &fakeEngine{}
			runner := testRunner(stores, engine)
			tc.prepare(stores)

			runner.host(context.Background(), testSession(), dataquality.Settings{})

			require.Zero(t, engine.called)
			require.Equal(t, []storepb.QualityAgentSessionState{storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED}, stores.states)
			require.Equal(t, []string{tc.wantCode}, stores.blockedCodes)
			if tc.wantWake != nil {
				require.WithinDuration(t, *tc.wantWake, *stores.nextWakes[0], time.Second)
				return
			}
			require.Nil(t, stores.nextWakes[0])
		})
	}
}

// A finished wake records its progress and releases the lease on the idle cadence,
// unless an event that arrived while the wake ran makes the session due again
// immediately.
func TestHostSchedulesTheNextWake(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	for _, tc := range []struct {
		name       string
		pendingSeq int64
		wantWake   time.Time
	}{
		{
			name:     "nothing new wakes on the idle cadence",
			wantWake: now.Add(dataquality.DefaultAgentRunnerIdleWakeSeconds * time.Second),
		},
		{
			name:       "an event that arrived during the wake makes it due now",
			pendingSeq: 9,
			wantWake:   now,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stores := &fakeStore{pendingInputSeq: tc.pendingSeq}
			engine := &fakeEngine{outcome: agentrunner.Outcome{ProcessedSeq: 4, EngineState: &storepb.QualityAgentSessionEngineState{}}}
			runner := testRunner(stores, engine)

			runner.host(context.Background(), testSession(), dataquality.Settings{})

			require.Equal(t, 1, engine.called)
			require.Len(t, stores.progress, 1)
			require.Equal(t, int32(1), stores.progress[0].WakeCountIncrement)
			require.Empty(t, stores.states)
			require.Len(t, stores.releasedWakes, 1)
			require.WithinDuration(t, tc.wantWake, *stores.releasedWakes[0], time.Second)
		})
	}
}

// A wake must be bounded inside the claim lease: a deadline past the lease would let a
// second claim run the same session while the first wake is still writing its transcript.
func TestWakeDeadlineFitsInsideTheClaimLease(t *testing.T) {
	t.Parallel()

	require.Less(t, wakeDeadline, claimLease)
}

// A failed wake is not new work: the request it could not answer is still pending, but
// the runner must not read that as newly arrived and wake the session again at once.
// It retries on the cadence the engine asked for, even with a case and pending input due.
func TestHostRetriesAFailedWakeOnItsOwnCadence(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	continuation := now.Add(30 * time.Second)
	// The pending input (9) sits below the wake instruction (10): the wake saw it and did
	// not answer it, which is exactly what must not re-wake the session.
	stores := &fakeStore{pendingInputSeq: 9, caseAction: ptrTime(now.Add(-time.Hour))}
	engine := &fakeEngine{outcome: agentrunner.Outcome{Failed: true, WakeSeq: 10, NextWakeAt: &continuation}}
	runner := testRunner(stores, engine)

	runner.host(context.Background(), testSession(), dataquality.Settings{})

	require.Equal(t, 1, engine.called)
	require.Empty(t, stores.states, "a failed wake is not parked")
	require.Len(t, stores.releasedWakes, 1)
	require.WithinDuration(t, continuation, *stores.releasedWakes[0], time.Second)
}

// Input that arrived while a failed wake was running is new work: it wakes the session
// immediately instead of waiting out the backoff the failure earned.
func TestHostWakesImmediatelyForInputThatArrivedDuringAFailedWake(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	continuation := now.Add(30 * time.Second)
	stores := &fakeStore{pendingInputSeq: 12}
	engine := &fakeEngine{outcome: agentrunner.Outcome{Failed: true, WakeSeq: 10, NextWakeAt: &continuation}}
	runner := testRunner(stores, engine)

	runner.host(context.Background(), testSession(), dataquality.Settings{})

	require.Len(t, stores.releasedWakes, 1)
	require.WithinDuration(t, now, *stores.releasedWakes[0], time.Second)
}

// The retryable-block clear must not consume the lease: the release that follows is what
// schedules the failed wake's retry, and a state write would leave it with no lease.
func TestHostSchedulesTheRetryAfterClearingARetryableBlock(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	continuation := now.Add(30 * time.Second)
	stores := &fakeStore{}
	engine := &fakeEngine{outcome: agentrunner.Outcome{Failed: true, NextWakeAt: &continuation}}
	runner := testRunner(stores, engine)
	session := testSession()
	session.State = storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED
	session.BlockedCode = "token-budget"

	runner.host(context.Background(), session, dataquality.Settings{})

	require.Contains(t, stores.states, storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED)
	require.Len(t, stores.releasedWakes, 1)
	require.WithinDuration(t, continuation, *stores.releasedWakes[0], time.Second)
}

// A streak of failed wakes resumes on the engine's cadence three times, then backs off
// from the retry cadence to the ceiling, so a wake that never converges cannot spend a
// whole turn budget every half minute. A wake that completes ends the streak.
func TestHostBacksOffAStreakOfFailedWakes(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	continuation := now.Add(30 * time.Second)
	stores := &fakeStore{}
	engine := &fakeEngine{outcome: agentrunner.Outcome{Failed: true, NextWakeAt: &continuation}}
	runner := testRunner(stores, engine)

	host := func() time.Time {
		runner.host(context.Background(), testSession(), dataquality.Settings{})
		return *stores.releasedWakes[len(stores.releasedWakes)-1]
	}
	for round := 1; round <= wakeFailureStreak; round++ {
		require.WithinDuration(t, continuation, host(), time.Second,
			"a cut-off investigation resumes on the engine's cadence")
	}
	require.WithinDuration(t, now.Add(retryWake), host(), time.Second)
	require.WithinDuration(t, now.Add(2*retryWake), host(), time.Second)
	require.WithinDuration(t, now.Add(4*retryWake), host(), time.Second)
	require.WithinDuration(t, now.Add(wakeFailureCeiling), host(), time.Second)

	engine.outcome = agentrunner.Outcome{ProcessedSeq: 5}
	require.WithinDuration(t,
		now.Add(time.Duration(dataquality.DefaultAgentRunnerIdleWakeSeconds)*time.Second), host(), time.Second)

	engine.outcome = agentrunner.Outcome{Failed: true, NextWakeAt: &continuation}
	require.WithinDuration(t, continuation, host(), time.Second, "a completed wake ends the streak")
}

// A case is due work: the next wake is the soonest of the engine's answer and the agent's
// open case, with a floor so a past-due case cannot make the three-second tick spin.
func TestHostSchedulesTheNextWakeFromAnOpenCase(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	for _, tc := range []struct {
		name       string
		caseAction *time.Time
		wantWake   time.Time
	}{
		{
			name:       "a due case wakes sooner than the idle cadence",
			caseAction: ptrTime(now.Add(5 * time.Minute)),
			wantWake:   now.Add(5 * time.Minute),
		},
		{
			name:       "a past-due case is clamped to the floor",
			caseAction: ptrTime(now.Add(-time.Hour)),
			wantWake:   now.Add(time.Minute),
		},
		{
			name:       "a case later than the idle cadence changes nothing",
			caseAction: ptrTime(now.Add(48 * time.Hour)),
			wantWake:   now.Add(dataquality.DefaultAgentRunnerIdleWakeSeconds * time.Second),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stores := &fakeStore{caseAction: tc.caseAction}
			runner := testRunner(stores, &fakeEngine{outcome: agentrunner.Outcome{ProcessedSeq: 4, EngineState: &storepb.QualityAgentSessionEngineState{}}})

			runner.host(context.Background(), testSession(), dataquality.Settings{})

			require.Len(t, stores.releasedWakes, 1)
			require.WithinDuration(t, tc.wantWake, *stores.releasedWakes[0], time.Second)
		})
	}
}

// A blocked outcome parks the session with its stable code and no next wake.
func TestHostParksABlockedSession(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{}
	engine := &fakeEngine{outcome: agentrunner.Outcome{
		Blocked:       true,
		BlockedCode:   "model-reported",
		BlockedReason: "the source table is empty",
		ProcessedSeq:  3,
		EngineState:   &storepb.QualityAgentSessionEngineState{},
	}}
	runner := testRunner(stores, engine)

	runner.host(context.Background(), testSession(), dataquality.Settings{})

	require.Equal(t, []storepb.QualityAgentSessionState{storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED}, stores.states)
	require.Equal(t, []string{"model-reported"}, stores.blockedCodes)
	require.Nil(t, stores.nextWakes[0])
	require.Empty(t, stores.releasedWakes)
}

// The lease sweep's restart-limit parks are reported to the lead through the sink.
func TestRunOnceEscalatesRestartLimitSessions(t *testing.T) {
	t.Parallel()

	blocked := &store.QualityAgentSessionMessage{
		ID:            2,
		ResourceID:    "session-2",
		BlockedCode:   "restart-limit",
		BlockedReason: "the process restarted while this session was running too many times",
	}
	stores := &fakeStore{blockedSessions: []*store.QualityAgentSessionMessage{blocked}}
	runner := testRunner(stores, &fakeEngine{})
	var escalated []string
	runner.SetBlockedSink(func(_ context.Context, session *store.QualityAgentSessionMessage, code, _ string) {
		escalated = append(escalated, session.ResourceID+":"+code)
	})

	runner.runOnce(context.Background())

	require.Equal(t, []string{"session-2:restart-limit"}, escalated)
}

// A budget block is retryable: when the next window runs the wake successfully, the
// session must return to ENABLED, or events can never advance its next wake again.
func TestHostClearsARetryableBlockAfterASuccessfulWake(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{}
	engine := &fakeEngine{}
	runner := testRunner(stores, engine)
	session := testSession()
	session.State = storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED
	session.BlockedCode = "token-budget"

	runner.host(context.Background(), session, dataquality.Settings{})

	require.Equal(t, 1, engine.called)
	require.Contains(t, stores.states, storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED)
}

// A deterministic review does not take a model slot: a target whose agent is already
// at the fixed model concurrency must still be reviewed today, not requeued behind
// model wakes.
func TestHostReviewsWithoutAModelSlot(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{}
	engine := &fakeEngine{skipModel: true}
	runner := testRunner(stores, engine)
	runner.agentSlots = map[int64]int{3: 2}

	runner.host(context.Background(), testSession(), dataquality.Settings{})

	require.Equal(t, 1, engine.reviewed)
	require.Zero(t, engine.called)
	require.Empty(t, stores.releasedWakes, "a review is not requeued for model concurrency")
}

// The workspace monthly token limit covers the lead too: when it is spent, the
// owner conversation does not call a model either.
func TestHostStopsTheLeadAtTheWorkspaceTokenLimit(t *testing.T) {
	t.Parallel()

	nextHour := time.Unix(10_000, 0).UTC().Truncate(time.Hour).Add(time.Hour)
	stores := &fakeStore{tokensSpent: dataquality.DefaultAgentMonthlyTokenLimit + 1}
	engine := &fakeEngine{}
	runner := testRunner(stores, engine)
	lead := testSession()
	lead.Role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD
	lead.Kind = 2
	lead.TargetGUID = ""
	lead.DatabaseRef = ""

	runner.host(context.Background(), lead, dataquality.Settings{})

	require.Zero(t, engine.called)
	require.Equal(t, []string{"token-budget"}, stores.blockedCodes)
	require.WithinDuration(t, nextHour, *stores.nextWakes[0], time.Second)
}

// A session skipped because its agent is at the fixed model-concurrency limit is
// handed back to the queue instead of being parked, so a claim batch larger than the
// limit cannot livelock every session in the batch.
func TestHostRequeuesASessionAtTheFixedAgentConcurrency(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{}
	engine := &fakeEngine{}
	runner := testRunner(stores, engine)
	runner.agentSlots = map[int64]int{stores.agent.ID: dataquality.AgentModelConcurrency}

	runner.host(context.Background(), testSession(), dataquality.Settings{})

	require.Empty(t, stores.blockedCodes)
	require.Zero(t, engine.called)
	require.Len(t, stores.releasedWakes, 1)
	require.NotNil(t, stores.releasedWakes[0])
}

func TestHostRunsADeterministicReviewWithoutAWake(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{}
	future := time.Unix(20_000, 0).UTC()
	engine := &fakeEngine{skipModel: true, reviewWake: &future}
	runner := testRunner(stores, engine)
	runner.host(context.Background(), testSession(), dataquality.Settings{})
	require.Zero(t, engine.called, "a no-op review must not call the model wake")
	require.Equal(t, 1, engine.reviewed)
}

// A model wake can run for minutes; the heartbeat keeps its activity fresh while the
// wake is in flight, so the home cannot mistake a slow call for a dead process.
func TestHostHeartbeatsASlowWake(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{heartbeatCh: make(chan struct{}, 1)}
	engine := &fakeEngine{wakeStarted: make(chan struct{}), wakeGate: make(chan struct{})}
	runner := testRunner(stores, engine)
	runner.heartbeat = time.Millisecond
	done := make(chan struct{})
	go func() {
		runner.host(context.Background(), testSession(), dataquality.Settings{})
		close(done)
	}()
	<-engine.wakeStarted
	select {
	case <-stores.heartbeatCh:
	case <-time.After(time.Second):
		t.Fatal("the wake was slow but no heartbeat was recorded")
	}
	close(engine.wakeGate)
	<-done
}

// A beat that reports the lease is gone ends the ticker: one wake must never keep
// refreshing a row another wake now owns.
func TestHostStopsHeartbeatingWhenTheLeaseIsGone(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{heartbeatFalse: true, heartbeatStop: make(chan struct{}, 1)}
	engine := &fakeEngine{wakeStarted: make(chan struct{}), wakeGate: make(chan struct{})}
	runner := testRunner(stores, engine)
	runner.heartbeat = time.Millisecond
	done := make(chan struct{})
	go func() {
		runner.host(context.Background(), testSession(), dataquality.Settings{})
		close(done)
	}()
	<-engine.wakeStarted
	select {
	case <-stores.heartbeatStop:
	case <-time.After(time.Second):
		t.Fatal("the heartbeat did not observe a lost lease")
	}
	close(engine.wakeGate)
	<-done
	require.Equal(t, 1, stores.heartbeatCount(), "the ticker must stop after the lease is lost")
}

// The deterministic review is not a model wake; the rail must say reviewing rather
// than leaving the session on its claim's STARTING phase.
func TestHostRecordsReviewingBeforeADeterministicReview(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{}
	runner := testRunner(stores, &fakeEngine{skipModel: true})
	runner.host(context.Background(), testSession(), dataquality.Settings{})
	require.Contains(t, stores.activityStates(),
		storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_REVIEWING)
}

// The workspace switch is resolved by the runner and reaches the wake, which
// turns it into the workspace tool set and prompt.
func TestHostPassesTheWorkspaceSwitchToTheWake(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{}
	engine := &fakeEngine{}
	runner := testRunner(stores, engine)
	lead := testSession()
	lead.Role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD
	lead.Kind = 2
	lead.TargetGUID = ""
	lead.DatabaseRef = ""
	runner.host(context.Background(), lead, dataquality.Settings{AgentSandboxEnabled: true})
	require.True(t, engine.options.SandboxEnabled, "the wake must see the workspace switch")
}

// collabSession is the agent's one group-lane session: agent-wide, no target.
func collabSession() *store.QualityAgentSessionMessage {
	session := testSession()
	session.Role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB
	session.Kind = 3
	session.TargetGUID = ""
	session.DatabaseRef = ""
	return session
}

// leadSession is the agent's owner conversation: target-less and priority one.
func leadSession() *store.QualityAgentSessionMessage {
	session := testSession()
	session.Role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD
	session.Kind = 2
	session.TargetGUID = ""
	session.DatabaseRef = ""
	return session
}

// The group lane has nothing unread: it releases on the group idle cadence and
// never takes the deterministic review path.
func TestHostCollabIdleReleasesToTheGroupIdleCadence(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	stores := &fakeStore{}
	engine := &fakeEngine{skipModel: true}
	runner := testRunner(stores, engine)

	runner.host(context.Background(), collabSession(), dataquality.Settings{})

	require.Zero(t, engine.called)
	require.Zero(t, engine.reviewed, "the group lane has no deterministic review")
	require.Len(t, stores.releasedWakes, 1)
	require.WithinDuration(t, now.Add(collabIdleWake), *stores.releasedWakes[0], time.Second)
	require.Empty(t, stores.states)
}

// A paused or disabled agent releases the group lane instead of parking it, so
// the lane resumes on its own once the agent is active again.
func TestHostCollabInactiveAgentReleasesWithoutParking(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	for _, tc := range []struct {
		name  string
		state store.QualityAgentState
	}{
		{name: "paused", state: store.QualityAgentStatePaused},
		{name: "disabled", state: store.QualityAgentStateDisabled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stores := &fakeStore{}
			engine := &fakeEngine{}
			runner := testRunner(stores, engine)
			stores.agent.State = tc.state

			runner.host(context.Background(), collabSession(), dataquality.Settings{})

			require.Zero(t, engine.called)
			require.Empty(t, stores.states, "the group lane never parks for an inactive agent")
			require.Empty(t, stores.blockedCodes)
			require.Len(t, stores.releasedWakes, 1)
			require.WithinDuration(t, now.Add(collabIdleWake), *stores.releasedWakes[0], time.Second)
		})
	}
}

// The owner lane goes first: a group wake yields to a due owner wake, a due
// owner wake runs while the group lane is busy, and an owner wake yields briefly
// when the group lane already holds the lane.
func TestHostCollabAndLeadSerializeWithLeadPriority(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	t.Run("group yields to a due owner wake", func(t *testing.T) {
		t.Parallel()
		stores := &fakeStore{leadDue: true}
		engine := &fakeEngine{}
		runner := testRunner(stores, engine)

		runner.host(context.Background(), collabSession(), dataquality.Settings{})

		require.Zero(t, engine.called, "a due owner wake always runs before the group lane")
		require.Empty(t, stores.states)
		require.Len(t, stores.releasedWakes, 1)
		require.WithinDuration(t, now.Add(collabYieldWake), *stores.releasedWakes[0], time.Second)
	})
	t.Run("group yields to the owner lane held by a running wake", func(t *testing.T) {
		t.Parallel()
		stores := &fakeStore{}
		engine := &fakeEngine{}
		runner := testRunner(stores, engine)
		runner.agentLanes = map[int64]laneKind{stores.agent.ID: laneLead}

		runner.host(context.Background(), collabSession(), dataquality.Settings{})

		require.Zero(t, engine.called)
		require.Len(t, stores.releasedWakes, 1)
		require.WithinDuration(t, now.Add(collabYieldWake), *stores.releasedWakes[0], time.Second)
	})
	t.Run("owner yields briefly when the group lane holds the lane", func(t *testing.T) {
		t.Parallel()
		stores := &fakeStore{}
		engine := &fakeEngine{}
		runner := testRunner(stores, engine)
		runner.agentLanes = map[int64]laneKind{stores.agent.ID: laneCollab}

		runner.host(context.Background(), leadSession(), dataquality.Settings{})

		require.Zero(t, engine.called)
		require.Empty(t, stores.states, "a yielded owner wake is requeued, not parked")
		require.Len(t, stores.releasedWakes, 1)
		require.WithinDuration(t, now.Add(collabYieldWake), *stores.releasedWakes[0], time.Second)
	})
	t.Run("the lane is released after the wake", func(t *testing.T) {
		t.Parallel()
		stores := &fakeStore{}
		engine := &fakeEngine{}
		runner := testRunner(stores, engine)

		runner.host(context.Background(), collabSession(), dataquality.Settings{})

		require.Equal(t, 1, engine.called)
		require.False(t, runner.agentLaneHeld(stores.agent.ID))
	})
}

// The workspace monthly token limit covers every lane — lead, target and group —
// and a manual resume never buys a model call past a spent spend limit.
func TestHostAppliesTheWorkspaceTokenLimitToEveryLane(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	nextHour := now.Truncate(time.Hour).Add(time.Hour)
	resumedAt := now.Add(-time.Minute)
	for _, tc := range []struct {
		name       string
		session    func() *store.QualityAgentSessionMessage
		prepare    func(*fakeStore)
		wantCalled int
		wantCode   string
		wantWake   *time.Time
		wantManual int
	}{
		{
			name:    "the lead stops when the workspace limit is spent",
			session: leadSession,
			prepare: func(f *fakeStore) {
				f.tokensSpent = dataquality.DefaultAgentMonthlyTokenLimit + 1
			},
			wantCode: "token-budget",
			wantWake: &nextHour,
		},
		{
			name:    "a target stops when the workspace limit is spent",
			session: testSession,
			prepare: func(f *fakeStore) {
				f.tokensSpent = dataquality.DefaultAgentMonthlyTokenLimit + 1
			},
			wantCode: "token-budget",
			wantWake: &nextHour,
		},
		{
			name:    "the group lane stops when the workspace limit is spent",
			session: collabSession,
			prepare: func(f *fakeStore) {
				f.tokensSpent = dataquality.DefaultAgentMonthlyTokenLimit + 1
			},
			wantCode: "token-budget",
			wantWake: &nextHour,
		},
		{
			name:       "spend under the limit still wakes the group lane",
			session:    collabSession,
			prepare:    func(f *fakeStore) { f.tokensSpent = dataquality.DefaultAgentMonthlyTokenLimit - 1 },
			wantCalled: 1,
		},
		{
			name: "a manual resume still stops at the spent workspace limit",
			session: func() *store.QualityAgentSessionMessage {
				session := testSession()
				session.ManualResumeAt = &resumedAt
				return session
			},
			prepare: func(f *fakeStore) {
				f.tokensSpent = dataquality.DefaultAgentMonthlyTokenLimit + 1
			},
			wantCode:   "token-budget",
			wantWake:   &nextHour,
			wantManual: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stores := &fakeStore{}
			engine := &fakeEngine{}
			runner := testRunner(stores, engine)
			tc.prepare(stores)

			runner.host(context.Background(), tc.session(), dataquality.Settings{})

			require.Equal(t, tc.wantCalled, engine.called)
			require.Equal(t, tc.wantManual, stores.manualResumed)
			if tc.wantCode == "" {
				require.Empty(t, stores.blockedCodes)
				return
			}
			require.Equal(t, []string{tc.wantCode}, stores.blockedCodes)
			require.Len(t, stores.nextWakes, 1)
			require.WithinDuration(t, *tc.wantWake, *stores.nextWakes[0], time.Second)
		})
	}
}

// A subagent stops at its own fixed wake guard; the lead and the group lane are
// not guarded because their output is visible to the owner or the group.
func TestHostParksASubagentAtItsWakeGuard(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{sessionWakes: dataquality.AgentWakeGuardLimit}
	engine := &fakeEngine{}
	runner := testRunner(stores, engine)
	runner.host(context.Background(), testSession(), dataquality.Settings{})

	require.Zero(t, engine.called)
	require.Equal(t, []string{"wake-guard"}, stores.blockedCodes)
	require.Len(t, stores.nextWakes, 1)
	require.Nil(t, stores.nextWakes[0], "the guard stops the subagent until a person resumes it")
}

// The guard is a ceiling, not a trip at the tenth wake: nine wakes in the window
// still run.
func TestHostAllowsAWakeBelowTheWakeGuard(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{sessionWakes: dataquality.AgentWakeGuardLimit - 1}
	engine := &fakeEngine{}
	runner := testRunner(stores, engine)
	runner.host(context.Background(), testSession(), dataquality.Settings{})

	require.Equal(t, 1, engine.called)
	require.Empty(t, stores.blockedCodes)
}

// A manual resume buys exactly one wake past the guard and consumes its marker.
func TestHostManualResumeBuysOneWakePastTheWakeGuard(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	resumedAt := now.Add(-time.Minute)
	stores := &fakeStore{sessionWakes: dataquality.AgentWakeGuardLimit}
	engine := &fakeEngine{}
	runner := testRunner(stores, engine)
	session := testSession()
	session.ManualResumeAt = &resumedAt
	runner.host(context.Background(), session, dataquality.Settings{})

	require.Equal(t, 1, engine.called)
	require.Equal(t, 1, stores.manualResumed)
	require.Empty(t, stores.blockedCodes)
}

// The runner passes the workspace token guard into the wake; a mid-wake refusal
// comes from that same guard.
func TestHostPassesTheWorkspaceTokenGuardToTheWake(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{}
	var guardErr error
	engine := &fakeEngine{onWake: func(ctx context.Context, options agentrunner.Options) {
		require.NotNil(t, options.BeforeModelCall)
		stores.tokensSpent = dataquality.DefaultAgentMonthlyTokenLimit
		guardErr = options.BeforeModelCall(ctx)
	}}
	runner := testRunner(stores, engine)
	runner.host(context.Background(), testSession(), dataquality.Settings{})

	require.Equal(t, 1, engine.called)
	require.ErrorIs(t, guardErr, dataquality.ErrWorkspaceTokenBudgetExhausted)
}

// A spent workspace limit parks on the next hour even when an open case asked for an
// earlier look: no model call can run before the limit frees.
func TestHostParksATokenBudgetBlockOnTheNextHourDespiteAnEarlierCaseWake(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	nextHour := now.Truncate(time.Hour).Add(time.Hour)
	earlier := now.Add(time.Minute)
	stores := &fakeStore{}
	engine := &fakeEngine{outcome: agentrunner.Outcome{
		Blocked:     true,
		BlockedCode: "token-budget",
		NextWakeAt:  &earlier,
	}}
	runner := testRunner(stores, engine)
	runner.host(context.Background(), testSession(), dataquality.Settings{})

	require.Equal(t, []string{"token-budget"}, stores.blockedCodes)
	require.Len(t, stores.nextWakes, 1)
	require.WithinDuration(t, nextHour, *stores.nextWakes[0], time.Second)
}

// The guard belongs to subagents only: a main lane with many wakes still answers.
func TestHostDoesNotWakeGuardTheMainLanes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		session func() *store.QualityAgentSessionMessage
	}{
		{name: "lead", session: leadSession},
		{name: "group lane", session: collabSession},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stores := &fakeStore{sessionWakes: dataquality.AgentWakeGuardLimit + 1}
			engine := &fakeEngine{}
			runner := testRunner(stores, engine)
			runner.host(context.Background(), tc.session(), dataquality.Settings{})

			require.Equal(t, 1, engine.called)
			require.Empty(t, stores.blockedCodes)
		})
	}
}

// A group wake's next look comes from its own unread work (or an explicit skip
// retry), and none of the target-only case, enrollment or input logic runs.
func TestHostCollabSchedulesFromUnreadWorkAndSkipsTargetLogic(t *testing.T) {
	t.Parallel()

	now := time.Unix(10_000, 0).UTC()
	retry := now.Add(retryWake)
	for _, tc := range []struct {
		name       string
		unread     bool
		outcome    agentrunner.Outcome
		prepare    func(*fakeStore)
		guests     bool
		wantWake   time.Time
		wantGuests bool
	}{
		{
			name:     "unread work remains wakes again after the minimum gap",
			unread:   true,
			outcome:  agentrunner.Outcome{ProcessedSeq: 4, EngineState: &storepb.QualityAgentSessionEngineState{}},
			guests:   true,
			wantWake: now.Add(minSessionGap),
		},
		{
			name:     "caught up sleeps on the group idle cadence",
			unread:   false,
			outcome:  agentrunner.Outcome{ProcessedSeq: 4, EngineState: &storepb.QualityAgentSessionEngineState{}},
			wantWake: now.Add(collabIdleWake),
		},
		{
			name:     "a skip keeps its own retry even while work is unread",
			unread:   true,
			outcome:  agentrunner.Outcome{NextWakeAt: &retry, Summary: "group lane skipped: no model is configured"},
			wantWake: retry,
		},
		{
			name:     "a triage-complete outcome parks no enrollment",
			unread:   false,
			outcome:  agentrunner.Outcome{TriageComplete: true, ProcessedSeq: 2, EngineState: &storepb.QualityAgentSessionEngineState{}},
			wantWake: now.Add(collabIdleWake),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stores := &fakeStore{
				unreadGroupWork: tc.unread,
				enrollment:      &store.QualityAgentEnrollmentMessage{ResourceID: "enr-1"},
				caseAction:      ptrTime(now.Add(-time.Hour)),
				pendingInputSeq: 9,
			}
			engine := &fakeEngine{outcome: tc.outcome}
			runner := testRunner(stores, engine)

			runner.host(context.Background(), collabSession(), dataquality.Settings{FeishuGuestReadOnly: tc.guests})

			require.Equal(t, 1, engine.called)
			require.Len(t, stores.releasedWakes, 1)
			require.WithinDuration(t, tc.wantWake, *stores.releasedWakes[0], time.Second)
			require.Equal(t, tc.guests, stores.lastUnreadGuests, "the settings guest switch reaches the unread-work read")
			require.Empty(t, stores.parkedEnrollment, "the group lane parks no enrollment")
			require.Empty(t, stores.states)
			require.Len(t, stores.progress, 1)
		})
	}
}

// A blocked group lane parks its own session but never wakes the lead through the
// blocked sink, and the restart-limit escalation skips it too.
func TestHostCollabBlockedOutcomeDoesNotNotifyTheLead(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{}
	engine := &fakeEngine{outcome: agentrunner.Outcome{
		Blocked:       true,
		BlockedCode:   "model-reported",
		BlockedReason: "the group lane cannot answer",
		ProcessedSeq:  3,
		EngineState:   &storepb.QualityAgentSessionEngineState{},
	}}
	runner := testRunner(stores, engine)
	notified := 0
	runner.SetBlockedSink(func(context.Context, *store.QualityAgentSessionMessage, string, string) { notified++ })

	runner.host(context.Background(), collabSession(), dataquality.Settings{})

	require.Zero(t, notified, "the group lane has no lead to escalate to")
	require.Equal(t, []storepb.QualityAgentSessionState{storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED}, stores.states)
	require.Empty(t, stores.releasedWakes)

	// The restart-limit sweep skips the group lane as well.
	stores.blockedSessions = []*store.QualityAgentSessionMessage{{
		ID: 2, ResourceID: "collab-1", AgentID: stores.agent.ID,
		Role: storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB, Kind: 3,
		BlockedCode: "restart-limit", BlockedReason: "restarted too often",
	}}
	runner.runOnce(context.Background())
	require.Zero(t, notified)
}

// The group lane takes one concurrency slot beyond the fixed subagent limit.
func TestHostCollabGetsADedicatedConcurrencySlot(t *testing.T) {
	t.Parallel()

	stores := &fakeStore{}
	engine := &fakeEngine{}
	runner := testRunner(stores, engine)
	runner.agentSlots = map[int64]int{stores.agent.ID: dataquality.AgentModelConcurrency}

	runner.host(context.Background(), collabSession(), dataquality.Settings{})

	require.Equal(t, 1, engine.called, "the group lane takes one slot beyond the subagent budget")
	require.Empty(t, stores.blockedCodes)
}
