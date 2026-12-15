package clickhouse

import (
	"regexp"
	"strings"

	nodes "github.com/bytebase/omni/clickhouse/parser"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/algorithm"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/catalog"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"
)

// ---------------------------------------------------------------------------
// Query expressions
// ---------------------------------------------------------------------------

// processQuery analyzes one query expression: a single SELECT or a set operation.
func (a *Analyzer) processQuery(query *nodes.SelectUnionStmt) {
	if query == nil {
		return
	}
	if len(query.Items) == 1 && len(query.Ops) == 0 {
		a.processSelect(query.Items[0])
		return
	}
	a.processSetOperation(query)
}

// processSelect analyzes one SELECT.
//
// The clauses are walked in the order the engine evaluates them where that order
// matters: WITH before FROM (a CTE is named from the FROM clause), FROM before the
// predicates (a condition resolves against the relations), and the select list
// before HAVING and QUALIFY (which may name a select-list alias).
func (a *Analyzer) processSelect(stmt *nodes.SelectStmt) {
	if stmt == nil {
		return
	}
	// A parenthesized query arrives as a nested union on the item.
	if stmt.Nested != nil {
		a.processQuery(stmt.Nested)
		return
	}
	sp := a.currentScope()
	a.processWith(stmt.With)
	a.processFrom(stmt.From)

	if stmt.ArrayJoin != nil {
		a.processArrayJoin(stmt.ArrayJoin, sp)
	}
	// PREWHERE runs before WHERE and is ClickHouse's own filter, so the two are the
	// same influence on the rows: a traversal that reads only WHERE drops half of a
	// typical ClickHouse query's predicate columns.
	a.collectPredicates(stmt.Prewhere, sp, model.NewFilterTransformation(a.exprTextOf(stmt.Prewhere)), false)
	a.collectPredicates(stmt.Where, sp, model.NewFilterTransformation(a.exprTextOf(stmt.Where)), false)

	a.processTargetList(stmt.Columns, sp, a.groupKeysOf(stmt.GroupBy))

	// HAVING and QUALIFY may name a select-list alias; the influence then belongs to the
	// sources behind that alias.
	a.collectPredicates(stmt.Having, sp, model.NewFilterTransformation(a.exprTextOf(stmt.Having)), true)
	a.collectPredicates(stmt.Qualify, sp, model.NewFilterTransformation(a.exprTextOf(stmt.Qualify)), true)

	// A named window's own PARTITION BY / ORDER BY reads columns that decide the frame
	// each row falls in, even though the clause produces no column of its own.
	for _, window := range stmt.Windows {
		if window == nil || window.Spec == nil {
			continue
		}
		for _, part := range window.Spec.PartitionBy {
			a.collectPredicates(part, sp, model.NewWindowTransformation(window.Name, a.exprTextOf(part), a.partitionKeys(window.Spec), a.orderKeys(window.Spec)), false)
		}
		for _, item := range window.Spec.OrderBy {
			if item == nil {
				continue
			}
			a.collectPredicates(item.Expr, sp, model.NewWindowTransformation(window.Name, a.exprTextOf(item.Expr), a.partitionKeys(window.Spec), a.orderKeys(window.Spec)), false)
		}
	}

	a.generateEdges(sp)
}

// ---------------------------------------------------------------------------
// ARRAY JOIN
// ---------------------------------------------------------------------------

// processArrayJoin records the columns an `ARRAY JOIN expr [AS name]` introduces.
//
// The clause expands an array into rows and adds one column per entry, named by its alias
// or, without one, by the name the engine derives from the expression — the select list's
// own rule. What it introduces is a source of whatever reads it: measured on 26.3.77.6,
// `SELECT tag FROM t ARRAY JOIN tags AS tag` answers the array's elements; an unqualified
// reference to the introduced name shadows a stored column of the same name (`SELECT x`
// after `ARRAY JOIN a AS x` answers the element, and `SELECT tags` after `ARRAY JOIN tags`
// answers the element too); a qualified `t.x` still reads the stored column; and `*` never
// includes the introduced column.
//
// The names therefore become one query-local relation with the array expressions' columns
// behind them, and the row-set influence the clause has is recorded beside it: the join
// decides how many rows a source row becomes as well as the value it contributes.
func (a *Analyzer) processArrayJoin(clause *nodes.ArrayJoinClause, sp *scope.Scope) {
	if clause == nil || sp == nil || len(clause.Exprs) == 0 {
		return
	}
	alias := a.nextQueryLocalName()
	names := make([]string, 0, len(clause.Exprs))
	a.pushScope()
	joined := a.currentScope()
	for _, entry := range clause.Exprs {
		if nodeOrNil(entry) == nil {
			continue
		}
		expr := joinedExpression(entry)
		exprText := a.exprTextOf(expr)
		name := joinedColumnName(entry, expr, exprText)
		transform := model.NewFunctionTransformation("ARRAY JOIN", exprText, a.argumentTexts(expr))
		a.collectPredicates(expr, sp, transform, false)
		joined.AddOutputColumn(scope.OutputColumn{
			Alias:   name,
			Sources: scope.NewColumnSources(a.extractColumns(expr, sp), []model.Transformation{transform}),
		})
		names = append(names, name)
	}
	lineage := a.tempTableLineage(joined, names, alias)
	a.popScope()
	if len(names) == 0 {
		return
	}
	tableRef := &scope.TableRef{Table: alias, Alias: alias, IsSubquery: true, Lineage: lineage}
	relations := a.queryLocalFor(sp)
	for _, name := range names {
		relations.joined[name] = tableRef
	}
}

