package dataquality

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// requireCustomSQLInvalid asserts the statement is refused as a bad request, not
// as a server fault: every parse or shape failure is InvalidArgument.
func requireCustomSQLInvalid(t *testing.T, engine storepb.Engine, sql, reason string) {
	t.Helper()
	err := ValidateCustomSQL(engine, sql)
	require.Error(t, err, "engine %s should reject %q (%s)", engine, sql, reason)
	require.Equal(t, common.Invalid, common.ErrorCode(err), "engine %s on %q: %v", engine, sql, err)
}

func requireCustomSQLValid(t *testing.T, engine storepb.Engine, sql string) {
	t.Helper()
	require.NoError(t, ValidateCustomSQL(engine, sql), "engine %s should accept %q", engine, sql)
}

// The read-only query shapes every engine must accept: a plain SELECT, a UNION
// (the dialects model it differently but all accept it), trailing semicolons and
// whitespace. A WITH query is accepted everywhere except SQL Server, where the
// wrapper makes it a derived table and T-SQL keeps a CTE out of one.
func TestValidateCustomSQLAcceptsReadOnlyQueries(t *testing.T) {
	t.Parallel()

	engines := []storepb.Engine{
		storepb.Engine_MYSQL,
		storepb.Engine_TIDB,
		storepb.Engine_MARIADB,
		storepb.Engine_OCEANBASE,
		storepb.Engine_STARROCKS,
		storepb.Engine_DORIS,
		storepb.Engine_POSTGRES,
		storepb.Engine_MSSQL,
		storepb.Engine_HIVE,
	}
	queries := []string{
		"SELECT 1 AS x",
		"SELECT id, name FROM orders WHERE id > 100",
		"SELECT 1 AS x UNION SELECT 2",
		"SELECT 1 AS x;",
		"  SELECT 1 AS x  ",
	}
	for _, engine := range engines {
		for index, query := range queries {
			engine, query := engine, query
			t.Run(fmt.Sprintf("%s/query%d", engine, index), func(t *testing.T) {
				t.Parallel()
				requireCustomSQLValid(t, engine, query)
			})
		}
	}

	for _, engine := range engines {
		engine := engine
		t.Run(fmt.Sprintf("%s/with", engine), func(t *testing.T) {
			t.Parallel()
			const query = "WITH t AS (SELECT 1 AS x) SELECT x FROM t"
			if engine == storepb.Engine_MSSQL {
				requireCustomSQLInvalid(t, engine, query, "WITH in a derived table")
				return
			}
			requireCustomSQLValid(t, engine, query)
		})
	}

	// StarRocks/Doris model a parenthesized query as its own node; the other
	// query shapes above already cover the folded representation.
	for _, engine := range []storepb.Engine{storepb.Engine_STARROCKS, storepb.Engine_DORIS, storepb.Engine_MYSQL, storepb.Engine_POSTGRES} {
		requireCustomSQLValid(t, engine, "(SELECT 1)")
	}

	// A GO batch separator is not a statement; one SELECT plus GO is still one
	// statement on T-SQL.
	requireCustomSQLValid(t, storepb.Engine_MSSQL, "SELECT 1 AS x\nGO")

	// Hive is the one engine whose derived table cannot carry a parenthesised query:
	// the statement is a query, but the executor's `FROM (…) dq` wrapper would nest a
	// second level of parentheses and Hive refuses that. The save path refuses the
	// shape instead of storing a check that never runs.
	requireCustomSQLInvalid(t, storepb.Engine_HIVE, "(SELECT 1)", "must not start with a parenthesis")
	require.ErrorContains(t, ValidateCustomSQL(storepb.Engine_HIVE, "\n  (SELECT 1)"),
		"must not start with a parenthesis")
}

