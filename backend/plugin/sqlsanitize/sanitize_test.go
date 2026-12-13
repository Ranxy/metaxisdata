package sqlsanitize

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func TestIsLiteralClassifiesEveryDialectForm(t *testing.T) {
	t.Parallel()

	cases := []struct {
		dialect storepb.Engine
		raw     string
		want    bool
	}{
		// Strings quote the same way in every dialect.
		{storepb.Engine_MYSQL, `'a'`, true},
		{storepb.Engine_POSTGRES, `'a'`, true},
		{storepb.Engine_STARROCKS, `'a'`, true},
		{storepb.Engine_DORIS, `'a'`, true},
		// A double quote is a string in the MySQL family and an identifier in PostgreSQL,
		// T-SQL (whose connections default to QUOTED_IDENTIFIER ON) and ClickHouse.
		{storepb.Engine_MYSQL, `"a"`, true},
		{storepb.Engine_STARROCKS, `"a"`, true},
		{storepb.Engine_DORIS, `"a"`, true},
		{storepb.Engine_POSTGRES, `"a"`, false},
		{storepb.Engine_MSSQL, `"a"`, false},
		{storepb.Engine_CLICKHOUSE, `"a"`, false},
		// Numbers.
		{storepb.Engine_MYSQL, "1", true},
		{storepb.Engine_MYSQL, "1.5", true},
		{storepb.Engine_POSTGRES, "0x1f", true},
		{storepb.Engine_MSSQL, "0x1f", true},
		// T-SQL literals the T-SQL lexer hands back as one token.
		{storepb.Engine_MSSQL, `N'a'`, true},
		{storepb.Engine_MSSQL, "$12.50", true},
		// Prefixed literals are one token that starts with a letter.
		{storepb.Engine_MYSQL, "x'AB'", true},
		{storepb.Engine_MYSQL, "b'01'", true},
		{storepb.Engine_POSTGRES, `E'\n'`, true},
		{storepb.Engine_POSTGRES, `U&'\0041'`, true},
		// PostgreSQL's two uses of the dollar sign.
		{storepb.Engine_POSTGRES, "$$body$$", true},
		{storepb.Engine_POSTGRES, "$tag$body$tag$", true},
		{storepb.Engine_POSTGRES, "$1", false},
		{storepb.Engine_POSTGRES, "$12", false},
		// Quoted identifiers are never literals.
		{storepb.Engine_MYSQL, "`a`", false},
		{storepb.Engine_MYSQL, "col", false},
		{storepb.Engine_POSTGRES, "a", false},
		// A bracketed name holding a quote is still a name, and `#` names a temporary table.
		{storepb.Engine_MSSQL, "[a]", false},
		{storepb.Engine_MSSQL, "[it's]", false},
		{storepb.Engine_MSSQL, "#tmp", false},
		// The placeholder itself is left alone.
		{storepb.Engine_MYSQL, Placeholder, false},
		// Keywords and variables are not literals.
		{storepb.Engine_MYSQL, "NULL", false},
		{storepb.Engine_MYSQL, "TRUE", false},
		{storepb.Engine_MYSQL, "@v", false},
		{storepb.Engine_MYSQL, "@@version", false},
	}

	for _, c := range cases {
		require.Equal(t, c.want, isLiteral(c.dialect, c.raw), "%s %q", c.dialect, c.raw)
	}
}

