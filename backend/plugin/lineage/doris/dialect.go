package doris

import (
	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"

	nodes "github.com/bytebase/omni/doris/ast"
	"github.com/bytebase/omni/doris/parser"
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

// recoverParseError tries the rewrites for the shapes omni's grammar rejects
// while the engine runs them, and reports the failure the statement keeps when
// none applies. The analyzer reconstructs expression text from its own source,
// so the rewritten text becomes that source before anything is read.
func (a *Analyzer) recoverParseError(err error) (*nodes.File, error) {
	text, original, edits, ok := rewriteQuery(a.sql)
	if !ok {
		return nil, errors.Wrap(err, "failed to parse Doris SQL")
	}
	reparsed, parseErr := parser.Parse(text)
	if parseErr != nil {
		return nil, errors.Wrap(err, "failed to parse Doris SQL")
	}
	a.sql = text
	a.sources = []source{newRewrittenSource(text, original, edits)}
	return reparsed, nil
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

// rewriteQuery applies each rewrite for a shape omni's grammar rejects while the engine
// runs it, and reports the text to parse, the text that was written, and the edits that
// map one onto the other — empty when a rewrite only moved or dropped whole regions,
// which changes no expression's own text. The rewrites preserve what the statement means
// — a derived table read once becomes a CTE read once, a result sink carries no lineage —
// so applying one to a statement that failed for some other reason only helps when the
// rewritten text parses at all.
func rewriteQuery(sql string) (string, string, []textEdit, bool) {
	original, edits := sql, []textEdit(nil)
	for _, rewrite := range []func(string) (string, bool){rewriteLateralOverDerivedTable, stripIntoOutfile, rewriteWithBeforeDML} {
		if next, ok := rewrite(sql); ok {
			sql = next
		}
	}
	// A rewrite that reorders or replaces text has to run before this one: the edits below
	// are offsets into the text as it stands here, and the original they point at is this
	// text, so the spelling rewrite has to be the last thing that moves anything.
	//
	// Rewriting a spelling into another one is the case that keeps the original text: it is
	// the only rewrite that changes what an expression says.
	if text, from, rewritten, ok := rewriteMixedVariantPaths(sql); ok {
		original, edits, sql = from, rewritten, text
	}
	if sql == original {
		return "", "", nil, false
	}
	file, err := parser.Parse(sql)
	if err != nil || file == nil || len(file.Stmts) != 1 {
		return "", "", nil, false
	}
	return sql, original, edits, true
}
