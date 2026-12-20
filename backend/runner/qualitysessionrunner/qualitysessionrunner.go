// Package qualitysessionrunner hosts the built-in quality agent's sessions.
//
// One session is one target's long-lived conversation. The runner claims sessions whose
// wake is due, runs one bounded wake each on a worker pool, persists the wake result and
// schedules the next wake. "Running" is the lease; a state is never used for it.
package qualitysessionrunner

import (
	"context"
	"hash/fnv"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentrunner"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// tickInterval bounds how long a due session waits for the next look.
	tickInterval = 3 * time.Second
	// claimLease protects one claimed session from another claim before a crash can be
	// assumed. A wake is bounded well inside it.
	claimLease = 30 * time.Minute
	// heartbeatInterval keeps a running session's activity fresh independently of what
	// the wake is waiting on. The API marks a leased session stale after two minutes,
	// which is eight missed beats.
	heartbeatInterval = 15 * time.Second
	// wakeDeadline bounds one wake. It must admit a full model-turn budget at a provider's
	// pace, plus the tool calls those turns make.
	wakeDeadline = 20 * time.Minute
	// retryWake is how soon a transient failure is retried.
	retryWake = 10 * time.Minute
	// concurrencyRetryWake is how soon a session skipped because its agent is at
	// its concurrent limit is looked at again.
	concurrencyRetryWake = 30 * time.Second
	// restartLimit is how many times a session may be recovered after a crash before it
	// is parked for a person.
	restartLimit int32 = 3
	// restartEscalationLimit bounds how many restart-limit sessions one sweep escalates.
	restartEscalationLimit = 100
	// reviewConcurrency bounds deterministic reviews. They do not call a model, so they
	// must not wait behind model wakes: ten thousand healthy targets review in a day,
	// and the old model concurrency (two) would turn that into a crawl.
	reviewConcurrency = 32
	// reviewRetryWake is how soon a review deferred for lack of a review slot is looked
	// at again.
	reviewRetryWake = 2 * time.Second
	// caseWakeFloor is the soonest a due case may wake a session, so a past-due case cannot
	// make the three-second tick spin.
	caseWakeFloor = time.Minute
	// wakeFailureStreak is how many consecutive failed wakes resume on the engine's own
	// cadence before the runner backs off. A wake cut off at its turn limit continues the
	// same investigation; a streak that never converges must not spend a wake's whole
	// budget that often.
	wakeFailureStreak = 3
	// wakeFailureCeiling caps the exponential backoff of a session that keeps failing.
	wakeFailureCeiling = time.Hour
	// wakeFailureTTL forgets a failure streak that has not retried for a day, so the
	// process-local counter stays bounded by the sessions that failed in the last day.
	wakeFailureTTL = 24 * time.Hour
	// unattendedCaseDelay is how far a wake pushes a case it looked at and did not advance. It is an
	// hour because the case's own evidence only changes when the check runs again, which is the
	// target's cadence at the fastest.
	unattendedCaseDelay = time.Hour
	// collabIdleWake is how long the group lane sleeps when no unread group work is left.
	collabIdleWake = 60 * time.Second
	// minSessionGap is the gap between two consecutive group-lane wakes that still
	// have unread work, so a burst of rooms drains over a few wakes without turning
	// the three-second tick into a hot loop.
	minSessionGap = time.Second
	// collabYieldWake is how long a lane yields to the other one: a group wake
	// yields to a due owner lane, and an owner wake yields briefly when a group
	// wake already holds the lane.
	collabYieldWake = 2 * time.Second
)

// isCollabSession reports whether a session is the agent's group lane.
func isCollabSession(session *store.QualityAgentSessionMessage) bool {
	return session != nil && (session.Role == storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB || session.Kind == 3)
}

// SessionStore is the slice of *store.Store the runner needs.
// Waker runs one wake of one session.
type Waker interface {
	Wake(ctx context.Context, session *store.QualityAgentSessionMessage, options agentrunner.Options) (agentrunner.Outcome, error)
	NeedsModel(ctx context.Context, session *store.QualityAgentSessionMessage) (bool, error)
	Review(ctx context.Context, session *store.QualityAgentSessionMessage) agentrunner.Outcome
}