// joinedExpression returns the array expression an ARRAY JOIN entry expands.
func joinedExpression(entry nodes.Expr) nodes.Expr {
	if alias, ok := nodeOrNil(entry).(*nodes.AliasExpr); ok && nodeOrNil(alias.Expr) != nil {
		return alias.Expr
	}
	return entry
}

// joinedColumnName returns the name an ARRAY JOIN entry introduces: its alias when it has
// one, and otherwise the name the engine derives from the expression, which is the rule the
// select list follows.
func joinedColumnName(entry nodes.Expr, expr nodes.Expr, exprText string) string {
	if alias, ok := nodeOrNil(entry).(*nodes.AliasExpr); ok && alias.Alias != "" {
		return alias.Alias
	}
	return inferredColumnAlias(expr, nil, exprText)
}

// processWith analyzes the statement's WITH list.
//
// ClickHouse allows a WITH item to be a subquery (the older CTE spelling) or an
// expression (`WITH 1 AS x`). A subquery becomes a query-local relation; an
// expression becomes a scalar alias whose reference is expanded into the columns the
// expression reads.
func (a *Analyzer) processWith(list []*nodes.WithExpr) {
	for _, item := range list {
		if item == nil || item.Alias == "" {
			continue
		}
		if item.Subquery == nil {
			if nodeOrNil(item.Expr) != nil {
				a.scalarAliases[item.Alias] = item.Expr
			}
			continue
		}
		a.processCTE(item)
	}
}

// processCTE analyzes one subquery WITH item: its body runs in a nested scope and its
// output columns become a lineage the outer query traces through.
//
// The definition is registered in the body's own scope before the body is analyzed so
// a recursive reference resolves to the relation being built rather than to a stored
// table that happens to share the name; the fixpoint is not modelled, which leaves
// such a reference with no sources instead of a wrong edge.
func (a *Analyzer) processCTE(item *nodes.WithExpr) {
	definition := &scope.CTEDefinition{Name: item.Alias}
	a.pushScope()
	a.currentScope().AddCTE(definition)
	a.processQuery(item.Subquery)
	cteScope := a.popScope()
	if cteScope == nil {
		return
	}
	// The body's influences belong to the CTE's rows: they reach the statement only if
	// it references the CTE.
	a.influences.BindCTE(definition, cteScope)
	names := scope.OutputColumnNames(nil, cteScope.GetOutputColumns())
	// A recovered `WITH c(a, b) AS (…)` renames the columns its body exposes, and the
	// declared names are the ones a reference to the CTE uses.
	if declared, ok := a.recoveredCTEColumns[item.Alias]; ok && len(declared) == len(names) {
		names = declared
	}
	definition.Columns = names
	definition.Lineage = a.tempTableLineage(cteScope, names, item.Alias)
	a.currentScope().AddCTE(definition)
}

// processSetOperation handles UNION / INTERSECT / EXCEPT by analyzing every arm and
// merging their output columns positionally.
func (a *Analyzer) processSetOperation(query *nodes.SelectUnionStmt) {
	if len(query.Items) == 0 {
		return
	}
	baseScope := a.currentScope()
	allColumns := make([][]scope.OutputColumn, 0, len(query.Items))
	armTransforms := make([][]model.Transformation, 0, len(query.Items))

	for i, item := range query.Items {
		armTransforms = append(armTransforms, setOpChain(query.Ops, i))
		if i == 0 {
			a.processSetOpArm(item)
			allColumns = append(allColumns, algorithm.ResolveOutputColumns(baseScope, a.flattenQueryLocalSources(baseScope)))
			continue
		}
		// An arm beyond the first starts a relation namespace of its own: the first
		// arm's FROM relations are not visible in it, while the CTEs the statement
		// declared still are.
		tempScope := scope.NewScopeWithDefinitions(baseScope.Parent(), baseScope)
		original := a.currentScope()
		a.scopeStack[len(a.scopeStack)-1] = tempScope
		a.processSetOpArm(item)
		a.scopeStack[len(a.scopeStack)-1] = original
		// The arm's rows are part of the merged result, so its predicates reach the
		// operation's output.
		a.influences.Inherit(tempScope, baseScope)
		allColumns = append(allColumns, algorithm.ResolveOutputColumns(tempScope, a.flattenQueryLocalSources(tempScope)))
	}

	algorithm.MergeSetOpColumns(baseScope, allColumns, armTransforms)
	a.generateEdges(baseScope)
}

// flattenQueryLocalSources replaces a source that addresses a relation the query cannot
// name with the stored columns behind it, before the shared set-operation step resolves an
// arm's columns. That step resolves against the scope alone, and those relations are
// deliberately not in it, so handing it an unresolved reference would either lose the
// arm's lineage or bind the name to an unrelated relation.
func (a *Analyzer) flattenQueryLocalSources(sp *scope.Scope) []scope.OutputColumn {
	columns := sp.GetOutputColumns()
	for i := range columns {
		if len(columns[i].Sources) == 0 {
			continue
		}
		sources := make([]scope.ColumnSource, 0, len(columns[i].Sources))
		for _, source := range columns[i].Sources {
			relation, ok := a.lookupQueryLocal(sp, source.Ref)
			if !ok {
				sources = append(sources, source)
				continue
			}
			sources = append(sources, algorithm.FlattenTempSources(sp, source.Ref, relation, source.Transform)...)
		}
		columns[i].Sources = sources
	}
	return columns
}

