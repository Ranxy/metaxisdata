package dataquality

import (
	"strconv"
	"strings"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// The compilers turn one validated rule into the single read-only statement that
// observes it. Three rules hold for every compiler here: user values are bound
// through compileArgs (never concatenated into SQL), identifiers go through
// Dialect.QuoteIdentifier, and the result column names are fixed in this file
// because the evaluator scans them by name. Validation that needs the resolved
// target (column existence, column kind) happens before SQL is assembled, so a
// rule that cannot be observed is refused rather than compiled into a bad query.

// compileRowCount observes the table's size. The verdict is decided in Go from the
// same count, so no threshold appears in the SQL.
func compileRowCount(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetRowCount()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the row-count config is missing")
	}
	if err := compileValidateRowCount(config); err != nil {
		return CompiledQuery{}, err
	}
	return compileTotalRows(input)
}

// compileRowCountChange observes the same count as row_count; the change is judged
// in Go against the rule's last successful observation, not in SQL.
func compileRowCountChange(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetRowCountChange()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the row-count-change config is missing")
	}
	if err := compileValidateRowCountChange(config); err != nil {
		return CompiledQuery{}, err
	}
	return compileTotalRows(input)
}

// compileTotalRows renders the one-column aggregate row_count and
// row_count_change share.
func compileTotalRows(input CompileInput) (CompiledQuery, error) {
	table, err := compileTable(input.Dialect, input.Target)
	if err != nil {
		return CompiledQuery{}, err
	}
	where, args, err := whereClause(input)
	if err != nil {
		return CompiledQuery{}, err
	}
	return CompiledQuery{
		SQL:     "SELECT COUNT(*) AS total_rows FROM " + table + where,
		Args:    args,
		Kind:    QueryAggregate,
		Columns: []string{"total_rows"},
	}, nil
}

// compileNullPercent counts a column's NULLs. Count and percentage thresholds are
// exclusive in the config; the SQL is the same for both because the evaluator
// divides by total_rows for the percentage form.
func compileNullPercent(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetNullPercent()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the null-percent config is missing")
	}
	column, err := requireNullTestColumn(input.Target, config.GetColumn())
	if err != nil {
		return CompiledQuery{}, err
	}
	if err := compileValidateNullPercent(config); err != nil {
		return CompiledQuery{}, err
	}
	relation, where, filterArgs, err := scanRelation(input)
	if err != nil {
		return CompiledQuery{}, err
	}

	// The custom missing values appear in the SELECT list, before the filter's
	// WHERE clause, so compileArgs reconciles the argument order per dialect. They
	// compare the column with bound values, which a type without equality cannot.
	if len(config.GetNullValues()) > 0 {
		if _, err := requireComparisonColumn(input.Target, column.Name); err != nil {
			return CompiledQuery{}, err
		}
	}
	values, err := nullPercentValues(column, config.GetNullValues())
	if err != nil {
		return CompiledQuery{}, err
	}
	args := newCompileArgs(input.Dialect, filterArgs)
	qualified := qualify(input.Dialect, column.Name)
	condition := qualified + " IS NULL"
	if len(values) > 0 {
		placeholders := make([]string, 0, len(values))
		for _, value := range values {
			placeholders = append(placeholders, args.add(value))
		}
		condition = qualified + " IS NULL OR " + qualified + " IN (" + strings.Join(placeholders, ", ") + ")"
	}
	return compileCountSelect(relation, where, condition, args.values()), nil
}

// compileUnique counts the rows that duplicate a non-NULL value. The derived table
// collapses each value once (SUM(cnt - 1) is the duplicate row count) and the
// outer COUNT(*) is the number of duplicated groups. NULLs are equal to each other
// in GROUP BY, so they are excluded unless the rule asks to count them.
func compileUnique(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetUnique()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the unique config is missing")
	}
	column, err := requireGroupingColumn(input.Target, config.GetColumn())
	if err != nil {
		return CompiledQuery{}, err
	}
	if !config.GetCountNulls() {
		if _, err := requireNullTestColumn(input.Target, column.Name); err != nil {
			return CompiledQuery{}, err
		}
	}
	if err := compileValidateCountThresholds(input.Config, config.FailThreshold, config.WarnThreshold); err != nil {
		return CompiledQuery{}, err
	}
	columns := []string{column.Name}
	return compileUniqueQuery(input, columns, config.GetCountNulls())
}

