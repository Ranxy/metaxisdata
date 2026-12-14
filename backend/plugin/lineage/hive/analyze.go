package hive

import (
	"context"
	"strings"

	hiveparser "github.com/bytebase/omni/hive/parser"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/algorithm"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/catalog"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"
)

const (
	resultTableName   = model.ResultTableName
	deletionFieldName = model.DeletionColumnName
	wildcardColumn    = model.WildcardColumn
	// fileSourceName is the source marker a data-loading statement's edges carry, shared
	// with the MySQL family, PostgreSQL's COPY and MSSQL's load so every engine names a
	// statement's file the same way.
	fileSourceName = model.FileSourceName
)

// Analyzer analyzes one HiveQL statement.
type Analyzer struct {
	ctx         context.Context
	sql         string
	tokens      []hiveparser.Token
	scopeStack  []*scope.Scope
	edges       *algorithm.EdgeSet
	errors      []string
	catalog     *catalog.Cache
	influences  *algorithm.Influences
	diagnostics *algorithm.Diagnostics

	// inTargetContext suppresses result edges while a statement's query is analyzed:
	// its columns are mapped onto the object the statement writes instead.
	inTargetContext bool
	// inSetOpArm suppresses an arm's own result edges: the merged operation emits them.
	inSetOpArm bool

	// generatedAliases holds the output names this analyzer invented (`_c0`, `_c1`)
	// rather than read: they name a statement's own result and must not be recorded as
	// a stored object's column.
	generatedAliases map[string]struct{}

	// mergedJoinColumns holds, for each column a `JOIN … USING` merges, the relation
	// columns it stands for. The joined row carries the column once although both
	// relations have it, so a wildcard over the join must not emit it twice, and a bare
	// reference to it reads one column of each relation — which the USING list decides,
	// whether or not the registry describes them.
	mergedJoinColumns map[string][]scope.ColumnRef

	// namedWindows holds the WINDOW clause's definitions for the query being analyzed,
	// keyed by folded name: `OVER w` reads its keys from the entry `w` names.
	namedWindows map[string]*exprSpan
}

// Analyze parses a single HiveQL statement and returns its column relations.
func Analyze(ctx context.Context, sql string, cat catalog.Provide) ([]model.ColumnRelation, error) {
	return NewAnalyzer(ctx, sql, cat).AnalyzeRelations()
}

// NewAnalyzer creates a HiveQL lineage analyzer for a single statement.
func NewAnalyzer(ctx context.Context, sql string, catalogProvide catalog.Provide) *Analyzer {
	diagnostics := algorithm.NewDiagnostics()
	root := scope.NewScope(nil)
	analyzer := &Analyzer{
		ctx:               ctx,
		sql:               sql,
		scopeStack:        []*scope.Scope{root},
		edges:             algorithm.NewEdgeSet(),
		catalog:           catalog.NewCache(catalogProvide),
		influences:        algorithm.NewInfluences(diagnostics),
		diagnostics:       diagnostics,
		generatedAliases:  map[string]struct{}{},
		mergedJoinColumns: map[string][]scope.ColumnRef{},
	}
	return analyzer
}

// AnalyzeRelations parses the SQL and returns its column relations.
//
// The pinned grammar validates first, so a statement Hive's own grammar refuses is a
// hard error and never a partial answer. A statement the grammar accepts but this
// package cannot represent is a reported gap instead: the input is real HiveQL, and
// the analysis simply does not model that shape.
func (a *Analyzer) AnalyzeRelations() ([]model.ColumnRelation, error) {
	if _, err := hiveparser.Parse(a.sql); err != nil {
		return nil, errors.Wrap(err, "failed to parse HiveQL")
	}
	tokens, err := hiveparser.Tokenize(a.sql)
	if err != nil {
		return nil, errors.Wrap(err, "failed to tokenize HiveQL")
	}
	a.tokens = tokens

	p := &parser{sql: a.sql, tokens: tokens}
	statement, err := p.parseStatement()
	if err != nil {
		a.diagnostics.NotModelled("a statement shape the analyzer does not model", err.Error())
		return a.partialOrComplete()
	}
	a.dispatch(statement)
	return a.partialOrComplete()
}

// partialOrComplete returns the edges with what could not be represented beside them.
func (a *Analyzer) partialOrComplete() ([]model.ColumnRelation, error) {
	if len(a.errors) > 0 {
		return nil, errors.Errorf("analysis errors: %s", strings.Join(a.diagnostics.AppendTo(a.errors), "; "))
	}
	if notes, omitted := a.diagnostics.Notes(); len(notes) > 0 {
		return a.edges.Edges(), &lineage.UnsupportedStatementError{Diagnostics: notes, Omitted: omitted}
	}
	return a.edges.Edges(), nil
}

// dispatch routes a parsed statement to its analyzer.
func (a *Analyzer) dispatch(statement *statement) {
	switch {
	case statement == nil:
	case statement.query != nil:
		a.processQuery(statement.query)
	case statement.create != nil:
		a.processCreate(statement.create)
	case statement.insert != nil:
		a.processInsert(statement.insert)
	case statement.multi != nil:
		a.processMultiInsert(statement.multi)
	case statement.update != nil:
		a.processUpdate(statement.update)
	case statement.delete != nil:
		a.processDelete(statement.delete)
	case statement.load != nil:
		a.processLoadData(statement.load)
	default:
		// A statement that writes and reads no table: DDL, permissions, SET.
	}
}

