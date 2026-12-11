package dataquality

import (
	"strconv"
	"strings"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
)

// ruleTypeSpec is the single description of one quality rule type. Every per-type
// list in this package derives from ruleTypeSpecs: the config arm, the suggestion
// identity, the object and engine gates, the PERCENT gate, the per-type
// compile/validate/judge functions, the failure-sample and aggregate-observation
// readers, the label vocabulary and the deterministic label drafts.
//
// Adding a rule type means adding its enum value and one row here. The compiler,
// validator and judge functions stay where they are; a row references them. The
// completeness test fails until the row carries everything a live type needs.
type ruleTypeSpec struct {
	// Type is the enum value this row describes; it is the row's key.
	Type storepb.QualityRuleType
	// Dimension is what a check of this type measures. It seeds the rule's
	// dimension when the caller does not choose one; it is never optional.
	Dimension storepb.QualityDimension
	// Title is the label-suggestion title; empty means the type is not suggested.
	Title string

	// Arm reports whether the config's oneof carries this type's arm. It is a type
	// assertion rather than a nil getter check, so a malformed config that sets the
	// arm to a nil message still maps to its type the way it always has.
	Arm func(*storepb.QualityRuleConfig) bool
	// CheckedColumn is the single column the rule checks, or "" for table-level
	// and multi-column rules (ConfigColumn).
	CheckedColumn func(*storepb.QualityRuleConfig) string
	// IdentityColumns and Discriminators are the suggestion identity ingredients
	// (RuleSignature).
	IdentityColumns func(*storepb.QualityRuleConfig) []string
	Discriminators  func(*storepb.QualityRuleConfig) []string

	// Views reports whether the rule may watch a VIEW or MATERIALIZED_VIEW. Every
	// type may watch a table.
	Views bool
	// Metadata marks a rule that observes the registry instead of the target
	// database, so it needs no read-only source and compiles to no SQL.
	Metadata bool
	// EngineRefusals lists engines that cannot run this type, with the save-time
	// reason (Supported).
	EngineRefusals map[storepb.Engine]string
	// ThresholdPaths are the dotted paths into the config that carry a decision
	// bound rather than a measurement input, e.g. "null_percent.max_null_pct".
	// SameMeasurement ignores them: editing a bound must not restart a check's
	// baseline, while editing what the check measures must.
	ThresholdPaths []string
	// BaselineRefusal is why this type cannot learn its bounds from history. An
	// empty value means it can. A type that is refused here reports the reason at
	// save time instead of accepting a config whose bounds nothing would compute.
	BaselineRefusal string
	// Percent reports whether threshold_metric PERCENT has a denominator for this
	// type (ruleTypeAllowsPercent).
	Percent bool
	// Sampling reports whether the type can be judged from a sample of the target
	// instead of every filtered row. It is false for measurements that describe the
	// relation as a whole (row counts, freshness) and for rules that read more than
	// one relation.
	Sampling bool

	// Compiler produces the observation statement (Compile).
	Compiler compilerFunc
	// Validator is the pure per-type config check (ValidateConfig).
	Validator func(ResolvedTarget, *storepb.QualityRuleConfig) error

	// Thresholds reads a count-shaped rule's fail/warn bounds; Judge is set by the
	// other rules instead. CountsTotal is true when the observation carries a
	// filtered total a PERCENT threshold can divide by.
	Thresholds  func(*storepb.QualityRuleConfig) (fail, warn *float64)
	CountsTotal bool
	Judge       func(*storepb.QualityRuleConfig, Observation, storepb.QualityEmptyBehavior) ResultState

	// Sample builds the failed-row sample; nil means the rule has no failing row
	// to show (CompileFailureRows).
	Sample func(CompileInput, int) (CompiledQuery, error)
	// Passing builds the statement that reads the rows the rule does not count as
	// failures, for the good-vs-bad comparison. Nil means the type keeps no
	// passing rows: its failure is a measurement, a group shape, or a statement
	// that defines its own rows.
	Passing func(CompileInput, int) (CompiledQuery, error)
	// Observe reads the aggregate row; nil means the type never has an aggregate
	// observation (observationFromAggregate).
	Observe func(*db.QueryResult, map[string]int) (Observation, error)

	// LabelDraft builds the deterministic draft config for a semantic label; nil
	// means no default draft exists for this type.
	LabelDraft func(storepb.QualitySemanticType, string, *storepb.ColumnProfile) *storepb.QualityRuleConfig

	// Trend describes how the type plots as a series: the unit its judged quantity
	// is measured in, whether its thresholds bound that quantity, and how history
	// can propose a threshold. Nil means the type has no numeric observation.
	Trend func(*storepb.QualityRuleConfig) trendShape
}

