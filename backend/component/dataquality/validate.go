package dataquality

import (
	"context"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
	"google.golang.org/protobuf/proto"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// ValidatedRule is a rule that survived the whole validation pipeline: its target
// resolves against the registry, its config is legal for that target, and its
// statement compiled. A caller may therefore run it without re-checking anything.
type ValidatedRule struct {
	Resolution *Resolution
	Target     ResolvedTarget
	// Filter is the rule's own parsed filter. Compiled is the statement that
	// actually runs, which already includes the target contract's filter; that
	// filter is not part of the rule, so it is not reported here.
	Filter   Filter
	Compiled CompiledQuery
	// ProbeCompiled is the statement the save/preview probe runs when it must not
	// read the target's locator columns. A sample rule's execution query includes
	// those columns for row-identifying evidence, but a READ_ONLY account that cannot
	// read a key column must still be able to save and preview the rule; execution
	// falls back to this statement when the key columns cannot be read.
	ProbeCompiled *CompiledQuery
	// Reference is a reconciliation's reference side. It is nil for every other
	// rule type and for a cross-table rule whose config did not survive validation
	// (which cannot happen: a cross-table rule requires a reference).
	Reference *ValidatedReference
}

// ValidatedReference is the reference half of a cross-table reconciliation: the
// resolved target and, when it cannot share the target's connection, the statement
// that reads it.
type ValidatedReference struct {
	Resolution *Resolution
	// Separate reports that the reference must be read over its own connection, so
	// Compiled is the reference-side statement rather than part of the rule's.
	Separate bool
	// Compiled is the reference-side statement; it is set only when Separate.
	Compiled CompiledQuery
}

// ValidateRule is the save/update/dry-run pipeline of design §6.2. Every step is a
// refusal rather than a degradation: a rule that cannot be resolved, supported,
// parsed, validated or compiled never reaches the queue.
//
// filterProto may override the filter stored in the config (the API passes the
// filter separately when it is edited). The config is cloned for validation and
// compilation when it does, so the caller's message is not mutated.
//
// contractFilterProto is the target contract's filter, ANDed after the rule's own
// filter at compile time; it comes from the contract rather than the rule, so it is
// never stored on the rule. Each filter is bounded by MaxFilterClauses on its own;
// the compiled predicate may therefore carry up to twice that budget.
func ValidateRule(ctx context.Context, s *store.Store, ruleType storepb.QualityRuleType, guid string, metaType storepb.MetaType, config *storepb.QualityRuleConfig, filterProto *storepb.QualityFilter, contractFilterProto *storepb.QualityFilter, variables TimeVariables) (*ValidatedRule, error) {
	if config == nil {
		return nil, invalidConfig("a rule config is required")
	}
	// The contract filter's shape does not depend on the target, so a malformed one
	// is refused before the registry read.
	contractFilter, err := ParseFilter(contractFilterProto)
	if err != nil {
		return nil, err
	}
	resolution, err := ResolveTarget(ctx, s, guid, metaType)
	if err != nil {
		return nil, err
	}
	if err := RequireTarget(resolution, ruleType); err != nil {
		return nil, err
	}

	effective := config
	if filterProto != nil {
		cloned, ok := proto.Clone(config).(*storepb.QualityRuleConfig)
		if !ok {
			return nil, common.Errorf(common.Internal, "failed to clone the rule config")
		}
		cloned.Filter = filterProto
		effective = cloned
	}

	if err := validateCheckTimeout(effective.GetTimeoutSeconds()); err != nil {
		// The strict range belongs to the save/preview path: the runner applies
		// ValidateConfig to stored rows, where an out-of-range budget is clamped
		// rather than turning the whole check into ERROR(UNSUPPORTED).
		return nil, err
	}
	filter, err := ParseFilter(effective.GetFilter())
	if err != nil {
		return nil, err
	}
	compileFilter := mergeFilters(filter, contractFilter)
	if err := ValidateConfig(resolution.Target, ruleType, effective); err != nil {
		return nil, err
	}
	// A referential rule's parent is another registry object, so its existence and
	// column type can only be checked here, with the store. Failing now keeps a
	// rule that would always ERROR out of the queue.
	if ruleType == storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY {
		if err := validateReferentialParent(ctx, s, resolution.Target, effective); err != nil {
			return nil, err
		}
	}
	// A cross-table reconciliation's reference relation is another registry object,
	// so its existence, its right column's type and its own filter can only be
	// checked here, with the store. Failing now keeps a rule that would always
	// ERROR out of the queue.
	var reference *ValidatedReference
	if ruleType == storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE {
		resolved, err := resolveCrossTableReference(ctx, s, effective)
		if err != nil {
			return nil, err
		}
		if err := validateCrossTableReference(resolution.Target, resolved.Target, effective); err != nil {
			return nil, err
		}
		reference = &ValidatedReference{
			Resolution: resolved,
			Separate:   !ReferenceSharesConnection(resolution.Target, resolved.Target),
		}
	}

	dialect, err := DialectFor(resolution.Target.Engine)
	if err != nil {
		return nil, invalidConfig("%v", err)
	}
	input := CompileInput{
		Dialect:   dialect,
		Target:    resolution.Target,
		Type:      ruleType,
		Config:    effective,
		Filter:    compileFilter,
		Variables: variables,
	}
	if reference != nil {
		input.Reference = &reference.Resolution.Target
	}
	compiled, err := Compile(input)
	if err != nil {
		if common.ErrorCode(err) == common.Invalid {
			return nil, err
		}
		// The compiler's remaining failures (an unrenderable table, a dialect that
		// cannot express the rule) are the caller's rule being unusable on this
		// target, which is an invalid rule rather than a server fault.
		return nil, invalidConfig("failed to compile the rule: %v", err)
	}
	// The reference side compiles to its own statement only when it needs its own
	// connection; compiling it here is what proves the right filter is executable
	// on the reference engine before the rule is saved.
	if reference != nil && reference.Separate {
		compiledReference, err := CompileReference(input)
		if err != nil {
			if common.ErrorCode(err) == common.Invalid {
				return nil, err
			}
			return nil, invalidConfig("failed to compile the reference side: %v", err)
		}
		reference.Compiled = compiledReference
	}

	return &ValidatedRule{
		Resolution:    resolution,
		Target:        resolution.Target,
		Filter:        filter,
		Compiled:      compiled,
		ProbeCompiled: probeCompiled(input, compiled),
		Reference:     reference,
	}, nil
}

// ValidateConfig checks one rule's config against the resolved target and the
// rule type. It is the pure part of the pipeline: no database read happens here,
// so it is the entry point tests use with a literal target.
//
// The checks mirror the compilers so a config the compilers refuse is refused
// here with a message about the parameter instead of about SQL; the compiler then
// re-checks what only it can see.
func ValidateConfig(target ResolvedTarget, ruleType storepb.QualityRuleType, config *storepb.QualityRuleConfig) error {
	if config == nil {
		return invalidConfig("a rule config is required")
	}
	arm, err := configArm(config)
	if err != nil {
		return err
	}
	if arm != ruleType {
		return invalidConfig("the config is for %s, not for the rule's %s", arm, ruleType)
	}
	if err := validateOnEmpty(config.GetOnEmpty()); err != nil {
		return err
	}
	if err := validateThresholdMetric(config.GetThresholdMetric()); err != nil {
		return err
	}
	if err := validatePercentSupport(ruleType, config.GetThresholdMetric()); err != nil {
		return err
	}
	if err := validateFilter(target, config.GetFilter()); err != nil {
		return err
	}
	if err := rejectUnexpectedTimeVariables(config); err != nil {
		return err
	}
	if err := validateSampling(target, ruleType, config.GetSampling()); err != nil {
		return err
	}
	if err := validateBaselineConfig(ruleType, config); err != nil {
		return err
	}

	spec, ok := ruleTypeSpecFor(ruleType)
	if !ok {
		return invalidConfig("unknown rule type %s", ruleType)
	}
	return spec.Validator(target, config)
}

// validateOnEmpty accepts the three real behaviors and UNSPECIFIED (which the
// evaluator treats as NOT_EVALUATED). An unknown number would make the empty-data
// verdict unpredictable.
func validateOnEmpty(onEmpty storepb.QualityEmptyBehavior) error {
	switch onEmpty {
	case storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_UNSPECIFIED,
		storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_NOT_EVALUATED,
		storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_PASS,
		storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_FAIL:
		return nil
	default:
		return invalidConfig("unknown on_empty behavior %d", onEmpty)
	}
}

// validateThresholdMetric accepts the two real units; UNSPECIFIED means COUNT in
// thresholdMetric. An unknown number would silently become COUNT and change what a
// threshold means.
func validateThresholdMetric(metric storepb.QualityThresholdMetric) error {
	switch metric {
	case storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_UNSPECIFIED,
		storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_COUNT,
		storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_PERCENT:
		return nil
	default:
		return invalidConfig("unknown threshold metric %d", metric)
	}
}

// validatePercentSupport is the save-time gate on threshold_metric PERCENT. It
// consults the one allow-list (ruleTypeAllowsPercent) and explains a refusal with
// the helper the executor's runtime backstop also uses, so the save path and a
// stored rule cannot disagree about which types a percentage threshold means
// anything for.
func validatePercentSupport(ruleType storepb.QualityRuleType, metric storepb.QualityThresholdMetric) error {
	if metric != storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_PERCENT {
		return nil
	}
	if ruleTypeAllowsPercent(ruleType) {
		return nil
	}
	return percentThresholdUnsupported(ruleType)
}

// percentThresholdUnsupported explains why a threshold in PERCENT is meaningless
// for one rule type, naming the unit the rule actually uses. The save-time gate and
// the executor's runtime backstop share it, so a rule is refused with the same
// wording whether it is being saved or re-executed.
func percentThresholdUnsupported(ruleType storepb.QualityRuleType) error {
	switch ruleType {
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT:
		return invalidConfig("row_count bounds the row count with min_rows/max_rows/exact_rows; threshold_metric PERCENT does not apply")
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE:
		return invalidConfig("row_count_change bounds the change with max_increase_pct/max_decrease_pct; threshold_metric PERCENT does not apply")
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT:
		// null_percent names its own unit: max_null_count/warn_null_count or
		// max_null_pct/warn_null_pct. The shared threshold_metric is never read, so a
		// PERCENT value there would describe a setting the rule does not use.
		return invalidConfig("null_percent chooses count or percentage in its own config (max_null_count or max_null_pct); threshold_metric does not apply")
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS:
		return invalidConfig("freshness bounds the lag with max_lag_seconds; threshold_metric PERCENT does not apply")
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL:
		// The statement returns failing rows itself, so there is no filtered total to
		// divide by.
		return invalidConfig("custom_sql returns failed rows directly, so there is no total to divide by; threshold_metric PERCENT is not supported")
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT:
		// The drift snapshot is a set of expected columns, not a sample of rows; a
		// percentage of a tiny fixed list is not a meaningful threshold.
		return invalidConfig("schema_drift measures a count of drift items; threshold_metric PERCENT is not supported")
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE,
		storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE:
		// These thresholds bound an absolute value (an interval edge or a tolerated
		// difference), not a fraction of rows.
		return invalidConfig("%s thresholds are absolute values; threshold_metric PERCENT is not supported", ruleType)
	case storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED:
		return invalidConfig("a rule type is required")
	default:
		return invalidConfig("threshold_metric PERCENT is not supported by %s", ruleType)
	}
}

// ruleTypeAllowsPercent reports whether the count-type rule's observation carries
// a denominator, so a percentage threshold has a real meaning. For the SQL count
// rules that is total_rows; a CEL rule's denominator is the number of sampled
// rows it evaluated. The descriptor table is the single source of truth for both
// validatePercentSupport (save) and validateExecutionMetric (runtime backstop).
// Everything else rejects PERCENT: custom_sql, row_count, row_count_change and
// freshness report no total to divide by; null_percent names its own
// count/percentage unit in its config; and schema_drift, aggregate and cross_table
// bound absolute measurements.
func ruleTypeAllowsPercent(ruleType storepb.QualityRuleType) bool {
	spec, ok := ruleTypeSpecFor(ruleType)
	return ok && spec.Percent
}

// validateFilter parses the filter and compiles it against the target, which is
// where column existence and value conversion are checked. The dialect is needed
// only when there is a clause to render, so a rule without a filter does not
// depend on the engine.
func validateFilter(target ResolvedTarget, filter *storepb.QualityFilter) error {
	parsed, err := ParseFilter(filter)
	if err != nil {
		return err
	}
	if len(parsed.Clauses) == 0 {
		return nil
	}
	// A filter value may be a time variable. Resolving it against a reference
	// instant is enough for the type check: every rendering of ${today} is a date
	// and of ${now} a timestamp, whatever the execution time turns out to be.
	resolved, err := ResolveFilterVariables(parsed, referenceTimeVariables())
	if err != nil {
		return err
	}
	dialect, err := DialectFor(target.Engine)
	if err != nil {
		return invalidConfig("%v", err)
	}
	if _, _, err := CompileFilter(dialect, target, resolved); err != nil {
		return err
	}
	return nil
}

// validateRowCountConfig checks the row-count bounds: at least one bound, exact is
// exclusive with min/max (the evaluator gives exact precedence, so combining them
// would silently ignore a configured bound), and the warn bounds sit inside the
// fail bounds, where a warning can actually fire before the failure.
func validateRowCountConfig(config *storepb.RowCountConfig, requireBound bool) error {
	if config == nil {
		return invalidConfig("the row-count config is missing")
	}
	// A baseline-mode check learns its bounds, so it may carry none. Every other
	// check needs at least one, or it has nothing to compare the count with.
	if requireBound && config.MinRows == nil && config.MaxRows == nil && config.ExactRows == nil {
		return invalidConfig("a row-count rule needs at least one of min_rows, max_rows or exact_rows")
	}
	if config.ExactRows != nil {
		if *config.ExactRows < 0 {
			return invalidConfig("exact_rows must not be negative")
		}
		if config.MinRows != nil || config.MaxRows != nil {
			return invalidConfig("exact_rows cannot be combined with min_rows or max_rows")
		}
	}
	if config.MinRows != nil && *config.MinRows < 0 {
		return invalidConfig("min_rows must not be negative")
	}
	if config.MaxRows != nil && *config.MaxRows < 0 {
		return invalidConfig("max_rows must not be negative")
	}
	if config.MinRows != nil && config.MaxRows != nil && *config.MinRows > *config.MaxRows {
		return invalidConfig("min_rows %d exceeds max_rows %d", *config.MinRows, *config.MaxRows)
	}
	if config.WarnMinRows != nil {
		if *config.WarnMinRows < 0 {
			return invalidConfig("warn_min_rows must not be negative")
		}
		if config.MinRows != nil && *config.WarnMinRows < *config.MinRows {
			return invalidConfig("warn_min_rows %d is below min_rows %d", *config.WarnMinRows, *config.MinRows)
		}
	}
	if config.WarnMaxRows != nil {
		if *config.WarnMaxRows < 0 {
			return invalidConfig("warn_max_rows must not be negative")
		}
		if config.MaxRows != nil && *config.WarnMaxRows > *config.MaxRows {
			return invalidConfig("warn_max_rows %d is above max_rows %d", *config.WarnMaxRows, *config.MaxRows)
		}
	}
	if config.WarnMinRows != nil && config.WarnMaxRows != nil && *config.WarnMinRows > *config.WarnMaxRows {
		return invalidConfig("warn_min_rows %d exceeds warn_max_rows %d", *config.WarnMinRows, *config.WarnMaxRows)
	}
	return nil
}

// validateRowCountChangeConfig checks the change bounds: at least one bound, every
// bound within 0–1000 percent, and each warn bound no wider than its fail bound.
func validateRowCountChangeConfig(config *storepb.RowCountChangeConfig) error {
	if config == nil {
		return invalidConfig("the row-count-change config is missing")
	}
	if config.MaxIncreasePct == nil && config.MaxDecreasePct == nil &&
		config.WarnIncreasePct == nil && config.WarnDecreasePct == nil {
		return invalidConfig("a row-count-change rule needs at least one change bound")
	}
	for _, bound := range []struct {
		name  string
		value *float64
	}{
		{name: "max_increase_pct", value: config.MaxIncreasePct},
		{name: "max_decrease_pct", value: config.MaxDecreasePct},
		{name: "warn_increase_pct", value: config.WarnIncreasePct},
		{name: "warn_decrease_pct", value: config.WarnDecreasePct},
	} {
		if bound.value == nil {
			continue
		}
		if math.IsNaN(*bound.value) || math.IsInf(*bound.value, 0) {
			return invalidConfig("%s must be a finite number", bound.name)
		}
		if *bound.value < 0 || *bound.value > 1000 {
			return invalidConfig("%s %v is outside the accepted 0–1000 percent range", bound.name, *bound.value)
		}
	}
	if config.MaxIncreasePct != nil && config.WarnIncreasePct != nil && *config.WarnIncreasePct > *config.MaxIncreasePct {
		return invalidConfig("warn_increase_pct %v exceeds max_increase_pct %v", *config.WarnIncreasePct, *config.MaxIncreasePct)
	}
	if config.MaxDecreasePct != nil && config.WarnDecreasePct != nil && *config.WarnDecreasePct > *config.MaxDecreasePct {
		return invalidConfig("warn_decrease_pct %v exceeds max_decrease_pct %v", *config.WarnDecreasePct, *config.MaxDecreasePct)
	}
	return nil
}

// validateNullPercentConfig checks the null-percent rule: the column exists, exactly
// one of the count and percentage families is configured (they measure different
// things and the evaluator picks one), the family carries its fail level, and the
// warn level is inside the fail level.
func validateNullPercentConfig(target ResolvedTarget, config *storepb.NullPercentConfig, requireBound bool) error {
	if config == nil {
		return invalidConfig("the null-percent config is missing")
	}
	column, err := requireNullTestColumn(target, config.GetColumn())
	if err != nil {
		return err
	}
	// Custom missing values are a null_percent extension: they compare the column
	// against bound values, so the type must support equality, and a value the
	// column cannot hold is a save-time error rather than a query that silently
	// matches nothing.
	if len(config.GetNullValues()) > 0 {
		if _, err := requireValueComparisonColumn(target, column.Name); err != nil {
			return err
		}
	}
	if _, err := nullPercentValues(column, config.GetNullValues()); err != nil {
		return err
	}
	countForm := config.MaxNullCount != nil || config.WarnNullCount != nil
	percentForm := config.MaxNullPct != nil || config.WarnNullPct != nil
	switch {
	case countForm && percentForm:
		return invalidConfig("null_percent uses max_null_count or max_null_pct, not both")
	case !countForm && !percentForm && requireBound:
		return invalidConfig("null_percent needs max_null_count or max_null_pct")
	}
	if !countForm && !percentForm {
		// A baseline-mode check learns its bound, so there is no static pair to
		// validate and the unit follows the default (the percentage).
		return nil
	}
	if countForm {
		if config.MaxNullCount == nil {
			return invalidConfig("warn_null_count needs max_null_count")
		}
		if *config.MaxNullCount < 0 {
			return invalidConfig("max_null_count must not be negative")
		}
		if config.WarnNullCount != nil {
			if *config.WarnNullCount < 0 {
				return invalidConfig("warn_null_count must not be negative")
			}
			if *config.WarnNullCount > *config.MaxNullCount {
				return invalidConfig("warn_null_count %d exceeds max_null_count %d", *config.WarnNullCount, *config.MaxNullCount)
			}
		}
		return nil
	}
	if *config.MaxNullPct < 0 || *config.MaxNullPct > 100 || math.IsNaN(*config.MaxNullPct) || math.IsInf(*config.MaxNullPct, 0) {
		return invalidConfig("max_null_pct %v is outside the accepted 0–100 range", *config.MaxNullPct)
	}
	if config.WarnNullPct != nil {
		if *config.WarnNullPct < 0 || *config.WarnNullPct > 100 || math.IsNaN(*config.WarnNullPct) || math.IsInf(*config.WarnNullPct, 0) {
			return invalidConfig("warn_null_pct %v is outside the accepted 0–100 range", *config.WarnNullPct)
		}
		if *config.WarnNullPct > *config.MaxNullPct {
			return invalidConfig("warn_null_pct %v exceeds max_null_pct %v", *config.WarnNullPct, *config.MaxNullPct)
		}
	}
	return nil
}

// validateUniqueConfig checks a single-column uniqueness rule.
func validateUniqueConfig(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	unique := config.GetUnique()
	if unique == nil {
		return invalidConfig("the unique config is missing")
	}
	if _, err := requireGroupingColumn(target, unique.GetColumn()); err != nil {
		return err
	}
	if !unique.GetCountNulls() {
		if _, err := requireNullTestColumn(target, unique.GetColumn()); err != nil {
			return err
		}
	}
	return validateCountThresholds(config, unique.FailThreshold, unique.WarnThreshold)
}

// validateUniqueCombinationConfig checks a composite-key uniqueness rule. The
// column list and all_columns are alternatives: accepting both (and ignoring one
// of them) would make the saved rule mean something other than what the user saw.
func validateUniqueCombinationConfig(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	combination := config.GetUniqueCombination()
	if combination == nil {
		return invalidConfig("the unique-combination config is missing")
	}
	names := combination.GetColumns()
	if combination.GetAllColumns() {
		if len(names) > 0 {
			return invalidConfig("all_columns cannot be combined with an explicit columns list")
		}
		names = target.ColumnNames()
	}
	if len(names) == 0 {
		return invalidConfig("a unique-combination rule needs at least one column")
	}
	if len(names) > compileMaxUniqueColumns {
		return invalidConfig("a unique-combination rule allows at most %d columns, got %d", compileMaxUniqueColumns, len(names))
	}
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		column, err := requireGroupingColumn(target, name)
		if err != nil {
			return err
		}
		if _, duplicate := seen[column.Name]; duplicate {
			return invalidConfig("column %q is listed more than once", column.Name)
		}
		seen[column.Name] = struct{}{}
		if !combination.GetCountNulls() {
			if _, err := requireNullTestColumn(target, column.Name); err != nil {
				return err
			}
		}
	}
	return validateCountThresholds(config, combination.FailThreshold, combination.WarnThreshold)
}

