package qualityrunner

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dbfactory"
	"github.com/Ranxy/metaxisdata/backend/store"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// observeRuleExecution records the per-rule funnel exactly once, right where the
// batch collects each written execution. This loop is the only place that sees
// every verdict an execution attempt produces, so buildExecutionMessage (the pure
// row mapping) must not record it too.
func (r *Runner) observeRuleExecution(execution *ruleExecution) {
	if execution == nil || execution.result == nil {
		return
	}
	ruleType := ruleExecutionType(execution)
	r.metrics.ObserveQualityRuleExecution(ruleType, execution.result.Status, time.Duration(execution.result.DurationMS)*time.Millisecond)
	r.metrics.CountQualityRuleError(ruleType, execution.result.ErrorCode)
}

// ruleExecutionType derives the rule type a metric should label an execution
// with. A rule that failed before its snapshot was read (an inflight skip, a
// retired revision) still names its type on the due scan's head row; a manual
// execution has no head, so the last resort is "unspecified" rather than a wrong
// label.
func ruleExecutionType(execution *ruleExecution) storepb.QualityRuleType {
	if execution == nil {
		return storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED
	}
	if execution.snapshot != nil {
		return execution.snapshot.Type
	}
	if execution.head != nil {
		return execution.head.RuleType
	}
	return storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED
}

// loadRuleSnapshot loads the immutable definition an execution is judged with. A
// rule edited after its execution row was planned is executed with its newest
// revision, and FinishQualityExecution records the revision the verdict really
// judged; the planned row is never rewritten by an edit.
func (r *Runner) loadRuleSnapshot(ctx context.Context, ruleID int64) (*dataquality.RuleSnapshot, *store.QualityRuleMessage, error) {
	limit := 1
	revisions, err := r.stores.ListQualityRuleRevisions(ctx, ruleID, &limit, nil)
	if err != nil {
		return nil, nil, err
	}
	if len(revisions) == 0 {
		return nil, nil, common.Errorf(common.NotFound, "quality rule %d has no revision", ruleID)
	}

	revision := revisions[0]
	// The mutable head carries the owner, severity, mute and resource name the
	// problem ledger and the notifications need. It is read by internal id with no
	// lifecycle filter, so an archived or deleted rule still resolves and retires.
	head := r.resolveRuleHead(ctx, ruleID)
	if head != nil && (head.Deleted || head.State == storepb.QualityRuleState_QUALITY_RULE_STATE_ARCHIVED) {
		return nil, head, errRuleRetired
	}
	return &dataquality.RuleSnapshot{
		ID:        revision.RuleID,
		Revision:  revision.Revision,
		Type:      revision.RuleType,
		Dimension: revision.Dimension,
		Severity:  revision.Severity,
		Target: dataquality.Target{
			GUID:     revision.TargetGUID,
			MetaType: revision.TargetType,
			Path:     revision.TargetPath,
		},
		Config: revision.Config,
	}, head, nil
}

// ruleBaseline returns the rule's newest usable observation, the denominator
// row_count_change compares the current count against. The read is bounded to the
// rule's current target: after a move the old table's history is not a
// denominator for the new one. Several rows are read because the newest completed
// executions may carry no observation or zero rows; the baseline picker skips
// those. An unreadable baseline is not fatal: the rule then reports
// NOT_EVALUATED, which is the correct "no baseline" verdict rather than a
// made-up comparison.
func (r *Runner) ruleBaseline(ctx context.Context, ruleID int64, target store.MetaGUIDKey, interval time.Duration) *baselineObservation {
	executions, err := r.stores.ListRecentQualityExecutions(ctx, ruleID, &target, baselineCandidateLimit)
	if err != nil {
		slog.Warn("failed to read a quality rule baseline",
			slog.Int64("rule", ruleID),
			log.WithError(err))
		return nil
	}
	return baselineFromExecutions(executions, time.Now().UTC(), interval)
}

// measurementRevisionWalk bounds how far back a baseline looks for revisions that
// measure the same quantity. A check edited twenty times in a row has a history
// that is no longer a baseline anyway.
const measurementRevisionWalk = 20

