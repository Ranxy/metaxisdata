// Package tidb provides direct lineage analysis for TiDB queries.
//
// The traversal in analyzer_body_gen.go is generated from the MySQL analyzer in
// backend/plugin/lineage/mysql; this file holds what is TiDB's own — the omni
// parser it is built on, the engine it registers and the hooks the shared
// traversal varies by. Edit the traversal in the MySQL file and run
// `go generate ./backend/plugin/lineage/mysql`.
//
// A statement kind the analyzer cannot represent is reported as a structured
// gap beside the edges it did find. Defects in omni itself are recorded in
// .agents/docs/omni-upstream-defects.md.
package tidb

import (
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"

	nodes "github.com/bytebase/omni/tidb/ast"
)

// Constants for special table/column markers.
const (
	resultTableName   = model.ResultTableName
	deletionFieldName = model.DeletionColumnName
	wildcardColumn    = model.WildcardColumn
	fileSourceMarker  = model.FileSourceName
)

// Registration binds TiDB to the analyzer this package provides. The process
// assembles the registered engines where it is built, so this package does not
// register itself into package state.
func Registration() lineage.EngineRegistration {
	return lineage.EngineRegistration{
		Engine:  storepb.Engine_TIDB,
		Analyze: Analyze,
		Split:   SplitStatements,
	}
}

// insertCTEs, updateCTEs and deleteCTEs return the WITH clause a DML statement
// carries. This dialect's AST holds one on each of them, where MySQL's parser
// drops the clause and MariaDB's rejects the statement.
func insertCTEs(stmt *nodes.InsertStmt) []*nodes.CommonTableExpr {
	return stmt.CTEs
}

func updateCTEs(stmt *nodes.UpdateStmt) []*nodes.CommonTableExpr {
	return stmt.CTEs
}

func deleteCTEs(stmt *nodes.DeleteStmt) []*nodes.CommonTableExpr {
	return stmt.CTEs
}

// recoverStatement reports that no statement is recovered here. This grammar reads a
// leading WITH clause before a DML statement and keeps its CTEs on the statement, which
// the traversal models as the sources of whatever the clause is referenced from.
func (*Analyzer) recoverStatement() (*nodes.List, bool) {
	return nil, false
}

// recoverLeadingWith reports that no clause is recovered here. This grammar keeps the
// CTEs on the statement, so the traversal already holds them and never reaches this hook.
func (*Analyzer) recoverLeadingWith(string) []*nodes.CommonTableExpr {
	return nil
}

// valuesQueryPrimary returns the VALUES query primary of a select statement
// (`SELECT * FROM (VALUES ROW(1)) v`), or nil when the statement has none. This
// dialect's AST models the form as a field of SelectStmt.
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

// rowAliasNames returns the row alias an INSERT's VALUES row declares together
// with its optional column list (`INSERT ... VALUES (...) AS new(a) ...`), which
// an upsert assignment may then use to name the proposed row. Both are empty when
// the statement declares none.
func rowAliasNames(stmt *nodes.InsertStmt) (string, []string) {
	return stmt.RowAlias, stmt.ColAliases
}

// jsonTableSource reports that TiDB's AST has no JSON_TABLE table expression, so
// the shared traversal has nothing to register for one. TiDB v8.5.5 has no such
// form either, so the parser cannot produce a statement that reaches this hook.
func jsonTableSource(nodes.TableExpr) (string, []string, nodes.ExprNode, bool) {
	return "", nil, nil, false
}

// dialectBinaryOperatorName maps the binary operators this dialect's AST can
// represent and the shared switch does not name: TiDB has the two JSON operators
// but no SOUNDS LIKE.
func dialectBinaryOperatorName(op nodes.BinaryOp) (string, bool) {
	switch op {
	case nodes.BinOpJsonExtract:
		return "JSON_EXTRACT", true
	case nodes.BinOpJsonUnquote:
		return "JSON_UNQUOTE", true
	default:
		return "", false
	}
}
