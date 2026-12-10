package doris

import (
	"slices"
	"strings"

	"github.com/bytebase/omni/doris/parser"
)

// The pinned grammar refuses four shapes the Doris engine runs. Each is rewritten
// into a statement the grammar does read, and the analysis is named after the text
// the statement was written with, so neither the edges nor the column names move.
// A rewrite that cannot keep the statement's meaning says what it dropped.
//
//   - QUALIFY is refused at the expression after it. HAVING stands in the same place
//     and the traversal treats the two identically — a row filter that may name a
//     select-list alias, recorded on the statement's rows rather than on a column —
//     so the keyword is the whole difference.
//   - A recursive CTE is refused at RECURSIVE. Dropping the keyword alone is not
//     enough: the grammar reads a CTE that refers to itself as a *relation*, so
//     `FROM c` inside c's own body would resolve to a base table named c and every
//     edge would start there. The recursive arm is dropped and the anchor arm kept,
//     because the anchor is where the rows come from, and the gap is reported.
//   - A table function whose argument is a column is refused — at the qualifier for
//     `unnest(t.arr)`, at the closing parenthesis for a bare `unnest(arr)` — because
//     the grammar reads only the property form. `LATERAL VIEW explode(<arg>) <alias>
//     AS unnest` is the same query: one row per element of the array, one column
//     named after the function, which is the name the select list already uses.
//   - `insert()` as a string function is refused because the lexer reads INSERT as a
//     statement keyword. A quoted identifier is a function call again; the rewritten
//     source is mapped back, so the backticks never reach a column name.
//
// Anything else keeps its hard failure: a rewrite that guesses is worse than an
// analyzer that says it cannot read the statement.

// replacement is one region of the statement to replace with text.
type replacement struct {
	start int
	end   int
	text  string
}

// applyReplacements rewrites sql and reports the edits that map an offset in the
// result back to the text it stands for. It reports false for ranges that overlap
// without nesting, because there is no single text those regions stand for.
//
// A range inside a range an earlier one replaces is dropped: its text is not in the
// result at all, which is what a rewrite of a region another rewrite removes means.
func applyReplacements(sql string, reps []replacement) (string, []textEdit, bool) {
	slices.SortFunc(reps, func(a, b replacement) int { return a.start - b.start })
	var b strings.Builder
	edits := make([]textEdit, 0, len(reps))
	prev := 0
	for _, r := range reps {
		if r.start < prev {
			if r.end <= prev {
				continue
			}
			return "", nil, false
		}
		_, _ = b.WriteString(sql[prev:r.start])
		start := b.Len()
		_, _ = b.WriteString(r.text)
		edits = append(edits, textEdit{
			rewrittenStart: start,
			rewrittenEnd:   b.Len(),
			originalStart:  r.start,
			originalEnd:    r.end,
		})
		prev = r.end
	}
	_, _ = b.WriteString(sql[prev:])
	return b.String(), edits, true
}

// rewriteQuery applies every rewrite that fits, and reports the statement to parse,
// the text it was written as, the edits between them, and what the rewrites could
// not keep. It reports false when nothing applies or when a shape could be rewritten
// in more than one way, which is where a guess would begin.
func rewriteQuery(sql string) (string, string, []textEdit, []gap, bool) {
	tokens, lexErrs := parser.Tokenize(sql)
	if len(lexErrs) > 0 || len(tokens) == 0 {
		return "", "", nil, nil, false
	}

	var reps []replacement
	gaps := []gap{}
	for _, rewrite := range []func(string, []parser.Token) ([]replacement, []gap, bool){
		rewriteQualify,
		rewriteRecursiveCTE,
		rewriteUnnestInFrom,
		rewriteInsertFunction,
	} {
		next, notes, ok := rewrite(sql, tokens)
		if !ok {
			return "", "", nil, nil, false
		}
		reps = append(reps, next...)
		gaps = append(gaps, notes...)
	}
	if len(reps) == 0 {
		return "", "", nil, nil, false
	}
	text, edits, ok := applyReplacements(sql, reps)
	if !ok || text == sql {
		return "", "", nil, nil, false
	}
	return text, sql, edits, gaps, true
}

// span is a token's source text.
func span(sql string, t parser.Token) string { return sql[t.Loc.Start:t.Loc.End] }

// isWord reports whether a token reads as name, whatever its kind: a keyword and an
// identifier are the same question here, because a grammar change is what turned one
// into the other.
func isWord(sql string, t parser.Token, name string) bool {
	return strings.EqualFold(span(sql, t), name)
}

