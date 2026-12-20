package dataquality

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
)

// execFakeQueryer stands in for a read-only driver: it records every statement
// and option it is handed and answers from a pre-queued list, so the executor is
// tested without a database.
type execFakeQueryer struct {
	results []*db.QueryResult
	errs    []error
	queries []string
	args    [][]any
	options []db.QueryOptions
	next    int
}

func (f *execFakeQueryer) QueryReadOnly(_ context.Context, query string, args []any, opts db.QueryOptions) (*db.QueryResult, error) {
	index := f.next
	f.next++
	f.queries = append(f.queries, query)
	f.args = append(f.args, args)
	f.options = append(f.options, opts)
	if index < len(f.errs) && f.errs[index] != nil {
		return nil, f.errs[index]
	}
	if index < len(f.results) {
		return f.results[index], nil
	}
	return nil, errors.New("the fake queryer has no result queued for this call")
}

// execTestResolution is a resolved target for one engine. Only the target matters
// to the executor; the instance and metadata are the resolver's concern.
func execTestResolution(engine storepb.Engine) *Resolution {
	return &Resolution{Target: compileTestTarget(engine)}
}

// execTestSnapshot builds the rule snapshot one execution is judged against.
func execTestSnapshot(ruleType storepb.QualityRuleType, config *storepb.QualityRuleConfig) RuleSnapshot {
	return RuleSnapshot{
		ID:        1,
		Revision:  1,
		Type:      ruleType,
		Dimension: storepb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		Severity:  storepb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		Config:    config,
	}
}

// aggregateRow is one aggregate result with the given columns and values.
func aggregateRow(columns []string, values ...any) *db.QueryResult {
	return &db.QueryResult{Columns: columns, Rows: [][]any{values}}
}

// execWantObservation is the expectation for one rule's interpretation.
type execWantObservation struct {
	total    int64
	failed   int64
	observed float64
	kind     storepb.QualityObservedKind
	maxTS    *time.Time
}

