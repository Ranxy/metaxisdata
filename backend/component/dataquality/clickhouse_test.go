package dataquality

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
)

// The capability table below is measured, not guessed: ClickHouse 26.3 answers
// `Code: 43 ILLEGAL_TYPE_OF_ARGUMENT` for match()/length() on a type it does not
// accept, so a wrong entry here becomes a rule that saves cleanly and fails on
// every run. These cases pin the measurements.
func TestClickHouseColumnCapabilities(t *testing.T) {
	t.Parallel()

	tests := []struct {
		typeName      string
		kind          ColumnKind
		regex         bool
		length        bool
		comparison    bool
		extrema       bool
		valueCollate  bool
		groupedByKind bool
	}{
		// The string family takes both text operators.
		{typeName: "String", kind: ColumnKindString, regex: true, length: true, comparison: true, extrema: true, valueCollate: true},
		{typeName: "FixedString(8)", kind: ColumnKindString, regex: true, length: true, comparison: true, extrema: true, valueCollate: true},
		{typeName: "LowCardinality(String)", kind: ColumnKindString, regex: true, length: true, comparison: true, extrema: true, valueCollate: true},
		// Nullability is written into the type, so it must not change the kind.
		{typeName: "Nullable(String)", kind: ColumnKindString, regex: true, length: true, comparison: true, extrema: true, valueCollate: true},
		{typeName: "LowCardinality(Nullable(String))", kind: ColumnKindString, regex: true, length: true, comparison: true, extrema: true, valueCollate: true},
		// An enum takes match() but neither character-length function (length() and
		// lengthUTF8() both report ILLEGAL_TYPE_OF_ARGUMENT): the two operators are
		// not the same set, which is the easiest thing to get wrong here.
		{typeName: "Enum8('a' = 1, 'b' = 2)", kind: ColumnKindString, regex: true, length: false, comparison: true, extrema: true, valueCollate: true},
		// A numeric column is numeric even when nullable, so no text operator
		// reaches it.
		{typeName: "UInt64", kind: ColumnKindNumeric},
		{typeName: "Nullable(UInt64)", kind: ColumnKindNumeric},
		{typeName: "Decimal(10, 2)", kind: ColumnKindNumeric},
		{typeName: "Int256", kind: ColumnKindNumeric},
		{typeName: "DateTime64(3)", kind: ColumnKindTemporal},
		{typeName: "Date32", kind: ColumnKindTemporal},
		{typeName: "Bool", kind: ColumnKindBoolean},
		// Neither text operator accepts these, but they compare and order.
		{typeName: "UUID", kind: ColumnKindString, comparison: true, extrema: true, valueCollate: true},
		{typeName: "IPv4", kind: ColumnKindString, comparison: true, extrema: true, valueCollate: true},
		{typeName: "IPv6", kind: ColumnKindString, comparison: true, extrema: true, valueCollate: true},
		// An array's length() is its element count, so no text rule may use it,
		// and a scalar cannot be bound to it.
		{typeName: "Array(String)", kind: ColumnKindString, groupedByKind: true},
		{typeName: "Map(String, String)", kind: ColumnKindString, groupedByKind: true},
		{typeName: "Tuple(String, UInt8)", kind: ColumnKindString, comparison: true, groupedByKind: true},
		// An aggregate state groups but is not comparable and has no MIN/MAX.
		{typeName: "AggregateFunction(sum, UInt64)", kind: ColumnKindString, groupedByKind: true},
		// A SimpleAggregateFunction column holds a plain value of the type it wraps and
		// the server answers that type's operators on it, so a wrapper whose second
		// argument is readable must not reach the capability table. The measurements
		// behind each row are recorded on clickhouseUnwrapType.
		{typeName: "SimpleAggregateFunction(sum, UInt64)", kind: ColumnKindNumeric},
		{typeName: "SimpleAggregateFunction(sum, Nullable(UInt64))", kind: ColumnKindNumeric},
		// The wrapped type carries its own commas; taking the wrong one would leave a
		// fragment that classifies as text.
		{typeName: "SimpleAggregateFunction(max, Decimal(10, 2))", kind: ColumnKindNumeric},
		{typeName: "SimpleAggregateFunction(max, DateTime64(3))", kind: ColumnKindTemporal},
		{typeName: "SimpleAggregateFunction(anyLast, String)", kind: ColumnKindString, regex: true, length: true, comparison: true, extrema: true, valueCollate: true},
		{typeName: "SimpleAggregateFunction(anyLast, Nullable(String))", kind: ColumnKindString, regex: true, length: true, comparison: true, extrema: true, valueCollate: true},
		{typeName: "SimpleAggregateFunction(anyLast, Enum8('a' = 1, 'b' = 2))", kind: ColumnKindString, regex: true, length: false, comparison: true, extrema: true, valueCollate: true},
		{typeName: "SimpleAggregateFunction(groupArrayArray, Array(UInt64))", kind: ColumnKindString, groupedByKind: true},
		// A spelling it cannot parse keeps the wrapper as the base name and so gains no
		// operators, rather than being guessed at.
		{typeName: "SimpleAggregateFunction(sum)", kind: ColumnKindString},
		// Neither does an empty function name, which the server rejects with a syntax
		// error; unwrapping it would claim the column is a plain String.
		{typeName: "SimpleAggregateFunction(, String)", kind: ColumnKindString},
		// A type this build does not know gets no operators at all.
		{typeName: "JSON", kind: ColumnKindString},
		{typeName: "Nothing", kind: ColumnKindString},
	}

	for _, tc := range tests {
		t.Run(tc.typeName, func(t *testing.T) {
			t.Parallel()
			column := ColumnInfo{Name: "c", Type: tc.typeName, Kind: classifyColumnTypeForEngine(storepb.Engine_CLICKHOUSE, tc.typeName)}
			require.Equal(t, tc.kind, column.Kind, "kind of %s", tc.typeName)

			capabilities := capabilitiesFor(storepb.Engine_CLICKHOUSE, column)
			assert.Equal(t, tc.regex, capabilities.regex, "regex capability of %s", tc.typeName)
			assert.Equal(t, tc.length, capabilities.length, "length capability of %s", tc.typeName)
			if tc.kind == ColumnKindString {
				assert.Equal(t, tc.comparison, capabilities.comparison, "comparison capability of %s", tc.typeName)
				assert.Equal(t, tc.extrema, capabilities.extrema, "extrema capability of %s", tc.typeName)
				assert.Equal(t, tc.valueCollate, capabilities.valueComparison, "value comparison of %s", tc.typeName)
			}
			if tc.groupedByKind {
				assert.True(t, capabilities.grouping, "grouping capability of %s", tc.typeName)
				assert.True(t, capabilities.countDistinct, "COUNT(DISTINCT) capability of %s", tc.typeName)
			}
		})
	}
}

