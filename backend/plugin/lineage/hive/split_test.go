package hive

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/catalog"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/testutil"
)

// TestSplitStatements pins what a single-statement analyzer is handed, and that a
// semicolon inside a string, a quoted identifier or a comment does not divide
// statements.
//
// The terminator is part of the contract. The pinned grammar's splitter keeps it
// inside the segment text, and a trailing semicolon is a parse error for the
// analyzer, so a segment that still carries one is a segment that analyzes into
// nothing.
func TestSplitStatements(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name string
		sql  string
		want int
	}{
		{"one statement", "SELECT 1", 1},
		{"two statements", "SELECT 1; SELECT 2", 2},
		{"a trailing semicolon", "SELECT 1;", 1},
		{"a blank segment", "SELECT 1;;; SELECT 2", 2},
		{"a semicolon in a string", "SELECT 'a;b' FROM t", 1},
		{"a semicolon in a quoted identifier", "SELECT `a;b` FROM t", 1},
		{"a semicolon in a comment", "SELECT 1 -- a;b\n; SELECT 2", 2},
		{"a comment-only segment", "SELECT 1; /* nothing */", 1},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			statements := SplitStatements(testCase.sql)
			require.Len(t, statements, testCase.want)
			for _, statement := range statements {
				require.False(t, strings.HasSuffix(statement, ";"),
					"segment %q still carries the terminator the analyzer refuses", statement)
			}
		})
	}
}

// TestAnalyzeAcceptsATerminatedScript is the case that names the bug: the raw-SQL
// entry points hand over what a user typed, which ends in a semicolon, and the
// script must analyze into the same edges as the unterminated one.
func TestAnalyzeAcceptsATerminatedScript(t *testing.T) {
	t.Parallel()

	provide := testutil.NewMemoryCatalogProvide()
	provide.AddTable(&catalog.TableMeta{
		ID:      model.ObjectIdentifier{Database: "db", Name: "t"},
		Columns: []catalog.ColumnMeta{{Name: "a"}, {Name: "b"}},
	})

	for _, script := range []string{"SELECT a FROM db.t", "SELECT a FROM db.t;"} {
		t.Run(script, func(t *testing.T) {
			t.Parallel()
			var analyzed []model.ColumnRelation
			for _, statement := range SplitStatements(script) {
				relations, err := analyzeSQL(statement, provide)
				require.NoErrorf(t, err, "the splitter handed over %q", statement)
				analyzed = append(analyzed, relations...)
			}
			require.Len(t, analyzed, 1)
			require.Equal(t, "db", analyzed[0].Source.Table.Database)
			require.Equal(t, "t", analyzed[0].Source.Table.Name)
			require.Equal(t, "a", analyzed[0].Source.Name)
		})
	}
}