// TestExecuteInterpretsEveryRuleType runs each of the 13 rule types through the
// executor and pins what its aggregate row becomes. The columns and configs come
// from the compiler goldens, so a change to either contract fails here too.
func TestExecuteInterpretsEveryRuleType(t *testing.T) {
	t.Parallel()

	maxTimestamp := time.Date(2026, time.October, 7, 9, 30, 0, 0, time.UTC)
	wantByName := map[string]execWantObservation{
		"row_count": {
			total: 42, observed: 42,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
		"row_count_change": {
			total: 42, observed: 42,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
		"null_percent": {
			total: 1200, failed: 3, observed: 3,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
		"unique": {
			total: 1200, failed: 8, observed: 8,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
		"unique_combination": {
			total: 900, failed: 4, observed: 4,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
		"accepted_values": {
			total: 100, failed: 5, observed: 5,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
		"accepted_values_field": {
			total: 100, failed: 5, observed: 5,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
		"accepted_values_query": {
			total: 100, failed: 5, observed: 5,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
		"range": {
			total: 100, failed: 7, observed: 7,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
		"string_length": {
			total: 100, failed: 2, observed: 2,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
		"referential_integrity": {
			total: 50, failed: 3, observed: 3,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
		"cross_column": {
			total: 80, failed: 1, observed: 1,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
		"freshness": {
			total: 100, observed: 3600, maxTS: &maxTimestamp,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_SECONDS,
		},
		"custom_sql": {
			failed: 9, observed: 9,
			kind: storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT,
		},
	}
	// One aggregate row per rule name, in the order the compiler declares its
	// columns. The integer values are what a driver normalizes COUNT to; the
	// float form is covered separately.
	rowsByName := map[string][]any{
		"row_count":             {int64(42)},
		"row_count_change":      {int64(42)},
		"null_percent":          {int64(1200), int64(3)},
		"unique":                {int64(8), int64(2), int64(1200)},
		"unique_combination":    {int64(4), int64(2), int64(900)},
		"accepted_values":       {int64(100), int64(5)},
		"accepted_values_field": {int64(100), int64(5)},
		"accepted_values_query": {int64(100), int64(5)},
		"range":                 {int64(100), int64(7)},
		"string_length":         {int64(100), int64(2)},
		"referential_integrity": {int64(50), int64(3)},
		"cross_column":          {int64(80), int64(1)},
		"freshness":             {int64(100), maxTimestamp, int64(3600)},
		"custom_sql":            {int64(9)},
	}

	for _, golden := range compileRuleGoldens() {
		want, ok := wantByName[golden.name]
		require.Truef(t, ok, "the golden %q has no interpretation expectation", golden.name)
		row, ok := rowsByName[golden.name]
		require.Truef(t, ok, "the golden %q has no aggregate row", golden.name)

		t.Run(golden.name, func(t *testing.T) {
			t.Parallel()
			queryer := &execFakeQueryer{results: []*db.QueryResult{aggregateRow(golden.wantColumns, row...)}}
			execution, err := NewExecutor().Execute(
				context.Background(),
				queryer,
				execTestResolution(storepb.Engine_MYSQL),
				execTestSnapshot(golden.ruleType, golden.config),
				ExecOptions{},
			)
			require.NoError(t, err)
			require.Len(t, queryer.queries, 1, "an execution without samples runs exactly one query")
			require.Equal(t, 1, queryer.options[0].MaxRows, "an aggregate observation is one row")
			require.Contains(t, execution.ExecutedSQL, "FROM")

			observation := execution.Observation
			require.Equal(t, want.total, observation.TotalRows)
			require.Equal(t, want.failed, observation.FailedRows)
			require.InDelta(t, want.observed, observation.Observed, 1e-9)
			require.Equal(t, want.kind, observation.ObservedKind)
			if want.maxTS == nil {
				require.Nil(t, observation.MaxTimestamp)
			} else {
				require.NotNil(t, observation.MaxTimestamp)
				require.True(t, want.maxTS.Equal(*observation.MaxTimestamp))
			}
			require.False(t, execution.Sampled, "none of these rule types configures a sampling method")
			require.Nil(t, execution.Evidence)
		})
	}
}

// A PostgreSQL numeric SUM normalizes to float64, and MySQL's DECIMAL does too;
// the interpretation must accept that shape, not only int64.
func TestExecuteAcceptsNormalizedNumericForms(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
		NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullPct: proto.Float64(5)},
	}}
	for _, test := range []struct {
		name string
		row  []any
	}{
		// The integer shape is what an ordinary COUNT result and
		// TestExecuteInterpretsEveryRuleType feed; the other two are the
		// normalization this test exists for.
		{name: "floats from numeric", row: []any{float64(1200), float64(3)}},
		{name: "numeric strings", row: []any{"1200", "3"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			queryer := &execFakeQueryer{results: []*db.QueryResult{
				aggregateRow([]string{"total_rows", "failed_rows"}, test.row...),
			}}
			execution, err := NewExecutor().Execute(context.Background(), queryer,
				execTestResolution(storepb.Engine_POSTGRES),
				execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, config),
				ExecOptions{})
			require.NoError(t, err)
			require.Equal(t, int64(1200), execution.Observation.TotalRows)
			require.Equal(t, int64(3), execution.Observation.FailedRows)
			require.InDelta(t, 3, execution.Observation.Observed, 1e-9)
		})
	}
}

// A NULL failed_rows is what SUM(CASE …) returns over zero rows: it means no
// failure, not a broken result.
func TestExecuteReadsNullFailedRowsAsZero(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
		NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullPct: proto.Float64(5)},
	}}
	queryer := &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"total_rows", "failed_rows"}, int64(0), nil),
	}}
	execution, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_POSTGRES),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, config),
		ExecOptions{})
	require.NoError(t, err)
	require.Zero(t, execution.Observation.FailedRows)
	require.Zero(t, execution.Observation.TotalRows)
}

// freshness with no timestamp is missing data: the observation keeps the total
// and leaves MaxTimestamp nil, and the evaluator's on_empty decides.
func TestExecuteFreshnessWithoutATimestamp(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Freshness{
		Freshness: &storepb.FreshnessConfig{TimestampColumn: "created_at", MaxLagSeconds: 3600},
	}}
	queryer := &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"total_rows", "max_ts", "lag_seconds"}, int64(0), nil, nil),
	}}
	execution, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_MYSQL),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS, config),
		ExecOptions{})
	require.NoError(t, err)
	require.Zero(t, execution.Observation.TotalRows)
	require.Nil(t, execution.Observation.MaxTimestamp)
	require.Zero(t, execution.Observation.Observed)
	require.Equal(t, storepb.QualityObservedKind_QUALITY_OBSERVED_KIND_SECONDS, execution.Observation.ObservedKind)
}

