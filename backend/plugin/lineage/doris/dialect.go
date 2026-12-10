package doris

import (
	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"

	nodes "github.com/bytebase/omni/doris/ast"
)

// This file is the Doris half of the variation points the shared body (the
// declarations below the DORIS-FAMILY SHARED BODY sentinel in this package's
// other files) leaves to its dialect. Every identifier the body takes out of
// this header is listed in gen/generate.go, which checks that the StarRocks
// header declares all of them too.

// registeredEngine is the engine this package's analyzer claims.
const registeredEngine = storepb.Engine_DORIS

// newRootScope creates the scope every analysis starts from. Doris answers a
// qualified reference from the catalog the way it answers an unqualified one:
// `SELECT ev2.nope FROM ev2` is `Unknown column 'nope' in 'ev2'`, not a column
// read. Every child scope inherits the rule, and a relation the catalog cannot
// describe keeps the lenient reading.
func newRootScope() *scope.Scope {
	root := scope.NewScope(nil)
	root.SetVerifyQualifiedColumns(true)
	return root
}

// recoverParseError tries the one rewrite the pinned grammar still needs, and
// reports the failure the statement keeps when it does not apply.
//
// Every shape the engine runs that an earlier grammar refused for its own sake —
// LATERAL VIEW over a derived table, SELECT ... INTO OUTFILE, a mixed VARIANT
// path, and every view-body form — is now read as written, so their rewrites are
// gone. What remains is the WITH clause standing before INSERT, UPDATE or DELETE,
// which the grammar still reads only after the statement it belongs to. A clause
// the statement reads none of can be dropped, so a statement that failed for an
// unrelated reason keeps the lineage it would otherwise lose — an `insert(...)`
// call the grammar takes for a statement keyword, for one.
func (a *Analyzer) recoverParseError(err error) (*nodes.File, error) {
	text, original, edits, gaps, ok := rewriteQuery(a.sql)
	if !ok {
		return nil, errors.Wrap(err, "failed to parse Doris SQL")
	}
	file, ok := a.recoverRewritten(text, original, edits)
	if !ok {
		return nil, errors.Wrap(err, "failed to parse Doris SQL")
	}
	// The analyzer reconstructs expression text from its own source, so the
	// rewritten text becomes that source before anything is read — mapped back to the
	// text the statement was written with, so a rewritten spelling never becomes a
	// column name.
	a.recordGaps(gaps)
	return file, nil
}

// adoptRewriteDetail reports that a Doris rewrite carries nothing the AST has to take
// back: each one either drops a clause whole, which the traversal reports as a gap, or
// respells a token the parser then reads as the node it was. StarRocks answers this
// hook for a star's `EXCEPT (...)` list, which its grammar refuses while its AST has a
// field for the list; it reads the list out of the text, so the hook is handed the text
// this parse was given.
func adoptRewriteDetail(_ nodes.Node, _ string) bool {
	return true
}

// groupedQuery unwraps the node Doris uses to group a query expression, so the
// traversal can treat a grouped query like the query it holds.
func groupedQuery(node nodes.Node) (nodes.Node, bool) {
	grouped, ok := node.(*nodes.GroupedQuery)
	if !ok {
		return nil, false
	}
	return grouped.Query, true
}

// insertTargetColumns returns the target columns an INSERT writes. Doris has no
// INSERT ... BY NAME, so the list is always positional.
func insertTargetColumns(stmt *nodes.InsertStmt) []string {
	return stmt.Columns
}

// insertWithClause returns a leading WITH clause of an INSERT, which Doris models
// on the statement itself.
func insertWithClause(stmt *nodes.InsertStmt) *nodes.WithClause {
	return stmt.With
}

// updateWithClause returns a leading WITH clause of an UPDATE, which Doris models
// on the statement itself.
func updateWithClause(stmt *nodes.UpdateStmt) *nodes.WithClause {
	return stmt.With
}