// setOpChain renders the operators that combine arm i into the merged result.
//
// Arm 0 carries the first operator as well: `A UNION ALL B` produced its row through the
// union, so both arms are labelled with it, not just the second. An arm is combined by
// the operator that joins it and by every later one, which is the left-associative
// reading of `A op1 B op2 C`.
func setOpChain(ops []string, arm int) []model.Transformation {
	if len(ops) == 0 {
		return nil
	}
	start := arm - 1
	if start < 0 {
		start = 0
	}
	if start >= len(ops) {
		start = len(ops) - 1
	}
	chain := make([]model.Transformation, 0, len(ops)-start)
	for _, op := range ops[start:] {
		if transform, ok := setOpTransformation(op); ok {
			chain = append(chain, transform)
		}
	}
	return chain
}

// setOpTransformation maps one ClickHouse set operator onto its transformation.
func setOpTransformation(op string) (model.Transformation, bool) {
	upper := strings.ToUpper(op)
	all := strings.Contains(upper, "ALL")
	switch {
	case strings.HasPrefix(upper, "UNION"):
		return model.NewUnionTransformation(all), true
	case strings.HasPrefix(upper, "INTERSECT"):
		return model.NewIntersectTransformation(all), true
	case strings.HasPrefix(upper, "EXCEPT"):
		return model.NewExceptTransformation(all), true
	default:
		return model.Transformation{}, false
	}
}

// processSetOpArm analyzes one arm with the arm's own result edges suppressed, because
// the merged operation emits them once.
func (a *Analyzer) processSetOpArm(item *nodes.SelectStmt) {
	previous := a.inSetOpArm
	a.inSetOpArm = true
	a.processSelect(item)
	a.inSetOpArm = previous
}

// ---------------------------------------------------------------------------
// FROM
// ---------------------------------------------------------------------------

// processFrom walks a JOIN tree: the relations are registered first, so that a join
// condition's columns can be resolved against them.
func (a *Analyzer) processFrom(join *nodes.JoinExpr) {
	if join == nil {
		return
	}
	a.processFrom(join.Left)
	a.processFrom(join.Right)
	if join.Table != nil {
		a.processTableExpr(join.Table)
	}
	for _, condition := range join.On {
		a.collectPredicates(condition, a.currentScope(),
			model.NewJoinTransformation(a.exprTextOf(condition)), false)
	}
	// USING names the shared column on both sides; it is not an expression, so it is
	// resolved per relation rather than through the expression walker.
	// An unqualified name resolves to every relation that exposes it, which is what a
	// USING column means: the join reads it on both sides.
	for _, expr := range join.Using {
		ident, ok := unwrapParens(expr).(*nodes.IdentExpr)
		if !ok || len(ident.Parts) == 0 {
			continue
		}
		name := ident.Parts[len(ident.Parts)-1]
		a.collectPredicates(&nodes.IdentExpr{Parts: []string{name}}, a.currentScope(),
			model.NewJoinTransformation("USING "+name), false)
	}
}

// processTableExpr registers one table source.
func (a *Analyzer) processTableExpr(table *nodes.TableExpr) {
	if table == nil {
		return
	}
	switch {
	case table.Subquery != nil:
		a.processDerivedTable(table)
	case table.Func != nil:
		a.processTableFunction(table)
	case table.TableParam != nil || table.DatabaseParam != nil:
		// A parameterized view whose table is a query parameter (`{tbl:Identifier}`) is
		// chosen at execution time, so no relation can be named.
		a.diagnostics.NotModelled("a relation named by a query parameter", table.Table)
	case table.Table != "":
		a.addBaseTable(table)
	default:
		// A source that names no relation.
	}
}

// addBaseTable registers a stored relation, or the CTE it names, in the current scope.
func (a *Analyzer) addBaseTable(table *nodes.TableExpr) {
	// A CTE is query-local and only ever named from a FROM clause, and a qualified name
	// always names a stored relation: `db.t` must not be read as a CTE named t.
	if table.Database == "" {
		if cte, ok := a.currentScope().FindCTE(table.Table); ok {
			// Reading the CTE's rows carries the predicates that shaped them here.
			a.influences.InheritCTE(a.currentScope(), cte)
			tableRef := &scope.TableRef{
				Table:   table.Table,
				Alias:   table.Alias,
				IsCTE:   true,
				Lineage: cte.Lineage,
			}
			scope.AttachTempColumnLookup(tableRef, cte.Columns)
			a.currentScope().AddTable(tableRef)
			return
		}
	}

	tableRef := &scope.TableRef{Schema: table.Database, Table: table.Table, Alias: table.Alias}
	a.attachColumnLookup(tableRef)
	a.currentScope().AddTable(tableRef)
}

