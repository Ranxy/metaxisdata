package hive

import (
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
