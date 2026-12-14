package dataquality

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// testSpecFor returns the descriptor of one rule type or fails the test.
func testSpecFor(t *testing.T, ruleType storepb.QualityRuleType) ruleTypeSpec {
	t.Helper()
	for _, spec := range ruleTypeSpecs {
		if spec.Type == ruleType {
			return spec
		}
	}
	t.Fatalf("no rule type spec for %s", ruleType)
	return ruleTypeSpec{}
}

// ruleTypesWith returns the rule types whose descriptor matches, in proto order.
func ruleTypesWith(match func(ruleTypeSpec) bool) []storepb.QualityRuleType {
	types := make([]storepb.QualityRuleType, 0, len(ruleTypeSpecs))
	for _, spec := range ruleTypeSpecs {
		if match(spec) {
			types = append(types, spec.Type)
		}
	}
	return types
}

// TestRuleTypeSpecsCoverTheEnum is the completeness guard of the descriptor table:
// every real enum value has exactly one row, in proto order, and every function
// field a live rule type dispatches through is set.
func TestRuleTypeSpecsCoverTheEnum(t *testing.T) {
	t.Parallel()

	realTypes := 0
	for value := range storepb.QualityRuleType_name {
		if storepb.QualityRuleType(value) == storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED {
			continue
		}
		realTypes++
	}
	require.Equal(t, 20, realTypes, "the rule type enum has 20 real values")
	require.Len(t, ruleTypeSpecs, realTypes)

	seen := make(map[storepb.QualityRuleType]bool, len(ruleTypeSpecs))
	for index, spec := range ruleTypeSpecs {
		require.False(t, seen[spec.Type], "duplicate spec for %s", spec.Type)
		seen[spec.Type] = true
		// The order is the proto enum order: labelRuleTypes derives its order from
		// the slice, so shuffling the rows would change the prompt vocabulary.
		require.Equal(t, index+1, int(spec.Type), "spec %d is out of proto order: %s", index, spec.Type)

		require.NotNil(t, spec.Arm, "%s has no config arm", spec.Type)
		require.NotNil(t, spec.Compiler, "%s has no compiler", spec.Type)
		require.NotNil(t, spec.Validator, "%s has no validator", spec.Type)
		require.NotEqual(t, storepb.QualityDimension_QUALITY_DIMENSION_UNSPECIFIED, spec.Dimension,
			"%s has no dimension", spec.Type)
		judgeOrThresholds := 0
		if spec.Judge != nil {
			judgeOrThresholds++
		}
		if spec.Thresholds != nil {
			judgeOrThresholds++
		}
		require.Equal(t, 1, judgeOrThresholds, "%s must set exactly one of judge/thresholds", spec.Type)
		if spec.Type == storepb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT {
			// schema_drift observes the registry rather than a numeric value, so it has
			// no trend shape; every other type must plot.
			require.Nil(t, spec.Trend, "%s must not have a trend shape", spec.Type)
		} else {
			require.NotNil(t, spec.Trend, "%s has no trend shape", spec.Type)
		}
	}
	require.False(t, seen[storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED],
		"UNSPECIFIED must not have a spec")
}

// TestDimensionForRuleType pins the type-to-dimension mapping the create path
// uses to fill a rule whose caller left the field unset. The automatic adoption
// path depends on it: its drafts carry no dimension.
func TestDimensionForRuleType(t *testing.T) {
	t.Parallel()

	dimension, ok := DimensionForRuleType(storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED)
	require.False(t, ok)
	require.Equal(t, storepb.QualityDimension_QUALITY_DIMENSION_UNSPECIFIED, dimension)
	_, ok = DimensionForRuleType(storepb.QualityRuleType(99))
	require.False(t, ok)

	for _, spec := range ruleTypeSpecs {
		derived, found := DimensionForRuleType(spec.Type)
		require.True(t, found, "%s has no default dimension", spec.Type)
		require.Equal(t, spec.Dimension, derived, "%s", spec.Type)
	}

	// The low-risk types the agent adopts by default keep the dimensions the
	// authoring form has always shown.
	for ruleType, want := range map[storepb.QualityRuleType]storepb.QualityDimension{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT:       storepb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT:    storepb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE:          storepb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES: storepb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE:           storepb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH:   storepb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS:       storepb.QualityDimension_QUALITY_DIMENSION_TIMELINESS,
	} {
		derived, found := DimensionForRuleType(ruleType)
		require.True(t, found)
		require.Equal(t, want, derived, "%s", ruleType)
	}
}

