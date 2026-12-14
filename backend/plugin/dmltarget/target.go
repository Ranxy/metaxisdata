// Package dmltarget answers one question about a DML statement: which table does it
// write?
//
// It exists for a specific gap in the lineage analyzers. Lineage is a column-level
// relation, so a statement whose written values come from no column at all yields no
// relation in any dialect — `INSERT INTO t (a, b) VALUES (?, ?)`, or a `DELETE` that
// references no column. Nothing in the analysis then names the table being written, so
// the statement can neither be classified as a write nor drawn with an edge to its
// target.
//
// The caller is expected to ask only because the analysis came back empty. That
// population is narrow: an UPDATE answers with `t.* -> t.a` even for a constant
// assignment, every DDL statement has a real target, a SELECT writes nothing, and a
// multi-table DELETE or UPDATE over a join references columns. None of those need this
// package. Where it can read a table it still answers — the caller simply never asks —
// and where it cannot it returns ErrNoTarget rather than a guessed name.
package dmltarget

import (
	"errors"
	"strings"

	dorisast "github.com/bytebase/omni/doris/ast"
	dorisparser "github.com/bytebase/omni/doris/parser"
	hiveparser "github.com/bytebase/omni/hive/parser"
	omnimssql "github.com/bytebase/omni/mssql"
	mssqlnodes "github.com/bytebase/omni/mssql/ast"
	mysqlnodes "github.com/bytebase/omni/mysql/ast"
	mysqlparser "github.com/bytebase/omni/mysql/parser"
	omnipg "github.com/bytebase/omni/pg"
	pgast "github.com/bytebase/omni/pg/ast"
	srast "github.com/bytebase/omni/starrocks/ast"
	srparser "github.com/bytebase/omni/starrocks/parser"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
)

// ErrNoTarget reports a statement this package cannot attribute a write to.
var ErrNoTarget = errors.New("no DML write target")

// Targets returns the tables a statement writes, named as the statement named them.
// InstanceID is always empty: a statement only ever names an object down to
// database/schema level, and catalog.AnalysisContext.Complete fills in the rest — the
// same rule the analyzers and AnalyzeSQL follow.
//
// A name the parser could not read is never invented: an empty target returns
// ErrNoTarget rather than a zero identifier.
func Targets(engine storepb.Engine, sql string) ([]model.ObjectIdentifier, error) {
	switch engine {
	case storepb.Engine_POSTGRES:
		return postgresTargets(sql)
	case storepb.Engine_STARROCKS:
		return starrocksTargets(sql)
	case storepb.Engine_DORIS:
		return dorisTargets(sql)
	case storepb.Engine_MSSQL:
		return mssqlTargets(sql)
	// ClickHouse addresses objects like the MySQL family (database.table, no schema) and its
	// INSERT, UPDATE and DELETE syntax is that grammar's, so the same reader answers it. The
	// shapes only ClickHouse has — `ALTER TABLE ... DELETE WHERE`, `INSERT ... FORMAT` — are
	// not MySQL syntax, so that reader reports a parse error instead of naming a table it did
	// not read, which is the answer this package owes for a statement it cannot attribute.
	case storepb.Engine_CLICKHOUSE:
		return mysqlTargets(sql)
	case storepb.Engine_HIVE:
		return hiveTargets(sql)
	default:
		return mysqlTargets(sql)
	}
}

// hiveWritePrefix holds the words a Hive write puts between its keyword and the object
// it writes, so the name is the first token that is not one of them. A `LOAD DATA` clause
// puts its file path there too, and a path is a string literal rather than a name.
var hiveWritePrefix = map[hiveparser.TokenType]bool{
	hiveparser.KW_INTO:          true,
	hiveparser.KW_OVERWRITE:     true,
	hiveparser.KW_TABLE:         true,
	hiveparser.KW_FROM:          true,
	hiveparser.KW_IF:            true,
	hiveparser.KW_NOT:           true,
	hiveparser.KW_EXISTS:        true,
	hiveparser.KW_DATA:          true,
	hiveparser.KW_LOCAL:         true,
	hiveparser.KW_INPATH:        true,
	hiveparser.TokStringLiteral: true,
}

