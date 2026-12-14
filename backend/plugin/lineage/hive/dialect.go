package hive

import (
	"strings"

	hiveparser "github.com/bytebase/omni/hive/parser"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
)

// Registration binds Hive to the analyzer this package provides. The process
// assembles the registered engines where it is built, so this package does not
// register itself into package state.
//
// FoldIdentifierNames is false, and the parser is why: Hive folds an unquoted
// identifier to lower case and keeps a backtick-quoted one exactly as written, and
// the parser applies that fold as it reads the tokens. The names this analyzer
// reports are therefore already the names the engine binds, and comparing them byte
// for byte is what the registry's own names need — a stored view definition is the
// expanded query, whose identifiers are all quoted and carry their exact case.
func Registration() lineage.EngineRegistration {
	return lineage.EngineRegistration{
		Engine:  storepb.Engine_HIVE,
		Analyze: Analyze,
		Split:   SplitStatements,
	}
}

// SplitStatements splits a HiveQL script at its top-level semicolons. The pinned
// grammar's own splitter already knows that a semicolon inside a string literal, a
// quoted identifier or a comment does not divide statements; the segments that carry
// no statement are dropped.
//
// The terminator is dropped as well. This grammar's splitter keeps it inside the
// segment text, unlike the one the Doris analyzer uses, which stops before it, and
// the statements handed to an analyzer must not carry it: each analyzer is defined
// for exactly one statement and a trailing semicolon is a parse error.
func SplitStatements(sql string) []string {
	segments := hiveparser.Split(sql)
	statements := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment.Empty() {
			continue
		}
		statements = append(statements, strings.TrimSuffix(segment.Text, ";"))
	}
	return statements
}