// A ClickHouse rule must compile to ClickHouse SQL: the dialect's shape is what
// the compiler relies on, and match() is a function rather than the infix operator
// every other regex-capable engine uses.
func TestClickHouseDialectCompilation(t *testing.T) {
	t.Parallel()

	dialect, err := DialectFor(storepb.Engine_CLICKHOUSE)
	require.NoError(t, err)

	notMatch, err := compileRegexNotMatchPredicate(dialect, "`t`.`c`", "?")
	require.NoError(t, err)
	require.Equal(t, "NOT match(`t`.`c`, ?)", notMatch)

	lag, err := compileFreshnessLagExpr(dialect, "DateTime", "MAX(`ts`)")
	require.NoError(t, err)
	require.Equal(t, "dateDiff('second', MAX(`ts`), now())", lag)

	// Sampling is refused rather than approximated: SAMPLE needs a per-table
	// SAMPLE BY clause and is a granule sample, not a row sample.
	require.False(t, dialect.SupportsTableSample())
	_, err = dialect.SampledRelation("`db`.`t`", 10)
	require.Error(t, err)

	// A bounded relation names the target's columns explicitly so a generated
	// column stays visible outside the derived relation.
	bounded, err := dialect.BoundedRelation("`db`.`t`", "", 100, []string{"id", "name"})
	require.NoError(t, err)
	require.Equal(t, "(SELECT `id`, `name` FROM `db`.`t` LIMIT 100) dq", bounded)

	quoted, err := dialect.QuoteTable(ResolvedTarget{Database: "db", Table: "t"})
	require.NoError(t, err)
	require.Equal(t, "`db`.`t`", quoted)

	// ClickHouse has no schema level, so a target carrying one was resolved for
	// another engine.
	_, err = dialect.QuoteTable(ResolvedTarget{Database: "db", Schema: "s", Table: "t"})
	require.Error(t, err)
}