// compileUniqueCombination counts duplicate composite keys. all_columns makes the
// check a whole-row duplicate test over every column of the target.
func compileUniqueCombination(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetUniqueCombination()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the unique-combination config is missing")
	}
	names := config.GetColumns()
	if config.GetAllColumns() {
		names = input.Target.ColumnNames()
		if len(names) == 0 {
			return CompiledQuery{}, invalidConfig("the target %s has no columns for an all-columns rule", input.Target.GUID)
		}
	}
	if len(names) == 0 {
		return CompiledQuery{}, invalidConfig("a unique-combination rule needs at least one column")
	}
	if len(names) > compileMaxUniqueColumns {
		return CompiledQuery{}, invalidConfig("a unique-combination rule allows at most %d columns, got %d", compileMaxUniqueColumns, len(names))
	}
	columns := make([]string, 0, len(names))
	for _, name := range names {
		column, err := requireGroupingColumn(input.Target, name)
		if err != nil {
			return CompiledQuery{}, err
		}
		if !config.GetCountNulls() {
			if _, err := requireNullTestColumn(input.Target, column.Name); err != nil {
				return CompiledQuery{}, err
			}
		}
		columns = append(columns, column.Name)
	}
	if err := compileValidateCountThresholds(input.Config, config.FailThreshold, config.WarnThreshold); err != nil {
		return CompiledQuery{}, err
	}
	return compileUniqueQuery(input, columns, config.GetCountNulls())
}

// compileUniqueQuery renders the single-pass duplicate-count query unique and
// unique_combination share. One scan produces everything the verdict needs: the
// duplicate rows, the duplicated groups and the total row count a PERCENT
// threshold divides by. A rule that does not count NULLs still keeps the
// NULL-key rows in that total — they form a group flagged by the derived `keyed`
// column and are simply not counted as duplicates — so the relation is read once
// instead of once for the total and once for the groups.
//
// The single relation reference is not just an optimization: it is what lets a
// sampled rule judge the duplicates and the denominator from the same sampled
// rows. Two references would sample independently, and a positional dialect
// would also bind the filter arguments twice.
func compileUniqueQuery(input CompileInput, columns []string, countNulls bool) (CompiledQuery, error) {
	quoted := make([]string, 0, len(columns))
	for _, column := range columns {
		quoted = append(quoted, qualify(input.Dialect, column))
	}
	relation, where, filterArgs, err := scanRelation(input)
	if err != nil {
		return CompiledQuery{}, err
	}
	selectList := strings.Join(quoted, ", ")
	innerList := selectList + ", COUNT(*) AS cnt"
	failure := "cnt > 1"
	if !countNulls {
		// A duplicate of NULL is not a duplicate in SQL uniqueness, so a group whose
		// key holds a NULL is flagged and only fully-keyed groups count. The flag's
		// alias must not collide with a real column of the target, which would make
		// the outer reference ambiguous (and would also break all_columns). It is
		// quoted like every other identifier the compiler emits: an unquoted one
		// starting with an underscore is not valid HiveQL.
		keyedAlias := qualify(input.Dialect, uniqueKeyedAlias(input.Target))
		keyed := make([]string, 0, len(quoted))
		for _, column := range quoted {
			keyed = append(keyed, column+" IS NOT NULL")
		}
		innerList += ", CASE WHEN " + strings.Join(keyed, " AND ") + " THEN 1 ELSE 0 END AS " + keyedAlias
		failure = "cnt > 1 AND " + keyedAlias + " = 1"
	}
	query := "SELECT COALESCE(SUM(CASE WHEN " + failure + " THEN cnt - 1 ELSE 0 END), 0) AS failed_rows, " +
		"COUNT(CASE WHEN " + failure + " THEN 1 END) AS duplicate_groups, " +
		"COALESCE(SUM(cnt), 0) AS total_rows FROM (" +
		"SELECT " + innerList + " FROM " + relation + where + " GROUP BY " + selectList + ") dq"
	return CompiledQuery{
		SQL:     query,
		Args:    filterArgs,
		Kind:    QueryAggregate,
		Columns: []string{"failed_rows", "duplicate_groups", "total_rows"},
	}, nil
}