// validateAcceptedValuesConfig checks the accepted-values rule: the checked
// column exists with the capability its source needs, the source names exactly one
// of the three value sources, and that source's parameters are usable.
func validateAcceptedValuesConfig(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	accepted := config.GetAcceptedValues()
	source, err := acceptedValuesSourceOf(accepted)
	if err != nil {
		return err
	}
	column, err := acceptedValuesColumn(target, accepted, source)
	if err != nil {
		return err
	}
	if err := validateAcceptedValuesSource(target, accepted, source, column); err != nil {
		return err
	}
	return validateCountThresholds(config, accepted.FailThreshold, accepted.WarnThreshold)
}

// validateRangeConfig checks the range rule: a numeric or temporal column, at
// least one bound, bounds the column's type can represent, and an ordered numeric
// pair. A temporal pair stays a string and its order is the engine's cast, so its
// order is not compared here; each bound must still be a parseable ISO-8601 literal.
func validateRangeConfig(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	rangeConfig := config.GetRange()
	if rangeConfig == nil {
		return invalidConfig("the range config is missing")
	}
	column, err := validateComparableColumn(target, rangeConfig.GetColumn())
	if err != nil {
		return err
	}
	if rangeConfig.Min == nil && rangeConfig.Max == nil {
		return invalidConfig("a range rule needs min or max")
	}
	var lower, upper any
	if rangeConfig.Min != nil {
		if err := validateRangeBound(column, "min", *rangeConfig.Min); err != nil {
			return err
		}
		if column.Kind == ColumnKindNumeric {
			converted, err := convertFilterValue(column, strings.TrimSpace(*rangeConfig.Min))
			if err != nil {
				return err
			}
			lower = converted
		}
	}
	if rangeConfig.Max != nil {
		if err := validateRangeBound(column, "max", *rangeConfig.Max); err != nil {
			return err
		}
		if column.Kind == ColumnKindNumeric {
			converted, err := convertFilterValue(column, strings.TrimSpace(*rangeConfig.Max))
			if err != nil {
				return err
			}
			upper = converted
		}
	}
	if lower != nil && upper != nil {
		if order, ok := compareNumericArgs(lower, upper); ok && order > 0 {
			return invalidConfig("min %q exceeds max %q", *rangeConfig.Min, *rangeConfig.Max)
		}
	}
	return validateCountThresholds(config, rangeConfig.FailThreshold, rangeConfig.WarnThreshold)
}