type SessionStore interface {
	ResetStaleQualityAgentSessionLeases(ctx context.Context, now time.Time, restartLimit int32) (int64, error)
	ListQualityAgentSessionsByBlockedCode(ctx context.Context, code string, limit int) ([]*store.QualityAgentSessionMessage, error)
	ClaimDueQualityAgentSessions(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]*store.QualityAgentSessionMessage, error)
	GetQualityAgentByID(ctx context.Context, id int64) (*store.QualityAgentMessage, error)
	ListQualityAgentDatabases(ctx context.Context, agentID int64) ([]string, error)
	UpdateQualityAgentSessionProgress(ctx context.Context, resourceID string, result *store.QualityAgentSessionWakeResult) (*store.QualityAgentSessionMessage, error)
	SetQualityAgentSessionActivity(ctx context.Context, resourceID string, state storepb.QualityAgentActivityState, detail string, turn int32, at, leaseUntil time.Time) (bool, error)
	HeartbeatQualityAgentSessionActivity(ctx context.Context, resourceID string, at, leaseUntil time.Time) (bool, error)
	RecordQualityAgentReview(ctx context.Context, resourceID string, reviewedAt, nextWakeAt time.Time) (bool, error)
	UpdateQualityAgentSessionState(ctx context.Context, resourceID string, expectedRevision int32, state storepb.QualityAgentSessionState, blockedCode, blockedReason string, nextWakeAt *time.Time) (*store.QualityAgentSessionMessage, bool, error)
	ClearQualityAgentSessionRetryableBlock(ctx context.Context, resourceID string, expectedRevision int32) (*store.QualityAgentSessionMessage, bool, error)
	ReleaseQualityAgentSessionLease(ctx context.Context, resourceID string, nextWakeAt *time.Time) (bool, error)
	SumQualityAgentSessionTokensSince(ctx context.Context, workspaceID string, agentID int64, since time.Time) (int64, error)
	SumQualityAgentSubagentTokensSince(ctx context.Context, workspaceID string, agentID int64, since time.Time) (int64, error)
	SumQualityAgentCollabTokensSince(ctx context.Context, workspaceID string, agentID int64, since time.Time) (int64, error)
	ClearQualityAgentSessionManualResume(ctx context.Context, resourceID string) error
	CountQualityAgentSessionWakesSince(ctx context.Context, workspaceID string, agentID int64, since time.Time) (int64, error)
	CountQualityAgentCollabWakesSince(ctx context.Context, workspaceID string, agentID int64, since time.Time) (int64, error)
	HasQualityAgentUnreadGroupWork(ctx context.Context, agentID int64, includeGuests bool) (bool, error)
	HasDueQualityAgentLeadSession(ctx context.Context, agentID int64, now time.Time) (bool, error)
	MaxQualityAgentInputSeqAfter(ctx context.Context, sessionID int64, afterSeq int64) (int64, error)
	EarliestOpenQualityAgentCaseActionAt(ctx context.Context, agentID int64) (*time.Time, error)
	DeferQualityAgentCases(ctx context.Context, agentID int64, before, until time.Time) (int64, error)
	GetQualityAgentEnrollmentByTarget(ctx context.Context, workspaceID string, agentID int64, targetGUID string) (*store.QualityAgentEnrollmentMessage, error)
	UpdateQualityAgentEnrollmentAfterTriage(ctx context.Context, resourceID string, nextReviewAt time.Time) (*store.QualityAgentEnrollmentMessage, bool, error)
}

// BlockedSink is called after a session is parked for a person. The wiring tells
// the target's lead, which decides whether the owner has to hear about it.
type BlockedSink func(ctx context.Context, session *store.QualityAgentSessionMessage, code, reason string)

// Runner hosts the agent's sessions.
type Runner struct {
	store        SessionStore
	engine       Waker
	loadSettings func(ctx context.Context) (dataquality.Settings, error)
	// now is time.Now.UTC in production; a test fixes it.
	now func() time.Time
	// tick carries the production constant; a test overrides it.
	tick time.Duration
	// heartbeat carries the production interval; a test overrides it.
	heartbeat              time.Duration
	swept                  bool
	escalatedRestartLimits bool
	inFlight               atomic.Int32
	reviewInFlight         atomic.Int32
	wg                     sync.WaitGroup
	// agentSlots counts the sessions this process is running for one agent, so a
	// claim batch larger than the agent's concurrent budget does not make every
	// session of the batch park at once.
	agentSlotsMu sync.Mutex
	agentSlots   map[int64]int
	// agentLanes serializes the owner lane and the group lane of one agent: the
	// owner goes first, and one agent's lanes never run at the same time.
	laneMu     sync.Mutex
	agentLanes map[int64]laneKind
	// failures counts consecutive failed wakes per session resource. Scheduling a
	// failure's next look is the runner's policy, not the engine's: the engine only
	// reports that the wake failed.
	failureMu sync.Mutex
	failures  map[string]wakeFailure
	// blocked tells the target's lead that a session parked for a person. Nil keeps
	// the runner usable without a lead (tests, embedded use).
	blocked BlockedSink
}

// SetBlockedSink wires the lead notice. It is called once before Run.
func (r *Runner) SetBlockedSink(sink BlockedSink) {
	r.blocked = sink
}

// NewRunner creates the session runner. Production passes the model engine; a nil
// engine falls back to the deterministic survey.
func NewRunner(stores *store.Store, engine Waker) *Runner {
	if engine == nil {
		engine = agentrunner.NewEngine(stores)
	}
	return &Runner{
		store:  stores,
		engine: engine,
		loadSettings: func(ctx context.Context) (dataquality.Settings, error) {
			return dataquality.LoadSettings(ctx, stores)
		},
		now:        func() time.Time { return time.Now().UTC() },
		tick:       tickInterval,
		heartbeat:  heartbeatInterval,
		agentSlots: map[int64]int{},
	}
}

// acquireAgentSlot reserves one concurrent-session slot for an agent. It reports
// false when the agent is already at its limit; the caller returns the session to
// the queue instead of parking it, so a claim batch larger than the limit does not
// livelock every session in the batch.
func (r *Runner) acquireAgentSlot(agentID int64, limit int) bool {
	r.agentSlotsMu.Lock()
	defer r.agentSlotsMu.Unlock()
	if r.agentSlots == nil {
		r.agentSlots = map[int64]int{}
	}
	if r.agentSlots[agentID] >= limit {
		return false
	}
	r.agentSlots[agentID]++
	return true
}