// A result that does not match the compiled statement is BAD_DATA, never a zero
// that reads as a passing check.
func TestExecuteRejectsAMalformedAggregate(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
		NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullPct: proto.Float64(5)},
	}}
	rule := execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, config)

	for _, test := range []struct {
		name   string
		result *db.QueryResult
	}{
		{
			name:   "missing failed_rows",
			result: aggregateRow([]string{"total_rows"}, int64(10)),
		},
		{
			name:   "wrong type",
			result: aggregateRow([]string{"total_rows", "failed_rows"}, int64(10), "not-a-number"),
		},
		{
			name:   "fractional count",
			result: aggregateRow([]string{"total_rows", "failed_rows"}, int64(10), 1.5),
		},
		{
			name:   "no row",
			result: &db.QueryResult{Columns: []string{"total_rows", "failed_rows"}},
		},
		{
			name: "two rows",
			result: &db.QueryResult{
				Columns: []string{"total_rows", "failed_rows"},
				Rows:    [][]any{{int64(1), int64(0)}, {int64(1), int64(0)}},
			},
		},
		{name: "nil result", result: nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			queryer := &execFakeQueryer{results: []*db.QueryResult{test.result}}
			_, err := NewExecutor().Execute(context.Background(), queryer,
				execTestResolution(storepb.Engine_POSTGRES), rule, ExecOptions{})
			require.Error(t, err)
			require.ErrorIs(t, err, errBadData)
			code, _ := ClassifyError(err)
			require.Equal(t, ErrCodeBadData, code)
		})
	}
}

// Hive returns TIMESTAMP WITH LOCAL TIME ZONE as its display form, with the IANA
// zone name after the wall time. A freshness observation must keep that instant;
// an ordinary string with a trailing word must still be rejected.
func TestParseAggregateTimestampAcceptsAnIANAZoneSuffix(t *testing.T) {
	t.Parallel()

	parsed, err := parseAggregateTimestamp("2026-01-31 00:00:00.000 Asia/Shanghai", "max_ts")
	require.NoError(t, err)
	require.Equal(t, "2026-01-31T00:00:00+08:00", parsed.Format(time.RFC3339))

	// The wall time and IANA zone name are both required; a trailing word that is
	// not a loadable location cannot turn arbitrary text into a timestamp.
	_, err = parseAggregateTimestamp("2026-01-31 00:00:00 not-a-zone", "max_ts")
	require.Error(t, err)
}

// Truncation is carried whichever statement was cut off: a truncated aggregate is
// still a usable observation, and the reviewer of a sample is looking at a cut-off
// list rather than all of it.
func TestExecuteCarriesTruncation(t *testing.T) {
	t.Parallel()

	rowCount := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{
		RowCount: &storepb.RowCountConfig{MinRows: proto.Int64(1)},
	}}
	queryer := &execFakeQueryer{results: []*db.QueryResult{{
		Columns:   []string{"total_rows"},
		Rows:      [][]any{{int64(5)}},
		Truncated: true,
	}}}
	execution, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_MYSQL),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, rowCount),
		ExecOptions{})
	require.NoError(t, err)
	require.True(t, execution.Truncated)
	require.True(t, execution.Observation.Truncated)

	nullPercent := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
		NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullPct: proto.Float64(5)},
	}}
	queryer = &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"total_rows", "failed_rows"}, int64(100), int64(5)),
		{Columns: []string{"email"}, Rows: [][]any{{"a@example.com"}}, Truncated: true},
	}}
	execution, err = NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_MYSQL),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, nullPercent),
		ExecOptions{StoreSamples: true})
	require.NoError(t, err)
	require.True(t, execution.Truncated)
	require.True(t, execution.Observation.Truncated)
}

// A driver error is returned unchanged so the caller can classify it; the
// classification itself is covered by the ClassifyError cases.
func TestExecutePropagatesADriverError(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{
		RowCount: &storepb.RowCountConfig{MinRows: proto.Int64(1)},
	}}
	queryer := &execFakeQueryer{errs: []error{context.DeadlineExceeded}}
	_, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_MYSQL),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, config),
		ExecOptions{})
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

