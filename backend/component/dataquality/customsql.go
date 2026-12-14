package dataquality

import (
	"fmt"
	"reflect"
	"strings"

	clickhouseparser "github.com/bytebase/omni/clickhouse/parser"
	dorisast "github.com/bytebase/omni/doris/ast"
	dorisparser "github.com/bytebase/omni/doris/parser"
	hiveparser "github.com/bytebase/omni/hive/parser"
	omnimssql "github.com/bytebase/omni/mssql"
	mssqlast "github.com/bytebase/omni/mssql/ast"
	mysqlast "github.com/bytebase/omni/mysql/ast"
	mysqlparser "github.com/bytebase/omni/mysql/parser"
	omnipg "github.com/bytebase/omni/pg"
	pgast "github.com/bytebase/omni/pg/ast"
	starrocksast "github.com/bytebase/omni/starrocks/ast"
	starrocksparser "github.com/bytebase/omni/starrocks/parser"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// maxCustomSQLBytes bounds a custom SQL definition. It mirrors the compiler's
// limit (8 KiB, the design's storage limit) so a statement accepted here is not
// then refused for its length.
const maxCustomSQLBytes = compileMaxCustomSQLLength

// ValidateCustomSQL is the save/dry-run check for a custom-SQL rule (design §6.7):
// the text is non-empty, within the size limit, parses with the target engine's
// own omni parser, is exactly one statement, and that statement is a read-only
// query (SELECT, WITH ... SELECT, or the dialect's equivalent query node).
//
// Rejected by construction rather than by text matching: multi-statement scripts,
// EXPLAIN, DDL, DML, procedure calls, SELECT ... INTO and row-locking SELECTs. The
// statement is never rewritten here; the executor wraps it in COUNT(*) and the
// read-only transaction decides the rest.
//
// A time variable is rendered as a quoted literal for the parse only. That proves
// the statement is still one read-only query with the variable in place, and it
// refuses a variable written inside a string literal, which would otherwise become
// a placeholder surrounded by quotes.
func ValidateCustomSQL(engine storepb.Engine, sql string) error {
	statement := strings.TrimSpace(sql)
	if statement == "" {
		return invalidConfig("custom SQL is required")
	}
	if len(statement) > maxCustomSQLBytes {
		return invalidConfig("custom SQL must be at most %d bytes, got %d", maxCustomSQLBytes, len(statement))
	}
	parseable, err := customSQLForParsing(statement)
	if err != nil {
		return err
	}

	switch engine {
	case storepb.Engine_MYSQL, storepb.Engine_TIDB, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE:
		return validateMySQLCustomSQL(parseable)
	case storepb.Engine_POSTGRES:
		return validatePostgresCustomSQL(parseable)
	case storepb.Engine_MSSQL:
		return validateMSSQLCustomSQL(parseable)
	case storepb.Engine_STARROCKS:
		return validateStarRocksCustomSQL(parseable)
	case storepb.Engine_DORIS:
		return validateDorisCustomSQL(parseable)
	case storepb.Engine_CLICKHOUSE:
		return validateClickHouseCustomSQL(parseable)
	case storepb.Engine_HIVE:
		return validateHiveCustomSQL(parseable)
	case storepb.Engine_ENGINE_UNSPECIFIED:
		return invalidConfig("the target instance has no engine, so its custom SQL cannot be parsed")
	default:
		return invalidConfig("engine %s has no custom SQL parser", engine)
	}
}

// validateClickHouseCustomSQL parses with omni's ClickHouse parser and accepts
// exactly one read-only query.
//
// "Read-only" is the parser's query node, not the statement's verb: an
// INSERT ... SELECT or a CREATE ... AS SELECT is a different node and is refused
// there. A SELECT ... INTO OUTFILE does parse as a query, so its output clause is
// checked separately — the server would write a file rather than return a count.
//
// The two ways ClickHouse asks for a substituted value are refused too. A
// {name:Type} query parameter is a node in the parsed statement; a literal `?` is
// whatever the grammar could not read, because `cond ? a : b` is ClickHouse's
// ternary operator and does parse. A check runs its statement with no bound values
// at all (the compiled statement carries an empty argument list), so either form
// fails on every run: the parameter as Code 456 "Substitution `v` is not set", the
// placeholder as the server's syntax error Code 62. The ternary is not refused: the
// driver's bind step returns a statement carrying no arguments unchanged, and the
// server executes the ternary.
func validateClickHouseCustomSQL(statement string) (err error) {
	// omni's lexers panic on a few malformed inputs (see
	// .agents/docs/omni-upstream-defects.md); a save must fail cleanly rather than
	// take the request goroutine down.
	defer func() {
		if recovered := recover(); recovered != nil {
			err = invalidConfig("the ClickHouse SQL parser failed on this statement: %v", recovered)
		}
	}()

	list, parseErr := clickhouseparser.Parse(statement)
	if parseErr != nil {
		// The parser accepts the ternary operator, so a `?` it rejected is the
		// driver's placeholder. Naming that contract is more useful than the
		// syntax error it produces; without a `?` the parse error is the answer.
		if containsClickHouseQuestionMark(statement) {
			return invalidConfig("custom SQL must not contain a literal ?: the ClickHouse driver reads it as a client-side placeholder, so the statement fails on every run; write the value into the statement itself")
		}
		return invalidConfig("custom SQL does not parse as ClickHouse SQL: %v", parseErr)
	}
	if len(list) != 1 {
		return invalidConfig("custom SQL must be exactly one statement, got %d", len(list))
	}
	query, ok := list[0].(*clickhouseparser.SelectUnionStmt)
	if !ok {
		return invalidConfig("custom SQL must be a single SELECT or WITH ... SELECT, got %s", clickhouseStatementName(list[0]))
	}
	if query.Output != nil && query.Output.Outfile != "" {
		return invalidConfig("custom SQL must not write its result: SELECT ... INTO OUTFILE is not allowed")
	}
	if param := firstClickHouseQueryParam(query); param != nil {
		return invalidConfig("custom SQL must not use the ClickHouse query parameter %s: a check binds no values, so ClickHouse cannot substitute it and the statement fails on every run; write the value into the statement itself, as in WHERE status = 'paid'", clickhouseParamText(statement, param))
	}
	return nil
}

// clickhouseStatementName names a statement in an error message, without the
// package qualifier the Go type name carries.
func clickhouseStatementName(statement clickhouseparser.Statement) string {
	return strings.TrimPrefix(fmt.Sprintf("%T", statement), "*parser.")
}

// containsClickHouseQuestionMark reports whether a `?` appears in the statement text
// outside a string literal, a quoted identifier and a comment, where only the lexer
// can tell text from syntax. ClickHouse's `? :` ternary operator is such a `?`, so
// this answers only after the parser has failed: a `?` the grammar could not read is
// one the driver would bind as a client-side placeholder.
func containsClickHouseQuestionMark(statement string) bool {
	lexer := clickhouseparser.NewLexer(statement)
	for {
		token := lexer.NextToken()
		if token.Type == clickhouseparser.TokQuestion {
			return true
		}
		if token.Type == clickhouseparser.TokEOF || token.Type == clickhouseparser.TokIllegal {
			// A lexical error is reported by the parse, with its own position.
			return false
		}
	}
}

// firstClickHouseQueryParam returns the first query parameter under a parsed
// statement, or nil. omni's ClickHouse parser exposes no walk visitor, so this
// reflects over the node structs instead of restating their inventory. The AST
// holds pointers, slices and structs only; an unexported field is a source span
// and holds no child, which is why skipping it loses nothing.
func firstClickHouseQueryParam(node clickhouseparser.Node) *clickhouseparser.ParamExpr {
	var param *clickhouseparser.ParamExpr
	var walk func(value reflect.Value)
	walk = func(value reflect.Value) {
		if param != nil {
			return
		}
		switch value.Kind() {
		case reflect.Interface, reflect.Pointer:
			if value.IsNil() {
				return
			}
			if found, ok := value.Interface().(*clickhouseparser.ParamExpr); ok {
				param = found
				return
			}
			walk(value.Elem())
		case reflect.Slice, reflect.Array:
			for index := 0; index < value.Len(); index++ {
				walk(value.Index(index))
			}
		case reflect.Struct:
			for index := 0; index < value.NumField(); index++ {
				if field := value.Field(index); field.CanInterface() {
					walk(field)
				}
			}
		default:
		}
	}
	walk(reflect.ValueOf(node))
	return param
}

// clickhouseParamText renders a query parameter exactly as it was written.
func clickhouseParamText(statement string, param *clickhouseparser.ParamExpr) string {
	return statement[param.StartPos():param.EndPos()]
}

// validateMySQLCustomSQL parses with omni's MySQL parser, which also covers TiDB,
// MariaDB, OceanBase and (by their own registrations) StarRocks/Doris.
func validateMySQLCustomSQL(statement string) (err error) {
	// omni's lexers panic on a few malformed inputs (an unterminated executable
	// comment is the known one, see .agents/docs/omni-upstream-defects.md); a save
	// must fail cleanly rather than take the request goroutine down.
	defer func() {
		if recovered := recover(); recovered != nil {
			err = invalidConfig("the MySQL SQL parser failed on this statement: %v", recovered)
		}
	}()

	list, parseErr := mysqlparser.Parse(statement)
	if parseErr != nil {
		return invalidConfig("custom SQL does not parse as MySQL SQL: %v", parseErr)
	}
	count := 0
	if list != nil {
		count = list.Len()
	}
	if count != 1 {
		return invalidConfig("custom SQL must be exactly one statement, got %d", count)
	}
	selectStmt, ok := list.Items[0].(*mysqlast.SelectStmt)
	if !ok {
		return invalidConfig("custom SQL must be a single SELECT or WITH ... SELECT, got %s", mysqlStatementName(list.Items[0]))
	}
	// A bare TABLE or VALUES statement is a query primary: this pin parses it into a
	// SelectStmt carrying it, where the previous one returned a statement node of its
	// own. The bare form has no select list, so it stays refused. The same primary as
	// one arm of a set operation is accepted, because that is a read-only query.
	if selectStmt.TableSource != nil {
		return invalidConfig("custom SQL must be a single SELECT or WITH ... SELECT, got TABLE")
	}
	if selectStmt.ValuesSource != nil {
		return invalidConfig("custom SQL must be a single SELECT or WITH ... SELECT, got VALUES")
	}
	if selectStmt.Into != nil {
		return invalidConfig("custom SQL must not write its result: SELECT ... INTO is not allowed")
	}
	if selectStmt.ForUpdate != nil {
		return invalidConfig("custom SQL must be read-only: SELECT ... FOR UPDATE/SHARE is not allowed")
	}
	return nil
}

// validatePostgresCustomSQL parses with omni's PostgreSQL parser. PostgreSQL
// represents a WITH query and a set operation as a SelectStmt, so one node covers
// every accepted shape; TABLE/VALUES also arrive as SelectStmt and are accepted as
// read-only queries.
func validatePostgresCustomSQL(statement string) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = invalidConfig("the PostgreSQL SQL parser failed on this statement: %v", recovered)
		}
	}()

	statements, parseErr := omnipg.Parse(statement)
	if parseErr != nil {
		return invalidConfig("custom SQL does not parse as PostgreSQL SQL: %v", parseErr)
	}
	count := 0
	var only pgast.Node
	for _, statement := range statements {
		if statement.Empty() {
			continue
		}
		only = statement.AST
		count++
	}
	if count != 1 {
		return invalidConfig("custom SQL must be exactly one statement, got %d", count)
	}
	switch stmt := only.(type) {
	case *pgast.SelectStmt:
		if stmt.IntoClause != nil {
			return invalidConfig("custom SQL must not write its result: SELECT ... INTO is not allowed")
		}
		if stmt.LockingClause != nil {
			return invalidConfig("custom SQL must be read-only: locking SELECTs are not allowed")
		}
		return nil
	case *pgast.CreateTableAsStmt:
		if stmt.IsSelectInto {
			return invalidConfig("custom SQL must not write its result: SELECT ... INTO is not allowed")
		}
		return invalidConfig("custom SQL must be a single SELECT or WITH ... SELECT, got CREATE TABLE AS")
	default:
		return invalidConfig("custom SQL must be a single SELECT or WITH ... SELECT")
	}
}

