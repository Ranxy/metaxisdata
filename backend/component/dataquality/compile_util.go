package dataquality

import (
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// Compiler-side constants. They mirror the limits the config proto documents and
// are enforced here because a compiler is the last place a bad value can still be
// rejected before it reaches SQL.
const (
	// compileMaxAcceptedValues bounds one accepted_values list.
	compileMaxAcceptedValues = 200
	// compileMaxUniqueColumns is the hard save-time cap on one unique_combination
	// column list (all_columns uses the target's own column count instead). It is
	// enforced here and in validation; the API and the editor surface the
	// validation error rather than documenting a limit of their own.
	compileMaxUniqueColumns = 10
	// compileMaxCustomSQLLength bounds a custom SQL definition (8 KiB), matching
	// the design's storage limit.
	compileMaxCustomSQLLength = 8 * 1024
	// maxGroupCheckColumns bounds a group-check rule's grouping list.
	maxGroupCheckColumns = 5
	// maxNullValues bounds the custom missing values a null_percent rule may name.
	maxNullValues = 20
)

// compileTable renders the target relation for the dialect. The foundation
// dialects report a target that cannot be qualified as a plain error, so the
// compiler re-codes it as a validation error.
func compileTable(dialect Dialect, target ResolvedTarget) (string, error) {
	table, err := dialect.QuoteTable(target)
	if err != nil {
		return "", invalidConfig("cannot render the rule's target table: %v", err)
	}
	return table, nil
}

// compileAppendWhere adds one condition to a WHERE clause produced by whereClause.
// The clause already carries the WHERE keyword when it is non-empty.
func compileAppendWhere(where, condition string) string {
	if where == "" {
		return " WHERE " + condition
	}
	return where + " AND " + condition
}

// compileArgs collects the bound arguments of one statement. The filter compiles
// on its own and numbers its placeholders from 1, but several rules bind config
// values in the SELECT list, before the WHERE clause appears in the SQL text.
// That gives two different orders to reconcile: numbered dialects ($n, @pN) bind
// by number, while positional dialects (?) bind in the order the ?s appear in the
// text. The filter arguments therefore stay first for numbered dialects and move
// last for positional ones; add hands out each config argument's placeholder.
type compileArgs struct {
	dialect    Dialect
	filterArgs []any
	configArgs []any
}

// newCompileArgs starts a statement's argument list from the filter's arguments.
func newCompileArgs(dialect Dialect, filterArgs []any) *compileArgs {
	return &compileArgs{dialect: dialect, filterArgs: filterArgs}
}

// add appends one config argument and returns the text that binds it: the dialect's
// placeholder for a bound value, or the value itself on a dialect that writes its
// literals into the statement.
func (a *compileArgs) add(value any) string {
	text, literal := a.dialect.Bind(len(a.filterArgs)+len(a.configArgs)+1, value)
	if literal {
		return text
	}
	a.configArgs = append(a.configArgs, value)
	return text
}

// values returns the argument slice in the order the driver expects.
func (a *compileArgs) values() []any {
	if len(a.filterArgs) == 0 && len(a.configArgs) == 0 {
		return nil
	}
	values := make([]any, 0, len(a.filterArgs)+len(a.configArgs))
	if a.dialect.BindsByPosition() {
		values = append(values, a.configArgs...)
		return append(values, a.filterArgs...)
	}
	values = append(values, a.filterArgs...)
	return append(values, a.configArgs...)
}

// groupCheckColumns resolves and de-duplicates a group-check rule's grouping
// columns. Validation, the aggregate compiler and the sample compiler share it, so
// all three reject the same config with the same message.
func groupCheckColumns(target ResolvedTarget, names []string) ([]string, error) {
	return groupingColumns(target, names, "group-check", maxGroupCheckColumns)
}

// segmentCheckColumns resolves the grouping columns of a segment check, with the
// same rules and messages as a grouped row-count rule.
func segmentCheckColumns(target ResolvedTarget, names []string) ([]string, error) {
	return groupingColumns(target, names, "segment-check", maxSegmentColumns)
}

// groupingColumns resolves and de-duplicates one rule's grouping columns,
// preserving the configured order.
func groupingColumns(target ResolvedTarget, names []string, ruleLabel string, maxColumns int) ([]string, error) {
	if len(names) == 0 {
		return nil, invalidConfig("a %s rule needs at least one column", ruleLabel)
	}
	if len(names) > maxColumns {
		return nil, invalidConfig("a %s rule allows at most %d group columns, got %d", ruleLabel, maxColumns, len(names))
	}
	columns := make([]string, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		column, err := requireGroupingColumn(target, strings.TrimSpace(name))
		if err != nil {
			return nil, err
		}
		if _, ok := seen[column.Name]; ok {
			return nil, invalidConfig("group column %q is named more than once", column.Name)
		}
		seen[column.Name] = struct{}{}
		columns = append(columns, column.Name)
	}
	return columns, nil
}

// groupCheckBounds validates the per-group row bounds shared by validation, the
// aggregate compiler and the sample compiler: at least one bound, neither
// negative, and the lower bound not above the upper one.
func groupCheckBounds(config *storepb.GroupCheckConfig) (minValue, maxValue int64, hasMin, hasMax bool, err error) {
	if config.MinRowsPerGroup == nil && config.MaxRowsPerGroup == nil {
		return 0, 0, false, false, invalidConfig("a group-check rule needs min_rows_per_group or max_rows_per_group")
	}
	if config.MinRowsPerGroup != nil {
		if *config.MinRowsPerGroup < 0 {
			return 0, 0, false, false, invalidConfig("min_rows_per_group must not be negative")
		}
		minValue, hasMin = *config.MinRowsPerGroup, true
	}
	if config.MaxRowsPerGroup != nil {
		if *config.MaxRowsPerGroup < 0 {
			return 0, 0, false, false, invalidConfig("max_rows_per_group must not be negative")
		}
		maxValue, hasMax = *config.MaxRowsPerGroup, true
	}
	if hasMin && hasMax && minValue > maxValue {
		return 0, 0, false, false, invalidConfig("min_rows_per_group %d exceeds max_rows_per_group %d", minValue, maxValue)
	}
	return minValue, maxValue, hasMin, hasMax, nil
}

// compileCountSelect renders the two-column shape shared by the column-level
// count rules: the filtered row total and the rows the failure condition selects.
// The evaluator reads both columns by name, so they are a contract.
func compileCountSelect(relation, where, failureCondition string, args []any) CompiledQuery {
	return CompiledQuery{
		SQL: "SELECT COUNT(*) AS total_rows, SUM(CASE WHEN " + failureCondition +
			" THEN 1 ELSE 0 END) AS failed_rows FROM " + relation + where,
		Args:    args,
		Kind:    QueryAggregate,
		Columns: []string{"total_rows", "failed_rows"},
	}
}

// compileValueArg converts one wire value to a typed argument using the column's
// kind. The engine casts temporal strings itself; reformatting a date here could
// change the comparison. A value the column cannot represent is a save-time
// validation error, never a runtime surprise.
func compileValueArg(column ColumnInfo, value string) (any, error) {
	if err := enumValueError(column, value); err != nil {
		return nil, err
	}
	switch column.Kind {
	case ColumnKindNumeric:
		return parseNumericArg(column, value, "value")
	case ColumnKindTemporal, ColumnKindString:
		return value, nil
	case ColumnKindBoolean:
		parsed, err := strconv.ParseBool(strings.TrimSpace(value))
		if err != nil {
			return nil, invalidConfig("value %q is not a boolean for column %q", value, column.Name)
		}
		return parsed, nil
	case ColumnKindUnknown:
		return nil, invalidConfig("column %q has a type this build cannot compare values against", column.Name)
	}
	return nil, invalidConfig("column %q has an unclassified type", column.Name)
}

// parseNumericArg converts one numeric literal to the argument the drivers bind:
// an int64 when the literal is an integer that fits, otherwise a float64. A
// literal the float cannot represent with the same decimal value is refused at
// save time instead of being silently rounded; NaN and Infinity are not values a
// database column can hold and some engines inline them as invalid SQL.
// field names the user-facing input ("value" or "filter value").
func parseNumericArg(column ColumnInfo, value, field string) (any, error) {
	trimmed := strings.TrimSpace(value)
	if integer, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		return integer, nil
	}
	number, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return nil, common.Errorf(common.Invalid, "%s %q is not a number for column %q", field, value, column.Name)
	}
	if math.IsNaN(number) || math.IsInf(number, 0) {
		return nil, common.Errorf(common.Invalid, "%s %q is not a finite number for column %q", field, value, column.Name)
	}
	if !floatLiteralFits(number, trimmed) {
		return nil, common.Errorf(common.Invalid,
			"%s %q needs more precision than a 64-bit float can bind to column %q; use a value the float represents exactly",
			field, value, column.Name)
	}
	return number, nil
}