// compileAcceptedValues counts rows whose value is outside the accepted set. A
// NULL counts as a violation unless allow_null is set; allowing it is expressed
// by omitting the IS NULL arm, because NOT IN over NULL stays unknown and the
// CASE falls through to zero.
func compileAcceptedValues(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetAcceptedValues()
	source, err := acceptedValuesSourceOf(config)
	if err != nil {
		return CompiledQuery{}, err
	}
	column, err := acceptedValuesColumn(input.Target, config, source)
	if err != nil {
		return CompiledQuery{}, err
	}
	if err := compileValidateCountThresholds(input.Config, config.FailThreshold, config.WarnThreshold); err != nil {
		return CompiledQuery{}, err
	}
	relation, where, filterArgs, err := scanRelation(input)
	if err != nil {
		return CompiledQuery{}, err
	}

	// Hive refuses a subquery inside an aggregate argument, so a set that is itself a
	// query is read through a join instead of a NOT IN subquery.
	if _, hive := input.Dialect.(hiveDialect); hive && source != acceptedValuesList {
		return acceptedValuesJoinForm(input, config, column, relation, where, filterArgs)
	}

	args := newCompileArgs(input.Dialect, filterArgs)
	condition, err := acceptedValuesCondition(input, config, column, args.add)
	if err != nil {
		return CompiledQuery{}, err
	}
	return compileCountSelect(relation, where, condition, args.values()), nil
}

// compileRange counts rows outside the configured interval. inclusive decides
// whether the bounds themselves are allowed, so the failing comparison is <= and
// >= for an open interval and < and > for a closed one.
func compileRange(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetRange()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the range config is missing")
	}
	column, err := compileComparableColumn(input, config.GetColumn())
	if err != nil {
		return CompiledQuery{}, err
	}
	if config.Min == nil && config.Max == nil {
		return CompiledQuery{}, invalidConfig("a range rule needs min or max")
	}
	if err := compileValidateCountThresholds(input.Config, config.FailThreshold, config.WarnThreshold); err != nil {
		return CompiledQuery{}, err
	}
	var minValue, maxValue any
	if config.Min != nil {
		minValue, err = compileValueArg(column, *config.Min)
		if err != nil {
			return CompiledQuery{}, err
		}
	}
	if config.Max != nil {
		maxValue, err = compileValueArg(column, *config.Max)
		if err != nil {
			return CompiledQuery{}, err
		}
	}
	if minValue != nil && maxValue != nil {
		// Only numeric bounds have a defined order in Go; a date bound stays a string
		// and the engine's cast decides the comparison.
		if lower, ok := numericValue(minValue); ok {
			if upper, ok := numericValue(maxValue); ok && lower > upper {
				return CompiledQuery{}, invalidConfig("min %q exceeds max %q", *config.Min, *config.Max)
			}
		}
	}
	relation, where, filterArgs, err := scanRelation(input)
	if err != nil {
		return CompiledQuery{}, err
	}

	args := newCompileArgs(input.Dialect, filterArgs)
	qualified := qualify(input.Dialect, column.Name)
	conditions := make([]string, 0, 2)
	if config.Min != nil {
		operator := "<"
		if !config.GetInclusive() {
			operator = "<="
		}
		conditions = append(conditions, qualified+" "+operator+" "+args.add(minValue))
	}
	if config.Max != nil {
		operator := ">"
		if !config.GetInclusive() {
			operator = ">="
		}
		conditions = append(conditions, qualified+" "+operator+" "+args.add(maxValue))
	}
	return compileCountSelect(relation, where, strings.Join(conditions, " OR "), args.values()), nil
}

// compileRegex counts rows that do not match the pattern. A NULL does not match,
// so it counts as a violation; the evaluator never sees the pattern itself.
func compileRegex(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetRegex()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the regex config is missing")
	}
	column, err := compileRegexColumn(input, config.GetColumn())
	if err != nil {
		return CompiledQuery{}, err
	}
	pattern := strings.TrimSpace(config.GetPattern())
	if pattern == "" {
		return CompiledQuery{}, invalidConfig("a regex rule needs a pattern")
	}
	if err := compileValidateCountThresholds(input.Config, config.FailThreshold, config.WarnThreshold); err != nil {
		return CompiledQuery{}, err
	}
	relation, where, filterArgs, err := scanRelation(input)
	if err != nil {
		return CompiledQuery{}, err
	}

	args := newCompileArgs(input.Dialect, filterArgs)
	placeholder := args.add(pattern)
	qualified := qualify(input.Dialect, column.Name)
	notMatch, err := compileRegexNotMatchPredicate(input.Dialect, qualified, placeholder)
	if err != nil {
		return CompiledQuery{}, err
	}
	condition := qualified + " IS NULL OR " + notMatch
	return compileCountSelect(relation, where, condition, args.values()), nil
}