// validateRangeBound checks one range bound. A numeric bound must parse; a temporal
// bound must be one ISO-8601 literal. Both stay bound as parameters and the engine
// casts them, but a value that cannot parse would only surface as an execution
// error on the next run, which is a save-time mistake, not a data verdict.
func validateRangeBound(column ColumnInfo, name, value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return invalidConfig("range %s must not be empty", name)
	}
	switch column.Kind {
	case ColumnKindNumeric:
		if _, err := parseNumericArg(column, trimmed, "range "+name); err != nil {
			return err
		}
	case ColumnKindTemporal:
		if !parseTemporalLiteral(column, trimmed) {
			return temporalLiteralError("range "+name, column, trimmed)
		}
	default:
	}
	return nil
}

// validateRegexConfig checks the regex rule: a string column and a pattern the
// target engine's regular-expression dialect accepts. The pattern is trimmed the
// same way the compiler trims it, so a whitespace-only pattern is rejected rather
// than bound as a match-nothing regex.
func validateRegexConfig(target ResolvedTarget, config *storepb.RegexConfig) error {
	if config == nil {
		return invalidConfig("the regex config is missing")
	}
	if err := validateRegexColumn(target, config.GetColumn()); err != nil {
		return err
	}
	pattern := strings.TrimSpace(config.GetPattern())
	if pattern == "" {
		return invalidConfig("a regex rule needs a pattern")
	}
	return validateRegexPattern(target.Engine, pattern)
}

