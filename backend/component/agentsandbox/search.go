package agentsandbox

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// errSearchLimit stops a search once MaxSearchMatches are collected.
var errSearchLimit = errors.New("search match limit reached")

// SearchMatch is one matching line.
type SearchMatch struct {
	// Path is the workspace-relative path of the file.
	Path string
	// Line is the 1-based line number.
	Line int
	// Text is the matching line, cut at MaxLineChars.
	Text string
}

// SearchResult is one Search answer.
type SearchResult struct {
	// Matches are ordered by path and line.
	Matches []SearchMatch
	// Truncated reports that more than MaxSearchMatches lines matched.
	Truncated bool
}

// Search runs pattern, a Go regular expression, over the text files under path
// and returns the matching lines. path may be a file or a directory; include is
// a filepath.Match glob applied to the base name ("" matches every file).
// Binary files are skipped silently.
func (w *Workspace) Search(ctx context.Context, pattern, path, include string) (SearchResult, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return SearchResult{}, fmt.Errorf("invalid search pattern: %w", err)
	}
	if err := validateInclude(include); err != nil {
		return SearchResult{}, err
	}
	// The tool schema says the search path defaults to the workspace root, so
	// an omitted path means the root here as well as in List.
	rel, err := normalizePath(path, true)
	if err != nil {
		return SearchResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return SearchResult{}, errClosed
	}
	info, err := statWorkspaceFile(w.fs, rel)
	if err != nil {
		return SearchResult{}, err
	}

	var files []string
	switch {
	case info.isFile:
		if matchInclude(include, filepath.Base(rel)) {
			files = append(files, rel)
		}
	case info.isDir:
		if err := w.collectFiles(ctx, rel, include, &files); err != nil {
			return SearchResult{}, err
		}
		slices.Sort(files)
	default:
		return SearchResult{}, NewError(ErrNotFile, filepath.ToSlash(rel), "not a regular file or directory")
	}
	return w.searchFiles(ctx, re, files)
}

// validateInclude rejects a malformed include glob before any file is read.
func validateInclude(include string) error {
	if include == "" {
		return nil
	}
	if _, err := filepath.Match(include, ""); err != nil {
		return fmt.Errorf("invalid include glob: %w", err)
	}
	return nil
}

// matchInclude applies the include glob to a base name.
func matchInclude(include, name string) bool {
	if include == "" {
		return true
	}
	matched, err := filepath.Match(include, name)
	return err == nil && matched
}

// collectFiles appends the regular files under rel that the include glob
// selects, in walk order.
func (w *Workspace) collectFiles(ctx context.Context, rel, include string, files *[]string) error {
	dirEntries, err := w.fs.readDir(rel)
	if err != nil {
		return fmt.Errorf("search %s: %w", filepath.ToSlash(rel), err)
	}
	for _, entry := range dirEntries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.isLink || strings.HasPrefix(entry.name, reservedPrefix) {
			continue
		}
		child := filepath.Join(rel, entry.name)
		if entry.isDir {
			if err := w.collectFiles(ctx, child, include, files); err != nil {
				return err
			}
			continue
		}
		if entry.isFile && matchInclude(include, entry.name) {
			*files = append(*files, child)
		}
	}
	return nil
}

// searchFiles matches each file, stopping at the match budget.
func (w *Workspace) searchFiles(ctx context.Context, re *regexp.Regexp, files []string) (SearchResult, error) {
	matches := make([]SearchMatch, 0, 16)
	for _, rel := range files {
		if err := ctx.Err(); err != nil {
			return SearchResult{}, err
		}
		if err := w.searchFile(ctx, re, rel, &matches); err != nil {
			if errors.Is(err, errSearchLimit) {
				return SearchResult{Matches: matches, Truncated: true}, nil
			}
			return SearchResult{}, err
		}
	}
	return SearchResult{Matches: matches}, nil
}

// searchFile appends rel's matching lines.
func (w *Workspace) searchFile(ctx context.Context, re *regexp.Regexp, rel string, matches *[]SearchMatch) error {
	data, err := w.fs.readFile(rel)
	if err != nil {
		// A file the search cannot read (too large, unreadable) is skipped: one
		// bad file must not fail a broad search.
		return nil //nolint:nilerr // a skipped file is not a search failure
	}
	if !isText(data) {
		return nil
	}
	for index, line := range splitLines(data) {
		if index%256 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if !re.MatchString(line) {
			continue
		}
		if len(*matches) >= MaxSearchMatches {
			return errSearchLimit
		}
		text, _ := truncateLine(line)
		*matches = append(*matches, SearchMatch{
			Path: filepath.ToSlash(rel),
			Line: index + 1,
			Text: text,
		})
	}
	return nil
}