// ruleTypeSpecFor returns the descriptor of one rule type. UNSPECIFIED and any
// value this build does not know have no descriptor.
func ruleTypeSpecFor(ruleType storepb.QualityRuleType) (ruleTypeSpec, bool) {
	for _, spec := range ruleTypeSpecs {
		if spec.Type == ruleType {
			return spec, true
		}
	}
	return ruleTypeSpec{}, false
}

// DimensionForRuleType returns the dimension a check of this type measures.
// The second result is false for UNSPECIFIED and for a type this build does not
// know, so a caller can leave the field for validation to reject instead of
// inventing a dimension.
func DimensionForRuleType(ruleType storepb.QualityRuleType) (storepb.QualityDimension, bool) {
	spec, ok := ruleTypeSpecFor(ruleType)
	if !ok || spec.Dimension == storepb.QualityDimension_QUALITY_DIMENSION_UNSPECIFIED {
		return storepb.QualityDimension_QUALITY_DIMENSION_UNSPECIFIED, false
	}
	return spec.Dimension, true
}

// ruleTypeSpecForConfig returns the descriptor named by the config's oneof arm.
func ruleTypeSpecForConfig(config *storepb.QualityRuleConfig) (ruleTypeSpec, bool) {
	if config == nil {
		return ruleTypeSpec{}, false
	}
	ruleType, err := configArm(config)
	if err != nil {
		return ruleTypeSpec{}, false
	}
	return ruleTypeSpecFor(ruleType)
}

