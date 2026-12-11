// Package lineage_test pins the contract the root package adds on top of the
// dialect analyzers: a script is split into statements here, each statement is fed
// to a single-statement analyzer, and their edges are merged.
package lineage_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/catalog"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/engines"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/testutil"
)

// analyzer is the root package over the engines this build supports: the dialects
// export their registrations and the process assembles them, which is what the
// tests here exercise. A nil catalog is enough for the statements they use.
var analyzer = lineage.NewAnalyzer(nil, engines.Registrations()...)

// scriptEngines are the engines that register a splitter, so every one of them has
// to agree on what a multi-statement script means.
var scriptEngines = []storepb.Engine{
	storepb.Engine_MYSQL,
	storepb.Engine_TIDB,
	storepb.Engine_MARIADB,
	storepb.Engine_POSTGRES,
	storepb.Engine_STARROCKS,
	storepb.Engine_DORIS,
	storepb.Engine_MSSQL,
}

// TestScriptStatementsStayIndependent pins the unified multi-statement policy.
// Before the split moved above the dialects the engines disagreed: the MySQL
// family rejected a script whole, so a MANUAL_SQL script failed and the runner
// cleared the object's stored lineage, while PostgreSQL analyzed it.
func TestScriptStatementsStayIndependent(t *testing.T) {
	t.Parallel()

	for _, engine := range scriptEngines {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()

			relations, err := analyzer.Analyze(context.Background(), engine,
				"SELECT a FROM t1; SELECT b FROM t2")
			require.NoError(t, err)
			require.True(t, hasScriptEdge(relations, "t1", "a", model.ResultTableName, "a"),
				"the first statement's edge is missing: %s", testutil.FormatRelations(relations))
			require.True(t, hasScriptEdge(relations, "t2", "b", model.ResultTableName, "b"),
				"the second statement's edge is missing: %s", testutil.FormatRelations(relations))
		})
	}
}

// TestScriptStatementsDoNotShareScope pins that each statement is analyzed as if
// it were alone. Both cases are the ones the PostgreSQL corpus used to pin while
// that analyzer walked a whole script itself: a predicate collected while
// analyzing one statement must not reach the next statement's result, and a CTE a
// statement declares must not resolve in the statement after it.
func TestScriptStatementsDoNotShareScope(t *testing.T) {
	t.Parallel()

	for _, engine := range []storepb.Engine{storepb.Engine_MYSQL, storepb.Engine_POSTGRES} {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()

			// The UPDATE's subquery WHERE decides which rows the subquery yields,
			// and it used to be attributed to the next statement's result.
			relations, err := analyzer.Analyze(context.Background(), engine,
				"UPDATE t SET a = (SELECT y FROM s WHERE s.z > 1); SELECT x FROM u")
			require.NoError(t, err)
			require.True(t, hasScriptEdge(relations, "s", "y", "t", "a"),
				"the UPDATE's own edge is missing: %s", testutil.FormatRelations(relations))
			require.True(t, hasScriptEdge(relations, "u", "x", model.ResultTableName, "x"),
				"the SELECT's own edge is missing: %s", testutil.FormatRelations(relations))
			for _, relation := range relations {
				require.NotEqual(t, "s.z", relation.Source.Table.Name+"."+relation.Source.Name,
					"the subquery predicate leaked out of its statement: %s", testutil.FormatRelations(relations))
			}

			// The second statement names `c`, which only the first statement
			// declared, so it is a stored relation the second statement reads.
			relations, err = analyzer.Analyze(context.Background(), engine,
				"WITH c AS (SELECT x FROM s) SELECT x FROM c; SELECT y FROM c")
			require.NoError(t, err)
			require.True(t, hasScriptEdge(relations, "s", "x", model.ResultTableName, "x"),
				"the first statement's edge is missing: %s", testutil.FormatRelations(relations))
			require.True(t, hasScriptEdge(relations, "c", "y", model.ResultTableName, "y"),
				"the CTE leaked into the next statement, or its edge is missing: %s", testutil.FormatRelations(relations))
		})
	}
}

// TestUnmodelledStatementIsAGapBesideTheOthers pins the error taxonomy the
// engines share: a statement shape an analyzer does not model is a gap beside the
// edges the other statements produced, never a failure that discards them.
//
// Both engines below model MERGE and report it as a gap. StarRocks is deliberately
// absent: its pinned grammar has no MERGE rule, so a MERGE fails a StarRocks script
// at the parser instead — pinned in the starrocks package and recorded in
// .agents/docs/omni-upstream-defects.md.
func TestUnmodelledStatementIsAGapBesideTheOthers(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		engine storepb.Engine
		merge  string
	}{
		{
			engine: storepb.Engine_POSTGRES,
			merge:  "MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN UPDATE SET a = s.a",
		},
		{
			engine: storepb.Engine_DORIS,
			merge:  "MERGE INTO t1 USING t2 ON t1.id = t2.id WHEN MATCHED THEN UPDATE SET t1.name = t2.tag",
		},
	} {
		t.Run(tc.engine.String(), func(t *testing.T) {
			t.Parallel()

			relations, err := analyzer.Analyze(context.Background(), tc.engine,
				"SELECT a FROM t1; "+tc.merge)

			var unsupported *lineage.UnsupportedStatementError
			require.ErrorAs(t, err, &unsupported, "a MERGE has to be reported, not silently skipped")
			require.Contains(t, unsupported.Error(), "MERGE")
			require.True(t, hasScriptEdge(relations, "t1", "a", model.ResultTableName, "a"),
				"the other statement's edge must survive: %s", testutil.FormatRelations(relations))
		})
	}
}

