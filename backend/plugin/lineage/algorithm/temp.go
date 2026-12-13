package algorithm

import (
	"strings"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"
)

// AddEdgeFunc records one edge in the graph being built.
type AddEdgeFunc func(model.ColumnRelation)

// ExpandQueryLocalWildcard records one output column per column a query-local
// relation exposes, when the analyzer knows them, and reports whether it did.
//
// A `*` over a relation whose columns are known has to become one output column per
// column — the shape the catalog path already produces for a described base table. A
// writer that maps a query's outputs onto a declared target list reads one position per
// output column, so a single wildcard output column could only ever fill the list's
// first entry: `INSERT INTO dst (k, name) SELECT * FROM (SELECT k, name FROM src) d`
// recorded `src.name -> dst.k` and no edge to `dst.name` in every dialect that kept
// the wildcard whole.
//
// Two relations keep the single wildcard output column and the whole-lineage reading
// that answers it, because neither can be read column by column:
//
//   - A relation whose columns are unknown: nothing can say which column is which.
//   - A relation whose exposed names repeat, compared the way the trace compares a
//     column name with a lineage edge's target. A query-local relation's lineage is
//     addressed by target name, so two columns exposing one name answer with each
//     other's sources; expanding them would hand the same lineage to both entries of a
//     declared target list. The shape is real SQL — PostgreSQL 16, Doris 4.1.4 and
//     StarRocks 4.1 all return two columns for `SELECT * FROM (SELECT 1 AS x, 2 AS x) d`
//     — so it keeps the reading it had rather than a guess.
//
// except names the columns the statement excluded (`SELECT * EXCEPT (…)`), matched
// case-insensitively the way the engines match the identifiers in that list. A list that
// excludes every column leaves no output column at all; the engines reject such a
// statement (Doris: "All slots in * EXCEPT clause are excepted", StarRocks: "EXCLUDE
// clause removes all columns from query scope"), so that empty result is the reading of
// a shape no executable input reaches.
func ExpandQueryLocalWildcard(sp *scope.Scope, tableRef *scope.TableRef, except []string) bool {
	if !tableRef.IsCTE && !tableRef.IsSubquery {
		return false
	}
	names := tableRef.ColumnNames()
	if names == nil || !uniqueColumnNames(names) {
		return false
	}
	for _, name := range names {
		if isExcludedColumn(except, name) {
			continue
		}
		sp.AddOutputColumn(scope.OutputColumn{
			Alias:   name,
			Sources: scope.NewColumnSources([]scope.ColumnRef{scope.QueryLocalColumnRef(tableRef, name)}, nil),
		})
	}
	return true
}

// isExcludedColumn reports whether a `* EXCEPT (…)` list names a column.
func isExcludedColumn(except []string, name string) bool {
	for _, excluded := range except {
		if strings.EqualFold(excluded, name) {
			return true
		}
	}
	return false
}

// uniqueColumnNames reports whether no two exposed names compare equal, which is the
// comparison the lineage trace makes between a column name and an edge's target.
func uniqueColumnNames(names []string) bool {
	for i, name := range names {
		for _, other := range names[i+1:] {
			if strings.EqualFold(name, other) {
				return false
			}
		}
	}
	return true
}

// answeringLineage returns the entries of a query-local relation's lineage that
// answer a reference to column. A wildcard entry answers the columns the relation's
// lineage could not name, but never a name the relation exposes without a source
// column behind it — WITH ORDINALITY's ordinality — because forwarding the wildcard
// would give that column a source it does not read.
func answeringLineage(tableRef *scope.TableRef, column string) []model.ColumnRelation {
	edges := model.AnsweringLineage(tableRef.Lineage, column)
	if column == model.WildcardColumn || !tableRef.IsSourceLessColumn(column) {
		return edges
	}
	named := edges[:0]
	for _, edge := range edges {
		if edge.Target.Name != model.WildcardColumn {
			named = append(named, edge)
		}
	}
	return named
}

// TraceThroughTableLineage records a query-local relation's own lineage against
// the statement's result rows, combining each edge's transformations with the
// ones the reference adds.
func TraceThroughTableLineage(newEdge NewEdgeFunc, add AddEdgeFunc, tableRef *scope.TableRef, columnName, outputAlias string, transform []model.Transformation) {
	for _, edge := range answeringLineage(tableRef, columnName) {
		actualOutput := outputAlias
		// For wildcard expansion, use the actual column name from the edge.
		if columnName == model.WildcardColumn && outputAlias == model.WildcardColumn {
			actualOutput = edge.Target.Name
		}

		add(newEdge(
			scope.RelationKeyOf(edge.Source.Table).Qualifier, edge.Source.Table.Name, edge.Source.Name,
			"", model.ResultTableName, actualOutput,
			model.CombineTransformations(edge.Transformation, transform),
			true,
		))
	}
}

