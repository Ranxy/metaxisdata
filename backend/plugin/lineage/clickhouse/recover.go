package clickhouse

import (
	"strings"

	nodes "github.com/bytebase/omni/clickhouse/parser"
)

// This file recovers the statements the pinned grammar refuses but the server runs.
//
// Every recovery blanks the unsupported span with spaces and re-parses. One byte becomes
// one byte, so every offset the parsed AST reports still names the text the statement holds
// — which is what lets the analyzer keep reading expression text out of the original
// statement while the parser reads a rewritten one. A rewrite applies whole or not at all:
// the driver below keeps a rewrite only when it makes the statement parse, and leaves the
// original failure in place otherwise.
//
// Only respellings live here. A clause that carries lineage and is dropped would have to
// report a `not modelled` diagnostic; a clause that names no column (a refresh schedule, a
// definer) carries none and needs no note.

// recoverStatement rewrites a statement the grammar refused into one it reads. It reports
// false when no rule applies, leaving the caller's parse failure in place.
func (a *Analyzer) recoverStatement() ([]nodes.Statement, bool) {
	tokens, err := nodes.Tokenize(a.sql)
	if err != nil {
		return nil, false
	}
	// The rules are applied together, not one at a time: a stored refreshable materialized
	// view carries both a refresh clause and a definer, and blanking either alone still
	// leaves a statement the grammar refuses. Their spans name disjoint clauses of one
	// header, so the union is the rewrite each of them was designed for.
	var (
		spans [][2]int
		notes []func(*Analyzer)
	)
	for _, rule := range recoveryRules {
		found, ok := rule.apply(a, tokens)
		if !ok {
			continue
		}
		spans = append(spans, found...)
		if rule.note != nil {
			notes = append(notes, rule.note)
		}
	}
	if len(spans) == 0 {
		return nil, false
	}
	rewritten := blanked(a.sql, spans)
	// A stored application statement carries `?` placeholders inside its body, so the
	// recovered text may need the other rewrite as well.
	if respelt, ok := respellPlaceholders(rewritten); ok {
		rewritten = respelt
	}
	statements, err := nodes.Parse(rewritten)
	if err != nil {
		return nil, false
	}
	for _, note := range notes {
		note(a)
	}
	return statements, true
}

// recoveryRule blanks the spans it recognizes in one statement shape.
type recoveryRule struct {
	apply func(*Analyzer, []nodes.Token) ([][2]int, bool)
	// note records what the rewrite dropped, for a rule whose blanked span could have held
	// something the analyzer would otherwise have modelled.
	note func(*Analyzer)
}

