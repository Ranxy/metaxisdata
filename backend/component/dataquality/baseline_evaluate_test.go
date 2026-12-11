package dataquality

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// baselineUniqueConfig is a unique check in BASELINE mode over the validation
// target's amount column, with no static bound at all.
func baselineUniqueConfig() *storepb.QualityRuleConfig {
	return &storepb.QualityRuleConfig{
		Config:        &storepb.QualityRuleConfig_Unique{Unique: &storepb.UniqueConfig{Column: "amount"}},
		ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
		Baseline: &storepb.QualityBaseline{
			Sensitivity: storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD,
			MinSamples:  7,
		},
	}
}

// upperBoundStats builds the learned bound a one-sided check would carry.
func upperBoundStats(warn, fail float64) *BaselineStats {
	return &BaselineStats{
		Median:      1,
		MAD:         0.5,
		SampleSize:  10,
		WindowStart: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		WindowEnd:   time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
		Sensitivity: storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD,
		Direction:   storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UPPER,
		FailUpper:   &fail,
		WarnUpper:   &warn,
	}
}

// TestEvaluateReportsAColdStartAsNotEvaluated pins that an unlearned bound judges
// nothing: claiming PASS would say the data was checked against a criterion that
// does not exist.
func TestEvaluateReportsAColdStartAsNotEvaluated(t *testing.T) {
	t.Parallel()

	state := Evaluate(RuleSnapshot{Type: storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, Config: baselineUniqueConfig()},
		Observation{TotalRows: 100}, time.Now())
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, state.Status)
	require.Nil(t, state.Thresholds.GetBaseline())
}

// TestEvaluateJudgesAgainstLearnedBounds pins the three verdicts against a bound
// no person typed.
func TestEvaluateJudgesAgainstLearnedBounds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		failed   int64
		expected storepb.QualityStatus
	}{
		{name: "inside the band passes", failed: 1, expected: storepb.QualityStatus_QUALITY_STATUS_PASS},
		{name: "past the warning bound warns", failed: 3, expected: storepb.QualityStatus_QUALITY_STATUS_WARN},
		{name: "past the failure bound fails", failed: 9, expected: storepb.QualityStatus_QUALITY_STATUS_FAIL},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			state := Evaluate(RuleSnapshot{Type: storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, Config: baselineUniqueConfig()},
				Observation{Observed: float64(test.failed), FailedRows: test.failed, TotalRows: 100,
					BaselineStats: upperBoundStats(2, 5)}, time.Now())
			require.Equal(t, test.expected, state.Status)
		})
	}
}

// TestEvaluateRecordsTheBaselineItJudgedWith pins the audit trail: the verdict
// carries the evidence behind the bound, so a result stays explainable after the
// history moved on.
func TestEvaluateRecordsTheBaselineItJudgedWith(t *testing.T) {
	t.Parallel()

	state := Evaluate(RuleSnapshot{Type: storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, Config: baselineUniqueConfig()},
		Observation{Observed: 9, FailedRows: 9, TotalRows: 100, BaselineStats: upperBoundStats(2, 5)}, time.Now())
	baseline := state.Thresholds.GetBaseline()
	require.NotNil(t, baseline)
	require.Equal(t, 1.0, baseline.GetMedian())
	require.Equal(t, 10, int(baseline.GetSampleSize()))
	require.Equal(t, storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UPPER, baseline.GetDirection())
	require.NotNil(t, baseline.FailUpper)
	require.Equal(t, 5.0, baseline.GetFailUpper())
	// The parent snapshot still carries the bounds applyThresholds compares with.
	require.Equal(t, 5.0, state.Thresholds.GetFailValue())
}