// TestClickHouseEmptyFreshnessFollowsOnEmpty pins the empty-table freshness
// verdict: the compiled statement names maxOrNull so zero rows return a NULL
// timestamp, and the evaluator then follows on_empty instead of reading the epoch
// MAX() would return for a non-Nullable DateTime.
func TestClickHouseEmptyFreshnessFollowsOnEmpty(t *testing.T) {
	t.Parallel()

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Freshness{
		Freshness: &storepb.FreshnessConfig{TimestampColumn: "created_at", MaxLagSeconds: 3600},
	}}
	queryer := &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"total_rows", "max_ts", "lag_seconds"}, int64(0), nil, nil),
	}}
	execution, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_CLICKHOUSE),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS, config), ExecOptions{})
	require.NoError(t, err)
	require.Equal(t, "SELECT COUNT(*) AS total_rows, maxOrNull(`created_at`) AS max_ts, "+
		"dateDiff('second', maxOrNull(`created_at`), now()) AS lag_seconds FROM `shop`.`orders`",
		execution.ExecutedSQL)
	require.Nil(t, execution.Observation.MaxTimestamp)
	require.Zero(t, execution.Observation.TotalRows)

	rule := RuleSnapshot{Type: storepb.QualityRuleType_QUALITY_RULE_TYPE_FRESHNESS, Config: config}
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, Evaluate(rule, execution.Observation, testNow).GetStatus())
	config.OnEmpty = storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_PASS
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_PASS, Evaluate(rule, execution.Observation, testNow).GetStatus())
	config.OnEmpty = storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_FAIL
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_FAIL, Evaluate(rule, execution.Observation, testNow).GetStatus())
}

// TestClickHouseEmptyCrossTableFollowsOnEmpty pins both empty-side cases of a
// ClickHouse reconciliation: SUM/MAX name the *OrNull combinators so an empty
// table is missing data, while COUNT keeps returning 0 and stays a real zero
// difference.
func TestClickHouseEmptyCrossTableFollowsOnEmpty(t *testing.T) {
	t.Parallel()

	reference := crossReferenceTarget(storepb.Engine_CLICKHOUSE, "instances/ins1", "shop")
	referenceExecution := &ReferenceExecution{Resolution: &Resolution{Target: reference}}

	nonCount := crossTableConfig(crossReferenceGUID,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM, "amount",
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MAX, "total", nil)
	query, err := Compile(crossCompileInput(storepb.Engine_CLICKHOUSE, nonCount, reference, Filter{}))
	require.NoError(t, err)
	require.Equal(t, "SELECT (SELECT sumOrNull(`amount`) FROM `shop`.`orders`) AS left_value, "+
		"(SELECT maxOrNull(`total`) FROM `shop`.`customers`) AS right_value", query.SQL)

	queryer := &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"left_value", "right_value"}, nil, int64(0)),
	}}
	execution, err := NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_CLICKHOUSE),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE, nonCount),
		ExecOptions{Reference: referenceExecution})
	require.NoError(t, err)
	require.True(t, execution.Observation.ObservedNull)
	rule := RuleSnapshot{Type: storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE, Config: nonCount}
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, Evaluate(rule, execution.Observation, testNow).GetStatus())
	nonCount.OnEmpty = storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_FAIL
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_FAIL, Evaluate(rule, execution.Observation, testNow).GetStatus())

	count := crossTableConfig(crossReferenceGUID,
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT, "",
		storepb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT, "", nil)
	count.OnEmpty = storepb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_FAIL
	query, err = Compile(crossCompileInput(storepb.Engine_CLICKHOUSE, count, reference, Filter{}))
	require.NoError(t, err)
	require.Equal(t, "SELECT (SELECT COUNT(*) FROM `shop`.`orders`) AS left_value, "+
		"(SELECT COUNT(*) FROM `shop`.`customers`) AS right_value", query.SQL)

	queryer = &execFakeQueryer{results: []*db.QueryResult{
		aggregateRow([]string{"left_value", "right_value"}, int64(0), int64(0)),
	}}
	execution, err = NewExecutor().Execute(context.Background(), queryer,
		execTestResolution(storepb.Engine_CLICKHOUSE),
		execTestSnapshot(storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE, count),
		ExecOptions{Reference: referenceExecution})
	require.NoError(t, err)
	require.False(t, execution.Observation.ObservedNull)
	require.Zero(t, execution.Observation.Observed)
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_PASS, Evaluate(
		RuleSnapshot{Type: storepb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE, Config: count},
		execution.Observation, testNow,
	).GetStatus())
}