// TestRuleTypeSpecContract pins the per-type sets the rest of the package derives
// from the table. These are product contracts, not implementation details: a rule
// type moving between sets is a behavior change and must show up here.
func TestRuleTypeSpecContract(t *testing.T) {
	t.Parallel()

	require.Equal(t, []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE,
	}, ruleTypesWith(func(spec ruleTypeSpec) bool { return spec.Title != "" }),
		"the label-suggestion vocabulary is 15 types, in proto order")

	require.Equal(t, "unique", testSpecFor(t, storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE).Title)
	require.Equal(t, "format", testSpecFor(t, storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX).Title)
	require.Equal(t, "expression", testSpecFor(t, storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION).Title)

	require.Equal(t, []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
	}, ruleTypesWith(func(spec ruleTypeSpec) bool { return spec.Views }),
		"a view can only carry the table-level checks")

	require.Equal(t, []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
	}, ruleTypesWith(func(spec ruleTypeSpec) bool { return spec.Metadata }),
		"only schema_drift reads the registry instead of the target")

	require.Equal(t, []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_GROUP_CHECK,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_SEGMENT_CHECK,
	}, ruleTypesWith(func(spec ruleTypeSpec) bool { return spec.Percent }),
		"12 types carry a denominator for a PERCENT threshold")

	require.Equal(t, []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_GROUP_CHECK,
	}, ruleTypesWith(func(spec ruleTypeSpec) bool { return spec.Sample != nil }),
		"11 types return failing rows")

	require.Equal(t, []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_GROUP_CHECK,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE,
	}, ruleTypesWith(func(spec ruleTypeSpec) bool { return spec.Observe != nil }),
		"16 types read an aggregate row; CEL, standard code, schema drift and the segment check never do")

	require.Equal(t, []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE,
	}, ruleTypesWith(func(spec ruleTypeSpec) bool { return spec.CheckedColumn != nil }),
		"10 types check one named column")

	require.Equal(t, []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_GROUP_CHECK,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_SEGMENT_CHECK,
	}, ruleTypesWith(func(spec ruleTypeSpec) bool { return spec.IdentityColumns != nil }),
		"16 types feed the suggestion identity with columns")

	require.Equal(t, []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_SEGMENT_CHECK,
	}, ruleTypesWith(func(spec ruleTypeSpec) bool { return spec.Discriminators != nil }),
		"13 types fold config values into the suggestion identity")

	// CountsTotal is meaningful only for a count-shaped rule; custom_sql is the
	// one count-shaped rule whose observation has no denominator. A rule with a
	// direct judge (the segment check) still carries a total when its PERCENT
	// metric divides by it.
	countsTotal := 0
	for _, spec := range ruleTypeSpecs {
		if spec.Thresholds == nil {
			if spec.Type == storepb.QualityRuleType_QUALITY_RULE_TYPE_SEGMENT_CHECK {
				require.True(t, spec.CountsTotal, "a segment report counts disappeared segments over expected ones")
				require.True(t, spec.Percent, "the segment check divides by the expected segment count")
				continue
			}
			require.False(t, spec.CountsTotal, "%s judges directly and must not claim a total", spec.Type)
			continue
		}
		if spec.Type == storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL {
			require.False(t, spec.CountsTotal, "custom_sql returns failing rows directly")
			continue
		}
		require.True(t, spec.CountsTotal, "%s carries a filtered total for a PERCENT threshold", spec.Type)
		countsTotal++
	}
	require.Equal(t, 12, countsTotal)

	require.Equal(t, []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE,
	}, ruleTypesWith(func(spec ruleTypeSpec) bool { return spec.LabelDraft != nil }),
		"9 types have a deterministic label draft")

	require.Equal(t, []storepb.QualityRuleType{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_SEGMENT_CHECK,
	}, ruleTypesWith(func(spec ruleTypeSpec) bool { return spec.Judge != nil }),
		"7 types judge their own observation")

	// A draft's title and rationale come from the spec title, so every type that
	// has a draft must have one.
	for _, spec := range ruleTypeSpecs {
		if spec.LabelDraft != nil {
			require.NotEmpty(t, spec.Title, "%s has a label draft but no title", spec.Type)
		}
	}

	for _, spec := range ruleTypeSpecs {
		switch spec.Type {
		case storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX:
			require.Equal(t, map[storepb.Engine]string{
				storepb.Engine_MSSQL: "MSSQL has no regular-expression operator; use custom SQL",
			}, spec.EngineRefusals)
		default:
			require.Empty(t, spec.EngineRefusals, "%s must not refuse an engine", spec.Type)
		}
	}
}