func TestSanitizeReplacesLiteralsAndKeepsSpacing(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		dialect storepb.Engine
		sql     string
		want    string
	}{
		{
			// Spacing is preserved verbatim: the analyzer names an unaliased expression
			// column after its source text, and that name is stored in column_lineage.
			name:    "mysql keeps the original spacing",
			dialect: storepb.Engine_MYSQL,
			sql:     "SELECT CONCAT(name, ' x'), 1 FROM t",
			want:    "SELECT CONCAT(name, ?), ? FROM t",
		},
		{
			name:    "mysql values",
			dialect: storepb.Engine_MYSQL,
			sql:     "INSERT INTO t (a, b) VALUES (1, 'x'), (2, 'y')",
			want:    "INSERT INTO t (a, b) VALUES (?, ?), (?, ?)",
		},
		{
			name:    "postgres quoted identifier is not a literal",
			dialect: storepb.Engine_POSTGRES,
			sql:     `SELECT "Weird Col" FROM t WHERE a = 'x'`,
			want:    `SELECT "Weird Col" FROM t WHERE a = ?`,
		},
		{
			name:    "postgres dollar quoted body",
			dialect: storepb.Engine_POSTGRES,
			sql:     "SELECT $$a 'quoted' body$$ FROM t",
			want:    "SELECT ? FROM t",
		},
		{
			name:    "postgres numbered placeholder becomes the wire form",
			dialect: storepb.Engine_POSTGRES,
			sql:     "SELECT a FROM t WHERE b = $1 AND c = $2",
			want:    "SELECT a FROM t WHERE b = ? AND c = ?",
		},
		{
			name:    "starrocks limit",
			dialect: storepb.Engine_STARROCKS,
			sql:     "SELECT a FROM t LIMIT 10",
			want:    "SELECT a FROM t LIMIT ?",
		},
		{
			name:    "doris limit",
			dialect: storepb.Engine_DORIS,
			sql:     "SELECT a FROM t LIMIT 10",
			want:    "SELECT a FROM t LIMIT ?",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			got, err := Sanitize(c.dialect, c.sql)
			require.NoError(t, err)
			require.Equal(t, c.want, got.Text)
		})
	}
}

// TestSanitizeKeepsTheSpaceTheLexerSwallowed pins a PostgreSQL lexer quirk that a naive span
// rewrite gets wrong: it hands a string constant the whitespace that follows it, so
// `'new' AND` is one token spanning `'new' `. Replacing that whole span turned `= ? AND` into
// `= ?AND`, which is still valid SQL and therefore fails silently.
func TestSanitizeKeepsTheSpaceTheLexerSwallowed(t *testing.T) {
	t.Parallel()

	cases := []struct {
		dialect storepb.Engine
		sql     string
		want    string
	}{
		{
			storepb.Engine_POSTGRES,
			"SELECT id FROM t WHERE status = 'new' AND total > 10",
			"SELECT id FROM t WHERE status = ? AND total > ?",
		},
		{
			storepb.Engine_POSTGRES,
			"SELECT id FROM t WHERE a = 'x' AND b = 'y'",
			"SELECT id FROM t WHERE a = ? AND b = ?",
		},
		{
			// The newline cases matter most: a swallowed newline would join two lines.
			storepb.Engine_POSTGRES,
			"SELECT a\nFROM t\nWHERE b = 'c'",
			"SELECT a\nFROM t\nWHERE b = ?",
		},
	}
	for _, c := range cases {
		got, err := Sanitize(c.dialect, c.sql)
		require.NoError(t, err)
		require.Equal(t, c.want, got.Text)
	}
}

func TestSanitizeRemovesComments(t *testing.T) {
	t.Parallel()

	cases := []struct {
		dialect storepb.Engine
		sql     string
		want    string
	}{
		{storepb.Engine_MYSQL, "SELECT a -- trailing\nFROM t", "SELECT a \nFROM t"},
		{storepb.Engine_MYSQL, "SELECT a # hash\nFROM t", "SELECT a \nFROM t"},
		// A block comment becomes one space so that a and b do not fuse.
		{storepb.Engine_MYSQL, "SELECT a/* c */FROM t", "SELECT a FROM t"},
		{storepb.Engine_POSTGRES, "SELECT a /* c */ FROM t WHERE b = 1", "SELECT a   FROM t WHERE b = ?"},
		// PostgreSQL nests a block comment: stopping at the first `*/` would leave the outer
		// close behind. The MySQL family does not nest one, so the same input keeps it.
		{storepb.Engine_POSTGRES, "SELECT 1 /* a /* b */ */ AS c", "SELECT ?   AS c"},
		{storepb.Engine_MYSQL, "SELECT 1 /* a /* b */ */ AS c", "SELECT ? */ AS c"},
		// `#` is not a comment in PostgreSQL, so it stays in the text as an operator.
		{storepb.Engine_POSTGRES, "SELECT a#b FROM t", "SELECT a#b FROM t"},
		// A comment inside a gap is dropped; the comment's own text never reaches the store.
		{storepb.Engine_MYSQL, "SELECT /* user=alice@example.com */ a FROM t", "SELECT   a FROM t"},
	}

	for _, c := range cases {
		got, err := Sanitize(c.dialect, c.sql)
		require.NoError(t, err, c.sql)
		require.Equal(t, c.want, got.Text, c.sql)
	}
}

