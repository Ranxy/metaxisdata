package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Sentinel is the line that separates a dialect header from the traversal the
// whole family shares. It must appear exactly once in every source file, on a
// line of its own.
const Sentinel = "// == DORIS-FAMILY SHARED BODY =="

const (
	// headerFile is the per-dialect header a sibling keeps beside the bodies.
	headerFile = "dialect.go"
	// generator is the command name a stale file's message points at.
	generator = "go generate ./backend/plugin/lineage/doris"
)

// sourceFile is one editable copy of the shared traversal and the name its body
// is written under in a sibling package.
type sourceFile struct {
	source    string
	generated string
}

// sources are the canonical files, in the order their declarations appear in the
// package. Each one carries its own sentinel and becomes one generated file per
// dialect, so a body's review stays next to the file it belongs to.
var sources = []sourceFile{
	{source: "analyzer.go", generated: "analyzer_body_gen.go"},
	{source: "expr.go", generated: "expr_body_gen.go"},
	{source: "predicate.go", generated: "predicate_body_gen.go"},
	{source: "rawsql.go", generated: "rawsql_body_gen.go"},
	{source: "viewbody.go", generated: "viewbody_body_gen.go"},
}

// dialect is one sibling package that consumes the shared bodies.
type dialect struct {
	// name is the package clause and the directory the bodies are written to.
	name string
	// astPath and parserPath are this dialect's omni packages. The bodies reach
	// them through the fixed aliases nodes and parser, which is why the import
	// block cannot be derived by a general tool.
	astPath    string
	parserPath string
}

var dialects = []dialect{
	{name: "starrocks", astPath: "github.com/bytebase/omni/starrocks/ast", parserPath: "github.com/bytebase/omni/starrocks/parser"},
}

// importSpec is one import a body may need.
type importSpec struct {
	alias string
	path  string
}

// importGroups are the imports the shared bodies draw on, grouped the way Go code
// in this repository is written: standard library, third party, this repository,
// then the dialect's own parser. An import is emitted only when the body it is
// rendered for actually names its alias.
var importGroups = [][]importSpec{
	{
		{alias: "context", path: "context"},
		{alias: "fmt", path: "fmt"},
		{alias: "reflect", path: "reflect"},
		{alias: "slices", path: "slices"},
		{alias: "strings", path: "strings"},
	},
	{
		{alias: "errors", path: "github.com/pkg/errors"},
	},
	{
		{alias: "storepb", path: "github.com/Ranxy/metaxisdata/backend/generated-go/store"},
		{alias: "lineage", path: "github.com/Ranxy/metaxisdata/backend/plugin/lineage"},
		{alias: "algorithm", path: "github.com/Ranxy/metaxisdata/backend/plugin/lineage/algorithm"},
		{alias: "catalog", path: "github.com/Ranxy/metaxisdata/backend/plugin/lineage/catalog"},
		{alias: "model", path: "github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"},
		{alias: "scope", path: "github.com/Ranxy/metaxisdata/backend/plugin/lineage/scope"},
	},
}

// seamIdentifiers are the names the shared bodies take from the per-dialect
// header: the registration constant and the hooks where the two grammars
// diverge. Generation checks them in both directions, so a variation point that
// nobody hooked out fails here rather than somewhere in a generated file.
var seamIdentifiers = []string{
	"registeredEngine",
	"newRootScope",
	"recoverParseError",
	"groupedQuery",
	"insertTargetColumns",
	"insertWithClause",
	"updateWithClause",
	"deleteWithClause",
	"setOpWithClause",
	"ctasColumnNames",
	"processTableRef",
	"processOtherTableExpr",
	"processOtherStatement",
	"collectColumnSources",
	"groupByKeys",
	"withRecursive",
	"dialectBinaryOperatorName",
	"rewriteQuery",
	"adoptRewriteDetail",
}

// Output is one generated file, at a path relative to the working directory.
type Output struct {
	Path    string
	Content []byte
}

// Split returns the shared body of one family source file: everything below the
// sentinel, without the blank line that separates the two. The sentinel must
// appear exactly once, as a line of its own, and the body must not be empty.
func Split(src []byte, file string) ([]byte, error) {
	marker := "\n" + Sentinel + "\n"
	if strings.Count(string(src), marker) != 1 {
		return nil, fmt.Errorf("%s must contain %q exactly once, on a line of its own", file, Sentinel)
	}
	index := strings.Index(string(src), marker)
	body := bytes.TrimPrefix(src[index+len(marker):], []byte("\n"))
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, fmt.Errorf("%s has nothing below the sentinel", file)
	}
	return body, nil
}

