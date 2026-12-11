// Package starrocks provides direct lineage analysis for StarRocks queries.
//
// This implementation is built on github.com/bytebase/omni's StarRocks parser
// and typed AST. Its traversal has no copy of its own: every declaration below
// the DORIS-FAMILY SHARED BODY sentinel in backend/plugin/lineage/doris is
// generated into this package's *_body_gen.go files by
// `go generate ./backend/plugin/lineage/doris`. This file holds the StarRocks
// side of each variation point, which the generator checks against every shared
// body, so the two dialects cannot drift apart.
//
// omni's StarRocks AST differs structurally from its Doris AST: a parenthesized
// query is ParenSelect, a table-valued function is its own TableFunctionRef
// node, a WITH clause can stand before UPDATE or DELETE, and CTAS declares a
// name-only column list. Those differences are what this header expresses.
//
// Doris has an analyzer of its own in backend/plugin/lineage/doris, so neither
// engine is read with the other's grammar.
//
// The StarRocks grammar models neither COPY INTO nor MERGE INTO, so a statement
// of either kind is a parse failure rather than a reported coverage gap.
package starrocks

import (
	"strings"

	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"

	nodes "github.com/bytebase/omni/starrocks/ast"
	"github.com/bytebase/omni/starrocks/parser"
)

// registeredEngine is the engine this package's analyzer claims.
const registeredEngine = storepb.Engine_STARROCKS

// newRootScope creates the scope every analysis starts from.
func newRootScope() *scope.Scope {
	return scope.NewScope(nil)
}

// recoverParseError tries the one rewrite the pinned grammar needs: a star's
// `EXCEPT (...)` list, which the parser reads as the EXCEPT set operator. A statement
// whose rewrite does not stand keeps the failure it was written with.
func (a *Analyzer) recoverParseError(err error) (*nodes.File, error) {
	text, original, edits, gaps, ok := rewriteQuery(a.sql)
	if !ok {
		return nil, errors.Wrap(err, "failed to parse StarRocks SQL")
	}
	file, ok := a.recoverRewritten(text, original, edits)
	if !ok {
		return nil, errors.Wrap(err, "failed to parse StarRocks SQL")
	}
	a.recordGaps(gaps)
	return file, nil
}

// rewriteQuery replaces every `EXCEPT (...)` list a star carries with a comment that
// holds it, so the rest parses. What the comment holds is put back by
// adoptRewriteDetail; a list whose columns cannot be read refuses the whole rewrite,
// because a statement recovered only in part would answer a different question.
//
//nolint:unparam // the seam's shape is the family's, and this dialect's rewrite drops nothing.
func rewriteQuery(sql string) (string, string, []textEdit, []gap, bool) {
	tokens, lexErrs := parser.Tokenize(sql)
	if len(lexErrs) > 0 || len(tokens) == 0 {
		return "", "", nil, nil, false
	}
	lists := starExcepts(sql, tokens)
	if len(lists) == 0 {
		return "", "", nil, nil, false
	}
	var b strings.Builder
	b.Grow(len(sql) + 24*len(lists))
	edits := make([]textEdit, 0, len(lists))
	previous := 0
	for _, list := range lists {
		names, ok := starExceptColumns(sql[list.start:list.end])
		if !ok {
			return "", "", nil, nil, false
		}
		_, _ = b.WriteString(sql[previous:list.start])
		start := b.Len()
		_, _ = b.WriteString(" ")
		_, _ = b.WriteString(starExceptMarker)
		_, _ = b.WriteString(encodeStarExcept(names))
		_, _ = b.WriteString("*/")
		edits = append(edits, textEdit{
			rewrittenStart: start,
			rewrittenEnd:   b.Len(),
			originalStart:  list.start,
			originalEnd:    list.end,
		})
		previous = list.end
	}
	_, _ = b.WriteString(sql[previous:])
	return b.String(), sql, edits, nil, true
}

// adoptRewriteDetail puts the columns a rewritten list holds back on its star. The
// marker stands where the list stood, directly after the star, so the star is found by
// what follows it in the text being parsed rather than by an offset in this tree: a
// query body omni exposes only as text is parsed again from the rewritten statement,
// and the marker reaches that parse with the text.
//
// A marker this tree does not hold a star for belongs to such a body and is answered
// there. The alternative — refusing the statement — would cost a view body its whole
// lineage, and a marker that no parse ever answers cannot suppress a column, because
// no star is expanded from text that is never read.
func adoptRewriteDetail(node nodes.Node, text string) bool {
	nodes.Inspect(node, func(n nodes.Node) bool {
		item, ok := n.(*nodes.SelectItem)
		if !ok || !item.Star {
			return true
		}
		columns, ok := starExclusionAfter(text, item.Loc.End)
		if !ok {
			return true
		}
		item.ExceptColumns = columns
		return true
	})
	return true
}

