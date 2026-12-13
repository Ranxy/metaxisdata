package clickhouse

import (
	"strings"

	nodes "github.com/bytebase/omni/clickhouse/parser"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"
)

// ---------------------------------------------------------------------------
// CREATE VIEW / CREATE MATERIALIZED VIEW
// ---------------------------------------------------------------------------

// processCreateView analyzes the body of a CREATE VIEW or CREATE MATERIALIZED VIEW and
// maps its output columns onto the relation the rows land in.
//
// A materialized view is a write trigger, not a stored query: its body runs on every
// insert into the source table and writes into a target. With a TO clause that target
// is the named table; without one it is the view's own implicit storage, which the
// engine keeps under the view's name. Either way the edges name the table that gains
// the rows, never the statement's own result.
func (a *Analyzer) processCreateView(stmt *nodes.CreateViewStmt) {
	if stmt == nil || stmt.Subquery == nil {
		return
	}
	targetDatabase, targetTable, ok := viewTarget(stmt)
	if !ok {
		return
	}
	a.inTargetContext = true
	a.processQuery(stmt.Subquery)
	a.inTargetContext = false
	a.generateEdgesForViewTarget(a.currentScope(), targetDatabase, targetTable, viewColumns(stmt, a.recoveredViewColumns))
}

// viewTarget names the relation a view's rows land in.
func viewTarget(stmt *nodes.CreateViewStmt) (database, table string, ok bool) {
	if stmt.Materialized && stmt.ToTable != "" {
		database, table = splitQualifiedName(stmt.ToTable)
		// `TO t` inside `CREATE MATERIALIZED VIEW db.mv` names the view's own database.
		if database == "" {
			database = stmt.Database
		}
		return database, table, table != ""
	}
	return stmt.Database, stmt.Name, stmt.Name != ""
}

// ---------------------------------------------------------------------------
// CREATE TABLE
// ---------------------------------------------------------------------------

// processCreateTable analyzes a table-creating statement that fills the table from a
// query: `CREATE TABLE t ENGINE = … AS SELECT …` and `CREATE TABLE t AS other_table`.
//
// The plain form — a column list and an engine — carries no lineage, and neither does
// `CREATE TABLE t AS remote(…)`, whose rows come from a function this analysis cannot
// name.
func (a *Analyzer) processCreateTable(stmt *nodes.CreateTableStmt) {
	if stmt == nil {
		return
	}
	if stmt.AsFunc != nil {
		a.diagnostics.NotModelled("a relation a table function builds", stmt.AsFunc.Name)
		return
	}
	if stmt.Subquery == nil {
		// `CREATE TABLE t AS other` copies the other table's structure and no rows, and a
		// column list with an engine creates an empty table.
		return
	}
	a.inTargetContext = true
	a.processQuery(stmt.Subquery)
	a.inTargetContext = false
	a.generateEdgesForPositionalTarget(a.currentScope(), stmt.Database, stmt.Name, tableElementNames(stmt.Columns))
}

// ---------------------------------------------------------------------------
// INSERT
// ---------------------------------------------------------------------------

// processInsert analyzes INSERT … SELECT and INSERT … VALUES.
//
// A SELECT source maps its output columns onto the target's columns positionally. A
// VALUES source contributes no source column — every value is a literal — so the
// statement records no edge, which is the honest answer rather than a gap.
func (a *Analyzer) processInsert(stmt *nodes.InsertStmt) {
	if stmt == nil {
		return
	}
	if stmt.Func != nil {
		// INSERT INTO FUNCTION reads a query but writes to a table function, so there is
		// no stored object to name as the target. Its reads are still the statement's.
		a.diagnostics.NotModelled("a target a table function names", stmt.Func.Name)
		return
	}
	database, table := stmt.Database, stmt.Table
	if table == "" {
		return
	}
	targetColumns := a.targetColumnsFor(database, table, stmt.Columns)

	switch {
	case stmt.Select != nil:
		a.inTargetContext = true
		a.processQuery(stmt.Select)
		a.inTargetContext = false
		a.generateEdgesForPositionalTarget(a.currentScope(), database, table, targetColumns)
	case len(stmt.Values) > 0, stmt.Format != "", stmt.Data != "":
		// Every column comes from a literal or from the raw payload, so no source column
		// reaches the target. Nothing to record, and nothing missing.
	default:
		// `INSERT INTO t () VALUES ()` and its relatives write no column.
	}
}