// validateRegexPattern checks the pattern with the target's dialect. Go's regexp
// (RE2) is the default; Hive's RLIKE is Java, which accepts lookaround and
// (?<name>) groups that RE2 rejects, and rejects the Go/Python (?P<name>) group
// that RE2 accepts. regexp2 is a closer approximation to Java; Go's regexp remains
// the fallback for Java-valid constructs regexp2 does not parse (such as \Q...\E).
// POSIX character classes still follow each engine's own semantics; this validates
// syntax, not the runtime meaning of every class.
func validateRegexPattern(engine storepb.Engine, pattern string) error {
	if engine != storepb.Engine_HIVE {
		if _, err := regexp.Compile(pattern); err != nil {
			return invalidConfig("the regex pattern does not compile: %v", err)
		}
		return nil
	}
	if strings.Contains(pattern, "(?P<") || strings.Contains(pattern, "(?P=") {
		return invalidConfig("the regex pattern is not valid Hive/Java regular expression syntax: (?P<...>) and (?P=...) named groups are Go/Python syntax; Hive uses (?<name>...)")
	}
	_, javaErr := regexp2.Compile(pattern, 0)
	if javaErr == nil {
		return nil
	}
	if _, err := regexp.Compile(pattern); err == nil {
		return nil
	}
	return invalidConfig("the regex pattern is not valid Hive/Java regular expression syntax: %v", javaErr)
}

// validateStringLengthConfig checks the string-length rule: a string column, at
// least one bound, and 0 ≤ min_len ≤ max_len.
func validateStringLengthConfig(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	length := config.GetStringLength()
	if length == nil {
		return invalidConfig("the string-length config is missing")
	}
	if err := validateLengthColumn(target, length.GetColumn()); err != nil {
		return err
	}
	if length.MinLen == nil && length.MaxLen == nil {
		return invalidConfig("a string-length rule needs min_len or max_len")
	}
	if length.MinLen != nil && *length.MinLen < 0 {
		return invalidConfig("min_len must not be negative")
	}
	if length.MaxLen != nil && *length.MaxLen < 0 {
		return invalidConfig("max_len must not be negative")
	}
	if length.MinLen != nil && length.MaxLen != nil && *length.MinLen > *length.MaxLen {
		return invalidConfig("min_len %d exceeds max_len %d", *length.MinLen, *length.MaxLen)
	}
	return validateCountThresholds(config, length.FailThreshold, length.WarnThreshold)
}

// validateReferentialIntegrityConfig checks the referential rule's shape: the
// child column exists, the parent table reference fits the engine's naming
// convention, and the parent column is named. The parent's existence and column
// types need the registry, so they are checked in ValidateRule, which has the
// store; ValidateConfig must stay free of database reads.
func validateReferentialIntegrityConfig(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	referential := config.GetReferentialIntegrity()
	if referential == nil {
		return invalidConfig("the referential-integrity config is missing")
	}
	if _, err := requireColumn(target, referential.GetChildColumn()); err != nil {
		return err
	}
	if _, _, err := parentTableName(target, referential.GetParentTable()); err != nil {
		return err
	}
	if strings.TrimSpace(referential.GetParentColumn()) == "" {
		return invalidConfig("a referential-integrity rule needs a parent column")
	}
	return validateCountThresholds(config, referential.FailThreshold, referential.WarnThreshold)
}