// recoveryRules are applied together, not one at a time: every rule that recognizes its
// span contributes to one rewrite, and the blanked spans are disjoint clauses of one
// statement header. A statement that needs two of them — a refreshable materialized view
// that also carries a definer, or the typed list the server writes in front of a bare one
// — is reached by the union of the rules it needs, not by whichever rule matched last.
var recoveryRules = []recoveryRule{
	// `CREATE MATERIALIZED VIEW … REFRESH EVERY 1 MINUTE …` — the refreshable form, which
	// the server has written since 24.x. The clause decides when the view recomputes and
	// names no column; `DEPENDS ON t` inside it names relations, so that detail is
	// reported rather than dropped in silence.
	{
		apply: func(a *Analyzer, tokens []nodes.Token) ([][2]int, bool) {
			view, materialized, ok := viewHeader(tokens)
			if !ok || !materialized {
				// Only a materialized view has a refresh schedule, so a `refresh` written
				// anywhere else is a name rather than this clause. Measured on 26.3.77.6:
				// the server refuses `REFRESH` on a plain view.
				return nil, false
			}
			body, ok := bodyASPosition(tokens, view)
			if !ok {
				return nil, false
			}
			// The clause is `REFRESH EVERY …` or `REFRESH AFTER …`; the keyword alone is a
			// name (`ORDER BY refresh`), not a schedule.
			start, ok := topLevelKeywordBefore(tokens, "REFRESH", "EVERY", body)
			if !ok {
				start, ok = topLevelKeywordBefore(tokens, "REFRESH", "AFTER", body)
			}
			if !ok {
				return nil, false
			}
			span, clause, ok := clauseSpanFrom(tokens, start, materializedViewHeaderEnders)
			if !ok {
				return nil, false
			}
			a.refreshClause = clause
			return [][2]int{span}, true
		},
		note: func(a *Analyzer) {
			if strings.Contains(strings.ToUpper(a.refreshClause), "DEPENDS") {
				a.diagnostics.NotModelled("a materialized view's refresh trigger", "REFRESH … DEPENDS ON")
			}
		},
	},
	// `DEFINER = default SQL SECURITY DEFINER` — the access-control tail the server writes
	// into every stored definition it rewrites. It names a user, never a relation, and it
	// sits before the body's own `AS`.
	//
	// Both clauses have a spelling no identifier shares, and the rule requires it: `DEFINER`
	// is followed by `=`, and `SQL` by `SECURITY`. Without that, an identifier spelled
	// `sql` was taken for the clause — `CREATE MATERIALIZED VIEW mv REFRESH EVERY 10 MINUTE
	// AS SELECT sql AS s FROM t_sql`, which the server accepts and stores with the body
	// unchanged, was blanked from that `sql` to the next `AS` and parsed as `SELECT AS s`,
	// which omni reads as an identifier, so the analysis answered `t_sql.AS -> mv.s` with
	// no diagnostic. `ORDER BY sql` in a materialized view's header is a second spelling of
	// the same collision, measured through system.tables.create_table_query on 26.3.77.6.
	//
	// Either clause can appear without the other: the server rewrites `DEFINER = u` to
	// `DEFINER = u SQL SECURITY DEFINER` but stores `SQL SECURITY INVOKER` alone. Blanking
	// from the earlier of the two to the body's `AS` removes exactly the access-control
	// tail in every one of those shapes.
	{
		apply: func(_ *Analyzer, tokens []nodes.Token) ([][2]int, bool) {
			view, _, ok := viewHeader(tokens)
			if !ok {
				return nil, false
			}
			body, ok := bodyASPosition(tokens, view)
			if !ok {
				return nil, false
			}
			start := len(tokens)
			if position, ok := topLevelKeywordBefore(tokens, "DEFINER", "=", body); ok {
				start = position
			}
			if position, ok := topLevelKeywordBefore(tokens, "SQL", "SECURITY", body); ok && position < start {
				start = position
			}
			if start >= body {
				return nil, false
			}
			return [][2]int{{tokens[start].Pos, tokens[body].Pos}}, true
		},
	},
	// `CREATE [MATERIALIZED] VIEW … COMMENT '…' AS …` — the server stores a view's
	// comment before the body's `AS`, while the pinned grammar reads COMMENT only after
	// the body. The clause names no column and decides no lineage, so it is blanked; the
	// shapes it appears in are a plain view, a materialized view behind `TO` or `ENGINE`,
	// and the access-control tail the server writes in front of a refreshable view.
	//
	// Only a top-level COMMENT followed by a string literal is the clause. A column's own
	// COMMENT sits inside the typed column list's parentheses, and an identifier spelled
	// `comment` (`ORDER BY comment`, `SELECT comment`) is followed by a type or a clause
	// keyword, never by a string literal; the depth and lookahead tests are what keep
	// those from being blanked as the clause.
	{
		apply: func(_ *Analyzer, tokens []nodes.Token) ([][2]int, bool) {
			view, _, ok := viewHeader(tokens)
			if !ok {
				return nil, false
			}
			body, ok := bodyASPosition(tokens, view)
			if !ok {
				return nil, false
			}
			start, ok := topLevelCommentBefore(tokens, body)
			if !ok {
				return nil, false
			}
			return [][2]int{{tokens[start].Pos, tokens[start+1].End}}, true
		},
	},
	// `CREATE MATERIALIZED VIEW name AS SELECT …` with neither TO nor ENGINE. The server
	// accepts it and stores it as a view over its own implicit storage, which is the same
	// lineage answer a view has, so the keyword is blanked rather than the clause invented.
	// Reachable only through manual SQL: the stored definition always carries an ENGINE.
	{
		apply: func(_ *Analyzer, tokens []nodes.Token) ([][2]int, bool) {
			view, materialized, ok := viewHeader(tokens)
			if !ok || !materialized {
				return nil, false
			}
			for _, token := range tokens[view:] {
				switch strings.ToUpper(token.Raw) {
				case "TO", "ENGINE":
					// A materialized view with its own target or engine is not this shape.
					return nil, false
				case "AS":
					return [][2]int{{tokens[view-1].Pos, tokens[view-1].End}}, true
				}
			}
			return nil, false
		},
	},
	// `CREATE VIEW v (c1, c2, …) AS SELECT …` — a column list with no type per entry. The
	// grammar reads a parenthesized list only as a table schema, whose every entry needs a
	// type, so the engine's form is refused. It renames the body by position, so its names
	// are read out of the blanked span and carried on the analyzer: dropping them would
	// put every column of the view under the body's own name.
	//
	// A group the grammar does read is stepped over rather than taken as the end of the
	// search. The server stores a bare list behind the typed list it generates itself —
	// `CREATE VIEW v (`a` UInt64, `b` UInt64) (a, b) AS SELECT x AS a, y AS b …`, measured
	// on 26.3.77.6 — so the bare list is not the first parenthesis in a synced definition.
	// Stopping at the typed one left the whole definition unreadable, and every view
	// created with a bare list had no lineage after a sync.
	{
		apply: func(a *Analyzer, tokens []nodes.Token) ([][2]int, bool) {
			view, ok := viewKeywordPosition(tokens)
			if !ok {
				return nil, false
			}
			for i := view + 1; i < len(tokens); i++ {
				switch raw := tokens[i].Raw; {
				case raw == "(":
					if names, end, ok := bareNameList(tokens, i); ok {
						a.recoveredViewColumns = names
						return [][2]int{{tokens[i].Pos, tokens[end].End}}, true
					}
					end, ok := parenGroupEnd(tokens, i)
					if !ok {
						return nil, false
					}
					i = end
				case strings.EqualFold(raw, "AS"), strings.EqualFold(raw, "TO"), strings.EqualFold(raw, "ENGINE"):
					return nil, false
				default:
					// Any other token is a name or a value the header may hold.
				}
			}
			return nil, false
		},
	},
	// `WITH c AS (…) INSERT INTO t [(cols)] SELECT …` — a CTE list in front of a write. The
	// grammar refuses the INSERT head but reads `WITH … SELECT` perfectly, so the head is
	// blanked and the rest is read as the query it already is; the target the span held
	// travels on the analyzer because the parsed statement no longer mentions it.
	{
		apply: func(a *Analyzer, tokens []nodes.Token) ([][2]int, bool) {
			insert, ok := topLevelToken(tokens, "INSERT")
			if !ok {
				return nil, false
			}
			// Only a statement that opened with WITH reaches here: the head is what the
			// grammar cannot read, not the write itself.
			if with, ok := topLevelToken(tokens, "WITH"); !ok || with > insert {
				return nil, false
			}
			queryStart := -1
			depth := 0
			for i := insert + 1; i < len(tokens); i++ {
				switch tokens[i].Raw {
				case "(":
					depth++
				case ")":
					depth--
				default:
					if depth == 0 && (strings.EqualFold(tokens[i].Raw, "SELECT") || strings.EqualFold(tokens[i].Raw, "WITH")) {
						queryStart = i
					}
				}
				if queryStart >= 0 {
					break
				}
			}
			if queryStart < 0 {
				return nil, false
			}
			target, ok := insertTarget(tokens[insert:queryStart])
			if !ok {
				return nil, false
			}
			a.recoveredInsert = target
			return [][2]int{{tokens[insert].Pos, tokens[queryStart].Pos}}, true
		},
	},
	// `WITH c(c1, c2) AS (SELECT …)` — a CTE whose list renames the columns its body
	// exposes. The grammar reads a CTE definition as `name AS (…)`, so the list is blanked
	// and its names travel on the analyzer: they are the names a reference to the CTE
	// uses, and dropping them would leave every such reference unresolved. Measured on
	// 26.3.77.6: the server accepts the plain query and reports the columns `a` and `b`
	// for `WITH c(a, b) AS (SELECT x, y FROM t) SELECT * FROM c`.
	{
		apply: func(a *Analyzer, tokens []nodes.Token) ([][2]int, bool) {
			var spans [][2]int
			for i := 1; i+1 < len(tokens); i++ {
				if !isNameToken(tokens[i]) || tokens[i+1].Raw != "(" {
					continue
				}
				// Only a name in a WITH list can carry this list, which keeps a function
				// call in a select list from being taken for one.
				previous := tokens[i-1].Raw
				if !strings.EqualFold(previous, "WITH") && !strings.EqualFold(previous, "RECURSIVE") && previous != "," {
					continue
				}
				names, end, ok := bareNameList(tokens, i+1)
				if !ok || end+2 >= len(tokens) {
					continue
				}
				// The group names a CTE's columns only when the definition's `AS (` follows.
				if !strings.EqualFold(tokens[end+1].Raw, "AS") || tokens[end+2].Raw != "(" {
					continue
				}
				if a.recoveredCTEColumns == nil {
					a.recoveredCTEColumns = make(map[string][]string)
				}
				a.recoveredCTEColumns[tokens[i].Val] = names
				spans = append(spans, [2]int{tokens[i+1].Pos, tokens[end].End})
			}
			return spans, len(spans) > 0
		},
	},
	// `FROM db.pv(threshold = 5)` — a parameterized view behind a database qualifier. The
	// grammar reads the call but not the qualifier, so the qualifier is blanked: the
	// relation then takes its database from the analysis context, and a qualifier naming a
	// different database is reported rather than silently attributed to the context's.
	//
	// The server stores this call as one backticked identifier, `db.pv`(threshold = 5),
	// which the grammar reads as a function named `db.pv` without a parse error, so it
	// never reaches this rule; processTableFunction splits that name at its dot into the
	// same relation and reports a different-database qualifier through the same helper.
	{
		apply: func(a *Analyzer, tokens []nodes.Token) ([][2]int, bool) {
			for i, token := range tokens {
				if token.Raw != "(" || i < 3 {
					continue
				}
				qualified, ok := qualifiedTablePosition(tokens, i-3)
				if !ok {
					continue
				}
				a.viewDatabase = qualified
				// The span covers the qualifier and its dot; the view keeps its own name.
				return [][2]int{{tokens[i-3].Pos, tokens[i-1].Pos}}, true
			}
			return nil, false
		},
		note: func(a *Analyzer) {
			a.reportParameterizedViewDatabase(a.viewDatabase)
		},
	},
}

