// Package sqlsanitize turns one application SQL statement into the two forms the
// application-SQL ingest path keeps: a literal-free text that is safe to store, and a
// canonical form whose hash is the statement's deduplication key.
//
// The rules it applies are:
//
//	N1  every literal becomes `?`, and a PostgreSQL `$n` is rewritten to the same `?`
//	    so that one statement has one stored form however the application wrote it.
//	    An application may already have replaced its literals, which is why the
//	    rewrite has to be idempotent
//	N2  comments are removed; all other spacing is preserved byte for byte
//	N3  identifiers and keywords are copied verbatim, quotes and case included
//	N4  an IN list of placeholders is one placeholder
//	N5  a VALUES list of repeated placeholder groups is one group
//
// N1-N3 shape both forms; N4 and N5 shape the fingerprint alone, so the stored text keeps
// what the application wrote. Nothing else folds: an operator and a placeholder count are
// part of a statement's identity. See fold.go.
//
// A ClickHouse `INSERT … FORMAT <name>` states its rows after the format name, in that
// format's own syntax rather than as expressions. N1 covers that block as a whole — it
// becomes one placeholder — because no token rule can read a value in it: a JSON string is
// a quoted name to that lexer, and a CSV field or a TSV word is a name or a number.
//
// The block is replaced even when the lexer stops inside it, which a payload that is not
// SQL can make it do: the tokens before the block are real, so the boundary is found among
// them and every byte after it is replaced without being read. `FORMAT Values` is the one
// block the token rules rewrite, and only in its unquoted spelling; a quoted name is read
// as a data block, which loses the list's arity rather than a value. Every other block is
// stored as that one placeholder, which Analyzable turns into the neutral literal;
// ClickHouse's grammar reads a token there as the block's raw data, so the statement still
// parses and is stored, with no source column recorded for the rows it carries.
//
// Any later change to these rules must bump Version, so that a deployment can tell
// which rows were fingerprinted under which rules.
//
// Classification reads the token's source text rather than omni's token-type
// constants, which are unexported in every dialect package. See token.go.
package sqlsanitize

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

const (
	// Version identifies the rules applied by this package, and is stored beside every
	// fingerprint. Its whole purpose is a change of rules: rewriting one splits the rows
	// a deployment already holds into two groups, and Version is how it finds out.
	//
	// Version 1 was the first rule set to ship, with the foldings in fold.go already in
	// it. Version 2 comes with the token reader this package now sits on: a digit-led
	// name in the MySQL family and StarRocks is one token instead of number plus
	// identifier, MySQL's `||` is one operator, and a block comment in Doris nests. The
	// canonical text of those statements — and so their fingerprint — therefore differs
	// from what version 1 stored.
	//
	// Adding a dialect is not a change of rules, so it does not bump this: N1-N5 stay as
	// they are, and a dialect that had no rows before cannot be holding a stale
	// fingerprint. Reading one of those rules differently for an engine already in use is
	// a change, and so is any change to what the rules produce for it.
	Version = 2

	// Placeholder is the wire and stored form of every literal. Applications send
	// it, and it is the only form that is ever persisted.
	Placeholder = "?"

	// neutralLiteral is what each placeholder becomes before analysis, except where the
	// grammar takes an integer (see integerLiteral). A string literal is what the positions
	// that only take a literal accept: MySQL's LOAD DATA and JSON_TABLE PATH, and
	// PostgreSQL's COPY source and INTERVAL, each of which rejects NULL, a number and $n.
	// '?' rather than '' keeps a derived column name readable — `price * '?'`
	// rather than `price * ''`.
	neutralLiteral = "'?'"

	// integerLiteral stands where an integer operand's placeholder sat. The MySQL family,
	// Doris and StarRocks take only an integer after LIMIT and OFFSET — MySQL rejects
	// `LIMIT '5'` as a 1064 — so a string literal there does not parse.
	integerLiteral = "0"
)

// ErrUnlexable reports a statement that could not be tokenized: empty input, text that is not
// UTF-8 at all, a dialect whose lexer stopped on a malformed token, or a byte between two
// tokens that is neither whitespace nor part of a comment. Such a statement is never stored.
var ErrUnlexable = errors.New("statement could not be lexed")