// relatedTableName turns a related table reference — "table" or
// "schema.table"/"database.table" — into the schema and table segments of its
// registry GUID. A related table always lives in the target's own container: on
// the MySQL family that container is the database, so the schema segment is empty
// and "database.table" is accepted only when it names the target's database; on
// PostgreSQL/MSSQL the container is the schema, a bare "table" takes the target's
// schema, and an explicit schema must be the target's.
func relatedTableName(target ResolvedTarget, spec, role, ruleName string) (schema, table string, err error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return "", "", invalidConfig("a %s rule needs a %s", ruleName, role)
	}
	parts := strings.Split(spec, ".")
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			return "", "", invalidConfig("%s %q is not a valid table name", role, spec)
		}
	}
	if addressesTableByDatabase(target.Engine) {
		switch len(parts) {
		case 1:
			return "", parts[0], nil
		case 2:
			if !strings.EqualFold(parts[0], target.Database) {
				return "", "", invalidConfig("%s %q must be in the rule's database %q", role, spec, target.Database)
			}
			return "", parts[1], nil
		default:
			return "", "", invalidConfig("%s %q must be \"table\" or \"database.table\"", role, spec)
		}
	}
	switch len(parts) {
	case 1:
		return target.Schema, parts[0], nil
	case 2:
		if target.Schema != "" && !strings.EqualFold(parts[0], target.Schema) {
			return "", "", invalidConfig("%s %q must be in the rule's schema %q", role, spec, target.Schema)
		}
		// Return the target's canonical schema, not the author's casing: the
		// registry GUID is built from this and must match the syncer's identity.
		return target.Schema, parts[1], nil
	default:
		return "", "", invalidConfig("%s %q must be \"table\" or \"schema.table\"", role, spec)
	}
}

// parentTableName turns the config's parent_table into its registry segments.
func parentTableName(target ResolvedTarget, spec string) (schema, table string, err error) {
	return relatedTableName(target, spec, "parent table", "referential-integrity")
}

// relatedTargetGUID builds the registry GUID of a related relation from the
// target's resolved container and the parsed relation name. The GUID is the same
// ';'-joined path the schema syncer registers, so the lookup is the registry's own
// identity rather than a name match.
func relatedTargetGUID(target ResolvedTarget, schema, table string) string {
	return common.BuildMetaGUID(target.InstanceResourceID, target.Database, schema, table)
}

// resolveRelatedRelation resolves a related relation against the registry. A
// related table may be a table, a view or an external table; the first type the
// registry knows wins, so a rule keeps working when the relation it names is one
// of those rather than a base table.
func resolveRelatedRelation(ctx context.Context, s *store.Store, guid string) (*ResolvedTarget, error) {
	metaTypes := []storepb.MetaType{
		storepb.MetaType_TABLE,
		storepb.MetaType_EXTERNAL_TABLE,
		storepb.MetaType_VIEW,
		storepb.MetaType_MATERIALIZED_VIEW,
	}
	var lastErr error
	for _, metaType := range metaTypes {
		resolution, err := ResolveTarget(ctx, s, guid, metaType)
		if err == nil {
			return &resolution.Target, nil
		}
		if common.ErrorCode(err) != common.NotFound {
			return nil, err
		}
		lastErr = err
	}
	return nil, lastErr
}

// validateReferentialParent resolves the parent table against the registry and
// checks that the join is expressible: the parent column exists, both sides have
// equality, and their types compare. It is the part of referential-integrity
// validation the config-only layer cannot do: CompileInput carries only the
// child's resolved target, so without this the first sign of a wrong parent would
// be a runtime ERROR after the rule was saved.
//
// Kind equality alone is not enough. The "string" kind holds text, jsonb, uuid,
// bytea and user-defined types alike, and a join between a jsonb child and a text
// parent has no operator even though both are "string".
func validateReferentialParent(ctx context.Context, s *store.Store, target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	referential := config.GetReferentialIntegrity()
	if referential == nil {
		return invalidConfig("the referential-integrity config is missing")
	}
	childName := strings.TrimSpace(referential.GetChildColumn())
	child, err := requireComparisonColumn(target, childName)
	if err != nil {
		return err
	}
	parentSchema, parentTable, err := parentTableName(target, referential.GetParentTable())
	if err != nil {
		return err
	}
	parentGUID := relatedTargetGUID(target, parentSchema, parentTable)
	parent, err := resolveRelatedRelation(ctx, s, parentGUID)
	if err != nil {
		if common.ErrorCode(err) == common.NotFound {
			// The parent is a registry object of the same instance; a missing row
			// means the rule names a relation that does not exist (or was dropped),
			// not that the server failed.
			return invalidConfig("parent table %q does not exist or was dropped", referential.GetParentTable())
		}
		return err
	}
	parentColumnName := strings.TrimSpace(referential.GetParentColumn())
	parentColumn, ok := parent.Column(parentColumnName)
	if !ok {
		return invalidConfig("parent column %q does not exist on %q", parentColumnName, referential.GetParentTable())
	}
	if parentColumn.Kind == ColumnKindUnknown {
		return invalidConfig("cannot compare columns %q and %q: this build cannot classify the parent column's type", child.Name, parentColumn.Name)
	}
	if !supportsComparison(parentColumn, target.Engine) {
		return invalidConfig("parent column %q is %s; the engine cannot compare values of this type", parentColumn.Name, parentColumn.Type)
	}
	if !comparableColumnTypes(child, parentColumn, target.Engine) {
		return invalidConfig("columns %q (%s) and %q (%s) are not comparable; a referential rule needs both sides to be text or the same type", child.Name, child.Type, parentColumn.Name, parentColumn.Type)
	}
	return nil
}

// resolveCrossTableReference resolves a reconciliation's reference relation against
// the registry. A reference is an ordinary registry target, so it may be a table,
// an external table, a view or a materialized view in any database or instance of
// the workspace.
func resolveCrossTableReference(ctx context.Context, s *store.Store, config *storepb.QualityRuleConfig) (*Resolution, error) {
	cross := config.GetCrossTable()
	if cross == nil {
		// The pure config validator reports a missing config.
		return nil, invalidConfig("the cross-table config is missing")
	}
	reference := cross.GetReference()
	if reference == nil || strings.TrimSpace(reference.GetMetaGuid()) == "" {
		return nil, invalidConfig("a cross-table rule needs a reference table")
	}
	if err := validateReferenceMetaType(reference.GetMetaType()); err != nil {
		return nil, err
	}
	resolved, err := ResolveTarget(ctx, s, strings.TrimSpace(reference.GetMetaGuid()), reference.GetMetaType())
	if err != nil {
		if common.ErrorCode(err) == common.NotFound {
			// The reference is a registry object of the workspace; a missing row means
			// the rule names a relation that does not exist (or was dropped), not that
			// the server failed.
			return nil, invalidConfig("reference table %q does not exist or was dropped", reference.GetMetaGuid())
		}
		return nil, err
	}
	return resolved, nil
}

// validateReferenceMetaType accepts the relation types a reconciliation may read.
func validateReferenceMetaType(metaType storepb.MetaType) error {
	switch metaType {
	case storepb.MetaType_TABLE, storepb.MetaType_EXTERNAL_TABLE,
		storepb.MetaType_VIEW, storepb.MetaType_MATERIALIZED_VIEW:
		return nil
	case storepb.MetaType_UNSPECIFIED:
		return invalidConfig("a cross-table reference needs an object type")
	default:
		return invalidConfig("a cross-table reference must be a table, external table, view or materialized view, not a %s", metaType)
	}
}