// Execute validates its inputs before it touches the queryer: a nil queryer or
// resolution is a caller bug, and a missing config is a malformed rule.
func TestExecuteRequiresItsInputs(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{
		RowCount: &storepb.RowCountConfig{MinRows: proto.Int64(1)},
	}}
	rule := execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, config)
	resolution := execTestResolution(storepb.Engine_MYSQL)
	queryer := &execFakeQueryer{}

	_, err := NewExecutor().Execute(context.Background(), nil, resolution, rule, ExecOptions{})
	require.Equal(t, common.Internal, common.ErrorCode(err))

	_, err = NewExecutor().Execute(context.Background(), queryer, nil, rule, ExecOptions{})
	require.Equal(t, common.Internal, common.ErrorCode(err))

	_, err = NewExecutor().Execute(context.Background(), queryer, resolution,
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, nil), ExecOptions{})
	require.Equal(t, common.Invalid, common.ErrorCode(err))
}

// A percentage threshold needs a denominator. Types whose observation is a
// whole-table property or that name their own unit refuse it here as a run-time
// backstop; the save path refuses it too, with the same wording.
func TestExecuteRefusesAPercentageThresholdWithoutATotal(t *testing.T) {
	t.Parallel()

	customSQL := &storepb.QualityRuleConfig{
		Config:          &storepb.QualityRuleConfig_CustomSql{CustomSql: &storepb.CustomSQLConfig{Sql: "SELECT * FROM orders WHERE amount < 0"}},
		ThresholdMetric: storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_PERCENT,
	}
	_, err := NewExecutor().Execute(context.Background(), &execFakeQueryer{},
		execTestResolution(storepb.Engine_MYSQL),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL, customSQL),
		ExecOptions{})
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))

	// null_percent names its own count/percentage unit in its config, so the
	// shared PERCENT metric is refused even though the observation has a total.
	nullPercent := &storepb.QualityRuleConfig{
		Config:          &storepb.QualityRuleConfig_NullPercent{NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullPct: proto.Float64(5)}},
		ThresholdMetric: storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_PERCENT,
	}
	_, err = NewExecutor().Execute(context.Background(), &execFakeQueryer{},
		execTestResolution(storepb.Engine_MYSQL),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, nullPercent),
		ExecOptions{})
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	require.Contains(t, err.Error(), "chooses count or percentage in its own config")

	// A count rule with a denominator still accepts it.
	unique := &storepb.QualityRuleConfig{
		Config:          &storepb.QualityRuleConfig_Unique{Unique: &storepb.UniqueConfig{Column: "email", FailThreshold: proto.Float64(50)}},
		ThresholdMetric: storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_PERCENT,
	}
	_, err = NewExecutor().Execute(context.Background(), &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"failed_rows", "duplicate_groups", "total_rows"}, int64(1), int64(1), int64(100)),
	}},
		execTestResolution(storepb.Engine_MYSQL),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, unique),
		ExecOptions{})
	require.NoError(t, err)
}

// The failed-row sample is a second bounded query. Its limit, its SQL (the key
// column identifies the row, the checked column explains it) and the conversion
// into the proto are pinned here.
func TestExecuteFetchesFailedRowSamples(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
		NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullPct: proto.Float64(5)},
	}}
	rule := execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, config)
	queryer := &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"total_rows", "failed_rows"}, int64(100), int64(5)),
		{Columns: []string{"id", "email"}, Rows: [][]any{{int64(7), "a@example.com"}, {int64(8), nil}}},
	}}
	execution, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_MYSQL), rule,
		ExecOptions{StoreSamples: true, SampleLimit: 2})
	require.NoError(t, err)
	require.Len(t, queryer.queries, 2)
	require.Contains(t, queryer.queries[1], "`id`, `email`")
	require.Contains(t, queryer.queries[1], "`email` IS NULL")
	require.Contains(t, queryer.queries[1], "LIMIT 2")
	require.Equal(t, 2, queryer.options[1].MaxRows)
	require.NotNil(t, execution.Evidence)
	require.Len(t, execution.Evidence.GetSamples(), 2)
	require.Equal(t, "7", execution.Evidence.GetSamples()[0].GetColumns()[0].GetValue())
	require.Equal(t, "id", execution.Evidence.GetSamples()[0].GetColumns()[0].GetColumn())
	require.Equal(t, "a@example.com", execution.Evidence.GetSamples()[0].GetColumns()[1].GetValue())
	require.Equal(t, "email", execution.Evidence.GetSamples()[0].GetColumns()[1].GetColumn())
	// A NULL is marked, not left as an empty value that reads like an empty string.
	require.True(t, execution.Evidence.GetSamples()[1].GetColumns()[1].GetIsNull())
	require.Empty(t, execution.Evidence.GetSamples()[1].GetColumns()[1].GetValue())
	require.Equal(t, int64(2), execution.Observation.SampleRows)
	require.False(t, execution.Sampled)
}

