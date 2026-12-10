package tidb

import (
	"testing"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/testutil"
)

// knownParserGaps lists shared-corpus cases whose expectation cannot hold for this
// dialect. The shared corpus is written against MySQL's grammar; omni's TiDB parser
// is verified against TiDB v8.5.5, which has no ALTER VIEW, no JSON_TABLE, no
// INSERT row alias and no column alias list on a derived table, and which takes a
// `WITH` clause on INSERT, UPDATE and DELETE where MySQL's parser drops it. Those
// statements either hard-fail in production too or are analyzed rather than
// reported as a gap, so the case is recorded here rather than hidden.
//
// An entry can also stand for a case this dialect *fails to report an error* its
// siblings report: the pinned TiDB lexer accepts an unterminated executable comment
// silently, so the corpus's "is a parse failure" cannot hold here even though
// nothing is a gap in the map's parse sense. TestKnownParserGapsAreStillGaps checks
// the direction each entry promises, so a skipped case that starts parsing (or one
// that stops failing) fails the build instead of rotting. Remove an entry once the
// parser reads the statement the way the corpus expects.
var knownParserGaps = map[string]bool{
	// A derived table's alias takes no column list in TiDB's grammar, and the
	// shared corpus spells the VALUES table constructor with one.
	"derived table with a column alias list":                       true,
	"derived table column alias list referenced through the alias": true,
	"a derived table of VALUES rows reads a subquery row":          true,
	// TiDB v8.5.5 has no INSERT row alias.
	"an upsert assignment reads the proposed value through its row alias": true,
	// TiDB has no ALTER VIEW.
	"ALTER VIEW with an explicit column list":       true,
	"ALTER VIEW keeps the query's own column names": true,
	// TiDB v8.5.5 has no JSON_TABLE.
	"a JSON_TABLE column is extracted from its document expression": true,
	"a wildcard over JSON_TABLE expands its declared columns":       true,
	"JSON_TABLE declares one column per COLUMNS entry":              true,
	// TiDB has no SOUNDS LIKE operator, so the shared case for its operator name
	// cannot hold here.
	"SOUNDS LIKE keeps its operator name": true,
	// The WITH clause is modelled on these statements, so the analyzer resolves it
	// instead of recording the gap the other dialects record; the lineage it
	// recovers is asserted in testdata/analyze.
	"leading WITH before INSERT is a reported gap": true,
	"leading WITH before UPDATE is a reported gap": true,
	"leading WITH before DELETE is a reported gap": true,
	// This one is not a parse failure: the pinned TiDB lexer silently reads an
	// unterminated executable comment to the first `*/` and returns no error at all,
	// where MySQL's and MariaDB's report `unterminated comment`. The analyzer can
	// then analyze a truncated prefix, which is the silent partial result its
	// contract forbids; TestPinnedExecutableCommentDivergence pins the behaviour and
	// .agents/docs/omni-upstream-defects.md records it.
	"an unterminated executable comment is a parse failure, not a panic": true,
}

// TestAnalyzeYAML runs the shared MySQL-family golden corpus through this
// dialect's analyzer, minus statements its parser does not read the way the corpus
// expects.
func TestAnalyzeYAML(t *testing.T) {
	testutil.RunLineageTestSuitesFromYAMLDirSkipping(t, sharedCorpusDir(), analyzeSQL, knownParserGaps)
	testutil.RunLineageTestSuitesFromYAMLDir(t, dialectCorpusDir(), analyzeSQL)
}

// TestCorpusIsFullyAnnotated keeps every corpus case asserting the fields a
// consumer reads, so a new case cannot widen the contract by omission.
func TestCorpusIsFullyAnnotated(t *testing.T) {
	testutil.RequireFullEdgeAnnotations(t, sharedCorpusDir())
	testutil.RequireFullEdgeAnnotations(t, dialectCorpusDir())
}