// TestEvaluateJudgesATwoSidedBaselineFromBothSides pins that a two-sided type
// learns an interval rather than a ceiling.
func TestEvaluateJudgesATwoSidedBaselineFromBothSides(t *testing.T) {
	t.Parallel()

	failLower, warnLower, warnUpper, failUpper := 900.0, 950.0, 1050.0, 1100.0
	config := &storepb.QualityRuleConfig{
		Config:        &storepb.QualityRuleConfig_RowCount{RowCount: &storepb.RowCountConfig{}},
		ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
		Baseline:      &storepb.QualityBaseline{Direction: storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_BOTH},
	}
	stats := &BaselineStats{
		Median:      1000,
		MAD:         25,
		SampleSize:  10,
		Sensitivity: storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD,
		Direction:   storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_BOTH,
		FailLower:   &failLower,
		WarnLower:   &warnLower,
		WarnUpper:   &warnUpper,
		FailUpper:   &failUpper,
	}

	tests := []struct {
		name     string
		observed float64
		expected storepb.QualityStatus
	}{
		{name: "inside the interval passes", observed: 1000, expected: storepb.QualityStatus_QUALITY_STATUS_PASS},
		{name: "a rise past the warning bound warns", observed: 1060, expected: storepb.QualityStatus_QUALITY_STATUS_WARN},
		{name: "a rise past the failure bound fails", observed: 1200, expected: storepb.QualityStatus_QUALITY_STATUS_FAIL},
		{name: "a drop past the failure bound fails", observed: 800, expected: storepb.QualityStatus_QUALITY_STATUS_FAIL},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			state := Evaluate(RuleSnapshot{Type: storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, Config: config},
				Observation{Observed: test.observed, TotalRows: int64(test.observed), BaselineStats: stats}, time.Now())
			require.Equal(t, test.expected, state.Status)
		})
	}
}

// TestEvaluateKeepsTheStaticVerdictWhenNoModeIsSet is the compatibility guard: a
// config written before the mode existed must judge exactly as it always did.
func TestEvaluateKeepsTheStaticVerdictWhenNoModeIsSet(t *testing.T) {
	t.Parallel()

	fail := 5.0
	warn := 2.0
	config := &storepb.QualityRuleConfig{
		Config: &storepb.QualityRuleConfig_Unique{Unique: &storepb.UniqueConfig{
			Column: "amount", FailThreshold: &fail, WarnThreshold: &warn,
		}},
	}
	// A learned bound supplied to a static check is ignored: nothing reads it.
	state := Evaluate(RuleSnapshot{Type: storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, Config: config},
		Observation{Observed: 3, FailedRows: 3, TotalRows: 100, BaselineStats: upperBoundStats(2, 5)}, time.Now())
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_WARN, state.Status)
	require.Nil(t, state.Thresholds.GetBaseline())
	require.Equal(t, 5.0, state.Thresholds.GetFailValue())
}

// TestValidateConfigAcceptsALearnedBaselineWithoutBounds pins that a check which
// learns its bounds may carry none, which is the config the editor's automatic
// mode writes.
func TestValidateConfigAcceptsALearnedBaselineWithoutBounds(t *testing.T) {
	t.Parallel()

	target := validationTarget(storepb.Engine_POSTGRES)
	for _, test := range []struct {
		name     string
		ruleType storepb.QualityRuleType
		config   *storepb.QualityRuleConfig
	}{
		{
			name:     "row count",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
			config: &storepb.QualityRuleConfig{
				Config:        &storepb.QualityRuleConfig_RowCount{RowCount: &storepb.RowCountConfig{}},
				ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
			},
		},
		{
			name:     "null percent",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
			config: &storepb.QualityRuleConfig{
				Config:        &storepb.QualityRuleConfig_NullPercent{NullPercent: &storepb.NullPercentConfig{Column: "amount"}},
				ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
			},
		},
		{
			name:     "freshness",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
			config: &storepb.QualityRuleConfig{
				Config:        &storepb.QualityRuleConfig_Freshness{Freshness: &storepb.FreshnessConfig{TimestampColumn: "created_at"}},
				ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
			},
		},
		{
			name:     "aggregate",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
			config: &storepb.QualityRuleConfig{
				Config: &storepb.QualityRuleConfig_Aggregate{Aggregate: &storepb.AggregateConfig{
					Column: "amount", Function: storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM,
				}},
				ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, ValidateConfig(target, test.ruleType, test.config))
		})
	}
}