// compileStringLength counts rows whose text length is outside the configured
// bounds. The length function is the dialect's (CHAR_LENGTH vs LEN), so a
// multibyte character counts once on every engine.
func compileStringLength(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetStringLength()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the string-length config is missing")
	}
	column, err := compileLengthColumn(input, config.GetColumn())
	if err != nil {
		return CompiledQuery{}, err
	}
	if config.MinLen == nil && config.MaxLen == nil {
		return CompiledQuery{}, invalidConfig("a string-length rule needs min_len or max_len")
	}
	if config.MinLen != nil && *config.MinLen < 0 {
		return CompiledQuery{}, invalidConfig("min_len must not be negative")
	}
	if config.MaxLen != nil && *config.MaxLen < 0 {
		return CompiledQuery{}, invalidConfig("max_len must not be negative")
	}
	if config.MinLen != nil && config.MaxLen != nil && *config.MinLen > *config.MaxLen {
		return CompiledQuery{}, invalidConfig("min_len %d exceeds max_len %d", *config.MinLen, *config.MaxLen)
	}
	if err := compileValidateCountThresholds(input.Config, config.FailThreshold, config.WarnThreshold); err != nil {
		return CompiledQuery{}, err
	}
	relation, where, filterArgs, err := scanRelation(input)
	if err != nil {
		return CompiledQuery{}, err
	}

	args := newCompileArgs(input.Dialect, filterArgs)
	length := input.Dialect.LengthExpr(qualify(input.Dialect, column.Name))
	conditions := make([]string, 0, 2)
	if config.MinLen != nil {
		conditions = append(conditions, length+" < "+args.add(*config.MinLen))
	}
	if config.MaxLen != nil {
		conditions = append(conditions, length+" > "+args.add(*config.MaxLen))
	}
	return compileCountSelect(relation, where, strings.Join(conditions, " OR "), args.values()), nil
}

// compileReferentialIntegrity counts child rows whose foreign-key value has no
// parent. The child table is narrowed by the filter in a derived table so the
// predicate keeps referring to the child when the parent happens to use the same
// column names. The parent's columns are not part of the resolved target, so the
// parent column's existence and type are checked by the SQL engine at run time.
//
// ClickHouse counts the failure predicate in a derived table because it rejects a
// correlated subquery inside an aggregate argument; the outer SUM then reads the
// per-row flag. Its child relation names the target's columns explicitly because
// ClickHouse's SELECT * omits MATERIALIZED and ALIAS columns; every other engine
// counts the predicate inside SUM(CASE ...) over SELECT *.
func compileReferentialIntegrity(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetReferentialIntegrity()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the referential-integrity config is missing")
	}
	childColumn, err := requireComparisonColumn(input.Target, config.GetChildColumn())
	if err != nil {
		return CompiledQuery{}, err
	}
	parentColumn := strings.TrimSpace(config.GetParentColumn())
	if parentColumn == "" {
		return CompiledQuery{}, invalidConfig("a referential-integrity rule needs a parent column")
	}
	parentTable, err := compileParentTable(input.Dialect, input.Target, config.GetParentTable())
	if err != nil {
		return CompiledQuery{}, err
	}
	if err := compileValidateCountThresholds(input.Config, config.FailThreshold, config.WarnThreshold); err != nil {
		return CompiledQuery{}, err
	}
	table, err := compileTable(input.Dialect, input.Target)
	if err != nil {
		return CompiledQuery{}, err
	}
	where, args, err := whereClause(input)
	if err != nil {
		return CompiledQuery{}, err
	}

	child := "c." + qualify(input.Dialect, childColumn.Name)
	parent := "p." + qualify(input.Dialect, parentColumn)
	condition := referentialIntegrityMissingPredicate(input.Dialect, child, parent, parentTable, config.GetAllowNull())
	childRelation := referentialChildRelation(input.Dialect, table, where, input.Target.ColumnNames())
	if _, clickhouse := input.Dialect.(clickhouseDialect); clickhouse {
		return CompiledQuery{
			SQL: "SELECT COUNT(*) AS total_rows, SUM(failed) AS failed_rows FROM (SELECT " + condition +
				" AS failed FROM " + childRelation + ") dq",
			Args:    args,
			Kind:    QueryAggregate,
			Columns: []string{"total_rows", "failed_rows"},
		}, nil
	}
	return CompiledQuery{
		SQL: "SELECT COUNT(*) AS total_rows, SUM(CASE WHEN " + condition +
			" THEN 1 ELSE 0 END) AS failed_rows FROM " + childRelation +
			" LEFT JOIN " + parentTable + " p ON " + child + " = " + parent,
		Args:    args,
		Kind:    QueryAggregate,
		Columns: []string{"total_rows", "failed_rows"},
	}, nil
}