// releaseAgentSlot frees one concurrent-session slot for an agent.
func (r *Runner) releaseAgentSlot(agentID int64) {
	r.agentSlotsMu.Lock()
	defer r.agentSlotsMu.Unlock()
	if r.agentSlots[agentID] <= 1 {
		delete(r.agentSlots, agentID)
		return
	}
	r.agentSlots[agentID]--
}

// laneKind names which serialized lane of one agent holds its turn: the owner
// conversation (LEAD) or the group lane (COLLAB).
type laneKind int

const (
	laneNone laneKind = iota
	laneLead
	laneCollab
)

// agentLaneHeld reports whether either serialized lane of the agent is busy.
func (r *Runner) agentLaneHeld(agentID int64) bool {
	r.laneMu.Lock()
	defer r.laneMu.Unlock()
	lane, ok := r.agentLanes[agentID]
	return ok && lane != laneNone
}

// acquireAgentLane reserves one of the agent's lanes. It reports false when the
// other lane, or another wake of the same lane, already holds it.
func (r *Runner) acquireAgentLane(agentID int64, lane laneKind) bool {
	r.laneMu.Lock()
	defer r.laneMu.Unlock()
	if r.agentLanes == nil {
		r.agentLanes = map[int64]laneKind{}
	}
	if held, ok := r.agentLanes[agentID]; ok && held != laneNone {
		return false
	}
	r.agentLanes[agentID] = lane
	return true
}

// releaseAgentLane frees the agent's lane when the wake still owns it.
func (r *Runner) releaseAgentLane(agentID int64, lane laneKind) {
	r.laneMu.Lock()
	defer r.laneMu.Unlock()
	if r.agentLanes[agentID] == lane {
		delete(r.agentLanes, agentID)
	}
}

// wakeFailure is one session's consecutive failed wakes.
type wakeFailure struct {
	rounds int32
	at     time.Time
}

// recordWakeFailure counts one more consecutive failed wake of a session and reports
// the streak length.
func (r *Runner) recordWakeFailure(resourceID string) int32 {
	r.failureMu.Lock()
	defer r.failureMu.Unlock()
	if r.failures == nil {
		r.failures = map[string]wakeFailure{}
	}
	failure := r.failures[resourceID]
	failure.rounds++
	failure.at = r.now()
	r.failures[resourceID] = failure
	return failure.rounds
}

// clearWakeFailure ends a session's failure streak after a wake that did not fail.
func (r *Runner) clearWakeFailure(resourceID string) {
	r.failureMu.Lock()
	defer r.failureMu.Unlock()
	delete(r.failures, resourceID)
}

// pruneWakeFailures forgets streaks that have gone quiet for a day: a session that
// stopped retrying must not keep an entry in the scheduler's memory forever.
func (r *Runner) pruneWakeFailures(now time.Time) {
	r.failureMu.Lock()
	defer r.failureMu.Unlock()
	for resourceID, failure := range r.failures {
		if now.Sub(failure.at) > wakeFailureTTL {
			delete(r.failures, resourceID)
		}
	}
}

// wakeFailureBackoff is how long a session's failure streak waits before its next try.
// The first streak resumes on the cadence the engine asked for; past it the delay
// doubles from the retry cadence up to the ceiling, so a task that never converges
// cannot spend a wake every half minute. Zero means "use the engine's own cadence".
func wakeFailureBackoff(rounds int32) time.Duration {
	if rounds <= wakeFailureStreak {
		return 0
	}
	delay := retryWake
	for round := int32(wakeFailureStreak + 1); round < rounds; round++ {
		if delay >= wakeFailureCeiling/2 {
			return wakeFailureCeiling
		}
		delay *= 2
	}
	return delay
}

// Name identifies the runner in logs.
func (*Runner) Name() string {
	return "qualitysession"
}

// Run drives the loop until ctx is cancelled, then waits for in-flight wakes.
func (r *Runner) Run(ctx context.Context) {
	ticker := time.NewTicker(r.tick)
	defer ticker.Stop()
	for {
		r.runOnce(ctx)
		select {
		case <-ctx.Done():
			r.wg.Wait()
			return
		case <-ticker.C:
		}
	}
}

// runOnce sweeps stale leases on the first pass, then claims due sessions while the
// workspace allows the runner and the worker pool has room.
func (r *Runner) runOnce(ctx context.Context) {
	now := r.now()
	r.pruneWakeFailures(now)
	if !r.swept {
		r.swept = true
		if reset, err := r.store.ResetStaleQualityAgentSessionLeases(ctx, now, restartLimit); err != nil {
			slog.Error("failed to reset stale quality agent session leases", log.WithError(err))
		} else if reset > 0 {
			slog.Info("recovered quality agent sessions after a restart", slog.Int64("sessions", reset))
		}
	}
	settings, err := r.loadSettings(ctx)
	if err != nil {
		slog.Error("failed to load data quality settings for the session runner", log.WithError(err))
		return
	}
	if !settings.AgentRunnerEnabled {
		return
	}
	if !r.escalatedRestartLimits {
		r.escalatedRestartLimits = true
		r.escalateRestartLimits(ctx)
	}
	// Model wakes are bounded by the workspace hard cap; deterministic reviews get
	// their own review slots, so a healthy backlog does not wait behind model calls.
	slots := dataquality.MaxAgentRunnerConcurrentSessions + reviewConcurrency - int(r.inFlight.Load())
	if slots <= 0 {
		return
	}
	sessions, err := r.store.ClaimDueQualityAgentSessions(ctx, now, claimLease, slots)
	if err != nil {
		slog.Error("failed to claim quality agent sessions", log.WithError(err))
		return
	}
	for _, session := range sessions {
		r.inFlight.Add(1)
		r.wg.Add(1)
		go func(session *store.QualityAgentSessionMessage) {
			defer r.wg.Done()
			defer r.inFlight.Add(-1)
			r.host(ctx, session, settings)
		}(session)
	}
}