// A sample widened with the row's locator columns retries without them when the
// database refuses the wider statement, so a stale or unreadable key in the
// registry does not cost the execution all of its evidence.
func TestExecuteSampleFallsBackWithoutLocatorColumns(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
		NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullPct: proto.Float64(5)},
	}}
	rule := execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, config)
	queryer := &execFakeQueryer{
		errs: []error{
			nil,
			errors.New(`column "id" does not exist`),
		},
		results: []*db.QueryResult{
			aggregateRow([]string{"total_rows", "failed_rows"}, int64(100), int64(3)),
			nil,
			{Columns: []string{"email"}, Rows: [][]any{{nil}}},
		},
	}
	execution, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_MYSQL), rule,
		ExecOptions{StoreSamples: true})
	require.NoError(t, err)
	require.Len(t, queryer.queries, 3)
	require.Contains(t, queryer.queries[1], "`id`, `email`")
	require.Equal(t, "SELECT `email` FROM `shop`.`orders` WHERE (`email` IS NULL) LIMIT 20", queryer.queries[2])
	require.NotNil(t, execution.Evidence)
	require.Len(t, execution.Evidence.GetSamples(), 1)
	require.Equal(t, "email", execution.Evidence.GetSamples()[0].GetColumns()[0].GetColumn())
	require.True(t, execution.Evidence.GetSamples()[0].GetColumns()[0].GetIsNull())
}

// A timed-out sample is not retried without the locator columns: they are not what
// made the statement slow, and a retry would spend the query budget twice.
func TestExecuteSampleDoesNotRetryAfterTimeout(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
		NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullPct: proto.Float64(5)},
	}}
	rule := execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, config)
	queryer := &execFakeQueryer{
		errs: []error{
			nil,
			context.DeadlineExceeded,
		},
		results: []*db.QueryResult{
			aggregateRow([]string{"total_rows", "failed_rows"}, int64(100), int64(3)),
		},
	}
	execution, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_MYSQL), rule,
		ExecOptions{StoreSamples: true})
	require.NoError(t, err)
	require.Len(t, queryer.queries, 2, "only the aggregate and the keyed sample ran")
	require.Nil(t, execution.Evidence)
}

// The sample limit follows the workspace rules: unset reads as the default, a
// large value is clamped, and the statement and the query options agree.
func TestExecuteNormalizesTheSampleLimit(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
		NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullPct: proto.Float64(5)},
	}}
	for _, test := range []struct {
		name      string
		limit     int
		wantLimit string
	}{
		{name: "default", limit: 0, wantLimit: "LIMIT 20"},
		{name: "explicit", limit: 7, wantLimit: "LIMIT 7"},
		{name: "clamped", limit: 500, wantLimit: "LIMIT 100"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			queryer := &execFakeQueryer{results: []*db.QueryResult{
				aggregateRow([]string{"total_rows", "failed_rows"}, int64(10), int64(3)),
				{Columns: []string{"email"}, Rows: [][]any{{"a@example.com"}}},
			}}
			execution, err := NewExecutor().Execute(context.Background(), queryer,
				execTestResolution(storepb.Engine_MYSQL),
				execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, config),
				ExecOptions{StoreSamples: true, SampleLimit: test.limit})
			require.NoError(t, err)
			require.Contains(t, queryer.queries[1], test.wantLimit)
			require.NotNil(t, execution.Evidence)
		})
	}
}

// A passing rule with no failed rows has nothing to sample, and a rule type whose
// failure is a measurement has no failing row at all.
func TestExecuteSkipsSamplesWithoutFailedRows(t *testing.T) {
	t.Parallel()

	nullPercent := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
		NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullPct: proto.Float64(5)},
	}}
	rowCount := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{
		RowCount: &storepb.RowCountConfig{MinRows: proto.Int64(1)},
	}}
	for _, test := range []struct {
		name     string
		ruleType storepb.QualityRuleType
		config   *storepb.QualityRuleConfig
		result   *db.QueryResult
	}{
		{
			name:     "no failed rows",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
			config:   nullPercent,
			result:   aggregateRow([]string{"total_rows", "failed_rows"}, int64(100), int64(0)),
		},
		{
			name:     "row count has no failing row",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
			config:   rowCount,
			result:   aggregateRow([]string{"total_rows"}, int64(10)),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			queryer := &execFakeQueryer{results: []*db.QueryResult{test.result}}
			execution, err := NewExecutor().Execute(context.Background(), queryer,
				execTestResolution(storepb.Engine_MYSQL),
				execTestSnapshot(test.ruleType, test.config),
				ExecOptions{StoreSamples: true})
			require.NoError(t, err)
			require.Len(t, queryer.queries, 1, "no sample query is issued")
			require.Nil(t, execution.Evidence)
		})
	}
}