// TestClickHouseReferentialIntegrityUsesNotExists pins the ClickHouse failure
// predicate: with join_use_nulls at its default 0, an unmatched non-Nullable
// parent key stays at its type default instead of NULL, so the orphan count asks
// the parent table directly. The aggregate derives the flag per row because
// ClickHouse rejects a correlated subquery inside an aggregate argument.
func TestClickHouseReferentialIntegrityUsesNotExists(t *testing.T) {
	t.Parallel()

	childColumns := "c.`id`, c.`email`, c.`amount`, c.`created_at`, c.`status`, " +
		"c.`qty`, c.`price`, c.`updated_at`, c.`name`"
	relationColumns := "`id`, `email`, `amount`, `created_at`, `status`, " +
		"`qty`, `price`, `updated_at`, `name`"
	childRelation := "(SELECT " + relationColumns + " FROM `shop`.`orders`) c"
	tests := []struct {
		name      string
		allowNull bool
		predicate string
	}{
		{
			name:      "nulls count as orphans",
			predicate: "c.`status` IS NULL OR NOT EXISTS (SELECT 1 FROM `shop`.`customer_status` p WHERE p.`code` = c.`status`)",
		},
		{
			name:      "nulls are allowed",
			allowNull: true,
			predicate: "c.`status` IS NOT NULL AND NOT EXISTS (SELECT 1 FROM `shop`.`customer_status` p WHERE p.`code` = c.`status`)",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_ReferentialIntegrity{
				ReferentialIntegrity: &storepb.ReferentialIntegrityConfig{
					ChildColumn:  "status",
					ParentTable:  "customer_status",
					ParentColumn: "code",
					AllowNull:    test.allowNull,
				},
			}}
			input := CompileInput{
				Dialect: mustDialect(t, storepb.Engine_CLICKHOUSE),
				Target:  compileTestTarget(storepb.Engine_CLICKHOUSE),
				Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
				Config:  config,
			}

			query, err := Compile(input)
			require.NoError(t, err)
			require.Equal(t, "SELECT COUNT(*) AS total_rows, SUM(failed) AS failed_rows FROM "+
				"(SELECT "+test.predicate+" AS failed FROM "+childRelation+") dq", query.SQL)
			require.Equal(t, []string{"total_rows", "failed_rows"}, query.Columns)
			require.Empty(t, query.Args)

			sample, err := CompileFailureRows(input, 20)
			require.NoError(t, err)
			require.Equal(t, "SELECT "+childColumns+" FROM "+childRelation+" "+
				"WHERE ("+test.predicate+") LIMIT 20", sample.SQL)
			require.Equal(t, compileTestTarget(storepb.Engine_CLICKHOUSE).ColumnNames(), sample.Columns)

			// The passing side already asks with EXISTS and is unchanged.
			passing := passingRowsFor(t, storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY, config, storepb.Engine_CLICKHOUSE)
			require.Contains(t, passing.SQL, "EXISTS (SELECT 1 FROM `shop`.`customer_status` p WHERE p.`code` = c.`status`)")
			require.Contains(t, passing.SQL, childRelation)
			require.NotContains(t, passing.SQL, "LEFT JOIN")

			// The filter stays inside the child relation and its argument is bound
			// exactly once, as in the shared form.
			filtered := input
			filtered.Filter = Filter{Clauses: []FilterClause{
				{Column: "status", Op: FilterEQ, Values: []string{"paid"}},
			}}
			query, err = Compile(filtered)
			require.NoError(t, err)
			require.Equal(t, "SELECT COUNT(*) AS total_rows, SUM(failed) AS failed_rows FROM "+
				"(SELECT "+test.predicate+" AS failed FROM (SELECT "+relationColumns+" FROM `shop`.`orders` "+
				"WHERE `status` = ?) c) dq", query.SQL)
			require.Equal(t, []any{"paid"}, query.Args)
		})
	}
}

