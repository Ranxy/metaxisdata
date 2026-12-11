package dataquality

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// baselineOptionsFor returns a policy with the given sensitivity, anchored now.
func baselineOptionsFor(sensitivity storepb.QualityBaselineSensitivity) BaselineOptions {
	return BaselineOptions{
		WindowDays:  BaselineDefaultWindowDays,
		MinSamples:  BaselineDefaultMinSamples,
		Sensitivity: sensitivity,
		Now:         time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC),
	}
}

// TestResolveBaselineIgnoresOneOutlier pins the reason the arithmetic is robust:
// a single catastrophic observation must not widen the bound, which a mean and a
// standard deviation would do for days afterwards.
func TestResolveBaselineIgnoresOneOutlier(t *testing.T) {
	t.Parallel()

	values := []float64{100, 102, 98, 101, 99, 100, 103, 97, 100, 1000}
	stats, ok := ResolveBaseline(values, TrendUnitCount, true, baselineOptionsFor(storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD))
	require.True(t, ok)
	require.Equal(t, 100.0, stats.Median)
	// The outlier sits at rank 10 of 10, so the median absolute deviation is the
	// middle of the ordinary deviations, not the 900 of the outlier.
	require.Equal(t, 1.5, stats.MAD)
	require.NotNil(t, stats.FailUpper)
	// A mean + 3 standard deviations would land near 460; the robust bound stays
	// within a few rows of the center.
	require.Greater(t, *stats.FailUpper, 100.0)
	require.Less(t, *stats.FailUpper, 120.0)
}

// TestResolveBaselineGivesAConstantSeriesARelativeBand pins the degenerate case:
// a window whose deviation is exactly zero must still tolerate ordinary noise,
// otherwise one added row would fail every check on a stable table.
func TestResolveBaselineGivesAConstantSeriesARelativeBand(t *testing.T) {
	t.Parallel()

	values := make([]float64, 14)
	for i := range values {
		values[i] = 1_000_000
	}
	stats, ok := ResolveBaseline(values, TrendUnitCount, true, baselineOptionsFor(storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD))
	require.True(t, ok)
	require.Equal(t, 0.0, stats.MAD)
	require.NotNil(t, stats.FailUpper)
	// One percent of a million: an ordinary daily swing passes, a real change does not.
	require.Equal(t, 1_010_000.0, *stats.FailUpper)
	require.NotNil(t, stats.WarnUpper)
	require.Less(t, *stats.WarnUpper, *stats.FailUpper)
}

// TestResolveBaselineKeepsZeroToleranceForAnAllZeroSeries pins the other
// degenerate case: a check that has never seen a violation keeps the zero
// tolerance a static threshold of zero would give it.
func TestResolveBaselineKeepsZeroToleranceForAnAllZeroSeries(t *testing.T) {
	t.Parallel()

	values := make([]float64, 14)
	stats, ok := ResolveBaseline(values, TrendUnitCount, false, baselineOptionsFor(storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD))
	require.True(t, ok)
	require.Equal(t, 0.0, stats.MAD)
	require.NotNil(t, stats.FailUpper)
	require.Equal(t, 0.0, *stats.FailUpper)
	require.Equal(t, storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UPPER, stats.Direction)
}

// TestResolveBaselineRefusesAHistoryThatIsTooShort pins the cold start: an
// unlearned bound is not derived from whatever few points exist.
func TestResolveBaselineRefusesAHistoryThatIsTooShort(t *testing.T) {
	t.Parallel()

	_, ok := ResolveBaseline([]float64{1, 2, 3}, TrendUnitCount, false,
		baselineOptionsFor(storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD))
	require.False(t, ok)
}

// TestResolveBaselineForcesOneSidedTypesToAnUpperBound pins that a request for a
// lower bound on a type that can only get worse upward is honored as an upper
// bound rather than inventing a failure mode the type does not have.
func TestResolveBaselineForcesOneSidedTypesToAnUpperBound(t *testing.T) {
	t.Parallel()

	options := baselineOptionsFor(storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD)
	options.Direction = storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_BOTH
	stats, ok := ResolveBaseline([]float64{10, 11, 12, 10, 11, 12, 11}, TrendUnitPercent, false, options)
	require.True(t, ok)
	require.Equal(t, storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_UPPER, stats.Direction)
	require.Nil(t, stats.FailLower)
	require.NotNil(t, stats.FailUpper)
}

