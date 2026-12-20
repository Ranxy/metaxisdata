package dataquality

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
)

// Executor runs one compiled rule against a read-only queryer and turns its rows
// into an Observation. It owns no connection: the caller opens the read-only
// driver, hands it in, and classifies whatever error comes back with
// ClassifyError.
type Executor struct {
	// Metrics records each target query with the purpose it was run for. A nil
	// value disables instrumentation.
	Metrics *metrics.Metrics
}

// NewExecutor returns an executor.
func NewExecutor() *Executor {
	return &Executor{}
}

// ReferenceExecution is the second side of a cross-table reconciliation, resolved
// by the caller. The executor opens the reference's own read-only session only when
// the two sides cannot share the target's connection (ReferenceSharesConnection);
// a shared connection reads both sides in the rule's single statement.
type ReferenceExecution struct {
	// Resolution is the reference relation's metadata, including the instance and
	// database its session must be opened for.
	Resolution *Resolution
	// Open opens a read-only session on the reference relation. The executor calls
	// it at most once, only when the reference needs its own connection, and always
	// releases the returned lease before Execute returns. A nil Open is an internal
	// defect for a reference that needs a session and is reported as such.
	Open func(ctx context.Context) (db.ReadOnlyQueryer, func(), error)
}

// Execute compiles the rule, runs its aggregate statement through the read-only
// queryer, and interprets the result columns into an Observation. A CEL rule is
// the exception: its statement returns a sample of rows and the predicate runs in
// this process. A rule whose config names a sampling method compiles to a statement
// bounded by that method; it optionally runs one more bounded query for the
// failed-row sample.
//
// The rule's config must already be valid: validation is the save/dry-run path's
// job, so a config that fails validation here is a defect rather than a user
// error. A failed aggregate returns an error (classified by ClassifyError); a
// failed sample does not, because the observation is the verdict and the sample is
// context — with one exception: a cancelled context is returned, because the
// caller asked to stop.
func (e *Executor) Execute(ctx context.Context, queryer db.ReadOnlyQueryer, resolution *Resolution, rule RuleSnapshot, opts ExecOptions) (*Execution, error) {
	if resolution == nil {
		return nil, common.Errorf(common.Internal, "a resolved target is required to execute a rule")
	}
	if rule.Config == nil {
		return nil, invalidConfig("the rule config is required")
	}
	if err := validateExecutionMetric(rule.Type, rule.Config); err != nil {
		return nil, err
	}
	// A metadata rule reads the registry, not the target database: it needs no
	// queryer and no SQL. This branch runs before the queryer requirement so a
	// caller without a read-only data source can still execute it.
	if IsMetadataRule(rule.Type) {
		return executeMetadataRule(resolution, rule, opts)
	}
	if queryer == nil {
		return nil, common.Errorf(common.Internal, "a read-only queryer is required to execute a rule")
	}

	dialect, err := DialectFor(resolution.Target.Engine)
	if err != nil {
		// Validation rejects an engine this build cannot compile for, so reaching
		// here means the stored rule and this build disagree. Invalid is the code
		// the runner records as ERROR(UNSUPPORTED), the same class as a stored
		// definition the current metadata no longer satisfies.
		return nil, common.Errorf(common.Invalid, "%s", err)
	}
	filter, err := ParseFilter(rule.Config.GetFilter())
	if err != nil {
		return nil, err
	}
	// The contract filter lives outside the rule definition and is read by the
	// caller at execution time. A malformed one is a stored-data defect, so it is an
	// Invalid error like a config the compilers refuse, not a runtime surprise.
	contractFilter, err := ParseFilter(rule.ContractFilter)
	if err != nil {
		return nil, err
	}
	input := CompileInput{
		Dialect:        dialect,
		Target:         resolution.Target,
		Type:           rule.Type,
		Config:         rule.Config,
		Filter:         filter,
		ContractFilter: contractFilter,
		Variables:      opts.Variables,
	}
	// A reconciliation always compares against a reference relation. The caller
	// resolved it; without it the stored rule is unusable, which is a defect rather
	// than a user error by the time execution starts.
	if rule.Type == storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE {
		if opts.Reference == nil || opts.Reference.Resolution == nil {
			return nil, invalidConfig("a cross-table rule needs its reference table to be resolved")
		}
		input.Reference = &opts.Reference.Resolution.Target
	}
	compiled, err := Compile(input)
	if err != nil {
		return nil, err
	}
	if rule.Type == storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE &&
		!ReferenceSharesConnection(resolution.Target, opts.Reference.Resolution.Target) {
		// The reference lives in another database or instance, so the two aggregates
		// are separate statements: the target side over the caller's session, the
		// reference side over its own.
		return e.executeReconciliationSides(ctx, queryer, input, rule, opts, compiled)
	}
	if rule.Type == storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION {
		// A CEL rule reads a bounded sample of rows and evaluates the predicate in
		// this process; the query is not an aggregate and its rows are the input.
		execution, err := executeCELRule(ctx, queryer, resolution, rule, opts, input, compiled, e.Metrics)
		if err != nil {
			return nil, err
		}
		redactExecutionSamples(execution, rule, opts)
		return execution, nil
	}
	if rule.Type == storepb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE {
		// A standard-code rule likewise reads a bounded sample and validates every
		// value against the standard in this process.
		execution, err := executeStandardCodeRule(ctx, queryer, resolution, rule, opts, input, compiled, e.Metrics)
		if err != nil {
			return nil, err
		}
		redactExecutionSamples(execution, rule, opts)
		return execution, nil
	}
	if rule.Type == storepb.QualityRuleType_QUALITY_RULE_TYPE_SEGMENT_CHECK {
		// A segment check reads the current segment set and compares it with the
		// baseline the caller derived from the check's previous executions.
		return executeSegmentCheckRule(ctx, queryer, resolution, rule, opts, compiled, e.Metrics)
	}
	if compiled.Kind != QueryAggregate {
		return nil, badData("the compiler returned query kind %d for a rule that is observed by an aggregate", compiled.Kind)
	}

	// An aggregate observation is exactly one row; asking for one lets the
	// scanner stop instead of materializing a second row.
	result, err := queryer.QueryReadOnly(ctx, compiled.SQL, compiled.Args, db.QueryOptions{
		MaxRows:  1,
		MaxBytes: opts.MaxBytes,
		Timeout:  opts.QueryTimeout,
		Purpose:  metrics.QueryPurposeRuleAggregate,
		Metrics:  e.Metrics,
	})
	if err != nil {
		return nil, err
	}
	observation, err := observationFromAggregate(rule.Type, compiled, result)
	if err != nil {
		return nil, err
	}
	execution := &Execution{
		Observation: observation,
		ExecutedSQL: truncateExecutedSQL(compiled.SQL),
		Truncated:   result.Truncated,
	}
	execution.Observation.Truncated = result.Truncated

	if opts.StoreSamples {
		if err := addSamples(ctx, queryer, input, execution, opts, e.Metrics); err != nil {
			return nil, err
		}
		if err := compilePassingRows(input, execution, opts); err != nil {
			return nil, err
		}
	}
	// A sampled aggregate is judged on the rows the sample read, and the count of
	// those rows is its own denominator. The failure sample query must not
	// overwrite that with the number of evidence rows it happened to return.
	if samplingConfigured(rule.Config.GetSampling()) {
		execution.Sampled = true
		execution.Observation.Sampled = true
		if sampleRowsFromTotal(rule.Type) && execution.Observation.TotalRows > 0 {
			execution.Observation.SampleRows = execution.Observation.TotalRows
		}
	}
	redactExecutionSamples(execution, rule, opts)
	return execution, nil
}