// hiveTargets reads every object a HiveQL statement writes from its tokens.
//
// The pinned Hive grammar validates a statement but keeps no tree, so this walks the
// token stream instead. Hive writes with `INSERT [INTO|OVERWRITE] [TABLE] name`,
// `UPDATE name`, `DELETE FROM name` or `LOAD DATA … INTO TABLE name`, and a
// `FROM … INSERT …` script repeats the INSERT form once per target, so a statement can
// write several objects. The keywords are compared by token type, so one inside a string
// literal is not a write.
func hiveTargets(sql string) ([]model.ObjectIdentifier, error) {
	lexer := hiveparser.NewLexer(sql)
	targets := make([]model.ObjectIdentifier, 0, 1)
	for {
		token := lexer.NextToken()
		if lexer.Err() != nil {
			return nil, lexer.Err()
		}
		if token.Type == hiveparser.TokEOF {
			return many(targets)
		}
		switch token.Type {
		case hiveparser.KW_INSERT, hiveparser.KW_UPDATE, hiveparser.KW_DELETE, hiveparser.KW_LOAD:
			targets = hiveTargetAfter(lexer, targets)
		default:
		}
	}
}

// hiveTargetAfter appends the name that follows the write keyword just read.
func hiveTargetAfter(lexer *hiveparser.Lexer, targets []model.ObjectIdentifier) []model.ObjectIdentifier {
	for {
		token := lexer.NextToken()
		if lexer.Err() != nil || token.Type == hiveparser.TokEOF {
			return targets
		}
		if hiveWritePrefix[token.Type] {
			continue
		}
		if token.Type != hiveparser.TokIdentifier {
			// A spelling this reader does not recognize: the write stays
			// unattributed rather than attributed to a guess.
			return targets
		}
		if id, ok := hiveDottedName(lexer, token); ok {
			targets = append(targets, id)
		}
		return targets
	}
}

// hiveDottedName reads the rest of a dotted object name. A name's last two parts are
// its database and its table: the registry holds no catalog level for Hive.
func hiveDottedName(lexer *hiveparser.Lexer, first hiveparser.Token) (model.ObjectIdentifier, bool) {
	parts := []string{hiveName(first)}
	for {
		token := lexer.NextToken()
		if lexer.Err() != nil || token.Type != hiveparser.TokDot {
			break
		}
		next := lexer.NextToken()
		if next.Type != hiveparser.TokIdentifier {
			break
		}
		parts = append(parts, hiveName(next))
	}
	switch len(parts) {
	case 0:
		return model.ObjectIdentifier{}, false
	case 1:
		return model.ObjectIdentifier{Name: parts[0]}, true
	default:
		return model.ObjectIdentifier{Database: parts[len(parts)-2], Name: parts[len(parts)-1]}, true
	}
}

// hiveName is the name a token binds: Hive folds an unquoted identifier to lower case
// and keeps a backtick-quoted one as written.
func hiveName(token hiveparser.Token) string {
	if token.Quoted {
		return token.Str
	}
	return strings.ToLower(token.Str)
}

func mysqlTargets(sql string) ([]model.ObjectIdentifier, error) {
	list, err := mysqlparser.Parse(sql)
	if err != nil {
		return nil, err
	}
	if list.Len() != 1 {
		return nil, ErrNoTarget
	}
	switch stmt := list.Items[0].(type) {
	case *mysqlnodes.InsertStmt:
		return one(mysqlIdentifier(stmt.Table))
	case *mysqlnodes.UpdateStmt:
		return many(mysqlIdentifiers(stmt.Tables))
	case *mysqlnodes.DeleteStmt:
		return mysqlDeleteTargets(stmt)
	default:
		return nil, ErrNoTarget
	}
}

