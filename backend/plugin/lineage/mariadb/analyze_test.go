package mariadb

import (
	"testing"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/testutil"
)

// knownParserGaps lists shared-corpus cases whose expectation cannot hold for this
// dialect. The shared corpus is written against MySQL's grammar, and omni's MariaDB
// parser is verified against MariaDB 11.8: MariaDB has no TABLE query primary, no
// `VALUES ROW(...)` row constructor, no INSERT row alias and no `WITH` clause ahead
// of a DML statement, and `OVER` is grammatical only on a dedicated window function
// or an aggregate. Those statements hard-fail in production too, so the gap is
// recorded here rather than hidden. Remove an entry once the parser accepts the
// statement.
//
// The parser used to stop at two levels of parenthesized join tree — `FROM
// (((a JOIN b ON ...)))`, which is what mysqldump emits for views — where omni's
// MySQL parser accepts any depth. It accepts three now, matching MySQL.
var knownParserGaps = map[string]bool{
	// A row alias in INSERT ... VALUES ... ON DUPLICATE KEY UPDATE is MySQL
	// 8.0.19 syntax; MariaDB has no such form, so its parser rejects it.
	"an upsert assignment reads the proposed value through its row alias": true,
	// MariaDB has no TABLE statement, so neither `TABLE t` nor `INSERT ... TABLE t`
	// is valid for it.
	"TABLE statement":     true,
	"INSERT TABLE source": true,
	// MariaDB's row constructor takes no ROW() keyword, so the shared corpus's
	// spelling is a syntax error for this dialect.
	"a VALUES statement of literals records nothing":      true,
	"a VALUES statement reads a subquery row":             true,
	"a derived table of VALUES rows reads a subquery row": true,
	// A WITH clause starts only a query in MariaDB's grammar; a DML statement cannot
	// take one. MariaDB refuses the one ahead of INSERT too, so that statement fails in
	// production and the shared corpus's expectation holds. It runs the ones ahead of
	// UPDATE and DELETE, which the analyzer recovers out of the statement text: the
	// lineage they produce is asserted in testdata/analyze.
	"leading WITH before INSERT is a reported gap": true,
	"leading WITH before UPDATE is a reported gap": true,
	"leading WITH before DELETE is a reported gap": true,
}

// TestAnalyzeYAML runs the shared MySQL-family golden corpus through the MariaDB
// analyzer, minus statements the MariaDB parser cannot parse yet.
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