// targetColumnsFor resolves the columns an INSERT fills. A declared list wins; without
// one the columns are the target's own, in registry order, which is what makes
// `INSERT INTO t SELECT …` name the right fields.
//
// A target the registry does not describe leaves those names unknown. The mapping then
// falls back to the query's own output names, which are not the target's — so the guess
// is reported rather than passed off as a known target. The edges still record what the
// statement reads and which relation it writes; the note says which names were taken
// from the query because the target's were unavailable.
func (a *Analyzer) targetColumnsFor(database, table string, declared []string) []string {
	if len(declared) > 0 {
		return declared
	}
	meta := a.catalogTable(&scope.TableRef{Schema: database, Table: table})
	if meta == nil {
		a.diagnostics.NotModelled("an insert target whose columns the registry does not describe",
			model.ObjectIdentifier{Database: database, Name: table}.FullName())
		return nil
	}
	names := make([]string, 0, len(meta.Columns))
	for _, column := range meta.Columns {
		names = append(names, column.Name)
	}
	return names
}

// ---------------------------------------------------------------------------
// Mutations
// ---------------------------------------------------------------------------

// processDelete analyzes the lightweight `DELETE FROM t WHERE …` statement.
//
// A deletion writes no column of the target: its predicate decides which rows the
// table loses. Those columns therefore reach the model's deletion field, which is the
// only column a deletion has (see backend/plugin/lineage/AGENTS.md).
func (a *Analyzer) processDelete(stmt *nodes.DeleteStmt) {
	if stmt == nil {
		return
	}
	database, table := splitQualifiedName(stmt.Table)
	if table == "" {
		return
	}
	a.emitDeletionEdges(stmt.Where, database, table)
}

// processUpdate analyzes the lightweight `UPDATE t SET … WHERE …` statement.
//
// Only the assignments are modelled: an update's predicate is not, because the model
// has no column an unwritten row-set influence could reach. That is the rule every
// dialect follows, not a ClickHouse gap.
func (a *Analyzer) processUpdate(stmt *nodes.UpdateStmt) {
	if stmt == nil {
		return
	}
	database, table := splitQualifiedName(stmt.Table)
	if table == "" {
		return
	}
	a.emitAssignmentEdges(stmt.Assignments, database, table)
}

// processAlterTable analyzes the ALTER TABLE forms that modify rows.
//
// `ALTER TABLE … DELETE WHERE …` and `ALTER TABLE … UPDATE … WHERE …` are the mutation
// statements ClickHouse had before the lightweight forms, and they carry the same
// meaning: the DELETE clause selects the rows that go, the UPDATE clause assigns
// values. Every other alter clause — adding a column, moving a partition, changing a
// codec — changes structure and carries no column lineage.
func (a *Analyzer) processAlterTable(stmt *nodes.AlterTableStmt) {
	if stmt == nil {
		return
	}
	database, table := stmt.Database, stmt.Table
	if table == "" {
		return
	}
	for _, clause := range stmt.Clauses {
		if clause == nil {
			continue
		}
		switch strings.ToUpper(clause.Action) {
		case "DELETE":
			a.emitDeletionEdges(clause.Where, database, table)
		case "UPDATE":
			a.emitAssignmentEdges(clause.Assignments, database, table)
		default:
			// A structural clause.
		}
	}
}

