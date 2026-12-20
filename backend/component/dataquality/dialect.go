package dataquality

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// Dialect is everything the compiler needs to know about the target engine's
// SQL surface. Keeping it an interface is what makes one rule definition compile
// to each engine's own syntax without a per-type switch on the engine.
type Dialect interface {
	// Name is the dialect's identifier, for error messages.
	Name() string
	// QuoteIdentifier quotes one identifier, escaping its quote character.
	QuoteIdentifier(identifier string) string
	// Bind renders the text that stands for one value in a statement: the engine's
	// placeholder for the n-th (1-based) argument, or the value itself when the
	// engine has no bind variables. The second result reports which, because only
	// a bound value is collected for the driver.
	Bind(n int, value any) (text string, literal bool)
	// BindsByPosition reports whether arguments bind in the order they appear (?)
	// rather than by an explicit number ($n / @pN). It orders the collected
	// arguments; a dialect that binds nothing collects none.
	BindsByPosition() bool
	// QuoteTable renders the table a target names, qualified as the engine
	// expects.
	QuoteTable(target ResolvedTarget) (string, error)
	// SupportsRegex reports whether the engine has a regular-expression operator
	// the compiler can emit. MSSQL does not.
	SupportsRegex() bool
	// LengthExpr returns the expression for a string's character length.
	LengthExpr(column string) string
	// LimitClause renders a row limit for a SELECT.
	LimitClause(n int) string
	// BoundedRelation renders a from-operand that reads at most maxRows rows of the
	// relation the filter selects. The filter moves inside the derived relation:
	// bounding the table first and filtering afterwards would sample the wrong rows
	// whenever the filter is selective. columns is the target's registry column
	// list: ClickHouse names them explicitly because its SELECT * omits MATERIALIZED
	// and ALIAS columns, and the other dialects ignore it and keep SELECT *.
	BoundedRelation(table, where string, maxRows int64, columns []string) (string, error)
	// SampledRelation renders a from-operand that reads approximately percent of
	// the table with the engine's own sampling clause. An engine without one
	// returns an error, and the rule is refused at save time.
	SampledRelation(table string, percent float64) (string, error)
	// SupportsTableSample reports whether SampledRelation can render anything.
	SupportsTableSample() bool
}

// DialectFor returns the dialect for an engine, and an error for an engine this
// build cannot compile for.
func DialectFor(engine storepb.Engine) (Dialect, error) {
	switch engine {
	case storepb.Engine_MYSQL, storepb.Engine_TIDB, storepb.Engine_MARIADB,
		storepb.Engine_OCEANBASE, storepb.Engine_STARROCKS, storepb.Engine_DORIS:
		return mysqlDialect{engine: engine}, nil
	case storepb.Engine_POSTGRES:
		return postgresDialect{}, nil
	case storepb.Engine_MSSQL:
		return mssqlDialect{}, nil
	case storepb.Engine_CLICKHOUSE:
		return clickhouseDialect{}, nil
	case storepb.Engine_HIVE:
		return hiveDialect{}, nil
	case storepb.Engine_ENGINE_UNSPECIFIED:
		return nil, errors.New("the target instance has no engine")
	default:
		return nil, errors.Errorf("no data quality dialect for engine %s", engine)
	}
}

// selectColumns renders the SELECT list of a derived relation over a target table.
// ClickHouse's SELECT * omits MATERIALIZED and ALIAS columns, so a derived relation
// whose columns the outer statement reads must name every registry column; the
// other engines keep SELECT *.
func selectColumns(dialect Dialect, columns []string) string {
	if _, clickhouse := dialect.(clickhouseDialect); clickhouse && len(columns) > 0 {
		quoted := make([]string, 0, len(columns))
		for _, column := range columns {
			quoted = append(quoted, dialect.QuoteIdentifier(column))
		}
		return strings.Join(quoted, ", ")
	}
	return "*"
}

