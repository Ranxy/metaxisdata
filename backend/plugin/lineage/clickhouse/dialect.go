// Package clickhouse provides direct lineage analysis for ClickHouse SQL.
//
// It is built on github.com/bytebase/omni's ClickHouse parser, whose node types
// live in the parser package, and it walks that AST itself. omni's own span
// resolver is deliberately not used: it answers "which columns is this result
// reachable from" and carries no transformation, while an edge in this model is
// a source column, a target column and the operations between them (see
// .agents/docs/omni-grammar-support.md).
//
// Four facts about the engine shape the traversal:
//
//   - ClickHouse has no schema level, so an object is database.table. The
//     qualifier therefore lives in the database slot of a relation, which is the
//     shape the MySQL family already has — scope.TableRef.Schema holds it and
//     scope.NewLineageEdge records it as a database.
//   - An identifier is bound byte for byte: a table created as `Foo` is not found
//     as `foo` (UNKNOWN_TABLE) and a column spelt in another case is
//     UNKNOWN_IDENTIFIER. The dialect therefore leaves the resolver's name
//     comparison alone (FoldIdentifierNames is false).
//   - A materialized view is a write trigger with its own storage: with a TO
//     clause the body's rows land in the named table, without one they land in
//     the view's implicit .inner_id table, and `SELECT * FROM mv` reads that
//     storage. Its body is therefore mapped onto the table it feeds, not onto
//     the statement's own result.
//   - PREWHERE, WHERE, HAVING and QUALIFY all decide which rows a query emits
//     without any of them contributing a value. They are recorded as predicate
//     influences so a filter's columns are not silently absent from the graph.
package clickhouse

import (
	"context"
	"strings"

	"github.com/pkg/errors"

	nodes "github.com/bytebase/omni/clickhouse/parser"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/algorithm"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/catalog"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"
)

// Special table/column markers shared with the other analyzers.
const (
	resultTableName   = model.ResultTableName
	deletionFieldName = model.DeletionColumnName
	wildcardColumn    = model.WildcardColumn
)

// Registration binds ClickHouse to the analyzer this package provides. The
// process assembles the registered engines where it is built, so this package
// does not register itself into package state.
func Registration() lineage.EngineRegistration {
	return lineage.EngineRegistration{
		Engine:  storepb.Engine_CLICKHOUSE,
		Analyze: Analyze,
		Split:   SplitStatements,
		// Measured on ClickHouse 26.3: `foo` for a table created as `Foo` answers
		// UNKNOWN_TABLE (code 60), and a column spelt in another case answers
		// UNKNOWN_IDENTIFIER (code 47). There is no collation that folds them, so the
		// dialect keeps the resolver's byte-for-byte comparison.
		FoldIdentifierNames: false,
	}
}

// SplitStatements splits a script at its own statement boundaries.
//
// The split is the parser's, not a scan for semicolons: a `$$…$$` or `$tag$…$tag$`
// string, a `#` line comment, a nested block comment and an `INSERT … FORMAT`
// payload all contain text that a naive split would cut in half.
func SplitStatements(script string) []string {
	segments := nodes.Split(script)
	var statements []string
	for _, segment := range segments {
		if segment.Empty() {
			continue
		}
		// The segment keeps its terminating semicolon and any same-line comment after it.
		// The semicolon is not part of the statement, so it goes; a comment the statement
		// carries is left where the author put it.
		text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(segment.Text), ";"))
		if text == "" {
			continue
		}
		statements = append(statements, text)
	}
	return statements
}

// Analyze parses a single ClickHouse statement and returns its column relations.
func Analyze(ctx context.Context, sql string, cat catalog.Provide) ([]model.ColumnRelation, error) {
	return NewAnalyzer(ctx, sql, cat).AnalyzeRelations()
}