// compileCrossColumn counts rows where the two columns do not satisfy the
// configured comparison. A NULL on either side makes the comparison unknown and
// is not counted: a null check is a separate rule.
func compileCrossColumn(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetCrossColumn()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the cross-column config is missing")
	}
	left, err := compileComparableColumn(input, config.GetLeftColumn())
	if err != nil {
		return CompiledQuery{}, err
	}
	right, err := compileComparableColumn(input, config.GetRightColumn())
	if err != nil {
		return CompiledQuery{}, err
	}
	if left.Kind != right.Kind {
		return CompiledQuery{}, invalidConfig("columns %q (%s) and %q (%s) are not comparable", left.Name, left.Kind, right.Name, right.Kind)
	}
	if config.GetOp() == storepb.QualityComparisonOperator_QUALITY_COMPARISON_OPERATOR_UNSPECIFIED {
		return CompiledQuery{}, invalidConfig("a cross-column rule needs a comparison operator")
	}
	if config.Tolerance != nil {
		if *config.Tolerance < 0 {
			return CompiledQuery{}, invalidConfig("a cross-column tolerance must not be negative")
		}
		if left.Kind != ColumnKindNumeric {
			return CompiledQuery{}, invalidConfig("a cross-column tolerance needs numeric columns")
		}
	}
	if err := compileValidateCountThresholds(input.Config, config.FailThreshold, config.WarnThreshold); err != nil {
		return CompiledQuery{}, err
	}
	relation, where, filterArgs, err := scanRelation(input)
	if err != nil {
		return CompiledQuery{}, err
	}

	args := newCompileArgs(input.Dialect, filterArgs)
	placeholder := ""
	if config.Tolerance != nil {
		placeholder = args.add(*config.Tolerance)
	}
	condition, err := compileCrossColumnFailure(
		qualify(input.Dialect, left.Name),
		qualify(input.Dialect, right.Name),
		config.GetOp(),
		config.Tolerance,
		placeholder,
	)
	if err != nil {
		return CompiledQuery{}, err
	}
	return compileCountSelect(relation, where, condition, args.values()), nil
}

// compileFreshness measures how old the newest timestamp is. The lag is computed
// inside the target engine from its own clock so the verdict does not depend on
// the server's time zone or clock skew; a NULL maximum stays NULL and the
// evaluator follows on_empty.
func compileFreshness(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetFreshness()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the freshness config is missing")
	}
	column, err := compileTemporalColumn(input, config.GetTimestampColumn())
	if err != nil {
		return CompiledQuery{}, err
	}
	if config.GetMaxLagSeconds() < 0 {
		return CompiledQuery{}, invalidConfig("max_lag_seconds must not be negative")
	}
	if config.WarnLagSeconds != nil {
		if *config.WarnLagSeconds < 0 {
			return CompiledQuery{}, invalidConfig("warn_lag_seconds must not be negative")
		}
		if *config.WarnLagSeconds > config.GetMaxLagSeconds() {
			return CompiledQuery{}, invalidConfig("warn_lag_seconds %d exceeds max_lag_seconds %d", *config.WarnLagSeconds, config.GetMaxLagSeconds())
		}
	}
	table, err := compileTable(input.Dialect, input.Target)
	if err != nil {
		return CompiledQuery{}, err
	}
	where, args, err := whereClause(input)
	if err != nil {
		return CompiledQuery{}, err
	}
	maximum := compileEmptySafeAggregate(input.Dialect, "MAX", "maxOrNull", qualify(input.Dialect, column.Name))
	lag, err := compileFreshnessLagExpr(input.Dialect, maximum)
	if err != nil {
		return CompiledQuery{}, err
	}
	return CompiledQuery{
		SQL: "SELECT COUNT(*) AS total_rows, " + maximum + " AS max_ts, " + lag +
			" AS lag_seconds FROM " + table + where,
		Args:    args,
		Kind:    QueryAggregate,
		Columns: []string{"total_rows", "max_ts", "lag_seconds"},
	}, nil
}

