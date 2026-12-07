// Command gen copies the shared Doris-family analyzer traversal into the
// StarRocks package.
//
// The two analyzers differ only in their header: the omni AST and parser import
// paths, the engine they register, and a handful of hooks where the grammars
// diverge. The traversal below the sentinel in this package's source files is
// identical, so it is kept in those files and copied from them, instead of being
// maintained twice and checked for drift after the fact. Run
// `go generate ./backend/plugin/lineage/doris` after editing any traversal.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	check := flag.Bool("check", false, "report stale generated files instead of rewriting them")
	flag.Parse()

	if err := run(*check); err != nil {
		report("%v\n", err)
		os.Exit(1)
	}
}

// run writes every dialect's body, or with check set only verifies that the
// files on disk are the ones this source produces.
func run(check bool) error {
	outputs, err := Generate(".")
	if err != nil {
		return err
	}

	var stale []string
	for _, output := range outputs {
		if !check {
			if err := os.WriteFile(output.Path, output.Content, 0o644); err != nil {
				return err
			}
			continue
		}
		existing, readErr := os.ReadFile(output.Path)
		if readErr != nil || !bytes.Equal(existing, output.Content) {
			stale = append(stale, output.Path)
		}
	}
	if len(stale) > 0 {
		return fmt.Errorf("%s is stale; run go generate ./backend/plugin/lineage/doris", strings.Join(stale, ", "))
	}
	return nil
}

// report writes to stderr, failing loudly when even that does not work.
func report(format string, args ...any) {
	if _, err := fmt.Fprintf(os.Stderr, format, args...); err != nil {
		panic(err)
	}
}