// A failed sample query must not turn a good observation into an error: the
// observation is the verdict, the sample is context.
func TestExecuteSwallowsASampleFailure(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
		NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullPct: proto.Float64(5)},
	}}
	queryer := &execFakeQueryer{
		results: []*db.QueryResult{aggregateRow([]string{"total_rows", "failed_rows"}, int64(100), int64(5))},
		errs:    []error{nil, errors.New("the sample query failed")},
	}
	execution, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_MYSQL),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, config),
		ExecOptions{StoreSamples: true})
	require.NoError(t, err)
	require.Nil(t, execution.Evidence)
	require.Zero(t, execution.Observation.SampleRows)
	require.Equal(t, int64(5), execution.Observation.FailedRows)
}

// custom_sql's sample is the user's own query wrapped: DQ never rewrites it.
func TestExecuteSamplesCustomSQLAsItsOwnRows(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_CustomSql{
		CustomSql: &storepb.CustomSQLConfig{Sql: "SELECT id, amount FROM orders WHERE amount < 0"},
	}}
	queryer := &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"failed_rows"}, int64(3)),
		{Columns: []string{"id", "amount"}, Rows: [][]any{{int64(1), float64(-5.5)}}},
	}}
	execution, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_MYSQL),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL, config),
		ExecOptions{StoreSamples: true})
	require.NoError(t, err)
	require.Contains(t, queryer.queries[1], "SELECT * FROM (SELECT id, amount FROM orders WHERE amount < 0\n) dq")
	require.NotNil(t, execution.Evidence)
	require.Equal(t, "id", execution.Evidence.GetSamples()[0].GetColumns()[0].GetColumn())
	require.Equal(t, "1", execution.Evidence.GetSamples()[0].GetColumns()[0].GetValue())
	require.Equal(t, "-5.5", execution.Evidence.GetSamples()[0].GetColumns()[1].GetValue())
}

// SamplesFromRows is the conversion boundary: every normalized value type has a
// display form, a NULL carries the null marker so it stays distinct from an empty
// string, and a long value is truncated.
func TestSamplesFromRowsFormatsValues(t *testing.T) {
	t.Parallel()

	measured := time.Date(2026, time.October, 7, 9, 30, 0, 0, time.UTC)
	long := strings.Repeat("é", maxSampleValueBytes)
	samples := SamplesFromRows(
		[]string{"text", "count", "ratio", "flag", "when", "missing", "blank", "long"},
		[][]any{{"paid", int64(42), 1.5, true, measured, nil, "", long}},
		0,
	)
	require.Nil(t, samples, "a non-positive limit means no sample")

	samples = SamplesFromRows(
		[]string{"text", "count", "ratio", "flag", "when", "missing", "blank", "long"},
		[][]any{{"paid", int64(42), 1.5, true, measured, nil, "", long}},
		20,
	)
	require.NotNil(t, samples)
	require.Len(t, samples.GetSamples(), 1)
	columns := samples.GetSamples()[0].GetColumns()
	require.Len(t, columns, 8)
	require.Equal(t, "paid", columns[0].GetValue())
	require.Equal(t, "42", columns[1].GetValue())
	require.Equal(t, "1.5", columns[2].GetValue())
	require.Equal(t, "true", columns[3].GetValue())
	require.Equal(t, "2026-10-07T09:30:00Z", columns[4].GetValue())
	require.Empty(t, columns[5].GetValue())
	require.True(t, columns[5].GetIsNull(), "a NULL value is marked instead of reading as an empty string")
	require.NotNil(t, columns[5].IsNull, "a value read from the database always carries the marker")
	require.Empty(t, columns[6].GetValue())
	require.False(t, columns[6].GetIsNull(), "an empty string is not a NULL")
	require.NotNil(t, columns[6].IsNull, "an empty string carries an explicit false marker")
	require.LessOrEqual(t, len(columns[7].GetValue()), maxSampleValueBytes)
	require.True(t, utf8.ValidString(columns[7].GetValue()))
	require.Equal(t, "long", columns[7].GetColumn())
}