// SQL Server rejects a derived table whose result column has no name (Msg 8155).
// The check embeds custom SQL as `(user SQL) dq`, so a query such as SELECT 1 or
// SELECT COUNT(*) must be refused at save time; an alias, a column reference or a
// star supplies the names SQL Server needs.
func TestValidateMSSQLDerivedResultNames(t *testing.T) {
	t.Parallel()

	for _, query := range []string{
		"SELECT 1",
		"SELECT COUNT(*)",
		"SELECT a + 1",
		"SELECT 1, 2 AS y",
		"SELECT @x = 1",
		"SELECT 1 UNION SELECT 2",
	} {
		requireCustomSQLInvalid(t, storepb.Engine_MSSQL, query, "unnamed derived-table column")
	}
	for _, query := range []string{
		"SELECT 1 AS x",
		"SELECT * FROM orders",
		"SELECT id FROM orders",
		"SELECT 1 AS x, 2 AS y",
		"SELECT (SELECT 1) AS x",
		"SELECT 1 AS x UNION SELECT 2",
		"SELECT TOP 1 1 AS x",
	} {
		requireCustomSQLValid(t, storepb.Engine_MSSQL, query)
	}
}

// T-SQL rejects an unnamed result column in every derived table (Msg 8155), not
// only the one the executor wraps the user's statement in. A nested derived table
// can sit in a join, an APPLY or a scalar subquery, and is checked wherever it
// appears. A scalar subquery, a table-valued function and a VALUES source are not
// derived tables; a derived table's alias column list names its columns, and a set
// operation takes its names from its first operand.
func TestValidateMSSQLDerivedResultNamesAppliesToNestedDerivedTables(t *testing.T) {
	t.Parallel()

	rejected := []struct {
		name string
		sql  string
	}{
		{name: "nested unnamed", sql: "SELECT * FROM (SELECT 1) d"},
		{name: "nested unnamed aggregate", sql: "SELECT * FROM (SELECT COUNT(*) FROM orders) d"},
		{name: "nested unnamed expression", sql: "SELECT * FROM (SELECT a + 1 FROM orders) d"},
		{name: "nested unnamed inside a named outer", sql: "SELECT * FROM (SELECT * FROM (SELECT 1) d) e"},
		{name: "unnamed in a joined derived table", sql: "SELECT * FROM orders o JOIN (SELECT 1) d ON o.id = d.id"},
		{name: "unnamed in an applied derived table", sql: "SELECT * FROM orders o CROSS APPLY (SELECT 1) d"},
		{name: "unnamed in a pivot-derived table", sql: "SELECT * FROM (SELECT a, b, 1 FROM orders) d PIVOT (SUM(b) FOR a IN ([1])) p"},
		{name: "unnamed in a scalar subquery derived table", sql: "SELECT (SELECT * FROM (SELECT 1) d) AS x"},
		{name: "unnamed in an EXISTS derived table", sql: "SELECT id FROM orders WHERE EXISTS (SELECT * FROM (SELECT 1) d)"},
		{name: "set operation with unnamed first operand inside a derived table", sql: "SELECT * FROM (SELECT 1 UNION SELECT 2 AS b) d"},
		{name: "set operation inside a nested derived table", sql: "SELECT * FROM (SELECT * FROM (SELECT 1 UNION SELECT 2) d) e"},
		{name: "derived table in a set-operation operand", sql: "SELECT 1 AS x UNION SELECT * FROM (SELECT 1) d"},
	}
	for _, testCase := range rejected {
		testCase := testCase
		t.Run("rejects "+testCase.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateCustomSQL(storepb.Engine_MSSQL, testCase.sql)
			require.Error(t, err, "should reject %q (%s)", testCase.sql, testCase.name)
			require.Equal(t, common.Invalid, common.ErrorCode(err))
			require.ErrorContains(t, err, "every result column needs a name")
		})
	}

	accepted := []struct {
		name string
		sql  string
	}{
		{name: "named nested derived table", sql: "SELECT * FROM (SELECT 1 AS a) d"},
		{name: "named nested inside a named outer", sql: "SELECT * FROM (SELECT * FROM (SELECT 1 AS a) d) e"},
		{name: "named column in a joined derived table", sql: "SELECT * FROM orders o JOIN (SELECT id FROM orders) d ON o.id = d.id"},
		{name: "named column in a pivot-derived table", sql: "SELECT * FROM (SELECT a, b FROM orders) d PIVOT (SUM(b) FOR a IN ([1])) p"},
		{name: "scalar subquery", sql: "SELECT (SELECT 1) AS x"},
		{name: "IN subquery with unnamed result", sql: "SELECT id FROM orders WHERE id IN (SELECT 1)"},
		{name: "EXISTS subquery", sql: "SELECT id FROM orders WHERE EXISTS (SELECT 1)"},
		{name: "set operation with named first operand inside a derived table", sql: "SELECT * FROM (SELECT 1 AS a UNION SELECT 2) d"},
		{name: "derived table alias column list", sql: "SELECT * FROM (SELECT 1) d(a)"},
		{name: "values-derived table", sql: "SELECT * FROM (VALUES (1)) AS v(x)"},
		{name: "table-valued function", sql: "SELECT * FROM dbo.fn(1) AS f"},
	}
	for _, testCase := range accepted {
		testCase := testCase
		t.Run("accepts "+testCase.name, func(t *testing.T) {
			t.Parallel()
			requireCustomSQLValid(t, storepb.Engine_MSSQL, testCase.sql)
		})
	}
}