// recoveredTarget is the relation a recovered INSERT writes into, read from the span the
// rewrite blanked.
type recoveredTarget struct {
	Database string
	Table    string
	Columns  []string
}

// insertTarget reads `INSERT INTO [db.]t [(cols)]` out of the tokens a rewrite blanked.
func insertTarget(tokens []nodes.Token) (*recoveredTarget, bool) {
	position := 0
	for position < len(tokens) && strings.EqualFold(tokens[position].Raw, "INSERT") {
		position++
	}
	for position < len(tokens) && (strings.EqualFold(tokens[position].Raw, "INTO") || strings.EqualFold(tokens[position].Raw, "TABLE")) {
		position++
	}
	if position >= len(tokens) {
		return nil, false
	}
	target := &recoveredTarget{}
	name := tokens[position]
	if !isNameToken(name) {
		return nil, false
	}
	target.Table = name.Val
	position++
	if position+1 < len(tokens) && tokens[position].Raw == "." && isNameToken(tokens[position+1]) {
		target.Database = target.Table
		target.Table = tokens[position+1].Val
		position += 2
	}
	if position >= len(tokens) || tokens[position].Raw != "(" {
		return target, target.Table != ""
	}
	for position++; position < len(tokens) && tokens[position].Raw != ")"; position++ {
		if isColumnNameToken(tokens[position]) {
			target.Columns = append(target.Columns, tokens[position].Val)
		}
	}
	return target, target.Table != ""
}

