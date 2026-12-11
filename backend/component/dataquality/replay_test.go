package dataquality

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// replayRule is the replay under test, proposing config against the same definition it
// is compared with, which is what a threshold-only change is.
func replayProposal(ruleType storepb.QualityRuleType, config *storepb.QualityRuleConfig, executions []*store.QualityExecutionMessage) Replay {
	return ReplayRule(ReplayRequest{
		RuleType:   ruleType,
		Proposed:   config,
		Current:    config,
		Executions: executions,
	})
}

// completedRun is one judged execution, as the runner recorded it: a check over rows records the
// value it measured, and one that found nothing to judge records none.
func completedRun(id int64, status storepb.QualityStatus, observed float64, observe bool) *store.QualityExecutionMessage {
	execution := &store.QualityExecutionMessage{
		ID:        id,
		Number:    id,
		State:     storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED,
		Status:    status,
		TotalRows: 1000,
	}
	if observe {
		value := observed
		execution.ObservedValue = &value
	}
	return execution
}

// replayNullPercent is one null-percent check at one strictness, built for a replay.
func replayNullPercent(maxPercent float64, onEmpty storepb.QualityEmptyBehavior) *storepb.QualityRuleConfig {
	return &storepb.QualityRuleConfig{
		Config: &storepb.QualityRuleConfig_NullPercent{NullPercent: &storepb.NullPercentConfig{
			Column:     "email",
			MaxNullPct: &maxPercent,
		}},
		OnEmpty: onEmpty,
	}
}

// The replay is the only thing standing between a tune-level delegation and "turn the red green":
// a change that would make a failing run pass has to be found by judging the run again, and the
// cases below are the shapes that must be refused.
func TestReplayRuleRefusesAChangeThatTurnsAFailingRunIntoAPass(t *testing.T) {
	t.Parallel()

	t.Run("a looser threshold fails the replay", func(t *testing.T) {
		t.Parallel()
		strict := replayNullPercent(10, storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_NOT_EVALUATED)
		loose := replayNullPercent(80, storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_NOT_EVALUATED)
		failing := completedRun(11, storepb.QualityStatus_QUALITY_STATUS_FAIL, 50, true)
		failing.FailedRows = 500
		passing := completedRun(12, storepb.QualityStatus_QUALITY_STATUS_PASS, 2, true)
		passing.FailedRows = 20
		runs := []*store.QualityExecutionMessage{failing, passing}
		// The same runs against the strict config are what the check recorded: 50 > 10 fails.
		require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_FAIL, Evaluate(RuleSnapshot{
			Type: storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, Config: strict,
		}, Observation{FailedRows: 500, TotalRows: 1000}, timeZero()).Status,
			"the strict definition is what recorded the FAIL this run came from")

		replay := replayProposal(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, loose, runs)
		require.True(t, replay.Available)
		require.Equal(t, 2, replay.Considered)
		require.Equal(t, []string{"#11"}, replay.Loosened)
	})

	t.Run("a run that reached no verdict turning green fails the replay", func(t *testing.T) {
		t.Parallel()
		// The recorded run is an empty target that refused to pass; a definition that makes an empty
		// target pass is the "empty table scores 100" change, and it is not a repair either.
		empty := completedRun(21, storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, 0, false)
		empty.TotalRows = 0
		runs := []*store.QualityExecutionMessage{empty}
		replay := replayProposal(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
			replayNullPercent(10, storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_PASS), runs)
		require.Equal(t, []string{"#21"}, replay.Loosened)
	})

	t.Run("a freshness run replays from the lag it recorded", func(t *testing.T) {
		t.Parallel()
		loose := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Freshness{
			Freshness: &storepb.FreshnessConfig{TimestampColumn: "performed_at", MaxLagSeconds: 86400 * 30},
		}}
		runs := []*store.QualityExecutionMessage{
			completedRun(31, storepb.QualityStatus_QUALITY_STATUS_FAIL, 86400*3, true),
		}
		replay := replayProposal(storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS, loose, runs)
		require.True(t, replay.Available)
		require.Equal(t, []string{"#31"}, replay.Loosened,
			"the newest timestamp decides only whether there was one; the lag is the recorded value")
	})
}