// Every engine refuses the statement shapes the design lists: empty input, a
// script, DDL, DML and an oversized statement.
func TestValidateCustomSQLRejectsNonQueriesOnEveryEngine(t *testing.T) {
	t.Parallel()

	engines := []storepb.Engine{
		storepb.Engine_MYSQL,
		storepb.Engine_TIDB,
		storepb.Engine_MARIADB,
		storepb.Engine_OCEANBASE,
		storepb.Engine_STARROCKS,
		storepb.Engine_DORIS,
		storepb.Engine_POSTGRES,
		storepb.Engine_MSSQL,
		storepb.Engine_HIVE,
	}
	rejected := []struct {
		sql    string
		reason string
	}{
		{sql: "", reason: "empty"},
		{sql: "   ", reason: "blank"},
		{sql: "-- only a comment", reason: "no statement"},
		{sql: "SELECT 1; SELECT 2", reason: "multi-statement"},
		{sql: "INSERT INTO orders VALUES (1)", reason: "DML"},
		{sql: "UPDATE orders SET id = 1", reason: "DML"},
		{sql: "DELETE FROM orders", reason: "DML"},
		{sql: "CREATE TABLE t (id int)", reason: "DDL"},
		{sql: "DROP TABLE orders", reason: "DDL"},
		{sql: "SELECT 'unterminated", reason: "syntax error"},
	}
	for _, engine := range engines {
		for index, rejectedCase := range rejected {
			engine, rejectedCase := engine, rejectedCase
			t.Run(fmt.Sprintf("%s/rejected%d", engine, index), func(t *testing.T) {
				t.Parallel()
				requireCustomSQLInvalid(t, engine, rejectedCase.sql, rejectedCase.reason)
			})
		}
	}

	// The size limit is checked before any parser runs, so one engine is enough.
	oversized := "SELECT '" + strings.Repeat("x", maxCustomSQLBytes) + "'"
	requireCustomSQLInvalid(t, storepb.Engine_MYSQL, oversized, "above the 8 KiB limit")
}

// Dialect-specific shapes: SELECT INTO, row locking and EXPLAIN are refused where
// the parser can express them, and INTO OUTFILE is refused on StarRocks.
func TestValidateCustomSQLRejectsDialectSpecificWrites(t *testing.T) {
	t.Parallel()

	cases := []struct {
		engine storepb.Engine
		sql    string
		reason string
	}{
		{storepb.Engine_MYSQL, "SELECT * INTO newtab FROM orders", "SELECT INTO"},
		{storepb.Engine_MYSQL, "SELECT id INTO @x FROM orders", "SELECT INTO variable"},
		{storepb.Engine_MYSQL, "SELECT * FROM orders FOR UPDATE", "locking SELECT"},
		{storepb.Engine_TIDB, "SELECT * FROM orders FOR UPDATE", "locking SELECT"},
		{storepb.Engine_MYSQL, "EXPLAIN SELECT 1", "EXPLAIN"},
		{storepb.Engine_MYSQL, "TABLE orders", "TABLE statement"},
		{storepb.Engine_MYSQL, "VALUES ROW(1)", "VALUES statement"},
		{storepb.Engine_MYSQL, "CALL refresh_orders()", "procedure call"},
		{storepb.Engine_POSTGRES, "SELECT * INTO newtab FROM orders", "SELECT INTO"},
		{storepb.Engine_POSTGRES, "SELECT * FROM orders FOR UPDATE", "locking SELECT"},
		{storepb.Engine_POSTGRES, "EXPLAIN SELECT 1", "EXPLAIN"},
		{storepb.Engine_MSSQL, "SELECT * INTO newtab FROM orders", "SELECT INTO"},
		{storepb.Engine_MSSQL, "EXPLAIN SELECT 1", "EXPLAIN"},
		{storepb.Engine_STARROCKS, "EXPLAIN SELECT 1", "EXPLAIN"},
		{storepb.Engine_STARROCKS, "SELECT * FROM orders INTO OUTFILE '/tmp/out'", "INTO OUTFILE"},
		{storepb.Engine_DORIS, "EXPLAIN SELECT 1", "EXPLAIN"},
	}
	for index, testCase := range cases {
		testCase := testCase
		t.Run(fmt.Sprintf("dialect%d", index), func(t *testing.T) {
			t.Parallel()
			requireCustomSQLInvalid(t, testCase.engine, testCase.sql, testCase.reason)
		})
	}
}