// baselineStats derives the learned bound a BASELINE-mode check judges with.
//
// The window, the sensitivity and the minimum sample count come from the check,
// falling back to the workspace defaults. Only the revisions whose definition
// measures the same quantity are read: a check that starts filtering its rows or
// watching another column measures something else, and a bound learned from the old
// measurement would raise a false alarm until the window rolled over. Editing a
// bound, renaming the check or switching where the bound comes from measures
// nothing new, so that history survives and the switch takes effect at once.
//
// A read failure is not fatal: the check then reports NOT_EVALUATED, which is the
// correct "no baseline" verdict rather than a made-up bound.
func (r *Runner) baselineStats(ctx context.Context, snapshot *dataquality.RuleSnapshot, now time.Time) *dataquality.BaselineStats {
	if snapshot == nil || snapshot.Config == nil {
		return nil
	}
	options := dataquality.NormalizeBaselineOptions(snapshot.Config, r.currentSettings().BaselineDefaults)
	options.Now = now
	start, end := options.Window()
	if reset := snapshot.Config.GetBaseline().GetResetAfterUnixMs(); reset > 0 {
		if resetAt := time.UnixMilli(reset); resetAt.After(start) {
			start = resetAt
		}
	}
	if !start.Before(end) {
		return nil
	}
	executions, err := r.stores.ListBaselineObservationExecutions(ctx, snapshot.ID,
		store.MetaGUIDKey{GUID: snapshot.Target.GUID, ObjectType: snapshot.Target.MetaType},
		start, end, r.measurementRevisions(ctx, snapshot), dataquality.BaselineMaxSamples)
	if err != nil {
		slog.Warn("failed to read a quality rule baseline history",
			slog.Int64("rule", snapshot.ID),
			log.WithError(err))
		return nil
	}
	samples := make([]dataquality.BaselineSample, 0, len(executions))
	for _, execution := range executions {
		samples = append(samples, dataquality.BaselineSample{
			Observed:   execution.ObservedValue,
			FailedRows: execution.FailedRows,
			TotalRows:  execution.TotalRows,
		})
	}
	stats, ok := dataquality.BaselineFromHistory(snapshot.Type, snapshot.Config, samples, options)
	if !ok {
		return nil
	}
	// The read is capped newest-first, so the oldest observation it returned — not the
	// requested window — is what the bound was actually learned from. Recording the
	// requested start would overstate the evidence.
	if len(executions) > 0 {
		stats.WindowStart = executions[len(executions)-1].StartedAt
	}
	return &stats
}

// measurementRevisions returns the revisions whose definition measures the same
// quantity as the current one, newest first. The walk stops at the first revision
// that measures something else, because everything older is on the far side of the
// same change.
func (r *Runner) measurementRevisions(ctx context.Context, snapshot *dataquality.RuleSnapshot) []int32 {
	limit := measurementRevisionWalk
	revisions, err := r.stores.ListQualityRuleRevisions(ctx, snapshot.ID, &limit, nil)
	if err != nil {
		slog.Warn("failed to read a quality rule revision history",
			slog.Int64("rule", snapshot.ID),
			log.WithError(err))
		// The current revision is always comparable with itself; falling back to it
		// keeps the check working rather than silently disabling the baseline.
		return []int32{snapshot.Revision}
	}
	return walkMeasurementRevisions(snapshot.Revision, snapshot.Config, revisions)
}

// walkMeasurementRevisions picks the revisions a baseline may read, newest first.
// It is separate from the read so the ordering rule can be exercised without a
// database.
func walkMeasurementRevisions(currentRevision int32, currentConfig *storepb.QualityRuleConfig, revisions []*store.QualityRuleRevisionMessage) []int32 {
	kept := make([]int32, 0, len(revisions))
	for _, revision := range revisions {
		if revision.Revision > currentRevision {
			// A revision newer than the snapshot the execution planned: the check was
			// edited between planning and running, and those observations judged
			// something else.
			continue
		}
		// A revision whose definition this read could not decode is treated as the same
		// measurement, the rule the trend read model already applies: the reader could
		// not prove a difference, and stopping the baseline for a reason nobody can see
		// would be worse than reading a slightly wider history.
		if revision.Config != nil && !dataquality.SameMeasurement(currentConfig, revision.Config) {
			break
		}
		kept = append(kept, revision.Revision)
	}
	if len(kept) == 0 {
		return []int32{currentRevision}
	}
	return kept
}

// segmentBaseline reads the segment evidence of the check's previous executions
// against its current target and derives the expected segment set. An unreadable
// history is not fatal: the check then reports NOT_EVALUATED (no baseline), which
// is the correct "nothing to compare" verdict rather than a made-up comparison.
func (r *Runner) segmentBaseline(ctx context.Context, snapshot *dataquality.RuleSnapshot, baselineRuns, minOccurrences int) *dataquality.SegmentBaseline {
	if snapshot == nil {
		return nil
	}
	// The store filters to usable baseline candidates (current target and revision,
	// segment evidence present and untruncated), so the window is exactly the
	// configured number of runs: an ERROR or skipped execution cannot consume it.
	executions, err := r.stores.ListRecentSegmentEvidenceExecutions(ctx, snapshot.ID,
		store.MetaGUIDKey{GUID: snapshot.Target.GUID, ObjectType: snapshot.Target.MetaType},
		snapshot.Revision, baselineRuns)
	if err != nil {
		slog.Warn("failed to read a segment check baseline",
			slog.Int64("rule", snapshot.ID),
			log.WithError(err))
		return nil
	}
	return segmentBaselineFromExecutions(executions, baselineRuns, minOccurrences)
}