// validateMSSQLCustomSQL parses with omni's T-SQL parser. GO batch separators are
// not statements; a script that is one SELECT plus GO is still one statement.
func validateMSSQLCustomSQL(statement string) (err error) {
	selectStmt, err := mssqlSelectStatement(statement)
	if err != nil {
		return err
	}
	if selectStmt.IntoTable != nil {
		return invalidConfig("custom SQL must not write its result: SELECT ... INTO is not allowed")
	}
	return nil
}

// mssqlSelectStatement parses one T-SQL statement and returns its SELECT node.
// GO batch separators do not count; every parse/panic is reported as an
// invalid definition rather than escaping as a runtime failure.
func mssqlSelectStatement(statement string) (selectStmt *mssqlast.SelectStmt, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			selectStmt = nil
			err = invalidConfig("the MSSQL SQL parser failed on this statement: %v", recovered)
		}
	}()

	statements, parseErr := omnimssql.Parse(statement)
	if parseErr != nil {
		return nil, invalidConfig("custom SQL does not parse as MSSQL SQL: %v", parseErr)
	}
	count := 0
	var only mssqlast.Node
	for _, parsed := range statements {
		if parsed.Empty() {
			continue
		}
		if _, isBatchSeparator := parsed.AST.(*mssqlast.GoStmt); isBatchSeparator {
			continue
		}
		only = parsed.AST
		count++
	}
	if count != 1 {
		return nil, invalidConfig("custom SQL must be exactly one statement, got %d", count)
	}
	selectStmt, ok := only.(*mssqlast.SelectStmt)
	if !ok {
		return nil, invalidConfig("custom SQL must be a single SELECT or WITH ... SELECT, got %s", mssqlStatementName(only))
	}
	return selectStmt, nil
}