// Clause enders, by the token that starts the next clause of the same header. `(` is
// included because a materialized view's column list follows the refresh clause directly.
var materializedViewHeaderEnders = endersOf("(", "TO", "ENGINE", "AS", "SETTINGS", "DEFINER", "SQL", "POPULATE", "COMMENT")

// enders is the set of tokens that end a clause.
type enders map[string]bool

// endersOf builds a clause-ender set. A parenthesized column list ends a clause too, so
// `(` is named by its own token text rather than by a keyword.
func endersOf(tokens ...string) enders {
	set := make(enders, len(tokens))
	for _, token := range tokens {
		set[token] = true
	}
	return set
}

func (e enders) has(raw string) bool {
	if raw == "(" {
		return e["("]
	}
	return e[strings.ToUpper(raw)]
}

// clauseSpanFrom returns the byte span of the clause that starts at the given token index.
//
// The ender test runs before the grouping is counted. A clause is ended by the token that
// opens the next one, and a column list opens with the `(` it is ended by: counting the
// parenthesis first made that ender unreachable, so
// `CREATE MATERIALIZED VIEW mv REFRESH EVERY 1 MINUTE (`id` UInt64) ENGINE = …` — the text
// the server stores — blanked the column list along with the refresh clause and mapped the
// body's columns under the names the body's text implies instead of the ones the view has.
func clauseSpanFrom(tokens []nodes.Token, start int, stop enders) ([2]int, string, bool) {
	depth := 0
	for i := start; i < len(tokens); i++ {
		token := tokens[i]
		if i > start && depth == 0 && stop.has(token.Raw) {
			return [2]int{tokens[start].Pos, token.Pos}, clauseText(tokens[start:], token.Pos), true
		}
		switch token.Raw {
		case "(":
			depth++
		case ")":
			depth--
		default:
			// A keyword or a value; the ender test already answered for the clause enders.
		}
		if depth < 0 {
			return [2]int{}, "", false
		}
	}
	return [2]int{}, "", false
}

