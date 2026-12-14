package sqlsanitize

import (
	"regexp"
	"strings"
	"unicode/utf8"

	omnich "github.com/bytebase/omni/clickhouse/parser"
	omnidoris "github.com/bytebase/omni/doris/parser"
	omnihive "github.com/bytebase/omni/hive/parser"
	omnimssql "github.com/bytebase/omni/mssql/parser"
	omnimysql "github.com/bytebase/omni/mysql/parser"
	omnipg "github.com/bytebase/omni/pg/parser"
	omnisr "github.com/bytebase/omni/starrocks/parser"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// span is one token's byte range in the source text. Comments never appear as tokens —
// every upstream lexer skips them — so the gaps between spans are where comments and
// whitespace live. That is what lets the two dialect families share one sanitizer
// without either of them teaching us its comment syntax.
type span struct {
	loc, end int
}

// trimTrailingSpace moves a token's end back over whitespace the lexer swallowed.
//
// PostgreSQL's lexer hands a string constant the whitespace that follows it: in
// `status = 'new' AND total > 10` the constant comes back as one token spanning `'new' `. A
// span taken at face value would replace that space along with the literal and turn `= ? AND`
// into `= ?AND`. No token's own text ever ends in whitespace, so trimming it is safe.
func trimTrailingSpace(sql string, s span) span {
	for s.end > s.loc {
		switch sql[s.end-1] {
		case ' ', '\t', '\r', '\n':
			s.end--
		default:
			return s
		}
	}
	return s
}

// tokenSpans returns every token's byte range for one dialect.
//
// Locations are all this reads. Reading the token *type* would mean depending on
// tokSCONST / tokICONST and their siblings, which are unexported in every dialect
// package: hardcoding their numbers would fail silently if upstream ever renumbered
// them. The source slice is stable regardless of how a lexer decodes Str.
func tokenSpans(engine storepb.Engine, sql string) []span {
	spans := make([]span, 0, 64)
	// A token consumes at least one byte, so the loop bound cannot cut off a real
	// token; it only stops a lexer that fails to make progress. Each lexer has its own
	// Token type, so the loops are written out.
	switch engine {
	case storepb.Engine_POSTGRES:
		l := omnipg.NewLexer(sql)
		for i := 0; i <= len(sql); i++ {
			t := l.NextToken()
			if t.Type == 0 || t.End <= t.Loc {
				break
			}
			spans = append(spans, trimTrailingSpace(sql, span{t.Loc, t.End}))
		}
	// StarRocks and Doris expose the same one-shot tokenizer — their lexers are
	// byte-identical, only the AST import differs — and they are the only dialects
	// that report their own lex errors, so each branch refuses a statement its lexer
	// could not finish.
	case storepb.Engine_STARROCKS:
		tokens, errs := omnisr.Tokenize(sql)
		if len(errs) > 0 {
			return nil
		}
		for _, t := range tokens {
			if t.Loc.End > t.Loc.Start {
				spans = append(spans, trimTrailingSpace(sql, span{t.Loc.Start, t.Loc.End}))
			}
		}
	case storepb.Engine_DORIS:
		tokens, errs := omnidoris.Tokenize(sql)
		if len(errs) > 0 {
			return nil
		}
		for _, t := range tokens {
			if t.Loc.End > t.Loc.Start {
				spans = append(spans, trimTrailingSpace(sql, span{t.Loc.Start, t.Loc.End}))
			}
		}
	case storepb.Engine_MSSQL:
		// The T-SQL lexer, walked one token at a time rather than through `Tokenize`: that
		// helper collects a slice first, which is one allocation per token more than this
		// needs. Its lexer is what keeps this dialect's literals and identifiers whole — it
		// is the only one that reads `N'…'`, `[…]`, `"…"`, `#tmp`, `0x1f`, `$12.50` and
		// `@@ROWCOUNT` as one token each. Falling through to the MySQL family's lexer split
		// several of them, so `N'abc'` was stored as `N?`.
		//
		// It is also the only lexer here that says what it could not finish: an unterminated
		// string, quoted identifier, bracketed name or block comment sets Err and hands back a
		// token that swallows the rest of the input, so an empty tail is no evidence that a
		// rule looked at every byte. A statement it abandoned is refused, the way StarRocks and
		// Doris refuse their own lex errors.
		l := omnimssql.NewLexer(sql)
		for i := 0; i <= len(sql); i++ {
			t := l.NextToken()
			if l.Err != nil {
				return nil
			}
			if t.Type == 0 || t.End <= t.Loc {
				break
			}
			spans = append(spans, trimTrailingSpace(sql, span{t.Loc, t.End}))
		}
	// ClickHouse's lexer is not the MySQL family's: it reads `#` as a line comment, nests
	// block comments, and spells a quoted identifier `"…"` or `` `…` `` where the MySQL
	// family reads `"…"` as a string. Falling through to the MySQL lexer would therefore
	// replace an identifier with `?` and hand back the tail of a nested comment, both of
	// which are stored as if correct. It also reports its own lex errors, so a statement
	// it could not finish is refused the way a StarRocks or Doris one is.
	case storepb.Engine_CLICKHOUSE:
		spans, stopped := clickHouseTokenSpans(sql)
		if stopped >= 0 {
			return nil
		}
		return spans
	case storepb.Engine_HIVE:
		// Hive's own lexer keeps its backtick identifiers, quoted strings and `--`
		// and `/* */` comments whole. It is used rather than the MySQL-family
		// fallback because Hive has no `#` line comment and no `/*!` executable
		// comment, so the fallback would leave a comment in the statement.
		l := omnihive.NewLexer(sql)
		for i := 0; i <= len(sql); i++ {
			t := l.NextToken()
			if l.Err() != nil {
				return nil
			}
			if t.Type == 0 || t.Loc.End <= t.Loc.Start {
				break
			}
			spans = append(spans, trimTrailingSpace(sql, span{t.Loc.Start, t.Loc.End}))
		}
	default:
		l := omnimysql.NewLexer(sql)
		for i := 0; i <= len(sql); i++ {
			t := l.NextToken()
			if t.Type == 0 || t.End <= t.Loc {
				break
			}
			spans = append(spans, trimTrailingSpace(sql, span{t.Loc, t.End}))
		}
	}
	return spans
}

// clickHouseTokenSpans returns the tokens the ClickHouse lexer read and the offset of the
// byte it could not read, or -1 when it read the statement to its end.
//
// The tokens before a lex error are real, which is what lets Sanitize replace a data block
// the lexer stopped inside: a block is written in another format, so a byte the lexer cannot
// read there says nothing about the statement that precedes it.
func clickHouseTokenSpans(sql string) ([]span, int) {
	l := omnich.NewLexer(sql)
	spans := make([]span, 0, 64)
	// A token consumes at least one byte, so the loop bound cannot cut off a real token; it
	// only stops a lexer that fails to make progress.
	for i := 0; i <= len(sql); i++ {
		t := l.NextToken()
		if t.Type == omnich.TokIllegal {
			return spans, t.Pos
		}
		if t.Type == omnich.TokEOF || t.End <= t.Pos {
			break
		}
		spans = append(spans, trimTrailingSpace(sql, span{t.Pos, t.End}))
	}
	return spans, -1
}

// dollarParam matches PostgreSQL's numbered placeholder, `$1`.
var dollarParam = regexp.MustCompile(`^\$\d+$`)

// isPlaceholder reports a token that already is a placeholder in some dialect's own
// syntax. PostgreSQL numbers its placeholders where the wire contract uses `?`, and
// an application built on a PostgreSQL driver will naturally send `$1`; both have to
// land on one stored form or the same statement deduplicates twice.
func isPlaceholder(raw string) bool {
	return raw == Placeholder || dollarParam.MatchString(raw)
}

// isLiteral decides from the token's raw source text alone. The rules it encodes:
//
//	'...'            string literal everywhere
//	"..."            string in the MySQL family and StarRocks, quoted identifier in PostgreSQL,
//	                 T-SQL (whose connections default to QUOTED_IDENTIFIER ON) and ClickHouse
//	[...]            quoted identifier: T-SQL hands it back whole, brackets included
//	`...`            quoted identifier (MySQL family, StarRocks, ClickHouse)
//	#...             a temporary table's name in T-SQL, a line comment in the MySQL family
//	                 and in ClickHouse
//	123 / 1.5 / .5   numeric literal, including the leading-dot spelling
//	$12.50 £10 €7     T-SQL money literals: a currency symbol and an optionally signed number
//	$action           T-SQL pseudo-column, not a literal
//	0x1f              T-SQL binary literal
//	x'..' b'..'      prefixed literals: one lexer token that starts with a letter
//	$$..$$ $tag$..$  PostgreSQL dollar-quoted string, and ClickHouse's raw string
//	$1               PostgreSQL placeholder, not a literal
//	?                the wire placeholder itself, left alone
//	1_000 1a         DIGIT_IDENTIFIERs in the MySQL family and StarRocks, not numbers
func isLiteral(engine storepb.Engine, raw string) bool {
	if raw == "" || raw == Placeholder {
		return false
	}
	// T-SQL spells money as a currency symbol followed by digits, and the symbol is not a
	// digit, so the rules below would read it as an identifier and store the literal.
	if engine == storepb.Engine_MSSQL && tSQLMoneyLiteral(raw) {
		return true
	}
	switch raw[0] {
	case '\'':
		return true
	case '"':
		return engine != storepb.Engine_POSTGRES && engine != storepb.Engine_MSSQL && engine != storepb.Engine_CLICKHOUSE
	case '[':
		// A bracketed identifier, which is the only way T-SQL spells a name that holds a
		// space or a reserved word. Its text can contain a quote — `[it's]` — so the
		// letter-led rule below would read it as a literal.
		return false
	case '#':
		return false
	case '`':
		return false
	case '$':
		// A `$`-led token that is not money is a T-SQL pseudo-column (`$action`,
		// `$identity`), and in PostgreSQL it is a numbered placeholder.
		return engine != storepb.Engine_MSSQL && !dollarParam.MatchString(raw)
	case '@':
		// @var and @@system_var are variables, not literals.
		return false
	case '.':
		// `.5` is a number; the tokenizer keeps the dot, so the digit after it decides.
		return len(raw) > 1 && raw[1] >= '0' && raw[1] <= '9'
	}
	if raw[0] >= '0' && raw[0] <= '9' {
		// A digit-led token is a name where the dialect's lexer reads a digit run that runs on
		// into an identifier character as a DIGIT_IDENTIFIER — `1_000` is a column in MySQL
		// and StarRocks — so there it is a literal only when the whole token is a number.
		if digitLeadingName(engine) && !isNumber(raw) {
			return false
		}
		return true
	}
	// x'AB', b'01', n'..', e'..', u&'..', _utf8'..': one token, letter-led, quoting.
	return strings.ContainsRune(raw, '\'')
}

// tSQLMoneyLiteral reports whether a token is a T-SQL money literal: a currency symbol whose
// number is optionally signed, as the T-SQL lexer's own money amount is — `$-4.78`, `$+2`,
// `$ 4`, `$.5`. `$` is the one ASCII symbol it accepts; the rest are not ASCII (`£`, `¢`,
// `￥`, `＄`, `￡` …), and rather than enumerate upstream's table this reads the shape: a first
// rune that is not a letter or a digit, followed by a number. That keeps `$action` (a
// pseudo-column), `£abc` (an identifier) and an identifier merely written in another script
// (`名前`) out of the rule, because none of them has a number after its first rune.
func tSQLMoneyLiteral(raw string) bool {
	if raw == "" {
		return false
	}
	symbol, size := utf8.DecodeRuneInString(raw)
	if symbol != '$' && symbol < utf8.RuneSelf {
		// An ASCII token that is not `$`-led begins with a letter, a digit or punctuation, and
		// none of those is a currency symbol.
		return false
	}
	rest := strings.TrimLeft(raw[size:], " \t")
	rest = strings.TrimLeft(rest, "+-")
	if rest == "" {
		return false
	}
	return (rest[0] >= '0' && rest[0] <= '9') || rest[0] == '.'
}

// stripComments removes the comments a gap between two tokens can hold and leaves the
// whitespace around them alone. A block comment becomes one space so that `a/*c*/b`
// does not fuse into `ab`. It reports false for a gap holding a byte it cannot account
// for, which Sanitize refuses to store: a byte the lexer dropped rather than tokenized
// (StarRocks drops a stray `#` or backslash, as the engine does), and a MySQL executable
// comment, whose `/*!` opener and `*/` closer are not tokens at all.
//
// `#` is a line comment in the MySQL family and in ClickHouse. T-SQL starts a temporary
// table's name with it, PostgreSQL uses it as an operator, and StarRocks and Doris drop it.
func stripComments(engine storepb.Engine, gap string) (string, bool) {
	var b strings.Builder
	b.Grow(len(gap))
	for i := 0; i < len(gap); {
		switch {
		case strings.HasPrefix(gap[i:], "--"),
			hashLineComment(engine) && strings.HasPrefix(gap[i:], "#"):
			nl := strings.IndexByte(gap[i:], '\n')
			if nl < 0 {
				return b.String(), true
			}
			i += nl
		case mysqlFamily(engine) && strings.HasPrefix(gap[i:], "/*!"):
			return "", false
		case strings.HasPrefix(gap[i:], "/*"):
			consumed := blockCommentEnd(gap[i:])
			if consumed < 0 {
				return b.String(), true
			}
			i += consumed
			_ = b.WriteByte(' ')
		case gap[i] == ' ' || gap[i] == '\t' || gap[i] == '\n' || gap[i] == '\r' ||
			gap[i] == '\f' || gap[i] == '\v':
			_ = b.WriteByte(gap[i])
			i++
		default:
			return "", false
		}
	}
	return b.String(), true
}

// mysqlFamily reports the dialects whose statements the MySQL lexer tokenizes, which is
// what tokenSpans falls back to: MySQL itself and the engines the product serves through
// it. ClickHouse and Hive are not among them: each has its own lexer, which is why a
// missing branch used to corrupt a `"…"` identifier rather than fail.
func mysqlFamily(engine storepb.Engine) bool {
	switch engine {
	case storepb.Engine_POSTGRES, storepb.Engine_MSSQL, storepb.Engine_STARROCKS, storepb.Engine_DORIS,
		storepb.Engine_CLICKHOUSE, storepb.Engine_HIVE:
		return false
	default:
		return true
	}
}

// hashLineComment reports the dialects whose lexer reads `#` as a line comment: the MySQL
// family and ClickHouse. It is narrower than that pair's other shared behavior because
// `/*!` is an executable comment in the MySQL family and an ordinary one in ClickHouse.
func hashLineComment(engine storepb.Engine) bool {
	return mysqlFamily(engine) || engine == storepb.Engine_CLICKHOUSE
}

// digitLeadingName reports the dialects whose lexer reads `1a` or `1_000` as one name
// token. StarRocks spells it DIGIT_IDENTIFIER in StarRocksLex.g4; the MySQL lexer takes
// its digits the same way. PostgreSQL's, T-SQL's and Doris' cannot begin a name with a
// digit, so there a digit-led token is a number.
func digitLeadingName(engine storepb.Engine) bool {
	return mysqlFamily(engine) || engine == storepb.Engine_STARROCKS
}

// isNumber reports whether raw is exactly one numeric literal as the MySQL family's lexer
// reads one: decimal digits with an optional fraction and exponent, or a 0x/0b form.
func isNumber(raw string) bool {
	digits := func(i int) int {
		for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
			i++
		}
		return i
	}
	if len(raw) > 2 && raw[0] == '0' {
		switch raw[1] {
		case 'x', 'X':
			i := 2
			for i < len(raw) && isHexDigit(raw[i]) {
				i++
			}
			return i > 2 && i == len(raw)
		case 'b', 'B':
			i := 2
			for i < len(raw) && (raw[i] == '0' || raw[i] == '1') {
				i++
			}
			return i > 2 && i == len(raw)
		}
	}
	i := digits(0)
	if i < len(raw) && raw[i] == '.' {
		i = digits(i + 1)
	}
	if i < len(raw) && (raw[i] == 'e' || raw[i] == 'E') {
		j := i + 1
		if j < len(raw) && (raw[j] == '+' || raw[j] == '-') {
			j++
		}
		k := digits(j)
		if k == j {
			return false
		}
		i = k
	}
	return i == len(raw)
}

// isHexDigit reports whether c is one of the hex digits a 0x literal's body holds.
func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// blockCommentEnd returns the length of the block comment starting at s, or -1 when it is
// never closed. PostgreSQL, T-SQL, Doris and ClickHouse nest block comments, so stopping at
// the first `*/` would leave the rest of the comment in the stored text. The MySQL family
// and StarRocks do not nest: their lexers ended the comment at the first `*/`, so a gap
// between tokens never holds a nested one.
func blockCommentEnd(s string) int {
	depth := 0
	for i := 0; i+1 < len(s); {
		switch {
		case s[i] == '/' && s[i+1] == '*':
			depth++
			i += 2
		case s[i] == '*' && s[i+1] == '/':
			depth--
			i += 2
			if depth == 0 {
				return i
			}
		default:
			i++
		}
	}
	return -1
}