// validateMSSQLDerivedQuery checks a read-only query that will be embedded as a
// derived table (the accepted-values query source). T-SQL rejects a CTE or a
// top-level ORDER BY inside a derived table, so a query using either could never
// run; the save path refuses it instead of storing a check that always errors.
func validateMSSQLDerivedQuery(statement string) error {
	selectStmt, err := mssqlSelectStatement(statement)
	if err != nil {
		return err
	}
	if selectStmt.WithClause != nil {
		return invalidConfig("the accepted-values query cannot use WITH on SQL Server: a CTE inside a derived table is not valid T-SQL")
	}
	if selectStmt.OrderByClause != nil {
		return invalidConfig("the accepted-values query cannot use ORDER BY on SQL Server: a derived table rejects ORDER BY unless it also limits rows")
	}
	return nil
}

// validateStarRocksCustomSQL parses with omni's StarRocks parser. This AST models
// a set operation and a parenthesized query as their own nodes instead of folding
// them into SelectStmt, so every query shape is walked to its SELECT leaves.
func validateStarRocksCustomSQL(statement string) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = invalidConfig("the StarRocks SQL parser failed on this statement: %v", recovered)
		}
	}()

	file, parseErr := starrocksparser.Parse(statement)
	if parseErr != nil {
		return invalidConfig("custom SQL does not parse as StarRocks SQL: %v", parseErr)
	}
	if file == nil || len(file.Stmts) != 1 {
		count := 0
		if file != nil {
			count = len(file.Stmts)
		}
		return invalidConfig("custom SQL must be exactly one statement, got %d", count)
	}
	return validateStarRocksQuery(file.Stmts[0])
}