// processDerivedTable analyzes a `FROM (SELECT …)` and registers its output columns as
// a query-local relation.
func (a *Analyzer) processDerivedTable(table *nodes.TableExpr) {
	if table == nil || table.Subquery == nil {
		return
	}
	a.pushScope()
	a.processQuery(table.Subquery)
	subScope := a.popScope()
	if subScope == nil {
		return
	}
	// The derived table's rows are part of the enclosing query's rows.
	a.influences.Inherit(subScope, a.currentScope())

	alias := table.Alias
	if alias == "" {
		alias = a.nextQueryLocalName()
	}
	declared := table.ColumnAliases
	names := scope.OutputColumnNames(declared, subScope.GetOutputColumns())
	tableRef := &scope.TableRef{
		Table:      alias,
		Alias:      alias,
		IsSubquery: true,
		Lineage:    a.tempTableLineage(subScope, names, alias),
	}
	scope.AttachTempColumnLookup(tableRef, names)
	a.currentScope().AddTable(tableRef)
}

// tableFunctions that read data this analysis cannot name: a file, an object store, a
// remote server, a table family matched by pattern, or a dictionary. The call is a
// relation, but no stored object behind it can be recorded.
var unresolvedTableFunctions = map[string]bool{
	"URL": true, "FILE": true, "S3": true, "S3CLUSTER": true, "GCS": true,
	"HDFS": true, "AZUREBLOBSTORAGE": true, "REMOTE": true, "REMOTESECURE": true,
	"CLUSTER": true, "CLUSTERALLREPLICAS": true, "MERGE": true, "VIEW": true,
	"DICTIONARY": true, "INPUT": true, "MYSQL": true, "POSTGRESQL": true,
	"SQLITE": true, "JDBC": true, "ODBC": true,
}

// processTableFunction registers a table function.
//
// A function that generates rows from nothing (`numbers`, `zeros`) reads no relation.
// A function that reads data this analysis cannot name is reported as a gap. A
// parameterized view (`v(threshold = 5)`) names a stored view, so its call is treated as
// that relation.
func (a *Analyzer) processTableFunction(table *nodes.TableExpr) {
	call := table.Func
	if call == nil {
		return
	}
	name := strings.ToUpper(call.Name)
	switch {
	case name == "NUMBERS" || name == "NUMBERS_MT" || name == "ZEROS" || name == "ZEROS_MT" || name == "GENERATERANDOM":
		// Rows generated from constants read no relation.
		return
	case unresolvedTableFunctions[name]:
		a.diagnostics.NotModelled("a relation a table function builds", call.Name)
		return
	}
	// A parameterized view: the call's name is the view and its arguments bind the view's
	// parameters. The server takes a parameter by name — measured on 26.3.77.6,
	// `SELECT * FROM db.pv(threshold = 5)` is accepted while the positional
	// `db.pv(5)` answers UNKNOWN_QUERY_PARAMETER — so the name on the left of the `=` is
	// the view's parameter, not a column: reading it recorded a phantom `pv.threshold`.
	// The value may still hold a subquery, whose columns decide the parameter and
	// therefore the rows the call produces, so only the binding name is skipped.
	//
	// The server stores a database-qualified call as one backticked identifier,
	// `db.v(region = 'EMEA')`, which the grammar reads as a function named `db.v`
	// instead of refusing it. The engine resolves that name at its first dot into
	// database and view; the relation is recorded as the unqualified view so the
	// analysis context supplies its database, and a qualifier naming another database is
	// reported, the same answer the recovery gives the unquoted `db.v(…)` spelling.
	viewDatabase, viewName := parameterizedViewRelation(table, call)
	a.reportParameterizedViewDatabase(viewDatabase)
	tableRef := &scope.TableRef{Table: viewName, Alias: table.Alias}
	if len(table.ColumnAliases) > 0 {
		scope.AttachTempColumnLookup(tableRef, table.ColumnAliases)
	}
	a.attachColumnLookup(tableRef)
	a.currentScope().AddTable(tableRef)
	for _, arg := range call.Args {
		value, named := parameterValue(arg)
		if !named {
			// An argument written without a parameter name is a call the server refuses:
			// measured on 26.3.77.6, `SELECT id FROM pv(5)` answers Code 456
			// UNKNOWN_QUERY_PARAMETER while `pv(threshold = 5)` succeeds. Analyzing it as
			// an ordinary relation reported edges for a statement that never runs.
			a.diagnostics.NotModelled("a parameterized view called by position", call.Name)
			continue
		}
		a.collectPredicates(value, a.currentScope(),
			model.NewFunctionTransformation(call.Name, a.exprTextOf(arg), a.argumentTexts(value)), false)
	}
}

// parameterizedViewRelation splits a parameterized view call's name into the database it
// names and the view. The server stores a database-qualified call as one backticked
// identifier (`db.v`(p = 1)), which omni reads as a function named `db.v`; the engine
// resolves that name at its first dot. A call the recovery blanked from the unquoted
// `db.v(…)` spelling carries the database in table.Database instead.
func parameterizedViewRelation(table *nodes.TableExpr, call *nodes.FuncCallExpr) (database, view string) {
	if table.Database != "" {
		return table.Database, call.Name
	}
	if database, view, ok := strings.Cut(call.Name, "."); ok && database != "" && view != "" {
		return database, view
	}
	return "", call.Name
}