// TestResolveBaselineRoundsBoundsOutward pins that a learned bound is never
// stricter than the history it came from: an upper bound rounds up, a lower bound
// rounds down.
func TestResolveBaselineRoundsBoundsOutward(t *testing.T) {
	t.Parallel()

	options := baselineOptionsFor(storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STRICT)
	options.Direction = storepb.QualityBaselineDirection_QUALITY_BASELINE_DIRECTION_BOTH
	stats, ok := ResolveBaseline([]float64{10, 12, 11, 13, 10, 12, 11}, TrendUnitCount, true, options)
	require.True(t, ok)
	require.NotNil(t, stats.FailLower)
	require.NotNil(t, stats.FailUpper)
	require.LessOrEqual(t, *stats.FailLower, stats.Median)
	require.GreaterOrEqual(t, *stats.FailUpper, stats.Median)
	// Count bounds are whole rows.
	require.Equal(t, *stats.FailLower, float64(int64(*stats.FailLower)))
	require.Equal(t, *stats.FailUpper, float64(int64(*stats.FailUpper)))
}

// TestBaselineKeepsTheWarnBandInsideTheFailBand is the invariant applyThresholds
// relies on: a looser sensitivity produces a wider band on the same history.
func TestBaselineKeepsTheWarnBandInsideTheFailBand(t *testing.T) {
	t.Parallel()

	values := []float64{10, 11, 12, 10, 11, 12, 11, 10, 12, 11}
	for _, sensitivity := range []storepb.QualityBaselineSensitivity{
		storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_LOOSE,
		storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD,
		storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STRICT,
	} {
		stats, ok := ResolveBaseline(values, TrendUnitCount, false, baselineOptionsFor(sensitivity))
		require.True(t, ok)
		require.NotNil(t, stats.WarnUpper)
		require.NotNil(t, stats.FailUpper)
		require.LessOrEqual(t, *stats.WarnUpper, *stats.FailUpper, sensitivity.String())
	}
}

// TestBaselineFromHistoryNormalizesThePercentUnit pins that the bound is learned
// in the unit the check judges in: the stored value of a PERCENT check is a raw
// failure count, and a count learned from it would be a different rule.
func TestBaselineFromHistoryNormalizesThePercentUnit(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{
		Config:        &storepb.QualityRuleConfig_NullPercent{NullPercent: &storepb.NullPercentConfig{Column: "email"}},
		ThresholdMode: storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE,
	}
	samples := make([]BaselineSample, 0, 10)
	for i := 0; i < 10; i++ {
		observed := float64(i) // the stored null count
		samples = append(samples, BaselineSample{Observed: &observed, FailedRows: int64(i), TotalRows: 100})
	}
	stats, ok := BaselineFromHistory(storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, config, samples,
		baselineOptionsFor(storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STANDARD))
	require.True(t, ok)
	// The percentage of the same counts is a tenth of the count.
	require.Equal(t, 4.5, stats.Median)
	require.NotNil(t, stats.FailUpper)
	require.Less(t, *stats.FailUpper, 20.0)
}

// TestSupportsBaselineRefusesTheTypesWithoutAScalarObservation pins which types a
// learned bound is refused for, and that each refusal explains itself.
func TestSupportsBaselineRefusesTheTypesWithoutAScalarObservation(t *testing.T) {
	t.Parallel()

	for _, ruleType := range []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_SEGMENT_CHECK,
	} {
		reason, ok := SupportsBaseline(ruleType)
		require.False(t, ok, ruleType.String())
		require.NotEmpty(t, reason, ruleType.String())
	}
	for _, ruleType := range []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
	} {
		_, ok := SupportsBaseline(ruleType)
		require.True(t, ok, ruleType.String())
	}
}

// TestSupportsBaselineCoversEveryTypeThatCanBaseline pins the completeness rule:
// a type that may learn its bounds must declare the fields that are bounds rather
// than measurement inputs, or SameMeasurement would reset its history on a
// threshold edit.
func TestSupportsBaselineCoversEveryTypeThatCanBaseline(t *testing.T) {
	t.Parallel()

	for _, spec := range ruleTypeSpecs {
		if _, ok := SupportsBaseline(spec.Type); !ok {
			continue
		}
		require.NotEmpty(t, spec.ThresholdPaths, "%s can learn a baseline but declares no threshold paths", spec.Type)
	}
}