// groupedQuery unwraps the node StarRocks uses to group a query expression, so
// the traversal can treat a grouped query like the query it holds.
func groupedQuery(node nodes.Node) (nodes.Node, bool) {
	paren, ok := node.(*nodes.ParenSelect)
	if !ok {
		return nil, false
	}
	return paren.Sel, true
}

// insertTargetColumns returns the target columns an INSERT writes. INSERT ... BY
// NAME matches the source column names to the target's; without the target's
// catalog metadata the source alias is the closest available approximation, so
// the positional list is dropped.
func insertTargetColumns(stmt *nodes.InsertStmt) []string {
	if stmt.ByName {
		return nil
	}
	return stmt.Columns
}

// insertWithClause returns a leading WITH clause of an INSERT. StarRocks has no
// such field: a leading `WITH … INSERT` is a syntax error, and the form that does
// parse puts the clause on the query the INSERT writes, which the traversal already
// reads.
func insertWithClause(*nodes.InsertStmt) *nodes.WithClause {
	return nil
}

// updateWithClause returns a leading WITH clause of an UPDATE, which StarRocks
// parses onto the statement itself.
func updateWithClause(stmt *nodes.UpdateStmt) *nodes.WithClause {
	return stmt.With
}

// deleteWithClause is updateWithClause for DELETE.
func deleteWithClause(stmt *nodes.DeleteStmt) *nodes.WithClause {
	return stmt.With
}

// setOpWithClause returns a leading WITH clause of a set operation, which StarRocks
// scopes over the whole operation including its right arm.
func setOpWithClause(stmt *nodes.SetOpStmt) *nodes.WithClause {
	return stmt.With
}

// ctasColumnNames returns the declared column names of CREATE TABLE ... AS
// SELECT. The StarRocks grammar declares them by name only, so the statement
// holds them directly.
func ctasColumnNames(stmt *nodes.CreateTableStmt) []string {
	return stmt.CTASColumns
}

// processTableRef registers one FROM table reference.
func (a *Analyzer) processTableRef(ref *nodes.TableRef) {
	a.processSingleTableRef(ref)
}

// processOtherTableExpr handles a FROM relation that is neither a TableRef nor a
// JoinClause. StarRocks models a table-valued function as its own
// TableFunctionRef node; an inline table references no physical table.
func (a *Analyzer) processOtherTableExpr(te nodes.Node) {
	switch t := te.(type) {
	case *nodes.TableFunctionRef:
		a.processTableFunction(t)
	default:
		// Inline tables reference no physical table.
	}
}

// processOtherStatement handles the statement kinds only one grammar models.
// StarRocks models one of them: SUBMIT TASK wraps the statement that actually
// writes — an INSERT, a CTAS or a CACHE SELECT — and the engine runs it on the
// declared schedule, so the wrapped statement is what carries the lineage; the
// task's own clauses say when it runs, not what it writes. Its AST has neither
// COPY INTO nor MERGE INTO.
func (a *Analyzer) processOtherStatement(stmt nodes.Node) {
	if task, ok := stmt.(*nodes.SubmitTaskStmt); ok && task.Statement != nil {
		a.dispatch(task.Statement)
	}
}

// withRecursive reports whether a WITH clause is recursive. The StarRocks AST
// carries no such flag, and its grammar accepts no recursive CTE, so a WITH clause
// is never recursive here.
func withRecursive(*nodes.WithClause) bool {
	return false
}

// dialectBinaryOperatorName maps the binary operators only this grammar models.
// The JSON arrow is recorded under the MySQL family's name for `->`, and the
// logical shift under the plain right shift's; the recorded expression text keeps
// the two spellings apart.
func dialectBinaryOperatorName(op nodes.BinaryOp) (string, bool) {
	switch op {
	case nodes.BinJSONArrow:
		return "JSON_EXTRACT", true
	case nodes.BinShiftRightLogical:
		return "SHIFT_RIGHT", true
	default:
		return "", false
	}
}