// processLoadData records that a table's rows came from a file. Hive's LOAD DATA is the way
// rows enter a warehouse — a landing hop is a file drop — and the file names no relation, so
// the model has one source for it: the edge is `__file__ → target`, the shape PostgreSQL's
// COPY and MySQL's LOAD DATA record.
//
// Hive writes no target column list, so the file fills the table's row and the edge is the
// wildcard one. A `PARTITION (col = value)` clause writes constants, which read no relation
// and so add no edge of their own.
func (a *Analyzer) processLoadData(load *loadData) {
	if load == nil || load.name.empty() {
		return
	}
	a.addEdge(scope.NewLineageEdge(
		"", fileSourceName, wildcardColumn,
		load.name.qualifier(), load.name.last(), wildcardColumn,
		nil,
		load.name.last() == resultTableName,
	))
}

// processQuery registers the query's common table expressions and analyzes its body.
func (a *Analyzer) processQuery(q *query) {
	if q == nil {
		return
	}
	for _, defined := range q.ctes {
		a.processCTE(defined)
	}
	a.processSetExpr(q.body)
}

// processSetExpr analyzes a query body, merging its leaves positionally so each
// leaf's sources stay attributed to it.
func (a *Analyzer) processSetExpr(body *setExpr) {
	if body == nil {
		return
	}
	leaves := setLeaves(body)
	if len(leaves) == 0 {
		return
	}
	if len(leaves) == 1 {
		a.processQueryPrimary(leaves[0].primary)
		return
	}
	sp := a.currentScope()
	armColumns := make([][]scope.OutputColumn, 0, len(leaves))
	armTransforms := make([][]model.Transformation, 0, len(leaves))
	for i, leaf := range leaves {
		previous := a.inSetOpArm
		a.inSetOpArm = true
		if i == 0 {
			a.processQueryPrimary(leaf.primary)
			// The leaf's references are resolved in the scope it was read in: the
			// enclosing scope no longer holds the leaf's relations, so leaving them
			// unresolved would bind them to whatever else happens to share the name.
			armColumns = append(armColumns, algorithm.ResolveOutputColumns(sp, sp.GetOutputColumns()))
		} else {
			a.pushScope()
			leafScope := a.currentScope()
			a.processQueryPrimary(leaf.primary)
			a.popScope()
			a.influences.Inherit(leafScope, sp)
			armColumns = append(armColumns, algorithm.ResolveOutputColumns(leafScope, leafScope.GetOutputColumns()))
		}
		a.inSetOpArm = previous
		armTransforms = append(armTransforms, leaf.chain)
	}
	algorithm.MergeSetOpColumns(sp, armColumns, armTransforms)
	// The leaves suppressed their own result edges; the merged operation emits them once.
	a.generateEdges(sp)
}

// setLeaf is one query primary of a body, with the set operations that bind it, from
// the outermost inward.
type setLeaf struct {
	primary *queryPrimary
	chain   []model.Transformation
}

// setLeaves lists a body's query primaries left to right, each with its own chain of
// set operations. Walking the parsed tree rather than the token order is what keeps
// each operation attached to the arms it actually combines: in `a UNION b INTERSECT c`
// the INTERSECT binds b and c, and a takes part in the union only.
func setLeaves(body *setExpr) []setLeaf {
	leaves := make([]setLeaf, 0, 4)
	var walk func(node *setExpr, chain []model.Transformation)
	walk = func(node *setExpr, chain []model.Transformation) {
		if node == nil {
			return
		}
		if node.leaf != nil {
			leaves = append(leaves, setLeaf{primary: node.leaf, chain: chain})
			return
		}
		next := chain
		if node.op != nil {
			next = algorithm.ArmChain(chain, setOpTransformation(*node.op))
		}
		walk(node.left, next)
		walk(node.right, next)
	}
	walk(body, nil)
	return leaves
}

// setOpTransformation builds the transformation of one set operation.
func setOpTransformation(op setOp) model.Transformation {
	switch op.kind {
	case setOpIntersect:
		return model.NewIntersectTransformation(op.all)
	case setOpExcept:
		return model.NewExceptTransformation(op.all)
	default:
		return model.NewUnionTransformation(op.all)
	}
}

// processQueryPrimary analyzes one leaf of a query body.
func (a *Analyzer) processQueryPrimary(primary *queryPrimary) {
	if primary == nil {
		return
	}
	if primary.nested != nil {
		a.processQuery(primary.nested)
		return
	}
	a.processSelect(primary.selectStmt)
}

// processSelect analyzes one SELECT clause group: its relations, its row predicates
// and its output columns.
func (a *Analyzer) processSelect(stmt *selectStmt) {
	if stmt == nil {
		return
	}
	sp := a.currentScope()
	previousMerged := a.mergedJoinColumns
	a.mergedJoinColumns = map[string][]scope.ColumnRef{}
	previousWindows := a.namedWindows
	a.namedWindows = map[string]*exprSpan{}
	defer func() {
		a.mergedJoinColumns = previousMerged
		a.namedWindows = previousWindows
	}()
	// The windows are registered before the list is read: an `OVER w` in the select list
	// resolves against the clause that defines w.
	for _, window := range stmt.windows {
		a.namedWindows[strings.ToLower(window.name)] = window.spec
	}
	if stmt.from != nil {
		a.processFromClause(stmt.from)
	}
	if stmt.where != nil {
		a.collectPredicates(stmt.where, sp, model.NewFilterTransformation(a.expressionText(stmt.where)), false)
	}
	groupKeys := a.groupKeys(stmt.groupBy)
	for _, item := range stmt.items {
		a.processSelectItem(item, sp, groupKeys)
	}
	// HAVING is the one clause that may name a select-list alias.
	if stmt.having != nil {
		a.collectPredicates(stmt.having, sp, model.NewFilterTransformation(a.expressionText(stmt.having)), true)
	}
	a.generateEdges(sp)
}

