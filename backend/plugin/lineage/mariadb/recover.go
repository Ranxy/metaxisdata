package mariadb

import (
	"strings"

	"github.com/bytebase/omni/mariadb/parser"
)

// This file recovers the one shape MariaDB runs that omni's MariaDB grammar refuses:
// a leading WITH clause standing before UPDATE or DELETE. The grammar reads the clause
// only before a query, so the statement fails to parse even though the clause's CTEs
// are the sources half its edges come from.
//
// The recovery never moves a byte. The clause is blanked out to parse the DML on its
// own, and the DML is blanked out to parse the clause on its own, so every offset of
// the statement keeps naming the text it was written with. That matters because this
// analyzer reconstructs expression text by slicing the statement at its AST's
// offsets: a rewrite that shifted them would name columns after text the statement
// does not hold.
//
// A WITH clause before INSERT or REPLACE is refused by MariaDB itself, so nothing is
// recovered for those.

// leadingWithEnd returns the offset the DML of a statement with a leading WITH clause
// starts at, or false when the statement is not one of those. It is the first UPDATE or
// DELETE standing outside every CTE body: inside a body the tokens are parenthesized,
// and above them the clause only names CTEs and separates them.
func leadingWithEnd(sql string, tokens []parser.Token) (int, bool) {
	if !hasLeadingWith(sql) {
		return 0, false
	}
	depth := 0
	for _, token := range tokens {
		text := tokenText(sql, token)
		switch {
		case text == "(":
			depth++
		case text == ")":
			if depth > 0 {
				depth--
			}
		case depth == 0 && (strings.EqualFold(text, "UPDATE") || strings.EqualFold(text, "DELETE")):
			return token.Loc, true
		default:
		}
	}
	return 0, false
}

// blankOut replaces sql[from:to] with spaces of the same length, which removes tokens
// from the statement without moving any byte around them.
func blankOut(sql string, from, to int) string {
	if from >= to {
		return sql
	}
	return sql[:from] + strings.Repeat(" ", to-from) + sql[to:]
}

// tokenText is a token's source text.
func tokenText(sql string, token parser.Token) string {
	if token.Loc < 0 || token.End > len(sql) || token.Loc > token.End {
		return ""
	}
	return sql[token.Loc:token.End]
}
