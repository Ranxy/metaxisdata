package dataquality

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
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

	lag, err := compileFreshnessLagExpr(dialect, "MAX(`ts`)")
	require.NoError(t, err)
	require.Equal(t, "dateDiff('second', MAX(`ts`), now())", lag)

	// Sampling is refused rather than approximated: SAMPLE needs a per-table
	// SAMPLE BY clause and is a granule sample, not a row sample.
	require.False(t, dialect.SupportsTableSample())
	_, err = dialect.SampledRelation("`db`.`t`", 10)
	require.Error(t, err)

	bounded, err := dialect.BoundedRelation("`db`.`t`", "", 100)
	require.NoError(t, err)
	require.Equal(t, "(SELECT * FROM `db`.`t` LIMIT 100) dq", bounded)

	quoted, err := dialect.QuoteTable(ResolvedTarget{Database: "db", Table: "t"})
	require.NoError(t, err)
	require.Equal(t, "`db`.`t`", quoted)

	// ClickHouse has no schema level, so a target carrying one was resolved for
	// another engine.
	_, err = dialect.QuoteTable(ResolvedTarget{Database: "db", Schema: "s", Table: "t"})
	require.Error(t, err)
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