// validateCrossTableReference checks the reference side against its resolved
// metadata: the right aggregate's column must exist and be numeric for every
// non-COUNT function. The compiler resolves the same column, so this step exists to
// report a bad parameter rather than SQL.
func validateCrossTableReference(target, reference ResolvedTarget, config *storepb.QualityRuleConfig) error {
	cross := config.GetCrossTable()
	if cross == nil {
		return nil
	}
	rightFunction := cross.GetRightFunction()
	if rightFunction != storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT {
		rightColumnName := strings.TrimSpace(cross.GetRightColumn())
		rightColumn, ok := reference.Column(rightColumnName)
		if !ok {
			return invalidConfig("right column %q does not exist on %q", rightColumnName, reference.GUID)
		}
		if err := validateAggregateColumnKind(rightColumn, rightFunction); err != nil {
			return err
		}
		// The evaluator subtracts the two observations as numbers, so every non-COUNT
		// side must be numeric: MIN/MAX on a date would be a timestamp, not a
		// difference.
		if rightColumn.Kind != ColumnKindNumeric {
			return invalidConfig("a cross-table %s needs a numeric column; %q is %s", aggregateFunctionName(rightFunction), rightColumn.Name, rightColumn.Type)
		}
	}
	leftFunction := cross.GetLeftFunction()
	if leftFunction == storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT {
		return nil
	}
	leftColumn, ok := target.Column(strings.TrimSpace(cross.GetLeftColumn()))
	if !ok {
		// The config-only validator reports the missing column.
		return nil
	}
	if leftColumn.Kind != ColumnKindNumeric {
		return invalidConfig("a cross-table %s needs a numeric column; %q is %s", aggregateFunctionName(leftFunction), leftColumn.Name, leftColumn.Type)
	}
	return nil
}

// isMySQLWireEngine reports whether the engine shares the MySQL naming convention
// (one container, no schema segment). ClickHouse belongs here for its naming even
// though it speaks its own protocol: it addresses objects as database.table and
// has no schema level.
func isMySQLWireEngine(engine storepb.Engine) bool {
	switch engine {
	case storepb.Engine_MYSQL, storepb.Engine_TIDB, storepb.Engine_MARIADB,
		storepb.Engine_OCEANBASE, storepb.Engine_STARROCKS, storepb.Engine_DORIS,
		storepb.Engine_CLICKHOUSE:
		return true
	default:
		return false
	}
}

// addressesTableByDatabase reports whether a table is addressed as database.table:
// the engine has one container level, the database, and nothing between it and its
// objects. The MySQL family and Hive answer yes; PostgreSQL and SQL Server address a
// table as schema.table inside a database the connection selects.
func addressesTableByDatabase(engine storepb.Engine) bool {
	return isMySQLWireEngine(engine) || engine == storepb.Engine_HIVE
}

// validateCrossColumnConfig checks the cross-column rule: two comparable columns of
// the same kind (comparing a date to a number has no engine-independent meaning),
// a real operator, and a tolerance only where arithmetic can absorb it.
func validateCrossColumnConfig(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	cross := config.GetCrossColumn()
	if cross == nil {
		return invalidConfig("the cross-column config is missing")
	}
	left, err := validateComparableColumn(target, cross.GetLeftColumn())
	if err != nil {
		return err
	}
	right, err := validateComparableColumn(target, cross.GetRightColumn())
	if err != nil {
		return err
	}
	if left.Kind != right.Kind {
		return invalidConfig("columns %q (%s) and %q (%s) are not comparable", left.Name, left.Kind, right.Name, right.Kind)
	}
	if err := validateComparisonOperator(cross.GetOp()); err != nil {
		return err
	}
	if cross.Tolerance != nil {
		if math.IsNaN(*cross.Tolerance) || math.IsInf(*cross.Tolerance, 0) {
			return invalidConfig("the cross-column tolerance must be a finite number")
		}
		if *cross.Tolerance < 0 {
			return invalidConfig("the cross-column tolerance must not be negative")
		}
		if left.Kind != ColumnKindNumeric {
			return invalidConfig("a cross-column tolerance needs numeric columns")
		}
	}
	return validateCountThresholds(config, cross.FailThreshold, cross.WarnThreshold)
}

// validateComparisonOperator accepts the six real comparisons and rejects
// UNSPECIFIED and unknown numbers.
func validateComparisonOperator(op storepb.QualityComparisonOperator) error {
	switch op {
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_EQ,
		storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_NE,
		storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_LT,
		storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_LTE,
		storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_GT,
		storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_GTE:
		return nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_UNSPECIFIED:
		return invalidConfig("a cross-column rule needs a comparison operator")
	default:
		return invalidConfig("unknown comparison operator %d", op)
	}
}

// validateFreshnessConfig checks the freshness rule: a temporal column, a positive
// fail lag, and a non-negative warn lag that is strictly smaller (a warn lag equal
// to the fail lag could never be reported: the fail check runs first).
func validateFreshnessConfig(target ResolvedTarget, config *storepb.FreshnessConfig, requireBound bool) error {
	if config == nil {
		return invalidConfig("the freshness config is missing")
	}
	if err := validateTemporalColumn(target, config.GetTimestampColumn()); err != nil {
		return err
	}
	if requireBound && config.GetMaxLagSeconds() <= 0 {
		return invalidConfig("max_lag_seconds must be greater than zero")
	}
	if config.WarnLagSeconds != nil {
		if *config.WarnLagSeconds < 0 {
			return invalidConfig("warn_lag_seconds must not be negative")
		}
		if *config.WarnLagSeconds >= config.GetMaxLagSeconds() {
			return invalidConfig("warn_lag_seconds %d must be smaller than max_lag_seconds %d", *config.WarnLagSeconds, config.GetMaxLagSeconds())
		}
	}
	return nil
}

// validateCustomSQLConfig checks the custom-SQL rule: the statement is a single
// read-only SELECT/WITH this build's parser accepts for the target engine, within
// the size limit, and the thresholds are legal.
func validateCustomSQLConfig(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	custom := config.GetCustomSql()
	if custom == nil {
		return invalidConfig("the custom-SQL config is missing")
	}
	if err := ValidateCustomSQL(target.Engine, custom.GetSql()); err != nil {
		return err
	}
	return validateCountThresholds(config, custom.FailThreshold, custom.WarnThreshold)
}

// validateCountThresholds checks the fail/warn pair shared by the count-type rules.
// COUNT thresholds are failed rows, so they are non-negative; PERCENT thresholds
// are a percentage of the filtered rows, so they also stay within 0–100. An unset
// fail threshold means 0, which is what the evaluator uses; a warn level above the
// fail level could never be reported because the fail check runs first.
// validateCELExpressionConfig checks one CEL rule: the referenced columns exist
// and are representable in CEL (money is not, because it arrives as decorated
// currency text), the sample size is legal, the thresholds are consistent in their
// unit, and the expression compiles to a bool against those columns' CEL types.
func validateCELExpressionConfig(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	celConfig := config.GetCelExpression()
	if celConfig == nil {
		return invalidConfig("the CEL expression config is missing")
	}
	columns, err := celColumns(target, celConfig.GetColumns())
	if err != nil {
		return err
	}
	// A CEL expression compares the value as a plain number; money reaches this
	// process as currency text (the aggregate path has to strip it), so a money
	// column would turn every row into BAD_DATA after the rule was saved.
	for _, column := range columns {
		if isMoneyType(column.Type) {
			return invalidConfig("column %q is %s; a CEL expression reads a value as a plain number, and money renders as decorated currency text; use an aggregate or range rule instead", column.Name, column.Type)
		}
	}
	if _, err := celSampleRows(celConfig.GetSampleRows()); err != nil {
		return err
	}
	if err := validateCountThresholds(config, celConfig.FailThreshold, celConfig.WarnThreshold); err != nil {
		return err
	}
	if _, err := CompileCEL(columns, celConfig.GetExpression()); err != nil {
		return err
	}
	return nil
}