// The conversion keeps the requested limit, clamps it at the maximum, tolerates a
// short row and ignores extra rows.
func TestSamplesFromRowsBoundsTheSample(t *testing.T) {
	t.Parallel()

	rows := make([][]any, 0, 120)
	for index := range 120 {
		rows = append(rows, []any{int64(index)})
	}
	samples := SamplesFromRows([]string{"id"}, rows, 10)
	require.Len(t, samples.GetSamples(), 10)

	samples = SamplesFromRows([]string{"id"}, rows, 1000)
	require.Len(t, samples.GetSamples(), maxSampleLimit)

	// A row with fewer values than columns pads with an empty value rather than
	// dropping the row or panicking; a missing value has no marker, so it is not
	// claimed to be a SQL NULL.
	samples = SamplesFromRows([]string{"id", "name"}, [][]any{{int64(1)}}, 5)
	require.Len(t, samples.GetSamples(), 1)
	require.Len(t, samples.GetSamples()[0].GetColumns(), 2)
	require.Empty(t, samples.GetSamples()[0].GetColumns()[1].GetValue())
	require.Nil(t, samples.GetSamples()[0].GetColumns()[1].IsNull)

	require.Nil(t, SamplesFromRows(nil, rows, 5))
	require.Nil(t, SamplesFromRows([]string{"id"}, nil, 5))
}

// The recorded SQL is bounded at 8 KiB on a rune boundary, so a stored result
// never holds a truncated invalid UTF-8 string. Every compiled input is bounded
// below that size, so Execute cannot reach the cut; the wrapper is pinned here and
// the rune-boundary cut itself by common.TruncateUTF8Bytes.
func TestTruncateExecutedSQL(t *testing.T) {
	t.Parallel()

	require.Equal(t, "SELECT 1", truncateExecutedSQL("SELECT 1"))

	long := "SELECT '" + strings.Repeat("é", maxExecutedSQLBytes) + "'"
	truncated := truncateExecutedSQL(long)
	require.LessOrEqual(t, len(truncated), maxExecutedSQLBytes)
	require.True(t, utf8.ValidString(truncated))
	require.NotEmpty(t, truncated)
}

// TestExecutePassesCompiledArguments pins the argument contract: the compiled
// placeholders and the bound values reach the queryer together. A rule with a
// filter and range bounds used to send the SQL without its arguments, which the
// driver refused with "expected N arguments, got 0".
func TestExecutePassesCompiledArguments(t *testing.T) {
	t.Parallel()

	minValue := "10"
	maxValue := "100"
	config := &storepb.QualityRuleConfig{
		Config: &storepb.QualityRuleConfig_Range{Range: &storepb.RangeConfig{
			Column: "amount",
			Min:    &minValue,
			Max:    &maxValue,
		}},
		Filter: &storepb.QualityFilter{Clauses: []*storepb.QualityFilterClause{
			{Column: "status", Op: storepb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_EQ, Values: []string{"paid"}},
		}},
	}
	queryer := &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"total_rows", "failed_rows"}, int64(10), int64(0)),
	}}
	_, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_POSTGRES),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE, config),
		ExecOptions{StoreSamples: false})
	require.NoError(t, err)
	require.Len(t, queryer.args, 1)
	require.Equal(t, []any{"paid", int64(10), int64(100)}, queryer.args[0])
}