// Analyzer analyzes one ClickHouse statement.
type Analyzer struct {
	ctx        context.Context
	sql        string
	scopeStack []*scope.Scope
	edges      *algorithm.EdgeSet
	catalog    *catalog.Cache

	influences  *algorithm.Influences
	diagnostics *algorithm.Diagnostics

	// scalarAliases holds the statement's `WITH <expr> AS <name>` bindings. ClickHouse
	// allows a WITH item to be an expression rather than a subquery, and a reference to
	// such a name is a reference to the columns that expression reads.
	scalarAliases map[string]nodes.Expr
	// inTargetContext suppresses result edges while a statement's query is analyzed:
	// its columns are mapped onto the object the statement writes instead.
	inTargetContext bool
	// inSetOpArm suppresses an arm's own result edges: the merged operation emits them
	// once.
	inSetOpArm bool
	// queryLocalSeq names the relations this analysis invents. The name never reaches an
	// edge; it exists so each query-local relation has an address.
	queryLocalSeq int
	// queryLocal holds, per scope, the relations an expression reads through but cannot
	// name: a subquery's synthetic relation and the relation an ARRAY JOIN expands. They
	// are deliberately not in the scope — see resolveColumnRefs — so this is the only way
	// to reach them.
	queryLocal map[*scope.Scope]*queryLocalRelations

	// contextDatabase is the database the analyzed object lives in. A recovery that blanks a
	// qualifier can only be trusted when the qualifier agreed with it.
	contextDatabase string
	// refreshClause holds the materialized view's refresh clause while a recovered
	// statement is examined, so its DEPENDS ON details can be reported.
	refreshClause string
	// viewDatabase holds the database qualifier a recovered `db.pv(threshold = 5)` call
	// carried, so a qualifier naming another database is reported instead of being
	// attributed to the analysis context's.
	viewDatabase string
	// recoveredInsert is the target a recovered `WITH … INSERT` writes into, read from the
	// span the rewrite blanked.
	recoveredInsert *recoveredTarget
	// recoveredViewColumns is the column list a recovered `CREATE VIEW v (c1, c2)` declares,
	// read from the span the rewrite blanked: the grammar reads a column list only with a
	// type per entry, and the list renames the body by position.
	recoveredViewColumns []string
	// recoveredCTEColumns holds the column names a recovered `WITH c(c1, c2) AS (…)`
	// declares, read from the span the rewrite blanked: the grammar reads a CTE definition
	// as `name AS (…)`, and the list names the columns a reference to the CTE uses.
	recoveredCTEColumns map[string][]string
}

// NewAnalyzer creates a ClickHouse lineage analyzer for a single statement.
func NewAnalyzer(ctx context.Context, sql string, provide catalog.Provide) *Analyzer {
	diagnostics := algorithm.NewDiagnostics()
	analyzer := &Analyzer{
		ctx:           ctx,
		sql:           sql,
		scopeStack:    []*scope.Scope{scope.NewScope(nil)},
		edges:         algorithm.NewEdgeSet(),
		catalog:       catalog.NewCache(provide),
		influences:    algorithm.NewInfluences(diagnostics),
		diagnostics:   diagnostics,
		scalarAliases: make(map[string]nodes.Expr),
		queryLocal:    make(map[*scope.Scope]*queryLocalRelations),
	}
	if analysisContext, ok := catalog.GetAnalysisContext(ctx); ok {
		analyzer.contextDatabase = analysisContext.Database
	}
	return analyzer
}

// AnalyzeRelations parses the SQL and returns its column relations.
//
// Parsing is strict: a statement the parser refuses is an error, never a partial
// result. Multi-statement input is rejected because the analyzer is defined for
// exactly one statement; the caller splits a script and analyzes each statement.
func (a *Analyzer) AnalyzeRelations() ([]model.ColumnRelation, error) {
	statements, err := nodes.Parse(a.sql)
	if err != nil {
		if recovered, ok := a.reparse(); ok {
			statements, err = recovered, nil
		}
	}
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse ClickHouse SQL")
	}
	if len(statements) != 1 {
		return nil, errors.Errorf("expected exactly 1 statement, got %d", len(statements))
	}
	a.dispatch(statements[0])
	return a.partialOrComplete()
}