// mysqlDialect covers the MySQL wire family (MySQL, TiDB, MariaDB, OceanBase) and
// StarRocks/Doris, which share backtick quoting, `?` placeholders, LIMIT and
// REGEXP.
type mysqlDialect struct {
	engine storepb.Engine
}

func (d mysqlDialect) Name() string { return d.engine.String() }

func (mysqlDialect) QuoteIdentifier(identifier string) string {
	return "`" + strings.ReplaceAll(identifier, "`", "``") + "`"
}

func (mysqlDialect) Bind(_ int, _ any) (string, bool) { return "?", false }

// BindsByPosition is true: the MySQL family reads its arguments in the order their
// placeholders appear.
func (mysqlDialect) BindsByPosition() bool { return true }

// QuoteTable renders `database`.`table`. The MySQL family has no schema segment,
// so a non-empty schema is the caller's error rather than something to silently
// drop: it means the target was resolved for the wrong engine.
func (d mysqlDialect) QuoteTable(target ResolvedTarget) (string, error) {
	if target.Schema != "" {
		return "", errors.Errorf("engine %s has no schema segment for target %q", d.Name(), target.GUID)
	}
	if target.Database == "" || target.Table == "" {
		return "", errors.New("the target database and table names are required")
	}
	return d.QuoteIdentifier(target.Database) + "." + d.QuoteIdentifier(target.Table), nil
}

func (mysqlDialect) SupportsRegex() bool { return true }

func (mysqlDialect) LengthExpr(column string) string {
	return "CHAR_LENGTH(" + column + ")"
}

func (mysqlDialect) LimitClause(n int) string { return fmt.Sprintf("LIMIT %d", n) }

// postgresDialect is PostgreSQL, with double-quoted identifiers, $n placeholders,
// `~` for regular expressions and LIMIT.
type postgresDialect struct{}

func (postgresDialect) Name() string { return "POSTGRES" }

func (postgresDialect) QuoteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

func (postgresDialect) Bind(n int, _ any) (string, bool) { return fmt.Sprintf("$%d", n), false }

// BindsByPosition is false: PostgreSQL numbers its arguments in the statement.
func (postgresDialect) BindsByPosition() bool { return false }

// QuoteTable renders "schema"."table". The connection already selects the
// database, so a database segment is not part of the SQL.
func (d postgresDialect) QuoteTable(target ResolvedTarget) (string, error) {
	if target.Schema == "" || target.Table == "" {
		return "", errors.New("the target schema and table names are required")
	}
	return d.QuoteIdentifier(target.Schema) + "." + d.QuoteIdentifier(target.Table), nil
}

func (postgresDialect) SupportsRegex() bool { return true }

func (postgresDialect) LengthExpr(column string) string { return "CHAR_LENGTH(" + column + ")" }

func (postgresDialect) LimitClause(n int) string { return fmt.Sprintf("LIMIT %d", n) }

// mssqlDialect is T-SQL: [bracketed] identifiers, @pN placeholders and TOP/OFFSET
// FETCH for limits. It has no regular-expression operator, so regex rules are
// rejected at validation time.
type mssqlDialect struct{}

func (mssqlDialect) Name() string { return "MSSQL" }

func (mssqlDialect) QuoteIdentifier(identifier string) string {
	return "[" + strings.ReplaceAll(identifier, "]", "]]") + "]"
}

func (mssqlDialect) Bind(n int, _ any) (string, bool) { return fmt.Sprintf("@p%d", n), false }

// BindsByPosition is false: T-SQL numbers its arguments in the statement.
func (mssqlDialect) BindsByPosition() bool { return false }

// QuoteTable renders [schema].[table]. The connection selects the database.
func (d mssqlDialect) QuoteTable(target ResolvedTarget) (string, error) {
	if target.Schema == "" || target.Table == "" {
		return "", errors.New("the target schema and table names are required")
	}
	return d.QuoteIdentifier(target.Schema) + "." + d.QuoteIdentifier(target.Table), nil
}

func (mssqlDialect) SupportsRegex() bool { return false }