// A change that leaves every red run red is a repair: the replay allows it, and tightening is
// never refused for turning something green.
func TestReplayRuleAllowsAChangeThatKeepsFailingRunsRed(t *testing.T) {
	t.Parallel()

	// 50% nulls: this run failed at 1% and still fails at 10%.
	stricter := replayNullPercent(1, storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_NOT_EVALUATED)
	failing := completedRun(41, storepb.QualityStatus_QUALITY_STATUS_FAIL, 5, true)
	failing.FailedRows = 500
	passing := completedRun(42, storepb.QualityStatus_QUALITY_STATUS_PASS, 0, true)
	runs := []*store.QualityExecutionMessage{failing, passing}
	replay := replayProposal(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, stricter, runs)
	require.True(t, replay.Available)
	require.Equal(t, 2, replay.Considered)
	require.Empty(t, replay.Loosened)

	// The definition that recorded the run replays to itself, which is the round trip the
	// comparison rests on: a FAIL stays a FAIL when nothing about the definition moved.
	same := replayProposal(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, replayNullPercent(10,
		storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_NOT_EVALUATED), runs)
	require.Empty(t, same.Loosened)
}

// A check with no replayable run is unverifiable rather than safe: an ERROR or a SKIPPED execution
// recorded no observation, so nothing can be re-judged and the change has to be a proposal.
func TestReplayRuleIsUnavailableWithoutAReplayableRun(t *testing.T) {
	t.Parallel()

	config := replayNullPercent(10, storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_NOT_EVALUATED)
	ruleType := storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT

	require.False(t, replayProposal(ruleType, config, nil).Available, "a never-judged check has nothing to replay")

	unfinished := completedRun(51, storepb.QualityStatus_QUALITY_STATUS_ERROR, 0, false)
	unfinished.State = storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_RUNNING
	skipped := &store.QualityExecutionMessage{
		ID: 52, State: storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED,
		Status: storepb.QualityStatus_QUALITY_STATUS_SKIPPED,
	}
	replay := replayProposal(ruleType, config, []*store.QualityExecutionMessage{unfinished, skipped})
	require.False(t, replay.Available)
	require.Zero(t, replay.Considered)

	require.False(t, replayProposal(ruleType, nil, []*store.QualityExecutionMessage{
		completedRun(53, storepb.QualityStatus_QUALITY_STATUS_PASS, 0, true),
	}).Available, "no definition, nothing to judge")
}

// The observation is rebuilt from the row alone, so every field a judge reads has to be one the row
// keeps: the value, the row counts it came from, the baseline a comparison used and whether there
// was a timestamp at all.
func TestReplayObservationRebuildsWhatTheJudgeReads(t *testing.T) {
	t.Parallel()

	baseline := 100.0
	execution := completedRun(61, storepb.QualityStatus_QUALITY_STATUS_FAIL, 40, true)
	execution.TotalRows = 400
	execution.FailedRows = 160
	execution.Sampled = true
	execution.SampleRows = 400
	execution.BaselineValue = &baseline
	execution.ObservedKind = storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_RATIO

	observation, ok := ReplayObservation(execution)
	require.True(t, ok)
	require.Equal(t, 40.0, observation.Observed)
	require.Equal(t, int64(160), observation.FailedRows)
	require.Equal(t, int64(400), observation.TotalRows)
	require.True(t, observation.Sampled)
	require.Equal(t, int64(400), observation.SampleRows)
	require.Equal(t, &baseline, observation.Baseline)
	require.False(t, observation.ObservedNull)
	require.NotNil(t, observation.MaxTimestamp, "the row held a value, so a timestamp was there to read")

	nullRun := completedRun(62, storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, 0, false)
	nullObservation, ok := ReplayObservation(nullRun)
	require.True(t, ok)
	require.True(t, nullObservation.ObservedNull)

	freshRun := completedRun(63, storepb.QualityStatus_QUALITY_STATUS_PASS, 60, true)
	freshObservation, ok := ReplayObservation(freshRun)
	require.True(t, ok)
	require.NotNil(t, freshObservation.MaxTimestamp)
}