// clickhouseGeneratedTarget is a ClickHouse relation with MATERIALIZED and ALIAS
// columns (amount_with_tax and email_domain). ClickHouse's SELECT * omits both, so
// any derived relation whose columns the outer statement reads must name them.
func clickhouseGeneratedTarget() ResolvedTarget {
	target := compileTestTarget(storepb.Engine_CLICKHOUSE)
	target.Columns = []ColumnInfo{
		{Name: "id", Type: "Int64", Kind: ColumnKindNumeric},
		{Name: "email", Type: "String", Kind: ColumnKindString},
		{Name: "amount", Type: "Decimal(10, 2)", Kind: ColumnKindNumeric},
		{Name: "amount_with_tax", Type: "Decimal(10, 2)", Kind: ColumnKindNumeric},
		{Name: "email_domain", Type: "String", Kind: ColumnKindString},
	}
	target.KeyColumns = []string{"id"}
	target.LocatorColumns = []string{"id"}
	return target
}

// TestClickHouseGeneratedColumnDerivedRelations pins the explicit column lists:
// SELECT * omits MATERIALIZED and ALIAS columns, so a generated column referenced
// from outside a bounded or referential derived relation would fail with Code 47.
func TestClickHouseGeneratedColumnDerivedRelations(t *testing.T) {
	t.Parallel()

	const relationColumns = "`id`, `email`, `amount`, `amount_with_tax`, `email_domain`"
	const childColumns = "c.`id`, c.`email`, c.`amount`, c.`amount_with_tax`, c.`email_domain`"
	const childRelation = "(SELECT " + relationColumns + " FROM `shop`.`orders`) c"
	const predicate = "c.`email_domain` IS NULL OR NOT EXISTS " +
		"(SELECT 1 FROM `shop`.`customer_status` p WHERE p.`code` = c.`email_domain`)"

	t.Run("max_rows sample", func(t *testing.T) {
		t.Parallel()
		query, err := Compile(CompileInput{
			Dialect: mustDialect(t, storepb.Engine_CLICKHOUSE),
			Target:  clickhouseGeneratedTarget(),
			Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
			Config: &storepb.QualityRuleConfig{
				Config: &storepb.QualityRuleConfig_NullPercent{NullPercent: &storepb.NullPercentConfig{
					Column: "amount_with_tax", MaxNullCount: ptrInt64(0),
				}},
				Sampling: maxRowSampling(10),
			},
		})
		require.NoError(t, err)
		require.Equal(t, "SELECT COUNT(*) AS total_rows, SUM(CASE WHEN `amount_with_tax` IS NULL "+
			"THEN 1 ELSE 0 END) AS failed_rows FROM (SELECT "+relationColumns+
			" FROM `shop`.`orders` LIMIT 10) dq", query.SQL)
	})

	config := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_ReferentialIntegrity{
		ReferentialIntegrity: &storepb.ReferentialIntegrityConfig{
			ChildColumn:  "email_domain",
			ParentTable:  "customer_status",
			ParentColumn: "code",
		},
	}}
	input := CompileInput{
		Dialect: mustDialect(t, storepb.Engine_CLICKHOUSE),
		Target:  clickhouseGeneratedTarget(),
		Type:    storepb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY,
		Config:  config,
	}

	t.Run("referential aggregate", func(t *testing.T) {
		t.Parallel()
		query, err := Compile(input)
		require.NoError(t, err)
		require.Equal(t, "SELECT COUNT(*) AS total_rows, SUM(failed) AS failed_rows FROM "+
			"(SELECT "+predicate+" AS failed FROM "+childRelation+") dq", query.SQL)
		require.Equal(t, []string{"total_rows", "failed_rows"}, query.Columns)
	})

	t.Run("referential failure sample", func(t *testing.T) {
		t.Parallel()
		sample, err := CompileFailureRows(input, 20)
		require.NoError(t, err)
		require.Equal(t, "SELECT "+childColumns+" FROM "+childRelation+
			" WHERE ("+predicate+") LIMIT 20", sample.SQL)
		require.Equal(t, []string{"id", "email", "amount", "amount_with_tax", "email_domain"}, sample.Columns)
	})

	t.Run("referential passing sample", func(t *testing.T) {
		t.Parallel()
		execution := &Execution{Observation: Observation{FailedRows: 1}}
		require.NoError(t, compilePassingRows(input, execution, ExecOptions{SampleLimit: 20}))
		require.NotNil(t, execution.PassingRows)
		require.Equal(t, "SELECT "+childColumns+" FROM "+childRelation+
			" WHERE (EXISTS (SELECT 1 FROM `shop`.`customer_status` p "+
			"WHERE p.`code` = c.`email_domain`)) LIMIT 20", execution.PassingRows.SQL)
	})
}