// compilePassingRows compiles the statement that reads the rows a failed check
// counted as passing, so a reviewer can compare the two populations. It is only
// compiled for a check that actually failed at least one row and only for a type
// that has a passing statement; running it is the caller's job, so a passing
// verdict pays nothing for a comparison it has no use for.
func compilePassingRows(input CompileInput, execution *Execution, opts ExecOptions) error {
	if execution == nil || execution.Observation.FailedRows <= 0 {
		return nil
	}
	spec, ok := ruleTypeSpecFor(input.Type)
	if !ok || spec.Passing == nil {
		return nil
	}
	passing, err := spec.Passing(input, normalizeSampleLimit(opts.SampleLimit))
	if err != nil {
		// Compiling a sample is not a user-data condition: it means the stored rule
		// and this build disagree, which is a defect like a failed sample compile.
		return err
	}
	if passing.SQL == "" {
		return nil
	}
	execution.PassingRows = &passing
	return nil
}

// AttachPassingRows runs the compiled passing-rows statement and stores the rows
// as evidence. A failed query leaves the comparison empty: the passing rows are
// context, never the verdict, exactly like the failed-row sample. The caller runs
// this only for a WARN or FAIL verdict, so a healthy check never spends the extra
// query.
func AttachPassingRows(ctx context.Context, queryer db.ReadOnlyQueryer, execution *Execution, rule RuleSnapshot, opts ExecOptions) error {
	if execution == nil || execution.PassingRows == nil || queryer == nil {
		return nil
	}
	limit := normalizeSampleLimit(opts.SampleLimit)
	result, err := queryer.QueryReadOnly(ctx, execution.PassingRows.SQL, execution.PassingRows.Args, sampleQueryOptions(opts, limit, nil))
	if err != nil {
		// The verdict stands; only the comparison is missing. A canceled context is
		// the caller asking to stop, which is returned.
		return ctx.Err()
	}
	passing := SamplesFromRows(result.Columns, result.Rows, limit)
	if execution.Evidence == nil {
		execution.Evidence = &storepb.QualityExecutionEvidence{}
	}
	execution.Evidence.PassingSamples = passing.GetSamples()
	redactPersonalSamples(execution.Evidence, personalSampleColumns(rule, opts))
	return nil
}

// DropPassingRows removes the passing rows a verdict does not warrant keeping. An
// in-process check collects them while it evaluates its sample, and a passing
// verdict has no failed rows to compare them against.
func DropPassingRows(execution *Execution) {
	if execution == nil || execution.Evidence == nil {
		return
	}
	execution.Evidence.PassingSamples = nil
}