// mysqlDeleteTargets reads a DELETE's target table.
//
// The `Using` clause splits the two forms, and only one of them can be read here. In
// `DELETE FROM t` the table list holds the table. In `DELETE o FROM orders o JOIN users
// u` it holds the DELETE list, which MySQL lets the statement write as aliases — `o` is
// not a table, and resolving it would mean walking the join tree in `Using`. So a
// DELETE with a USING clause refuses rather than naming an alias as a table.
//
// Every such statement is outside this package's population anyway: it references
// columns, so the analyzer already named its target.
func mysqlDeleteTargets(stmt *mysqlnodes.DeleteStmt) ([]model.ObjectIdentifier, error) {
	if len(stmt.Using) > 0 {
		return nil, ErrNoTarget
	}
	return many(mysqlIdentifiers(stmt.Tables))
}

// mysqlIdentifiers keeps only the plain table references: a multi-table UPDATE's table
// list can hold joins and derived tables, which are sources rather than write targets.
func mysqlIdentifiers(exprs []mysqlnodes.TableExpr) []model.ObjectIdentifier {
	out := make([]model.ObjectIdentifier, 0, len(exprs))
	for _, e := range exprs {
		if ref, ok := e.(*mysqlnodes.TableRef); ok && ref.Name != "" {
			out = append(out, mysqlIdentifier(ref))
		}
	}
	return out
}

// mysqlIdentifier maps a qualifier to the database, which is what it means in the MySQL
// family: TiDB, MariaDB and MySQL all read a dotted prefix as a database.
func mysqlIdentifier(ref *mysqlnodes.TableRef) model.ObjectIdentifier {
	if ref == nil {
		return model.ObjectIdentifier{}
	}
	return model.ObjectIdentifier{Database: ref.Schema, Name: ref.Name}
}

func postgresTargets(sql string) ([]model.ObjectIdentifier, error) {
	stmts, err := omnipg.Parse(sql)
	if err != nil {
		return nil, err
	}
	for _, stmt := range stmts {
		if stmt.Empty() {
			continue
		}
		switch s := stmt.AST.(type) {
		case *pgast.InsertStmt:
			return one(postgresIdentifier(s.Relation))
		case *pgast.UpdateStmt:
			return one(postgresIdentifier(s.Relation))
		case *pgast.DeleteStmt:
			return one(postgresIdentifier(s.Relation))
		}
	}
	return nil, ErrNoTarget
}

// postgresIdentifier keeps the catalog and schema apart: PostgreSQL's qualifier is a
// schema, and the registry has no catalog dimension, so a three-part name keeps the
// catalog in Database only because RangeVar offers no better slot for it.
func postgresIdentifier(ref *pgast.RangeVar) model.ObjectIdentifier {
	if ref == nil {
		return model.ObjectIdentifier{}
	}
	return model.ObjectIdentifier{
		Database: ref.Catalogname,
		Schema:   ref.Schemaname,
		Name:     ref.Relname,
	}
}

// mssqlTargets reads a T-SQL statement's write target. MERGE is the shape only this dialect
// has — T-SQL's upsert — and it writes the target named after INTO.
//
// A `WITH` clause in front of a data-modification statement is not attached to it by omni, so
// the statement arrives as a second item; the loop reads whichever item is a write.
func mssqlTargets(sql string) ([]model.ObjectIdentifier, error) {
	statements, err := omnimssql.Parse(sql)
	if err != nil {
		return nil, err
	}
	for _, statement := range statements {
		switch s := statement.AST.(type) {
		case *mssqlnodes.InsertStmt:
			return one(mssqlIdentifier(s.Relation))
		case *mssqlnodes.UpdateStmt:
			return one(mssqlIdentifier(s.Relation))
		case *mssqlnodes.DeleteStmt:
			return one(mssqlIdentifier(s.Relation))
		case *mssqlnodes.MergeStmt:
			return one(mssqlIdentifier(s.Target))
		case *mssqlnodes.BulkInsertStmt:
			return one(mssqlIdentifier(s.Table))
		case *mssqlnodes.SelectStmt:
			// SELECT ... INTO creates the table it names and fills it. A plain SELECT has no INTO
			// target and is refused below.
			return one(mssqlIdentifier(s.IntoTable))
		default:
			// A SELECT, a batch separator, a statement that writes nothing, or the empty node a
			// dropped WITH clause leaves behind: this is not the write being looked for.
		}
	}
	return nil, ErrNoTarget
}

