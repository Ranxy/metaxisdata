package hive

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/catalog"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/testutil"
)

// TestCatalogIsReadOncePerRelation pins the analyzer-level cache: a statement that
// names a relation twice reads the store once.
func TestCatalogIsReadOncePerRelation(t *testing.T) {
	t.Parallel()

	cat := testutil.NewMemoryCatalogProvide()
	cat.AddTable(&catalog.TableMeta{
		ID:      model.ObjectIdentifier{Name: "t"},
		Columns: []catalog.ColumnMeta{{Name: "a"}, {Name: "b"}},
	})

	_, err := analyzeSQL("SELECT * FROM t x JOIN t y ON x.a = y.b", cat)
	require.NoError(t, err)
	require.Equal(t, 1, cat.Calls(), "the same relation was read more than once")
}

// TestCatalogFailureIsReportedAsAGap pins that a lookup the catalog could not answer
// is visible in the result: the wildcard fallback edge survives, and the gap keeps a
// catalog outage from reading as a complete analysis.
func TestCatalogFailureIsReportedAsAGap(t *testing.T) {
	t.Parallel()

	relations, err := analyzeSQL("SELECT * FROM t", testutil.NewFailingCatalogProvide(errors.New("connection reset")))

	var unsupported *lineage.UnsupportedStatementError
	require.ErrorAs(t, err, &unsupported)
	require.Contains(t, unsupported.Error(), "catalog lookup failed for t")
	require.NotEmpty(t, relations, "the wildcard fallback edge is still produced")
}

// TestCatalogExpandsAStar pins that a wildcard expands from the catalog's columns
// when the metadata is available, which is what gives the graph one edge per column
// instead of a single bulk edge.
func TestCatalogExpandsAStar(t *testing.T) {
	t.Parallel()

	cat := testutil.NewMemoryCatalogProvide()
	cat.AddTable(&catalog.TableMeta{
		ID:      model.ObjectIdentifier{Name: "users"},
		Columns: []catalog.ColumnMeta{{Name: "id"}, {Name: "name"}},
	})

	relations, err := analyzeSQL("SELECT * FROM users", cat)
	require.NoError(t, err)
	require.Len(t, relations, 2)
	require.Equal(t, "id", relations[0].Target.Name)
	require.Equal(t, "name", relations[1].Target.Name)
}

// TestACrossDatabaseRelationResolves pins that a view in one database may read a table
// of another. The metastore qualifies every relation of a stored definition with its
// database, so a view over the landing database is the ordinary shape of a Hive
// warehouse; refusing a qualifier that differed from the analyzed object's own database
// failed the whole analysis with an unresolved relation and left such a view with no
// lineage at all. The analysis context's database is the default for an unqualified name
// only, and the catalog is what applies it.
func TestACrossDatabaseRelationResolves(t *testing.T) {
	t.Parallel()

	cat := testutil.NewMemoryCatalogProvide()
	cat.AddTable(&catalog.TableMeta{
		ID:      model.ObjectIdentifier{Database: "e2e_ods", Name: "orders"},
		Columns: []catalog.ColumnMeta{{Name: "id"}, {Name: "amount"}},
	})

	ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{
		InstanceID: "ins1",
		Database:   "e2e_dwd",
	})
	relations, err := NewAnalyzer(ctx, "CREATE VIEW v AS SELECT o.id, o.amount FROM e2e_ods.orders o", cat).AnalyzeRelations()
	require.NoError(t, err)
	require.Len(t, relations, 2)
	require.Equal(t, model.ObjectIdentifier{Database: "e2e_ods", Name: "orders"}, relations[0].Source.Table)
	require.Equal(t, []string{"id", "amount"}, []string{relations[0].Target.Name, relations[1].Target.Name})
}