// TestRuleTypeSpecSupportedMatrix pins engine acceptance per type. Only regex
// refuses an engine; every other type runs on every accepted dialect.
// UNSPECIFIED, a value this build does not know and an engine with no dialect keep
// their historical refusals.
func TestRuleTypeSpecSupportedMatrix(t *testing.T) {
	t.Parallel()

	engines := []storepb.Engine{
		storepb.Engine_MYSQL,
		storepb.Engine_TIDB,
		storepb.Engine_MARIADB,
		storepb.Engine_OCEANBASE,
		storepb.Engine_POSTGRES,
		storepb.Engine_MSSQL,
		storepb.Engine_STARROCKS,
		storepb.Engine_DORIS,
		storepb.Engine_CLICKHOUSE,
		storepb.Engine_HIVE,
	}
	for _, spec := range ruleTypeSpecs {
		for _, engine := range engines {
			ok, reason := Supported(engine, spec.Type)
			if refusal, refused := spec.EngineRefusals[engine]; refused {
				require.False(t, ok, "%s on %s", spec.Type, engine)
				require.Equal(t, refusal, reason)
				continue
			}
			require.True(t, ok, "%s on %s: %s", spec.Type, engine, reason)
			require.Empty(t, reason)
		}
	}

	ok, reason := Supported(storepb.Engine_POSTGRES, storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED)
	require.False(t, ok)
	require.Equal(t, "the rule type is required", reason)

	ok, reason = Supported(storepb.Engine_POSTGRES, storepb.QualityRuleType(99))
	require.False(t, ok)
	require.Equal(t, "unknown rule type", reason)

	ok, reason = Supported(storepb.Engine_ENGINE_UNSPECIFIED, storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT)
	require.False(t, ok)
	require.Equal(t, "the target instance has no engine", reason)
}

// TestRuleTypeForTargetEdges pins the historical edges of the object-type gate: a
// table accepts every value (the fast path runs before any rule type lookup), a
// view accepts only the descriptor's view-capable types, and other registry
// objects accept nothing.
func TestRuleTypeForTargetEdges(t *testing.T) {
	t.Parallel()

	require.True(t, RuleTypeForTarget(storepb.MetaType_TABLE, storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED))
	require.True(t, RuleTypeForTarget(storepb.MetaType_EXTERNAL_TABLE, storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED))
	require.False(t, RuleTypeForTarget(storepb.MetaType_VIEW, storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED))
	require.False(t, RuleTypeForTarget(storepb.MetaType_MATERIALIZED_VIEW, storepb.QualityRuleType_QUALITY_RULE_TYPE_GROUP_CHECK))
	require.False(t, RuleTypeForTarget(storepb.MetaType_DATABASE, storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT))
	require.False(t, IsMetadataRule(storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED))

	// Every type watches a table and an external table; the view verdict is the
	// descriptor's (the exact view set is pinned in TestRuleTypeSpecContract).
	for _, spec := range ruleTypeSpecs {
		require.True(t, RuleTypeForTarget(storepb.MetaType_TABLE, spec.Type), "%s must watch a table", spec.Type)
		require.True(t, RuleTypeForTarget(storepb.MetaType_EXTERNAL_TABLE, spec.Type), "%s must watch an external table", spec.Type)
		require.Equal(t, spec.Views, RuleTypeForTarget(storepb.MetaType_VIEW, spec.Type), "%s on a view", spec.Type)
		require.Equal(t, spec.Views, RuleTypeForTarget(storepb.MetaType_MATERIALIZED_VIEW, spec.Type), "%s on a materialized view", spec.Type)
	}
}