// Statement is one statement in the two forms the ingest path keeps.
type Statement struct {
	// Text is what gets stored: every literal replaced by Placeholder, comments
	// removed, and all other spacing left as the application wrote it. Spacing is
	// preserved because the analyzer names an unaliased expression column after its
	// source text, and that name is stored in column_lineage.
	Text string

	// Canonical is Text with its tokens re-joined by single spaces. It exists only to
	// be hashed: whitespace must not split one statement into two.
	Canonical string

	// Fingerprint is the statement's deduplication key, the sha256 of Canonical.
	Fingerprint string
}

// Sanitize rewrites one statement. The caller splits a multi-statement script first:
// this package is defined for exactly one statement, like the analyzers it feeds.
func Sanitize(engine storepb.Engine, sql string) (Statement, error) {
	// The stored text goes into `TEXT` columns of a UTF-8 database, and a byte that is not UTF-8
	// has no valid form to store. Both dialect families copy an identifier verbatim, so an
	// invalid byte inside one would be carried all the way to the write and fail there, as a
	// store error the application would be told to retry forever.
	if !utf8.ValidString(sql) {
		return Statement{}, ErrUnlexable
	}
	// Only the bytes inside a token are ever inspected: a statement is stored as its tokens
	// plus the whitespace and comments between them. Anything else a lexer hands back — a
	// tail it abandoned (an unterminated string in PostgreSQL is not a token at all, and
	// `SELECT 'a` would store the literal) or a byte it dropped between two tokens instead of
	// tokenizing it — is a byte no rule looked at. A statement that cannot be tokenized to
	// its end is a statement that cannot be sanitized.
	//
	// A ClickHouse data block is not SQL, so it cannot go through the token rules at all;
	// what precedes it is rewritten normally and the block is then replaced as one span.
	// The lexer may stop inside that block, which is why a statement it could not finish is
	// sanitizable when the bytes up to the block were read.
	spans := tokenSpans(engine, sql)
	var dataStart, tokensBefore int
	if len(spans) > 0 {
		dataStart, tokensBefore = clickHouseFormatData(engine, sql, spans)
	} else if spans, dataStart, tokensBefore = clickHouseFormatDataAfterStop(engine, sql); len(spans) == 0 {
		return Statement{}, ErrUnlexable
	}
	var text string
	var ok bool
	if dataStart < 0 {
		text, ok = rewriteLiterals(engine, sql, spans)
	} else {
		text, ok = rewriteLiterals(engine, sql[:dataStart], spans[:tokensBefore])
		if ok {
			text += formatData(sql[dataStart:])
		}
	}
	if !ok {
		return Statement{}, ErrUnlexable
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return Statement{}, ErrUnlexable
	}
	canonical := canonicalForm(engine, text)
	sum := sha256.Sum256([]byte(canonical))
	return Statement{
		Text:        text,
		Canonical:   canonical,
		Fingerprint: hex.EncodeToString(sum[:]),
	}, nil
}