// partialOrComplete returns the edges with what could not be represented beside
// them. A shape the analyzer does not model keeps the edges it did find and is
// reported as a gap, so a coverage gap never reads as "this statement has no
// lineage"; a parse failure is the analyzer's own error and yields nothing.
func (a *Analyzer) partialOrComplete() ([]model.ColumnRelation, error) {
	if notes, omitted := a.diagnostics.Notes(); len(notes) > 0 {
		return a.edges.Edges(), &lineage.UnsupportedStatementError{Diagnostics: notes, Omitted: omitted}
	}
	return a.edges.Edges(), nil
}

// dispatch routes a parsed statement to its analyzer.
func (a *Analyzer) dispatch(stmt nodes.Statement) {
	// A recovered `WITH … INSERT` parses as the query alone, so the target the rewrite
	// blanked is mapped here rather than by an InsertStmt.
	if target := a.recoveredInsert; target != nil {
		if query, ok := stmt.(*nodes.SelectUnionStmt); ok {
			a.inTargetContext = true
			a.processQuery(query)
			a.inTargetContext = false
			a.generateEdgesForPositionalTarget(a.currentScope(), target.Database, target.Table,
				a.targetColumnsFor(target.Database, target.Table, target.Columns))
			return
		}
	}

	switch s := stmt.(type) {
	case *nodes.SelectUnionStmt:
		a.processQuery(s)
	case *nodes.CreateViewStmt:
		a.processCreateView(s)
	case *nodes.CreateTableStmt:
		a.processCreateTable(s)
	case *nodes.InsertStmt:
		a.processInsert(s)
	case *nodes.DeleteStmt:
		a.processDelete(s)
	case *nodes.UpdateStmt:
		a.processUpdate(s)
	case *nodes.AlterTableStmt:
		a.processAlterTable(s)
	case *nodes.CreateDictionaryStmt:
		// A dictionary's rows live in a LAYOUT, fed by a SOURCE that may be a table, a
		// URL, a file or another dictionary. Which of those it is decides whether there
		// is any relation to record, and the configuration is not a query.
		a.diagnostics.NotModelled("a dictionary definition", "CREATE DICTIONARY")
	case *nodes.CreateDatabaseStmt, *nodes.DropStmt, *nodes.TruncateStmt,
		*nodes.RenameStmt, *nodes.UseStmt, *nodes.SetStmt, *nodes.SystemStmt,
		*nodes.KillStmt, *nodes.AccessControlStmt, *nodes.OptimizeStmt, *nodes.WatchStmt,
		*nodes.BackupRestoreStmt, *nodes.ExplainStmt, *nodes.CreateFunctionStmt:
		// A statement kind that carries no column lineage, as in the other analyzers:
		// DDL other than a view or a created table, permissions, sessions, backups and
		// the like.
	default:
		// A statement node this build does not know. Saying so keeps an unanalyzable
		// shape from reading as a statement with no lineage.
		a.diagnostics.NotModelled("a statement kind the analyzer does not model", "")
	}
}

// ---------------------------------------------------------------------------
// Scope stack
// ---------------------------------------------------------------------------

func (a *Analyzer) pushScope() {
	a.scopeStack = append(a.scopeStack, scope.NewScope(a.currentScope()))
}

func (a *Analyzer) popScope() *scope.Scope {
	if len(a.scopeStack) <= 1 {
		return nil
	}
	last := a.scopeStack[len(a.scopeStack)-1]
	a.scopeStack = a.scopeStack[:len(a.scopeStack)-1]
	return last
}

func (a *Analyzer) currentScope() *scope.Scope {
	if len(a.scopeStack) == 0 {
		return nil
	}
	return a.scopeStack[len(a.scopeStack)-1]
}

// reparse retries a statement the first parse refused. Both rewrites this dialect owns are
// respellings, so neither changes the offsets the analysis reads expression text at.
func (a *Analyzer) reparse() ([]nodes.Statement, bool) {
	// The application-SQL path stores a statement with every literal replaced by `?`, and
	// hands the analyzer that text. ClickHouse's own parameters are `{name:Type}` and its
	// grammar refuses a bare `?` where an expression belongs, so a stored statement
	// containing any literal would otherwise be unanalyzable.
	if respelt, ok := respellPlaceholders(a.sql); ok {
		if statements, err := nodes.Parse(respelt); err == nil {
			return statements, true
		}
	}
	// A shape the pinned grammar refuses and the server runs.
	return a.recoverStatement()
}

