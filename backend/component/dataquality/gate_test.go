package dataquality

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const gateTarget = "1;shop;;orders"

// gateNow is a fixed instant so a case never depends on the clock.
var gateNow = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

// gateRule is a blocking rule of one target, at the given revision and state.
func gateRule(id int64, revision int32, enforcement storepb.QualityRuleEnforcement) *store.QualityRuleMessage {
	return &store.QualityRuleMessage{
		ID:          id,
		ResourceID:  "rule",
		Title:       "rule",
		TargetGUID:  gateTarget,
		TargetType:  storepb.MetaType_TABLE,
		Revision:    revision,
		State:       storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED,
		Enforcement: enforcement,
	}
}

// gateRun is one completed execution of a rule revision, finished ageMinutes ago.
func gateRun(ruleID int64, revision int32, status storepb.QualityStatus, ageMinutes int) *store.QualityExecutionMessage {
	return &store.QualityExecutionMessage{
		ID:           ruleID * 10,
		RuleID:       ruleID,
		RuleRevision: revision,
		TargetGUID:   gateTarget,
		TargetType:   storepb.MetaType_TABLE,
		State:        storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED,
		Status:       status,
		StartedAt:    gateNow.Add(-time.Duration(ageMinutes) * time.Minute),
		FinishedAt:   gateNow.Add(-time.Duration(ageMinutes) * time.Minute),
	}
}

// gateTargets is the single target most cases ask about.
func gateTargets() []GateTarget {
	return []GateTarget{{GUID: gateTarget, MetaType: storepb.MetaType_TABLE}}
}

// gateOptions is a gate that accepts a result up to an hour old.
func gateOptions(maxAge time.Duration) GateOptions {
	return GateOptions{MaxAge: maxAge, Now: gateNow}
}

// latestByRule keys the executions the way Store.ListLatestQualityExecutions does.
func latestByRule(executions ...*store.QualityExecutionMessage) map[int64]*store.QualityExecutionMessage {
	latest := make(map[int64]*store.QualityExecutionMessage, len(executions))
	for _, execution := range executions {
		latest[execution.RuleID] = execution
	}
	return latest
}

func TestAGateBlocksOnAFailingBlocker(t *testing.T) {
	t.Parallel()

	enforce := storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK
	verdict, checks := EvaluateGate(
		gateTargets(),
		[]*store.QualityRuleMessage{gateRule(1, 1, enforce)},
		latestByRule(gateRun(1, 1, storepb.QualityStatus_QUALITY_STATUS_FAIL, 5)),
		gateOptions(time.Hour),
	)

	require.Equal(t, GateVerdictBlocked, verdict)
	require.Len(t, checks, 1)
	assert.Equal(t, GateCheckFail, checks[0].Outcome)
	assert.False(t, checks[0].Stale)
}

// The whole point of the feature: a rule that is not marked blocking can fail all
// day and the gate still passes, because its owner chose not to enforce it.
func TestAWarnOnlyRuleNeverBlocksTheGate(t *testing.T) {
	t.Parallel()

	warnOnly := storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_WARN_ONLY
	blocking := storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK
	verdict, checks := EvaluateGate(
		gateTargets(),
		[]*store.QualityRuleMessage{
			gateRule(1, 1, warnOnly),
			gateRule(2, 1, blocking),
		},
		latestByRule(
			gateRun(1, 1, storepb.QualityStatus_QUALITY_STATUS_FAIL, 5),
			gateRun(2, 1, storepb.QualityStatus_QUALITY_STATUS_PASS, 5),
		),
		gateOptions(time.Hour),
	)

	require.Equal(t, GateVerdictPassed, verdict)
	// The failing warn-only rule is not even reported: the gate answers about
	// enforcement, not about every check.
	require.Len(t, checks, 1)
	assert.Equal(t, int64(2), checks[0].Rule.ID)
}

