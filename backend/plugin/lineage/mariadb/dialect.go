// Package mariadb provides direct lineage analysis for MariaDB queries.
//
// The traversal in analyzer_body_gen.go is generated from the MySQL analyzer in
// backend/plugin/lineage/mysql; this file holds what is MariaDB's own — the omni
// parser it is built on, the engine it registers and the hooks the shared
// traversal varies by. Edit the traversal in the MySQL file and run
// `go generate ./backend/plugin/lineage/mysql`.
//
// A statement kind the analyzer cannot represent is reported as a structured
// gap beside the edges it did find. Defects in omni itself are recorded in
// .agents/docs/omni-upstream-defects.md.
package mariadb

import (
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"

	nodes "github.com/bytebase/omni/mariadb/ast"
)

// Constants for special table/column markers.
const (
	resultTableName   = model.ResultTableName
	deletionFieldName = model.DeletionColumnName
	wildcardColumn    = model.WildcardColumn
	fileSourceMarker  = model.FileSourceName
)

// Registration binds MariaDB to the analyzer this package provides. The process
// assembles the registered engines where it is built, so this package does not
// register itself into package state.
func Registration() lineage.EngineRegistration {
	return lineage.EngineRegistration{
		Engine:  storepb.Engine_MARIADB,
		Analyze: Analyze,
		Split:   SplitStatements,
	}
}

// insertCTEs, updateCTEs and deleteCTEs return the WITH clause a DML statement
// carries. This dialect's AST has no field for one and its parser drops the
// clause, so the shared traversal reports the statement rather than reading the
// CTE name as a stored table.
func insertCTEs(*nodes.InsertStmt) []*nodes.CommonTableExpr {
	return nil
}

func updateCTEs(*nodes.UpdateStmt) []*nodes.CommonTableExpr {
	return nil
}

func deleteCTEs(*nodes.DeleteStmt) []*nodes.CommonTableExpr {
	return nil
}

// recoverStatement retries a statement whose leading WITH clause the grammar does not
// read, and reports whether the retry stood.
func (a *Analyzer) recoverStatement() (*nodes.List, bool) {
	clauseEnd, ok := leadingWithEnd(a.sql, a.tokens)
	if !ok {
		return nil, false
	}
	list, err := parseStatement(blankOut(a.sql, 0, clauseEnd))
	if err != nil {
		return nil, false
	}
	// Blanking the DML leaves the clause standing where it was written. A query is
	// appended because the grammar needs one to attach the clause to; the CTE nodes it
	// builds carry offsets into the statement itself, and the appended text is never
	// read.
	harvest, err := parseStatement(blankOut(a.sql, clauseEnd, len(a.sql)) + "SELECT 1")
	if err != nil {
		return nil, false
	}
	query, ok := harvest.Items[0].(*nodes.SelectStmt)
	if !ok || len(query.CTEs) == 0 {
		return nil, false
	}
	a.recoveredCTEs = query.CTEs
	return list, true
}

// recoverLeadingWith reports that no clause is recovered here. A statement that keeps a
// leading WITH clause does not parse at all in this grammar, so the parse-error retry
// above has already filled recoveredCTEs by the time the traversal runs; a statement that
// did parse carries no such clause.
func (*Analyzer) recoverLeadingWith(string) []*nodes.CommonTableExpr {
	return nil
}

// valuesQueryPrimary returns the VALUES query primary of a select statement
// (`SELECT * FROM (VALUES ROW(1)) v`), or nil when the statement has none. This
// dialect's AST models the form as a field of SelectStmt, though its parser no
// longer produces one: MariaDB's row constructor takes no ROW() keyword.
func valuesQueryPrimary(stmt *nodes.SelectStmt) *nodes.ValuesStmt {
	return stmt.ValuesSource
}

// groupByExpressions returns the GROUP BY items of a query specification as
// expressions. This dialect shares ORDER BY's item type, whose expression is
// .Expr; the direction it carries is not part of a grouping key.
func groupByExpressions(stmt *nodes.SelectStmt) []nodes.ExprNode {
	exprs := make([]nodes.ExprNode, 0, len(stmt.GroupBy))
	for _, item := range stmt.GroupBy {
		if item == nil {
			continue
		}
		exprs = append(exprs, item.Expr)
	}
	return exprs
}

// rowAliasNames returns the row alias an INSERT's VALUES row declares. MariaDB has
// no row aliases in INSERT ... VALUES ... ON DUPLICATE KEY UPDATE, and omni's
// MariaDB AST has no field for one either, so the form is absent in this dialect.
// See .agents/docs/omni-upstream-defects.md.
func rowAliasNames(*nodes.InsertStmt) (string, []string) {
	return "", nil
}

// jsonTableSource describes a JSON_TABLE table expression for the shared
// traversal: the alias the relation is known by, the columns its COLUMNS clause
// declares and the JSON document expression every one of them is extracted from.
// ok is false for every other kind of table expression, which carries no
// lineage.
func jsonTableSource(te nodes.TableExpr) (alias string, columns []string, doc nodes.ExprNode, ok bool) {
	jt, isJSONTable := te.(*nodes.JsonTableExpr)
	if !isJSONTable || jt == nil {
		return "", nil, nil, false
	}
	return jt.Alias, jsonTableColumnNames(jt.Columns), jt.Expr, true
}

// jsonTableColumnNames collects the names a COLUMNS clause declares, including
// the ones a NESTED PATH contributes.
func jsonTableColumnNames(columns []*nodes.JsonTableColumn) []string {
	out := make([]string, 0, len(columns))
	for _, col := range columns {
		if col == nil || col.Name == "" {
			continue
		}
		out = append(out, col.Name)
		out = append(out, jsonTableColumnNames(col.NestedCols)...)
	}
	return out
}

// dialectBinaryOperatorName maps the binary operators this dialect's AST can
// represent and the shared switch does not name: MariaDB has SOUNDS LIKE but
// neither JSON operator.
func dialectBinaryOperatorName(op nodes.BinaryOp) (string, bool) {
	switch op {
	case nodes.BinOpSoundsLike:
		return "SOUNDS_LIKE", true
	default:
		return "", false
	}
}