// respellPlaceholders rewrites each `?` placeholder into a one-byte literal and reports
// whether it found any.
//
// One byte replaces one byte, so every offset still names the text the statement holds and
// the expression text this analysis reads is the statement's own. Only token positions the
// lexer reports as `?` are touched, so a question mark inside a string literal is left
// alone.
func respellPlaceholders(sql string) (string, bool) {
	tokens, err := nodes.Tokenize(sql)
	if err != nil {
		return "", false
	}
	var respelt []byte
	for _, token := range tokens {
		if token.Type != nodes.TokQuestion || token.End-token.Pos != 1 {
			continue
		}
		if respelt == nil {
			respelt = []byte(sql)
		}
		respelt[token.Pos] = '0'
	}
	if respelt == nil {
		return "", false
	}
	return string(respelt), true
}

// ---------------------------------------------------------------------------
// Edges
// ---------------------------------------------------------------------------

// addRelation records one column relation.
func (a *Analyzer) addRelation(relation model.ColumnRelation) {
	a.edges.Add(relation)
}

// canonicalResolution returns a resolved column unchanged. ClickHouse binds an
// identifier by its bytes, so the spelling a statement used is the spelling the
// object has and there is nothing to canonicalize; the hook exists because the
// scope and catalog layers call it through the same seam as the folding dialects.
func (*Analyzer) canonicalResolution(res scope.ResolvedColumn) scope.ResolvedColumn {
	return res
}

// tempTableLineage flattens a query-local relation's output columns into edges
// against a pseudo relation named targetName. A derived table, a CTE and a
// subquery in an expression all read their columns through this, so the outer
// query can trace a reference to the stored relation behind it.
func (a *Analyzer) tempTableLineage(sp *scope.Scope, names []string, targetName string) []model.ColumnRelation {
	lineage := make([]model.ColumnRelation, 0)
	for i, col := range sp.GetOutputColumns() {
		colName := col.Alias
		if i < len(names) {
			colName = names[i]
		}
		if colName == "" {
			colName = "column"
		}
		for _, source := range col.Sources {
			resolutions, err := a.resolveColumnRefs(sp, source.Ref)
			if err != nil {
				a.diagnostics.Unresolved("a temporary relation", source.Ref)
				continue
			}
			for _, res := range resolutions {
				res = a.canonicalResolution(res)
				if algorithm.FlattenTempSourceLineage(scope.NewLineageEdge, sp, res.Relation,
					res.Ref.Column, targetName, colName, source.Transform, &lineage) {
					continue
				}
				lineage = append(lineage, scope.NewLineageEdge(
					res.Ref.Schema, res.Ref.Table, res.Ref.Column,
					"", targetName, colName,
					source.Transform,
					true, // a query-local relation is not a stored object
				))
			}
		}
	}
	return lineage
}

// traceThroughTableLineage follows a reference into a query-local relation (a
// derived table, a CTE, an expression subquery) and adds the stored relations
// behind the named column as sources of outputAlias.
func (a *Analyzer) traceThroughTableLineage(tableRef *scope.TableRef, columnName, outputAlias string, transform []model.Transformation) {
	algorithm.TraceThroughTableLineage(scope.NewLineageEdge, a.addRelation, tableRef, columnName, outputAlias, transform)
}

// traceThroughTableLineageToTarget is traceThroughTableLineage with a stored
// target instead of the statement's own result.
func (a *Analyzer) traceThroughTableLineageToTarget(tableRef *scope.TableRef, columnName, targetSchema, targetTable, targetColumn string, transform []model.Transformation) {
	algorithm.TraceThroughTableLineageToTarget(scope.NewLineageEdge, a.addRelation, tableRef, columnName, targetSchema, targetTable, targetColumn, transform)
}