// processTableFunction registers a table function in FROM as a query-local
// relation. The function names no stored relation, but it builds its rows from its
// arguments, so the columns the call reads are the source of its columns:
// `SELECT * FROM t, unnest(t.arr) AS u(a)` reports `t.arr`, which used to be
// dropped with the whole function.
func (a *Analyzer) processTableFunction(fn *nodes.TableFunctionRef) {
	if fn == nil || fn.Call == nil {
		return
	}
	alias := fn.Alias
	if alias == "" {
		// An unaliased function is addressed by its own name.
		alias = funcCallName(fn.Call)
		if alias == "" {
			return
		}
	}
	sp := a.currentScope()
	columns := fn.ColumnAliases
	if len(columns) == 0 {
		// A table function with no column list exposes the column its own name
		// gives it, which is how `SELECT u.unnest FROM t, unnest(t.arr) u` reads.
		columns = []string{funcCallName(fn.Call)}
	}
	var sources []scope.ColumnRef
	for _, argument := range fn.Call.Args {
		sources = append(sources, collectColumns(argument)...)
	}
	lineage := make([]model.ColumnRelation, 0, len(columns)*len(sources))
	for _, column := range columns {
		for _, ref := range sources {
			resolutions, err := sp.ResolveColumnRefs(ref)
			if err != nil {
				a.diagnostics.Unresolved("a table function argument", ref)
				continue
			}
			for _, res := range resolutions {
				if a.flattenTempSourceLineage(sp, res.Relation, res.Ref.Column, alias, column, nil, &lineage) {
					continue
				}
				lineage = append(lineage, scope.NewLineageEdge(
					res.Ref.Schema, res.Ref.Table, res.Ref.Column,
					"", alias, column,
					nil,
					true, // the table function is not a stored object
				))
			}
		}
	}

	tableRef := &scope.TableRef{
		Table:      alias,
		Alias:      alias,
		IsSubquery: true,
		Lineage:    lineage,
	}
	scope.AttachTempColumnLookup(tableRef, columns)
	sp.AddTable(tableRef)
}

// collectColumns recursively collects column references from an expression.
func collectColumns(expr nodes.Node) []scope.ColumnRef {
	columns := make([]scope.ColumnRef, 0)
	if expr == nil {
		return columns
	}
	nodes.Inspect(expr, func(n nodes.Node) bool {
		cr, ok := n.(*nodes.ColumnRef)
		if !ok {
			return true
		}
		if ref, ok := columnRefFromObjectName(cr.Name); ok {
			columns = append(columns, ref)
		}
		return true
	})
	return columns
}

// collectColumnSources resolves the columns an expression wrote. StarRocks has
// no dotted-path reading, so every reference is the column it names.
func (*Analyzer) collectColumnSources(expr nodes.Node, _ *scope.Scope) []columnSource {
	refs := collectColumns(expr)
	sources := make([]columnSource, 0, len(refs))
	for _, ref := range refs {
		sources = append(sources, columnSource{ref: ref})
	}
	return sources
}

// groupByKeys renders the GROUP BY items of a query specification in source
// order, the way this analyzer renders PARTITION BY and ORDER BY. A positional
// key stays "1" and an alias stays the alias, because that is what the query
// wrote. GROUP BY ... WITH ROLLUP has no representation here; the flag is not
// part of a key list.
//
// A grouping set — `ROLLUP(a, b)`, `CUBE(a, b)` or `GROUPING SETS ((a, b), (a))` —
// is a set of groupings rather than one key list, which the model cannot say, so
// the item names every column it groups by. That is the answer Doris gives the same
// query, and the two engines are the same traversal apart from this seam: recording
// the node's own text named the grouped expression ("ROLLUP(a,b)") instead of the
// columns in it, so the same statement answered differently on the two engines.
func (a *Analyzer) groupByKeys(items []nodes.Node) []string {
	if len(items) == 0 {
		return nil
	}
	keys := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	// An item that renders to nothing — the empty set of
	// `GROUPING SETS ((a), ())` — is a grouping with no column, so it contributes
	// no key, and a column the query names twice is still one key.
	add := func(names ...string) {
		for _, name := range names {
			if name == "" {
				continue
			}
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
			keys = append(keys, name)
		}
	}
	for _, item := range items {
		switch grouped := item.(type) {
		case *nodes.GroupingSetsExpr:
			for _, set := range grouped.Sets {
				add(a.nodeTexts(set)...)
			}
		case *nodes.FuncCallExpr:
			name := strings.ToUpper(funcCallName(grouped))
			if name != "ROLLUP" && name != "CUBE" {
				add(a.exprTextOf(item))
				continue
			}
			add(a.nodeTexts(grouped.Args)...)
		default:
			add(a.exprTextOf(item))
		}
	}
	return keys
}

// nodeTexts renders a list of nodes in source order. A node with no usable source
// span renders to nothing and is left out; the empty set of
// `GROUPING SETS ((a), ())` reaches here as an empty list.
func (a *Analyzer) nodeTexts(items []nodes.Node) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		out = append(out, a.exprTextOf(item))
	}
	return out
}