// reportParameterizedViewDatabase reports a parameterized view call whose database
// qualifier names another database than the analyzed object's. The relation is recorded
// in the analysis context's database because the qualifier is dropped, so the note keeps
// the disagreement visible instead of silently attributing the call to the context.
func (a *Analyzer) reportParameterizedViewDatabase(database string) {
	if database == "" || a.contextDatabase == "" {
		return
	}
	if !strings.EqualFold(database, a.contextDatabase) {
		a.diagnostics.UnresolvedQualifier("a parameterized view", database)
	}
}

// parameterValue returns the value an argument binds a parameter to, and reports whether
// the argument named a parameter at all. A named argument arrives as `name = value`; the
// name is the view's parameter rather than an expression, so only the value is walked.
func parameterValue(arg nodes.Expr) (nodes.Expr, bool) {
	binding, ok := unwrapParens(arg).(*nodes.BinaryExpr)
	if !ok || binding.Op != "=" {
		return nil, false
	}
	name, ok := unwrapParens(binding.Left).(*nodes.IdentExpr)
	if !ok || len(name.Parts) != 1 {
		return nil, false
	}
	return binding.Right, true
}

// attachColumnLookup lets the resolver disambiguate an unqualified column with catalog
// metadata, wherever the reference is resolved.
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

// catalogTable looks a base table up in the registry, at most once per analysis. A
// failed lookup leaves the relation's columns unknown — the analysis falls back to a
// wildcard edge — and is reported as a gap, because swallowing it would make a catalog
// outage produce a result indistinguishable from a complete one.
func (a *Analyzer) catalogTable(tableRef *scope.TableRef) *catalog.TableMeta {
	if a.catalog == nil || tableRef == nil {
		return nil
	}
	// ClickHouse has no schema level, so the qualifier the relation carries is its
	// database.
	id := model.ObjectIdentifier{Database: tableRef.Schema, Name: tableRef.Table}
	meta, err := a.catalog.GetTable(a.ctx, id)
	if err != nil {
		a.diagnostics.CatalogUnavailable(id.FullName(), err)
		return nil
	}
	return meta
}

// ---------------------------------------------------------------------------
// Select list
// ---------------------------------------------------------------------------

// processTargetList turns the select list into output columns.
func (a *Analyzer) processTargetList(items []nodes.Expr, sp *scope.Scope, groupKeys []string) {
	for _, item := range items {
		if nodeOrNil(item) == nil {
			continue
		}
		switch x := item.(type) {
		case *nodes.AliasExpr:
			a.processTarget(x.Expr, x.Alias, true, sp, groupKeys)
		case *nodes.StarExpr:
			a.processStar(x, sp)
		default:
			a.processTarget(item, "", false, sp, groupKeys)
		}
	}
}

// processTarget turns one select item into an output column.
func (a *Analyzer) processTarget(expr nodes.Node, alias string, aliased bool, sp *scope.Scope, groupKeys []string) {
	if nodeOrNil(expr) == nil {
		return
	}
	if star, ok := unwrapParens(expr).(*nodes.StarExpr); ok {
		a.processStar(star, sp)
		return
	}
	sp.AddOutputColumn(a.outputColumnFor(expr, alias, aliased, sp, groupKeys))
}

// processStar expands `*` against every relation in scope.
//
// ClickHouse lets a wildcard carry `EXCEPT`, `REPLACE` and `APPLY` transformers. Only
// EXCEPT is modelled here; the other two change the name or the value of the columns the
// wildcard exposes, and are reported by reportStarTransformers.
func (a *Analyzer) processStar(star *nodes.StarExpr, sp *scope.Scope) {
	a.reportStarTransformers(star)
	if star != nil && len(star.Qualifier) > 0 {
		a.processTableWildcard(star, sp)
		return
	}
	except := newStarExcept(star)
	for _, tableRef := range sp.Tables() {
		if a.expandWildcardWithCatalog(tableRef, sp, except) {
			continue
		}
		if algorithm.ExpandQueryLocalWildcard(sp, tableRef, except.namesFor(tableRef.ColumnNames())) {
			continue
		}
		sp.AddOutputColumn(scope.OutputColumn{
			Alias:   wildcardColumn,
			Sources: scope.NewColumnSources([]scope.ColumnRef{queryLocalWildcardSourceRef(tableRef)}, nil),
		})
	}
}

// reportStarTransformers reports the wildcard transformers this analysis does not model.
//
// `* APPLY` and `* REPLACE` change what a wildcard exposes: measured on 26.3.77.6,
// `SELECT * APPLY (sum) FROM (SELECT 1 AS a)` reports the column `sum(a)`, and
// `* REPLACE (expr AS c)` makes c computed from expr. Naming the wildcard's columns as
// the relation holds them would put a column in the graph the engine never reports, so
// the shape is a gap rather than a silent approximation.
func (a *Analyzer) reportStarTransformers(star *nodes.StarExpr) {
	if star == nil {
		return
	}
	for _, transformer := range star.Transformers {
		if transformer == nil || transformer.Kind == "EXCEPT" {
			continue
		}
		a.diagnostics.NotModelled("a wildcard transformer", "* "+transformer.Kind)
	}
}