// groupKeys returns the grouping expressions an aggregate column records.
func (a *Analyzer) groupKeys(exprs []*exprSpan) []string {
	if len(exprs) == 0 {
		return nil
	}
	keys := make([]string, 0, len(exprs))
	seen := make(map[string]struct{}, len(exprs))
	for _, expr := range exprs {
		text := a.expressionText(expr)
		if text == "" {
			continue
		}
		// A grouping set names its keys once, however many of its groupings repeat one.
		if _, ok := seen[text]; ok {
			continue
		}
		seen[text] = struct{}{}
		keys = append(keys, text)
	}
	return keys
}

// processSelectItem adds the output column one select item produces.
func (a *Analyzer) processSelectItem(item *selectItem, sp *scope.Scope, groupKeys []string) {
	if item == nil {
		return
	}
	if item.star {
		a.expandWildcard(item.qualifier, sp)
		return
	}
	position := len(sp.GetOutputColumns())
	sp.AddOutputColumn(a.outputColumnFor(item.expr, item.alias, item.alias != "", sp, groupKeys, position))
}

// outputColumnFor builds the output column one expression produces.
func (a *Analyzer) outputColumnFor(span *exprSpan, alias string, aliased bool, sp *scope.Scope, groupKeys []string, position int) scope.OutputColumn {
	if !span.valid() {
		return scope.OutputColumn{Alias: alias}
	}
	if !aliased && alias == "" {
		alias = a.inferredAlias(span, position)
	}
	sources := a.collectColumns(span, sp)
	derived := a.isDerived(span)
	// A table-wide aggregate depends on the rows of every relation in scope although it
	// names no column; any other source-less expression (a literal, a constant function)
	// depends on nothing and must not invent a dependency. An aggregate inside a
	// subquery is that subquery's, not this relation's, so it is not read as one.
	if derived && len(sources) == 0 && a.containsAggregate(span) && !a.spanHasSubquery(span) {
		for _, tableRef := range sp.Tables() {
			sources = append(sources, queryLocalWildcardSourceRef(tableRef))
		}
	}
	column := scope.OutputColumn{
		Alias:     alias,
		Sources:   scope.NewColumnSources(sources, nil),
		IsDerived: derived,
	}
	if derived {
		column.SetTransform([]model.Transformation{a.classifyExpression(span, groupKeys)})
	}
	return column
}

// expandWildcard expands `*` or `t.*` against the relations in scope.
func (a *Analyzer) expandWildcard(qualifier string, sp *scope.Scope) {
	if qualifier != "" {
		tableRef, ok := sp.FindTable(qualifier)
		if !ok {
			a.diagnostics.UnresolvedQualifier("a wildcard qualifier", qualifier)
			return
		}
		a.expandOneWildcard(tableRef, sp, nil)
		return
	}
	// A USING column belongs to the merged row once, however many of the joined
	// relations have it, so the first relation to contribute it keeps it.
	emitted := make(map[string]bool, 16)
	for _, tableRef := range sp.Tables() {
		a.expandOneWildcard(tableRef, sp, func(column string) bool {
			if !emitted[column] {
				emitted[column] = true
				return false
			}
			return len(a.mergedJoinColumns[column]) > 0
		})
	}
}

// expandOneWildcard adds one column per column the relation exposes, falling back to
// a bulk wildcard edge when its columns are unknown.
func (a *Analyzer) expandOneWildcard(tableRef *scope.TableRef, sp *scope.Scope, skip func(column string) bool) {
	if a.expandWildcardWithCatalog(tableRef, sp, skip) {
		return
	}
	if algorithm.ExpandQueryLocalWildcard(sp, tableRef, skippedColumns(tableRef, skip)) {
		return
	}
	sp.AddOutputColumn(scope.OutputColumn{
		Alias:   wildcardColumn,
		Sources: scope.NewColumnSources([]scope.ColumnRef{queryLocalWildcardSourceRef(tableRef)}, nil),
	})
}

// skippedColumns names the columns a caller's skip predicate drops, so a query-local
// relation's wildcard drops them the way the catalog path does. A `JOIN … USING` column
// is one case: the merged row carries it once, although a derived table or a CTE on
// either side of the join lists it, and expanding it twice would put every later column
// of the statement one position off.
func skippedColumns(tableRef *scope.TableRef, skip func(column string) bool) []string {
	if skip == nil {
		return nil
	}
	var skipped []string
	for _, name := range tableRef.ColumnNames() {
		if skip(name) {
			skipped = append(skipped, name)
		}
	}
	return skipped
}

// expandWildcardWithCatalog expands a wildcard from catalog metadata, reporting false
// when the metadata is unavailable so the caller keeps a bulk edge.
func (a *Analyzer) expandWildcardWithCatalog(tableRef *scope.TableRef, sp *scope.Scope, skip func(column string) bool) bool {
	if a.catalog == nil || tableRef.IsSubquery || tableRef.IsCTE {
		return false
	}
	meta := a.catalogTable(tableRef)
	if meta == nil {
		return false
	}
	for _, column := range meta.Columns {
		if skip != nil && skip(column.Name) {
			continue
		}
		sp.AddOutputColumn(scope.OutputColumn{
			Alias: column.Name,
			// The catalog named the column, so the reference is the column itself and
			// not the relation's wildcard: a consumer of the edge needs to know which
			// column the output column came from.
			Sources: scope.NewColumnSources([]scope.ColumnRef{{
				Schema:   tableRef.Schema,
				Table:    tableRef.Table,
				Column:   column.Name,
				Resolved: true,
			}}, nil),
		})
	}
	return len(meta.Columns) > 0
}