// A rule written before enforcement existed reads as zero, which must mean "warn
// only". This is the case that would turn an upgrade into an outage.
func TestAnUnspecifiedEnforcementReadsAsWarnOnly(t *testing.T) {
	t.Parallel()

	rule := gateRule(1, 1, storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_UNSPECIFIED)
	verdict, checks := EvaluateGate(
		gateTargets(),
		[]*store.QualityRuleMessage{rule},
		latestByRule(gateRun(1, 1, storepb.QualityStatus_QUALITY_STATUS_FAIL, 5)),
		gateOptions(time.Hour),
	)

	require.Equal(t, GateVerdictUndecided, verdict)
	assert.Empty(t, checks)
	assert.Equal(t, storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_WARN_ONLY, Enforcement(rule))
}

func TestGateCheckOutcomes(t *testing.T) {
	t.Parallel()

	blocking := storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK
	cases := []struct {
		name        string
		status      storepb.QualityStatus
		ageMinutes  int
		maxAge      time.Duration
		wantOutcome GateCheckOutcome
		wantStale   bool
	}{
		{
			name:   "a fresh pass decides",
			status: storepb.QualityStatus_QUALITY_STATUS_PASS, ageMinutes: 5,
			wantOutcome: GateCheckPass,
		},
		{
			// WARN is inside the fail bounds, so it is announced and not enforced.
			name:   "a fresh warn does not block",
			status: storepb.QualityStatus_QUALITY_STATUS_WARN, ageMinutes: 5,
			wantOutcome: GateCheckPass,
		},
		{
			name:   "a stale pass stops deciding",
			status: storepb.QualityStatus_QUALITY_STATUS_PASS, ageMinutes: 120,
			wantOutcome: GateCheckUndecided, wantStale: true,
		},
		{
			// The asymmetry the design rests on: only a newer result replaces a
			// failure, never the passage of time.
			name:   "a stale fail still blocks",
			status: storepb.QualityStatus_QUALITY_STATUS_FAIL, ageMinutes: 120,
			wantOutcome: GateCheckFail, wantStale: true,
		},
		{
			name:   "an error decides nothing",
			status: storepb.QualityStatus_QUALITY_STATUS_ERROR, ageMinutes: 5,
			wantOutcome: GateCheckUndecided,
		},
		{
			name:   "a skipped run decides nothing",
			status: storepb.QualityStatus_QUALITY_STATUS_SKIPPED, ageMinutes: 5,
			wantOutcome: GateCheckUndecided,
		},
		{
			name:   "an unevaluated run decides nothing",
			status: storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, ageMinutes: 5,
			wantOutcome: GateCheckUndecided,
		},
		{
			name:   "a pass never expires when no age is given",
			status: storepb.QualityStatus_QUALITY_STATUS_PASS, ageMinutes: 60 * 24 * 30,
			maxAge: -1, wantOutcome: GateCheckPass,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			maxAge := time.Hour
			if testCase.maxAge < 0 {
				maxAge = 0
			}
			_, checks := EvaluateGate(
				gateTargets(),
				[]*store.QualityRuleMessage{gateRule(1, 1, blocking)},
				latestByRule(gateRun(1, 1, testCase.status, testCase.ageMinutes)),
				gateOptions(maxAge),
			)

			require.Len(t, checks, 1)
			assert.Equal(t, testCase.wantOutcome, checks[0].Outcome)
			assert.Equal(t, testCase.wantStale, checks[0].Stale)
		})
	}
}

// A check that never completed a run has nothing to say. It must not be reported
// as passing, and it must not block either: the run has not happened yet.
func TestABlockingCheckThatNeverRanIsUndecided(t *testing.T) {
	t.Parallel()

	verdict, checks := EvaluateGate(
		gateTargets(),
		[]*store.QualityRuleMessage{gateRule(1, 1, storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK)},
		nil,
		gateOptions(time.Hour),
	)

	require.Equal(t, GateVerdictUndecided, verdict)
	require.Len(t, checks, 1)
	assert.Equal(t, GateCheckUndecided, checks[0].Outcome)
	assert.Nil(t, checks[0].Execution)
}