// An engine this build has no parser for is refused explicitly rather than parsed
// with the wrong dialect.
func TestValidateCustomSQLRejectsUnsupportedEngines(t *testing.T) {
	t.Parallel()

	for _, engine := range []storepb.Engine{storepb.Engine_ENGINE_UNSPECIFIED, storepb.Engine(99)} {
		requireCustomSQLInvalid(t, engine, "SELECT 1", "no parser for the engine")
	}
}

// Hive has statements the other dialects lack, and they are engine-valid: LOAD DATA
// writes a table from a file and EXPLAIN describes a plan. The rule executor wraps the
// text in COUNT(*), so both are refused for being something other than a query.
func TestValidateCustomSQLRejectsHiveStatementsThatAreNotQueries(t *testing.T) {
	t.Parallel()

	for _, statement := range []string{
		"LOAD DATA INPATH '/tmp/orders' INTO TABLE orders",
		"EXPLAIN SELECT 1",
	} {
		requireCustomSQLInvalid(t, storepb.Engine_HIVE, statement, "single SELECT")
	}
}

// A semicolon that is part of the statement text — inside a string literal — is
// not a statement separator: the parser, not a text scan, decides the shape. The
// trailing-semicolon shape is already accepted by the matrix above.
func TestValidateCustomSQLKeepsSemicolonsInsideStrings(t *testing.T) {
	t.Parallel()

	requireCustomSQLValid(t, storepb.Engine_MYSQL, "SELECT id FROM orders WHERE name = ';'")
}

// ClickHouse refuses a top-level FORMAT clause: the server accepts it only at the
// end of a query, not inside the derived table the check wraps the statement in,
// so the rule would parse here and fail on every run. Query-level SETTINGS stays
// accepted: ClickHouse allows it inside that derived table.
func TestValidateCustomSQLRejectsClickHouseOutputFormat(t *testing.T) {
	t.Parallel()

	rejected := []struct {
		sql    string
		reason string
		want   string
	}{
		{sql: "SELECT 1 FORMAT JSON", reason: "FORMAT JSON", want: "FORMAT"},
		{sql: "SELECT 1 FORMAT JSONEachRow", reason: "FORMAT variant", want: "FORMAT"},
		{sql: "SELECT 1 FORMAT TabSeparated", reason: "FORMAT variant", want: "FORMAT"},
		{sql: "SELECT 1 FORMAT JSON SETTINGS max_threads = 1", reason: "FORMAT with SETTINGS", want: "FORMAT"},
		{sql: "(SELECT 1) FORMAT JSON", reason: "FORMAT after a parenthesized query", want: "FORMAT"},
		{sql: "SELECT 1 INTO OUTFILE '/tmp/out' COMPRESSION 'gzip'", reason: "INTO OUTFILE with COMPRESSION", want: "INTO OUTFILE"},
	}
	for index, testCase := range rejected {
		testCase := testCase
		t.Run(fmt.Sprintf("rejected%d", index), func(t *testing.T) {
			t.Parallel()
			err := ValidateCustomSQL(storepb.Engine_CLICKHOUSE, testCase.sql)
			require.Error(t, err, "should reject %q (%s)", testCase.sql, testCase.reason)
			require.Equal(t, common.Invalid, common.ErrorCode(err))
			require.ErrorContains(t, err, testCase.want)
		})
	}

	for index, statement := range []string{
		"SELECT 1 SETTINGS max_threads = 1",
		"SELECT 1 SETTINGS max_threads = 1, max_block_size = 10",
		"SELECT * FROM t SETTINGS max_threads = 1",
	} {
		statement := statement
		t.Run(fmt.Sprintf("accepted%d", index), func(t *testing.T) {
			t.Parallel()
			requireCustomSQLValid(t, storepb.Engine_CLICKHOUSE, statement)
		})
	}
}