// floatLiteralFits reports whether binding number reproduces literal's decimal
// value. The check accepts both an exactly representable value (2^63) and a
// decimal whose shortest round trip is the same literal (0.1), while rejecting
// values such as 9007199254740993 that would silently become 9007199254740992.
func floatLiteralFits(number float64, literal string) bool {
	written, ok := new(big.Rat).SetString(literal)
	if !ok {
		return false
	}
	if exact := new(big.Rat).SetFloat64(number); exact != nil && exact.Cmp(written) == 0 {
		return true
	}
	shortest, ok := new(big.Rat).SetString(strconv.FormatFloat(number, 'g', -1, 64))
	return ok && shortest.Cmp(written) == 0
}

// compareNumericArgs compares two converted numeric arguments exactly. Converting
// int64 values to float64 first would make adjacent wide integers (9007199254740993
// and 9007199254740992) collapse onto one value and hide an inverted range.
func compareNumericArgs(left, right any) (int, bool) {
	leftRat, ok := numericArgRat(left)
	if !ok {
		return 0, false
	}
	rightRat, ok := numericArgRat(right)
	if !ok {
		return 0, false
	}
	return leftRat.Cmp(rightRat), true
}

// numericArgRat returns the exact value of one converted numeric argument.
func numericArgRat(value any) (*big.Rat, bool) {
	switch typed := value.(type) {
	case int64:
		return new(big.Rat).SetInt64(typed), true
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return nil, false
		}
		rat := new(big.Rat).SetFloat64(typed)
		return rat, rat != nil
	default:
		return nil, false
	}
}