// processTableWildcard expands `t.*` against the named relation.
func (a *Analyzer) processTableWildcard(star *nodes.StarExpr, sp *scope.Scope) {
	qualifier := star.Qualifier
	name := qualifier[len(qualifier)-1]
	tableRef, ok := sp.FindTable(name)
	if !ok {
		a.diagnostics.UnresolvedQualifier("a wildcard qualifier", strings.Join(qualifier, "."))
		return
	}
	except := newStarExcept(star)
	if a.expandWildcardWithCatalog(tableRef, sp, except) {
		return
	}
	if algorithm.ExpandQueryLocalWildcard(sp, tableRef, except.namesFor(tableRef.ColumnNames())) {
		return
	}
	sp.AddOutputColumn(scope.OutputColumn{
		Alias:   wildcardColumn,
		Sources: scope.NewColumnSources([]scope.ColumnRef{queryLocalWildcardSourceRef(tableRef)}, nil),
	})
}

// starExcept is the exclusion a `* EXCEPT` transformer applies, which ClickHouse reads two
// ways: a bare name picks that column and a string is a regular expression. Measured on
// 26.3.77.6: `* EXCEPT (id)` removes `id` alone, while `* EXCEPT ('id')` also removes
// `paid` and `xid` and `* EXCEPT ('^id$')` removes `id` alone again.
type starExcept struct {
	names   []string
	pattern *regexp.Regexp
}

func newStarExcept(star *nodes.StarExpr) starExcept {
	if star == nil {
		return starExcept{}
	}
	except := starExcept{names: star.Except}
	if star.ExceptRe != "" {
		// A pattern the engine refuses is a statement that does not run; the bare names
		// the list also carries are still honoured.
		if pattern, err := regexp.Compile(star.ExceptRe); err == nil {
			except.pattern = pattern
		}
	}
	return except
}

func (e starExcept) matches(column string) bool {
	if e.pattern != nil && e.pattern.MatchString(column) {
		return true
	}
	for _, name := range e.names {
		if name == column {
			return true
		}
	}
	return false
}

// namesFor spells the exclusion as a name list, for the helper that expands a query-local
// relation and matches names itself.
func (e starExcept) namesFor(columns []string) []string {
	excluded := make([]string, 0, len(e.names))
	excluded = append(excluded, e.names...)
	for _, column := range columns {
		if e.matches(column) {
			excluded = append(excluded, column)
		}
	}
	return excluded
}

// queryLocalWildcardSourceRef builds the source reference for a `*` expansion of one
// FROM relation. A base table is already fully identified, so its reference is marked
// resolved; a CTE or a derived table stays unresolved so the temporary-relation trace
// can find it by its scope key.
func queryLocalWildcardSourceRef(tableRef *scope.TableRef) scope.ColumnRef {
	if tableRef.IsSubquery || tableRef.IsCTE {
		return scope.QueryLocalColumnRef(tableRef, wildcardColumn)
	}
	return scope.WildcardSourceRef(tableRef)
}

// expandWildcardWithCatalog expands a wildcard from catalog metadata, reporting false
// when no metadata is available so the caller falls back to a bulk wildcard edge.
func (a *Analyzer) expandWildcardWithCatalog(tableRef *scope.TableRef, sp *scope.Scope, except starExcept) bool {
	if a.catalog == nil || tableRef.IsSubquery || tableRef.IsCTE {
		return false
	}
	meta := a.catalogTable(tableRef)
	if meta == nil || len(meta.Columns) == 0 {
		return false
	}
	for _, column := range meta.Columns {
		// ClickHouse's `SELECT *` leaves out MATERIALIZED and ALIAS columns — measured on
		// 26.3, DESCRIBE lists 22 columns for a table the registry stores 24 columns for —
		// while an explicit reference to such a column still resolves. Expanding them
		// would name target columns the view does not expose.
		if column.Generated {
			continue
		}
		if except.matches(column.Name) {
			continue
		}
		sp.AddOutputColumn(scope.OutputColumn{
			Alias:   column.Name,
			Sources: scope.NewColumnSources([]scope.ColumnRef{scope.WildcardSourceRef(tableRef)}, nil),
		})
	}
	return true
}

// outputColumnFor builds the output column one expression produces.
func (a *Analyzer) outputColumnFor(expr nodes.Node, alias string, aliased bool, sp *scope.Scope, groupKeys []string) scope.OutputColumn {
	exprText := a.exprTextOf(expr)
	if !aliased {
		alias = inferredColumnAlias(expr, sp, exprText)
	}
	sources := a.extractColumns(expr, sp)
	derived := isExpressionDerived(expr)
	// A dotted path that resolves to exactly one column is a copy of it: `o.id` copies
	// column id, and `t.a.b` copies column t's member. Arriving as a tuple access makes it
	// look computed, so the shape alone cannot decide it.
	if derived && isBareIdentifierPath(expr) && len(sources) == 1 {
		derived = false
	}

	// A table-wide aggregate such as count() depends on the rows of every relation in
	// scope even though it names no column. Any other source-less expression (a
	// literal, now()) depends on no column and must not invent one.
	if derived && len(sources) == 0 && isAggregate(expr) {
		for _, tableRef := range sp.Tables() {
			sources = append(sources, queryLocalWildcardSourceRef(tableRef))
		}
	}

	output := scope.OutputColumn{
		Alias:     alias,
		Sources:   scope.NewColumnSources(sources, nil),
		IsDerived: derived,
	}
	if derived {
		transform := []model.Transformation{a.classifyExpression(expr)}
		// The keys are attached only when the item contains a group aggregate, so the
		// field never claims a column was aggregated when it was only projected.
		if len(groupKeys) > 0 && isAggregate(expr) {
			for i := range transform {
				transform[i].GroupKeys = groupKeys
			}
		}
		output.SetTransform(transform)
	}
	return output
}