// TraceThroughTableLineageToTarget records a query-local relation's own lineage
// against a specific real target table, so an edge never names a CTE or a
// derived-table alias as if it were a stored object.
func TraceThroughTableLineageToTarget(newEdge NewEdgeFunc, add AddEdgeFunc, tableRef *scope.TableRef, columnName, targetQualifier, targetTable, targetColumn string, transform []model.Transformation) {
	for _, edge := range answeringLineage(tableRef, columnName) {
		actualTargetColumn := targetColumn
		if columnName == model.WildcardColumn && targetColumn == model.WildcardColumn {
			actualTargetColumn = edge.Target.Name
		}

		add(newEdge(
			scope.RelationKeyOf(edge.Source.Table).Qualifier, edge.Source.Table.Name, edge.Source.Name,
			targetQualifier, targetTable, actualTargetColumn,
			model.CombineTransformations(edge.Transformation, transform),
			targetTable == model.ResultTableName,
		))
	}
}

// FlattenTempSourceLineage appends a query-local relation's lineage, resolved
// down to stored relations, to a temporary relation's own lineage. It reports
// whether the source was a query-local relation and was therefore handled.
func FlattenTempSourceLineage(newEdge NewEdgeFunc, sp *scope.Scope, relation *scope.TableRef, columnName, targetTable, targetColumn string, transform []model.Transformation, lineage *[]model.ColumnRelation) bool {
	if relation == nil || (!relation.IsSubquery && !relation.IsCTE) {
		return false
	}
	appendFlattenedLineage(newEdge, lineage, sp, relation, columnName, targetTable, targetColumn, transform)
	return true
}

func appendFlattenedLineage(newEdge NewEdgeFunc, lineage *[]model.ColumnRelation, sp *scope.Scope, tableRef *scope.TableRef, columnName, targetTable, targetColumn string, transform []model.Transformation) {
	for _, edge := range answeringLineage(tableRef, columnName) {
		actualTarget := targetColumn
		if columnName == model.WildcardColumn && targetColumn == model.WildcardColumn {
			actualTarget = edge.Target.Name
		}

		combinedTransform := model.CombineTransformations(edge.Transformation, transform)

		// A temporary relation can be built on another one, so the search
		// continues until an edge names a stored relation.
		if nestedRef, ok := sp.FindRelation(scope.RelationKeyOf(edge.Source.Table)); ok && (nestedRef.IsCTE || nestedRef.IsSubquery) {
			appendFlattenedLineage(newEdge, lineage, sp, nestedRef, edge.Source.Name, targetTable, actualTarget, combinedTransform)
			continue
		}

		*lineage = append(*lineage, newEdge(
			scope.RelationKeyOf(edge.Source.Table).Qualifier, edge.Source.Table.Name, edge.Source.Name,
			"", targetTable, actualTarget,
			combinedTransform,
			true,
		))
	}
}

// FlattenTempSources replaces a source that resolved to a query-local relation
// with the stored relations that relation's own lineage came from, combining the
// transformations along the way. A query-local relation's name is an alias that
// exists only in the scope the query wrote it in, so a reference carried into an
// enclosing scope must not keep it: resolving the alias again there can bind to
// an unrelated real relation that happens to share the name.
func FlattenTempSources(sp *scope.Scope, ref scope.ColumnRef, relation *scope.TableRef, transform []model.Transformation) []scope.ColumnSource {
	if relation == nil || (!relation.IsCTE && !relation.IsSubquery) {
		return []scope.ColumnSource{{Ref: ref, Transform: transform}}
	}

	var out []scope.ColumnSource
	for _, edge := range answeringLineage(relation, ref.Column) {
		combinedTransform := model.CombineTransformations(edge.Transformation, transform)
		nested, ok := sp.FindRelation(scope.RelationKeyOf(edge.Source.Table))
		if ok && (nested.IsCTE || nested.IsSubquery) {
			nestedRef := scope.ColumnRef{Schema: scope.RelationKeyOf(edge.Source.Table).Qualifier, Table: edge.Source.Table.Name, Column: edge.Source.Name}
			out = append(out, FlattenTempSources(sp, nestedRef, nested, combinedTransform)...)
			continue
		}
		out = append(out, scope.ColumnSource{
			Ref: scope.ColumnRef{
				// The qualifier is the one the edge recorded, which is the identifier's
				// database for a MySQL-family or ClickHouse statement and its schema for
				// PostgreSQL. Reading only Schema dropped every database-qualified source,
				// and a `db.orders` then bound in the registry as the other database's
				// `orders`.
				Schema:   scope.RelationKeyOf(edge.Source.Table).Qualifier,
				Table:    edge.Source.Table.Name,
				Column:   edge.Source.Name,
				Resolved: true,
			},
			Transform: combinedTransform,
		})
	}
	return out
}