// executeReconciliationSides runs the two halves of a reconciliation whose
// reference needs its own session, and combines them into the observation the
// single-statement form produces. Both statements are bounded like any aggregate:
// one row, the rule's query timeout, and the caller's value budget.
func (e *Executor) executeReconciliationSides(ctx context.Context, targetQueryer db.ReadOnlyQueryer, input CompileInput, rule RuleSnapshot, opts ExecOptions, left CompiledQuery) (*Execution, error) {
	reference, err := CompileReference(input)
	if err != nil {
		return nil, err
	}
	if opts.Reference.Open == nil {
		return nil, common.Errorf(common.Internal, "the reference side has no read-only session opener")
	}
	// The reference session opens first: a missing read-only data source on the
	// reference instance is a configuration mistake, and failing before the target
	// scan keeps the failure cheap.
	referenceQueryer, release, err := opts.Reference.Open(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	leftResult, err := targetQueryer.QueryReadOnly(ctx, left.SQL, left.Args, db.QueryOptions{
		MaxRows:  1,
		MaxBytes: opts.MaxBytes,
		Timeout:  opts.QueryTimeout,
		Purpose:  metrics.QueryPurposeRuleAggregate,
		Metrics:  e.Metrics,
	})
	if err != nil {
		return nil, err
	}
	rightResult, err := referenceQueryer.QueryReadOnly(ctx, reference.SQL, reference.Args, db.QueryOptions{
		MaxRows:  1,
		MaxBytes: opts.MaxBytes,
		Timeout:  opts.QueryTimeout,
		Purpose:  metrics.QueryPurposeRuleAggregate,
		Metrics:  e.Metrics,
	})
	if err != nil {
		return nil, err
	}
	observation, err := reconciliationObservation(leftResult, rightResult)
	if err != nil {
		return nil, err
	}
	execution := &Execution{
		Observation:          observation,
		ExecutedSQL:          truncateExecutedSQL(left.SQL),
		ReferenceExecutedSQL: truncateExecutedSQL(reference.SQL),
		Truncated:            leftResult.Truncated || rightResult.Truncated,
	}
	execution.Observation.Truncated = execution.Truncated
	redactExecutionSamples(execution, rule, opts)
	return execution, nil
}

// reconciliationObservation combines the two sides' rows into the observation the
// evaluator judges: the absolute difference, or missing data when either side is
// SQL NULL.
func reconciliationObservation(left, right *db.QueryResult) (Observation, error) {
	leftValue, leftPresent, err := sideValue(left, "left_value")
	if err != nil {
		return Observation{}, err
	}
	rightValue, rightPresent, err := sideValue(right, "right_value")
	if err != nil {
		return Observation{}, err
	}
	if !leftPresent || !rightPresent {
		return Observation{
			ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_NUMBER,
			ObservedNull: true,
		}, nil
	}
	return Observation{
		Observed:     math.Abs(leftValue - rightValue),
		ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_NUMBER,
	}, nil
}

// sideValue reads the one named value out of a single-row aggregate result.
func sideValue(result *db.QueryResult, column string) (float64, bool, error) {
	if result == nil {
		return 0, false, badData("the aggregate returned no result")
	}
	if len(result.Rows) != 1 {
		return 0, false, badData("the aggregate returned %d rows, expect 1", len(result.Rows))
	}
	indexes, err := resultColumnIndexes(result.Columns, []string{column})
	if err != nil {
		return 0, false, err
	}
	return aggregateFloat(result, indexes, column)
}
func redactExecutionSamples(execution *Execution, rule RuleSnapshot, opts ExecOptions) {
	if execution == nil || execution.Evidence == nil {
		return
	}
	redactPersonalSamples(execution.Evidence, personalSampleColumns(rule, opts))
}

// personalSampleColumns is the set of columns whose sampled values must be
// redacted: the caller-named personal columns plus a resident-ID standard-code
// rule's checked column.
func personalSampleColumns(rule RuleSnapshot, opts ExecOptions) map[string]struct{} {
	var columns map[string]struct{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		if columns == nil {
			columns = make(map[string]struct{}, len(opts.MaskColumns)+1)
		}
		columns[name] = struct{}{}
	}
	for _, name := range opts.MaskColumns {
		add(name)
	}
	if rule.Type == storepb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE &&
		rule.Config.GetStandardCode().GetStandard() == storepb.QualityStandardCode_QUALITY_STANDARD_CODE_RESIDENT_ID_CARD {
		add(rule.Config.GetStandardCode().GetColumn())
	}
	return columns
}

// addSamples fetches the failed rows and attaches them to the execution. A rule
// with no failed rows, a rule type whose failure is a measurement, and a failed
// sample query all leave Samples nil: the sample is additional context, never the
// verdict.
func addSamples(ctx context.Context, queryer db.ReadOnlyQueryer, input CompileInput, execution *Execution, opts ExecOptions, m *metrics.Metrics) error {
	sampleLimit := normalizeSampleLimit(opts.SampleLimit)
	sample, err := CompileFailureRows(input, sampleLimit)
	if err != nil {
		// A rule type that cannot produce a sample is a compile-time defect, not a
		// transient failure, and CompileFailureRows returns an empty statement for
		// the types that legitimately have none.
		return err
	}
	if sample.SQL == "" || execution.Observation.FailedRows <= 0 {
		return nil
	}
	sampleResult, err := queryer.QueryReadOnly(ctx, sample.SQL, sample.Args, sampleQueryOptions(opts, sampleLimit, m))
	if err != nil && ctx.Err() == nil && len(input.Target.LocatorColumns) > 0 {
		// The locator columns only identify the row, and they can make the sample fail
		// where the checked columns alone would not: the registry may be stale about
		// them, or the read-only account may not be granted them. Retry once
		// without them rather than lose the evidence entirely — but not after a
		// timeout, where a retry would spend the query budget twice for the same
		// slow statement.
		if code, _ := ClassifyError(err); code != ErrCodeTimeout {
			fallbackInput := input
			fallbackInput.Target.LocatorColumns = nil
			fallback, compileErr := CompileFailureRows(fallbackInput, sampleLimit)
			if compileErr == nil && fallback.SQL != "" {
				sampleResult, err = queryer.QueryReadOnly(ctx, fallback.SQL, fallback.Args, sampleQueryOptions(opts, sampleLimit, m))
			}
		}
	}
	if err != nil {
		// A failed sample is context, not the verdict: the observation stands. The
		// exception is cancellation, which is the caller asking to stop.
		return ctx.Err()
	}
	execution.Evidence = SamplesFromRows(sampleResult.Columns, sampleResult.Rows, sampleLimit)
	if execution.Evidence != nil {
		execution.Observation.SampleRows = int64(len(execution.Evidence.GetSamples()))
	}
	execution.Truncated = execution.Truncated || sampleResult.Truncated
	execution.Observation.Truncated = execution.Truncated
	return nil
}

// sampleQueryOptions bounds the failed-row sample query: the sample limit rows,
// the execution's byte and time budget, and its own query purpose.
func sampleQueryOptions(opts ExecOptions, limit int, m *metrics.Metrics) db.QueryOptions {
	return db.QueryOptions{
		MaxRows:  limit,
		MaxBytes: opts.MaxBytes,
		Timeout:  opts.QueryTimeout,
		Purpose:  metrics.QueryPurposeRuleSample,
		Metrics:  m,
	}
}

// queryFailureTracker records whether the query itself failed, as opposed to the
// sample evaluation that follows it. A locator fallback must only retry a failed
// read; retrying an evaluation error would spend the query budget twice for a
// deterministic verdict failure.
type queryFailureTracker struct {
	db.ReadOnlyQueryer
	failed bool
}

func (t *queryFailureTracker) QueryReadOnly(ctx context.Context, query string, args []any, opts db.QueryOptions) (*db.QueryResult, error) {
	result, err := t.ReadOnlyQueryer.QueryReadOnly(ctx, query, args, opts)
	if err != nil {
		t.failed = true
	}
	return result, err
}

// executeSampleWithLocatorFallback runs a sample rule and, when the query itself
// failed and the sample carries locator columns, retries once without them. An
// evaluation failure, cancellation, timeout, or a fallback that compiles to the
// same statement is returned as-is.
func executeSampleWithLocatorFallback(ctx context.Context, resolution *Resolution, input CompileInput, compiled CompiledQuery, run func(CompiledQuery) (*Execution, error, bool)) (*Execution, error) {
	execution, err, queryFailed := run(compiled)
	if err == nil || !queryFailed || ctx.Err() != nil || len(resolution.Target.LocatorColumns) == 0 {
		return execution, err
	}
	if code, _ := ClassifyError(err); code == ErrCodeTimeout {
		return nil, err
	}
	fallbackInput := input
	fallbackInput.Target.LocatorColumns = nil
	fallback, compileErr := Compile(fallbackInput)
	if compileErr != nil || fallback.SQL == compiled.SQL {
		return nil, err
	}
	fallbackExecution, fallbackErr, _ := run(fallback)
	if fallbackErr != nil {
		return nil, err
	}
	return fallbackExecution, nil
}

// executeCELRule runs one CEL predicate over a bounded sample of the target's
// rows. The sample query returns the target's locator columns and the columns the
// expression references, the predicate runs in this process over the referenced
// columns only, and the observation is the count of rows that did not satisfy it.
// The stored failing and passing samples keep the whole row, locator included.
// If the locator columns make the query itself fail in a way the referenced columns
// would not, the rule retries without them the way a failed-row sample does; the
// verdict survives and the evidence simply lacks the keys. Evaluation failures and a
// fallback that compiles to the same statement are not retried.
func executeCELRule(ctx context.Context, queryer db.ReadOnlyQueryer, resolution *Resolution, rule RuleSnapshot, opts ExecOptions, input CompileInput, compiled CompiledQuery, m *metrics.Metrics) (*Execution, error) {
	config := rule.Config.GetCelExpression()
	if config == nil {
		return nil, invalidConfig("the CEL expression config is missing")
	}
	columns, err := celColumns(resolution.Target, config.GetColumns())
	if err != nil {
		return nil, err
	}
	sampleRows, err := celSampleRows(config.GetSampleRows())
	if err != nil {
		return nil, err
	}
	program, err := CompileCEL(columns, config.GetExpression())
	if err != nil {
		return nil, err
	}
	run := func(query CompiledQuery) (*Execution, error, bool) {
		reader, err := newCELRowReader(query.Columns, columns)
		if err != nil {
			return nil, err, false
		}
		tracker := &queryFailureTracker{ReadOnlyQueryer: queryer}
		execution, err := executeSampleEvaluatedRule(ctx, tracker, query, opts, m, sampleRows, metrics.QueryPurposeRuleCELSample,
			func(rows [][]any, sampleLimit int) (int64, int64, [][]any, [][]any, error) {
				return evaluateCELRows(program, reader, rows, sampleLimit)
			})
		return execution, err, tracker.failed
	}
	return executeSampleWithLocatorFallback(ctx, resolution, input, compiled, run)
}

// executeStandardCodeRule runs one standard-code validation over a bounded
// sample of the target's column. The values are checked in this process against
// the standard's check-digit algorithm and code table, so the observation is the
// count of sampled values that do not satisfy the standard.
func executeStandardCodeRule(ctx context.Context, queryer db.ReadOnlyQueryer, resolution *Resolution, rule RuleSnapshot, opts ExecOptions, input CompileInput, compiled CompiledQuery, m *metrics.Metrics) (*Execution, error) {
	config := rule.Config.GetStandardCode()
	if config == nil {
		return nil, invalidConfig("the standard-code config is missing")
	}
	column, err := requireTextColumn(resolution.Target, config.GetColumn())
	if err != nil {
		return nil, err
	}
	sampleRows, err := standardCodeSampleRows(config.GetSampleRows())
	if err != nil {
		return nil, err
	}
	standard := config.GetStandard()
	switch standard {
	case storepb.QualityStandardCode_QUALITY_STANDARD_CODE_UNSPECIFIED:
		return nil, invalidConfig("a standard-code rule needs a standard")
	default:
		if !knownStandard(standard) {
			return nil, invalidConfig("standard %s is not supported by this build", standard)
		}
	}
	allowNull := config.GetAllowNull()
	codeTable, err := standardCodeTableSet(standard, config.GetCodeTable(), opts.CodeTableValues)
	if err != nil {
		return nil, err
	}
	run := func(query CompiledQuery) (*Execution, error, bool) {
		valueIndex, err := standardCodeValueIndex(query.Columns, column.Name)
		if err != nil {
			return nil, err, false
		}
		tracker := &queryFailureTracker{ReadOnlyQueryer: queryer}
		execution, err := executeSampleEvaluatedRule(ctx, tracker, query, opts, m, sampleRows, metrics.QueryPurposeRuleStandardCodeSample,
			func(rows [][]any, sampleLimit int) (int64, int64, [][]any, [][]any, error) {
				return evaluateStandardCodeRows(standard, allowNull, valueIndex, rows, sampleLimit, codeTable)
			})
		return execution, err, tracker.failed
	}
	return executeSampleWithLocatorFallback(ctx, resolution, input, compiled, run)
}

// sampleEvaluator validates one sample of rows. It returns how many rows it
// evaluated, how many of them violated the rule and, up to the limit, both the
// offending rows and the rows that passed — the two populations a reviewer
// compares.
type sampleEvaluator func(rows [][]any, sampleLimit int) (violations, evaluated int64, failing, passing [][]any, err error)

// executeSampleEvaluatedRule runs a rule whose compiled statement returns bounded
// rows that are validated in this process (a CEL expression or a standard code),
// and turns the verdicts into an Execution.
//
// The sample is all the rule ever sees, so the result records whether it was the
// whole filtered table (fewer rows than the cap) or a sample (the cap was filled),
// and how many rows were read.
func executeSampleEvaluatedRule(ctx context.Context, queryer db.ReadOnlyQueryer, compiled CompiledQuery, opts ExecOptions, m *metrics.Metrics, sampleRows int, purpose string, evaluate sampleEvaluator) (*Execution, error) {
	if compiled.Kind != QuerySample {
		return nil, badData("the compiler returned query kind %d for a rule evaluated over a sample", compiled.Kind)
	}

	// MaxRows is the cap itself, not a page size: only by asking for exactly
	// sample_rows can the executor tell a capped sample from a complete scan.
	result, err := queryer.QueryReadOnly(ctx, compiled.SQL, compiled.Args, db.QueryOptions{
		MaxRows:  sampleRows,
		MaxBytes: opts.MaxBytes,
		Timeout:  opts.QueryTimeout,
		Purpose:  purpose,
		Metrics:  m,
	})
	if err != nil {
		return nil, err
	}
	if err := requireSampleColumns(result.Columns, compiled.Columns); err != nil {
		return nil, err
	}

	sampleLimit := 0
	if opts.StoreSamples {
		sampleLimit = normalizeSampleLimit(opts.SampleLimit)
	}
	violations, evaluated, failingRows, passingRows, err := evaluate(result.Rows, sampleLimit)
	if err != nil {
		return nil, err
	}

	rowsRead := int64(len(result.Rows))
	// A byte-truncated result also means the rule did not see every filtered row:
	// calling that a full scan would overstate a partial sample as exact.
	sampled := result.Truncated || rowsRead == int64(sampleRows)
	observation := Observation{
		Observed:     float64(violations),
		ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		FailedRows:   violations,
		TotalRows:    evaluated,
		Sampled:      sampled,
		SampleRows:   rowsRead,
		Truncated:    result.Truncated,
	}
	execution := &Execution{
		Observation: observation,
		ExecutedSQL: truncateExecutedSQL(compiled.SQL),
		Sampled:     sampled,
		Truncated:   result.Truncated,
	}
	if sampleLimit > 0 && len(failingRows) > 0 {
		// Both populations are in memory: the sample already read them, so no
		// second statement is needed. The passing rows are kept only beside a
		// failure — a check nothing failed has nothing to compare with.
		evidence := SamplesFromRows(compiled.Columns, failingRows, sampleLimit)
		if evidence == nil {
			evidence = &storepb.QualityExecutionEvidence{}
		}
		evidence.PassingSamples = SamplesFromRows(compiled.Columns, passingRows, sampleLimit).GetSamples()
		execution.Evidence = evidence
	}
	return execution, nil
}

// requireSampleColumns checks that the sample returned the columns the compiled
// statement selected, in order. Reading them by position is only safe when the
// two lists agree.
func requireSampleColumns(columns []string, expected []string) error {
	if len(columns) != len(expected) {
		return badData("the sample returned %d columns, expect %d", len(columns), len(expected))
	}
	for index, name := range expected {
		if !strings.EqualFold(strings.TrimSpace(columns[index]), name) {
			return badData("the sample column %d is %q, expect %q", index, columns[index], name)
		}
	}
	return nil
}

// validateExecutionMetric rejects a percentage threshold on a rule whose
// observation has no total to divide by. Validation refuses the combination when
// the rule is saved; this is the run-time backstop for a stored rule that this
// build judges differently. Both paths consult the same allow-list
// (ruleTypeAllowsPercent) and the same explanation
// (percentThresholdUnsupported), so save and execution cannot drift apart.
func validateExecutionMetric(ruleType storepb.QualityRuleType, config *storepb.QualityRuleConfig) error {
	if thresholdMetric(config) != storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_PERCENT {
		return nil
	}
	if ruleTypeAllowsPercent(ruleType) {
		return nil
	}
	return percentThresholdUnsupported(ruleType)
}

// observationFromAggregate interprets the aggregate row. The compiled statement
// declares the columns it returns in CompiledQuery.Columns; a result that does not
// contain them, a value of the wrong type, or a row count other than one is
// BAD_DATA — never a silent zero, because a zero reads as a passing check.
func observationFromAggregate(ruleType storepb.QualityRuleType, compiled CompiledQuery, result *db.QueryResult) (Observation, error) {
	if result == nil {
		return Observation{}, badData("the aggregate returned no result")
	}
	if len(result.Rows) != 1 {
		return Observation{}, badData("the aggregate returned %d rows, expect 1", len(result.Rows))
	}
	indexes, err := resultColumnIndexes(result.Columns, compiled.Columns)
	if err != nil {
		return Observation{}, err
	}

	spec, ok := ruleTypeSpecFor(ruleType)
	if !ok || spec.Observe == nil {
		return Observation{}, badData("rule type %s has no aggregate observation", ruleType)
	}
	return spec.Observe(result, indexes)
}

// observeRowCount reads the row count. row_count_change compares this count with
// the rule's last successful observation: the baseline is the runner's to supply,
// so a change rule's observation is the count itself.
func observeRowCount(result *db.QueryResult, indexes map[string]int) (Observation, error) {
	total, err := aggregateInt(result, indexes, "total_rows")
	if err != nil {
		return Observation{}, err
	}
	return Observation{
		Observed:     float64(total),
		ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		TotalRows:    total,
	}, nil
}

// observeGroupCheck reads the grouped statement's total_groups / failed_groups: the
// denominator is the group count, so a percentage threshold divides by it.
func observeGroupCheck(result *db.QueryResult, indexes map[string]int) (Observation, error) {
	total, err := aggregateInt(result, indexes, "total_groups")
	if err != nil {
		return Observation{}, err
	}
	failed, err := aggregateInt(result, indexes, "failed_groups")
	if err != nil {
		return Observation{}, err
	}
	if failed < 0 {
		return Observation{}, badData("failed_groups is negative (%d)", failed)
	}
	return Observation{
		Observed:     float64(failed),
		ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		FailedRows:   failed,
		TotalRows:    total,
	}, nil
}

// observeAggregate reads the aggregate value. An aggregate over no rows (or only
// NULLs) is SQL NULL, which is missing data: the evaluator follows on_empty rather
// than judging it as zero.
func observeAggregate(result *db.QueryResult, indexes map[string]int) (Observation, error) {
	total, err := aggregateInt(result, indexes, "total_rows")
	if err != nil {
		return Observation{}, err
	}
	observed, present, err := aggregateFloat(result, indexes, "observed")
	if err != nil {
		return Observation{}, err
	}
	if !present {
		return Observation{
			ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_NUMBER,
			ObservedNull: true,
			TotalRows:    total,
		}, nil
	}
	return Observation{
		Observed:     observed,
		ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_NUMBER,
		TotalRows:    total,
	}, nil
}

// observeCrossTable reads the two sides of a reconciliation. The observed value is
// the absolute difference; the tolerance is the GT threshold the evaluator applies
// to it. Either side NULL is missing data, decided by on_empty.
func observeCrossTable(result *db.QueryResult, indexes map[string]int) (Observation, error) {
	left, leftPresent, err := aggregateFloat(result, indexes, "left_value")
	if err != nil {
		return Observation{}, err
	}
	right, rightPresent, err := aggregateFloat(result, indexes, "right_value")
	if err != nil {
		return Observation{}, err
	}
	if !leftPresent || !rightPresent {
		return Observation{
			ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_NUMBER,
			ObservedNull: true,
		}, nil
	}
	return Observation{
		Observed:     math.Abs(left - right),
		ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_NUMBER,
	}, nil
}

// observeCustomSQL reads the failing-row count of a user statement. The statement
// defines a failing row itself, so there is no denominator: failed_rows is the
// observation and total_rows stays zero.
func observeCustomSQL(result *db.QueryResult, indexes map[string]int) (Observation, error) {
	failed, err := aggregateInt(result, indexes, "failed_rows")
	if err != nil {
		return Observation{}, err
	}
	return Observation{
		Observed:     float64(failed),
		ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		FailedRows:   failed,
	}, nil
}

// countObservation interprets the shared two-column count shape: the filtered row
// total and the rows the failure condition selected. Both columns are required
// even when the threshold is a COUNT, because the result always reports "3 / 1200"
// to the reviewer.
func countObservation(result *db.QueryResult, indexes map[string]int) (Observation, error) {
	total, err := aggregateInt(result, indexes, "total_rows")
	if err != nil {
		return Observation{}, err
	}
	failed, err := aggregateInt(result, indexes, "failed_rows")
	if err != nil {
		return Observation{}, err
	}
	// SUM(CASE …) is NULL when the filtered set is empty, which means "no failed
	// rows", not "missing data".
	if failed < 0 {
		return Observation{}, badData("failed_rows is negative (%d)", failed)
	}
	return Observation{
		Observed:     float64(failed),
		ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		FailedRows:   failed,
		TotalRows:    total,
	}, nil
}

// freshnessObservation interprets the freshness aggregate: the row count, the
// newest timestamp and the lag the database computed from its own clock. A NULL
// timestamp means the column held no value; that is missing data, which the
// evaluator decides through on_empty, so the lag is left at zero.
func freshnessObservation(result *db.QueryResult, indexes map[string]int) (Observation, error) {
	total, err := aggregateInt(result, indexes, "total_rows")
	if err != nil {
		return Observation{}, err
	}
	maxTimestamp, err := aggregateTimestamp(result, indexes, "max_ts")
	if err != nil {
		return Observation{}, err
	}
	if maxTimestamp == nil {
		return Observation{
			ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_SECONDS,
			TotalRows:    total,
		}, nil
	}
	lag, present, err := aggregateFloat(result, indexes, "lag_seconds")
	if err != nil {
		return Observation{}, err
	}
	if !present {
		// The database returned a timestamp but no lag: the two columns disagree
		// about the same row, so the result cannot be judged.
		return Observation{}, badData("lag_seconds is NULL while max_ts is set")
	}
	return Observation{
		Observed:     lag,
		ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_SECONDS,
		TotalRows:    total,
		MaxTimestamp: maxTimestamp,
	}, nil
}

// resultColumnIndexes maps the expected column names to their positions in the
// result. Every column the compiler declared must be present: reading a missing
// column as zero would turn "the schema changed" into "the check passed".
func resultColumnIndexes(columns []string, expected []string) (map[string]int, error) {
	if len(expected) == 0 {
		return nil, badData("the compiled statement declares no result columns")
	}
	indexes := make(map[string]int, len(columns))
	for index, name := range columns {
		if _, exists := indexes[name]; !exists {
			indexes[name] = index
		}
	}
	for _, name := range expected {
		if _, ok := indexes[name]; !ok {
			return nil, badData("the query result has no %q column", name)
		}
	}
	return indexes, nil
}

// aggregateValue returns the raw value of one required column of the single
// result row.
func aggregateValue(result *db.QueryResult, indexes map[string]int, column string) (any, error) {
	index, ok := indexes[column]
	if !ok {
		return nil, badData("the query result has no %q column", column)
	}
	row := result.Rows[0]
	if index >= len(row) {
		return nil, badData("the result row has no value for %q", column)
	}
	return row[index], nil
}

// aggregateInt reads one integer column. An integer may arrive as int64, as a
// float64 (PostgreSQL's numeric SUM and MySQL's DECIMAL both normalize to
// float64), or as a numeric string from a driver that reports no type. A
// non-integral number is a contract violation, not a rounded count.
func aggregateInt(result *db.QueryResult, indexes map[string]int, column string) (int64, error) {
	value, err := aggregateValue(result, indexes, column)
	if err != nil {
		return 0, err
	}
	return integerValue(value, column)
}

// integerValue converts one normalized query value to int64. Aggregate counts and
// segment row counts arrive as int64, float64, a numeric string (a driver that
// reports no type, or a uint64 ClickHouse count that normalizeValue stringifies),
// or uint64 when a caller passes it directly.
func integerValue(value any, column string) (int64, error) {
	switch typed := value.(type) {
	case nil:
		// An aggregate over an empty set is NULL; for a count that is zero.
		return 0, nil
	case int64:
		return typed, nil
	case uint64:
		if typed > math.MaxInt64 {
			return 0, badData("column %q is above int64 (%d)", column, typed)
		}
		return int64(typed), nil
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || typed != math.Trunc(typed) {
			return 0, badData("column %q is not an integer (%v)", column, typed)
		}
		if typed < -celInt64Limit || typed >= celInt64Limit {
			return 0, badData("column %q is out of int64 range (%v)", column, typed)
		}
		return int64(typed), nil
	case string:
		trimmed := strings.TrimSpace(typed)
		if parsed, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			return parsed, nil
		} else if numErr, ok := err.(*strconv.NumError); ok && numErr.Err == strconv.ErrRange {
			return 0, badData("column %q is out of int64 range (%q)", column, typed)
		}
		parsed, err := strconv.ParseFloat(trimmed, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed != math.Trunc(parsed) {
			return 0, badData("column %q is not an integer (%q)", column, typed)
		}
		if parsed < -celInt64Limit || parsed >= celInt64Limit {
			return 0, badData("column %q is out of int64 range (%q)", column, typed)
		}
		return int64(parsed), nil
	default:
		return 0, badData("column %q has an unexpected %T value", column, value)
	}
}

// aggregateFloat reads one optional numeric column and reports whether it was
// present. A NULL is reported as absent rather than as zero: zero is a meaningful
// lag.
func aggregateFloat(result *db.QueryResult, indexes map[string]int, column string) (float64, bool, error) {
	value, err := aggregateValue(result, indexes, column)
	if err != nil {
		return 0, false, err
	}
	switch typed := value.(type) {
	case nil:
		return 0, false, nil
	case float64:
		return typed, true, nil
	case int64:
		return float64(typed), true, nil
	case string:
		parsed, err := parseAggregateNumber(typed)
		if err != nil {
			return 0, false, badData("column %q is not a number (%q)", column, typed)
		}
		return parsed, true, nil
	default:
		return 0, false, badData("column %q has an unexpected %T value", column, value)
	}
}

// parseAggregateNumber parses a driver's string rendering of a number. PostgreSQL
// money arrives decorated with the locale's currency symbol and separators, so
// those are stripped before the parse; a plain numeric string is unaffected.
func parseAggregateNumber(value string) (float64, error) {
	trimmed := strings.TrimSpace(value)
	negative := strings.HasPrefix(trimmed, "(") && strings.HasSuffix(trimmed, ")")
	cleaned := strings.Map(func(r rune) rune {
		switch {
		case r >= '0' && r <= '9', r == '.', r == ',', r == 'e', r == 'E', r == '+', r == '-':
			return r
		default:
			return -1
		}
	}, strings.Trim(trimmed, "()"))
	// money is rendered with the server's lc_monetary: the last of '.' and ',' is the
	// decimal separator and the other is a thousands separator. With only one kind of
	// separator present, a comma is read as a thousands separator (the en_US default).
	if dot, comma := strings.LastIndex(cleaned, "."), strings.LastIndex(cleaned, ","); dot >= 0 && comma >= 0 {
		if comma > dot {
			cleaned = strings.ReplaceAll(cleaned, ".", "")
			cleaned = strings.Replace(cleaned, ",", ".", 1)
		} else {
			cleaned = strings.ReplaceAll(cleaned, ",", "")
		}
	} else if comma >= 0 {
		cleaned = strings.ReplaceAll(cleaned, ",", "")
	}
	if cleaned == "" {
		return 0, strconv.ErrSyntax
	}
	parsed, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return 0, strconv.ErrSyntax
	}
	if negative {
		parsed = -parsed
	}
	return parsed, nil
}