// offersAnyColumn reports whether a relation in scope has a column of this name, and
// whether any relation in scope could answer at all. It is how a keyword that spells a
// column is told from one that structures the expression: the lexer cannot tell them
// apart, and a relation that has the column can.
//
// The second answer is not the first one's negation. A relation the registry does not
// describe, and a query-local relation whose column list is unknown, leave the question
// open — which is a gap to report, not the finding that no relation has the column.
func (a *Analyzer) offersAnyColumn(sp *scope.Scope, name string) (offers, undecided bool) {
	for _, tableRef := range sp.Tables() {
		if offersColumn(tableRef.ColumnNames(), name) {
			return true, false
		}
		if a.catalog == nil || tableRef.IsSubquery || tableRef.IsCTE {
			undecided = true
			continue
		}
		meta, err := a.catalog.GetTable(a.ctx, model.ObjectIdentifier{Database: tableRef.Schema, Name: tableRef.Table})
		if err != nil || meta == nil {
			undecided = true
			continue
		}
		for _, column := range meta.Columns {
			if column.Name == name {
				return true, false
			}
		}
	}
	return false, undecided
}

// queryLocalWildcardSourceRef builds the source reference for a wildcard over one
// FROM relation.
func queryLocalWildcardSourceRef(tableRef *scope.TableRef) scope.ColumnRef {
	if tableRef.IsSubquery || tableRef.IsCTE {
		return scope.QueryLocalColumnRef(tableRef, wildcardColumn)
	}
	return scope.WildcardSourceRef(tableRef)
}

// processFromClause registers the relations a FROM clause introduces.
func (a *Analyzer) processFromClause(from *fromClause) {
	if from == nil {
		return
	}
	for _, item := range from.items {
		a.processFromItem(item)
	}
}

// processFromItem registers one node of a FROM tree.
func (a *Analyzer) processFromItem(item *fromItem) {
	if item == nil {
		return
	}
	if item.join != nil {
		a.processFromItem(item.left)
		a.processFromItem(item.right)
		sp := a.currentScope()
		if item.join.on != nil {
			a.collectPredicates(item.join.on, sp, model.NewJoinTransformation(a.expressionText(item.join.on)), false)
		}
		for _, column := range item.join.using {
			merged := a.mergedJoinColumnRefs(item.left, item.right, column)
			a.mergedJoinColumns[column] = merged
			// The rows the join keeps depend on the key of both sides, whether or not the
			// registry describes them; every other column of the join reaches this loop as
			// its own reference.
			if len(merged) == 0 {
				merged = []scope.ColumnRef{{Column: column}}
			}
			for _, ref := range merged {
				a.influences.Resolve(sp, ref, model.NewJoinTransformation("USING ("+column+")"), false)
			}
		}
		return
	}
	switch {
	case item.relation != nil:
		a.addTable(item.relation)
	case item.derived != nil:
		a.addDerivedTable(item.derived)
	case item.tableFunc != nil:
		a.addTableFunction(item.tableFunc)
	default:
		// A FROM item that names no relation of its own.
	}
	for _, lateral := range item.lateralViews {
		a.processLateralView(lateral)
	}
}

// mergedJoinColumnRefs returns the columns one USING column merges: one from each
// relation the join combines. Recording them here keeps a bare reference to that column
// attributed the same way whether or not the registry describes the relations, which the
// scope's own resolution cannot do for a relation whose columns it does not have.
func (a *Analyzer) mergedJoinColumnRefs(left, right *fromItem, column string) []scope.ColumnRef {
	refs := make([]scope.ColumnRef, 0, 2)
	for _, side := range []*fromItem{left, right} {
		for _, name := range fromItemRelationNames(side) {
			if _, ok := a.currentScope().FindTable(name); !ok {
				continue
			}
			refs = append(refs, scope.ColumnRef{Table: name, Column: column})
		}
	}
	return refs
}

// fromItemRelationNames returns the names a FROM subtree exposes to its query: each
// leaf's alias, or the name the analyzer registers the relation under when it has none.
func fromItemRelationNames(input *fromItem) []string {
	if input == nil {
		return nil
	}
	if input.join != nil {
		return append(fromItemRelationNames(input.left), fromItemRelationNames(input.right)...)
	}
	if input.relation != nil {
		if input.relation.alias != "" {
			return []string{input.relation.alias}
		}
		if name := input.relation.name.last(); name != "" {
			return []string{name}
		}
	}
	if input.derived != nil {
		if input.derived.alias != "" {
			return []string{input.derived.alias}
		}
		return []string{"derived"}
	}
	if input.tableFunc != nil {
		if input.tableFunc.alias != "" {
			return []string{input.tableFunc.alias}
		}
		return []string{"table_function"}
	}
	return nil
}