// ruleTypeSpecs is the closed catalog of rule types this build can describe, in
// proto enum order.
var ruleTypeSpecs = []ruleTypeSpec{
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		ThresholdPaths: []string{"row_count.min_rows", "row_count.max_rows", "row_count.exact_rows", "row_count.warn_min_rows", "row_count.warn_max_rows"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		Trend:          trendRowCountShape,
		Title:          "row count",
		Arm:            armRowCount,
		Views:          true,
		Compiler:       compileRowCount,
		Validator: func(_ ResolvedTarget, config *storepb.QualityRuleConfig) error {
			return validateRowCountConfig(config.GetRowCount(), thresholdsRequired(config))
		},
		Judge:   evaluateRowCount,
		Observe: observeRowCount,
	},
	{
		Type:            storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE,
		ThresholdPaths:  []string{"row_count_change.max_increase_pct", "row_count_change.max_decrease_pct", "row_count_change.warn_increase_pct", "row_count_change.warn_decrease_pct"},
		BaselineRefusal: "it already compares a row count with an earlier observation, so a learned bound would be a second baseline over the same measurement",
		Dimension:       storepb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		Trend:           trendRowCountChangeShape,
		Title:           "row count change",
		Arm:             armRowCountChange,
		Views:           true,
		Compiler:        compileRowCountChange,
		Validator: func(_ ResolvedTarget, config *storepb.QualityRuleConfig) error {
			return validateRowCountChangeConfig(config.GetRowCountChange())
		},
		Judge:   evaluateRowCountChange,
		Observe: observeRowCount,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		ThresholdPaths: []string{"null_percent.max_null_count", "null_percent.warn_null_count", "null_percent.max_null_pct", "null_percent.warn_null_pct"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		Sampling:       true,
		Trend:          trendNullPercentShape,
		Title:          "null percent",
		Arm:            armNullPercent,
		CheckedColumn: func(config *storepb.QualityRuleConfig) string {
			return strings.TrimSpace(config.GetNullPercent().GetColumn())
		},
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return singleColumn(config.GetNullPercent().GetColumn())
		},
		Compiler: compileNullPercent,
		Validator: func(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
			return validateNullPercentConfig(target, config.GetNullPercent(), thresholdsRequired(config))
		},
		Judge:      evaluateNullPercent,
		Sample:     sampleNullPercent,
		Passing:    sampleNullPercentPassing,
		Observe:    countObservation,
		LabelDraft: labelDraftNullPercent,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		ThresholdPaths: []string{"unique.fail_threshold", "unique.warn_threshold"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS,
		Sampling:       true,
		Trend:          trendPercentCapableShape,
		Title:          "unique",
		Arm:            armUnique,
		CheckedColumn: func(config *storepb.QualityRuleConfig) string {
			return strings.TrimSpace(config.GetUnique().GetColumn())
		},
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return singleColumn(config.GetUnique().GetColumn())
		},
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			unique := config.GetUnique()
			if unique == nil || !unique.GetCountNulls() {
				return nil
			}
			// Counting NULL as a value is a different rule, not a threshold variant.
			return []string{"count_nulls=true"}
		},
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			unique := config.GetUnique()
			if unique == nil {
				return nil, nil
			}
			return unique.FailThreshold, unique.WarnThreshold
		},
		Percent:     true,
		CountsTotal: true,
		Compiler:    compileUnique,
		Validator:   validateUniqueConfig,
		Sample:      sampleUnique,
		Observe:     countObservation,
		LabelDraft:  labelDraftUnique,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION,
		ThresholdPaths: []string{"unique_combination.fail_threshold", "unique_combination.warn_threshold"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS,
		Sampling:       true,
		Trend:          trendPercentCapableShape,
		Title:          "unique combination",
		Arm:            armUniqueCombination,
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return config.GetUniqueCombination().GetColumns()
		},
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			combination := config.GetUniqueCombination()
			if combination == nil || !combination.GetAllColumns() {
				return nil
			}
			return []string{"all_columns=true"}
		},
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			combination := config.GetUniqueCombination()
			if combination == nil {
				return nil, nil
			}
			return combination.FailThreshold, combination.WarnThreshold
		},
		Percent:     true,
		CountsTotal: true,
		Compiler:    compileUniqueCombination,
		Validator:   validateUniqueCombinationConfig,
		Sample:      sampleUnique,
		Observe:     countObservation,
		LabelDraft:  labelDraftUniqueCombination,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		ThresholdPaths: []string{"accepted_values.fail_threshold", "accepted_values.warn_threshold"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		Sampling:       true,
		Trend:          trendPercentCapableShape,
		Title:          "accepted values",
		Arm:            armAcceptedValues,
		CheckedColumn: func(config *storepb.QualityRuleConfig) string {
			return strings.TrimSpace(config.GetAcceptedValues().GetColumn())
		},
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return singleColumn(config.GetAcceptedValues().GetColumn())
		},
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			accepted := config.GetAcceptedValues()
			if accepted == nil {
				return nil
			}
			// The value source is part of the proposal's identity: a fixed list, a
			// reference column and a query are three different rules even when they
			// check the same column.
			source := acceptedValuesSourceDiscriminator(accepted)
			return []string{
				source,
				"allow_null=" + strconv.FormatBool(accepted.GetAllowNull()),
			}
		},
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			accepted := config.GetAcceptedValues()
			if accepted == nil {
				return nil, nil
			}
			return accepted.FailThreshold, accepted.WarnThreshold
		},
		Percent:     true,
		CountsTotal: true,
		Compiler:    compileAcceptedValues,
		Validator:   validateAcceptedValuesConfig,
		Sample:      sampleAcceptedValues,
		Passing:     sampleAcceptedValuesPassing,
		Observe:     countObservation,
		LabelDraft:  labelDraftAcceptedValues,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		ThresholdPaths: []string{"range.fail_threshold", "range.warn_threshold"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		Sampling:       true,
		Trend:          trendPercentCapableShape,
		Title:          "range",
		Arm:            armRange,
		CheckedColumn: func(config *storepb.QualityRuleConfig) string {
			return strings.TrimSpace(config.GetRange().GetColumn())
		},
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return singleColumn(config.GetRange().GetColumn())
		},
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			rangeConfig := config.GetRange()
			if rangeConfig == nil {
				return nil, nil
			}
			return rangeConfig.FailThreshold, rangeConfig.WarnThreshold
		},
		Percent:     true,
		CountsTotal: true,
		Compiler:    compileRange,
		Validator:   validateRangeConfig,
		Sample:      sampleRange,
		Passing:     sampleRangePassing,
		Observe:     countObservation,
		LabelDraft:  labelDraftRange,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
		ThresholdPaths: []string{"regex.fail_threshold", "regex.warn_threshold"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		Sampling:       true,
		Trend:          trendPercentCapableShape,
		Title:          "format",
		Arm:            armRegex,
		CheckedColumn: func(config *storepb.QualityRuleConfig) string {
			return strings.TrimSpace(config.GetRegex().GetColumn())
		},
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return singleColumn(config.GetRegex().GetColumn())
		},
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			regex := config.GetRegex()
			if regex == nil {
				return nil
			}
			return []string{"pattern=" + suggestionSignatureHash(regex.GetPattern())}
		},
		// T-SQL has no regular-expression operator; the pattern cannot be pushed
		// down, and evaluating it in process would silently scan the whole table.
		EngineRefusals: map[storepb.Engine]string{
			storepb.Engine_MSSQL: "MSSQL has no regular-expression operator; use custom SQL",
		},
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			regex := config.GetRegex()
			if regex == nil {
				return nil, nil
			}
			return regex.FailThreshold, regex.WarnThreshold
		},
		Percent:     true,
		CountsTotal: true,
		Compiler:    compileRegex,
		Validator: func(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
			return validateRegexConfig(target, config.GetRegex())
		},
		Sample:     sampleRegex,
		Passing:    sampleRegexPassing,
		Observe:    countObservation,
		LabelDraft: labelDraftRegex,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH,
		ThresholdPaths: []string{"string_length.fail_threshold", "string_length.warn_threshold"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		Sampling:       true,
		Trend:          trendPercentCapableShape,
		Title:          "string length",
		Arm:            armStringLength,
		CheckedColumn: func(config *storepb.QualityRuleConfig) string {
			return strings.TrimSpace(config.GetStringLength().GetColumn())
		},
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return singleColumn(config.GetStringLength().GetColumn())
		},
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			stringLength := config.GetStringLength()
			if stringLength == nil {
				return nil, nil
			}
			return stringLength.FailThreshold, stringLength.WarnThreshold
		},
		Percent:     true,
		CountsTotal: true,
		Compiler:    compileStringLength,
		Validator:   validateStringLengthConfig,
		Sample:      sampleStringLength,
		Passing:     sampleStringLengthPassing,
		Observe:     countObservation,
		LabelDraft:  labelDraftStringLength,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		ThresholdPaths: []string{"referential_integrity.fail_threshold", "referential_integrity.warn_threshold"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY,
		Trend:          trendPercentCapableShape,
		Title:          "referential integrity",
		Arm:            armReferentialIntegrity,
		CheckedColumn: func(config *storepb.QualityRuleConfig) string {
			return strings.TrimSpace(config.GetReferentialIntegrity().GetChildColumn())
		},
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return singleColumn(config.GetReferentialIntegrity().GetChildColumn())
		},
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			referential := config.GetReferentialIntegrity()
			if referential == nil {
				return nil
			}
			return []string{
				"parent=" + suggestionSignatureEscape(referential.GetParentTable()) + "." +
					suggestionSignatureEscape(referential.GetParentColumn()),
			}
		},
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			referential := config.GetReferentialIntegrity()
			if referential == nil {
				return nil, nil
			}
			return referential.FailThreshold, referential.WarnThreshold
		},
		Percent:     true,
		CountsTotal: true,
		Compiler:    compileReferentialIntegrity,
		Validator:   validateReferentialIntegrityConfig,
		Sample:      sampleReferentialIntegrity,
		Passing:     sampleReferentialIntegrityPassing,
		Observe:     countObservation,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_COLUMN,
		ThresholdPaths: []string{"cross_column.fail_threshold", "cross_column.warn_threshold"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY,
		Sampling:       true,
		Trend:          trendPercentCapableShape,
		Title:          "cross column",
		Arm:            armCrossColumn,
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			cross := config.GetCrossColumn()
			return twoColumns(cross.GetLeftColumn(), cross.GetRightColumn())
		},
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			cross := config.GetCrossColumn()
			if cross == nil {
				return nil
			}
			// A cross-column comparison is directional: "a > b" and "b > a" are
			// different rules, so the left/right roles survive the sorted column set.
			parts := []string{
				"left=" + suggestionSignatureEscape(cross.GetLeftColumn()),
				"right=" + suggestionSignatureEscape(cross.GetRightColumn()),
			}
			if cross.GetOp() != storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_UNSPECIFIED {
				parts = append(parts, "op="+cross.GetOp().String())
			}
			return parts
		},
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			cross := config.GetCrossColumn()
			if cross == nil {
				return nil, nil
			}
			return cross.FailThreshold, cross.WarnThreshold
		},
		Percent:     true,
		CountsTotal: true,
		Compiler:    compileCrossColumn,
		Validator:   validateCrossColumnConfig,
		Sample:      sampleCrossColumn,
		Passing:     sampleCrossColumnPassing,
		Observe:     countObservation,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS,
		ThresholdPaths: []string{"freshness.max_lag_seconds", "freshness.warn_lag_seconds"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_TIMELINESS,
		Trend:          trendFreshnessShape,
		Title:          "freshness",
		Arm:            armFreshness,
		CheckedColumn: func(config *storepb.QualityRuleConfig) string {
			return strings.TrimSpace(config.GetFreshness().GetTimestampColumn())
		},
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return singleColumn(config.GetFreshness().GetTimestampColumn())
		},
		Views:    true,
		Compiler: compileFreshness,
		Validator: func(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
			return validateFreshnessConfig(target, config.GetFreshness(), thresholdsRequired(config))
		},
		Judge:      evaluateFreshness,
		Observe:    freshnessObservation,
		LabelDraft: labelDraftFreshness,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
		ThresholdPaths: []string{"custom_sql.fail_threshold", "custom_sql.warn_threshold"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_ACCURACY,
		Trend:          trendCustomSQLShape,
		Title:          "custom SQL",
		Arm:            armCustomSQL,
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			custom := config.GetCustomSql()
			if custom == nil {
				return nil
			}
			return []string{"sql=" + suggestionSignatureHash(custom.GetSql())}
		},
		Views: true,
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			custom := config.GetCustomSql()
			if custom == nil {
				return nil, nil
			}
			return custom.FailThreshold, custom.WarnThreshold
		},
		Compiler:  compileCustomSQL,
		Validator: validateCustomSQLConfig,
		Sample:    sampleCustomSQL,
		Observe:   observeCustomSQL,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION,
		ThresholdPaths: []string{"cel_expression.fail_threshold", "cel_expression.warn_threshold"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_ACCURACY,
		Trend:          trendPercentCapableShape,
		Title:          "expression",
		Arm:            armCELExpression,
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return config.GetCelExpression().GetColumns()
		},
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			cel := config.GetCelExpression()
			if cel == nil {
				return nil
			}
			return []string{"expr=" + suggestionSignatureHash(cel.GetExpression())}
		},
		Percent: true,
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			cel := config.GetCelExpression()
			if cel == nil {
				return nil, nil
			}
			return cel.FailThreshold, cel.WarnThreshold
		},
		CountsTotal: true,
		Compiler:    compileCelExpression,
		Validator:   validateCELExpressionConfig,
	},
	{
		Type:            storepb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
		BaselineRefusal: "it observes the column list, which has no numeric observation to learn a bound from",
		Dimension:       storepb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY,
		// schema_drift observes the registry rather than a numeric value, so it has no trend.
		Arm:   armSchemaDrift,
		Views: true,
		// The drift snapshot is the registry itself: no read-only source and no SQL.
		Metadata: true,
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			drift := config.GetSchemaDrift()
			if drift == nil {
				return nil
			}
			return []string{"expected=" + suggestionSignatureHash(schemaDriftIdentitySnapshot(drift))}
		},
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			drift := config.GetSchemaDrift()
			if drift == nil {
				return nil, nil
			}
			return drift.FailThreshold, drift.WarnThreshold
		},
		CountsTotal: true,
		Compiler:    compileSchemaDrift,
		Validator: func(_ ResolvedTarget, config *storepb.QualityRuleConfig) error {
			return validateSchemaDriftConfig(config)
		},
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_GROUP_CHECK,
		ThresholdPaths: []string{"group_check.fail_threshold", "group_check.warn_threshold"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		Sampling:       true,
		Trend:          trendPercentCapableShape,
		Arm:            armGroupCheck,
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return config.GetGroupCheck().GetColumns()
		},
		Percent: true,
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			groupCheck := config.GetGroupCheck()
			if groupCheck == nil {
				return nil, nil
			}
			return groupCheck.FailThreshold, groupCheck.WarnThreshold
		},
		CountsTotal: true,
		Compiler:    compileGroupCheck,
		Validator:   validateGroupCheckConfig,
		Sample:      sampleGroupCheck,
		Observe:     observeGroupCheck,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		ThresholdPaths: []string{"aggregate.min", "aggregate.max", "aggregate.warn_min", "aggregate.warn_max"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_ACCURACY,
		Sampling:       true,
		Trend:          trendAggregateShape,
		Arm:            armAggregate,
		CheckedColumn: func(config *storepb.QualityRuleConfig) string {
			return strings.TrimSpace(config.GetAggregate().GetColumn())
		},
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return singleColumn(config.GetAggregate().GetColumn())
		},
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			aggregate := config.GetAggregate()
			if aggregate == nil {
				return nil
			}
			parts := []string{"fn=" + aggregate.GetFunction().String()}
			if aggregate.GetFunction() == storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_PERCENTILE {
				parts[0] += ":" + strconv.FormatFloat(aggregate.GetPercentile(), 'g', -1, 64)
			}
			return parts
		},
		Compiler:  compileAggregate,
		Validator: validateAggregateConfig,
		Judge:     evaluateAggregate,
		Observe:   observeAggregate,
	},
	{
		Type:            storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE,
		ThresholdPaths:  []string{"cross_table.tolerance"},
		BaselineRefusal: "its verdict is a difference between two aggregates with its own tolerance, so a learned bound and that tolerance would compound",
		Dimension:       storepb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY,
		Trend:           trendCrossTableShape,
		Arm:             armCrossTable,
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			cross := config.GetCrossTable()
			return twoColumns(cross.GetLeftColumn(), cross.GetRightColumn())
		},
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			cross := config.GetCrossTable()
			if cross == nil {
				return nil
			}
			parts := []string{
				// The reference relation is part of what the rule means: the same
				// aggregate against another table is a different rule.
				"right_ref=" + suggestionSignatureEscape(cross.GetReference().GetMetaGuid()),
				"right_type=" + cross.GetReference().GetMetaType().String(),
				"left_fn=" + cross.GetLeftFunction().String(),
				"right_fn=" + cross.GetRightFunction().String(),
				// The two sides of a reconciliation are not interchangeable.
				"left_col=" + suggestionSignatureEscape(cross.GetLeftColumn()),
				"right_col=" + suggestionSignatureEscape(cross.GetRightColumn()),
			}
			if filter := cross.GetRightFilter(); len(filter.GetClauses()) > 0 {
				parts = append(parts, "right_filter="+suggestionFilterDigest(filter))
			}
			return parts
		},
		Compiler:  compileCrossTable,
		Validator: validateCrossTableConfig,
		Judge:     evaluateCrossTable,
		Observe:   observeCrossTable,
	},
	{
		Type:           storepb.QualityRuleType_QUALITY_RULE_TYPE_STANDARD_CODE,
		ThresholdPaths: []string{"standard_code.fail_threshold", "standard_code.warn_threshold"},
		Dimension:      storepb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		Trend:          trendPercentCapableShape,
		Title:          "standard code",
		Arm:            armStandardCode,
		CheckedColumn: func(config *storepb.QualityRuleConfig) string {
			return strings.TrimSpace(config.GetStandardCode().GetColumn())
		},
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return singleColumn(config.GetStandardCode().GetColumn())
		},
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			standard := config.GetStandardCode()
			if standard == nil {
				return nil
			}
			// The standard decides what the rule validates; allow_null is a
			// behavior variant, not a different rule.
			return []string{"standard=" + standard.GetStandard().String()}
		},
		Percent: true,
		Thresholds: func(config *storepb.QualityRuleConfig) (fail, warn *float64) {
			standard := config.GetStandardCode()
			if standard == nil {
				return nil, nil
			}
			return standard.FailThreshold, standard.WarnThreshold
		},
		CountsTotal: true,
		Compiler:    compileStandardCode,
		Validator:   validateStandardCodeConfig,
		LabelDraft:  labelDraftStandardCode,
	},
	{
		Type:            storepb.QualityRuleType_QUALITY_RULE_TYPE_SEGMENT_CHECK,
		BaselineRefusal: "its observation is the set of segments that disappeared, which is not a scalar to bound",
		Dimension:       storepb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		Trend:           trendPercentCapableShape,
		Arm:             armSegmentCheck,
		IdentityColumns: func(config *storepb.QualityRuleConfig) []string {
			return config.GetSegmentCheck().GetColumns()
		},
		Discriminators: func(config *storepb.QualityRuleConfig) []string {
			segment := config.GetSegmentCheck()
			if segment == nil {
				return nil
			}
			baselineRuns, minOccurrences, err := SegmentCheckBounds(config)
			if err != nil {
				return nil
			}
			// The baseline window and the occurrence threshold decide which
			// disappearances count, so they are part of what the rule means.
			return []string{
				"baseline_runs=" + strconv.Itoa(baselineRuns),
				"min_occurrences=" + strconv.Itoa(minOccurrences),
			}
		},
		Percent:     true,
		Judge:       evaluateSegmentCheck,
		Compiler:    compileSegmentCheck,
		Validator:   validateSegmentCheckConfig,
		CountsTotal: true,
	},
}