// emitDeletionEdges records one edge per column the deletion's predicate reads, against
// the target's deletion field.
func (a *Analyzer) emitDeletionEdges(where nodes.Node, database, table string) {
	if nodeOrNil(where) == nil {
		return
	}
	transform := []model.Transformation{model.NewDeleteTransformation(a.exprTextOf(where))}
	for _, ref := range a.targetColumnsRead(where, database, table) {
		a.addRelation(scope.NewLineageEdge(
			ref.Schema, table, ref.Column,
			database, table, deletionFieldName,
			transform,
			false,
		))
	}
}

// emitAssignmentEdges records the sources of every column an update assigns.
//
// An assignment reads the row it writes, so `SET n = n + 1` makes the target column its
// own source. That is a real edge: the new value depends on the old one.
func (a *Analyzer) emitAssignmentEdges(assignments []*nodes.AssignmentExpr, database, table string) {
	for _, assignment := range assignments {
		if assignment == nil || assignment.Column == "" || nodeOrNil(assignment.Value) == nil {
			continue
		}
		exprText := a.exprTextOf(assignment.Value)
		transform := []model.Transformation{a.classifyExpression(assignment.Value)}
		sources := a.targetColumnsRead(assignment.Value, database, table)
		if len(sources) == 0 {
			// A constant assignment writes the column from nothing; that is not a gap but
			// also not an edge.
			continue
		}
		for _, ref := range sources {
			a.addRelation(scope.NewLineageEdge(
				ref.Schema, table, ref.Column,
				database, table, assignment.Column,
				transform,
				false,
			))
		}
		_ = exprText
	}
}

// targetColumnsRead returns the target table's own columns an expression reads.
//
// A mutation's expression resolves against the row being modified, so an unqualified
// name is a column of the target, and a reference that names another relation is not
// modelled: a ClickHouse mutation modifies one table, so the only way it reads one is a
// subquery, and the model has no field for a row set another relation decided.
//
// Such a reference is reported rather than skipped. Dropping it left
// `ALTER TABLE a DELETE WHERE x IN (SELECT x FROM b)` reading as a deletion whose only
// input is `a.x`; a multi-table DELETE's join is reported for the same reason
// (backend/plugin/lineage/AGENTS.md). Modelling `b.x -> a.__deletion__` was the
// alternative, and it would name b's column as a source of a's rows without the
// transformation or the join that produced it.
func (a *Analyzer) targetColumnsRead(expr nodes.Node, database, table string) []scope.ColumnRef {
	if nodeOrNil(expr) == nil {
		return nil
	}
	// The target's row is the only relation a mutation has, and resolving against it is
	// what lets a qualified reference be recognized. Reading the expression without a
	// scope collapsed `b.x` into the bare name `b` and then recorded it as a column of the
	// target, so the branch below that reports a reference to another relation could not
	// be reached at all.
	mutationScope := scope.NewScope(nil)
	mutationScope.AddTable(&scope.TableRef{Schema: database, Table: table})
	targetColumns := a.describedColumns(database, table)

	refs := a.extractColumns(expr, mutationScope)
	out := make([]scope.ColumnRef, 0, len(refs))
	for _, ref := range refs {
		if _, ok := a.lookupQueryLocal(mutationScope, ref); ok {
			// A subquery's columns are named by the subquery's own analysis, and the
			// `not modelled` note at the end of this function says so. Keeping them here
			// would name the synthetic relation this analysis invented for the subquery.
			continue
		}
		if ref.Table != "" && ref.Table != table {
			a.diagnostics.NotModelled("a mutation that reads another relation", mutationRefName(ref))
			continue
		}
		if ref.Schema != "" && database != "" && ref.Schema != database {
			a.diagnostics.NotModelled("a mutation that reads another relation", mutationRefName(ref))
			continue
		}
		// A dotted path whose base names neither a relation nor a column of the target —
		// `b.x` in `ALTER TABLE a … WHERE b.x = 1` — resolves to its base segment alone.
		// The reference cannot be attributed, so it is reported; recording the base as a
		// column of the target put `a.b` in the graph, a column the table does not have.
		// Measured on 26.3.77.6: the server refuses such a statement (Code 47).
		if ref.Table == "" && ref.Schema == "" && targetColumns != nil && !targetColumns[ref.Column] {
			a.diagnostics.NotModelled("a mutation that reads another relation", ref.Column)
			continue
		}
		ref.Table = table
		if ref.Schema == "" {
			ref.Schema = database
		}
		out = append(out, ref)
	}
	// The subquery itself is never modelled: its unqualified names belong to whatever the
	// subquery selects from rather than to the target's row. Its columns would otherwise
	// vanish with nothing said about them.
	if containsSubquery(expr) {
		a.diagnostics.NotModelled("a mutation that reads a subquery", "")
	}
	return out
}

