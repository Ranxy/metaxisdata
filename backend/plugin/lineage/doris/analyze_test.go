package doris

import (
	"testing"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/testutil"
)

func TestAnalyzeYAML(t *testing.T) {
	RunLineageYAMLTestSuites(t)
}

// TestCorpusIsFullyAnnotated keeps every corpus case asserting the fields a
// consumer reads, so a new case cannot widen the contract by omission.
func TestCorpusIsFullyAnnotated(t *testing.T) {
	testutil.RequireFullEdgeAnnotations(t, testdataPath("analyze"))
}

// TestAWithBeforeDMLKeepsItsLineage pins a WITH clause standing before INSERT, UPDATE or
// DELETE. On 4.1.4 the engine runs all three — the UPDATE updates the row, the INSERT
// inserts, the DELETE deletes, each read back — and the pinned grammar parses the clause
// onto the statement, so it is analyzed from its own AST with no recovery involved. A
// clause a statement reads is modelled where the traversal reads it (an INSERT's query, an
// UPDATE's assignment), and a clause read only by an UPDATE's WHERE contributes nothing
// because that clause is not modelled for any UPDATE — not because the clause was dropped.
func TestAWithBeforeDMLKeepsItsLineage(t *testing.T) {
	t.Parallel()

	requireEdgesWithCatalog(t, "WITH c AS (SELECT k FROM ev2) INSERT INTO t2 (k) SELECT k FROM c",
		variantCatalog(), []string{"ev2.k -> t2.k"})
	requireEdgesWithCatalog(t, "WITH c AS (SELECT 1 AS x) UPDATE t2 SET name = 'a'",
		variantCatalog(), []string{"t2.* -> t2.name"})
	requireEdgesWithCatalog(t, "WITH c AS (SELECT 1 AS x) DELETE FROM t2 WHERE k = 1",
		variantCatalog(), []string{"t2.k -> t2.__deletion__"})
	requireEdgesWithCatalog(t, "WITH c AS (SELECT k FROM ev2) INSERT INTO t2 PARTITION (p1) (k) SELECT k FROM c",
		variantCatalog(), []string{"ev2.k -> t2.k"})

	// The clause arrives in front of the query it belongs to, and the mixed-spelling path
	// inside that query is read from the same AST.
	requireEdgesWithCatalog(t, "WITH c AS (SELECT v FROM ev) INSERT INTO t2 (k) SELECT v['a'].b FROM c",
		variantCatalog(), []string{"ev.v -> t2.k"})

	// A clause an UPDATE reads is modelled through the assignment; one it reads only in its
	// WHERE is not, which is the traversal's gap and not a dropped clause.
	requireEdgesWithCatalog(t, "WITH c AS (SELECT max(k) AS m FROM ev2) UPDATE t2 SET name = 'a' WHERE k = (SELECT m FROM c)",
		variantCatalog(), []string{"t2.* -> t2.name"})
	requireEdgesWithCatalog(t, "WITH `type` AS (SELECT k FROM ev2) UPDATE u2 SET b = (SELECT k FROM type) WHERE k = 1",
		variantCatalog(), []string{"ev2.k -> u2.b"})
}
