package doris

import (
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"

	nodes "github.com/bytebase/omni/doris/ast"
)

// processTableFunction registers a table-valued function in FROM as a query-local
// relation. The pinned grammar models its arguments as property items — `numbers
// ("number" = "10")`, `BACKENDS()` — so the function reads no column and contributes
// no lineage: it is a table the statement built, not a stored relation.
func (a *Analyzer) processTableFunction(ref *nodes.TableRef) {
	name := funcCallName(ref.Func)
	if name == "" {
		return
	}
	alias := ref.Alias
	if alias == "" {
		// An unaliased function is addressed by its own name.
		alias = name
	}
	tableRef := &scope.TableRef{
		Table:      alias,
		Alias:      alias,
		IsSubquery: true,
	}
	scope.AttachTempColumnLookup(tableRef, []string{tableFunctionColumn(ref.FuncProperties, name)})
	a.currentScope().AddTable(tableRef)
}

// tableFunctionColumn names the column a FROM table function exposes. Doris gives
// such a function no column list, and a single named property names the exposed
// column: `SELECT u.number …` works on 4.1.4 where `u.numbers` is `Unknown column
// 'numbers' in 'u'`, checked against the live engine.
//
// Everything else keeps the function's own name as a placeholder, because the schema
// of a table function this analysis cannot read is exactly unknown.
func tableFunctionColumn(properties []*nodes.Property, name string) string {
	if len(properties) != 1 || properties[0] == nil || properties[0].Key == "" {
		return name
	}
	return properties[0].Key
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