// Generate renders every dialect's bodies from the source files in sourceDir,
// which is the canonical package directory.
func Generate(sourceDir string) ([]Output, error) {
	referenced := map[string]bool{}
	bodies := make([]struct {
		source sourceFile
		body   []byte
	}, 0, len(sources))
	for _, source := range sources {
		src, err := os.ReadFile(filepath.Join(sourceDir, source.source))
		if err != nil {
			return nil, err
		}
		body, err := Split(src, source.source)
		if err != nil {
			return nil, err
		}
		names, err := identifiers(body)
		if err != nil {
			return nil, err
		}
		for name := range names {
			referenced[name] = true
		}
		bodies = append(bodies, struct {
			source sourceFile
			body   []byte
		}{source: source, body: body})
	}

	outputs := make([]Output, 0, len(dialects)*len(sources))
	for _, d := range dialects {
		dir := filepath.Join(sourceDir, "..", d.name)
		if err := checkSeam(dir, referenced); err != nil {
			return nil, err
		}
		for _, b := range bodies {
			content, err := Render(d, b.source, b.body)
			if err != nil {
				return nil, err
			}
			outputs = append(outputs, Output{Path: filepath.Join(dir, b.source.generated), Content: content})
		}
	}
	return outputs, nil
}

// Render returns the complete generated file for one dialect and one source
// file: the generated marker, the package clause, the imports the body uses and
// the body itself, unchanged.
func Render(d dialect, source sourceFile, body []byte) ([]byte, error) {
	selectors, err := selectorNames(body)
	if err != nil {
		return nil, err
	}
	groups := make([][]importSpec, 0, len(importGroups)+1)
	groups = append(groups, importGroups...)
	groups = append(groups, []importSpec{
		{alias: "nodes", path: d.astPath},
		{alias: "parser", path: d.parserPath},
	})

	var b bytes.Buffer
	write := func(s string) {
		if _, err := b.WriteString(s); err != nil {
			panic(err)
		}
	}
	printf := func(format string, args ...any) {
		if _, err := fmt.Fprintf(&b, format, args...); err != nil {
			panic(err)
		}
	}

	write("// Code generated by go generate ./backend/plugin/lineage/doris; DO NOT EDIT.\n\n")
	printf("// This file is the shared Doris-family traversal of %s, copied from\n", source.source)
	printf("// backend/plugin/lineage/doris/%s. Edit it there.\n\n", source.source)
	printf("package %s\n\nimport (\n", d.name)

	emitted := 0
	for _, group := range groups {
		written := 0
		for _, spec := range group {
			if !selectors[spec.alias] {
				continue
			}
			if written == 0 && emitted > 0 {
				write("\n")
			}
			emitted++
			written++
			if spec.alias == path.Base(spec.path) {
				printf("\t%q\n", spec.path)
				continue
			}
			printf("\t%s %q\n", spec.alias, spec.path)
		}
	}
	write(")\n\n")
	if _, err := b.Write(body); err != nil {
		panic(err)
	}

	formatted, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("format the %s body of %s: %w", d.name, source.source, err)
	}
	return formatted, nil
}

// checkSeam fails when a dialect header does not declare every seam identifier,
// or when the shared bodies no longer use one of them.
func checkSeam(dir string, referenced map[string]bool) error {
	declared, err := declarations(filepath.Join(dir, headerFile))
	if err != nil {
		return err
	}
	for _, name := range seamIdentifiers {
		if !declared[name] {
			return fmt.Errorf("%s/%s does not declare %s; the shared bodies need it", dir, headerFile, name)
		}
		if !referenced[name] {
			return fmt.Errorf("the shared bodies no longer use %s, so %s/%s should drop it", name, dir, headerFile)
		}
	}
	return nil
}

// parseBody parses a shared body as the body of a file, which is enough to tell
// how it is written without resolving anything.
func parseBody(body []byte) (*ast.File, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "body", "package generated\n\n"+string(body), parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("parse the shared body: %w", err)
	}
	return file, nil
}

// selectorNames returns the package-level names the body qualifies, which is what
// decides the generated import block.
func selectorNames(body []byte) (map[string]bool, error) {
	file, err := parseBody(body)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if ident, ok := selector.X.(*ast.Ident); ok {
			names[ident.Name] = true
		}
		return true
	})
	return names, nil
}

// identifiers returns every identifier the body names, including the ones it
// takes from the dialect header.
func identifiers(body []byte) (map[string]bool, error) {
	file, err := parseBody(body)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		if ident, ok := node.(*ast.Ident); ok {
			names[ident.Name] = true
		}
		return true
	})
	return names, nil
}

// declarations returns the top-level names a Go file declares.
func declarations(file string) (map[string]bool, error) {
	parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, decl := range parsed.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok {
			names[fn.Name.Name] = true
			continue
		}
		genDecl, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range genDecl.Specs {
			if typeSpec, ok := spec.(*ast.TypeSpec); ok {
				names[typeSpec.Name.Name] = true
			}
			if valueSpec, ok := spec.(*ast.ValueSpec); ok {
				for _, name := range valueSpec.Names {
					names[name.Name] = true
				}
			}
		}
	}
	return names, nil
}