// compileCustomSQL counts the rows the user's query returns: the query is the
// definition of a failing row, so DQ never rewrites it and the rule's filter does
// not apply to it. The full single-statement/SELECT parser check belongs to the
// validation pipeline; here the cheap shape checks keep a multi-statement string
// from being wrapped into a surprising query. The wrapper already aggregates, so
// the kind is QueryAggregate: the executor must not count rows a second time.
func compileCustomSQL(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetCustomSql()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the custom-SQL config is missing")
	}
	userSQL := strings.TrimSpace(config.GetSql())
	userSQL = strings.TrimRight(userSQL, "; \t\r\n")
	if userSQL == "" {
		return CompiledQuery{}, invalidConfig("a custom-SQL rule needs SQL")
	}
	if len(userSQL) > compileMaxCustomSQLLength {
		return CompiledQuery{}, invalidConfig("custom SQL is longer than %d bytes", compileMaxCustomSQLLength)
	}
	// The statement shape is the parser's business, not a text scan: a semicolon
	// inside a string literal or a leading comment would trip a naive check. The
	// validation pipeline runs ValidateCustomSQL on every save; compiling an
	// already-stored rule runs it once more so a row written before that check
	// existed cannot execute a non-SELECT statement.
	if input.Target.Engine != storepb.Engine_ENGINE_UNSPECIFIED {
		if err := ValidateCustomSQL(input.Target.Engine, userSQL); err != nil {
			return CompiledQuery{}, err
		}
	}
	if err := compileValidateCountThresholds(input.Config, config.FailThreshold, config.WarnThreshold); err != nil {
		return CompiledQuery{}, err
	}
	// A time variable renders as a generated ISO literal, so the statement the save
	// path parsed is the statement that runs.
	rendered, err := RenderCustomSQLVariables(userSQL, input.Variables)
	if err != nil {
		return CompiledQuery{}, err
	}
	return CompiledQuery{
		// The newline keeps a trailing line comment in the user's SQL from
		// swallowing the derived table's closing parenthesis.
		SQL:     "SELECT COUNT(*) AS failed_rows FROM (" + rendered + "\n) dq",
		Kind:    QueryAggregate,
		Columns: []string{"failed_rows"},
	}, nil
}

// compileSchemaDrift observes the metadata registry, not the target database: the
// executor compares the live column list with the saved snapshot, so there is no
// SQL to run. QueryMetadata tells the executor and the SQL preview that the empty
// statement is deliberate rather than a compiler failure.
func compileSchemaDrift(input CompileInput) (CompiledQuery, error) {
	if input.Config.GetSchemaDrift() == nil {
		return CompiledQuery{}, invalidConfig("the schema-drift config is missing")
	}
	return CompiledQuery{Kind: QueryMetadata}, nil
}

// compileGroupCheck counts the groups whose row count is outside the configured
// bounds. The grouped input is a derived table so the outer aggregate can test
// the group size; the group columns and the filter are read from the target, so
// no caller text reaches the SQL unquoted.
//
// The bounds appear in the SELECT list, before the filter's WHERE clause in the
// SQL text. compileArgs reconciles that: numbered dialects bind the filter first
// and number the bounds after it, while a positional dialect gets its arguments
// in text order (bounds first).
func compileGroupCheck(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetGroupCheck()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the group-check config is missing")
	}
	columns, err := groupCheckColumns(input.Target, config.GetColumns())
	if err != nil {
		return CompiledQuery{}, err
	}
	minValue, maxValue, hasMin, hasMax, err := groupCheckBounds(config)
	if err != nil {
		return CompiledQuery{}, err
	}
	if err := compileValidateCountThresholds(input.Config, config.FailThreshold, config.WarnThreshold); err != nil {
		return CompiledQuery{}, err
	}
	relation, where, filterArgs, err := scanRelation(input)
	if err != nil {
		return CompiledQuery{}, err
	}

	args := newCompileArgs(input.Dialect, filterArgs)
	conditions := make([]string, 0, 2)
	if hasMin {
		conditions = append(conditions, "cnt < "+args.add(minValue))
	}
	if hasMax {
		conditions = append(conditions, "cnt > "+args.add(maxValue))
	}
	groupList := qualifyColumns(input.Dialect, columns)
	query := "SELECT COUNT(*) AS total_groups, SUM(CASE WHEN " + strings.Join(conditions, " OR ") +
		" THEN 1 ELSE 0 END) AS failed_groups FROM (SELECT " + groupList +
		", COUNT(*) AS cnt FROM " + relation + where + " GROUP BY " + groupList + ") dq"
	return CompiledQuery{
		SQL:     query,
		Args:    args.values(),
		Kind:    QueryAggregate,
		Columns: []string{"total_groups", "failed_groups"},
	}, nil
}

