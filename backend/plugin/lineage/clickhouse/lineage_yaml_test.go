package clickhouse

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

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

// TestAnalyzeYAML runs every corpus case through the analyzer and compares the edges
// exactly. The corpus is also the input the sanitize-idempotency test walks, so a
// statement added here is checked for both answers at once.
func TestAnalyzeYAML(t *testing.T) {
	testutil.RunLineageTestSuitesFromYAMLDir(t, testdataPath("analyze"), analyzeSQL)
}

// TestCorpusIsFullyAnnotated keeps every corpus case asserting the fields a consumer
// reads, so a new case cannot widen the contract by omission.
func TestCorpusIsFullyAnnotated(t *testing.T) {
	testutil.RequireFullEdgeAnnotations(t, testdataPath("analyze"))
}