// host runs one wake of one claimed session and persists its outcome.
func (r *Runner) host(ctx context.Context, session *store.QualityAgentSessionMessage, settings dataquality.Settings) {
	// The claim already stamped the session STARTING; the ticker covers the whole
	// claimed window, including the scope and budget checks.
	stopHeartbeat := r.startActivityHeartbeat(ctx, session)
	defer stopHeartbeat()
	isCollab := isCollabSession(session)
	var agent *store.QualityAgentMessage
	if isCollab {
		loaded, loadErr := r.collabAgent(ctx, session)
		if loadErr != nil {
			r.block(ctx, session, "internal-error", "the session's agent could not be read",
				ptrTime(r.now().Add(retryWake)))
			return
		}
		if loaded == nil {
			// A paused or disabled agent does not park the group lane: the lane has
			// no target to blame and wakes again once the agent is active.
			r.releaseSession(ctx, session, ptrTime(r.now().Add(collabIdleWake)))
			return
		}
		agent = loaded
	} else {
		blockedAgent, code, reason, next := r.scopeBlocker(ctx, session)
		if code != "" {
			r.block(ctx, session, code, reason, next)
			return
		}
		agent = blockedAgent
	}
	needsModel, err := r.engine.NeedsModel(ctx, session)
	if err != nil {
		r.block(ctx, session, "internal-error", "the session review check failed: "+err.Error(),
			ptrTime(r.now().Add(retryWake)))
		return
	}
	if !needsModel {
		if isCollab {
			// No unread group work: the group lane sleeps on its idle cadence and
			// never takes a deterministic review.
			r.releaseSession(ctx, session, ptrTime(r.now().Add(collabIdleWake)))
			return
		}
		if r.reviewInFlight.Add(1) > reviewConcurrency {
			r.reviewInFlight.Add(-1)
			if _, err := r.store.ReleaseQualityAgentSessionLease(ctx, session.ResourceID,
				ptrTime(r.now().Add(reviewRetryWake))); err != nil {
				slog.Error("failed to requeue a deterministic review over its concurrency limit",
					slog.String("session", session.ResourceID), log.WithError(err))
			}
			return
		}
		defer r.reviewInFlight.Add(-1)
		r.recordActivity(ctx, session, storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_REVIEWING)
		outcome := r.engine.Review(ctx, session)
		next := r.idleWake()
		if outcome.NextWakeAt != nil {
			next = outcome.NextWakeAt
			// Daily reviews would otherwise fall due in the same second on every
			// target: hash the target into a two-hour tail so ten thousand reviews
			// smooth out after the first day. Short retries are not jittered.
			if next.Sub(r.now()) >= 23*time.Hour {
				jittered := next.Add(reviewJitter(session.TargetGUID))
				next = &jittered
			}
		}
		if _, err := r.store.RecordQualityAgentReview(ctx, session.ResourceID, r.now(), *next); err != nil {
			slog.Warn("failed to record a deterministic review",
				slog.String("session", session.ResourceID), log.WithError(err))
		}
		return
	}
	isLead := session.Role == storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD
	// The owner lane and the group lane of one agent never run at the same time.
	// The owner goes first: a group wake yields to a due owner wake or to a lane
	// the owner already holds, and an owner wake yields briefly when a group wake
	// holds the lane. Subagent wakes take no lane.
	if isLead || isCollab {
		if isCollab {
			if r.agentLaneHeld(agent.ID) {
				r.releaseSession(ctx, session, ptrTime(r.now().Add(collabYieldWake)))
				return
			}
			leadDue, dueErr := r.store.HasDueQualityAgentLeadSession(ctx, agent.ID, r.now())
			if dueErr != nil {
				r.block(ctx, session, "internal-error", "the owner session's due state could not be read",
					ptrTime(r.now().Add(retryWake)))
				return
			}
			if leadDue {
				r.releaseSession(ctx, session, ptrTime(r.now().Add(collabYieldWake)))
				return
			}
		}
		lane := laneLead
		if isCollab {
			lane = laneCollab
		}
		if !r.acquireAgentLane(agent.ID, lane) {
			r.releaseSession(ctx, session, ptrTime(r.now().Add(collabYieldWake)))
			return
		}
		defer r.releaseAgentLane(agent.ID, lane)
	}
	concurrencyLimit := agent.MaxConcurrentSessions
	if concurrencyLimit <= 0 {
		concurrencyLimit = dataquality.DefaultAgentRunnerMaxConcurrentSessions
	}
	if concurrencyLimit < 1 {
		concurrencyLimit = 1
	}
	// The lead and the group lane each get one slot beyond the subagent budget so
	// a burst of subagent wakes cannot make the owner's question or a group room
	// wait; the lane serialization keeps the two from running together.
	if isLead || isCollab {
		concurrencyLimit++
	}
	if !r.acquireAgentSlot(agent.ID, int(concurrencyLimit)) {
		nextWake := ptrTime(r.now().Add(concurrencyRetryWake))
		if _, err := r.store.ReleaseQualityAgentSessionLease(ctx, session.ResourceID, nextWake); err != nil {
			slog.Error("failed to requeue a session over its agent concurrency limit",
				slog.String("session", session.ResourceID), log.WithError(err))
		}
		return
	}
	defer r.releaseAgentSlot(agent.ID)
	tokenLimit := agent.TokensPerHour
	if tokenLimit <= 0 {
		tokenLimit = dataquality.DefaultAgentRunnerTokensPerHour
	}
	// A person pressed "resume". The budgets still describe the hour, but the decision to run now is
	// theirs, so the marker is spent here and the wake proceeds. It is cleared immediately: one wake,
	// not a standing exemption.
	manual := session.ManualResumeAt != nil
	if manual {
		if clearErr := r.store.ClearQualityAgentSessionManualResume(ctx, session.ResourceID); clearErr != nil {
			slog.Warn("failed to clear a manual resume", slog.String("session", session.ResourceID), log.WithError(clearErr))
		}
	}
	wakeLimit := int64(agent.WakesPerHour)
	if wakeLimit <= 0 {
		wakeLimit = int64(dataquality.DefaultAgentRunnerWakesPerHour)
	}
	if isCollab {
		// The group lane has its own hourly share: at most half the agent's token
		// budget and the wake budget, counted on the group lane alone. Neither the
		// subagent four-fifths reserve nor the owner's spend blocks it.
		spent, spentErr := r.store.SumQualityAgentCollabTokensSince(ctx, session.WorkspaceID, session.AgentID, r.now().Add(-time.Hour))
		if spentErr != nil {
			r.block(ctx, session, "internal-error", "the group lane token spend could not be read",
				ptrTime(r.now().Add(retryWake)))
			return
		}
		collabTokenLimit := tokenLimit / 2
		if collabTokenLimit < 1 {
			collabTokenLimit = 1
		}
		if spent >= collabTokenLimit && !manual {
			nextWindow := r.now().Truncate(time.Hour).Add(time.Hour)
			r.block(ctx, session, "token-budget", "the group lane's hourly token share is spent", &nextWindow)
			return
		}
		wakes, wakesErr := r.store.CountQualityAgentCollabWakesSince(ctx, session.WorkspaceID, session.AgentID, r.now().Add(-time.Hour))
		if wakesErr != nil {
			r.block(ctx, session, "internal-error", "the group lane wake count could not be read",
				ptrTime(r.now().Add(retryWake)))
			return
		}
		if wakes >= wakeLimit && !manual {
			nextWindow := r.now().Truncate(time.Hour).Add(time.Hour)
			r.block(ctx, session, "wake-budget", "the group lane's hourly wake budget is spent", &nextWindow)
			return
		}
	} else {
		// A person's question and the lead's coordination are the reserve: subagents may
		// spend at most four fifths of the hourly token budget, so the lead always has a
		// fifth left to answer the owner. The lead itself is not blocked by that reserve.
		spent, spentErr := r.store.SumQualityAgentSubagentTokensSince(ctx, session.WorkspaceID, session.AgentID, r.now().Add(-time.Hour))
		if spentErr != nil {
			r.block(ctx, session, "internal-error", "the agent token spend could not be read",
				ptrTime(r.now().Add(retryWake)))
			return
		}
		if !isLead && spent >= tokenLimit*4/5 && !manual {
			nextWindow := r.now().Truncate(time.Hour).Add(time.Hour)
			r.block(ctx, session, "token-budget", "the hourly token budget reserved for the lead is spent", &nextWindow)
			return
		}
		wakes, wakesErr := r.store.CountQualityAgentSessionWakesSince(ctx, session.WorkspaceID, session.AgentID, r.now().Add(-time.Hour))
		if wakesErr != nil {
			r.block(ctx, session, "internal-error", "the agent wake count could not be read",
				ptrTime(r.now().Add(retryWake)))
			return
		}
		if !isLead && wakes >= wakeLimit && !manual {
			nextWindow := r.now().Truncate(time.Hour).Add(time.Hour)
			r.block(ctx, session, "wake-budget", "the hourly agent wake budget is spent", &nextWindow)
			return
		}
	}

	wakeCtx, cancel := context.WithTimeout(ctx, wakeDeadline)
	defer cancel()
	outcome, err := r.engine.Wake(wakeCtx, session, agentrunner.Options{
		SandboxEnabled: settings.AgentSandboxEnabled,
		FileLimits:     settings.FileLimits,
		ReportLimits:   settings.ReportLimits,
	})
	if err != nil {
		slog.Error("quality agent session wake failed",
			slog.String("session", session.ResourceID), log.WithError(err))
		r.block(ctx, session, "internal-error", "the wake failed: "+err.Error(),
			ptrTime(r.now().Add(retryWake)))
		return
	}
	progress, err := r.store.UpdateQualityAgentSessionProgress(ctx, session.ResourceID,
		&store.QualityAgentSessionWakeResult{
			WakeCountIncrement: 1,
			ProcessedSeq:       outcome.ProcessedSeq,
			EngineState:        outcome.EngineState,
			LastReviewedAt:     outcome.ReviewedAt,
		})
	if err != nil {
		slog.Error("failed to record the quality agent session progress",
			slog.String("session", session.ResourceID), log.WithError(err))
		return
	}
	// A retryable budget or infrastructure block buys one deferral, not a permanent
	// state: the wake just ran, so the session is healthy again. Without this clear, a
	// blocked session stays BLOCKED even after the window reopens, and
	// AdvanceQualityAgentSessionWake (which requires ENABLED) can no longer pull it
	// forward for a new event. The clear leaves the lease and the next wake alone: the
	// release below owns both, and a state write would leave the release with no lease.
	if !outcome.Blocked && session.State == storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED &&
		store.QualityAgentSessionBlockedCodeRetryable(session.BlockedCode) {
		if _, applied, stateErr := r.store.ClearQualityAgentSessionRetryableBlock(ctx, progress.ResourceID, progress.Revision); stateErr != nil {
			slog.Warn("failed to clear a retryable session block",
				slog.String("session", session.ResourceID), log.WithError(stateErr))
		} else if !applied {
			slog.Warn("the session changed before its retryable block could be cleared",
				slog.String("session", session.ResourceID))
		}
	}
	if outcome.Failed {
		// A failed wake is not new work. Retry on the failure backoff below instead of
		// letting the read at the end of this function treat the still-unconsumed
		// request as newly arrived: that is what turned one owner message into a chain
		// of identical wakes, each spending a whole turn budget on the same request.
		rounds := r.recordWakeFailure(session.ResourceID)
		retry := outcome.NextWakeAt
		if backoff := wakeFailureBackoff(rounds); backoff > 0 {
			at := r.now().Add(backoff)
			if retry == nil || retry.Before(at) {
				retry = &at
			}
		}
		if retry == nil {
			retry = ptrTime(r.now().Add(retryWake))
		}
		// A request or event above the wake instruction arrived while this wake ran: it is
		// genuinely new work and must not wait out the backoff the failure earned. The
		// read is anchored on the instruction's seq, not on the watermark the engine left
		// unchanged, so the request the wake failed to answer is still not mistaken for it.
		// The group lane has no input rows: its unread rooms are the queue.
		if outcome.WakeSeq > 0 && !isCollab {
			if pendingSeq, seqErr := r.store.MaxQualityAgentInputSeqAfter(ctx, session.ID, outcome.WakeSeq); seqErr != nil {
				slog.Warn("failed to read the inputs that arrived during a failed wake",
					slog.String("session", session.ResourceID), log.WithError(seqErr))
			} else if pendingSeq > 0 {
				retry = ptrTime(r.now())
			}
		}
		slog.Warn("quality agent wake failed; retrying",
			slog.String("session", session.ResourceID),
			slog.Int("round", int(rounds)),
			slog.Time("next_wake_at", retry.UTC()),
			slog.String("reason", outcome.Summary))
		if _, err := r.store.ReleaseQualityAgentSessionLease(ctx, session.ResourceID, retry); err != nil {
			slog.Error("failed to release a failed quality agent session",
				slog.String("session", session.ResourceID), log.WithError(err))
		}
		return
	}
	r.clearWakeFailure(session.ResourceID)
	if outcome.TriageComplete && !isCollab {
		// The triage analysis is done: park the queue row until its review. The session
		// stays as the target's conversation and wakes again only when something new
		// happens (a failure event, a person, or the review).
		r.parkEnrollmentAfterTriage(ctx, session)
	}
	if outcome.Blocked {
		_, parked, parkErr := r.store.UpdateQualityAgentSessionState(ctx, progress.ResourceID, progress.Revision,
			storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED,
			outcome.BlockedCode, outcome.BlockedReason, nil)
		if parkErr != nil {
			slog.Error("failed to park the quality agent session",
				slog.String("session", session.ResourceID), log.WithError(parkErr))
		} else if !parked {
			slog.Warn("the quality agent session changed before it could be parked",
				slog.String("session", session.ResourceID))
		} else if r.blocked != nil && attentionWorthy(outcome.BlockedCode) && !isCollab {
			r.blocked(ctx, session, outcome.BlockedCode, outcome.BlockedReason)
		}
		return
	}
	if isCollab {
		// The group lane's next look comes from its own unread work: a wake that left
		// relevant messages behind runs again after the minimum gap, and a caught-up
		// lane sleeps on the group idle cadence. A skip that asked for a longer retry
		// (no model configured) keeps that retry, so it cannot turn into a one-second
		// loop over unread messages the lane still cannot answer.
		nextWake := outcome.NextWakeAt
		if nextWake == nil {
			nextWake = r.collabNextWake(ctx, session, settings)
		}
		if _, err := r.store.ReleaseQualityAgentSessionLease(ctx, session.ResourceID, nextWake); err != nil {
			slog.Error("failed to release a quality agent group lane lease",
				slog.String("session", session.ResourceID), log.WithError(err))
		}
		return
	}
	next := r.idleWake()
	if outcome.NextWakeAt != nil {
		next = outcome.NextWakeAt
	}
	if outcome.TriageComplete {
		// A triaged target sleeps until its review, not on the idle cadence: otherwise
		// every DORMANT target would wake and re-triage once a day.
		review := r.triageReviewAt()
		if next == nil || review.Before(*next) {
			next = &review
		}
	}
	// A case nobody advanced is not due work, however past its time: push its next look out before the
	// merge reads it. Without this the release path merged the same stale instant into every wake and
	// the clamp turned it into one wake a minute, each of which read the same evidence and concluded
	// nothing had changed.
	if session.Kind != 2 {
		if _, deferErr := r.store.DeferQualityAgentCases(ctx, session.AgentID, r.now(), r.now().Add(unattendedCaseDelay)); deferErr != nil {
			slog.Warn("failed to defer the agent's untended cases",
				slog.String("session", session.ResourceID), log.WithError(deferErr))
		}
	}
	// A case is due work. The engine merges what it saw before the wake; this read catches a
	// case another pass opened while the wake was running, which would otherwise sleep until
	// the idle cadence. A past-due case is clamped so the three-second tick does not spin.
	if session.Kind != 2 {
		if earliest, caseErr := r.store.EarliestOpenQualityAgentCaseActionAt(ctx, session.AgentID); caseErr != nil {
			slog.Warn("failed to read the earliest open case action",
				slog.String("session", session.ResourceID), log.WithError(caseErr))
		} else if earliest != nil {
			at := earliest.UTC()
			if floor := r.now().Add(caseWakeFloor); at.Before(floor) {
				at = floor
			}
			if next == nil || at.Before(*next) {
				next = &at
			}
		}
	}
	// Only an event or question that arrived after the consumed watermark makes another
	// wake immediately due; rows the wake itself wrote must not keep the session hot.
	// The store read also skips the deferred-publication notice, which is an instruction
	// for the scheduled wake rather than newly arrived work.
	if pendingSeq, err := r.store.MaxQualityAgentInputSeqAfter(ctx, session.ID, outcome.ProcessedSeq); err == nil && pendingSeq > 0 {
		next = ptrTime(r.now())
	}
	if _, err := r.store.ReleaseQualityAgentSessionLease(ctx, session.ResourceID, next); err != nil {
		slog.Error("failed to release a quality agent session lease",
			slog.String("session", session.ResourceID), log.WithError(err))
	}
}