// Hive's derived table cannot carry a query that brings its own parentheses, and
// a leading comment must not hide that: `-- note\n(SELECT 1)` still reaches the
// wrapper as `FROM ((SELECT 1)) dq`.
func TestValidateCustomSQLRejectsHiveLeadingParenthesisAfterComments(t *testing.T) {
	t.Parallel()

	rejected := []string{
		"(SELECT 1)",
		"  (SELECT 1)",
		"-- note\n(SELECT 1)",
		"/* note */ (SELECT 1)",
		"/* note */\n-- line\n(SELECT 1)",
		"\t-- c\r\n(SELECT 1)",
		"-- c\r(SELECT 1)",
		"/* note */-- line\n(SELECT 1)",
		"/* outer /* inner */ still */ (SELECT 1)",
	}
	for index, statement := range rejected {
		statement := statement
		t.Run(fmt.Sprintf("rejected%d", index), func(t *testing.T) {
			t.Parallel()
			err := ValidateCustomSQL(storepb.Engine_HIVE, statement)
			require.Error(t, err, "should reject %q", statement)
			require.Equal(t, common.Invalid, common.ErrorCode(err))
			require.ErrorContains(t, err, "must not start with a parenthesis")
		})
	}

	// A parenthesis inside a comment is text, not the query's first token.
	accepted := []string{
		"-- (SELECT 1)\nSELECT 1",
		"/* (SELECT 1) */ SELECT 1",
		"-- note\nSELECT 1",
		"/* note */ SELECT 1",
		"/* note */\nSELECT 1",
		"/* outer /* inner */ still */ SELECT 1",
	}
	for index, statement := range accepted {
		statement := statement
		t.Run(fmt.Sprintf("accepted%d", index), func(t *testing.T) {
			t.Parallel()
			requireCustomSQLValid(t, storepb.Engine_HIVE, statement)
		})
	}
}

// Doris reports INTO OUTFILE on the query node that owns the result — a plain
// SelectStmt, a SetOpStmt or a GroupedQuery — and its parser refuses the clause
// inside an arm. Every position is refused, mirroring StarRocks.
func TestValidateCustomSQLRejectsDorisIntoOutfile(t *testing.T) {
	t.Parallel()

	rejected := []struct {
		name string
		sql  string
	}{
		{name: "SelectStmt", sql: "SELECT * FROM orders INTO OUTFILE '/tmp/out'"},
		{name: "SelectStmt with options", sql: "SELECT * FROM orders INTO OUTFILE 's3://bucket/out' FORMAT AS PARQUET PROPERTIES ('a'='b')"},
		{name: "SetOpStmt", sql: "SELECT a FROM t1 UNION SELECT a FROM t2 INTO OUTFILE 'p'"},
		{name: "GroupedQuery", sql: "(SELECT 1 ORDER BY 1) ORDER BY 1 INTO OUTFILE 'p'"},
	}
	for _, testCase := range rejected {
		testCase := testCase
		t.Run("rejects "+testCase.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateCustomSQL(storepb.Engine_DORIS, testCase.sql)
			require.Error(t, err, "should reject %q (INTO OUTFILE on %s)", testCase.sql, testCase.name)
			require.Equal(t, common.Invalid, common.ErrorCode(err))
			require.ErrorContains(t, err, "INTO OUTFILE")
		})
	}

	for index, statement := range []string{
		"SELECT * FROM orders",
		"SELECT a FROM t1 UNION SELECT a FROM t2",
		"(SELECT 1) UNION (SELECT 2) ORDER BY 1",
		"(SELECT 1 ORDER BY 1) ORDER BY 1",
	} {
		statement := statement
		t.Run(fmt.Sprintf("accepted%d", index), func(t *testing.T) {
			t.Parallel()
			requireCustomSQLValid(t, storepb.Engine_DORIS, statement)
		})
	}
}