// compileRegexColumn resolves a column and requires regular-expression support on
// its type, mirroring validateRegexColumn.
func compileRegexColumn(input CompileInput, name string) (ColumnInfo, error) {
	return requireRegexColumn(input.Target, name)
}

// compileLengthColumn resolves a column and requires a character-length function
// on its type, mirroring validateLengthColumn.
func compileLengthColumn(input CompileInput, name string) (ColumnInfo, error) {
	return requireLengthColumn(input.Target, name)
}

// compileTemporalColumn resolves a column and requires it to be a date/time.
func compileTemporalColumn(input CompileInput, name string) (ColumnInfo, error) {
	column, err := requireColumn(input.Target, name)
	if err != nil {
		return ColumnInfo{}, err
	}
	if column.Kind != ColumnKindTemporal {
		return ColumnInfo{}, invalidConfig("column %q is %s; this rule needs a temporal column", column.Name, column.Type)
	}
	return column, nil
}

// compileComparableColumn resolves a column whose values support ordering, for
// range and cross-column rules. Text columns are excluded: a range over text is
// a collation question, not a data quality check.
func compileComparableColumn(input CompileInput, name string) (ColumnInfo, error) {
	column, err := requireColumn(input.Target, name)
	if err != nil {
		return ColumnInfo{}, err
	}
	if column.Kind != ColumnKindNumeric && column.Kind != ColumnKindTemporal {
		return ColumnInfo{}, invalidConfig("column %q is %s; this rule needs a numeric or temporal column", column.Name, column.Type)
	}
	return column, nil
}