// Editing the thresholds makes the previous result answer a different question. A
// pass then has to be re-earned; a failure stands until something rechecks it.
func TestAResultForAnOlderRevisionIsStale(t *testing.T) {
	t.Parallel()

	blocking := storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK
	t.Run("a pass for an older revision stops deciding", func(t *testing.T) {
		t.Parallel()

		verdict, checks := EvaluateGate(
			gateTargets(),
			[]*store.QualityRuleMessage{gateRule(1, 2, blocking)},
			latestByRule(gateRun(1, 1, storepb.QualityStatus_QUALITY_STATUS_PASS, 5)),
			gateOptions(time.Hour),
		)

		require.Equal(t, GateVerdictUndecided, verdict)
		require.Len(t, checks, 1)
		assert.True(t, checks[0].Stale)
		assert.Equal(t, GateCheckUndecided, checks[0].Outcome)
	})
	t.Run("a result for the current revision is not stale", func(t *testing.T) {
		t.Parallel()

		verdict, checks := EvaluateGate(
			gateTargets(),
			[]*store.QualityRuleMessage{gateRule(1, 2, blocking)},
			latestByRule(gateRun(1, 2, storepb.QualityStatus_QUALITY_STATUS_PASS, 5)),
			gateOptions(time.Hour),
		)

		require.Equal(t, GateVerdictPassed, verdict)
		require.Len(t, checks, 1)
		assert.False(t, checks[0].Stale)
		assert.Equal(t, GateCheckPass, checks[0].Outcome)
	})
	t.Run("a fail for an older revision still blocks", func(t *testing.T) {
		t.Parallel()

		verdict, checks := EvaluateGate(
			gateTargets(),
			[]*store.QualityRuleMessage{gateRule(1, 2, blocking)},
			latestByRule(gateRun(1, 1, storepb.QualityStatus_QUALITY_STATUS_FAIL, 5)),
			gateOptions(time.Hour),
		)

		require.Equal(t, GateVerdictBlocked, verdict)
		require.Len(t, checks, 1)
		assert.True(t, checks[0].Stale)
		assert.Equal(t, GateCheckFail, checks[0].Outcome)
	})
	// An age limit of zero turns off expiry, and must not turn off the revision
	// check with it: those are two different reasons to distrust a result.
	t.Run("an unlimited age still distrusts an older revision", func(t *testing.T) {
		t.Parallel()

		verdict, _ := EvaluateGate(
			gateTargets(),
			[]*store.QualityRuleMessage{gateRule(1, 2, blocking)},
			latestByRule(gateRun(1, 1, storepb.QualityStatus_QUALITY_STATUS_PASS, 5)),
			gateOptions(0),
		)

		require.Equal(t, GateVerdictUndecided, verdict)
	})
}

// A paused blocker is the case that silently disables a gate: the rule still looks
// configured, but nothing is running. It has to read as undecided, not as absent.
func TestAPausedBlockingCheckIsUndecided(t *testing.T) {
	t.Parallel()

	rule := gateRule(1, 1, storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK)
	rule.State = storepb.QualityRuleState_QUALITY_RULE_STATE_PAUSED
	verdict, checks := EvaluateGate(
		gateTargets(),
		[]*store.QualityRuleMessage{rule},
		latestByRule(gateRun(1, 1, storepb.QualityStatus_QUALITY_STATUS_PASS, 5)),
		gateOptions(time.Hour),
	)

	require.Equal(t, GateVerdictUndecided, verdict)
	require.Len(t, checks, 1)
	assert.True(t, checks[0].Paused)
	assert.Equal(t, GateCheckUndecided, checks[0].Outcome)
}

// An ungated target has not passed: nothing was asked, so nothing was answered.
func TestATargetWithNoBlockingCheckIsUndecided(t *testing.T) {
	t.Parallel()

	verdict, checks := EvaluateGate(gateTargets(), nil, nil, gateOptions(time.Hour))

	require.Equal(t, GateVerdictUndecided, verdict)
	assert.Empty(t, checks)
}