// recordActivity stores the phase of a wake this runner owns. It is observability: a
// failure is logged and the wake continues.
func (r *Runner) recordActivity(ctx context.Context, session *store.QualityAgentSessionMessage, state storepb.QualityAgentActivityState) {
	if session.LeaseUntil == nil {
		return
	}
	if _, err := r.store.SetQualityAgentSessionActivity(ctx, session.ResourceID, state, "", 0, r.now(), *session.LeaseUntil); err != nil {
		slog.Debug("failed to record the session activity",
			slog.String("session", session.ResourceID), log.WithError(err))
	}
}

// startActivityHeartbeat keeps a claimed session's activity fresh until the returned
// stop runs. A tick already in flight is a no-op once the lease is gone.
func (r *Runner) startActivityHeartbeat(ctx context.Context, session *store.QualityAgentSessionMessage) func() {
	if session.LeaseUntil == nil {
		return func() {}
	}
	lease := *session.LeaseUntil
	interval := r.heartbeat
	if interval <= 0 {
		interval = heartbeatInterval
	}
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				applied, err := r.store.HeartbeatQualityAgentSessionActivity(ctx, session.ResourceID, r.now(), lease)
				if err != nil {
					slog.Debug("failed to heartbeat the session activity",
						slog.String("session", session.ResourceID), log.WithError(err))
					continue
				}
				if !applied {
					// The lease was released or re-claimed: this wake no longer owns the
					// row, so stop beating instead of refreshing another wake's activity.
					return
				}
			}
		}
	}()
	return cancel
}