// SQL Server's wrapper places the user's statement as `(user SQL) dq`, so the
// clauses T-SQL refuses inside a derived table must be refused at save time: WITH,
// a bare ORDER BY, FOR over a set operation, FOR BROWSE and query hints. A
// top-level FOR XML/FOR JSON is refused too, because it returns one unnamed column
// and a derived table requires every column to have a name; a FOR inside an
// aliased scalar subquery or a named derived table has a home for its output and
// stays accepted. A legal limiting ORDER BY (TOP or OFFSET/FETCH) stays accepted.
func TestValidateCustomSQLEnforcesMSSQLDerivedTableRestrictions(t *testing.T) {
	t.Parallel()

	rejected := []struct {
		name string
		sql  string
		want string
	}{
		{name: "WITH", sql: "WITH t AS (SELECT 1 AS x) SELECT x FROM t", want: "WITH"},
		{name: "WITH over a set operation", sql: "WITH t AS (SELECT 1 AS x) SELECT x FROM t UNION SELECT 2", want: "WITH"},
		{name: "bare ORDER BY", sql: "SELECT id FROM orders ORDER BY id", want: "ORDER BY"},
		{name: "bare ORDER BY over a set operation", sql: "SELECT id FROM orders UNION SELECT id FROM invoices ORDER BY id", want: "ORDER BY"},
		{name: "FOR XML over a set operation", sql: "SELECT id FROM orders UNION SELECT id FROM invoices FOR XML PATH('')", want: "UNION/INTERSECT/EXCEPT"},
		{name: "FOR JSON over a set operation", sql: "SELECT id FROM orders UNION SELECT id FROM invoices FOR JSON PATH", want: "UNION/INTERSECT/EXCEPT"},
		{name: "top-level FOR XML", sql: "SELECT id FROM orders FOR XML PATH('')", want: "unnamed column"},
		{name: "top-level FOR JSON", sql: "SELECT id FROM orders FOR JSON PATH", want: "unnamed column"},
		{name: "top-level FOR XML with ORDER BY", sql: "SELECT id FROM orders ORDER BY id FOR XML PATH('')", want: "unnamed column"},
		{name: "FOR BROWSE", sql: "SELECT id FROM orders FOR BROWSE", want: "FOR BROWSE"},
		{name: "OPTION", sql: "SELECT id FROM orders OPTION (MAXDOP 1)", want: "OPTION"},
		{name: "nested OPTION", sql: "SELECT * FROM (SELECT id FROM orders OPTION (MAXDOP 1)) t", want: "OPTION"},
	}
	for _, testCase := range rejected {
		testCase := testCase
		t.Run("rejects "+testCase.name, func(t *testing.T) {
			t.Parallel()
			err := ValidateCustomSQL(storepb.Engine_MSSQL, testCase.sql)
			require.Error(t, err, "should reject %q (%s)", testCase.sql, testCase.name)
			require.Equal(t, common.Invalid, common.ErrorCode(err))
			require.ErrorContains(t, err, testCase.want)
		})
	}

	accepted := []struct {
		name string
		sql  string
	}{
		{name: "plain SELECT", sql: "SELECT id FROM orders"},
		{name: "TOP without ORDER BY", sql: "SELECT TOP 10 id FROM orders"},
		{name: "TOP with ORDER BY", sql: "SELECT TOP 10 id FROM orders ORDER BY id"},
		{name: "OFFSET with ORDER BY", sql: "SELECT id FROM orders ORDER BY id OFFSET 0 ROWS"},
		{name: "OFFSET/FETCH with ORDER BY", sql: "SELECT id FROM orders ORDER BY id OFFSET 0 ROWS FETCH NEXT 10 ROWS ONLY"},
		{name: "set operation", sql: "SELECT id FROM orders UNION SELECT id FROM invoices"},
		{name: "set operation with OFFSET and ORDER BY", sql: "SELECT id FROM orders UNION SELECT id FROM invoices ORDER BY id OFFSET 0 ROWS"},
		{name: "nested FOR XML in an aliased scalar subquery", sql: "SELECT (SELECT id FROM orders FOR XML PATH('')) AS xml"},
		{name: "nested FOR JSON in an aliased scalar subquery", sql: "SELECT (SELECT id FROM orders FOR JSON PATH) AS doc"},
		{name: "nested ORDER BY with FOR XML in an aliased scalar subquery", sql: "SELECT (SELECT id FROM orders ORDER BY id FOR XML PATH('')) AS xml"},
		{name: "FOR XML in a named derived table", sql: "SELECT x.n FROM (SELECT id FROM orders FOR XML PATH('')) x(n)"},
		{name: "scalar subquery with limiting ORDER BY", sql: "SELECT (SELECT TOP 1 id FROM orders ORDER BY id) AS first_id"},
		{name: "derived table with limiting ORDER BY", sql: "SELECT * FROM (SELECT TOP 5 id FROM orders ORDER BY id) t"},
	}
	for _, testCase := range accepted {
		testCase := testCase
		t.Run("accepts "+testCase.name, func(t *testing.T) {
			t.Parallel()
			requireCustomSQLValid(t, storepb.Engine_MSSQL, testCase.sql)
		})
	}
}