// compileComparisonOperator maps the cross-column operator enum to SQL.
func compileComparisonOperator(op storepb.QualityComparisonOperator) (string, error) {
	switch op {
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_EQ:
		return "=", nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_NE:
		return "<>", nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_LT:
		return "<", nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_LTE:
		return "<=", nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_GT:
		return ">", nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_GTE:
		return ">=", nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_UNSPECIFIED:
		return "", invalidConfig("a cross-column rule needs a comparison operator")
	default:
		return "", invalidConfig("unknown comparison operator %s", op)
	}
}

// compileCrossColumnFailure renders the predicate that selects rows violating the
// comparison. Without a tolerance that is the negation of the comparison; with
// one the tolerance is applied on the failing side of the comparison so floating
// point noise does not register as a violation.
func compileCrossColumnFailure(left, right string, op storepb.QualityComparisonOperator, tolerance *float64, placeholder string) (string, error) {
	if tolerance == nil {
		operator, err := compileComparisonOperator(op)
		if err != nil {
			return "", err
		}
		return "NOT (" + left + " " + operator + " " + right + ")", nil
	}
	switch op {
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_EQ:
		return "ABS(" + left + " - " + right + ") > " + placeholder, nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_NE:
		return "ABS(" + left + " - " + right + ") <= " + placeholder, nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_LT:
		return left + " >= " + right + " - " + placeholder, nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_LTE:
		return left + " > " + right + " + " + placeholder, nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_GT:
		return left + " <= " + right + " + " + placeholder, nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_GTE:
		return left + " < " + right + " - " + placeholder, nil
	case storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_UNSPECIFIED:
		return "", invalidConfig("a cross-column rule needs a comparison operator")
	default:
		return "", invalidConfig("unknown comparison operator %s", op)
	}
}

// compileRegexNotMatchPredicate renders the comparison that keeps a row whose value
// does not match the pattern.
//
// It takes the column and the placeholder rather than returning an operator
// because ClickHouse spells the test as a function call — "NOT match(col, ?)" —
// which cannot be written infix. An engine with no regular-expression operator at
// all is rejected here even though the support table already refuses regex rules
// for it: the compiler must not silently emit a wrong query if it is called
// directly.
func compileRegexNotMatchPredicate(dialect Dialect, column, placeholder string) (string, error) {
	if !dialect.SupportsRegex() {
		return "", invalidConfig("%s has no regular-expression operator; use custom SQL", dialect.Name())
	}
	switch dialect.(type) {
	case postgresDialect:
		return column + " !~ " + placeholder, nil
	case mysqlDialect:
		return column + " NOT REGEXP " + placeholder, nil
	case clickhouseDialect:
		return "NOT match(" + column + ", " + placeholder + ")", nil
	case hiveDialect:
		return column + " NOT RLIKE " + placeholder, nil
	default:
		return "", invalidConfig("%s has no regular-expression operator; use custom SQL", dialect.Name())
	}
}

