package dataquality

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// TestSameMeasurement keeps the two halves of the baseline restart rule apart:
// editing a bound must not drop the history a learned bound reads, while editing
// what the check measures must.
func TestSameMeasurement(t *testing.T) {
	t.Parallel()

	threshold := func(value float64) *float64 { return &value }

	base := func() *storepb.QualityRuleConfig {
		return &storepb.QualityRuleConfig{
			Config: &storepb.QualityRuleConfig_Unique{Unique: &storepb.UniqueConfig{
				Column:        "email",
				FailThreshold: threshold(5),
			}},
			ThresholdMetric: storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_COUNT,
		}
	}

	tests := []struct {
		name    string
		mutate  func(*storepb.QualityRuleConfig)
		isEqual bool
	}{
		{
			name:    "an unchanged definition measures the same thing",
			mutate:  func(*storepb.QualityRuleConfig) {},
			isEqual: true,
		},
		{
			name: "editing the failure bound measures the same thing",
			mutate: func(config *storepb.QualityRuleConfig) {
				config.GetUnique().FailThreshold = threshold(999)
			},
			isEqual: true,
		},
		{
			name: "adding a warning bound measures the same thing",
			mutate: func(config *storepb.QualityRuleConfig) {
				config.GetUnique().WarnThreshold = threshold(3)
			},
			isEqual: true,
		},
		{
			name: "switching to a learned baseline measures the same thing",
			mutate: func(config *storepb.QualityRuleConfig) {
				config.ThresholdMode = storepb.QualityThresholdMode_QUALITY_THRESHOLD_MODE_BASELINE
				config.Baseline = &storepb.QualityBaseline{
					Sensitivity: storepb.QualityBaselineSensitivity_QUALITY_BASELINE_SENSITIVITY_STRICT,
					MinSamples:  10,
					WindowDays:  30,
				}
			},
			isEqual: true,
		},
		{
			name: "changing the empty-data behavior measures the same thing",
			mutate: func(config *storepb.QualityRuleConfig) {
				config.OnEmpty = storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_PASS
			},
			isEqual: true,
		},
		{
			name: "changing the query timeout measures the same thing",
			mutate: func(config *storepb.QualityRuleConfig) {
				config.TimeoutSeconds = 120
			},
			isEqual: true,
		},
		{
			name: "changing the checked column measures something else",
			mutate: func(config *storepb.QualityRuleConfig) {
				config.GetUnique().Column = "phone"
			},
			isEqual: false,
		},
		{
			name: "narrowing the filter measures something else",
			mutate: func(config *storepb.QualityRuleConfig) {
				config.Filter = &storepb.QualityFilter{Clauses: []*storepb.QualityFilterClause{{
					Column: "region",
					Op:     storepb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_EQ,
					Values: []string{"emea"},
				}}}
			},
			isEqual: false,
		},
		{
			name: "switching the threshold unit measures something else",
			mutate: func(config *storepb.QualityRuleConfig) {
				config.ThresholdMetric = storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_PERCENT
			},
			isEqual: false,
		},
		{
			name: "changing the sampling measures something else",
			mutate: func(config *storepb.QualityRuleConfig) {
				config.Sampling = &storepb.QualityRuleSampling{
					Method: &storepb.QualityRuleSampling_MaxRows{MaxRows: 100},
				}
			},
			isEqual: false,
		},
		{
			name: "changing the rule type measures something else",
			mutate: func(config *storepb.QualityRuleConfig) {
				config.Config = &storepb.QualityRuleConfig_NullPercent{
					NullPercent: &storepb.NullPercentConfig{Column: "email"},
				}
			},
			isEqual: false,
		},
		{
			name: "counting NULLs as a value measures something else",
			mutate: func(config *storepb.QualityRuleConfig) {
				config.GetUnique().CountNulls = true
			},
			isEqual: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			left := base()
			right := base()
			test.mutate(right)
			require.Equal(t, test.isEqual, SameMeasurement(left, right))
			// The comparison is symmetric: a definition change is the same change
			// whichever side it is written on.
			require.Equal(t, test.isEqual, SameMeasurement(right, left))
		})
	}
}