// Every patchable field is judged by the replay, so a config the patcher can produce must be one the
// evaluator accepts: the two halves share the same rule types.
func TestReplayRuleJudgesEveryPatchableConfig(t *testing.T) {
	t.Parallel()

	config := everyValueFieldConfig()
	patched, err := PatchField(config, configFieldRangeMin, "2024-01-01T00:00:00Z")
	require.NoError(t, err)
	require.NotNil(t, patched.GetRange())

	runs := []*store.QualityExecutionMessage{completedRun(71, storepb.QualityStatus_QUALITY_STATUS_PASS, 0, true)}
	replay := replayProposal(storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE, patched, runs)
	require.True(t, replay.Available)
	require.False(t, proto.Equal(config, patched))
}

// timeZero is the instant the evaluator ignores; the judge reads the observation, not the clock.
func timeZero() (zero time.Time) { return zero }

// replayBaselineUnique is a unique check that learns its bound, as a proposed definition would.
func replayBaselineUnique() *storepb.QualityRuleConfig {
	return &storepb.QualityRuleConfig{
		Config:        &storepb.QualityRuleConfig_Unique{Unique: &storepb.UniqueConfig{Column: "email"}},
		ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
		// Three observations is the floor; the cases below need a bound to exist.
		Baseline: &storepb.QualityBaseline{MinSamples: BaselineMinSamplesFloor},
	}
}

// baselineRun is one judged execution at a known instant, so a walk-forward replay can order them.
func baselineRun(id int64, at time.Time, status storepb.QualityStatus, duplicates int64) *store.QualityExecutionMessage {
	execution := completedRun(id, status, float64(duplicates), true)
	execution.StartedAt = at
	execution.FailedRows = duplicates
	return execution
}

// TestReplayRuleWalksALearnedBaselineForward pins the ordering rule: a run can only be judged
// against the observations that preceded it, so replaying a learned baseline is a series of
// growing windows rather than one window applied backwards.
func TestReplayRuleWalksALearnedBaselineForward(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	config := replayBaselineUnique()
	// Five ordinary runs, then a spike. The first three cannot be judged (fewer than three prior
	// observations); from the fourth a bound exists, and the spike must still fail.
	var runs []*store.QualityExecutionMessage
	for i := 0; i < 5; i++ {
		runs = append(runs, baselineRun(int64(10+i), start.Add(time.Duration(i)*24*time.Hour),
			storepb.QualityStatus_QUALITY_STATUS_PASS, 1))
	}
	runs = append(runs, baselineRun(20, start.Add(5*24*time.Hour), storepb.QualityStatus_QUALITY_STATUS_FAIL, 100))

	replay := replayProposal(storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, config, runs)
	require.Equal(t, 6, replay.Considered)
	require.Equal(t, 3, replay.Unjudged, "the first three runs have no history to learn from")
	require.Empty(t, replay.Loosened, "the spike still fails under the learned bound")
	require.True(t, replay.Available)
}

// TestReplayRuleReportsALearnedBaselineAsUnverifiableWhenItJudgedNothing pins the honesty rule: a
// proposal whose history is too short for every run proves nothing, and reporting it as available
// evidence would let an unverified change pass a gate.
func TestReplayRuleReportsALearnedBaselineAsUnverifiableWhenItJudgedNothing(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	config := replayBaselineUnique()
	runs := []*store.QualityExecutionMessage{
		baselineRun(10, start, storepb.QualityStatus_QUALITY_STATUS_PASS, 1),
		baselineRun(11, start.Add(24*time.Hour), storepb.QualityStatus_QUALITY_STATUS_PASS, 1),
	}
	replay := replayProposal(storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, config, runs)
	require.Equal(t, 2, replay.Considered)
	require.Equal(t, 2, replay.Unjudged)
	require.False(t, replay.Available)
}