func (mssqlDialect) LengthExpr(column string) string { return "LEN(" + column + ")" }

// LimitClause is only valid in a query that already has an ORDER BY, so the
// compiler emits ORDER BY (SELECT NULL) before it where it needs a bounded
// result. The clause itself stays a suffix.
func (mssqlDialect) LimitClause(n int) string {
	return fmt.Sprintf("OFFSET 0 ROWS FETCH NEXT %d ROWS ONLY", n)
}

// formatSamplePercent renders a sampling percentage without an exponent so every
// engine's parser accepts the literal.
func formatSamplePercent(percent float64) string {
	return strconv.FormatFloat(percent, 'f', -1, 64)
}

// BoundedRelation renders a bounded derived relation. MySQL and its family accept
// LIMIT in a derived table's own SELECT, and materializing it keeps the read
// bounded to maxRows rows.
func (mysqlDialect) BoundedRelation(table, where string, maxRows int64, _ []string) (string, error) {
	if maxRows <= 0 {
		return "", errors.New("the sample row limit must be positive")
	}
	return "(SELECT * FROM " + table + where + " LIMIT " + strconv.FormatInt(maxRows, 10) + ") dq", nil
}

// SampledRelation refuses every MySQL-wire engine. MySQL, TiDB, MariaDB and
// OceanBase have no query-level sampling clause at all. Doris and StarRocks do
// have TABLESAMPLE, but it samples tablets: while tablet row-count statistics are
// missing (right after a load, which is exactly when a partition window is
// interesting) Doris reads every row and still reports the statement as a sample,
// and its statement cache can keep serving that full scan for a byte-stable rule
// query. A rule that silently reads everything while recording sampled=true would
// break the one promise sampling makes, so none of them offers a percentage.
func (d mysqlDialect) SampledRelation(_ string, _ float64) (string, error) {
	return "", errors.Errorf("engine %s has no table sampling clause", d.Name())
}

// SupportsTableSample is false for every MySQL-wire engine this build serves.
func (mysqlDialect) SupportsTableSample() bool { return false }

// BoundedRelation renders a bounded derived relation; PostgreSQL takes LIMIT in
// the derived SELECT.
func (postgresDialect) BoundedRelation(table, where string, maxRows int64, _ []string) (string, error) {
	if maxRows <= 0 {
		return "", errors.New("the sample row limit must be positive")
	}
	return "(SELECT * FROM " + table + where + " LIMIT " + strconv.FormatInt(maxRows, 10) + ") dq", nil
}

// SampledRelation uses PostgreSQL's TABLESAMPLE SYSTEM clause, which samples
// physical blocks and is therefore cheapest on large tables. The zone between the
// two ends of the sample is approximate by definition.
func (postgresDialect) SampledRelation(table string, percent float64) (string, error) {
	return table + " TABLESAMPLE SYSTEM (" + formatSamplePercent(percent) + ")", nil
}

// SupportsTableSample is always true for PostgreSQL.
func (postgresDialect) SupportsTableSample() bool { return true }

// BoundedRelation renders a bounded derived relation. T-SQL writes the bound as
// TOP inside the derived SELECT.
func (mssqlDialect) BoundedRelation(table, where string, maxRows int64, _ []string) (string, error) {
	if maxRows <= 0 {
		return "", errors.New("the sample row limit must be positive")
	}
	return "(SELECT TOP (" + strconv.FormatInt(maxRows, 10) + ") * FROM " + table + where + ") dq", nil
}

// SampledRelation uses SQL Server's TABLESAMPLE clause with an approximate
// percentage of pages.
func (mssqlDialect) SampledRelation(table string, percent float64) (string, error) {
	return table + " TABLESAMPLE (" + formatSamplePercent(percent) + " PERCENT)", nil
}

// SupportsTableSample is always true for SQL Server.
func (mssqlDialect) SupportsTableSample() bool { return true }