// The accepted-values query is embedded as a derived table too, so
// validateMSSQLDerivedQuery shares the custom-SQL rule and keeps accepting the
// limiting ORDER BY that T-SQL allows in a derived table.
func TestValidateMSSQLDerivedQueryMatchesCustomSQLRule(t *testing.T) {
	t.Parallel()

	accepted := []string{
		"SELECT name FROM orders",
		"SELECT TOP 10 name FROM orders ORDER BY name",
		"SELECT name FROM orders ORDER BY name OFFSET 0 ROWS",
		"SELECT name FROM orders ORDER BY name OFFSET 0 ROWS FETCH NEXT 10 ROWS ONLY",
	}
	for index, statement := range accepted {
		statement := statement
		t.Run(fmt.Sprintf("accepted%d", index), func(t *testing.T) {
			t.Parallel()
			require.NoError(t, validateMSSQLDerivedQuery(statement), "should accept %q", statement)
		})
	}

	rejected := []string{
		"WITH t AS (SELECT name FROM orders) SELECT name FROM t",
		"SELECT name FROM orders ORDER BY name",
		"SELECT name FROM orders OPTION (MAXDOP 1)",
		"SELECT name FROM orders FOR BROWSE",
		"SELECT name FROM orders FOR XML PATH('')",
		"SELECT name FROM orders UNION SELECT name FROM invoices FOR XML PATH('')",
	}
	for index, statement := range rejected {
		statement := statement
		t.Run(fmt.Sprintf("rejected%d", index), func(t *testing.T) {
			t.Parallel()
			err := validateMSSQLDerivedQuery(statement)
			require.Error(t, err, "should reject %q", statement)
			require.Equal(t, common.Invalid, common.ErrorCode(err))
		})
	}
}

// The accepted-values query source goes through ValidateCustomSQL and the
// derived-table rule; a legal limiting ORDER BY on SQL Server stays accepted end
// to end, while a bare ORDER BY is refused.
func TestValidateAcceptedValuesQueryOnMSSQLAcceptsLimitingOrderBy(t *testing.T) {
	t.Parallel()

	query := func(sql string) *storepb.AcceptedValuesQuery {
		return &storepb.AcceptedValuesQuery{Sql: sql, ValueColumn: "name"}
	}
	require.NoError(t, validateAcceptedValuesQuery(storepb.Engine_MSSQL, query("SELECT TOP 10 name FROM orders ORDER BY name")))
	require.NoError(t, validateAcceptedValuesQuery(storepb.Engine_MSSQL, query("SELECT name FROM orders ORDER BY name OFFSET 0 ROWS FETCH NEXT 10 ROWS ONLY")))

	err := validateAcceptedValuesQuery(storepb.Engine_MSSQL, query("SELECT name FROM orders ORDER BY name"))
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
}

// The accepted-values query source is embedded as a derived table as well, so an
// unnamed result column in a nested derived table is refused there too.
func TestValidateAcceptedValuesQueryOnMSSQLRejectsUnnamedNestedDerivedTable(t *testing.T) {
	t.Parallel()

	query := func(sql string) *storepb.AcceptedValuesQuery {
		return &storepb.AcceptedValuesQuery{Sql: sql, ValueColumn: "name"}
	}
	require.NoError(t, validateAcceptedValuesQuery(storepb.Engine_MSSQL, query("SELECT name FROM (SELECT 1 AS name) d")))

	err := validateAcceptedValuesQuery(storepb.Engine_MSSQL, query("SELECT name FROM (SELECT 1) d"))
	require.Error(t, err)
	require.Equal(t, common.Invalid, common.ErrorCode(err))
	require.ErrorContains(t, err, "every result column needs a name")
}
