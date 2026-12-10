package starrocks

import (
	"strings"

	"github.com/bytebase/omni/starrocks/parser"
)

// This file recovers the one shape StarRocks runs that omni's StarRocks grammar
// refuses: a star carrying an `EXCEPT (...)` list. The pinned parser reads the
// keyword after a `*` as the EXCEPT set operator, so the statement does not parse
// as written, even though the AST has a SelectItem.ExceptColumns field for exactly
// this list.
//
// The list is cut out of the text and its columns are put back on the star the
// parser builds. Cutting only the list keeps every other byte where the statement
// wrote it, so an expression is still named after the text the query holds.

// starExcept is the byte range one star's `EXCEPT (...)` list occupies.
type starExcept struct {
	start int
	end   int
}

// starExcepts returns the ranges of the `EXCEPT (...)` lists stars carry, in source
// order. A list belongs to a star only when it follows the `*` directly; an EXCEPT
// anywhere else is the set operator and is the parser's to read.
func starExcepts(sql string, tokens []parser.Token) []starExcept {
	lists := make([]starExcept, 0, 4)
	for i := 0; i+2 < len(tokens); i++ {
		if tokenText(sql, tokens[i]) != "*" ||
			!strings.EqualFold(tokenText(sql, tokens[i+1]), "EXCEPT") ||
			tokenText(sql, tokens[i+2]) != "(" {
			continue
		}
		closing, ok := matchingParen(sql, tokens, i+2)
		if !ok {
			continue
		}
		lists = append(lists, starExcept{start: tokens[i].Loc.End, end: tokens[closing].Loc.End})
	}
	return lists
}

// starExceptColumns parses the columns one `EXCEPT (...)` list names. text starts
// right after the star the list belongs to.
func starExceptColumns(text string) ([]string, bool) {
	rest := strings.TrimSpace(text)
	if len(rest) < len("EXCEPT") || !strings.EqualFold(rest[:len("EXCEPT")], "EXCEPT") {
		return nil, false
	}
	rest = strings.TrimSpace(rest[len("EXCEPT"):])
	if !strings.HasPrefix(rest, "(") || !strings.HasSuffix(rest, ")") {
		return nil, false
	}
	fields := strings.Split(rest[1:len(rest)-1], ",")
	names := make([]string, 0, len(fields))
	for _, field := range fields {
		name, ok := starColumnName(field)
		if !ok {
			return nil, false
		}
		names = append(names, name)
	}
	return names, true
}

// starColumnName reads one name out of an EXCEPT list. Anything that is not a plain
// identifier — a subquery, an expression, an alias — is not a column the list can
// exclude, so the list is refused rather than read as something it is not.
func starColumnName(field string) (string, bool) {
	name := strings.TrimSpace(field)
	if quoted, ok := strings.CutPrefix(name, "`"); ok {
		unquoted, closed := strings.CutSuffix(quoted, "`")
		if !closed || unquoted == "" || strings.Contains(unquoted, "`") {
			return "", false
		}
		return unquoted, true
	}
	if name == "" {
		return "", false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '$':
		default:
			return "", false
		}
	}
	return name, true
}

// tokenText is a token's source text.
func tokenText(sql string, t parser.Token) string {
	if t.Loc.Start < 0 || t.Loc.End > len(sql) || t.Loc.Start > t.Loc.End {
		return ""
	}
	return sql[t.Loc.Start:t.Loc.End]
}

// matchingParen returns the index of the token closing the parenthesis tokens[open]
// opens.
func matchingParen(sql string, tokens []parser.Token, open int) (int, bool) {
	depth := 0
	for i := open; i < len(tokens); i++ {
		switch tokenText(sql, tokens[i]) {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return i, true
			}
		default:
		}
	}
	return 0, false
}
