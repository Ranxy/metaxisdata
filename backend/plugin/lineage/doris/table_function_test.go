package doris

import (
	"testing"

	"github.com/stretchr/testify/require"

	nodes "github.com/bytebase/omni/doris/ast"
	dorisparser "github.com/bytebase/omni/doris/parser"
)

// tableFunctionRef parses a FROM table function through a statement, because that
// is how the analyzer sees it.
func tableFunctionRef(t *testing.T, call string) *nodes.TableRef {
	t.Helper()

	file, err := dorisparser.Parse("SELECT * FROM " + call + " u")
	require.NoError(t, err, call)
	stmt, ok := file.Stmts[0].(*nodes.SelectStmt)
	require.True(t, ok, call)
	ref, ok := stmt.From[0].(*nodes.TableRef)
	require.True(t, ok, call)
	require.NotNil(t, ref.Func, call)
	return ref
}

// TestTableFunctionColumn pins the name a FROM table function exposes. Doris gives
// such a function no column list, and its argument is a single named property —
// `numbers("number" = "2")` — where the engine names the exposed column after the
// property's key: `SELECT u.number …` works on 4.1.4 while `u.numbers` is `Unknown
// column 'numbers' in 'u'`.
//
// Everything else keeps the function's own name as a placeholder, because the schema
// of a table function this analysis cannot read is exactly unknown.
func TestTableFunctionColumn(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		call string
		want string
	}{
		{call: `numbers("number" = "2")`, want: "number"},
		{call: `numbers("number" = 2)`, want: "number"},
		{call: `f()`, want: "f"},
		{call: `f("a" = "1", "b" = "2")`, want: "f"},
	} {
		ref := tableFunctionRef(t, tc.call)
		require.Equal(t, tc.want, tableFunctionColumn(ref.FuncProperties, funcCallName(ref.Func)), "call=%s", tc.call)
	}

	// The pinned grammar models a FROM table function's arguments as property items
	// only, so a positional argument, a bare identifier and a column-argument call are
	// parse failures rather than a differently named column.
	for _, call := range []string{`numbers(1)`, `numbers("number")`, `explode(t.arr)`} {
		_, err := dorisparser.Parse("SELECT * FROM " + call + " u")
		require.ErrorContains(t, err, "syntax error", call)
	}
}

// TestTableFunctionNamedArgumentNamesItsColumn pins that a column-valued named
// argument is a parse failure on the pinned grammar, which takes property items —
// literals — rather than expressions. The LATERAL VIEW form is the generator that
// reads a column on a statement Doris accepts.
func TestTableFunctionNamedArgumentNamesItsColumn(t *testing.T) {
	t.Parallel()

	for _, sql := range []string{
		`SELECT * FROM tv2, explode_numbers("number" = tv2.id) u`,
		`SELECT u.number FROM tv2, explode_numbers("number" = tv2.id) u`,
	} {
		requireParseFailure(t, sql, "syntax error at or near .")
	}
}