// compileFreshnessLagExpr renders how stale the newest timestamp is, in seconds.
// The comparison happens inside the target database so a clock difference between
// the server and the engine cannot skew the verdict; a NULL timestamp stays NULL.
// columnType selects the matching "now" on SQL Server: datetime, datetime2, date
// and smalldatetime hold server-local wall time, so SYSUTCDATETIME would add or
// subtract the server's UTC offset; datetimeoffset is absolute and compares in UTC.
func compileFreshnessLagExpr(dialect Dialect, columnType, maxTimestamp string) (string, error) {
	switch dialect.(type) {
	case postgresDialect:
		return "EXTRACT(EPOCH FROM (CURRENT_TIMESTAMP - " + maxTimestamp + "))", nil
	case mysqlDialect:
		return "TIMESTAMPDIFF(SECOND, " + maxTimestamp + ", NOW())", nil
	case mssqlDialect:
		now := "GETDATE()"
		if columnTypeBaseName(columnType) == "datetimeoffset" {
			now = "SYSUTCDATETIME()"
		}
		return "DATEDIFF(SECOND, " + maxTimestamp + ", " + now + ")", nil
	case clickhouseDialect:
		// dateDiff keeps the comparison inside the target database, so a clock
		// difference between the server and the engine cannot skew the verdict.
		return "dateDiff('second', " + maxTimestamp + ", now())", nil
	case hiveDialect:
		// unix_timestamp() reads the current time and unix_timestamp(timestamp) reads a
		// stored one, both as epoch seconds in the session's zone, so the difference is
		// the lag the rule measures.
		return "unix_timestamp() - unix_timestamp(CAST(" + maxTimestamp + " AS TIMESTAMP))", nil
	default:
		return "", invalidConfig("%s has no freshness expression", dialect.Name())
	}
}

// compileEmptySafeAggregate renders one aggregate call whose zero-row answer is
// SQL NULL. MySQL, PostgreSQL, SQL Server and Hive already answer NULL there;
// ClickHouse answers with the column type's default for a non-Nullable column
// (SUM 0, AVG and STDDEV NaN, MIN/MAX zero or empty text, a DateTime's epoch),
// which would read as a real observation instead of following on_empty. Its
// *OrNull combinators restore the shared empty-set contract; clickhouseName is
// their camelCase spelling.
func compileEmptySafeAggregate(dialect Dialect, name, clickhouseName, expression string) string {
	if _, ok := dialect.(clickhouseDialect); ok {
		return clickhouseName + "(" + expression + ")"
	}
	return name + "(" + expression + ")"
}

// referentialIntegrityMissingPredicate renders the condition that selects a child
// row with no parent. The shared form reads the LEFT JOIN's parent side, which is
// SQL NULL when the join finds nothing. ClickHouse's join_use_nulls defaults to 0,
// so an unmatched non-Nullable parent key arrives as its type default instead of
// NULL and the orphan is never counted; the ClickHouse form asks the parent table
// with NOT EXISTS instead.
func referentialIntegrityMissingPredicate(dialect Dialect, child, parent, parentTable string, allowNull bool) string {
	if _, ok := dialect.(clickhouseDialect); ok {
		exists := "EXISTS (SELECT 1 FROM " + parentTable + " p WHERE " + parent + " = " + child + ")"
		if allowNull {
			return child + " IS NOT NULL AND NOT " + exists
		}
		return child + " IS NULL OR NOT " + exists
	}
	if allowNull {
		return child + " IS NOT NULL AND " + parent + " IS NULL"
	}
	return child + " IS NULL OR " + parent + " IS NULL"
}

// referentialChildRelation renders the filtered child relation a referential rule
// reads. ClickHouse's SELECT * omits MATERIALIZED and ALIAS columns, so the child
// relation names every registry column explicitly; the other engines keep SELECT *.
func referentialChildRelation(dialect Dialect, table, where string, columns []string) string {
	return "(SELECT " + selectColumns(dialect, columns) + " FROM " + table + where + ") c"
}

// compileRelatedTable renders a second table that must live in the target's own
// database (MySQL family) or schema (PostgreSQL/MSSQL). role names the table in
// error messages ("parent table"); ruleName names the rule kind.
func compileRelatedTable(dialect Dialect, target ResolvedTarget, spec, role, ruleName string) (string, error) {
	schema, table, err := relatedTableName(target, spec, role, ruleName)
	if err != nil {
		return "", err
	}
	related := ResolvedTarget{
		Target:   target.Target,
		Database: target.Database,
		Schema:   schema,
		Table:    table,
	}
	return compileTable(dialect, related)
}

// compileParentTable renders the parent side of a referential-integrity rule.
func compileParentTable(dialect Dialect, target ResolvedTarget, spec string) (string, error) {
	return compileRelatedTable(dialect, target, spec, "parent table", "referential-integrity")
}