// addTable registers a base table or a reference to a common table expression.
//
// A name's qualifier is the database the relation lives in, and nothing requires it to
// be the analyzed object's own database: a Hive view routinely reads a table of another
// database, and the metastore qualifies every relation of a stored definition with its
// database. An unqualified name is the analysis context's database, which the catalog
// fills in.
func (a *Analyzer) addTable(ref *tableRef) {
	if ref == nil || ref.name.empty() {
		return
	}
	// Only an unqualified name can name a query-local relation.
	if ref.name.qualifier() == "" {
		if cte, ok := a.currentScope().FindCTE(ref.name.last()); ok {
			// Reading a CTE's rows carries the predicates that shaped them.
			a.influences.InheritCTE(a.currentScope(), cte)
			alias := ref.alias
			if alias == "" {
				alias = cte.Name
			}
			tableRef := &scope.TableRef{Table: cte.Name, Alias: alias, IsCTE: true, Lineage: cte.Lineage}
			scope.AttachTempColumnLookup(tableRef, cte.Columns)
			a.currentScope().AddTable(tableRef)
			return
		}
	}
	tableRef := &scope.TableRef{Schema: ref.name.qualifier(), Table: ref.name.last(), Alias: ref.alias}
	a.canonicalRelation(tableRef)
	a.attachColumnLookup(tableRef)
	a.currentScope().AddTable(tableRef)
}

// addDerivedTable registers a derived table as a query-local relation carrying its
// body's lineage.
func (a *Analyzer) addDerivedTable(derived *derivedTable) {
	if derived == nil || derived.query == nil {
		return
	}
	a.pushScope()
	a.processQuery(derived.query)
	subScope := a.popScope()
	if subScope == nil {
		return
	}
	a.influences.Inherit(subScope, a.currentScope())
	alias := derived.alias
	if alias == "" {
		alias = "derived"
	}
	names := scope.OutputColumnNames(derived.columns, subScope.GetOutputColumns())
	tableRef := &scope.TableRef{
		Table:      alias,
		Alias:      alias,
		IsSubquery: true,
		Lineage:    a.tempTableLineage(subScope, names, alias),
	}
	scope.AttachTempColumnLookup(tableRef, names)
	a.currentScope().AddTable(tableRef)
}

// addTableFunction registers a table-generating function. Its own columns are unknown
// without the function's contract, so its arguments are recorded as the sources of a
// wildcard column: the relation is real even when its column list is not.
func (a *Analyzer) addTableFunction(function *tableFunction) {
	if function == nil {
		return
	}
	alias := function.alias
	if alias == "" {
		alias = "table_function"
	}
	sources := a.collectColumns(function.call, a.currentScope())
	lineage := a.sourceLineage(a.currentScope(), sources, resultTableName, wildcardColumn, nil)
	tableRef := &scope.TableRef{Table: alias, Alias: alias, IsSubquery: true, Lineage: lineage}
	a.currentScope().AddTable(tableRef)
}

// processLateralView registers a LATERAL VIEW's columns as a query-local relation. A
// lateral view applies a UDTF to its arguments, so the columns the arguments read are
// the sources of the columns the AS list names.
func (a *Analyzer) processLateralView(lateral *lateralView) {
	if lateral == nil {
		return
	}
	sp := a.currentScope()
	alias := lateral.alias
	if alias == "" {
		alias = "lateral_view"
	}
	columns := lateral.columns
	if len(columns) == 0 {
		columns = []string{wildcardColumn}
	}
	sources := a.collectColumns(lateral.call, sp)
	lineage := make([]model.ColumnRelation, 0, len(columns)*len(sources))
	for _, column := range columns {
		lineage = append(lineage, a.sourceLineage(sp, sources, resultTableName, column, nil)...)
	}
	tableRef := &scope.TableRef{Table: alias, Alias: alias, IsSubquery: true, Lineage: lineage}
	scope.AttachTempColumnLookup(tableRef, columns)
	sp.AddTable(tableRef)
}

// sourceLineage turns an expression's column references into lineage edges from the
// stored relations behind them to one target column, flattening a nested query-local
// source so the edge never names a relation the registry does not hold.
func (a *Analyzer) sourceLineage(sp *scope.Scope, sources []scope.ColumnRef, targetTable, targetColumn string, transform []model.Transformation) []model.ColumnRelation {
	lineage := make([]model.ColumnRelation, 0, len(sources))
	for _, source := range sources {
		resolutions, err := sp.ResolveColumnRefs(source)
		if err != nil {
			a.diagnostics.Unresolved("a table-generating expression", source)
			continue
		}
		for _, resolution := range resolutions {
			if a.flattenTempSourceLineage(sp, resolution.Relation, resolution.Ref.Column, targetTable, targetColumn, transform, &lineage) {
				continue
			}
			lineage = append(lineage, scope.NewLineageEdge(
				resolution.Ref.Schema, resolution.Ref.Table, resolution.Ref.Column,
				"", targetTable, targetColumn, transform, true,
			))
		}
	}
	return lineage
}

// processCTE analyzes a common table expression and registers it.
func (a *Analyzer) processCTE(defined *cte) {
	if defined == nil || defined.name == "" {
		return
	}
	definition := &scope.CTEDefinition{Name: defined.name, Columns: defined.columns}
	if defined.query == nil {
		a.currentScope().AddCTE(definition)
		return
	}
	a.pushScope()
	a.currentScope().AddCTE(definition)
	a.processQuery(defined.query)
	cteScope := a.popScope()
	// An unreferenced CTE shapes rows nobody reads, so its predicates belong to the
	// definition and reach the statement only if the reference does.
	a.influences.BindCTE(definition, cteScope)
	outputs := cteScope.GetOutputColumns()
	definition.Columns = scope.ExposedColumnNames(defined.columns, outputs)
	definition.Lineage = a.tempTableLineage(cteScope, scope.OutputColumnNames(defined.columns, outputs), defined.name)
	a.currentScope().AddCTE(definition)
}

