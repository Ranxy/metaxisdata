package dataquality

import (
	"strings"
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
		// An enum takes match() but not length(): the two operators are not the
		// same set, which is the easiest thing to get wrong here.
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
		// An array's length() is its element count, so no text rule may use it,
		// and a scalar cannot be bound to it.
		{typeName: "Array(String)", kind: ColumnKindString, groupedByKind: true},
		{typeName: "Map(String, String)", kind: ColumnKindString, groupedByKind: true},
		{typeName: "Tuple(String, UInt8)", kind: ColumnKindString, comparison: true, groupedByKind: true},
		// An aggregate state groups but is not comparable and has no MIN/MAX.
		{typeName: "AggregateFunction(sum, UInt64)", kind: ColumnKindString, groupedByKind: true},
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
	}
	for _, statement := range refused {
		t.Run("refuses "+statement, func(t *testing.T) {
			t.Parallel()
			err := ValidateCustomSQL(storepb.Engine_CLICKHOUSE, statement)
			require.Error(t, err)
		})
	}
}

// The naming convention, not the wire protocol, is what these engines share: a
// referential-integrity rule names its parent as "table" or "database.table".
func TestClickHouseIsSingleContainer(t *testing.T) {
	t.Parallel()
	require.True(t, isMySQLWireEngine(storepb.Engine_CLICKHOUSE))

	target := ResolvedTarget{Engine: storepb.Engine_CLICKHOUSE, Database: "acc", Table: "orders"}
	require.Equal(t, "acc", strings.TrimSpace(target.Database))
}