// clauseText is the text of a clause, from its first token up to the ender.
func clauseText(tokens []nodes.Token, end int) string {
	var builder strings.Builder
	for _, token := range tokens {
		if token.Pos >= end {
			break
		}
		_, _ = builder.WriteString(token.Raw)
		_ = builder.WriteByte(' ')
	}
	return builder.String()
}

// topLevelToken returns the index of the first depth-0 token spelled like keyword.
func topLevelToken(tokens []nodes.Token, keyword string) (int, bool) {
	depth := 0
	for i, token := range tokens {
		switch token.Raw {
		case "(":
			depth++
		case ")":
			depth--
		default:
			if depth == 0 && strings.EqualFold(token.Raw, keyword) {
				return i, true
			}
		}
	}
	return 0, false
}

// topLevelKeywordBefore returns the index of the first depth-0 token that spells keyword
// and is followed immediately by next, searching only before limit.
//
// The second token is what tells a clause from an identifier that happens to be spelled the
// same way: `DEFINER = user` and `SQL SECURITY …` are the access-control clauses, while
// `ORDER BY sql` and `SELECT definer` name columns. Both identifiers reach a statement's
// header (`CREATE MATERIALIZED VIEW m (sql String) ENGINE = MergeTree ORDER BY sql …` is a
// view the server creates, measured on 26.3.77.6), so a search for the bare word found one
// of them and blanked a clause that was not there.
func topLevelKeywordBefore(tokens []nodes.Token, keyword, next string, limit int) (int, bool) {
	depth := 0
	for i := 0; i < len(tokens) && i < limit; i++ {
		switch tokens[i].Raw {
		case "(":
			depth++
		case ")":
			depth--
		default:
			if depth == 0 && strings.EqualFold(tokens[i].Raw, keyword) &&
				i+1 < limit && strings.EqualFold(tokens[i+1].Raw, next) {
				return i, true
			}
		}
	}
	return 0, false
}

// topLevelCommentBefore returns the index of the depth-0 COMMENT token that is followed
// by a string literal and opens a view's COMMENT clause, searching only before limit.
//
// The string literal is what tells the clause from an identifier named `comment`, and
// the depth test keeps a column's own COMMENT inside the typed column list out of it.
func topLevelCommentBefore(tokens []nodes.Token, limit int) (int, bool) {
	depth := 0
	for i := 0; i < len(tokens) && i < limit; i++ {
		switch tokens[i].Raw {
		case "(":
			depth++
		case ")":
			depth--
		default:
			if depth == 0 && strings.EqualFold(tokens[i].Raw, "COMMENT") &&
				i+1 < limit && tokens[i+1].Type == nodes.TokString {
				return i, true
			}
		}
	}
	return 0, false
}

// bodyASPosition returns the index of the `AS` that opens a view statement's body. A view
// header states no other top-level `AS` — the body's own select-list aliases all follow it —
// so the first one at depth 0 is the body's.
func bodyASPosition(tokens []nodes.Token, from int) (int, bool) {
	depth := 0
	for i := from; i < len(tokens); i++ {
		switch tokens[i].Raw {
		case "(":
			depth++
		case ")":
			depth--
		default:
			if depth == 0 && strings.EqualFold(tokens[i].Raw, "AS") {
				return i, true
			}
		}
	}
	return 0, false
}

// tablePositions are the tokens a relation can follow in a query.
var tablePositions = map[string]bool{"FROM": true, "JOIN": true, ",": true, "(": true}