// escalateRestartLimits tells the lead about every session the lease sweep just
// parked on the restart limit. The lead decides whether the owner has to hear it.
func (r *Runner) escalateRestartLimits(ctx context.Context) {
	if r.blocked == nil {
		return
	}
	sessions, err := r.store.ListQualityAgentSessionsByBlockedCode(ctx, "restart-limit", restartEscalationLimit)
	if err != nil {
		slog.Error("failed to read the restart-limit sessions", log.WithError(err))
		return
	}
	for _, session := range sessions {
		// The group lane has no lead to report to; a restart-limit park on it stays
		// a local state a person can inspect.
		if isCollabSession(session) {
			continue
		}
		agent, err := r.store.GetQualityAgentByID(ctx, session.AgentID)
		if err != nil || agent == nil || agent.State != store.QualityAgentStateActive {
			continue
		}
		r.blocked(ctx, session, "restart-limit", session.BlockedReason)
	}
}

// collabAgent loads the agent the group lane runs for. A paused, disabled or
// missing agent returns nil without an error: the group lane releases its lease
// and looks again later instead of parking for a person.
func (r *Runner) collabAgent(ctx context.Context, session *store.QualityAgentSessionMessage) (*store.QualityAgentMessage, error) {
	agent, err := r.store.GetQualityAgentByID(ctx, session.AgentID)
	if err != nil {
		return nil, err
	}
	if agent == nil || agent.State != store.QualityAgentStateActive {
		return nil, nil
	}
	return agent, nil
}