// segmentBaselineFromExecutions derives the expected set from the executions the
// store returned. A row without segment evidence is skipped defensively rather
// than counted as an empty observation; the SQL already excludes those and the
// rows of another revision (editing a check can change the grouping key, and old
// keys would read as vanished segments, so the baseline restarts on the first run
// after a configuration edit).
func segmentBaselineFromExecutions(executions []*store.QualityExecutionMessage, baselineRuns, minOccurrences int) *dataquality.SegmentBaseline {
	runs := make([]dataquality.SegmentHistoryRun, 0, len(executions))
	for _, execution := range executions {
		if execution == nil || execution.Sample.GetSegments() == nil {
			continue
		}
		runs = append(runs, dataquality.SegmentHistoryRun{
			Segments:  execution.Sample.GetSegments(),
			StartedAt: execution.StartedAt,
		})
	}
	return dataquality.BuildSegmentBaseline(runs, baselineRuns, minOccurrences)
}

// acquireInflight marks one rule as being executed and reports whether this
// caller owns it. The guard is process-local, like the design's in-flight map: a
// second execution of the same rule records SKIPPED instead of executing it
// twice.
func (r *Runner) acquireInflight(ruleID int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.inflight[ruleID]; ok {
		return false
	}
	r.inflight[ruleID] = struct{}{}
	return true
}

// releaseInflight clears one rule's in-flight mark.
func (r *Runner) releaseInflight(ruleID int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.inflight, ruleID)
}

// buildExecutionMessage maps one execution outcome onto the row
// FinishQualityExecution writes. The planned PENDING row supplies the identity
// (id, batch, rule, trigger, initiator) and its revision/target snapshot; a
// verdict that read a snapshot overwrites them with what was really judged, and a
// verdict that failed before it could read one keeps the planned values.
func buildExecutionMessage(planned *store.QualityExecutionMessage, outcome *ruleExecutionOutcome) *store.QualityExecutionMessage {
	execution := &store.QualityExecutionMessage{}
	if planned != nil {
		execution.ID = planned.ID
		// Number is the run's public citation; the verdict row is what a failure
		// event and a report cite, so the planned value has to survive the mapping.
		execution.Number = planned.Number
		execution.RunID = planned.RunID
		execution.RuleID = planned.RuleID
		execution.RuleRevision = planned.RuleRevision
		execution.TargetGUID = planned.TargetGUID
		execution.TargetType = planned.TargetType
		execution.TargetPath = planned.TargetPath
		execution.InstanceResourceID = planned.InstanceResourceID
		execution.Trigger = planned.Trigger
		execution.InitiatorID = planned.InitiatorID
	}
	execution.RuleEngineVersion = dataquality.EngineVersion
	execution.State = storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED
	execution.Status = outcome.state.Status
	execution.ObservedKind = outcome.observation.ObservedKind
	execution.Thresholds = outcome.state.Thresholds
	execution.FailedRows = outcome.observation.FailedRows
	execution.TotalRows = outcome.observation.TotalRows
	execution.Sampled = outcome.observation.Sampled
	execution.SampleRows = outcome.observation.SampleRows
	execution.Truncated = outcome.observation.Truncated
	execution.ErrorCode = outcome.errorCode
	execution.ErrorMessage = truncateErrorMessage(outcome.errorMessage)
	execution.DurationMS = durationMS(outcome.startedAt, outcome.finishedAt)
	execution.StartedAt = outcome.startedAt
	execution.FinishedAt = outcome.finishedAt
	if outcome.snapshot != nil {
		execution.RuleRevision = outcome.snapshot.Revision
		execution.TargetGUID = outcome.snapshot.Target.GUID
		execution.TargetType = outcome.snapshot.Target.MetaType
		execution.TargetPath = outcome.snapshot.Target.Path
	}
	if outcome.execution != nil {
		execution.Sample = outcome.execution.Evidence
		execution.ExecutedSQL = outcome.execution.ExecutedSQL
		execution.ReferenceExecutedSQL = outcome.execution.ReferenceExecutedSQL
		execution.Sampled = outcome.execution.Sampled
		execution.Truncated = outcome.execution.Truncated
	}
	execution.ObservedValue = observedValue(outcome.state.Status, outcome.observation.Observed)
	if outcome.baseline != nil {
		// The baseline is evidence, not a verdict, so it is recorded whatever the
		// status: a NOT_EVALUATED row still tells the reader which row count it
		// would have compared against, and a FAIL shows the number it grew from.
		value := outcome.baseline.Value
		measuredAt := outcome.baseline.MeasuredAt
		execution.BaselineValue = &value
		execution.BaselineTime = &measuredAt
	}
	return execution
}