// TestSanitizeRejectsInvalidUTF8 pins that a statement is only stored if it can be stored: the
// two dialect families copy an identifier verbatim, so an invalid byte inside one would reach
// the write and fail there, as a store error the application would be told to retry forever.
func TestSanitizeRejectsInvalidUTF8(t *testing.T) {
	t.Parallel()

	statements := []string{
		"SELECT `a\xffb` FROM t",
		"SELECT '\xc3' AS s",
		"SELECT a FROM t WHERE b = '\xff\xfe'",
	}
	for _, engine := range []storepb.Engine{storepb.Engine_MYSQL, storepb.Engine_POSTGRES, storepb.Engine_STARROCKS, storepb.Engine_DORIS, storepb.Engine_CLICKHOUSE} {
		for _, sql := range statements {
			_, err := Sanitize(engine, sql)
			require.ErrorIsf(t, err, ErrUnlexable, "%s %q", engine, sql)
		}
	}
}

func TestSanitizeDoesNotTouchPlaceholdersInsideQuotedIdentifiers(t *testing.T) {
	t.Parallel()

	// A quoted identifier may contain a `?`. The sanitizer walks tokens, so it must
	// survive; so must a string literal that contains comment markers.
	got, err := Sanitize(storepb.Engine_MYSQL, "SELECT `wei?rd`, 'a -- b' FROM t")
	require.NoError(t, err)
	require.Equal(t, "SELECT `wei?rd`, ? FROM t", got.Text)

	// The substituted form must keep the identifier's `?` and turn the placeholder into
	// the neutral literal.
	require.Equal(t, "SELECT `wei?rd`, '?' FROM t", Analyzable(storepb.Engine_MYSQL, got.Text))
}

func TestSanitizeIsIdempotent(t *testing.T) {
	t.Parallel()

	sqls := []string{
		"SELECT CONCAT(name, ' x'), 1 FROM t -- note",
		"INSERT INTO t (a, b) VALUES (1, 'x'), (2, 'y')",
		`SELECT "Weird Col", 'x' FROM t`,
		"UPDATE t SET a = 1 WHERE b = 'q'",
	}
	for _, engine := range []storepb.Engine{storepb.Engine_MYSQL, storepb.Engine_POSTGRES, storepb.Engine_STARROCKS, storepb.Engine_DORIS, storepb.Engine_CLICKHOUSE} {
		for _, sql := range sqls {
			once, err := Sanitize(engine, sql)
			if err != nil {
				continue // not every sample is valid in every dialect
			}
			twice, err := Sanitize(engine, once.Text)
			require.NoError(t, err, "%s %s", engine, sql)
			require.Equal(t, once, twice, "%s %s", engine, sql)
		}
	}
}

func TestAnalyzableSubstitutesOnePlaceholderPerToken(t *testing.T) {
	t.Parallel()

	for _, engine := range []storepb.Engine{storepb.Engine_MYSQL, storepb.Engine_POSTGRES, storepb.Engine_STARROCKS, storepb.Engine_DORIS, storepb.Engine_CLICKHOUSE} {
		got := Analyzable(engine, "INSERT INTO t (a, b) VALUES (?, ?)")
		require.Equal(t, "INSERT INTO t (a, b) VALUES ('?', '?')", got, engine)
	}
	// A statement with no placeholder is returned unchanged.
	require.Equal(t, "SELECT a FROM t", Analyzable(storepb.Engine_MYSQL, "SELECT a FROM t"))
}

func TestSanitizeRejectsUnlexableInput(t *testing.T) {
	t.Parallel()

	_, err := Sanitize(storepb.Engine_MYSQL, "   ")
	require.ErrorIs(t, err, ErrUnlexable)
}