// qualifyColumns quotes a column list for one statement.
func qualifyColumns(dialect Dialect, columns []string) string {
	quoted := make([]string, 0, len(columns))
	for _, column := range columns {
		quoted = append(quoted, qualify(dialect, column))
	}
	return strings.Join(quoted, ", ")
}

// compileAggregate bounds one aggregate of a single column. The observed value is
// the aggregate itself and total_rows is the scanned row count; the evaluator
// judges the value against an interval, and a NULL aggregate (empty table or an
// all-NULL column) follows on_empty.
func compileAggregate(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetAggregate()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the aggregate config is missing")
	}
	function := config.GetFunction()
	relation, where, filterArgs, err := scanRelation(input)
	if err != nil {
		return CompiledQuery{}, err
	}

	args := newCompileArgs(input.Dialect, filterArgs)
	quotedColumn := ""
	if function != storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT {
		column, err := requireColumn(input.Target, config.GetColumn())
		if err != nil {
			return CompiledQuery{}, err
		}
		quotedColumn = qualify(input.Dialect, column.Name)
	}
	percentilePlaceholder := ""
	if function == storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_PERCENTILE {
		if config.Percentile == nil {
			return CompiledQuery{}, invalidConfig("an aggregate PERCENTILE needs a percentile")
		}
		percentile := *config.Percentile
		if percentile < 0 || percentile > 100 {
			return CompiledQuery{}, invalidConfig("percentile %v is outside the accepted 0–100 range", percentile)
		}
		// A row stored before the endpoint rule existed still compiles, so the
		// engine's own range is checked here as well as on save.
		if err := percentileEndpointSupported(input.Target.Engine, percentile); err != nil {
			return CompiledQuery{}, err
		}
		// PERCENTILE_CONT takes a fraction: 50th percentile is 0.5.
		percentilePlaceholder = args.add(percentile / 100)
	}
	expression, err := aggregateExpression(input.Dialect, function, quotedColumn, percentilePlaceholder)
	if err != nil {
		return CompiledQuery{}, err
	}
	return CompiledQuery{
		SQL:     "SELECT COUNT(*) AS total_rows, " + expression + " AS observed FROM " + relation + where,
		Args:    args.values(),
		Kind:    QueryAggregate,
		Columns: []string{"total_rows", "observed"},
	}, nil
}

// compileCrossTable reconciles one aggregate of the rule's target with one
// aggregate of its reference relation. When both sides are readable over the
// target's connection they are two scalar subqueries of one statement, so the
// comparison sees one snapshot in one round trip; when the reference needs its own
// connection the statement carries the target side only and CompileReference
// produces the other half.
//
// The rule's own filter and the target contract's filter bound the target side;
// the reference side sees only its own right_filter.
func compileCrossTable(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetCrossTable()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the cross-table config is missing")
	}
	reference := input.Reference
	if reference == nil {
		return CompiledQuery{}, invalidConfig("a cross-table rule needs a reference table")
	}
	leftFunction := config.GetLeftFunction()
	if ok, reason := crossTableFunctionSupported(leftFunction); !ok {
		return CompiledQuery{}, invalidConfig("%s", reason)
	}
	rightFunction := config.GetRightFunction()
	if ok, reason := crossTableFunctionSupported(rightFunction); !ok {
		return CompiledQuery{}, invalidConfig("%s", reason)
	}
	leftTable, err := compileTable(input.Dialect, input.Target)
	if err != nil {
		return CompiledQuery{}, err
	}
	leftExpression, err := crossTableExpression(input.Dialect, leftFunction, config.GetLeftColumn(), input.Target)
	if err != nil {
		return CompiledQuery{}, err
	}
	where, filterArgs, err := whereClause(input)
	if err != nil {
		return CompiledQuery{}, err
	}
	if !ReferenceSharesConnection(input.Target, *reference) {
		// The reference side runs on its own session; see CompileReference.
		return CompiledQuery{
			SQL:     "SELECT " + leftExpression + " AS left_value FROM " + leftTable + where,
			Args:    filterArgs,
			Kind:    QueryAggregate,
			Columns: []string{"left_value"},
		}, nil
	}
	// Both sides share the target's connection, so the reference is qualified with
	// its own names and both aggregates come from one statement. The subqueries
	// appear in target-then-reference order, so the reference arguments follow the
	// target arguments and their placeholders continue after them.
	rightTable, rightExpression, rightWhere, rightArgs, err := compileReferenceSide(input, *reference, len(filterArgs))
	if err != nil {
		return CompiledQuery{}, err
	}
	return CompiledQuery{
		SQL: "SELECT (SELECT " + leftExpression + " FROM " + leftTable + where + ") AS left_value, " +
			"(SELECT " + rightExpression + " FROM " + rightTable + rightWhere + ") AS right_value",
		Args:    append(filterArgs, rightArgs...),
		Kind:    QueryAggregate,
		Columns: []string{"left_value", "right_value"},
	}, nil
}