// ---------------------------------------------------------------------------
// Edge generation
// ---------------------------------------------------------------------------

// generateEdges records the scope's output columns against the statement's own result.
// Only the root query emits them: a DDL body maps its columns onto the object it
// creates, and a set-operation arm is emitted by the merged operation.
func (a *Analyzer) generateEdges(sp *scope.Scope) {
	if a.inTargetContext || a.inSetOpArm || sp == nil || sp.Parent() != nil {
		return
	}
	for _, output := range sp.GetOutputColumns() {
		for _, source := range output.Sources {
			resolutions, err := a.resolveColumnRefs(sp, source.Ref)
			if err != nil {
				a.diagnostics.Unresolved("an output column", source.Ref)
				continue
			}
			for _, res := range resolutions {
				res = a.canonicalResolution(res)
				if res.Relation != nil && (res.Relation.IsCTE || res.Relation.IsSubquery) {
					a.traceThroughTableLineage(res.Relation, res.Ref.Column, output.Alias, source.Transform)
					continue
				}
				a.addRelation(scope.NewLineageEdge(
					res.Ref.Schema, res.Ref.Table, res.Ref.Column,
					"", resultTableName, output.Alias,
					source.Transform,
					true, // __result__ is always temporary
				))
			}
		}
	}
	a.emitPredicateInfluences(sp, "", resultTableName)
}

// generateEdgesForPositionalTarget maps a scope's output columns onto the columns of
// an object the statement fills in the query's own order. `INSERT INTO t (a, b)
// SELECT x, y` and `CREATE TABLE t AS SELECT x, y` both write the i-th output column
// into the i-th target column, so the mapping is positional here and only here.
func (a *Analyzer) generateEdgesForPositionalTarget(sp *scope.Scope, targetDatabase, targetTable string, targetColumns []string) {
	a.emitTargetEdges(sp, targetDatabase, targetTable, func(index int, output scope.OutputColumn) []string {
		if index < len(targetColumns) {
			return []string{targetColumns[index]}
		}
		return []string{output.Alias}
	})
}

// generateEdgesForViewTarget maps a view's or materialized view's body onto the
// columns the object exposes.
//
// A declared column list names the target by name when the names agree, and by
// position when they do not. Both were measured on 26.3.77.6 through
// system.tables.create_table_query:
//
//   - `CREATE VIEW v (z UInt64, y UInt64, x UInt64) AS SELECT x, y, z` stores the body
//     unchanged, so each declared column takes the body output column of the same
//     name: v.z is src.z even though z is declared first. The list only orders the
//     view's columns, and a positional reading would move every source.
//   - Every other list is positional: declared[i] takes the body's i-th output. The
//     server writes the body the list implies — `CREATE VIEW v (p, q, r) AS SELECT
//     x, y, z` is stored as `SELECT x AS p, …` — and the typed list a view's
//     declaration carries is the one that names the view's columns.
//
// The positional form is the production path, not a degenerate input. The server
// generates the typed list itself, naming an unaliased expression the way the engine
// reports it: `id + 1` is stored as `plus(id, 1)` and `tup.1` as `tupleElement(tup,
// 1)`, while this analysis names that output from the statement's own text. The two
// name sets therefore disagree for every view that selects an expression without an
// alias, and the declared names — in the body's own order, which the engine preserves
// — are the columns the registry holds. Reading that disagreement as a gap discarded
// every edge of such a view.
//
// Without a list the view exposes the body's own output names.
//
// A wildcard over a relation whose columns the registry does not describe is one
// output column here, while the engine expands it to the view's declared columns.
// viewPositionTargets gives such a wildcard every declared name it spans instead of
// only the positionally-paired one.
func (a *Analyzer) generateEdgesForViewTarget(sp *scope.Scope, targetDatabase, targetTable string, declared *viewColumnList) {
	if sp == nil {
		return
	}
	targetColumns := func(_ int, output scope.OutputColumn) []string {
		return []string{output.Alias}
	}
	if declared != nil {
		names := declared.names
		switch {
		case !declared.typed:
			targetColumns = viewPositionTargets(sp, names)
		case !declaredNamesMatchTheBody(sp, names):
			targetColumns = viewPositionTargets(sp, names)
		default:
			// The names agree, so the list only orders the view's columns.
		}
	}
	a.emitTargetEdges(sp, targetDatabase, targetTable, targetColumns)
}

// declaredNamesMatchTheBody reports whether a declared column list names exactly the
// body's output columns, which is the condition under which a typed list orders the
// view's columns rather than renaming them.
func declaredNamesMatchTheBody(sp *scope.Scope, declared []string) bool {
	outputs := sp.GetOutputColumns()
	if len(declared) != len(outputs) {
		return false
	}
	declaredSet := make(map[string]bool, len(declared))
	for _, name := range declared {
		declaredSet[name] = true
	}
	for _, output := range outputs {
		if !declaredSet[output.Alias] {
			return false
		}
	}
	return true
}

