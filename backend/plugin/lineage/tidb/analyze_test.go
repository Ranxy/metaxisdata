package tidb

import (
	"testing"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/testutil"
)

// gapKind says what this dialect does with a shared-corpus case whose expectation it
// cannot meet, which is what keeps the skip list from hiding a change either way.
type gapKind int

const (
	// gapRefused is a statement TiDB's own server refuses too, so the hard failure is
	// the right answer and the case must keep failing.
	gapRefused gapKind = iota
	// gapModelled is a statement TiDB runs that the analyzer models, so the corpus's
	// reported-gap expectation cannot hold. This dialect's own corpus asserts the
	// lineage.
	gapModelled
)

// knownParserGaps lists shared-corpus cases whose expectation cannot hold for this
// dialect. The shared corpus is written against MySQL's grammar; omni's TiDB parser
// is verified against TiDB v8.5.5, which has no ALTER VIEW, no JSON_TABLE, no
// INSERT row alias and no column alias list on a derived table, and which takes a
// `WITH` clause on INSERT, UPDATE and DELETE where MySQL's parser drops it. Those
// statements either hard-fail in production too or are analyzed rather than reported
// as a gap, so the case is recorded here rather than hidden.
//
// An entry can also stand for a case this dialect *fails to report an error* its
// siblings report: the pinned TiDB lexer accepts an unterminated executable comment
// silently, so the corpus's "is a parse failure" cannot hold here even though
// nothing is a gap in the map's parse sense. TestKnownParserGapsAreStillGaps checks
// the direction each entry promises, so a skipped case that starts parsing (or one
// that stops failing) fails the build instead of rotting. Remove an entry once the
// parser reads the statement the way the corpus expects.
var knownParserGaps = map[string]gapKind{
	// A derived table's alias takes no column list in TiDB's grammar, and the
	// shared corpus spells the VALUES table constructor with one.
	"derived table with a column alias list":                       gapRefused,
	"derived table column alias list referenced through the alias": gapRefused,
	"a derived table of VALUES rows reads a subquery row":          gapRefused,
	// TiDB v8.5.5 has no INSERT row alias.
	"an upsert assignment reads the proposed value through its row alias": gapRefused,
	// TiDB has no ALTER VIEW.
	"ALTER VIEW with an explicit column list":       gapRefused,
	"ALTER VIEW keeps the query's own column names": gapRefused,
	// TiDB v8.5.5 has no JSON_TABLE.
	"a JSON_TABLE column is extracted from its document expression": gapRefused,
	"a wildcard over JSON_TABLE expands its declared columns":       gapRefused,
	"JSON_TABLE declares one column per COLUMNS entry":              gapRefused,
	// TiDB has no SOUNDS LIKE operator, so the shared case for its operator name
	// cannot hold here.
	"SOUNDS LIKE keeps its operator name": gapRefused,
	// TiDB's grammar reads CREATE PROCEDURE and refuses CREATE FUNCTION, CREATE
	// TRIGGER and CREATE EVENT at the object keyword, so the procedure is the one
	// routine body this dialect can be asked about: the other three hard-fail before
	// any statement switch runs, and the refusal is the right answer.
	"a CREATE FUNCTION body is a reported gap": gapRefused,
	"a CREATE TRIGGER body is a reported gap":  gapRefused,
	"a CREATE EVENT body is a reported gap":    gapRefused,
	// A leading WITH clause before INSERT is not MySQL syntax, so the shared corpus
	// expects the reported gap. TiDB runs the shape and keeps the clause on the
	// statement, so the analyzer models it instead; testdata/analyze asserts the
	// lineage it produces. The UPDATE and DELETE shapes whose clause this dialect also
	// keeps need no entry here: the shared corpus asserts the recovered lineage, which
	// is the lineage this dialect produces from its AST.
	"leading WITH before INSERT is a reported gap": gapModelled,
	// This one is not a parse failure: the pinned TiDB lexer silently reads an
	// unterminated executable comment to the first `*/` and returns no error at all,
	// where MySQL's and MariaDB's report `unterminated comment`. The analyzer can
	// then analyze a truncated prefix, which is the silent partial result its
	// contract forbids; TestPinnedExecutableCommentDivergence pins the behaviour and
	// .agents/docs/omni-upstream-defects.md records it.
	"an unterminated executable comment is a parse failure, not a panic": gapModelled,
}

// TestAnalyzeYAML runs the shared MySQL-family golden corpus through this
// dialect's analyzer, minus statements its parser does not read the way the corpus
// expects.
func TestAnalyzeYAML(t *testing.T) {
	skip := make(map[string]bool, len(knownParserGaps))
	for name := range knownParserGaps {
		skip[name] = true
	}
	testutil.RunLineageTestSuitesFromYAMLDirSkipping(t, sharedCorpusDir(), analyzeSQL, skip)
	testutil.RunLineageTestSuitesFromYAMLDir(t, dialectCorpusDir(), analyzeSQL)
}

// TestCorpusIsFullyAnnotated keeps every corpus case asserting the fields a
// consumer reads, so a new case cannot widen the contract by omission.
func TestCorpusIsFullyAnnotated(t *testing.T) {
	testutil.RequireFullEdgeAnnotations(t, sharedCorpusDir())
	testutil.RequireFullEdgeAnnotations(t, dialectCorpusDir())
}