// TestReplayRuleKeepsASampledRunAndDropsATruncatedOne pins the comparability rule the
// runner's query applies: a run that read a bounded sample is comparable, because how
// much the check reads is part of its definition; a run cut short by a byte cap
// measured less than the check asked for, so it is not.
func TestReplayRuleKeepsASampledRunAndDropsATruncatedOne(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	config := replayBaselineUnique()
	// Three ordinary runs follow the first one, so the last run is judged exactly when
	// the first contributed a sample.
	ordinary := func() []*store.QualityExecutionMessage {
		runs := make([]*store.QualityExecutionMessage, 0, 3)
		for i := 0; i < 3; i++ {
			runs = append(runs, baselineRun(int64(11+i), start.Add(time.Duration(i+1)*24*time.Hour),
				storepb.QualityStatus_QUALITY_STATUS_PASS, 1))
		}
		return runs
	}

	t.Run("a sampled run is comparable", func(t *testing.T) {
		t.Parallel()
		first := baselineRun(10, start, storepb.QualityStatus_QUALITY_STATUS_PASS, 1)
		first.Sampled = true
		replay := replayProposal(storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, config,
			append([]*store.QualityExecutionMessage{first}, ordinary()...))
		require.Equal(t, 4, replay.Considered)
		require.Equal(t, 3, replay.Unjudged, "the sampled run is the third sample the last run needs")
	})

	t.Run("a truncated run is not", func(t *testing.T) {
		t.Parallel()
		first := baselineRun(10, start, storepb.QualityStatus_QUALITY_STATUS_PASS, 500)
		first.Truncated = true
		replay := replayProposal(storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, config,
			append([]*store.QualityExecutionMessage{first}, ordinary()...))
		require.Equal(t, 4, replay.Considered)
		require.Equal(t, 4, replay.Unjudged, "the truncated 500 never entered the bound")
	})
}

// TestReplayRuleReportsAChangedMeasurementAsUnverifiable pins the gate's honesty: a
// proposal that makes the check measure something else has no comparable history, so
// no stored run can verify it. Reporting it as verified would let exactly the change
// that needs the most scrutiny through.
func TestReplayRuleReportsAChangedMeasurementAsUnverifiable(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	current := replayBaselineUnique()
	// The proposal narrows the filter, so it measures a different set of rows.
	proposed := replayBaselineUnique()
	proposed.Filter = &storepb.QualityFilter{Clauses: []*storepb.QualityFilterClause{{
		Column: "region",
		Op:     storepb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_EQ,
		Values: []string{"emea"},
	}}}
	runs := make([]*store.QualityExecutionMessage, 0, 10)
	for i := 0; i < 10; i++ {
		runs = append(runs, baselineRun(int64(10+i), start.Add(time.Duration(i)*24*time.Hour),
			storepb.QualityStatus_QUALITY_STATUS_PASS, 1))
	}
	replay := ReplayRule(ReplayRequest{
		RuleType:        storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		Proposed:        proposed,
		Current:         current,
		CurrentRevision: 4,
		Executions:      runs,
	})
	require.False(t, replay.Available, "a different measurement has no comparable history")
	require.Empty(t, replay.Loosened)
}

// TestReplayRuleLeavesOutRunsFromAnotherRevision pins that the replay reads the same
// history the runtime would: a run judged under a revision that measured something
// else is not evidence for this definition.
func TestReplayRuleLeavesOutRunsFromAnotherRevision(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	config := replayBaselineUnique()
	runs := make([]*store.QualityExecutionMessage, 0, 6)
	for i := 0; i < 6; i++ {
		run := baselineRun(int64(10+i), start.Add(time.Duration(i)*24*time.Hour),
			storepb.QualityStatus_QUALITY_STATUS_PASS, 1)
		// Only the first four belong to the current revision.
		run.RuleRevision = 1
		if i >= 4 {
			run.RuleRevision = 2
		}
		runs = append(runs, run)
	}
	replay := ReplayRule(ReplayRequest{
		RuleType:        storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		Proposed:        config,
		Current:         config,
		CurrentRevision: 1,
		Executions:      runs,
		BaselineDefaults: BaselineDefaults{WindowDays: 14, MinSamples: 3,
			Sensitivity: storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD},
	})
	// Four runs at the current revision: the fourth is the first with three prior
	// observations, so three are unjudged, and the older-revision runs never entered
	// the count at all.
	require.Equal(t, 4, replay.Considered)
	require.Equal(t, 3, replay.Unjudged)
	require.True(t, replay.Available)
}