// processCreate maps a view's or a created table's query onto the object it defines.
func (a *Analyzer) processCreate(created *createDef) {
	if created == nil || created.query == nil {
		return
	}
	previous := a.inTargetContext
	a.inTargetContext = true
	a.processQuery(created.query)
	a.inTargetContext = previous
	a.generateEdgesForTarget(a.currentScope(), created.name.qualifier(), created.name.last(), created.columns)
}

// processInsert maps an INSERT's query onto the table it writes.
func (a *Analyzer) processInsert(insert *insertDef) {
	if insert == nil {
		return
	}
	if insert.from != nil {
		a.processFromClause(insert.from)
	}
	previous := a.inTargetContext
	a.inTargetContext = true
	a.processQuery(insert.query)
	a.inTargetContext = previous
	a.generateEdgesForTarget(a.currentScope(), insert.name.qualifier(), insert.name.last(), insert.columns)
}

// processMultiInsert analyzes Hive's FROM … INSERT … shape. Each write reads the shared
// FROM clause in a scope of its own, so the relation set is registered once per write
// and nothing one write's query adds leaks into the next.
func (a *Analyzer) processMultiInsert(multi *multiInsert) {
	if multi == nil {
		return
	}
	for _, insert := range multi.inserts {
		a.pushScope()
		a.processFromClause(multi.from)
		previous := a.inTargetContext
		a.inTargetContext = true
		a.processQuery(insert.query)
		a.inTargetContext = previous
		writeScope := a.popScope()
		a.generateEdgesForTarget(writeScope, insert.name.qualifier(), insert.name.last(), insert.columns)
	}
}

// processUpdate maps an UPDATE's assigned expressions onto its target columns. The
// predicate is not modelled: the lineage contract records an UPDATE's writes, not the
// rows it selects.
func (a *Analyzer) processUpdate(update *updateDef) {
	if update == nil {
		return
	}
	target := &scope.TableRef{Schema: update.name.qualifier(), Table: update.name.last(), Alias: update.name.last()}
	a.attachColumnLookup(target)
	a.currentScope().AddTable(target)

	for _, assignment := range update.assignments {
		if assignment == nil || !assignment.value.valid() {
			continue
		}
		transform := a.classifyExpression(assignment.value, nil)
		sources := a.collectColumns(assignment.value, a.currentScope())
		for _, source := range sources {
			resolutions, err := a.currentScope().ResolveColumnRefs(source)
			if err != nil {
				a.diagnostics.Unresolved("an output target", source)
				continue
			}
			for _, resolution := range resolutions {
				a.addEdge(scope.NewLineageEdge(
					resolution.Ref.Schema, resolution.Ref.Table, resolution.Ref.Column,
					update.name.qualifier(), update.name.last(), assignment.column,
					[]model.Transformation{transform},
					false,
				))
			}
		}
	}
}

// processDelete records the row set a DELETE selects, per the lineage contract: a
// deletion writes no column, so its predicate's columns reach __deletion__ instead.
func (a *Analyzer) processDelete(deleted *deleteDef) {
	if deleted == nil || deleted.where == nil {
		return
	}
	target := &scope.TableRef{Schema: deleted.name.qualifier(), Table: deleted.name.last(), Alias: deleted.name.last()}
	a.attachColumnLookup(target)
	a.currentScope().AddTable(target)

	condition := a.expressionText(deleted.where)
	transform := model.NewDeleteTransformation(condition)
	for _, source := range a.collectColumns(deleted.where, a.currentScope()) {
		resolutions, err := a.currentScope().ResolveColumnRefs(source)
		if err != nil {
			a.diagnostics.Unresolved("a DELETE predicate", source)
			continue
		}
		for _, resolution := range resolutions {
			a.addEdge(scope.NewLineageEdge(
				resolution.Ref.Schema, resolution.Ref.Table, resolution.Ref.Column,
				deleted.name.qualifier(), deleted.name.last(), deletionFieldName,
				[]model.Transformation{transform},
				false,
			))
		}
	}
}

// collectPredicates records the columns an ON, WHERE or HAVING predicate reads as
// influences on the rows the current scope produces.
func (a *Analyzer) collectPredicates(span *exprSpan, sp *scope.Scope, transform model.Transformation, resolveAliases bool) {
	if !span.valid() {
		return
	}
	for _, ref := range a.collectColumns(span, sp) {
		a.influences.Resolve(sp, ref, transform, resolveAliases)
	}
}

// emitPredicateInfluences adds the scope's predicate columns to the rows the statement
// produces.
func (a *Analyzer) emitPredicateInfluences(sp *scope.Scope, targetQualifier, targetTable string) {
	a.influences.Emit(sp, targetQualifier, targetTable, targetTable == resultTableName, algorithm.Emitter{
		Trace:   a.traceThroughTableLineageToTarget,
		AddEdge: a.addEdge,
		NewEdge: scope.NewLineageEdge,
	})
}

