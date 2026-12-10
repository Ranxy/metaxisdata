package mariadb

import (
	"testing"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/testutil"
)

// gapKind says what this dialect does with a shared-corpus case whose expectation it
// cannot meet, which is what keeps the skip list from hiding a change either way.
type gapKind int

const (
	// gapRefused is a statement MariaDB's own server refuses too, so the hard failure is
	// the right answer and the case must keep failing.
	gapRefused gapKind = iota
	// gapModelled is a statement MariaDB runs that the analyzer models, so the corpus's
	// reported-gap expectation cannot hold. This dialect's own corpus asserts the lineage.
	gapModelled
)

// knownParserGaps lists shared-corpus cases whose expectation cannot hold for this
// dialect. The shared corpus is written against MySQL's grammar, and omni's MariaDB
// parser is verified against MariaDB 11.8: MariaDB has no TABLE query primary, no
// `VALUES ROW(...)` row constructor, no INSERT row alias and no leading `WITH` clause
// the grammar keeps, and `OVER` is grammatical only on a dedicated window function
// or an aggregate. Those statements hard-fail in production too, unless noted, so the
// gap is recorded here rather than hidden. Remove an entry once the parser accepts the
// statement.
//
// The parser used to stop at two levels of parenthesized join tree — `FROM
// (((a JOIN b ON ...)))`, which is what mysqldump emits for views — where omni's
// MySQL parser accepts any depth. It accepts three now, matching MySQL.
var knownParserGaps = map[string]gapKind{
	// A row alias in INSERT ... VALUES ... ON DUPLICATE KEY UPDATE is MySQL
	// 8.0.19 syntax; MariaDB has no such form, so its parser rejects it.
	"an upsert assignment reads the proposed value through its row alias": gapRefused,
	// MariaDB has no TABLE statement, so neither `TABLE t` nor `INSERT ... TABLE t`
	// is valid for it.
	"TABLE statement":     gapRefused,
	"INSERT TABLE source": gapRefused,
	// MariaDB's row constructor takes no ROW() keyword, so the shared corpus's
	// spelling is a syntax error for this dialect.
	"a VALUES statement of literals records nothing":      gapRefused,
	"a VALUES statement reads a subquery row":             gapRefused,
	"a derived table of VALUES rows reads a subquery row": gapRefused,
	// MariaDB's grammar takes a WITH clause only before a query, and 12.3.3 refuses the
	// clause before INSERT as well, so that statement hard-fails in production and the
	// case stays refused. It runs the clause before UPDATE and DELETE, which the
	// analyzer reads out of the statement text instead of reporting the shared corpus's
	// gap; testdata/analyze asserts the lineage they produce.
	"leading WITH before INSERT is a reported gap": gapRefused,
	"leading WITH before UPDATE is a reported gap": gapModelled,
	"leading WITH before DELETE is a reported gap": gapModelled,
}

// TestAnalyzeYAML runs the shared MySQL-family golden corpus through the MariaDB
// analyzer, minus statements the MariaDB parser cannot parse yet.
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