// failureExecutionMessage records an execution that could not be judged. ERROR and
// SKIPPED verdicts carry no observation, and their thresholds snapshot is nil
// because no verdict was reached. The snapshot is the definition the execution
// actually read, when one was read: a failure after loading it must name that
// revision and target, not the revision the due scan planned minutes earlier.
func failureExecutionMessage(planned *store.QualityExecutionMessage, snapshot *dataquality.RuleSnapshot, startedAt time.Time, status storepb.QualityStatus, code, message string) *store.QualityExecutionMessage {
	return buildExecutionMessage(planned, &ruleExecutionOutcome{
		snapshot:     snapshot,
		startedAt:    startedAt,
		finishedAt:   time.Now().UTC(),
		state:        dataquality.ResultState{Status: status},
		errorCode:    code,
		errorMessage: message,
	})
}

// observedValue decides whether an execution stores a measured value. ERROR,
// SKIPPED and NOT_EVALUATED verdicts have no measurement; storing zero for them
// would be indistinguishable from a real zero and would make a trend chart invent
// a value.
func observedValue(status storepb.QualityStatus, observed float64) *float64 {
	switch status {
	case storepb.QualityStatus_QUALITY_STATUS_PASS,
		storepb.QualityStatus_QUALITY_STATUS_WARN,
		storepb.QualityStatus_QUALITY_STATUS_FAIL:
		value := observed
		return &value
	case storepb.QualityStatus_QUALITY_STATUS_ERROR,
		storepb.QualityStatus_QUALITY_STATUS_SKIPPED,
		storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED:
		return nil
	case storepb.QualityStatus_QUALITY_STATUS_UNSPECIFIED:
		return nil
	default:
		return nil
	}
}

// durationMS is how long one rule took, clamped to the INT4 column.
func durationMS(startedAt, finishedAt time.Time) int32 {
	elapsed := finishedAt.Sub(startedAt).Milliseconds()
	if elapsed < 0 {
		return 0
	}
	if elapsed > int64(^uint32(0)>>1) {
		return int32(^uint32(0) >> 1)
	}
	return int32(elapsed)
}

// truncateErrorMessage bounds the stored error text so one broken query cannot put
// an unbounded blob in an execution row. It cuts on a rune boundary because the
// column is UTF-8 text.
func truncateErrorMessage(message string) string {
	return common.TruncateUTF8Bytes(message, maxErrorMessageLength)
}

// executionErrorVerdict classifies an error from the executor into the stored
// verdict. A reference session that could not get a connection slot is a
// transient capacity condition: the execution is SKIPPED and runs again on its
// next schedule, never an ERROR. An invalid stored definition is
// ERROR(UNSUPPORTED); every other error keeps the existing classifier.
func executionErrorVerdict(err error) (status storepb.QualityStatus, code string, message string) {
	if errors.Is(err, errReferenceConnectionUnavailable) {
		return storepb.QualityStatus_QUALITY_STATUS_SKIPPED, "",
			"the reference instance had no free connection slot when the check needed one"
	}
	// A stored rule this build cannot compile (an engine whose dialect was removed,
	// a definition the current metadata no longer satisfies, or a reconciliation
	// whose reference relation is gone) is an execution failure, not a quality
	// verdict: ERROR(UNSUPPORTED), the code the save/preview path already uses for
	// the same class of defect.
	if common.ErrorCode(err) == common.Invalid {
		return storepb.QualityStatus_QUALITY_STATUS_ERROR, dataquality.ErrCodeUnsupported, err.Error()
	}
	code, message = errorCodeAndMessage(err)
	return storepb.QualityStatus_QUALITY_STATUS_ERROR, code, message
}

// errorCodeAndMessage classifies an error that happened before or during the
// read-only query. Every error goes through the engine's classifier: capacity
// contention is never one of them, because a batch is admitted against the
// instance's connection budget before it starts and holds the lease throughout.
func errorCodeAndMessage(err error) (code string, message string) {
	if errors.Is(err, dbfactory.ErrNoReadOnlyDataSource) {
		return dataquality.ErrCodeNoReadOnly, err.Error()
	}
	code, message = dataquality.ClassifyError(err)
	if message == "" {
		message = err.Error()
	}
	return code, message
}