func armRowCount(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_RowCount)
	return ok
}

func armRowCountChange(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_RowCountChange)
	return ok
}

func armNullPercent(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_NullPercent)
	return ok
}

func armUnique(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_Unique)
	return ok
}

func armUniqueCombination(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_UniqueCombination)
	return ok
}

func armAcceptedValues(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_AcceptedValues)
	return ok
}

func armRange(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_Range)
	return ok
}

func armRegex(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_Regex)
	return ok
}

func armStringLength(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_StringLength)
	return ok
}

func armReferentialIntegrity(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_ReferentialIntegrity)
	return ok
}

func armCrossColumn(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_CrossColumn)
	return ok
}

func armFreshness(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_Freshness)
	return ok
}

func armCustomSQL(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_CustomSql)
	return ok
}

func armCELExpression(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_CelExpression)
	return ok
}

func armSchemaDrift(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_SchemaDrift)
	return ok
}

func armGroupCheck(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_GroupCheck)
	return ok
}

func armAggregate(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_Aggregate)
	return ok
}

func armCrossTable(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_CrossTable)
	return ok
}

func armStandardCode(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_StandardCode)
	return ok
}

func armSegmentCheck(config *storepb.QualityRuleConfig) bool {
	_, ok := config.GetConfig().(*storepb.QualityRuleConfig_SegmentCheck)
	return ok
}