// clickhouseDialect is ClickHouse: backtick identifiers, `?` placeholders
// interpolated by the client, LIMIT, and `match()` for regular expressions.
// A plain aggregate over zero rows answers with the column type's default for a
// non-Nullable column, so the compiler's empty-safe aggregate names the *OrNull
// combinators; the LEFT JOIN's unmatched parent key does the same, which is why
// referential rules use NOT EXISTS here.
//
// The placeholder is `?` because the compiler produces positional arguments and
// clickhouse-go substitutes each one into the statement text before sending it
// (it does not use a server-side prepare). The one constraint that follows: a
// statement's own text must not contain a bare `?`, so a literal question mark
// has to be bound as an argument rather than written into the SQL.
type clickhouseDialect struct{}

func (clickhouseDialect) Name() string { return "CLICKHOUSE" }

func (clickhouseDialect) QuoteIdentifier(identifier string) string {
	return "`" + strings.ReplaceAll(identifier, "`", "``") + "`"
}

func (clickhouseDialect) Bind(_ int, _ any) (string, bool) { return "?", false }

// BindsByPosition is true: ClickHouse reads its arguments in the order their
// placeholders appear.
func (clickhouseDialect) BindsByPosition() bool { return true }

// QuoteTable renders `database`.`table`. ClickHouse has no schema segment, so a
// non-empty schema is the caller's error rather than something to silently drop:
// it means the target was resolved for the wrong engine.
func (d clickhouseDialect) QuoteTable(target ResolvedTarget) (string, error) {
	if target.Schema != "" {
		return "", errors.Errorf("engine %s has no schema segment for target %q", d.Name(), target.GUID)
	}
	if target.Database == "" || target.Table == "" {
		return "", errors.New("the target database and table names are required")
	}
	return d.QuoteIdentifier(target.Database) + "." + d.QuoteIdentifier(target.Table), nil
}

// SupportsRegex is true: ClickHouse spells the operator `match(column, pattern)`,
// which the compiler emits for this dialect.
func (clickhouseDialect) SupportsRegex() bool { return true }

// LengthExpr renders lengthUTF8 rather than length: length() counts bytes, and
// this interface promises characters, so a non-ASCII value would be measured
// against the wrong bound without any error. FixedString reports its width either
// way.
func (clickhouseDialect) LengthExpr(column string) string {
	return "lengthUTF8(" + column + ")"
}

func (clickhouseDialect) LimitClause(n int) string { return fmt.Sprintf("LIMIT %d", n) }

// BoundedRelation renders a bounded derived relation; ClickHouse takes LIMIT in
// the derived SELECT. The SELECT list names the target's columns explicitly:
// ClickHouse's SELECT * omits MATERIALIZED and ALIAS columns, so a rule over a
// generated column would fail when the outer statement reads it.
func (d clickhouseDialect) BoundedRelation(table, where string, maxRows int64, columns []string) (string, error) {
	if maxRows <= 0 {
		return "", errors.New("the sample row limit must be positive")
	}
	return "(SELECT " + selectColumns(d, columns) + " FROM " + table + where + " LIMIT " + strconv.FormatInt(maxRows, 10) + ") dq", nil
}

// SampledRelation refuses ClickHouse. `SAMPLE` needs the table to declare SAMPLE
// BY, is a granule-level approximation rather than a row sample, and cannot be
// attached to a subquery — so a rule that reported sampled=true could be reading
// every row. A bounded read is the honest substitute.
func (clickhouseDialect) SampledRelation(_ string, _ float64) (string, error) {
	return "", errors.New("engine CLICKHOUSE has no statement-level sampling clause")
}

// SupportsTableSample is false because SAMPLE requires a per-table SAMPLE BY
// clause that no rule can assume.
func (clickhouseDialect) SupportsTableSample() bool { return false }

// hiveDialect is HiveQL. It quotes with backticks and addresses a table as
// `database`.`table`, and it is the one dialect with no bind variables: HiveServer2
// fills none, so every value is written into the statement text and the argument
// list stays empty.
type hiveDialect struct{}

func (hiveDialect) Name() string { return "HIVE" }