// validateStarRocksQuery walks the StarRocks query node to its SELECT leaves,
// rejecting an INTO OUTFILE result sink anywhere in the tree.
func validateStarRocksQuery(node starrocksast.Node) error {
	switch stmt := node.(type) {
	case *starrocksast.SelectStmt:
		if stmt.Into != nil {
			return invalidConfig("custom SQL must not write its result: INTO OUTFILE is not allowed")
		}
		return nil
	case *starrocksast.SetOpStmt:
		if err := validateStarRocksQuery(stmt.Left); err != nil {
			return err
		}
		return validateStarRocksQuery(stmt.Right)
	case *starrocksast.ParenSelect:
		return validateStarRocksQuery(stmt.Sel)
	default:
		return invalidConfig("custom SQL must be a single SELECT or WITH ... SELECT")
	}
}

// validateDorisCustomSQL parses with omni's Doris parser. Doris folds a
// parenthesized query into SelectStmt and models only set operations separately.
func validateDorisCustomSQL(statement string) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = invalidConfig("the Doris SQL parser failed on this statement: %v", recovered)
		}
	}()

	file, parseErr := dorisparser.Parse(statement)
	if parseErr != nil {
		return invalidConfig("custom SQL does not parse as Doris SQL: %v", parseErr)
	}
	if file == nil || len(file.Stmts) != 1 {
		count := 0
		if file != nil {
			count = len(file.Stmts)
		}
		return invalidConfig("custom SQL must be exactly one statement, got %d", count)
	}
	return validateDorisQuery(file.Stmts[0])
}