// generateEdges turns the root scope's output columns into edges to the statement's
// result. Only the root query emits them: a DDL body maps onto its object instead, and
// a set-operation arm's columns are merged before the operation emits once.
func (a *Analyzer) generateEdges(sp *scope.Scope) {
	if a.inTargetContext || a.inSetOpArm || sp == nil || sp.Parent() != nil {
		return
	}
	for _, outputColumn := range sp.GetOutputColumns() {
		for _, source := range outputColumn.Sources {
			resolutions, err := sp.ResolveColumnRefs(source.Ref)
			if err != nil {
				a.diagnostics.Unresolved("an output column", source.Ref)
				continue
			}
			for _, resolution := range resolutions {
				if resolution.Relation != nil && (resolution.Relation.IsCTE || resolution.Relation.IsSubquery) {
					a.traceThroughTableLineage(resolution.Relation, resolution.Ref.Column, outputColumn.Alias, source.Transform)
					continue
				}
				a.addEdge(scope.NewLineageEdge(
					resolution.Ref.Schema, resolution.Ref.Table, resolution.Ref.Column,
					"", resultTableName, outputColumn.Alias,
					source.Transform,
					true,
				))
			}
		}
	}
	a.emitPredicateInfluences(sp, "", resultTableName)
}

// generateEdgesForTarget maps a scope's output columns onto the columns of the object a
// statement writes. A column list declared on the statement wins over the query's own
// output name.
func (a *Analyzer) generateEdgesForTarget(sp *scope.Scope, targetQualifier, targetTable string, targetColumns []string) {
	if sp == nil {
		return
	}
	outputs := sp.GetOutputColumns()
	written, named := a.targetColumnNames(targetQualifier, targetTable, targetColumns, outputs)
	for i, outputColumn := range outputs {
		targetColumn := outputColumn.Alias
		if i < len(written) {
			targetColumn = written[i]
		} else if !named {
			// The engine's name for this output is unknown — targetColumnNames has
			// reported the gap — so the name this analyzer invented must not be written
			// down as a column of the object: the object does not have it, and a caller
			// reading the graph would take it for one the engine created.
			continue
		}
		for _, source := range outputColumn.Sources {
			resolutions, err := sp.ResolveColumnRefs(source.Ref)
			if err != nil {
				a.diagnostics.Unresolved("an output target", source.Ref)
				continue
			}
			for _, resolution := range resolutions {
				if resolution.Relation != nil && (resolution.Relation.IsCTE || resolution.Relation.IsSubquery) {
					a.traceThroughTableLineageToTarget(resolution.Relation, resolution.Ref.Column, targetQualifier, targetTable, targetColumn, source.Transform)
					continue
				}
				a.addEdge(scope.NewLineageEdge(
					resolution.Ref.Schema, resolution.Ref.Table, resolution.Ref.Column,
					targetQualifier, targetTable, targetColumn,
					source.Transform,
					targetTable == resultTableName,
				))
			}
		}
	}
	a.emitPredicateInfluences(sp, targetQualifier, targetTable)
}

// targetColumnNames returns the column each output is written to, by position, and
// whether those names are the object's own.
//
// A column list declared on the statement wins. Otherwise the written object's own
// columns do, because Hive names an unnamed output after the select item it came from —
// `_c1` for the second item, `sum_window_1` for a window — and a definition the driver
// stores has had `*` expanded already, so the item count the engine used is not the one
// the text shows. Reading the name back from the registry is the only way to record the
// column the engine created; where it cannot, the gap is reported and the caller leaves
// the position out rather than writing down a name the engine never made.
func (a *Analyzer) targetColumnNames(qualifier, table string, declared []string, outputs []scope.OutputColumn) (names []string, named bool) {
	if len(declared) > 0 {
		return declared, true
	}
	if meta := a.catalogTable(&scope.TableRef{Schema: qualifier, Table: table}); meta != nil && len(meta.Columns) == len(outputs) {
		names := make([]string, 0, len(meta.Columns))
		for _, column := range meta.Columns {
			names = append(names, column.Name)
		}
		return names, true
	}
	if table == resultTableName {
		// The statement is a query analyzed on its own: there is no stored object to read
		// names back from, and the names this analyzer produces are the answer asked for.
		return nil, true
	}
	for _, output := range outputs {
		if _, generated := a.generatedAliases[output.Alias]; generated {
			a.diagnostics.NotModelled("the engine's name for an unnamed output column", output.Alias)
			return nil, false
		}
	}
	// Every output carries a name the statement itself gives, so the engine used it.
	return nil, true
}

// tempTableLineage flattens a query-local relation's output columns into edges naming
// the stored relations behind them, which is what the outer query traces through.
func (a *Analyzer) tempTableLineage(sp *scope.Scope, names []string, targetName string) []model.ColumnRelation {
	lineage := make([]model.ColumnRelation, 0)
	for i, outputColumn := range sp.GetOutputColumns() {
		columnName := outputColumn.Alias
		if i < len(names) {
			columnName = names[i]
		}
		if columnName == "" {
			columnName = "column"
		}
		for _, source := range outputColumn.Sources {
			resolutions, err := sp.ResolveColumnRefs(source.Ref)
			if err != nil {
				a.diagnostics.Unresolved("a temporary relation", source.Ref)
				continue
			}
			for _, resolution := range resolutions {
				if a.flattenTempSourceLineage(sp, resolution.Relation, resolution.Ref.Column, targetName, columnName, source.Transform, &lineage) {
					continue
				}
				lineage = append(lineage, scope.NewLineageEdge(
					resolution.Ref.Schema, resolution.Ref.Table, resolution.Ref.Column,
					"", targetName, columnName,
					source.Transform,
					true,
				))
			}
		}
	}
	return lineage
}

