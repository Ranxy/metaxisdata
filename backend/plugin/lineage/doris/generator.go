package doris

import (
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"

	nodes "github.com/bytebase/omni/doris/ast"
)

// processTableFunction registers a table-valued function in FROM as a query-local
// relation. The function names no stored relation, but it builds its rows from its
// arguments, so the columns the call reads are the source of its columns:
// `SELECT * FROM numbers("number" = "10")` reports nothing it can resolve, while a
// call written with a column argument reports it.
func (a *Analyzer) processTableFunction(call *nodes.FuncCallExpr, alias string) {
	name := funcCallName(call)
	if name == "" {
		return
	}
	if alias == "" {
		// An unaliased function is addressed by its own name.
		alias = name
	}
	a.addGeneratedRelation(call, alias, []string{tableFunctionColumn(call, name)}, "a table function argument")
}

// tableFunctionColumn names the column a FROM table function exposes. Doris gives
// such a function no column list, and its arguments are named — `numbers("number"
// = "2")` — where the engine names the exposed column after the argument's key:
// `SELECT u.number …` works on 4.1.4 and `u.numbers` is `Unknown column 'numbers'
// in 'u'`, checked against the live engine.
//
// Everything else keeps the function's own name as a placeholder, because the
// schema of a table function this analysis cannot read is exactly unknown: an
// argument list that is positional or several-deep names nothing, and the engine
// itself restricts these arguments to literals, so a FROM table function carries
// no column lineage on a statement Doris accepts. Only the LATERAL VIEW form,
// which declares its columns, reads a column argument.
func tableFunctionColumn(call *nodes.FuncCallExpr, name string) string {
	if len(call.Args) != 1 {
		return name
	}
	argument, ok := call.Args[0].(*nodes.BinaryExpr)
	if !ok || argument.Op != nodes.BinEq {
		return name
	}
	key, ok := argument.Left.(*nodes.Literal)
	if !ok || key.Kind != nodes.LitString || key.Value == "" {
		return name
	}
	return key.Value
}

// processLateralViews registers every LATERAL VIEW generator of a table reference
// as a query-local relation. The engine requires both a table alias and an AS
// column list, and a chain of generators is applied left to right, so a later
// generator can read the columns an earlier one declared.
//
// `FROM t LATERAL VIEW explode(t.arr) u AS elem` therefore reports `t.arr` as the
// source of `u.elem`, and the relation it declares is what a reference like
// `u.elem` resolves against.
func (a *Analyzer) processLateralViews(ref *nodes.TableRef) {
	for _, view := range ref.LateralViews {
		if view == nil || view.TableAlias == "" || len(view.Columns) == 0 {
			continue
		}
		a.addGeneratedRelation(view.Func, view.TableAlias, view.Columns, "a LATERAL VIEW generator argument")
	}
}

// addGeneratedRelation registers a query-local relation whose columns are derived
// from the arguments of a generator call: every declared column traces back to
// every column the call reads, and the relation carries that lineage so a
// reference to it is answered rather than reported as an unknown name.
//
// A generator with no resolvable argument — a literal-only call — contributes no
// edge: it produces rows from nothing this analysis can name.
func (a *Analyzer) addGeneratedRelation(call *nodes.FuncCallExpr, alias string, columns []string, subject string) {
	if call == nil {
		return
	}
	sp := a.currentScope()
	var sources []scope.ColumnRef
	for _, argument := range call.Args {
		sources = append(sources, a.collectColumnRefs(argument, sp)...)
		// The collector does not descend into a subquery, which omni keeps as
		// raw text, so a generator over one would silently read nothing. The
		// select list resolves an expression subquery the same way: the subquery's
		// own sources are what the value it yields comes from.
		sources = append(sources, a.expressionSubquerySources(argument, sp)...)
	}
	lineage := make([]model.ColumnRelation, 0, len(columns)*len(sources))
	for _, column := range columns {
		for _, ref := range sources {
			resolutions, err := sp.ResolveColumnRefs(ref)
			if err != nil {
				a.diagnostics.Unresolved(subject, ref)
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
					true, // the generator is not a stored object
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