// validateDorisQuery walks the Doris query node to its SELECT leaves.
func validateDorisQuery(node dorisast.Node) error {
	switch stmt := node.(type) {
	case *dorisast.SelectStmt:
		return nil
	case *dorisast.SetOpStmt:
		if err := validateDorisQuery(stmt.Left); err != nil {
			return err
		}
		return validateDorisQuery(stmt.Right)
	default:
		return invalidConfig("custom SQL must be a single SELECT or WITH ... SELECT")
	}
}

// mysqlStatementName names a rejected statement's node for the error message, so a
// caller can tell a DDL from an EXPLAIN without reading the SQL.
func mysqlStatementName(node mysqlast.Node) string {
	switch node.(type) {
	case *mysqlast.ExplainStmt:
		return "EXPLAIN"
	case *mysqlast.InsertStmt:
		return "INSERT"
	case *mysqlast.UpdateStmt:
		return "UPDATE"
	case *mysqlast.DeleteStmt:
		return "DELETE"
	case *mysqlast.CreateTableStmt, *mysqlast.CreateViewStmt, *mysqlast.DropTableStmt:
		return "DDL"
	case *mysqlast.CallStmt:
		return "CALL"
	default:
		return "a non-SELECT statement"
	}
}

// mssqlStatementName names a rejected T-SQL statement's node for the error message.
func mssqlStatementName(node mssqlast.Node) string {
	switch node.(type) {
	case *mssqlast.InsertStmt:
		return "INSERT"
	case *mssqlast.UpdateStmt:
		return "UPDATE"
	case *mssqlast.DeleteStmt:
		return "DELETE"
	case *mssqlast.MergeStmt:
		return "MERGE"
	case *mssqlast.CreateTableStmt, *mssqlast.CreateViewStmt, *mssqlast.AlterTableStmt:
		return "DDL"
	case *mssqlast.ExecStmt:
		return "EXEC"
	default:
		return "a non-SELECT statement"
	}
}

// validateHiveCustomSQL parses with omni's HiveQL parser, which validates a statement
// and states what kind it is but keeps no tree — the kind is all this check needs.
// Only a query is accepted: the executor wraps the text in COUNT(*), and a statement
// that writes or loads a file would change the table instead of observing it.
//
// The statement is parsed without its trailing terminator, which is what the executor
// hands the wrapper: the text sits inside parentheses there, where a semicolon would
// be a parse error. The stored text is untouched.
func validateHiveCustomSQL(statement string) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = invalidConfig("the HiveQL parser failed on this statement: %v", recovered)
		}
	}()

	// The executor embeds this text as a derived table. Hive's derived table cannot
	// carry a query that brings its own parentheses — `(SELECT 1)` is a valid
	// statement, but `FROM ((SELECT 1)) dq` is a parse error — so the wrapper would
	// turn a statement that runs into one that never does.
	if strings.HasPrefix(strings.TrimLeft(statement, " \t\r\n"), "(") {
		return invalidConfig("custom SQL must not start with a parenthesis on Hive: the check embeds the statement in its own parentheses, and Hive rejects a derived table that nests another")
	}

	count := 0
	for _, segment := range hiveparser.Split(statement) {
		if !segment.Empty() {
			count++
		}
	}
	if count != 1 {
		return invalidConfig("custom SQL must be exactly one statement, got %d", count)
	}
	parsed, parseErr := hiveparser.Parse(strings.TrimRight(statement, "; \t\r\n"))
	if parseErr != nil {
		return invalidConfig("custom SQL does not parse as HiveQL: %v", parseErr)
	}
	if parsed == nil || parsed.Statement == nil {
		return invalidConfig("custom SQL must be a single SELECT or WITH ... SELECT")
	}
	if parsed.Statement.Kind != hiveparser.StmtQuery {
		return invalidConfig("custom SQL must be a single SELECT or WITH ... SELECT, got a %s statement", parsed.Statement.Kind)
	}
	return nil
}