// TestValidateConfigRefusesALearnedBaselineWithStaticSettings pins that the stored
// config means what the reviewer saw: settings nothing reads are refused instead of
// silently ignored.
func TestValidateConfigRefusesALearnedBaselineWithStaticSettings(t *testing.T) {
	t.Parallel()

	target := validationTarget(storepb.Engine_POSTGRES)
	fail := 5.0
	static := &storepb.QualityRuleConfig{
		Config: &storepb.QualityRuleConfig_Unique{Unique: &storepb.UniqueConfig{
			Column: "amount", FailThreshold: &fail,
		}},
		Baseline: &storepb.QualityBaseline{MinSamples: 10},
	}
	err := ValidateConfig(target, storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, static)
	require.Error(t, err)
	require.Contains(t, err.Error(), "threshold_mode")
}

// TestValidateConfigRefusesALearnedBaselineWhereItCannotWork pins the four
// refusals and the one-sided direction rule.
func TestValidateConfigRefusesALearnedBaselineWhereItCannotWork(t *testing.T) {
	t.Parallel()

	target := validationTarget(storepb.Engine_POSTGRES)
	tests := []struct {
		name     string
		ruleType storepb.QualityRuleType
		config   *storepb.QualityRuleConfig
		contains string
	}{
		{
			name:     "row count change already compares two observations",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE,
			config: &storepb.QualityRuleConfig{
				Config:        &storepb.QualityRuleConfig_RowCountChange{RowCountChange: &storepb.RowCountChangeConfig{}},
				ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
			},
			contains: "cannot learn its bounds",
		},
		{
			name:     "a one-sided type cannot bound its lower side",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
			config: &storepb.QualityRuleConfig{
				Config:        &storepb.QualityRuleConfig_Unique{Unique: &storepb.UniqueConfig{Column: "amount"}},
				ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
				Baseline:      &storepb.QualityBaseline{Direction: storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_BOTH},
			},
			contains: "UPPER",
		},
		{
			name:     "the window cannot exceed the retention",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
			config: &storepb.QualityRuleConfig{
				Config:        &storepb.QualityRuleConfig_Unique{Unique: &storepb.UniqueConfig{Column: "amount"}},
				ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
				Baseline:      &storepb.QualityBaseline{WindowDays: BaselineMaxWindowDays + 1},
			},
			contains: "window_days",
		},
		{
			name:     "the minimum sample count has a floor",
			ruleType: storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
			config: &storepb.QualityRuleConfig{
				Config:        &storepb.QualityRuleConfig_Unique{Unique: &storepb.UniqueConfig{Column: "amount"}},
				ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
				Baseline:      &storepb.QualityBaseline{MinSamples: 1},
			},
			contains: "min_samples",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateConfig(target, test.ruleType, test.config)
			require.Error(t, err)
			require.Contains(t, err.Error(), test.contains)
		})
	}
}

// TestNormalizeBaselineOptionsFallsBackToTheWorkspaceDefaults pins the resolution
// order: a rule that names nothing inherits the workspace policy.
func TestNormalizeBaselineOptionsFallsBackToTheWorkspaceDefaults(t *testing.T) {
	t.Parallel()

	defaults := BaselineDefaults{
		WindowDays:  30,
		MinSamples:  10,
		Sensitivity: storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_LOOSE,
	}
	inherited := NormalizeBaselineOptions(&storepb.QualityRuleConfig{}, defaults)
	require.Equal(t, 30, inherited.WindowDays)
	require.Equal(t, 10, inherited.MinSamples)
	require.Equal(t, storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_LOOSE, inherited.Sensitivity)

	narrowed := NormalizeBaselineOptions(&storepb.QualityRuleConfig{Baseline: &storepb.QualityBaseline{
		WindowDays:  7,
		MinSamples:  5,
		Sensitivity: storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STRICT,
	}}, defaults)
	require.Equal(t, 7, narrowed.WindowDays)
	require.Equal(t, 5, narrowed.MinSamples)
	require.Equal(t, storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STRICT, narrowed.Sensitivity)

	// A rule cannot ask for a window the retention cannot supply.
	clamped := NormalizeBaselineOptions(&storepb.QualityRuleConfig{Baseline: &storepb.QualityBaseline{
		WindowDays: BaselineMaxWindowDays + 30,
	}}, defaults)
	require.Equal(t, BaselineMaxWindowDays, clamped.WindowDays)
}