// collabNextWake schedules the group lane's next look: the fast gap while
// relevant unread work remains, or the group idle cadence once it is caught up.
func (r *Runner) collabNextWake(ctx context.Context, session *store.QualityAgentSessionMessage, settings dataquality.Settings) *time.Time {
	hasWork, err := r.store.HasQualityAgentUnreadGroupWork(ctx, session.AgentID, settings.FeishuGuestReadOnly)
	if err != nil {
		slog.Warn("failed to read the group lane's unread work",
			slog.String("session", session.ResourceID), log.WithError(err))
		return ptrTime(r.now().Add(collabIdleWake))
	}
	if hasWork {
		return ptrTime(r.now().Add(minSessionGap))
	}
	return ptrTime(r.now().Add(collabIdleWake))
}

// releaseSession hands a claimed session back to the queue for a later look
// without parking it.
func (r *Runner) releaseSession(ctx context.Context, session *store.QualityAgentSessionMessage, nextWake *time.Time) {
	if _, err := r.store.ReleaseQualityAgentSessionLease(ctx, session.ResourceID, nextWake); err != nil {
		slog.Error("failed to release a quality agent session lease",
			slog.String("session", session.ResourceID), log.WithError(err))
	}
}

// scopeBlocker reports why a session may not run any more, or "" when it is in scope,
// together with the agent the session runs for.
func (r *Runner) scopeBlocker(ctx context.Context, session *store.QualityAgentSessionMessage) (*store.QualityAgentMessage, string, string, *time.Time) {
	agent, err := r.store.GetQualityAgentByID(ctx, session.AgentID)
	if err != nil {
		return nil, "internal-error", "the session's agent could not be read", ptrTime(r.now().Add(retryWake))
	}
	if agent == nil || agent.State == store.QualityAgentStateDisabled {
		return nil, "agent-disabled", "the session's agent is disabled", nil
	}
	if session.Kind == 2 {
		// The front-office conversation is read-only and may run while the agent is a
		// draft or paused; only a disabled agent (terminal) stops answering.
		return agent, "", "", nil
	}
	if agent.State != store.QualityAgentStateActive {
		return nil, "agent-disabled", "the session's agent is not active", nil
	}
	if session.DatabaseRef == "" {
		return agent, "out-of-scope", "the session's database is no longer in the agent's scope", nil
	}
	databases, err := r.store.ListQualityAgentDatabases(ctx, session.AgentID)
	if err != nil {
		return agent, "internal-error", "the agent's scope could not be read", ptrTime(r.now().Add(retryWake))
	}
	if !slices.Contains(databases, session.DatabaseRef) {
		return agent, "out-of-scope", "the session's database is no longer in the agent's scope", nil
	}
	return agent, "", "", nil
}

