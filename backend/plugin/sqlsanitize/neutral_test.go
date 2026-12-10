package sqlsanitize_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/sqlsanitize"
)

// TestEveryPlaceholderPositionGetsWhatItsGrammarTakes pins the substitute Analyzable puts
// in each literal position the corpus does not reach, and records what that position refuses.
//
// A string literal is what those positions take, except an integer operand: the MySQL
// family, Doris and StarRocks take only an integer after LIMIT or OFFSET — MySQL answers
// `LIMIT '5'` with a 1064 — so a placeholder there becomes 0. The string stays everywhere
// else because MySQL's LOAD DATA and JSON_TABLE PATH, PostgreSQL's COPY source and INTERVAL
// want one; NULL, 0 and PostgreSQL's own $n are refused in most of them, and $n fails in
// COPY and INTERVAL too, which is what retired the per-dialect derivation the design first
// proposed.
//
// Two positions of the original table are gone: StarRocks has no COPY statement at all on
// the pinned parser, whose own TestCopyIntoRejected records the engine answering `COPY INTO
// t FROM @stage` with a syntax error at COPY, and Doris's COPY takes a stage (`FROM @s3`),
// never a literal. Neither is a position a substitute could fill.
func TestEveryPlaceholderPositionGetsWhatItsGrammarTakes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		engine     storepb.Engine
		sql        string // `?` marks where one placeholder sits
		substitute string // what Analyzable must put there
		nullParses bool
		zeroParses bool
		// dollarParses records whether PostgreSQL's own $n fits. It is only meaningful
		// for PostgreSQL cases.
		dollarParses bool
	}{
		{
			name: "mysql load data", engine: storepb.Engine_MYSQL,
			sql:        "LOAD DATA INFILE ? INTO TABLE employees FIELDS TERMINATED BY ? (id, name)",
			substitute: "'?'",
			nullParses: false, zeroParses: false,
		},
		{
			name: "mysql json_table path", engine: storepb.Engine_MYSQL,
			sql:        "SELECT * FROM t, JSON_TABLE(t.doc, ? COLUMNS (x INT PATH ?)) AS jt",
			substitute: "'?'",
			nullParses: false, zeroParses: false,
		},
		{
			name: "mysql insert", engine: storepb.Engine_MYSQL,
			sql:        "INSERT INTO t (a, b) VALUES (?, ?)",
			substitute: "'?'",
			nullParses: true, zeroParses: true,
		},
		{
			// `limit_option` is an identifier, a parameter marker or an integer, so a
			// string does not fit here even though it fits every other position.
			name: "mysql limit", engine: storepb.Engine_MYSQL,
			sql:        "SELECT a FROM t LIMIT ?",
			substitute: "0",
			nullParses: false, zeroParses: true,
		},
		{
			name: "postgres copy", engine: storepb.Engine_POSTGRES,
			sql:        "COPY employees (id, name) FROM ?",
			substitute: "'?'",
			nullParses: false, zeroParses: false, dollarParses: false,
		},
		{
			name: "postgres interval", engine: storepb.Engine_POSTGRES,
			sql:        "DELETE FROM users WHERE status = ? AND last_login < NOW() - INTERVAL ?",
			substitute: "'?'",
			nullParses: false, zeroParses: false, dollarParses: false,
		},
		{
			name: "postgres limit", engine: storepb.Engine_POSTGRES,
			sql:        "SELECT a FROM t LIMIT ?",
			substitute: "0",
			nullParses: true, zeroParses: true, dollarParses: true,
		},
		{
			name: "starrocks insert", engine: storepb.Engine_STARROCKS,
			sql:        "INSERT INTO t (a, b) VALUES (?, ?)",
			substitute: "'?'",
			nullParses: true, zeroParses: true,
		},
		{
			name: "doris insert", engine: storepb.Engine_DORIS,
			sql:        "INSERT INTO t (a, b) VALUES (?, ?)",
			substitute: "'?'",
			nullParses: true, zeroParses: true,
		},
		{
			name: "doris limit", engine: storepb.Engine_DORIS,
			sql:        "SELECT a FROM t LIMIT ?",
			substitute: "0",
			nullParses: false, zeroParses: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			// What the package produces must parse, everywhere, with no exceptions.
			analyzable := sqlsanitize.Analyzable(c.engine, c.sql)
			require.Equal(t, strings.ReplaceAll(c.sql, "?", c.substitute), analyzable,
				"the substitute for %s", c.sql)
			_, err := corpusAnalyzer.Analyze(context.Background(), c.engine, analyzable)
			require.NoError(t, err, "the package's own substitution must parse")

			require.Equal(t, c.nullParses, parses(c.engine, strings.ReplaceAll(c.sql, "?", "NULL")),
				"NULL in %s", c.sql)
			require.Equal(t, c.zeroParses, parses(c.engine, strings.ReplaceAll(c.sql, "?", "0")),
				"0 in %s", c.sql)

			// PostgreSQL's numbered placeholder is no better a substitute: it fails in
			// COPY and INTERVAL, which is what retired the per-dialect derivation.
			if c.engine == storepb.Engine_POSTGRES {
				require.Equal(t, c.dollarParses, parses(c.engine, numberPlaceholders(c.sql)),
					"$n in %s", c.sql)
			}
		})
	}
}

func parses(engine storepb.Engine, sql string) bool {
	_, err := corpusAnalyzer.Analyze(context.Background(), engine, sql)
	return err == nil
}

// numberPlaceholders rewrites `?` into $1, $2, ... in order, which is how PostgreSQL's
// own drivers write a prepared statement.
func numberPlaceholders(sql string) string {
	var b strings.Builder
	n := 0
	for i := 0; i < len(sql); i++ {
		if sql[i] == '?' {
			n++
			_, _ = fmt.Fprintf(&b, "$%d", n)
			continue
		}
		_ = b.WriteByte(sql[i])
	}
	return b.String()
}