func (hiveDialect) QuoteIdentifier(identifier string) string {
	return "`" + strings.ReplaceAll(identifier, "`", "``") + "`"
}

// Bind renders the value itself: a statement reaches the server with its literals in
// place.
func (hiveDialect) Bind(_ int, value any) (string, bool) { return hiveLiteral(value), true }

// BindsByPosition is false. Hive binds nothing, so no argument is collected and the
// answer orders an empty list.
func (hiveDialect) BindsByPosition() bool { return false }

// QuoteTable renders `database`.`table`. Hive has no schema level between a database
// and its objects, so a non-empty schema means the target was resolved for the wrong
// engine.
func (d hiveDialect) QuoteTable(target ResolvedTarget) (string, error) {
	if target.Schema != "" {
		return "", errors.Errorf("engine %s has no schema segment for target %q", d.Name(), target.GUID)
	}
	if target.Database == "" || target.Table == "" {
		return "", errors.New("the target database and table names are required")
	}
	return d.QuoteIdentifier(target.Database) + "." + d.QuoteIdentifier(target.Table), nil
}

func (hiveDialect) SupportsRegex() bool { return true }

func (hiveDialect) LengthExpr(column string) string { return "LENGTH(" + column + ")" }

func (hiveDialect) LimitClause(n int) string { return fmt.Sprintf("LIMIT %d", n) }

// BoundedRelation renders a bounded derived relation; Hive takes LIMIT in the
// derived SELECT.
func (hiveDialect) BoundedRelation(table, where string, maxRows int64, _ []string) (string, error) {
	if maxRows <= 0 {
		return "", errors.New("the sample row limit must be positive")
	}
	return "(SELECT * FROM " + table + where + " LIMIT " + strconv.FormatInt(maxRows, 10) + ") dq", nil
}

// SampledRelation refuses every percentage. Hive's TABLESAMPLE names a bucket
// fraction (`TABLESAMPLE(BUCKET n OUT OF m ON col)`), not a share of the rows: its
// percentage form is rejected unless the table is bucketed, so a rule that recorded
// sampled=true would have read a different number of rows than it promised.
func (hiveDialect) SampledRelation(_ string, _ float64) (string, error) {
	return "", errors.New("Hive has no percentage table sample; use a row limit")
}

// SupportsTableSample is false: a bucket fraction cannot express a percentage.
func (hiveDialect) SupportsTableSample() bool { return false }

// hiveLiteral renders one value as HiveQL. Only the kinds compileValueArg and
// convertFilterValue produce reach it — a number, a boolean and the two strings — and
// the fallback quotes anything else rather than dropping it.
func hiveLiteral(value any) string {
	switch typed := value.(type) {
	case int64:
		return strconv.FormatInt(typed, 10)
	case float64:
		return formatSamplePercent(typed)
	case bool:
		if typed {
			return "TRUE"
		}
		return "FALSE"
	case string:
		return hiveStringLiteral(typed)
	default:
		return hiveStringLiteral(fmt.Sprint(typed))
	}
}

// hiveStringLiteral quotes one string for HiveQL. The quote and the backslash are
// both escaped: the lexer reads a backslash inside a quoted string as an escape
// character, so an unescaped one swallows the character after it — a filter value
// holding a Windows path or a regular-expression class arrived with its backslashes
// eaten. The quote is written as \' rather than doubled because doubling does not
// round-trip here: Hive drops the first of the two quotes instead of collapsing them
// into one, so a value holding it's arrives as its, while the backslash form keeps both
// the quote and the character after it. Measured on 4.0.1.
func hiveStringLiteral(value string) string {
	var builder strings.Builder
	builder.Grow(len(value) + 2)
	_ = builder.WriteByte('\'')
	for index := 0; index < len(value); index++ {
		character := value[index]
		if character == '\'' || character == '\\' {
			_ = builder.WriteByte('\\')
		}
		_ = builder.WriteByte(character)
	}
	_ = builder.WriteByte('\'')
	return builder.String()
}