// aggregateExpression renders one aggregate over a quoted column. The percentile
// placeholder binds the 0–1 fraction a PERCENTILE needs; it is empty for every
// other function. The engine spellings differ for standard deviation
// (PostgreSQL/MySQL STDDEV, SQL Server STDEV), for the percentile-cont form
// (T-SQL requires OVER ()) and for ClickHouse's *OrNull combinators, which keep an
// empty set NULL instead of returning a type default.
//
// Hive has no interpolating percentile for a column that is not an integer, so its
// percentile is the server's approximate aggregate: percentile_approx resolves the
// value from a histogram of the server's default bucket count instead of interpolating
// between two observed values. ClickHouse's quantile is a parametric aggregate that
// draws a reservoir sample; quantileOrNull keeps its empty answer NULL.
func aggregateExpression(dialect Dialect, function storepb.QualityAggregateFunction, quotedColumn, percentilePlaceholder string) (string, error) {
	switch function {
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT:
		return "COUNT(*)", nil
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM:
		return compileEmptySafeAggregate(dialect, "SUM", "sumOrNull", quotedColumn), nil
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_AVG:
		return compileEmptySafeAggregate(dialect, "AVG", "avgOrNull", quotedColumn), nil
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MIN:
		return compileEmptySafeAggregate(dialect, "MIN", "minOrNull", quotedColumn), nil
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MAX:
		return compileEmptySafeAggregate(dialect, "MAX", "maxOrNull", quotedColumn), nil
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_STDDEV:
		switch dialect.(type) {
		case mssqlDialect:
			return "STDEV(" + quotedColumn + ")", nil
		case mysqlDialect, postgresDialect, hiveDialect:
			return "STDDEV(" + quotedColumn + ")", nil
		case clickhouseDialect:
			// ClickHouse spells the sample standard deviation out; its bare
			// "stddev" is an alias for this one. The *OrNull combinator keeps an
			// empty set NULL rather than NaN.
			return "stddevSampOrNull(" + quotedColumn + ")", nil
		default:
			return "", invalidConfig("%s has no standard-deviation aggregate", dialect.Name())
		}
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_PERCENTILE:
		if percentilePlaceholder == "" {
			return "", invalidConfig("an aggregate PERCENTILE needs a percentile")
		}
		switch dialect.(type) {
		case postgresDialect:
			return "PERCENTILE_CONT(" + percentilePlaceholder + ") WITHIN GROUP (ORDER BY " + quotedColumn + ")", nil
		case mssqlDialect:
			return "PERCENTILE_CONT(" + percentilePlaceholder + ") WITHIN GROUP (ORDER BY " + quotedColumn + ") OVER ()", nil
		case hiveDialect:
			return "percentile_approx(" + quotedColumn + ", " + percentilePlaceholder + ")", nil
		case clickhouseDialect:
			// quantile is a parametric aggregate: the level is its parameter and the
			// column is the argument. quantileOrNull restores the empty-set NULL that a
			// non-Nullable column would otherwise report as NaN.
			return "quantileOrNull(" + percentilePlaceholder + ")(" + quotedColumn + ")", nil
		default:
			return "", invalidConfig("%s has no percentile aggregate", dialect.Name())
		}
	case storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_UNSPECIFIED:
		return "", invalidConfig("an aggregate function is required")
	default:
		return "", invalidConfig("unknown aggregate function %d", function)
	}
}

// nullPercentValues converts a null_percent rule's custom missing values with the
// column's type, in configured order. The empty list is the plain SQL-NULL rule.
func nullPercentValues(column ColumnInfo, values []string) ([]any, error) {
	if len(values) == 0 {
		return nil, nil
	}
	if len(values) > maxNullValues {
		return nil, invalidConfig("null_values allows at most %d values, got %d", maxNullValues, len(values))
	}
	converted := make([]any, 0, len(values))
	for _, value := range values {
		argument, err := compileValueArg(column, value)
		if err != nil {
			return nil, err
		}
		converted = append(converted, argument)
	}
	return converted, nil
}