// TestEvaluateReportsAFreshnessCheckWithoutATimestampAsNotEvaluated pins the
// empty-data contract on the learned path: the static judge checks the timestamp
// before the lag, so a learned bound must not read the zero lag as an observation
// and pass a staleness check on a table that holds no rows.
func TestEvaluateReportsAFreshnessCheckWithoutATimestampAsNotEvaluated(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{
		Config:        &storepb.QualityRuleConfig_Freshness{Freshness: &storepb.FreshnessConfig{TimestampColumn: "created_at"}},
		ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
	}
	state := Evaluate(RuleSnapshot{Type: storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS, Config: config},
		Observation{Observed: 0, BaselineStats: upperBoundStats(100, 200)}, time.Now())
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, state.Status)
}

// TestEvaluateJudgesAFreshnessCheckWithATimestamp pins the other half: once there
// is a timestamp, the lag is judged like any other one-sided quantity.
func TestEvaluateJudgesAFreshnessCheckWithATimestamp(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{
		Config:        &storepb.QualityRuleConfig_Freshness{Freshness: &storepb.FreshnessConfig{TimestampColumn: "created_at"}},
		ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
	}
	observed := time.Now().Add(-10 * time.Minute)
	state := Evaluate(RuleSnapshot{Type: storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS, Config: config},
		Observation{Observed: 9000, MaxTimestamp: &observed, BaselineStats: upperBoundStats(100, 200)}, time.Now())
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_FAIL, state.Status)
}

// TestLearnedAndStaticAgreeOnEmptyObservations is the guard for the rule the learned
// path must share with the static one: an observation that measured nothing is decided
// by on_empty, never by a bound. A learned bound would read the zero as a measurement
// and turn an empty table, filter or timestamp into a PASS.
//
// The two row types whose zero IS a value — row count and a custom statement — are
// excluded by construction, because both modes judge them.
func TestLearnedAndStaticAgreeOnEmptyObservations(t *testing.T) {
	t.Parallel()

	emptyStatuses := []storepb.QualityEmptyBehavior{
		storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_UNSPECIFIED,
		storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_PASS,
		storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_FAIL,
		storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_NOT_EVALUATED,
	}
	fail, warn := 1000.0, 500.0
	stats := &BaselineStats{
		Median:      1,
		SampleSize:  10,
		Direction:   storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UPPER,
		FailUpper:   &fail,
		WarnUpper:   &warn,
		Sensitivity: storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD,
	}
	for _, spec := range ruleTypeSpecs {
		if _, ok := SupportsBaseline(spec.Type); !ok {
			continue
		}
		if !spec.CountsTotal &&
			spec.Type != storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT &&
			spec.Type != storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS &&
			spec.Type != storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE {
			continue
		}
		config := baselineConfigFor(spec.Type)
		require.NotNil(t, config, spec.Type.String())
		// The observation measured nothing: no rows, no failures, a NULL aggregate and
		// no newest timestamp.
		observation := Observation{TotalRows: 0, FailedRows: 0}
		if spec.Type == storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE {
			observation.ObservedNull = true
		}
		for _, onEmpty := range emptyStatuses {
			staticConfig, ok := proto.Clone(config).(*storepb.QualityRuleConfig)
			require.True(t, ok)
			staticConfig.OnEmpty = onEmpty
			baselineConfig, ok := proto.Clone(config).(*storepb.QualityRuleConfig)
			require.True(t, ok)
			baselineConfig.OnEmpty = onEmpty
			baselineConfig.ThresholdMode = storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE
			baselineObservation := observation
			baselineObservation.BaselineStats = stats

			static := Evaluate(RuleSnapshot{Type: spec.Type, Config: staticConfig}, observation, time.Now())
			learned := Evaluate(RuleSnapshot{Type: spec.Type, Config: baselineConfig}, baselineObservation, time.Now())
			require.Equal(t, static.Status, learned.Status,
				"%s with on_empty=%s", spec.Type, onEmpty.String())
		}
	}
}