func validateCountThresholds(config *storepb.QualityRuleConfig, fail, warn *float64) error {
	percent := thresholdMetric(config) == storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_PERCENT
	failValue := 0.0
	if fail != nil {
		failValue = *fail
	}
	if err := validateThresholdValue("failure threshold", failValue, percent); err != nil {
		return err
	}
	if warn != nil {
		if err := validateThresholdValue("warning threshold", *warn, percent); err != nil {
			return err
		}
		if *warn > failValue {
			return invalidConfig("warning threshold %v exceeds failure threshold %v", *warn, failValue)
		}
	}
	return nil
}

// validateThresholdValue checks one threshold in its unit.
func validateThresholdValue(name string, value float64, percent bool) error {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return invalidConfig("%s must be a finite number", name)
	}
	if value < 0 {
		return invalidConfig("%s must not be negative", name)
	}
	if percent && value > 100 {
		return invalidConfig("%s %v is above 100 percent", name, value)
	}
	return nil
}

// validateRegexColumn resolves a column and requires regular-expression support.
func validateRegexColumn(target ResolvedTarget, name string) error {
	_, err := requireRegexColumn(target, name)
	return err
}

// validateLengthColumn resolves a column and requires a character-length function.
func validateLengthColumn(target ResolvedTarget, name string) error {
	_, err := requireLengthColumn(target, name)
	return err
}

// validateTemporalColumn resolves a column and requires it to be a date/time.
func validateTemporalColumn(target ResolvedTarget, name string) error {
	column, err := requireColumn(target, name)
	if err != nil {
		return err
	}
	if column.Kind != ColumnKindTemporal {
		return invalidConfig("column %q is %s; this rule needs a temporal column", column.Name, column.Type)
	}
	return nil
}

// validateComparableColumn resolves a column whose values support ordering. Text is
// excluded: a range over text is a collation question, not a data quality check.
func validateComparableColumn(target ResolvedTarget, name string) (ColumnInfo, error) {
	column, err := requireColumn(target, name)
	if err != nil {
		return ColumnInfo{}, err
	}
	if column.Kind != ColumnKindNumeric && column.Kind != ColumnKindTemporal {
		return ColumnInfo{}, invalidConfig("column %q is %s; this rule needs a numeric or temporal column", column.Name, column.Type)
	}
	return column, nil
}

// validateSchemaDriftConfig checks the snapshot a drift rule compares against: at
// least one expected column, every entry with a non-empty unique name and a type,
// and sane thresholds. PERCENT is refused earlier (the observation is a fixed
// count of drift items); check_types, check_order and allow_extra_columns are
// booleans with a fixed meaning, so they need no validation.
func validateSchemaDriftConfig(config *storepb.QualityRuleConfig) error {
	drift := config.GetSchemaDrift()
	if drift == nil {
		return invalidConfig("the schema-drift config is missing")
	}
	expected := drift.GetExpectedColumns()
	if len(expected) == 0 {
		return invalidConfig("a schema-drift rule needs at least one expected column")
	}
	seen := make(map[string]struct{}, len(expected))
	for _, column := range expected {
		if column == nil {
			return invalidConfig("a schema-drift snapshot column is required")
		}
		name := strings.TrimSpace(column.GetName())
		if name == "" {
			return invalidConfig("every expected column needs a name")
		}
		if _, ok := seen[name]; ok {
			return invalidConfig("expected column %q is named more than once", name)
		}
		seen[name] = struct{}{}
		if strings.TrimSpace(column.GetType()) == "" {
			return invalidConfig("expected column %q needs a type", name)
		}
	}
	return validateCountThresholds(config, drift.FailThreshold, drift.WarnThreshold)
}

// validateGroupCheckConfig checks a grouped row-count rule: 1–5 existing group
// columns with no repeats, at least one row bound with min ≤ max, and sane
// thresholds in the configured unit.
func validateGroupCheckConfig(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	group := config.GetGroupCheck()
	if group == nil {
		return invalidConfig("the group-check config is missing")
	}
	if _, err := groupCheckColumns(target, group.GetColumns()); err != nil {
		return err
	}
	if _, _, _, _, err := groupCheckBounds(group); err != nil {
		return err
	}
	return validateCountThresholds(config, group.FailThreshold, group.WarnThreshold)
}

// validateAggregateConfig checks an aggregate rule: the column exists, the
// function is one this rule type offers and this engine can run, PERCENTILE
// carries a 0–100 percentile, the function's column type fits, and the interval
// bounds nest properly.
func validateAggregateConfig(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	requireBound := thresholdsRequired(config)
	aggregate := config.GetAggregate()
	if aggregate == nil {
		return invalidConfig("the aggregate config is missing")
	}
	column, err := requireColumn(target, aggregate.GetColumn())
	if err != nil {
		return err
	}
	function := aggregate.GetFunction()
	if function == storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT {
		// A single aggregate COUNT observes the filtered row count, which row_count
		// already bounds; keeping it here would add a second config for one
		// observation. cross_table still offers COUNT for reconciliations.
		return invalidConfig("%s", aggregateCountUnsupported)
	}
	if ok, reason := aggregateFunctionSupported(target.Engine, function); !ok {
		return invalidConfig("%s", reason)
	}
	if function == storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_PERCENTILE {
		if aggregate.Percentile == nil {
			return invalidConfig("an aggregate PERCENTILE needs a percentile")
		}
		percentile := *aggregate.Percentile
		if math.IsNaN(percentile) || math.IsInf(percentile, 0) || percentile < 0 || percentile > 100 {
			return invalidConfig("percentile %v is outside the accepted 0–100 range", percentile)
		}
		if err := percentileEndpointSupported(target.Engine, percentile); err != nil {
			return err
		}
	} else if aggregate.Percentile != nil {
		return invalidConfig("percentile is only used by the PERCENTILE function")
	}
	if err := validateAggregateColumnKind(column, function); err != nil {
		return err
	}
	return validateAggregateBounds(aggregate, requireBound)
}

// validateAggregateColumnKind enforces an aggregate function's column-type
// constraint: arithmetic and ordering aggregates need numbers (the observation is
// read as a number, and a temporal MIN/MAX would be a timestamp), COUNT (used by
// cross-table reconciliations) accepts anything, and a money/smallmoney column
// only supports SUM/MIN/MAX. The money restriction is conservative and deliberately
// engine-agnostic; see isMoneyType.
func validateAggregateColumnKind(column ColumnInfo, function storepb.QualityAggregateFunction) error {
	switch function {
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT:
		return nil
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_AVG,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_STDDEV,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_PERCENTILE:
		if column.Kind != ColumnKindNumeric {
			return invalidConfig("%s needs a numeric column; %q is %s", aggregateFunctionName(function), column.Name, column.Type)
		}
		if isMoneyType(column.Type) && function != storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM {
			// PostgreSQL defines SUM/MIN/MAX for money, but not AVG/STDDEV/
			// PERCENTILE_CONT.
			return invalidConfig("%s is not defined for money columns; use SUM, MIN or MAX", aggregateFunctionName(function))
		}
		return nil
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MIN,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MAX:
		// The observation is read as a number (executor.aggregateFloat); a temporal
		// MIN/MAX returns a timestamp and fails every run with BAD_DATA.
		if column.Kind != ColumnKindNumeric {
			return invalidConfig("%s needs a numeric column; %q is %s", aggregateFunctionName(function), column.Name, column.Type)
		}
		if isMoneyType(column.Type) {
			// money renders as a decorated string, which aggregateFloat parses; the
			// ordering aggregates exist for it.
			return nil
		}
		return nil
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_UNSPECIFIED:
		return invalidConfig("an aggregate function is required")
	default:
		return invalidConfig("unknown aggregate function %d", function)
	}
}

