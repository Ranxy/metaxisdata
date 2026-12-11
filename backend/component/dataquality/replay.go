package dataquality

import (
	"fmt"
	"slices"
	"time"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// ReplayWindow bounds how many recent executions a replay re-judges. The point of a replay is to
// notice that a change turns a red run green, and the newest runs are the ones a person remembers;
// a longer window costs a read per execution and cannot prove more.

const ReplayWindow = 20

// Replay is what re-judging a check's recent executions under a new definition concluded.
type Replay struct {
	// Available reports that at least one recent execution could be re-judged. False means the
	// change is unverifiable: no run recorded an observation, so nothing here can tell whether the
	// change would hide a red, and an unverifiable change is a proposal rather than a write.
	Available bool
	// Considered counts the executions that were re-judged.
	Considered int
	// Loosened names the executions that would stop failing under the new definition. It is the
	// whole point of the exercise: a change is only safe if it leaves every red run red.
	Loosened []string
	// Unjudged counts the executions the proposed definition could not judge. For a learned
	// baseline that means the history before that run was shorter than the minimum: a change that
	// judged nothing proved nothing, so an all-unjudged replay is not available evidence.
	Unjudged int
}

// ReplayRequest is the evidence one replay needs: the definition being proposed, the
// definition the recorded runs were judged under, and the policy a learned bound falls
// back to. The current definition is separate because a proposal that measures
// something else has no comparable history at all.
type ReplayRequest struct {
	RuleType storepb.QualityRuleType
	// Proposed is the definition under test.
	Proposed *storepb.QualityRuleConfig
	// Current is the definition the recorded runs were judged under, and CurrentRevision
	// the revision they belong to. A nil Current means the caller cannot prove the
	// measurement did not change.
	Current         *storepb.QualityRuleConfig
	CurrentRevision int32
	Executions      []*store.QualityExecutionMessage
	// BaselineDefaults is the workspace policy a learned bound inherits.
	BaselineDefaults BaselineDefaults
}

// ReplayRule re-judges the recent executions of a check under a proposed definition.
//
// The comparison is between verdicts, not between numbers: what matters is whether a run that
// failed would now pass, and the only honest way to know is to judge it again with the same
// observation. The evaluator is pure, so this needs no connection and no model — the observation is
// the row the execution recorded.
func ReplayRule(request ReplayRequest) Replay {
	replay := Replay{}
	config := request.Proposed
	if config == nil {
		return replay
	}
	rule := RuleSnapshot{Type: request.RuleType, Config: config}
	learned := baselineModeActive(config)
	// A learned bound only exists for one measurement. A proposal that changes what the
	// check measures cannot be verified by any stored run, so it is not evidence: the
	// gate reads Available, and an unverified change must not pass it.
	if learned && request.Current != nil && !SameMeasurement(request.Current, config) {
		return replay
	}
	// A learned bound only exists after the observations that preceded it, so the series is walked
	// forward: each run is judged against the history before it, never against the whole window.
	// The caller's order is not part of the contract, so the walk sorts explicitly.
	runs := make([]*store.QualityExecutionMessage, 0, len(request.Executions))
	for _, execution := range request.Executions {
		// A run judged under another revision may have measured something else; the
		// runtime only reads its own measurement's history, so the replay must not read
		// a wider one and report a verdict the check would never produce.
		if learned && execution.RuleRevision != request.CurrentRevision {
			continue
		}
		runs = append(runs, execution)
	}
	slices.SortStableFunc(runs, func(left, right *store.QualityExecutionMessage) int {
		return left.StartedAt.Compare(right.StartedAt)
	})
	// history holds the runs already walked, which are exactly the observations a later run could
	// have learned from.
	history := make([]*store.QualityExecutionMessage, 0, len(runs))
	for _, execution := range runs {
		observation, ok := ReplayObservation(execution)
		if !ok {
			continue
		}
		replay.Considered++
		if learned {
			observation.BaselineStats = replayBaselineStats(request.RuleType, config,
				request.BaselineDefaults, history, execution.StartedAt)
		}
		status := Evaluate(rule, observation, time.Time{}).Status
		if learned && status == storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED {
			replay.Unjudged++
		}
		history = append(history, execution)
		if !loosensVerdict(execution.Status, status) {
			continue
		}
		// The refusal is prose a model reads and may repeat: cite the run by its
		// public number, not by the row-id resource name.
		replay.Loosened = append(replay.Loosened, fmt.Sprintf("#%d", execution.Number))
	}
	// A proposal that learned no bound anywhere judged nothing, so it proves nothing; reporting it
	// as available evidence would let an unverified change pass the gate.
	replay.Available = replay.Considered > 0 && replay.Unjudged < replay.Considered
	return replay
}

// replayBaselineStats derives the bound a replayed run would have judged with, from the observations
// that preceded it. The window, the minimum sample count and the sensitivity are the proposed
// definition's own, so this is the policy the check would have run under, not today's.
func replayBaselineStats(ruleType storepb.QualityRuleType, config *storepb.QualityRuleConfig, defaults BaselineDefaults, history []*store.QualityExecutionMessage, at time.Time) *BaselineStats {
	options := NormalizeBaselineOptions(config, defaults)
	options.Now = at
	start, _ := options.Window()
	if reset := config.GetBaseline().GetResetAfterUnixMs(); reset > 0 {
		if resetAt := time.UnixMilli(reset); resetAt.After(start) {
			start = resetAt
		}
	}
	samples := make([]BaselineSample, 0, len(history))
	for _, prior := range history {
		// A sampled run is kept, for the reason the runner's query keeps it: how much of
		// the relation a check reads is part of its definition. A truncated run measured
		// less than the check asked for, so it is not comparable.
		if prior.Truncated || prior.StartedAt.Before(start) {
			continue
		}
		samples = append(samples, BaselineSample{
			Observed:   prior.ObservedValue,
			FailedRows: prior.FailedRows,
			TotalRows:  prior.TotalRows,
		})
	}
	stats, ok := BaselineFromHistory(ruleType, config, samples, options)
	if !ok {
		return nil
	}
	return &stats
}

// ReplayObservation rebuilds the observation one stored execution recorded, so the evaluator can
// judge it again. It reports false for a run that recorded no observation: an ERROR or a SKIPPED
// execution has nothing to re-judge, and inventing a value would manufacture a verdict.
func ReplayObservation(execution *store.QualityExecutionMessage) (Observation, bool) {
	if execution == nil || execution.State != storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED {
		return Observation{}, false
	}
	switch execution.Status {
	case storepb.QualityStatus_QUALITY_STATUS_PASS,
		storepb.QualityStatus_QUALITY_STATUS_WARN,
		storepb.QualityStatus_QUALITY_STATUS_FAIL,
		storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED:
	case storepb.QualityStatus_QUALITY_STATUS_UNSPECIFIED,
		storepb.QualityStatus_QUALITY_STATUS_ERROR,
		storepb.QualityStatus_QUALITY_STATUS_SKIPPED:
		return Observation{}, false
	default:
		// An unknown verdict is not evidence about a change either.
		return Observation{}, false
	}
	observation := Observation{
		ObservedKind: execution.ObservedKind,
		FailedRows:   execution.FailedRows,
		TotalRows:    execution.TotalRows,
		Sampled:      execution.Sampled,
		SampleRows:   execution.SampleRows,
		Baseline:     execution.BaselineValue,
	}
	if execution.ObservedValue == nil {
		// A row without an observed value is a row whose observation was NULL, which is how an empty
		// target or an aggregate over no rows is recorded.
		observation.ObservedNull = true
		return observation, true
	}
	observation.Observed = *execution.ObservedValue
	// Only the freshness judge reads the newest timestamp, and only to decide whether there was one;
	// the lag it compares is the observed value the row already holds. Marking a timestamp present
	// keeps that decision faithful without pretending to know the instant, and every other judge
	// ignores the field.
	present := time.Time{}
	observation.MaxTimestamp = &present
	return observation, true
}

// HasReplayableExecution reports whether any of these runs can be re-judged, which is what makes a
// criterion change checkable at all. It answers the dossier's question - "can this target verify
// such a change?" - and it is a property of the history, not of the change: the verb replays the
// change itself.
func HasReplayableExecution(executions []*store.QualityExecutionMessage) bool {
	for _, execution := range executions {
		if _, ok := ReplayObservation(execution); ok {
			return true
		}
	}
	return false
}

// loosensVerdict reports whether a re-judged verdict is less alarming than the recorded one. A run
// that failed and now passes is the case that must be refused; so is a run that reached no verdict
// and now looks green, because "no verdict" is not a pass.
func loosensVerdict(recorded, replayed storepb.QualityStatus) bool {
	if replayed != storepb.QualityStatus_QUALITY_STATUS_PASS {
		return false
	}
	switch recorded {
	case storepb.QualityStatus_QUALITY_STATUS_FAIL,
		storepb.QualityStatus_QUALITY_STATUS_WARN,
		storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED:
		return true
	case storepb.QualityStatus_QUALITY_STATUS_PASS,
		storepb.QualityStatus_QUALITY_STATUS_UNSPECIFIED,
		storepb.QualityStatus_QUALITY_STATUS_ERROR,
		storepb.QualityStatus_QUALITY_STATUS_SKIPPED:
		return false
	default:
		return false
	}
}