// viewKeywordPosition returns the index of the VIEW keyword that opens a CREATE or
// ATTACH statement, so a statement that merely mentions a view is not rewritten.
func viewKeywordPosition(tokens []nodes.Token) (int, bool) {
	view, _, ok := viewHeader(tokens)
	return view, ok
}

// viewHeader reports the index of the VIEW keyword that opens a CREATE or ATTACH statement
// and whether the statement declares a materialized view. Every recovery rule that blanks a
// header clause is defined only for this shape, so a statement that merely mentions the
// words is not rewritten.
//
// The spellings are the ones the server accepts: `CREATE VIEW`, `CREATE OR REPLACE VIEW`
// and `CREATE MATERIALIZED VIEW`, plus their ATTACH forms. Measured on 26.3.77.6:
// `CREATE OR REPLACE MATERIALIZED VIEW` is a syntax error, so it is not a shape to read.
func viewHeader(tokens []nodes.Token) (int, bool, bool) {
	if len(tokens) == 0 || (!strings.EqualFold(tokens[0].Raw, "CREATE") && !strings.EqualFold(tokens[0].Raw, "ATTACH")) {
		return 0, false, false
	}
	spelled := func(position int, keyword string) bool {
		return position < len(tokens) && strings.EqualFold(tokens[position].Raw, keyword)
	}
	switch {
	case spelled(1, "VIEW"):
		return 1, false, true
	case spelled(1, "MATERIALIZED") && spelled(2, "VIEW"):
		return 2, true, true
	case spelled(1, "OR") && spelled(2, "REPLACE") && spelled(3, "VIEW"):
		return 3, false, true
	default:
		return 0, false, false
	}
}

// bareNameList reads the parenthesized list of bare names that opens at the given
// token, and returns the names with the index of the closing parenthesis. A list with
// anything but a comma between two names — a type, a default — is one the grammar
// already reads, so it reports false.
func bareNameList(tokens []nodes.Token, open int) ([]string, int, bool) {
	var names []string
	for position := open + 1; position < len(tokens); {
		if !isNameToken(tokens[position]) {
			return nil, 0, false
		}
		names = append(names, tokens[position].Val)
		position++
		if position >= len(tokens) {
			return nil, 0, false
		}
		switch tokens[position].Raw {
		case ",":
			position++
		case ")":
			return names, position, true
		default:
			return nil, 0, false
		}
	}
	return nil, 0, false
}

// parenGroupEnd returns the index of the parenthesis that closes the group opening at
// open, so a rule that is looking for one kind of list can step over another.
func parenGroupEnd(tokens []nodes.Token, open int) (int, bool) {
	depth := 0
	for i := open; i < len(tokens); i++ {
		switch tokens[i].Raw {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return i, true
			}
		default:
			// A name or a value inside the group.
		}
	}
	return 0, false
}

// qualifiedTablePosition reports whether tokens[i] begins a qualified name that is followed
// by a call, and returns the qualifier it found.
func qualifiedTablePosition(tokens []nodes.Token, i int) (string, bool) {
	if i < 0 || i+2 >= len(tokens) {
		return "", false
	}
	qualifier, dot, name := tokens[i], tokens[i+1], tokens[i+2]
	if dot.Raw != "." || !isNameToken(qualifier) || !isNameToken(name) {
		return "", false
	}
	if i > 0 && !tablePositions[strings.ToUpper(tokens[i-1].Raw)] {
		return "", false
	}
	return qualifier.Val, true
}

// isNameToken reports whether the token can be one segment of an object name.
func isNameToken(token nodes.Token) bool {
	return token.Type == nodes.TokIdent || token.Type == nodes.TokQuotedIdent
}

// isColumnNameToken reports whether a token in a declared column list can name a
// column. The lexer classifies words like `id`, `date`, `order`, `key`, `source` and
// `type` as keywords, and the engine accepts any of them as a column name, so keyword
// tokens count as names; punctuation, numbers and string literals do not.
func isColumnNameToken(token nodes.Token) bool {
	return isNameToken(token) || token.IsKeyword()
}

// blanked returns a copy of the statement with every byte of the given spans replaced by a
// space, so the offsets of everything that survives still name the text it was written with.
func blanked(sql string, spans [][2]int) string {
	out := []byte(sql)
	for _, span := range spans {
		for i := span[0]; i < span[1] && i < len(out); i++ {
			out[i] = ' '
		}
	}
	return string(out)
}