// Custom SQL is validated against the engine's own parser, so a statement the
// server would reject is refused at save time instead of on every run.
func TestClickHouseCustomSQL(t *testing.T) {
	t.Parallel()

	accepted := []string{
		"SELECT count(*) FROM t",
		"WITH x AS (SELECT 1 AS a) SELECT a FROM x",
		"SELECT a FROM t UNION ALL SELECT a FROM u",
		// ClickHouse's ternary operator is a `?` the grammar reads, and the driver
		// passes a statement with no arguments through unchanged.
		"SELECT 1 ? 2 : 3",
		"SELECT count(*) FROM t WHERE id > 0 ? 1 : 0",
		// A `?` in a string literal or a comment is text the driver passes
		// through, not the client-side placeholder.
		"SELECT count(*) FROM t WHERE s = 'ok?'",
		"SELECT count(*) FROM t WHERE s = '?'",
		"-- what?\nSELECT 1",
		"SELECT 1 /* ? */",
		// Likewise a brace pair inside a string is text, not a query parameter.
		"SELECT count(*) FROM t WHERE s = '{v:String}'",
	}
	for _, statement := range accepted {
		t.Run("accepts "+statement, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, ValidateCustomSQL(storepb.Engine_CLICKHOUSE, statement))
		})
	}

	refused := []string{
		// Not a query at all.
		"INSERT INTO t SELECT * FROM u",
		"DELETE FROM t",
		"CREATE TABLE t (a UInt8) ENGINE = Memory",
		"EXPLAIN SELECT 1",
		// Two statements are never one rule.
		"SELECT 1; SELECT 2",
		// Parses as a query, but the server would write a file instead of
		// returning a count.
		"SELECT 1 INTO OUTFILE '/tmp/x'",
		// A query parameter is substituted only from a value the client sends,
		// and a check sends none: the server answers Code 456 on every run.
		"SELECT count(*) FROM t WHERE s = {v:String}",
		"SELECT {v:Int64} + 1",
		"SELECT count(*) FROM t WHERE s = {v:Map(String, String)}",
		"SELECT count(*) FROM {tbl:Identifier}",
		// A literal `?` is the driver's placeholder syntax.
		"SELECT ? FROM t",
		"SELECT '?' AS q, ? AS v",
	}
	for _, statement := range refused {
		t.Run("refuses "+statement, func(t *testing.T) {
			t.Parallel()
			err := ValidateCustomSQL(storepb.Engine_CLICKHOUSE, statement)
			require.Error(t, err)
		})
	}
}

// The save error names the parameter as the user wrote it and says what to do
// instead, because the fix is an edit to the statement and nothing else.
func TestClickHouseCustomSQLQueryParamErrorIsActionable(t *testing.T) {
	t.Parallel()

	err := ValidateCustomSQL(storepb.Engine_CLICKHOUSE, "SELECT count(*) FROM t WHERE s = {v:String}")
	require.Error(t, err)
	require.ErrorContains(t, err, "{v:String}")
	require.ErrorContains(t, err, "write the value into the statement")
}

// A refused `?` is explained as the driver's placeholder rather than left as the
// parser's syntax error, because the message names the contract the statement has to
// satisfy. The gate runs after the failed parse, so a `?` inside a string literal must
// not make it answer for a later `?` that is text too.
func TestClickHouseCustomSQLRejectsQuestionMarkPlaceholder(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		statement string
	}{
		{name: "selected as a value", statement: "SELECT ? FROM t"},
		{name: "compared to a column", statement: "SELECT * FROM t WHERE id = ?"},
		{name: "after a quoted question mark", statement: "SELECT '?' AS q, ? AS v"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateCustomSQL(storepb.Engine_CLICKHOUSE, test.statement)
			require.Error(t, err)
			require.ErrorContains(t, err, "client-side placeholder")
			require.NotContains(t, err.Error(), "unexpected token")
		})
	}
}

// The naming convention, not the wire protocol, is what these engines share: a
// referential-integrity rule names its parent as "table" or "database.table".
func TestClickHouseIsSingleContainer(t *testing.T) {
	t.Parallel()
	require.True(t, isMySQLWireEngine(storepb.Engine_CLICKHOUSE))
}
