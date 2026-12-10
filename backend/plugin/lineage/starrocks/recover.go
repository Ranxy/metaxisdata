package starrocks

import (
	"encoding/hex"
	"strings"

	"github.com/bytebase/omni/starrocks/parser"
)

// This file recovers the one shape StarRocks runs that omni's StarRocks grammar
// refuses: a star carrying an `EXCEPT (...)` list. The pinned parser reads the
// keyword after a `*` as the EXCEPT set operator, so the statement does not parse
// as written, even though the AST has a SelectItem.ExceptColumns field for exactly
// this list.
//
// The list is replaced by a comment carrying it, and its columns are put back on the
// star the parser builds. Only the list's own bytes are replaced, so every other byte
// stays where the statement wrote it and an expression is still named after the text
// the query holds. A comment rather than a cut is what lets a list inside a query body
// omni exposes only as text — a derived table, a view body — survive: that body is
// parsed again from the rewritten statement, and the comment is still there for the
// parse that finally has the star in a tree.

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

// starExceptMarker opens the comment a replaced list becomes.
const starExceptMarker = "/*@star-except:"

// encodeStarExcept writes a list's columns into the comment that replaces it. Hex keeps
// an identifier from ending the comment or from being read as anything else.
func encodeStarExcept(names []string) string {
	var b strings.Builder
	for i, name := range names {
		if i > 0 {
			_ = b.WriteByte(',')
		}
		_, _ = b.WriteString(hex.EncodeToString([]byte(name)))
	}
	return b.String()
}

// starExclusionAfter reads the columns the marker comment at at names, or reports that
// there is none there. at is where the star ended.
func starExclusionAfter(text string, at int) ([]string, bool) {
	if at < 0 || at > len(text) {
		return nil, false
	}
	rest := strings.TrimLeft(text[at:], " \t\r\n")
	rest, ok := strings.CutPrefix(rest, starExceptMarker)
	if !ok {
		return nil, false
	}
	end := strings.Index(rest, "*/")
	if end < 0 {
		return nil, false
	}
	fields := strings.Split(rest[:end], ",")
	names := make([]string, 0, len(fields))
	for _, field := range fields {
		name, err := hex.DecodeString(strings.TrimSpace(field))
		if err != nil || len(name) == 0 {
			return nil, false
		}
		names = append(names, string(name))
	}
	return names, true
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