// compileValidateCountThresholds checks the shared fail/warn pair of a count-type
// rule. A negative threshold, a percentage above 100, or a warn level above the
// fail level would make the verdict meaningless.
func compileValidateCountThresholds(config *storepb.QualityRuleConfig, fail, warn *float64) error {
	percent := thresholdMetric(config) == storepb.QualityThresholdMetric_QUALITY_THRESHOLD_METRIC_PERCENT
	failValue := 0.0
	if fail != nil {
		failValue = *fail
	}
	if failValue < 0 {
		return invalidConfig("failure threshold must not be negative")
	}
	if percent && failValue > 100 {
		return invalidConfig("failure threshold %v is above 100 percent", failValue)
	}
	if warn != nil {
		if *warn < 0 {
			return invalidConfig("warning threshold must not be negative")
		}
		if percent && *warn > 100 {
			return invalidConfig("warning threshold %v is above 100 percent", *warn)
		}
		if *warn > failValue {
			return invalidConfig("warning threshold %v exceeds failure threshold %v", *warn, failValue)
		}
	}
	return nil
}

// compileValidateRowCount checks the row_count bounds: at least one bound, exact
// is exclusive with min/max, and the warn bounds sit inside the fail bounds.
func compileValidateRowCount(config *storepb.RowCountConfig) error {
	if config.MinRows == nil && config.MaxRows == nil && config.ExactRows == nil {
		return invalidConfig("a row-count rule needs at least one of min_rows, max_rows or exact_rows")
	}
	if config.ExactRows != nil && (config.MinRows != nil || config.MaxRows != nil) {
		return invalidConfig("exact_rows cannot be combined with min_rows or max_rows")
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

// compileValidateRowCountChange checks the change bounds: at least one bound, each
// within 0–1000 percent, and warn inside fail.
func compileValidateRowCountChange(config *storepb.RowCountChangeConfig) error {
	if config.MaxIncreasePct == nil && config.MaxDecreasePct == nil &&
		config.WarnIncreasePct == nil && config.WarnDecreasePct == nil {
		return invalidConfig("a row-count-change rule needs at least one change bound")
	}
	validate := func(name string, value *float64) error {
		if value == nil {
			return nil
		}
		if *value < 0 || *value > 1000 {
			return invalidConfig("%s %v is outside the accepted 0–1000 percent range", name, *value)
		}
		return nil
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
		if err := validate(bound.name, bound.value); err != nil {
			return err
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

// compileValidateNullPercent checks that exactly one threshold form is set (count
// or percentage) and that the warn level is inside the fail level.
func compileValidateNullPercent(config *storepb.NullPercentConfig) error {
	countForm := config.MaxNullCount != nil || config.WarnNullCount != nil
	percentForm := config.MaxNullPct != nil || config.WarnNullPct != nil
	switch {
	case countForm && percentForm:
		return invalidConfig("null_percent uses max_null_count or max_null_pct, not both")
	case !countForm && !percentForm:
		return invalidConfig("null_percent needs max_null_count or max_null_pct")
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
	if config.MaxNullPct == nil {
		return invalidConfig("warn_null_pct needs max_null_pct")
	}
	if *config.MaxNullPct < 0 || *config.MaxNullPct > 100 {
		return invalidConfig("max_null_pct %v is outside the accepted 0–100 range", *config.MaxNullPct)
	}
	if config.WarnNullPct != nil {
		if *config.WarnNullPct < 0 || *config.WarnNullPct > 100 {
			return invalidConfig("warn_null_pct %v is outside the accepted 0–100 range", *config.WarnNullPct)
		}
		if *config.WarnNullPct > *config.MaxNullPct {
			return invalidConfig("warn_null_pct %v exceeds max_null_pct %v", *config.WarnNullPct, *config.MaxNullPct)
		}
	}
	return nil
}
