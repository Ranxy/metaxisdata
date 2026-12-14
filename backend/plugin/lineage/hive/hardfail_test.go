package hive

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestHardFailOnUnparseableSQL pins the decided parse policy: a statement the pinned
// grammar cannot parse is an error with no partial result, never a silent empty
// lineage. The last two are shapes Hive itself runs but the grammar refuses — a
// derived table with a column list and MERGE — so they are hard failures here
// rather than gaps, and a grammar bump is what would move them.
func TestHardFailOnUnparseableSQL(t *testing.T) {
	t.Parallel()

	for _, sql := range []string{
		"SELECT FROM WHERE",
		"NOT SQL AT ALL",
		"SELECT * FROM",
		"SELECT t.a FROM (SELECT id, name FROM users) t (a, b)",
		"MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN UPDATE SET t.a = s.a",
	} {
		relations, err := analyzeSQL(sql, nil)
		require.Error(t, err, "expected a hard failure for %q", sql)
		require.Nil(t, relations, "expected no partial result for %q", sql)
	}
}

// TestRejectsMultiStatement pins the single-statement contract: the script splitter
// lives above the dialects, so a dialect handed two statements refuses rather than
// analyzing them in one scope.
func TestRejectsMultiStatement(t *testing.T) {
	t.Parallel()

	relations, err := analyzeSQL("SELECT a FROM t; SELECT b FROM t", nil)
	require.Error(t, err)
	require.Nil(t, relations)
}

// TestRejectsEmptyInput pins that a statement carrying no SQL is not analyzed into an
// empty result that reads like "this object has no lineage".
func TestRejectsEmptyInput(t *testing.T) {
	t.Parallel()

	for _, sql := range []string{"", "   ", "/* only a comment */"} {
		relations, err := analyzeSQL(sql, nil)
		require.Error(t, err, "expected a failure for %q", sql)
		require.Nil(t, relations)
	}
}