// TestRuleTypeForConfigRoundTrip pins the config arm of every descriptor row: the
// table's arm matcher and type must agree, so a copy-paste error in a row cannot
// silently route validation, compilation or identity to the wrong type.
func TestRuleTypeForConfigRoundTrip(t *testing.T) {
	t.Parallel()

	configs := map[storepb.QualityRuleType]*storepb.QualityRuleConfig{
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT: {
			Config: &storepb.QualityRuleConfig_RowCount{RowCount: &storepb.RowCountConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE: {
			Config: &storepb.QualityRuleConfig_RowCountChange{RowCountChange: &storepb.RowCountChangeConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT: {
			Config: &storepb.QualityRuleConfig_NullPercent{NullPercent: &storepb.NullPercentConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE: {
			Config: &storepb.QualityRuleConfig_Unique{Unique: &storepb.UniqueConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION: {
			Config: &storepb.QualityRuleConfig_UniqueCombination{UniqueCombination: &storepb.UniqueCombinationConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES: {
			Config: &storepb.QualityRuleConfig_AcceptedValues{AcceptedValues: &storepb.AcceptedValuesConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE: {
			Config: &storepb.QualityRuleConfig_Range{Range: &storepb.RangeConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX: {
			Config: &storepb.QualityRuleConfig_Regex{Regex: &storepb.RegexConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH: {
			Config: &storepb.QualityRuleConfig_StringLength{StringLength: &storepb.StringLengthConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY: {
			Config: &storepb.QualityRuleConfig_ReferentialIntegrity{ReferentialIntegrity: &storepb.ReferentialIntegrityConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN: {
			Config: &storepb.QualityRuleConfig_CrossColumn{CrossColumn: &storepb.CrossColumnConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS: {
			Config: &storepb.QualityRuleConfig_Freshness{Freshness: &storepb.FreshnessConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL: {
			Config: &storepb.QualityRuleConfig_CustomSql{CustomSql: &storepb.CustomSQLConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION: {
			Config: &storepb.QualityRuleConfig_CelExpression{CelExpression: &storepb.CelExpressionConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT: {
			Config: &storepb.QualityRuleConfig_SchemaDrift{SchemaDrift: &storepb.SchemaDriftConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_GROUP_CHECK: {
			Config: &storepb.QualityRuleConfig_GroupCheck{GroupCheck: &storepb.GroupCheckConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE: {
			Config: &storepb.QualityRuleConfig_Aggregate{Aggregate: &storepb.AggregateConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE: {
			Config: &storepb.QualityRuleConfig_CrossTable{CrossTable: &storepb.CrossTableConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE: {
			Config: &storepb.QualityRuleConfig_StandardCode{StandardCode: &storepb.StandardCodeConfig{}},
		},
		storepb.QualityRuleType_QUALITY_RULE_TYPE_SEGMENT_CHECK: {
			Config: &storepb.QualityRuleConfig_SegmentCheck{SegmentCheck: &storepb.SegmentCheckConfig{}},
		},
	}
	require.Len(t, configs, len(ruleTypeSpecs))
	for _, spec := range ruleTypeSpecs {
		config, ok := configs[spec.Type]
		require.True(t, ok, "%s has no fixture config", spec.Type)
		ruleType, ok := RuleTypeForConfig(config)
		require.True(t, ok, "%s", spec.Type)
		require.Equal(t, spec.Type, ruleType)
	}

	// An empty config has no arm; RuleTypeForConfig reports that as unknown.
	for _, config := range []*storepb.QualityRuleConfig{nil, {}} {
		ruleType, ok := RuleTypeForConfig(config)
		require.False(t, ok)
		require.Equal(t, storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED, ruleType)
	}
}