// mssqlIdentifier maps a T-SQL object name onto the registry's fields: T-SQL's schema is the
// schema and its database is the database, the way the analyzer names them. A name that is no
// registry object at all — a table variable, a `#temp` table — yields no identifier rather than
// a name the registry can never hold.
func mssqlIdentifier(expr mssqlnodes.TableExpr) model.ObjectIdentifier {
	ref, ok := expr.(*mssqlnodes.TableRef)
	if !ok || ref == nil || ref.Object == "" || strings.HasPrefix(ref.Object, "#") {
		return model.ObjectIdentifier{}
	}
	return model.ObjectIdentifier{Database: ref.Database, Schema: ref.Schema, Name: ref.Object}
}

func starrocksTargets(sql string) ([]model.ObjectIdentifier, error) {
	file, err := srparser.Parse(sql)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, ErrNoTarget
	}
	for _, node := range file.Stmts {
		switch s := node.(type) {
		case *srast.InsertStmt:
			return one(starrocksIdentifier(s.Target))
		case *srast.UpdateStmt:
			return one(starrocksIdentifier(s.Target))
		case *srast.DeleteStmt:
			return one(starrocksIdentifier(s.Target))
		}
	}
	return nil, ErrNoTarget
}

// starrocksIdentifier takes the last two parts of a name, which is the rule the
// StarRocks analyzer applies through the shared Doris-family body
// (backend/plugin/lineage/doris/expr.go): the qualifier is a database, and a
// three-part name's catalog is dropped because the registry has no catalog
// dimension.
func starrocksIdentifier(name *srast.ObjectName) model.ObjectIdentifier {
	if name == nil || len(name.Parts) == 0 {
		return model.ObjectIdentifier{}
	}
	parts := name.Parts
	if len(parts) == 1 {
		return model.ObjectIdentifier{Name: parts[0]}
	}
	return model.ObjectIdentifier{Database: parts[len(parts)-2], Name: parts[len(parts)-1]}
}

// dorisTargets reads a Doris statement's write target. Doris's DML AST is the StarRocks
// one's sibling: no `WITH` clause attaches to UPDATE/DELETE and INSERT has no BY NAME.
func dorisTargets(sql string) ([]model.ObjectIdentifier, error) {
	file, err := dorisparser.Parse(sql)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, ErrNoTarget
	}
	for _, node := range file.Stmts {
		switch s := node.(type) {
		case *dorisast.InsertStmt:
			return one(dorisIdentifier(s.Target))
		case *dorisast.UpdateStmt:
			return one(dorisIdentifier(s.Target))
		case *dorisast.DeleteStmt:
			return one(dorisIdentifier(s.Target))
		}
	}
	return nil, ErrNoTarget
}

// dorisIdentifier takes the last two parts of a name, which is the rule the Doris analyzer
// already applies (backend/plugin/lineage/doris/expr.go:42): the qualifier is a database,
// and a three-part name's catalog is dropped because the registry has no catalog dimension.
func dorisIdentifier(name *dorisast.ObjectName) model.ObjectIdentifier {
	if name == nil || len(name.Parts) == 0 {
		return model.ObjectIdentifier{}
	}
	parts := name.Parts
	if len(parts) == 1 {
		return model.ObjectIdentifier{Name: parts[0]}
	}
	return model.ObjectIdentifier{Database: parts[len(parts)-2], Name: parts[len(parts)-1]}
}

func one(id model.ObjectIdentifier) ([]model.ObjectIdentifier, error) {
	if id.Name == "" {
		return nil, ErrNoTarget
	}
	return []model.ObjectIdentifier{id}, nil
}

func many(ids []model.ObjectIdentifier) ([]model.ObjectIdentifier, error) {
	if len(ids) == 0 {
		return nil, ErrNoTarget
	}
	return ids, nil
}