// viewPositionTargets maps a view body's outputs onto a declared column list by
// position. A wildcard output stands for every declared column it spans: the body has
// fewer outputs than the declaration when a `*` over a relation whose columns the
// registry does not describe is one output column here while the engine expands it.
// Each output keeps at least one declared name, and a wildcard takes every name not
// reserved for the outputs after it — so `CREATE VIEW v (a, b, c) AS SELECT * FROM
// unknown` maps unknown.* onto a, b and c, `SELECT id, *` maps id to a and the wildcard
// to the rest, and `SELECT *, id` leaves the last declared name for id. The names a
// wildcard spans among several wildcards are unknowable; giving each output at least
// one name and every name to one output keeps the declared columns covered once. When
// the declaration has no more names than the body has outputs, each output takes its
// own position as before.
func viewPositionTargets(sp *scope.Scope, names []string) func(index int, output scope.OutputColumn) []string {
	outputs := sp.GetOutputColumns()
	targets := make([][]string, len(outputs))
	next := 0
	for i, output := range outputs {
		if output.Alias == wildcardColumn && len(names) > len(outputs) && next < len(names) {
			// Reserve one name for each output after this wildcard; the wildcard takes
			// the rest, so every output still gets a name.
			end := len(names) - (len(outputs) - i - 1)
			if end < next+1 {
				end = next + 1
			}
			if end > len(names) {
				end = len(names)
			}
			targets[i] = names[next:end]
			next = end
			continue
		}
		if next < len(names) {
			targets[i] = []string{names[next]}
			next++
			continue
		}
		targets[i] = []string{output.Alias}
	}
	return func(index int, output scope.OutputColumn) []string {
		if index < len(targets) {
			return targets[index]
		}
		return []string{output.Alias}
	}
}

// emitTargetEdges records the scope's output columns against the columns of a stored
// object. targetColumns names the columns output index writes; guessing a name would
// name a column the object does not have. A single output may cover several target
// columns: a wildcard over a relation whose columns are unknown stands for every
// declared column it spans.
func (a *Analyzer) emitTargetEdges(sp *scope.Scope, targetDatabase, targetTable string, targetColumns func(index int, output scope.OutputColumn) []string) {
	if sp == nil {
		return
	}
	for i, output := range sp.GetOutputColumns() {
		for _, column := range targetColumns(i, output) {
			for _, source := range output.Sources {
				resolutions, err := a.resolveColumnRefs(sp, source.Ref)
				if err != nil {
					a.diagnostics.Unresolved("an output target", source.Ref)
					continue
				}
				for _, res := range resolutions {
					res = a.canonicalResolution(res)
					if res.Relation != nil && (res.Relation.IsCTE || res.Relation.IsSubquery) {
						a.traceThroughTableLineageToTarget(res.Relation, res.Ref.Column, targetDatabase, targetTable, column, source.Transform)
						continue
					}
					a.addRelation(scope.NewLineageEdge(
						res.Ref.Schema, res.Ref.Table, res.Ref.Column,
						targetDatabase, targetTable, column,
						source.Transform,
						false,
					))
				}
			}
		}
	}
	a.emitPredicateInfluences(sp, targetDatabase, targetTable)
}

// ---------------------------------------------------------------------------
// Predicates
// ---------------------------------------------------------------------------

// collectPredicates records every column a predicate reads as an influence on the rows
// the current scope produces. resolveAliases is set for a clause that may name a
// select-list alias, as HAVING and QUALIFY may.
func (a *Analyzer) collectPredicates(expr nodes.Node, sp *scope.Scope, transform model.Transformation, resolveAliases bool) {
	if nodeOrNil(expr) == nil || sp == nil {
		return
	}
	for _, ref := range a.extractColumns(expr, sp) {
		a.recordInfluence(sp, ref, transform, resolveAliases)
	}
}

// recordInfluence records one predicate column against the rows the scope produces.
//
// A reference to a relation the query cannot name is answered here, because the influence
// store resolves every reference against the scope: handed one of those, it would report a
// gap for the subquery's columns and bind an ARRAY JOIN's introduced name to a stored
// column of the same name, which is not the value the predicate reads.
func (a *Analyzer) recordInfluence(sp *scope.Scope, ref scope.ColumnRef, transform model.Transformation, resolveAliases bool) {
	if relation, ok := a.lookupQueryLocal(sp, ref); ok {
		a.influences.Add(sp, algorithm.Influence{Relation: relation, Column: ref.Column, Transform: transform})
		return
	}
	a.influences.Resolve(sp, ref, transform, resolveAliases)
}

// emitPredicateInfluences adds one edge per predicate column of sp to the rows the
// statement produces. The target column is empty: a predicate decides which rows are
// emitted, not the value of any one column.
//
// The target is temporary exactly when it is the statement's own result. A view,
// materialized view, INSERT or CTAS writes a stored object, and a consumer that keeps
// temporary targets out of the graph drops every predicate of those statements.
func (a *Analyzer) emitPredicateInfluences(sp *scope.Scope, targetDatabase, targetTable string) {
	a.influences.Emit(sp, targetDatabase, targetTable, targetTable == resultTableName, algorithm.Emitter{
		Trace:   a.traceThroughTableLineageToTarget,
		AddEdge: a.addRelation,
		NewEdge: scope.NewLineageEdge,
	})
}