// traceThroughTableLineage traces a query-local relation's column into the result.
func (a *Analyzer) traceThroughTableLineage(tableRef *scope.TableRef, columnName, outputAlias string, transform []model.Transformation) {
	if !a.queryLocalAnswers(tableRef, columnName, "an output column") {
		return
	}
	algorithm.TraceThroughTableLineage(scope.NewLineageEdge, a.addEdge, tableRef, columnName, outputAlias, transform)
}

// traceThroughTableLineageToTarget traces a query-local relation's column onto a
// specific target column.
func (a *Analyzer) traceThroughTableLineageToTarget(tableRef *scope.TableRef, columnName, targetQualifier, targetTable, targetColumn string, transform []model.Transformation) {
	clause := "an output target"
	switch targetColumn {
	case "":
		clause = "a predicate"
	case deletionFieldName:
		clause = "a DELETE target"
	default:
		// A write of a column, which is what the remaining callers are.
	}
	if !a.queryLocalAnswers(tableRef, columnName, clause) {
		return
	}
	algorithm.TraceThroughTableLineageToTarget(scope.NewLineageEdge, a.addEdge, tableRef, columnName, targetQualifier, targetTable, targetColumn, transform)
}

// flattenTempSourceLineage resolves a column from a temporary relation into base-table
// lineage, reporting whether the source was handled.
func (a *Analyzer) flattenTempSourceLineage(sp *scope.Scope, relation *scope.TableRef, columnName, targetTable, targetColumn string, transform []model.Transformation, lineage *[]model.ColumnRelation) bool {
	if relation == nil || (!relation.IsSubquery && !relation.IsCTE) {
		return false
	}
	if !a.queryLocalAnswers(relation, columnName, "a temporary relation") {
		return true
	}
	return algorithm.FlattenTempSourceLineage(scope.NewLineageEdge, sp, relation, columnName, targetTable, targetColumn, transform, lineage)
}

// queryLocalAnswers reports whether a query-local relation can answer a reference to a
// column, recording the gap when it cannot.
func (a *Analyzer) queryLocalAnswers(relation *scope.TableRef, columnName, clause string) bool {
	if relation == nil {
		return false
	}
	if columnName != wildcardColumn {
		if names := relation.ColumnNames(); names != nil && !offersColumn(names, columnName) {
			a.diagnostics.Unresolved(clause, scope.ColumnRef{Table: relation.Key().Name, Column: columnName})
			return false
		}
	}
	return len(model.AnsweringLineage(relation.Lineage, columnName)) > 0
}

// offersColumn reports whether a column list exposes a name. Hive binds an unquoted
// identifier case-insensitively, and the parser has already folded it, so the
// comparison here is the byte comparison the registry uses.
func offersColumn(names []string, column string) bool {
	for _, name := range names {
		if name == column {
			return true
		}
	}
	return false
}

// addEdge records one relation, dropping exact duplicates.
func (a *Analyzer) addEdge(relation model.ColumnRelation) {
	a.edges.Add(relation)
}

// canonicalRelation replaces a relation's name with the spelling the registry holds,
// when the catalog knows the object.
func (a *Analyzer) canonicalRelation(tableRef *scope.TableRef) {
	if a.catalog == nil || tableRef == nil || tableRef.Table == "" {
		return
	}
	meta := a.catalogTable(tableRef)
	if meta == nil || meta.ID.Name == "" {
		return
	}
	if meta.ID.Database != "" {
		tableRef.Schema = meta.ID.Database
	}
	tableRef.Table = meta.ID.Name
}

// attachColumnLookup lets the scope resolver disambiguate an unqualified column with
// catalog metadata, wherever the reference is resolved.
func (a *Analyzer) attachColumnLookup(tableRef *scope.TableRef) {
	if a.catalog == nil {
		return
	}
	var (
		names  []string
		loaded bool
	)
	tableRef.SetColumnLookup(func() []string {
		if loaded {
			return names
		}
		loaded = true
		meta := a.catalogTable(tableRef)
		if meta == nil {
			return nil
		}
		names = make([]string, 0, len(meta.Columns))
		for _, column := range meta.Columns {
			names = append(names, column.Name)
		}
		return names
	})
}

// catalogTable looks up a base table's metadata. A lookup that fails leaves the
// relation's columns unknown, which a wildcard survives as a bulk edge, so the failure
// is reported rather than left to look like a complete analysis.
func (a *Analyzer) catalogTable(tableRef *scope.TableRef) *catalog.TableMeta {
	if a.catalog == nil {
		return nil
	}
	id := model.ObjectIdentifier{Database: tableRef.Schema, Name: tableRef.Table}
	meta, err := a.catalog.GetTable(a.ctx, id)
	if err != nil {
		a.diagnostics.CatalogUnavailable(id.FullName(), err)
		return nil
	}
	return meta
}

// pushScope creates and pushes a child scope.
func (a *Analyzer) pushScope() {
	a.scopeStack = append(a.scopeStack, scope.NewScope(a.currentScope()))
}

// popScope removes and returns the top scope.
func (a *Analyzer) popScope() *scope.Scope {
	if len(a.scopeStack) <= 1 {
		return nil
	}
	sp := a.scopeStack[len(a.scopeStack)-1]
	a.scopeStack = a.scopeStack[:len(a.scopeStack)-1]
	return sp
}

// currentScope returns the scope being analyzed.
func (a *Analyzer) currentScope() *scope.Scope {
	if len(a.scopeStack) == 0 {
		return nil
	}
	return a.scopeStack[len(a.scopeStack)-1]
}