// deleteWithClause is updateWithClause for DELETE.
func deleteWithClause(stmt *nodes.DeleteStmt) *nodes.WithClause {
	return stmt.With
}

// setOpWithClause returns a leading WITH clause of a set operation. Doris attaches
// the clause to the left arm, which processSelectStatement reads, so the operation
// itself carries none.
func setOpWithClause(*nodes.SetOpStmt) *nodes.WithClause {
	return nil
}

// ctasColumnNames extracts the declared column names of a CREATE TABLE ... AS
// SELECT. Doris has no name-only column list for CTAS — every declared column
// carries a type (`CREATE TABLE t (a INT) AS SELECT ...`) — so the names come off
// the typed definitions. An undeclared list is nil, which leaves the query's own
// output aliases to name the columns.
func ctasColumnNames(stmt *nodes.CreateTableStmt) []string {
	if stmt == nil || len(stmt.Columns) == 0 {
		return nil
	}
	out := make([]string, 0, len(stmt.Columns))
	for _, c := range stmt.Columns {
		if c != nil && c.Name != "" {
			out = append(out, c.Name)
		}
	}
	return out
}

// processTableRef registers one FROM table reference. Doris models a table-valued
// function as a TableRef whose Func is set, and attaches LATERAL VIEW generators
// to the reference that reads their columns.
func (a *Analyzer) processTableRef(ref *nodes.TableRef) {
	if ref.Func != nil {
		// The name is a function, not a stored relation: registering it as a base
		// table would invent an object the registry can never hold.
		a.processTableFunction(ref)
	} else {
		a.processSingleTableRef(ref)
	}
	// The generators run against the relation's own columns, so they are
	// registered after it.
	a.processLateralViews(ref)
}

// processOtherTableExpr handles a FROM relation that is neither a TableRef nor a
// JoinClause. Doris models every relation shape this analyzer reads as one of
// those two, so nothing else is a relation.
func (*Analyzer) processOtherTableExpr(_ nodes.Node) {}

// processOtherStatement handles the statement kinds only this grammar models.
// COPY INTO describes no shape for the staged files, so the whole file is the
// source. MERGE carries column lineage this analyzer does not model yet, and a gap
// is reported instead of failing the statement, so the edges of the statements
// around it survive — which is what the PostgreSQL analyzer does for the same
// statement.
func (a *Analyzer) processOtherStatement(stmt nodes.Node) {
	switch s := stmt.(type) {
	case *nodes.CopyIntoStmt:
		a.processCopyInto(s)
	case *nodes.MergeStmt:
		a.diagnostics.NotModelled("MERGE", "")
	default:
		// Every other statement kind carries no lineage, which the shared body's
		// dispatch already decided before calling this hook.
	}
}

// processCopyInto processes COPY INTO <table> FROM <stage>. The staged files'
// shape is not described by the statement, so the whole file is the source.
func (a *Analyzer) processCopyInto(stmt *nodes.CopyIntoStmt) {
	if stmt == nil || stmt.Target == nil {
		return
	}
	schema, table, ok := tableRefFromObjectName(stmt.Target)
	if !ok {
		return
	}
	isTemp := table == resultTableName
	a.addRelation(scope.NewLineageEdge(
		"", fileSourceMarker, wildcardColumn,
		schema, table, wildcardColumn,
		nil,
		isTemp,
	))
}

// withRecursive reports whether a WITH clause is recursive. The Doris AST carries
// the flag, but this pin's grammar has no RECURSIVE token, so the parser never sets
// it and Doris has no recursive CTE to analyze; the hook is the seam StarRocks
// answers false for its own reason.
func withRecursive(with *nodes.WithClause) bool {
	return with.Recursive
}

// dialectBinaryOperatorName maps the binary operators only this grammar models.
func dialectBinaryOperatorName(op nodes.BinaryOp) (string, bool) {
	if op == nodes.BinXor {
		return "LOGICAL_XOR", true
	}
	return "", false
}