// Analyzable returns the text an analyzer can parse. Every placeholder becomes what the
// grammar takes in that position: a string literal, or an integer where only one is taken.
// The rewrite walks tokens, so a `?` inside a quoted identifier is never touched.
func Analyzable(engine storepb.Engine, text string) string {
	spans := tokenSpans(engine, text)
	if len(spans) == 0 {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	cursor := 0
	// Where the grammar takes an integer rather than an expression, the substitute is a
	// number: the operand of LIMIT or OFFSET, and the right-hand side of a comparison
	// inside a StarRocks QUALIFY, whose only literal is the integer the comparison holds
	// (`QUALIFY selectItem comparisonOperator INTEGER_VALUE`). Both positions are read from
	// the tokens around the placeholder, so neither outlives the position it describes: the
	// clause a placeholder sits in has to be the QUALIFY's own, because a comparison is
	// ordinary syntax everywhere else and the literal it holds is then a string — a
	// `PROPERTIES ('k' = 'v')` rewritten to a number is a statement neither the grammar nor
	// the engine accepts.
	integerOperand := false
	previous := ""
	// typeLength is the parenthesis depth of a type's own parentheses, or -1 outside one.
	// A length is part of the type rather than a value: `nvarchar(50)` and `decimal(18,2)`
	// take an integer, and a string there is a syntax error every dialect answers.
	typeLength := -1
	depth := 0
	// qualifyDepth is the parenthesis depth of the QUALIFY clause in effect, or -1 outside
	// one. A nested query states its own, and the clause ends with the query it belongs to.
	qualifyDepth := -1
	for _, s := range spans {
		if s.loc > cursor {
			_, _ = b.WriteString(text[cursor:s.loc])
		}
		raw := text[s.loc:s.end]
		switch {
		case isPlaceholder(raw):
			integerRequired := integerOperand ||
				typeLength == depth ||
				(engine == storepb.Engine_STARROCKS && qualifyDepth >= 0 && depth == qualifyDepth && isComparisonOperator(previous))
			if integerRequired {
				_, _ = b.WriteString(integerLiteral)
			} else {
				_, _ = b.WriteString(neutralLiteral)
			}
		case raw == ",":
			// The comma of `LIMIT 10, 20` keeps the next operand an integer too.
			_, _ = b.WriteString(raw)
			previous = raw
		default:
			_, _ = b.WriteString(raw)
			prior := previous
			integerOperand = integerOperandKeyword(raw)
			previous = raw
			switch raw {
			case "(":
				depth++
				if typeName(prior) {
					typeLength = depth
				}
			case ")":
				if typeLength == depth {
					typeLength = -1
				}
				depth--
			default:
			}
			if qualifyDepth >= 0 && depth < qualifyDepth {
				qualifyDepth = -1
			}
			switch {
			case strings.EqualFold(raw, "QUALIFY"):
				qualifyDepth = depth
			case qualifyDepth >= 0 && depth == qualifyDepth && clauseKeyword(raw):
				qualifyDepth = -1
			default:
			}
		}
		cursor = s.end
	}
	if cursor < len(text) {
		_, _ = b.WriteString(text[cursor:])
	}
	return b.String()
}

// integerOperandKeyword reports a keyword whose operand the MySQL family, Doris and
// StarRocks grammar takes as an integer literal: a string is a syntax error there.
func integerOperandKeyword(raw string) bool {
	return strings.EqualFold(raw, "LIMIT") || strings.EqualFold(raw, "OFFSET")
}

// typeName reports a token whose parentheses hold a type's length rather than a value:
// `nvarchar(50)`, `decimal(18,2)`, `varchar(255)`. The set is the types the supported
// engines share. A function that happens to be spelled like one (`DATE(x)` in MySQL) is
// classified as a type there, and its argument then becomes an integer, which parses in a
// call as well — the substitute only has to be something the grammar takes.
func typeName(raw string) bool {
	switch strings.ToLower(raw) {
	case "int", "integer", "tinyint", "smallint", "mediumint", "bigint",
		"decimal", "dec", "numeric", "fixed", "float", "double", "real",
		"char", "varchar", "nchar", "nvarchar", "binary", "varbinary", "varbit", "bit",
		"blob", "text", "ntext", "image", "json", "jsonb", "xml",
		"date", "time", "timestamp", "datetime", "datetime2", "datetimeoffset",
		"smalldatetime", "year", "interval", "money", "smallmoney",
		"uniqueidentifier", "boolean", "bool", "uuid":
		return true
	default:
		return false
	}
}

// isComparisonOperator reports a binary comparison operator, which is what a StarRocks
// QUALIFY compares a select item with. `<=>` and `!=` are spelled out because they are
// one token each.
func isComparisonOperator(raw string) bool {
	switch raw {
	case "=", "==", "!=", "<>", "<", ">", "<=", ">=", "<=>":
		return true
	default:
		return false
	}
}

// clauseKeyword reports a keyword that opens one of a query's own clauses. It ends the
// QUALIFY clause it follows; it also keeps a column or table named `qualify` from opening
// one, since such a name is followed by the clause that holds it rather than by a
// comparison. QUALIFY is the only clause whose comparison may hold an integer.
func clauseKeyword(raw string) bool {
	switch {
	case strings.EqualFold(raw, "SELECT"), strings.EqualFold(raw, "FROM"),
		strings.EqualFold(raw, "WHERE"), strings.EqualFold(raw, "GROUP"),
		strings.EqualFold(raw, "HAVING"), strings.EqualFold(raw, "WINDOW"),
		strings.EqualFold(raw, "ORDER"), strings.EqualFold(raw, "LIMIT"),
		strings.EqualFold(raw, "OFFSET"), strings.EqualFold(raw, "UNION"),
		strings.EqualFold(raw, "EXCEPT"), strings.EqualFold(raw, "INTERSECT"):
		return true
	default:
		return false
	}
}

// rewriteLiterals splices the source text: a literal span becomes Placeholder, and the
// gaps between tokens — where comments and whitespace live — lose their comments and
// keep everything else. It reports false for a gap holding a byte stripComments cannot
// account for.
func rewriteLiterals(engine storepb.Engine, sql string, spans []span) (string, bool) {
	var b strings.Builder
	b.Grow(len(sql))
	cursor := 0
	for _, s := range spans {
		if s.loc > cursor {
			gap, ok := stripComments(engine, sql[cursor:s.loc])
			if !ok {
				return "", false
			}
			_, _ = b.WriteString(gap)
		}
		raw := sql[s.loc:s.end]
		if isLiteral(engine, raw) || isPlaceholder(raw) {
			_, _ = b.WriteString(Placeholder)
		} else {
			_, _ = b.WriteString(raw)
		}
		cursor = s.end
	}
	if cursor < len(sql) {
		gap, ok := stripComments(engine, sql[cursor:])
		if !ok {
			return "", false
		}
		_, _ = b.WriteString(gap)
	}
	return b.String(), true
}

// clickHouseFormatData locates the data block of a ClickHouse `INSERT … FORMAT <name>`
// statement: the offset where the block begins, and the number of tokens that precede it.
// It reports -1 for every other statement, including one that merely names a column
// `format`.
//
// ClickHouse can state an INSERT's rows after a format name instead of in a VALUES list,
// and the tail is then data in that format's own syntax: `{"name":"alice"}` in
// JSONEachRow, `"x,y",1` in CSV, bare words in TSV. The ClickHouse lexer reads those bytes
// as ordinary tokens — a double-quoted value is a quoted identifier there — so a rule that
// walks tokens copies the values through as names. Nothing in the tail is SQL, and no token
// ends it (a `;` inside CSV data belongs to the data), so the rest of the statement is the
// block.
//
// Only an INSERT carries a data block. ClickHouse also accepts a WITH prefix in front of the
// INSERT — `WITH 1 AS x INSERT INTO t FORMAT …` — so the statement's head is either INSERT
// or that prefix, and a query body before the INSERT means the statement is a read whose
// `format` names a column.
//
// Analyzable puts its neutral literal where the block was. ClickHouse's grammar takes a
// token after the format name as the block's raw data rather than as an expression, so such
// a statement parses and is stored, and the analysis records no source column for the rows
// the block carries: they came from a payload, not from a column.
func clickHouseFormatData(engine storepb.Engine, sql string, spans []span) (int, int) {
	if engine != storepb.Engine_CLICKHOUSE {
		return -1, 0
	}
	depth := 0
	// writing is set once the statement's own INSERT has been read. Before that, only a
	// leading WITH prefix may precede it.
	writing := false
	for i, s := range spans {
		raw := sql[s.loc:s.end]
		// The parentheses matter only for the depth: a FORMAT inside one is an argument, not
		// the clause that starts a data block.
		if raw == "(" {
			depth++
			continue
		}
		if raw == ")" {
			depth--
			continue
		}
		if depth != 0 {
			continue
		}
		if !writing {
			switch {
			case i == 0 && strings.EqualFold(raw, "WITH"):
				// A WITH prefix: its bindings are expressions, and one of them may be named
				// `format` without opening a data block.
				continue
			case strings.EqualFold(raw, "INSERT"):
				writing = true
				continue
			case i == 0:
				// The statement's first word is neither INSERT nor a WITH prefix.
				return -1, 0
			case queryBodyKeyword(raw):
				// A query body before the INSERT: `WITH … SELECT` reads, it does not write.
				return -1, 0
			default:
				continue
			}
		}
		// A query body makes this the INSERT … SELECT form, where a `format` after SELECT is
		// a column name and the statement has no data block at all.
		if queryBodyKeyword(raw) {
			return -1, 0
		}
		if !strings.EqualFold(raw, "FORMAT") {
			continue
		}
		// A `format` with no name after it, or followed by something that cannot be a name,
		// is a table or a column named `format` rather than the clause, so the scan keeps
		// looking: `INSERT INTO format (a) FORMAT CSV` is a real statement, and cutting it at
		// the first `format` would leave its data block to the token rules.
		if i+1 == len(spans) {
			continue
		}
		name := sql[spans[i+1].loc:spans[i+1].end]
		// A format is never named FORMAT, so a name spelled that way is the keyword itself,
		// read after a table or column called `format`.
		if strings.EqualFold(name, "FORMAT") || !formatName(engine, name) {
			continue
		}
		// Values is the one format whose block is SQL: a values list, which the token rules
		// already rewrite, and whose shape is part of the statement's identity. Only the
		// unquoted spelling reaches this test, so a quoted `Values` is replaced as a data
		// block: the server runs that body as SQL expressions, and the placeholder costs the
		// list's arity rather than a value.
		if strings.EqualFold(name, "values") {
			return -1, 0
		}
		return spans[i+1].end, i + 2
	}
	return -1, 0
}

// clickHouseFormatDataAfterStop recovers the data block of a ClickHouse statement the lexer
// could not read to its end.
//
// A data block is written in another format, so the byte the lexer stopped on is very often
// inside it — a CSV field with an apostrophe, a non-ASCII value, a binary payload. The tokens
// before the block are real, so the same rule that locates the block in a fully read
// statement locates it here, and the block has to begin before the byte the lexer stopped on:
// a statement whose own head could not be read has no boundary to trust and is refused.
func clickHouseFormatDataAfterStop(engine storepb.Engine, sql string) ([]span, int, int) {
	if engine != storepb.Engine_CLICKHOUSE {
		return nil, 0, 0
	}
	spans, stopped := clickHouseTokenSpans(sql)
	if stopped < 0 || len(spans) == 0 {
		return nil, 0, 0
	}
	dataStart, tokensBefore := clickHouseFormatData(engine, sql, spans)
	if dataStart < 0 || dataStart > stopped {
		return nil, 0, 0
	}
	return spans[:tokensBefore], dataStart, tokensBefore
}

// formatName reports a token that can name an inline data format. ClickHouse spells one as
// an identifier (`JSONEachRow`, `CSV`, `TSV`, `RowBinary`) or quotes it; a literal, the
// placeholder or punctuation cannot appear there, and reading one as a name would cut a
// statement that carries no data.
func formatName(engine storepb.Engine, raw string) bool {
	if raw == "" || isLiteral(engine, raw) || isPlaceholder(raw) {
		return false
	}
	if raw[0] == '"' || raw[0] == '`' {
		return true
	}
	r, _ := utf8.DecodeRuneInString(raw)
	return unicode.IsLetter(r) || r == '_'
}

// queryBodyKeyword reports a word that opens a query body. A ClickHouse INSERT takes its
// rows from a data block only when it inserts values; with a body, a `format` names a column
// being read or written.
func queryBodyKeyword(raw string) bool {
	return strings.EqualFold(raw, "SELECT") || strings.EqualFold(raw, "VALUES") ||
		strings.EqualFold(raw, "WITH")
}

// formatData replaces a data block with Placeholder. The whitespace that separated the block
// from the format name is kept — `FORMAT TSV\n…` keeps its line break — and a block written
// with none gets one space, so the placeholder never fuses with the name. A block that holds
// only whitespace, or nothing, is left as written: it holds no value to hide.
func formatData(data string) string {
	rest := strings.TrimLeft(data, " \t\r\n\f\v")
	if rest == "" {
		return data
	}
	if separator := data[:len(data)-len(rest)]; separator != "" {
		return separator + Placeholder
	}
	return " " + Placeholder
}

// canonicalForm turns the stored text into the fingerprint's input: its tokens joined by single
// spaces, with the two list shapes folded away. Whitespace alone must not split one statement into
// two, and neither must the length of an IN list or the size of a batch insert. Nothing else is
// normalized — a differently written constant or a different operator is a different statement.
// See fold.go.
func canonicalForm(engine storepb.Engine, text string) string {
	spans := tokenSpans(engine, text)
	parts := make([]string, 0, len(spans))
	for _, s := range spans {
		parts = append(parts, text[s.loc:s.end])
	}
	parts = foldInLists(parts)
	parts = foldValueGroups(parts)
	return strings.Join(parts, " ")
}