// TestSameMeasurementHidesEveryDeclaredBound pins the per-type threshold paths:
// for every type that can learn a bound, changing the fields the spec calls bounds
// must leave the measurement unchanged.
func TestSameMeasurementHidesEveryDeclaredBound(t *testing.T) {
	t.Parallel()

	for _, spec := range ruleTypeSpecs {
		if _, ok := SupportsBaseline(spec.Type); !ok {
			continue
		}
		config := baselineConfigFor(spec.Type)
		require.NotNil(t, config, spec.Type.String())
		other := baselineConfigFor(spec.Type)
		for _, path := range spec.ThresholdPaths {
			require.NotEmpty(t, path)
			// Removing the declared bound is what a check switching to a learned
			// baseline does; it must not look like a different measurement.
			clearConfigPath(other, strings.Split(path, "."))
		}
		require.True(t, SameMeasurement(config, other), "%s measures the same thing without its bounds", spec.Type)
	}
}

// baselineConfigFor builds the smallest config of one type that carries a bound,
// so the mask can be exercised per type.
func baselineConfigFor(ruleType storepb.QualityRuleType) *storepb.QualityRuleConfig {
	threshold := func(value float64) *float64 { return &value }
	integer := func(value int64) *int64 { return &value }
	pointerString := func(value string) *string { return &value }
	column := "column_a"
	switch ruleType {
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{
			RowCount: &storepb.RowCountConfig{MinRows: integer(1), MaxRows: integer(100)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_NullPercent{
			NullPercent: &storepb.NullPercentConfig{Column: column, MaxNullPct: threshold(5)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Unique{
			Unique: &storepb.UniqueConfig{Column: column, FailThreshold: threshold(1)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_UniqueCombination{
			UniqueCombination: &storepb.UniqueCombinationConfig{Columns: []string{column}, FailThreshold: threshold(1)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_AcceptedValues{
			AcceptedValues: &storepb.AcceptedValuesConfig{Column: column, FailThreshold: threshold(1)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Range{
			Range: &storepb.RangeConfig{Column: column, Min: pointerString("0"), FailThreshold: threshold(1)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Regex{
			Regex: &storepb.RegexConfig{Column: column, Pattern: "^a", FailThreshold: threshold(1)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_StringLength{
			StringLength: &storepb.StringLengthConfig{Column: column, MinLen: integer(1), FailThreshold: threshold(1)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_ReferentialIntegrity{
			ReferentialIntegrity: &storepb.ReferentialIntegrityConfig{
				ChildColumn: column, ParentTable: "other", ParentColumn: "id", FailThreshold: threshold(1)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_CrossColumn{
			CrossColumn: &storepb.CrossColumnConfig{
				LeftColumn: column, RightColumn: "column_b", Op: storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_EQ,
				FailThreshold: threshold(1)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Freshness{
			Freshness: &storepb.FreshnessConfig{TimestampColumn: column, MaxLagSeconds: 3600}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_CustomSql{
			CustomSql: &storepb.CustomSQLConfig{Sql: "SELECT 1", FailThreshold: threshold(1)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_CelExpression{
			CelExpression: &storepb.CelExpressionConfig{Expression: "1 == 1", Columns: []string{column}, FailThreshold: threshold(1)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_GROUP_CHECK:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_GroupCheck{
			GroupCheck: &storepb.GroupCheckConfig{
				Columns: []string{column}, MinRowsPerGroup: integer(1), FailThreshold: threshold(1)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Aggregate{
			Aggregate: &storepb.AggregateConfig{
				Column: column, Function: storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM,
				Min: threshold(0), Max: threshold(100)}}}
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE:
		return &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_StandardCode{
			StandardCode: &storepb.StandardCodeConfig{Column: column, FailThreshold: threshold(1)}}}
	default:
		return nil
	}
}