// aggregateTimestamp reads one optional timestamp column. The scanner decodes a
// date/time database type into time.Time; a driver that reports the type loosely
// leaves a string, which is parsed here rather than read as zero.
func aggregateTimestamp(result *db.QueryResult, indexes map[string]int, column string) (*time.Time, error) {
	value, err := aggregateValue(result, indexes, column)
	if err != nil {
		return nil, err
	}
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case time.Time:
		measured := typed
		return &measured, nil
	case string:
		return parseAggregateTimestamp(typed, column)
	case []byte:
		return parseAggregateTimestamp(string(typed), column)
	default:
		return nil, badData("column %q has an unexpected %T value", column, value)
	}
}

// aggregateTimestampLayouts are the spellings a loosely typed timestamp can
// arrive in. RFC 3339 is what a normalized driver returns; the others are the
// engines' display forms.
var aggregateTimestampLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

// parseAggregateTimestamp parses one string timestamp, rejecting an unparseable
// value rather than treating it as the zero time. Hive's TIMESTAMP WITH LOCAL
// TIME ZONE comes back as its display form with an IANA zone name after the
// wall time ("2026-01-31 00:00:00.000 Asia/Shanghai"); that tail is parsed as a
// location so a freshness observation keeps the instant instead of failing the
// result shape.
func parseAggregateTimestamp(value, column string) (*time.Time, error) {
	trimmed := strings.TrimSpace(value)
	for _, layout := range aggregateTimestampLayouts {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			measured := parsed
			return &measured, nil
		}
	}
	if parsed, ok := parseZonedDisplayTimestamp(trimmed); ok {
		return &parsed, nil
	}
	return nil, badData("column %q is not a timestamp (%q)", column, value)
}