// The verdict takes the worst news across every requested target, and the checks
// come back in a stable order so two runs of the same state read the same.
func TestTheVerdictIsTheWorstNewsAcrossTargets(t *testing.T) {
	t.Parallel()

	blocking := storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK
	other := gateRule(2, 1, blocking)
	other.TargetGUID = "1;shop;;customers"
	rules := []*store.QualityRuleMessage{
		other,
		gateRule(1, 1, blocking),
	}
	executions := latestByRule(
		gateRun(1, 1, storepb.QualityStatus_QUALITY_STATUS_PASS, 5),
		gateRun(2, 1, storepb.QualityStatus_QUALITY_STATUS_FAIL, 5),
	)
	// Each execution carries the target it judged, so the second one has to name the
	// table the second rule watches.
	executions[2].TargetGUID = other.TargetGUID

	targets := []GateTarget{
		{GUID: gateTarget, MetaType: storepb.MetaType_TABLE},
		{GUID: "1;shop;;customers", MetaType: storepb.MetaType_TABLE},
	}
	verdict, checks := EvaluateGate(targets, rules, executions, gateOptions(time.Hour))

	require.Equal(t, GateVerdictBlocked, verdict)
	require.Len(t, checks, 2)
	assert.Equal(t, "1;shop;;customers", checks[0].Rule.TargetGUID)
	assert.Equal(t, gateTarget, checks[1].Rule.TargetGUID)
}

// An undecided check outranks a pass but never a failure: one blocked target is
// enough, and the answer has to stay blocked while another check is merely unsure.
func TestAFailureOutranksAnUndecidedCheck(t *testing.T) {
	t.Parallel()

	blocking := storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK
	verdict, _ := EvaluateGate(
		gateTargets(),
		[]*store.QualityRuleMessage{gateRule(1, 1, blocking), gateRule(2, 1, blocking)},
		latestByRule(
			gateRun(1, 1, storepb.QualityStatus_QUALITY_STATUS_ERROR, 5),
			gateRun(2, 1, storepb.QualityStatus_QUALITY_STATUS_FAIL, 5),
		),
		gateOptions(time.Hour),
	)

	require.Equal(t, GateVerdictBlocked, verdict)
}

// One ungated target in a batch is enough to make the whole answer undecided: the
// neighbours' passes say nothing about a table nobody watches.
func TestAnUngatedTargetMakesTheWholeGateUndecided(t *testing.T) {
	t.Parallel()

	blocking := storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK
	ungated := "1;shop;;customers"
	verdict, checks := EvaluateGate(
		[]GateTarget{
			{GUID: gateTarget, MetaType: storepb.MetaType_TABLE},
			{GUID: ungated, MetaType: storepb.MetaType_TABLE},
		},
		[]*store.QualityRuleMessage{gateRule(1, 1, blocking)},
		latestByRule(gateRun(1, 1, storepb.QualityStatus_QUALITY_STATUS_PASS, 5)),
		gateOptions(time.Hour),
	)

	require.Equal(t, GateVerdictUndecided, verdict)
	require.Len(t, checks, 1)
	assert.Equal(t, GateCheckPass, checks[0].Outcome)
}

// Moving a check to another table keeps its history, and that history is about the
// old table. Reporting the pre-move failure against the new one would block a table
// nothing has looked at; reporting the pre-move pass would vouch for unread data.
func TestEvidenceFromAnotherTargetIsNotEvidence(t *testing.T) {
	t.Parallel()

	blocking := storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK
	moved := gateRule(1, 1, blocking)
	oldRun := gateRun(1, 1, storepb.QualityStatus_QUALITY_STATUS_FAIL, 5)
	oldRun.TargetGUID = "1;shop;;archive"

	verdict, checks := EvaluateGate(
		gateTargets(),
		[]*store.QualityRuleMessage{moved},
		latestByRule(oldRun),
		gateOptions(time.Hour),
	)

	require.Equal(t, GateVerdictUndecided, verdict)
	require.Len(t, checks, 1)
	assert.Nil(t, checks[0].Execution, "a result about another table is not evidence")
	assert.Equal(t, GateCheckUndecided, checks[0].Outcome)
}

// Nothing asked about is not the same as everything passing, even though the RPC
// refuses the empty request: the decision function has to hold on its own.
func TestNoTargetsIsUndecided(t *testing.T) {
	t.Parallel()

	verdict, checks := EvaluateGate(nil, nil, nil, gateOptions(time.Hour))

	require.Equal(t, GateVerdictUndecided, verdict)
	assert.Empty(t, checks)
}