func TestFingerprintIgnoresWhitespace(t *testing.T) {
	t.Parallel()

	tight, err := Sanitize(storepb.Engine_MYSQL, "SELECT a FROM t WHERE b = 1")
	require.NoError(t, err)
	loose, err := Sanitize(storepb.Engine_MYSQL, "SELECT  a\n  FROM t\n WHERE b  = 1")
	require.NoError(t, err)

	require.NotEqual(t, tight.Text, loose.Text, "the stored text keeps the spacing it was given")
	require.Equal(t, tight.Fingerprint, loose.Fingerprint, "but the fingerprint does not")
	require.Equal(t, tight.Canonical, loose.Canonical)
}

// TestSanitizeFingerprintIgnoresAClickHouseFormatBlock pins the two things a report of one
// statement with other rows must not change: the stored text keeps no value, and the
// fingerprint is the same. Before the data block was replaced as a whole, the ClickHouse
// lexer read a JSON string value as a quoted identifier, so `alice` was copied into the
// stored text and every value produced a fingerprint of its own.
func TestSanitizeFingerprintIgnoresAClickHouseFormatBlock(t *testing.T) {
	t.Parallel()

	shapes := []struct {
		name   string
		first  string
		second string
		values []string
	}{
		{
			name:   "a json object after the format name",
			first:  `INSERT INTO t FORMAT JSONEachRow {"name":"alice","age":30}`,
			second: `INSERT INTO t FORMAT JSONEachRow {"name":"bob","age":31}`,
			values: []string{"alice", "30", "bob", "31"},
		},
		{
			// ClickHouse writes an INSERT behind a WITH prefix as well. While the block rule
			// required an INSERT first, this shape reached the token rules and stored the
			// payload.
			name:   "a block behind a with prefix",
			first:  `WITH 1 AS x INSERT INTO t FORMAT JSONEachRow {"name":"alice"}`,
			second: `WITH 1 AS x INSERT INTO t FORMAT JSONEachRow {"name":"bob"}`,
			values: []string{"alice", "bob"},
		},
		{
			// The lexer stops on the apostrophe and the block is still replaced: without the
			// recovery, a payload like this one could not be reported at all.
			name:   "a block the lexer stops inside",
			first:  "INSERT INTO t FORMAT CSV\nO'Brien,1",
			second: "INSERT INTO t FORMAT CSV\nSmith,2",
			values: []string{"O'Brien", "Smith"},
		},
	}

	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			t.Parallel()

			first, err := Sanitize(storepb.Engine_CLICKHOUSE, shape.first)
			require.NoError(t, err)
			second, err := Sanitize(storepb.Engine_CLICKHOUSE, shape.second)
			require.NoError(t, err)

			for _, value := range shape.values {
				require.NotContains(t, first.Text, value)
			}
			require.Equal(t, first.Text, second.Text)
			require.Equal(t, first.Fingerprint, second.Fingerprint)
		})
	}
}

// TestAnalyzableGivesATypeLengthAnInteger pins a position that is part of a type rather
// than a value. `nvarchar(50)` and `decimal(18,2)` take an integer, and a string there is
// a syntax error on every dialect, so a type's parentheses were a position where
// sanitizing made an analyzable statement unanalyzable — the one outcome the sanitizer
// may not produce. SQL Server's rowset-function schema (`OPENJSON … WITH (…)`) is where
// the application-SQL gate reached one.
func TestAnalyzableGivesATypeLengthAnInteger(t *testing.T) {
	t.Parallel()

	require.Equal(t,
		"SELECT j.a FROM t CROSS APPLY OPENJSON(t.j) WITH (a int '?', b nvarchar(0) '?') AS j",
		Analyzable(storepb.Engine_MSSQL,
			"SELECT j.a FROM t CROSS APPLY OPENJSON(t.j) WITH (a int ?, b nvarchar(?) ?) AS j"))
	require.Equal(t,
		"SELECT CAST(a AS decimal(0,0)) FROM t WHERE a = '?'",
		Analyzable(storepb.Engine_MYSQL, "SELECT CAST(a AS decimal(?,?)) FROM t WHERE a = ?"))
	// The parentheses of anything else still take a string: a function's argument and an
	// IN list are values, not lengths.
	require.Equal(t,
		"SELECT COALESCE(a, '?') FROM t WHERE a IN ('?')",
		Analyzable(storepb.Engine_POSTGRES, "SELECT COALESCE(a, ?) FROM t WHERE a IN (?)"))
}