// TestScriptParseErrorFailsWhole pins that a script whose text does not parse
// yields no result at all: the caller discards what it stored, because nothing
// about a script that cannot be read can be trusted. It is the only failure that
// clears an object's lineage.
func TestScriptParseErrorFailsWhole(t *testing.T) {
	t.Parallel()

	for _, engine := range scriptEngines {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()

			relations, err := analyzer.Analyze(context.Background(), engine,
				"SELECT a FROM t1; THIS IS NOT SQL")
			require.Error(t, err)
			require.Nil(t, relations)
		})
	}
}

// TestPartialAnalysisReportsStructuredDiagnostics pins that a partial analysis
// says what is missing as data and not only as prose: the API layer maps the
// categories onto its own enum, so a caller can act on the cause instead of
// parsing the server's sentence. The rendered text stays the contract the corpus
// and the stored version message rely on.
//
// The shape is a leading WITH clause before an INSERT, which MySQL does not accept:
// the grammar reads it and drops it, and the analyzer reports it rather than inventing
// a table for the CTE name. The same clause before an UPDATE or a DELETE is recovered
// from the statement text, so neither reports a gap any more.
func TestPartialAnalysisReportsStructuredDiagnostics(t *testing.T) {
	t.Parallel()

	relations, err := analyzer.Analyze(context.Background(), storepb.Engine_MYSQL,
		"SELECT id FROM a; WITH c AS (SELECT id FROM a) INSERT INTO dst (id) SELECT id FROM c")
	require.True(t, hasScriptEdge(relations, "a", "id", model.ResultTableName, "id"),
		"the other statement's edge must survive: %s", testutil.FormatRelations(relations))

	var unsupported *lineage.UnsupportedStatementError
	require.ErrorAs(t, err, &unsupported)
	require.Len(t, unsupported.Diagnostics, 1)
	require.Equal(t, model.DiagnosticNotModelled, unsupported.Diagnostics[0].Category)
	require.Equal(t, "WITH before INSERT", unsupported.Diagnostics[0].Subject)
	require.Zero(t, unsupported.Diagnostics[0].Reference)
	require.Contains(t, unsupported.Diagnostics[0].Detail, "drops the CTE")
	require.Zero(t, unsupported.Omitted)
	require.Contains(t, unsupported.Error(), "not modelled: WITH before INSERT")
}

// hasScriptEdge reports whether an edge connects the two named columns.
func hasScriptEdge(relations []model.ColumnRelation, sourceTable, sourceColumn, targetTable, targetColumn string) bool {
	for _, relation := range relations {
		if relation.Source.Table.Name == sourceTable && relation.Source.Name == sourceColumn &&
			relation.Target.Table.Name == targetTable && relation.Target.Name == targetColumn {
			return true
		}
	}
	return false
}

// Which engines bind an identifier case-insensitively is the engine's own fact, and the
// dialect states it once: T-SQL under its default collation does, and every other engine
// this build supports does not — MySQL on a case-sensitive filesystem and PostgreSQL's
// unquoted names really do treat `t` and `T` as two objects. An engine nothing is
// registered for answers false, because nothing is known about how it names things.
func TestFoldingIsDeclaredByTheDialect(t *testing.T) {
	t.Parallel()

	require.True(t, analyzer.FoldsIdentifiers(storepb.Engine_MSSQL))
	for _, engine := range []storepb.Engine{
		storepb.Engine_MYSQL,
		storepb.Engine_TIDB,
		storepb.Engine_MARIADB,
		storepb.Engine_POSTGRES,
		storepb.Engine_STARROCKS,
		storepb.Engine_DORIS,
		storepb.Engine_OCEANBASE,
	} {
		require.False(t, analyzer.FoldsIdentifiers(engine), "%s must not fold identifiers", engine)
	}
}

// A producer outside the analyzers records edges from SQL it parses itself, so it needs the
// registry's identity for the name the statement wrote — the reported-statement classifier
// is the one this exists for. An engine that does not fold keeps the name it was given, and
// so does an object the registry does not know or cannot answer for.
func TestCanonicalIdentifierAnswersWithTheRegisteredSpelling(t *testing.T) {
	t.Parallel()

	cat := testutil.NewMemoryCatalogProvide()
	cat.AddTable(&catalog.TableMeta{ID: model.ObjectIdentifier{Schema: "dbo", Name: "Users"}})
	folding := lineage.NewAnalyzer(cat, engines.Registrations()...)

	named := model.ObjectIdentifier{Schema: "dbo", Name: "users"}
	require.Equal(t, model.ObjectIdentifier{Schema: "dbo", Name: "Users"},
		folding.CanonicalIdentifier(context.Background(), storepb.Engine_MSSQL, named))
	require.Equal(t, named,
		folding.CanonicalIdentifier(context.Background(), storepb.Engine_MYSQL, named),
		"an engine whose identifiers are case-sensitive must keep the name it was given")
	require.Equal(t, model.ObjectIdentifier{Schema: "dbo", Name: "absent"},
		folding.CanonicalIdentifier(context.Background(), storepb.Engine_MSSQL, model.ObjectIdentifier{Schema: "dbo", Name: "absent"}),
		"an object the registry does not know keeps the name the statement wrote")
	require.Equal(t, named, analyzer.CanonicalIdentifier(context.Background(), storepb.Engine_MSSQL, named),
		"a caller with no catalog cannot resolve anything, and records the name as written")
}