// block parks a session before or instead of a wake, keeping the transcript for a person
// to inspect. A retryable block sets the next wake; a needs-human one leaves it empty.
func (r *Runner) block(ctx context.Context, session *store.QualityAgentSessionMessage, code, reason string, nextWake *time.Time) {
	_, parked, err := r.store.UpdateQualityAgentSessionState(ctx, session.ResourceID, session.Revision,
		storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED, code, reason, nextWake)
	if err != nil {
		slog.Error("failed to park the quality agent session",
			slog.String("session", session.ResourceID), log.WithError(err))
	} else if !parked {
		slog.Warn("the quality agent session changed before it could be parked",
			slog.String("session", session.ResourceID))
	} else if r.blocked != nil && attentionWorthy(code) && !isCollabSession(session) {
		r.blocked(ctx, session, code, reason)
	}
}

// attentionWorthy reports whether a blocked code needs a person rather than the next
// retry. Retryable budget/concurrency codes and runner-managed scope
// or disabled-agent parks stay silent.
func attentionWorthy(code string) bool {
	if store.QualityAgentSessionBlockedCodeRetryable(code) {
		return false
	}
	switch code {
	case "out-of-scope", "agent-disabled":
		return false
	default:
		return true
	}
}

// parkEnrollmentAfterTriage marks the target's queue row dormant until its review. A
// failure to update the queue row must not fail the wake: the transcript is already
// recorded and the next review tick retries the queue side.
func (r *Runner) parkEnrollmentAfterTriage(ctx context.Context, session *store.QualityAgentSessionMessage) {
	enrollment, err := r.store.GetQualityAgentEnrollmentByTarget(ctx, session.WorkspaceID, session.AgentID, session.TargetGUID)
	if err != nil {
		slog.Warn("failed to read the enrollment of a triaged session",
			slog.String("session", session.ResourceID), log.WithError(err))
		return
	}
	if enrollment == nil {
		return
	}
	nextReview := r.triageReviewAt()
	if _, applied, err := r.store.UpdateQualityAgentEnrollmentAfterTriage(ctx, enrollment.ResourceID, nextReview); err != nil {
		slog.Warn("failed to park a triaged enrollment",
			slog.String("enrollment", enrollment.ResourceID), log.WithError(err))
	} else if !applied {
		slog.Debug("the enrollment changed before it could be parked",
			slog.String("enrollment", enrollment.ResourceID))
	}
}

// triageReviewAt is when a triaged target is looked at again.
func (r *Runner) triageReviewAt() time.Time {
	return r.now().Add(time.Duration(dataquality.DefaultAgentRunnerDormantReviewDays) * 24 * time.Hour)
}

// idleWake is the cadence a session sleeps on when nothing asks for an earlier wake.
func (r *Runner) idleWake() *time.Time {
	return ptrTime(r.now().Add(time.Duration(dataquality.DefaultAgentRunnerIdleWakeSeconds) * time.Second))
}

func ptrTime(value time.Time) *time.Time { return &value }

// reviewJitter spreads a target's daily review over two hours. It is derived from the
// target, so the same target keeps its slot across restarts.
func reviewJitter(targetGUID string) time.Duration {
	hash := fnv.New64a()
	_, _ = hash.Write([]byte(targetGUID))
	return time.Duration(hash.Sum64() % uint64(2*time.Hour))
}