// A PostgreSQL money column arrives as decorated currency text; the aggregate
// observation must read the number out of it, and a rendering with no number in it
// is BAD_DATA rather than a silent zero.
func TestExecuteParsesDecoratedMoneyValues(t *testing.T) {
	t.Parallel()

	resolution := execTestResolution(storepb.Engine_POSTGRES)
	resolution.Target.Columns = append(resolution.Target.Columns,
		ColumnInfo{Name: "balance", Type: "money", Kind: ColumnKindNumeric})
	config := aggregateConfig("balance", storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM,
		proto.Float64(0), proto.Float64(1000000))

	for _, test := range []struct {
		name string
		text string
		want float64
	}{
		{name: "plain number", text: "1.25", want: 1.25},
		{name: "currency symbol and thousands separator", text: "$1,234.50", want: 1234.5},
		{name: "parentheses mean negative", text: "($1.25)", want: -1.25},
		{name: "comma-decimal locale", text: "1.234,50", want: 1234.5},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			queryer := &execFakeQueryer{results: []*db.QueryResult{
				aggregateRow([]string{"total_rows", "observed"}, int64(10), test.text),
			}}
			execution, err := NewExecutor().Execute(context.Background(), queryer, resolution,
				execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE, config), ExecOptions{})
			require.NoError(t, err)
			require.InDelta(t, test.want, execution.Observation.Observed, 1e-9)
		})
	}

	queryer := &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"total_rows", "observed"}, int64(10), "not money"),
	}}
	_, err := NewExecutor().Execute(context.Background(), queryer, resolution,
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE, config), ExecOptions{})
	require.Error(t, err)
	code, _ := ClassifyError(err)
	require.Equal(t, ErrCodeBadData, code)
}

// TestExecuteAppliesTheContractFilter pins that a snapshot's contract filter
// reaches the executed statement: the rule's own filter and the target's contract
// filter are both present, the rule's clauses first, and the bound values follow
// the same order. The contract filter is not stored on the rule, so it has to be
// carried by the snapshot the executor receives.
func TestExecuteAppliesTheContractFilter(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{
		Config: &storepb.QualityRuleConfig_RowCount{RowCount: &storepb.RowCountConfig{MinRows: proto.Int64(1)}},
		Filter: &storepb.QualityFilter{Clauses: []*storepb.QualityFilterClause{
			{Column: "status", Op: storepb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_EQ, Values: []string{"paid"}},
		}},
	}
	snapshot := execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, config)
	snapshot.ContractFilter = &storepb.QualityFilter{Clauses: []*storepb.QualityFilterClause{
		{Column: "amount", Op: storepb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_GTE, Values: []string{"10"}},
	}}
	queryer := &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"total_rows"}, int64(42)),
	}}
	execution, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_MYSQL), snapshot, ExecOptions{})
	require.NoError(t, err)
	require.Len(t, queryer.queries, 1)
	require.Contains(t, queryer.queries[0], "`status` = ?")
	require.Contains(t, queryer.queries[0], "AND `amount` >= ?")
	require.Equal(t, []any{"paid", int64(10)}, queryer.args[0])
	require.Contains(t, execution.ExecutedSQL, "`amount` >= ?")
}

// TestExecuteRejectsAMalformedContractFilter pins the executor's refusal of a
// contract filter whose shape is wrong: it is stored data outside the rule, so the
// executor reports an Invalid error instead of executing a wider statement.
func TestExecuteRejectsAMalformedContractFilter(t *testing.T) {
	t.Parallel()

	snapshot := execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, contractRowCountConfig())
	snapshot.ContractFilter = &storepb.QualityFilter{Clauses: []*storepb.QualityFilterClause{
		// Missing the operator.
		{Column: "status"},
	}}
	queryer := &execFakeQueryer{}
	_, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_MYSQL), snapshot, ExecOptions{})
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	require.Empty(t, queryer.queries, "a malformed contract filter must not run a query")
}

// TestExecuteFailureSampleCarriesTheContractFilter pins the second statement one
// execution may run: the failed-row sample must select from the same filtered rows
// as the aggregate, so the contract filter is part of it too (it reuses the same
// CompileInput).
func TestExecuteFailureSampleCarriesTheContractFilter(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
		NullPercent: &storepb.NullPercentConfig{Column: "email", MaxNullPct: proto.Float64(5)},
	}}
	snapshot := execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, config)
	snapshot.ContractFilter = &storepb.QualityFilter{Clauses: []*storepb.QualityFilterClause{
		{Column: "amount", Op: storepb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_GTE, Values: []string{"10"}},
	}}
	queryer := &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"total_rows", "failed_rows"}, int64(100), int64(5)),
		{Columns: []string{"id", "email"}, Rows: [][]any{{int64(7), nil}}},
	}}
	_, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_MYSQL), snapshot,
		ExecOptions{StoreSamples: true, SampleLimit: 2})
	require.NoError(t, err)
	require.Len(t, queryer.queries, 2)
	require.Contains(t, queryer.queries[1], "`amount` >= ?")
	require.Equal(t, []any{int64(10)}, queryer.args[1])
}