// isPunct reports whether a token is the punctuation p.
func isPunct(sql string, t parser.Token, p string) bool { return span(sql, t) == p }

// matchParen returns the index of the token closing the parenthesis tokens[open]
// opens.
func matchParen(sql string, tokens []parser.Token, open int) (int, bool) {
	depth := 0
	for i := open; i < len(tokens); i++ {
		switch {
		case isPunct(sql, tokens[i], "("):
			depth++
		case isPunct(sql, tokens[i], ")"):
			depth--
			if depth == 0 {
				return i, true
			}
		default:
		}
	}
	return 0, false
}

// topLevel reports the indices of the tokens at parenthesis depth zero, which is
// where a statement's own clauses stand.
func topLevel(sql string, tokens []parser.Token) []int {
	var out []int
	depth := 0
	for i, t := range tokens {
		switch {
		case isPunct(sql, t, "("):
			depth++
			continue
		case isPunct(sql, t, ")"):
			depth--
			continue
		default:
		}
		if depth == 0 {
			out = append(out, i)
		}
	}
	return out
}

// rewriteQualify renames a QUALIFY clause to HAVING. It refuses a statement that
// writes both, because two HAVING clauses have no reading and merging them would
// change the filter the analyzer records.
func rewriteQualify(sql string, tokens []parser.Token) ([]replacement, []gap, bool) {
	qualify, having := -1, -1
	for _, i := range topLevel(sql, tokens) {
		switch {
		case isWord(sql, tokens[i], "QUALIFY"):
			if qualify >= 0 {
				return nil, nil, false
			}
			qualify = i
		case isWord(sql, tokens[i], "HAVING"):
			having = i
		default:
		}
	}
	if qualify < 0 || having >= 0 {
		return nil, nil, true
	}
	return []replacement{{start: tokens[qualify].Loc.Start, end: tokens[qualify].Loc.End, text: "HAVING"}}, nil, true
}

// rewriteRecursiveCTE drops RECURSIVE and the arm that uses it. It refuses a
// statement whose CTE list has more than one entry, because the recursive arm of the
// others would have no anchor left to keep.
func rewriteRecursiveCTE(sql string, tokens []parser.Token) ([]replacement, []gap, bool) {
	for _, with := range topLevel(sql, tokens) {
		if !isWord(sql, tokens[with], "WITH") {
			continue
		}
		recursive := with + 1
		if recursive >= len(tokens) || !isWord(sql, tokens[recursive], "RECURSIVE") {
			return nil, nil, true // a WITH clause that is not recursive
		}
		// WITH RECURSIVE name [ (column list) ] AS ( body )
		k := recursive + 1 // the CTE's name
		if k >= len(tokens) {
			return nil, nil, false
		}
		name := span(sql, tokens[k])
		k++
		if k < len(tokens) && isPunct(sql, tokens[k], "(") {
			listEnd, ok := matchParen(sql, tokens, k)
			if !ok {
				return nil, nil, false
			}
			k = listEnd + 1
		}
		if k+1 >= len(tokens) || !isWord(sql, tokens[k], "AS") || !isPunct(sql, tokens[k+1], "(") {
			return nil, nil, false
		}
		open := k + 1
		bodyEnd, ok := matchParen(sql, tokens, open)
		if !ok {
			return nil, nil, false
		}
		// One CTE only: a second entry after the body is a second WITH clause this
		// rewrite does not look at.
		if bodyEnd+1 < len(tokens) && isPunct(sql, tokens[bodyEnd+1], ",") {
			return nil, nil, false
		}
		reps := []replacement{{start: tokens[recursive].Loc.Start, end: tokens[recursive].Loc.End, text: ""}}
		var gaps []gap
		// The arm joined to the anchor by UNION ALL is the recursive one.
		depth := 0
	scan:
		for i := open + 1; i < bodyEnd; i++ {
			switch {
			case isPunct(sql, tokens[i], "("):
				depth++
			case isPunct(sql, tokens[i], ")"):
				depth--
			case depth == 0 && isWord(sql, tokens[i], "UNION") && i+1 < bodyEnd && isWord(sql, tokens[i+1], "ALL"):
				if referencesIdentifier(sql, tokens[i+2:bodyEnd], name) {
					reps = append(reps, replacement{start: tokens[i].Loc.Start, end: tokens[bodyEnd].Loc.Start, text: ""})
					gaps = append(gaps, gap{
						subject: "a recursive CTE's recursive arm",
						detail:  "Doris runs a recursive CTE, which the pinned grammar cannot read; the anchor term's sources are recorded and the arm that recurses is not",
					})
					// Everything after this UNION ALL is inside the arm dropped above, so no
					// later arm is left to look at: dropping it twice would ask the text for
					// two ranges over one region.
					break scan
				}
			default:
			}
		}
		return reps, gaps, true
	}
	return nil, nil, true
}