// isMoneyType reports whether the engine spelling is a money/smallmoney column
// type. PostgreSQL money defines only SUM/MIN/MAX aggregates, and this validation
// stays conservative on every engine: MSSQL smallmoney is refused the same way
// rather than risking an observation the reader cannot interpret.
func isMoneyType(columnType string) bool {
	switch columnTypeBaseName(columnType) {
	case "money", "smallmoney":
		return true
	}
	return false
}

// aggregateFunctionName renders the enum name without its proto prefix.
func aggregateFunctionName(function storepb.QualityAggregateFunction) string {
	return strings.TrimPrefix(function.String(), "QUALITY_AGGREGATE_FUNCTION_")
}

// validateAggregateBounds checks the fail interval and the warn interval nested
// inside it: at least one fail bound, finite values, min ≤ max, and each warn
// bound inside the fail interval so a warning can actually fire before a failure.
func validateAggregateBounds(aggregate *storepb.AggregateConfig, requireBound bool) error {
	if aggregate == nil {
		return invalidConfig("the aggregate config is missing")
	}
	if requireBound && aggregate.Min == nil && aggregate.Max == nil {
		return invalidConfig("an aggregate rule needs min or max")
	}
	for _, bound := range []struct {
		name  string
		value *float64
	}{
		{name: "min", value: aggregate.Min},
		{name: "max", value: aggregate.Max},
		{name: "warn_min", value: aggregate.WarnMin},
		{name: "warn_max", value: aggregate.WarnMax},
	} {
		if bound.value == nil {
			continue
		}
		if math.IsNaN(*bound.value) || math.IsInf(*bound.value, 0) {
			return invalidConfig("%s must be a finite number", bound.name)
		}
	}
	if aggregate.Min != nil && aggregate.Max != nil && *aggregate.Min > *aggregate.Max {
		return invalidConfig("min %v exceeds max %v", *aggregate.Min, *aggregate.Max)
	}
	if aggregate.WarnMin != nil {
		if aggregate.Min != nil && *aggregate.WarnMin < *aggregate.Min {
			return invalidConfig("warn_min %v is below min %v", *aggregate.WarnMin, *aggregate.Min)
		}
		if aggregate.Max != nil && *aggregate.WarnMin > *aggregate.Max {
			return invalidConfig("warn_min %v is above max %v", *aggregate.WarnMin, *aggregate.Max)
		}
	}
	if aggregate.WarnMax != nil {
		if aggregate.Max != nil && *aggregate.WarnMax > *aggregate.Max {
			return invalidConfig("warn_max %v is above max %v", *aggregate.WarnMax, *aggregate.Max)
		}
		if aggregate.Min != nil && *aggregate.WarnMax < *aggregate.Min {
			return invalidConfig("warn_max %v is below min %v", *aggregate.WarnMax, *aggregate.Min)
		}
	}
	if aggregate.WarnMin != nil && aggregate.WarnMax != nil && *aggregate.WarnMin > *aggregate.WarnMax {
		return invalidConfig("warn_min %v exceeds warn_max %v", *aggregate.WarnMin, *aggregate.WarnMax)
	}
	return nil
}

// validateCrossTableConfig checks a reconciliation's target-free half: a reference
// relation is named, both functions come from the allowed set, the column rules for
// COUNT and non-COUNT sides hold, the reference-side filter parses, and the
// tolerance is a non-negative finite number. The reference's own metadata, the
// right column's type and the filter's columns are resolved by ValidateRule, which
// is the only place that can look them up in the registry.
func validateCrossTableConfig(target ResolvedTarget, config *storepb.QualityRuleConfig) error {
	cross := config.GetCrossTable()
	if cross == nil {
		return invalidConfig("the cross-table config is missing")
	}
	reference := cross.GetReference()
	if reference == nil || strings.TrimSpace(reference.GetMetaGuid()) == "" {
		return invalidConfig("a cross-table rule needs a reference table")
	}
	if err := validateReferenceMetaType(reference.GetMetaType()); err != nil {
		return err
	}
	if _, err := ParseFilter(cross.GetRightFilter()); err != nil {
		return err
	}
	leftFunction := cross.GetLeftFunction()
	if ok, reason := crossTableFunctionSupported(leftFunction); !ok {
		return invalidConfig("left function: %s", reason)
	}
	rightFunction := cross.GetRightFunction()
	if ok, reason := crossTableFunctionSupported(rightFunction); !ok {
		return invalidConfig("right function: %s", reason)
	}

	leftColumn := strings.TrimSpace(cross.GetLeftColumn())
	if leftFunction == storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT {
		if leftColumn != "" {
			return invalidConfig("a cross-table COUNT check takes no left_column")
		}
	} else {
		column, err := requireColumn(target, leftColumn)
		if err != nil {
			return err
		}
		if err := validateAggregateColumnKind(column, leftFunction); err != nil {
			return err
		}
		// The evaluator subtracts the two observations as numbers, so a temporal
		// MIN/MAX would be a timestamp, not a difference. Both non-COUNT sides must
		// be numeric; the right side is checked once it is resolved (ValidateRule).
		if column.Kind != ColumnKindNumeric {
			return invalidConfig("a cross-table %s needs a numeric column; %q is %s", aggregateFunctionName(leftFunction), column.Name, column.Type)
		}
	}

	rightColumn := strings.TrimSpace(cross.GetRightColumn())
	if rightFunction == storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT {
		if rightColumn != "" {
			return invalidConfig("a cross-table COUNT check takes no right_column")
		}
	} else if rightColumn == "" {
		return invalidConfig("a cross-table %s check needs a right_column", aggregateFunctionName(rightFunction))
	}

	if cross.Tolerance != nil {
		tolerance := *cross.Tolerance
		if math.IsNaN(tolerance) || math.IsInf(tolerance, 0) || tolerance < 0 {
			return invalidConfig("tolerance %v must be a non-negative finite number", tolerance)
		}
	}
	return validateCountThresholds(config, cross.FailThreshold, cross.WarnThreshold)
}

// validateCheckTimeout checks a per-check query timeout on the save/preview path.
// Zero means the server default; anything else must stay inside the documented
// range. The runner deliberately does not apply this to stored rows: an
// out-of-range value written out of band is clamped by CheckTimeout instead of
// failing the check.
func validateCheckTimeout(seconds int32) error {
	if seconds == 0 {
		return nil
	}
	if seconds < 0 || time.Duration(seconds)*time.Second > MaxCheckTimeout {
		return invalidConfig("timeout_seconds must be between 1 and %d, or 0 for the default %s",
			int(MaxCheckTimeout.Seconds()), DefaultCheckTimeout)
	}
	return nil
}

// CheckTimeout resolves a rule's query timeout. Zero (or an out-of-range value a
// row written elsewhere left behind) reads as the default, and the ceiling is
// clamped rather than refused here: the runner must never widen a budget because
// a stored row is malformed.
func CheckTimeout(config *storepb.QualityRuleConfig) time.Duration {
	seconds := config.GetTimeoutSeconds()
	if seconds <= 0 {
		return DefaultCheckTimeout
	}
	timeout := time.Duration(seconds) * time.Second
	if timeout > MaxCheckTimeout {
		return MaxCheckTimeout
	}
	return timeout
}