// parseZonedDisplayTimestamp parses a wall timestamp followed by an IANA zone
// name. The prefix must be a complete timestamp shape; the zone name is loaded
// only when Go recognizes it, so an ordinary string with a trailing word cannot
// become a timestamp by accident.
func parseZonedDisplayTimestamp(value string) (time.Time, bool) {
	index := strings.LastIndexByte(value, ' ')
	if index <= 0 {
		return time.Time{}, false
	}
	location, err := time.LoadLocation(strings.TrimSpace(value[index+1:]))
	if err != nil {
		return time.Time{}, false
	}
	wall := strings.TrimSpace(value[:index])
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
	} {
		if parsed, err := time.ParseInLocation(layout, wall, location); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

// schemaDriftItem is one difference between the live column list and a drift
// rule's snapshot, plus the reason a reviewer sees in the sample.
type schemaDriftItem struct {
	Column string
	Reason string
}

// executeMetadataRule observes a rule that reads the metadata registry instead of
// the target database. schema_drift compares the live column list with the saved
// snapshot; it runs no query, needs no read-only data source and records no SQL.
func executeMetadataRule(resolution *Resolution, rule RuleSnapshot, opts ExecOptions) (*Execution, error) {
	config := rule.Config.GetSchemaDrift()
	if config == nil {
		return nil, invalidConfig("the schema-drift config is missing")
	}
	items := compareSchemaDrift(resolution.Target.Columns, config)
	observation := Observation{
		Observed:     float64(len(items)),
		ObservedKind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		FailedRows:   int64(len(items)),
		TotalRows:    int64(len(config.GetExpectedColumns())),
	}
	execution := &Execution{Observation: observation, ExecutedSQL: ""}
	if !opts.StoreSamples {
		return execution, nil
	}
	limit := normalizeSampleLimit(opts.SampleLimit)
	execution.Evidence = schemaDriftSamples(items, limit)
	if execution.Evidence != nil {
		execution.Observation.SampleRows = int64(len(execution.Evidence.GetSamples()))
	}
	if len(items) > limit {
		// The observation is complete; only the sample was capped, and the result
		// says so rather than implying the list was exhaustive.
		execution.Truncated = true
		execution.Observation.Truncated = true
	}
	return execution, nil
}

// compareSchemaDrift compares the registry's current columns with the saved
// snapshot. The items come in a stable order: missing, changed-type and
// changed-nullability columns in snapshot order (nullability only when the
// snapshot records it), then out-of-order shared columns in snapshot order, then
// extra live columns in live order. Duplicate snapshot entries are ignored here
// because validation refuses them at save time.
func compareSchemaDrift(current []ColumnInfo, config *storepb.SchemaDriftConfig) []schemaDriftItem {
	live := make(map[string]ColumnInfo, len(current))
	for _, column := range current {
		live[column.Name] = column
	}
	expected := config.GetExpectedColumns()
	expectedNames := make(map[string]struct{}, len(expected))
	var items []schemaDriftItem
	for _, want := range expected {
		if want == nil {
			continue
		}
		name := strings.TrimSpace(want.GetName())
		if _, ok := expectedNames[name]; ok {
			continue
		}
		expectedNames[name] = struct{}{}
		actual, ok := live[name]
		if !ok {
			items = append(items, schemaDriftItem{Column: name, Reason: "missing"})
			continue
		}
		if schemaDriftChecksTypes(config) {
			if !strings.EqualFold(strings.TrimSpace(want.GetType()), strings.TrimSpace(actual.Type)) {
				items = append(items, schemaDriftItem{
					Column: name,
					Reason: fmt.Sprintf("type: %s -> %s", strings.TrimSpace(want.GetType()), strings.TrimSpace(actual.Type)),
				})
			}
			// Nullability is part of the column contract, but only when the snapshot
			// records it: a snapshot written before the field existed must not
			// false-drift against every live column. Unset means "do not judge
			// nullability".
			if want.Nullable != nil && want.GetNullable() != actual.Nullable {
				items = append(items, schemaDriftItem{
					Column: name,
					Reason: fmt.Sprintf("nullable: %s -> %s", schemaDriftNullability(want.GetNullable()), schemaDriftNullability(actual.Nullable)),
				})
			}
		}
	}
	if config.GetCheckOrder() {
		items = append(items, schemaDriftOrderItems(expected, current)...)
	}
	if !config.GetAllowExtraColumns() {
		for _, column := range current {
			if _, ok := expectedNames[column.Name]; ok {
				continue
			}
			items = append(items, schemaDriftItem{Column: column.Name, Reason: "extra"})
		}
	}
	return items
}

// schemaDriftOrderItems reports the shared columns whose relative order changed.
// Only columns present in both lists participate: a missing or extra column is
// already its own drift item, and counting it again as an order change would
// double-report one problem.
func schemaDriftOrderItems(expected []*storepb.SchemaDriftColumn, current []ColumnInfo) []schemaDriftItem {
	liveNames := make(map[string]struct{}, len(current))
	for _, column := range current {
		liveNames[column.Name] = struct{}{}
	}
	shared := make(map[string]struct{}, len(expected))
	expectedOrder := make([]string, 0, len(expected))
	for _, want := range expected {
		if want == nil {
			continue
		}
		name := strings.TrimSpace(want.GetName())
		if _, ok := liveNames[name]; !ok {
			continue
		}
		if _, ok := shared[name]; ok {
			continue
		}
		shared[name] = struct{}{}
		expectedOrder = append(expectedOrder, name)
	}
	currentOrder := make([]string, 0, len(expectedOrder))
	for _, column := range current {
		if _, ok := shared[column.Name]; ok {
			currentOrder = append(currentOrder, column.Name)
		}
	}
	var items []schemaDriftItem
	for index, name := range expectedOrder {
		if index < len(currentOrder) && currentOrder[index] == name {
			continue
		}
		items = append(items, schemaDriftItem{Column: name, Reason: "order"})
	}
	return items
}

// schemaDriftSamples renders drift items in the failure-sample shape: one sample
// row per item, naming the affected column and the reason.
func schemaDriftSamples(items []schemaDriftItem, limit int) *storepb.QualityExecutionEvidence {
	if len(items) == 0 || limit <= 0 {
		return nil
	}
	if limit > maxSampleLimit {
		limit = maxSampleLimit
	}
	samples := &storepb.QualityExecutionEvidence{}
	for _, item := range items {
		if len(samples.Samples) == limit {
			break
		}
		samples.Samples = append(samples.Samples, &storepb.FailureSample{Columns: []*storepb.ColumnValue{{
			Column: common.TruncateUTF8Bytes(item.Column, maxSampleValueBytes),
			Value:  common.TruncateUTF8Bytes(item.Reason, maxSampleValueBytes),
		}}})
	}
	if len(samples.Samples) == 0 {
		return nil
	}
	return samples
}

// schemaDriftChecksTypes reports whether the column contract checks count as
// drift: the column type always, and nullability only when the snapshot records it
// (an unset nullable means "do not judge"). Unset check_types means yes: a
// schema-drift rule protects the column contract, so the author turns it off
// explicitly.
func schemaDriftChecksTypes(config *storepb.SchemaDriftConfig) bool {
	if config.CheckTypes == nil {
		return true
	}
	return *config.CheckTypes
}

// schemaDriftNullability renders one nullability bit for a drift reason.
func schemaDriftNullability(nullable bool) string {
	if nullable {
		return "NULL"
	}
	return "NOT NULL"
}