// referencesIdentifier reports whether the tokens name the identifier given.
func referencesIdentifier(sql string, tokens []parser.Token, identifier string) bool {
	for _, t := range tokens {
		if isWord(sql, t, identifier) {
			return true
		}
	}
	return false
}

// rewriteUnnestInFrom turns `, unnest(<arg>) AS <alias>` in the FROM clause into
// `LATERAL VIEW explode(<arg>) <alias> AS unnest`. It refuses a table function
// anywhere else — joined with ON, in a select list, or without an alias to carry
// the column name — because only the FROM form has the same meaning as a lateral
// view.
func rewriteUnnestInFrom(sql string, tokens []parser.Token) ([]replacement, []gap, bool) {
	from, end := -1, len(tokens)
	for _, i := range topLevel(sql, tokens) {
		if from < 0 {
			if isWord(sql, tokens[i], "FROM") {
				from = i
			}
			continue
		}
		if isClauseKeyword(sql, tokens[i]) {
			end = i
			break
		}
	}
	if from < 0 {
		return nil, nil, true
	}
	for i := from; i+2 < end; i++ {
		if !isPunct(sql, tokens[i], ",") || !isWord(sql, tokens[i+1], "UNNEST") || !isPunct(sql, tokens[i+2], "(") {
			continue
		}
		parenEnd, ok := matchParen(sql, tokens, i+2)
		if !ok {
			return nil, nil, false
		}
		// `AS alias` or a bare alias; anything else has no name to give the column.
		k := parenEnd + 1
		if k < len(tokens) && isWord(sql, tokens[k], "AS") {
			k++
		}
		if k >= len(tokens) {
			return nil, nil, false
		}
		alias := tokens[k]
		after := k + 1
		if after < len(tokens) && !isPunct(sql, tokens[after], ",") && !isClauseKeyword(sql, tokens[after]) {
			return nil, nil, false
		}
		arg := strings.TrimSpace(sql[tokens[i+2].Loc.End:tokens[parenEnd].Loc.Start])
		if arg == "" || strings.ContainsAny(arg, "()") {
			return nil, nil, false
		}
		text := " LATERAL VIEW explode(" + arg + ") " + span(sql, alias) + " AS unnest"
		return []replacement{{start: tokens[i].Loc.Start, end: alias.Loc.End, text: text}}, nil, true
	}
	return nil, nil, true
}

// isClauseKeyword reports whether a token starts a clause that ends a FROM clause.
// The tokenizer's end-of-input token ends it too.
func isClauseKeyword(sql string, t parser.Token) bool {
	switch strings.ToUpper(span(sql, t)) {
	case "", "WHERE", "GROUP", "HAVING", "QUALIFY", "ORDER", "LIMIT", "UNION", "EXCEPT", "INTERSECT", "WINDOW", "DISTRIBUTE", "SORT", "INTO", "LATERAL", "JOIN", "INNER", "LEFT", "RIGHT", "FULL", "CROSS", "NATURAL", "ON", "USING":
		return true
	default:
		return false
	}
}

// rewriteInsertFunction quotes a function call whose name the lexer reads as a
// statement keyword. A call is the only place INSERT is followed by a parenthesis in
// an expression, so a statement's own `INSERT INTO`/`INSERT OVERWRITE` is left alone.
func rewriteInsertFunction(sql string, tokens []parser.Token) ([]replacement, []gap, bool) {
	var reps []replacement
	for i := 0; i+1 < len(tokens); i++ {
		if !isWord(sql, tokens[i], "INSERT") || !isPunct(sql, tokens[i+1], "(") {
			continue
		}
		reps = append(reps,
			replacement{start: tokens[i].Loc.Start, end: tokens[i].Loc.Start, text: "`"},
			replacement{start: tokens[i].Loc.End, end: tokens[i].Loc.End, text: "`"},
		)
	}
	return reps, nil, true
}