// describedColumns returns the target's column names, or nil when the registry does not
// describe it.
func (a *Analyzer) describedColumns(database, table string) map[string]bool {
	meta := a.catalogTable(&scope.TableRef{Schema: database, Table: table})
	if meta == nil || len(meta.Columns) == 0 {
		return nil
	}
	names := make(map[string]bool, len(meta.Columns))
	for _, column := range meta.Columns {
		names[column.Name] = true
	}
	return names
}

// mutationRefName names a reference the way the statement wrote it, so a gap points at
// the relation the mutation read rather than at the target's column.
func mutationRefName(ref scope.ColumnRef) string {
	switch {
	case ref.Schema != "":
		return ref.Schema + "." + ref.Table + "." + ref.Column
	case ref.Table != "":
		return ref.Table + "." + ref.Column
	default:
		return ref.Column
	}
}

// containsSubquery reports whether an expression holds a subquery. A mutation's
// expression is walked without a scope, so a subquery's columns are not resolved there;
// the caller reports the gap instead.
func containsSubquery(expr nodes.Node) bool {
	found := false
	walkNodes(expr, func(node nodes.Node) {
		if _, ok := node.(*nodes.SubqueryExpr); ok {
			found = true
		}
	})
	return found
}

// ---------------------------------------------------------------------------
// Names
// ---------------------------------------------------------------------------

// splitQualifiedName splits a possibly-qualified object name into its database and table
// segments, with any quoting removed. ClickHouse has no schema level, so a three-part
// name cannot occur in a stored statement.
func splitQualifiedName(name string) (database, table string) {
	parts := strings.Split(strings.TrimSpace(name), ".")
	clean := func(part string) string {
		return strings.Trim(part, "`\"[] ")
	}
	switch len(parts) {
	case 1:
		return "", clean(parts[0])
	default:
		return clean(parts[len(parts)-2]), clean(parts[len(parts)-1])
	}
}

// viewColumnList is the column list a view declaration states, when it states one.
type viewColumnList struct {
	// names are the declared names, in the order the declaration writes them.
	names []string
	// typed reports that every entry carries a type, which decides whether the engine
	// reads the list by name or by position (see generateEdgesForViewTarget).
	typed bool
}

// viewColumns reads the column list a view or materialized view declares. The pinned
// grammar reads a column definition only with a type per entry, so a list of bare
// names is recovered from the statement's own text and arrives through recovered.
func viewColumns(stmt *nodes.CreateViewStmt, recovered []string) *viewColumnList {
	if len(stmt.Columns) == 0 {
		if len(recovered) == 0 {
			return nil
		}
		return &viewColumnList{names: recovered}
	}
	declared := &viewColumnList{names: tableElementNames(stmt.Columns), typed: true}
	for _, element := range stmt.Columns {
		if element == nil || element.Type == nil {
			// A list without a type per entry renames by position.
			declared.typed = false
		}
	}
	return declared
}

// tableElementNames returns the names a column definition list declares, which is the
// positional column list a created table states.
func tableElementNames(elements []*nodes.TableElement) []string {
	if len(elements) == 0 {
		return nil
	}
	names := make([]string, 0, len(elements))
	for _, element := range elements {
		if element == nil || element.Name == "" {
			continue
		}
		names = append(names, element.Name)
	}
	return names
}