// CompileReference compiles the statement that reads a reconciliation's reference
// side on its own connection. The caller runs it only when
// ReferenceSharesConnection is false: with a shared connection the reference is a
// subquery of the rule's single statement and must not be read twice.
func CompileReference(input CompileInput) (CompiledQuery, error) {
	config := input.Config.GetCrossTable()
	if config == nil {
		return CompiledQuery{}, invalidConfig("the cross-table config is missing")
	}
	reference := input.Reference
	if reference == nil {
		return CompiledQuery{}, invalidConfig("a cross-table rule needs a reference table")
	}
	rightFunction := config.GetRightFunction()
	if ok, reason := crossTableFunctionSupported(rightFunction); !ok {
		return CompiledQuery{}, invalidConfig("%s", reason)
	}
	rightTable, rightExpression, rightWhere, rightArgs, err := compileReferenceSide(input, *reference, 0)
	if err != nil {
		return CompiledQuery{}, err
	}
	return CompiledQuery{
		SQL:     "SELECT " + rightExpression + " AS right_value FROM " + rightTable + rightWhere,
		Args:    rightArgs,
		Kind:    QueryAggregate,
		Columns: []string{"right_value"},
	}, nil
}

// compileReferenceSide renders the reference relation, its aggregate and its own
// filter. argOffset is how many arguments the statement already bound before this
// side appears; it keeps the numbered dialects' placeholders unique.
func compileReferenceSide(input CompileInput, reference ResolvedTarget, argOffset int) (table, expression, where string, args []any, err error) {
	dialect, err := DialectFor(reference.Engine)
	if err != nil {
		return "", "", "", nil, invalidConfig("%v", err)
	}
	table, err = compileTable(dialect, reference)
	if err != nil {
		return "", "", "", nil, err
	}
	config := input.Config.GetCrossTable()
	expression, err = crossTableExpression(dialect, config.GetRightFunction(), config.GetRightColumn(), reference)
	if err != nil {
		return "", "", "", nil, err
	}
	filter, err := ParseFilter(config.GetRightFilter())
	if err != nil {
		return "", "", "", nil, err
	}
	filter, err = ResolveFilterVariables(filter, input.Variables)
	if err != nil {
		return "", "", "", nil, err
	}
	clause, args, err := CompileFilterAfter(dialect, reference, filter, argOffset)
	if err != nil {
		return "", "", "", nil, err
	}
	if clause != "" {
		where = " WHERE " + clause
	}
	return table, expression, where, args, nil
}

// crossTableExpression renders one side of a reconciliation. COUNT ignores the
// column; every other function aggregates it, and the relation the side reads
// proves the column exists.
func crossTableExpression(dialect Dialect, function storepb.QualityAggregateFunction, column string, target ResolvedTarget) (string, error) {
	if function == storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT {
		return "COUNT(*)", nil
	}
	column = strings.TrimSpace(column)
	if column == "" {
		return "", invalidConfig("a cross-table %s check needs a column", strings.TrimPrefix(function.String(), "QUALITY_AGGREGATE_FUNCTION_"))
	}
	resolved, err := requireColumn(target, column)
	if err != nil {
		return "", err
	}
	return aggregateExpression(dialect, function, qualify(dialect, resolved.Name), "")
}

// uniqueKeyedAlias picks the alias of the derived "this group has no NULL key"
// flag. A target column may be spelled like the obvious alias, and all_columns
// puts every column beside it in the same derived relation, so the name is chosen
// outside the target's column list (case-insensitively, because an unquoted
// PostgreSQL identifier folds).
func uniqueKeyedAlias(target ResolvedTarget) string {
	const base = "__dq_keyed"
	alias := base
	for suffix := 2; ; suffix++ {
		if !targetHasColumnFold(target, alias) {
			return alias
		}
		alias = base + "_" + strconv.Itoa(suffix)
	}
}

// targetHasColumnFold reports whether any column of the target matches name
// ignoring case.
func targetHasColumnFold(target ResolvedTarget, name string) bool {
	for _, column := range target.Columns {
		if strings.EqualFold(column.Name, name) {
			return true
		}
	}
	return false
}
