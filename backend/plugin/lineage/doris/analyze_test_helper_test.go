package doris

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/catalog"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/testutil"
)

// analyzeSQL adapts the analyzer to the shared lineage test harness.
func analyzeSQL(sql string, cat catalog.Provide) ([]model.ColumnRelation, error) {
	return NewAnalyzer(context.TODO(), sql, cat).AnalyzeRelations()
}

// testdataPath resolves a path under this package's testdata directory.
func testdataPath(elem ...string) string {
	_, filename, _, _ := runtime.Caller(0)
	parts := append([]string{filepath.Dir(filename), "testdata"}, elem...)
	return filepath.Join(parts...)
}

// requireParseFailure asserts the analyzer rejects a statement whole, saying where:
// the pinned grammar cannot read the shape, so there is no partial result either.
func requireParseFailure(t *testing.T, sql string, want string) {
	t.Helper()

	relations, err := analyzeSQL(sql, nil)
	require.ErrorContains(t, err, want, "sql=%q", sql)
	require.Nil(t, relations, "expected no partial result for %q", sql)
}

// RunLineageYAMLTestSuites executes all YAML-backed lineage suites for Doris.
func RunLineageYAMLTestSuites(t *testing.T) {
	testutil.RunLineageTestSuitesFromYAMLDir(t, testdataPath("analyze"), analyzeSQL)
}
