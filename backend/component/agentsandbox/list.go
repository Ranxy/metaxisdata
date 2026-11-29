package agentsandbox

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// ListEntry is one workspace path reported by List.
type ListEntry struct {
	// Path is the workspace-relative path, slash-separated.
	Path string
	// IsDir reports whether the entry is a directory.
	IsDir bool
	// Size is the byte size of a file; it is zero for a directory.
	Size int64
}

// ListResult is one List answer.
type ListResult struct {
	// Entries are sorted by Path.
	Entries []ListEntry
	// Truncated reports that entries beyond MaxListEntries were dropped.
	Truncated bool
}

// List reports the entries under path, sorted by path. The reserved .tmp area
// and every symlink are hidden: a listed entry is always readable by the other
// tools.
func (w *Workspace) List(ctx context.Context, path string, recursive bool) (ListResult, error) {
	rel, err := normalizePath(path, true)
	if err != nil {
		return ListResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return ListResult{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return ListResult{}, errClosed
	}
	info, err := statWorkspaceFile(w.fs, rel)
	if err != nil {
		return ListResult{}, err
	}
	if !info.isDir {
		return ListResult{}, NewError(ErrNotDir, filepath.ToSlash(rel), "not a directory")
	}

	entries := make([]ListEntry, 0, 16)
	if recursive {
		if err := w.walkEntries(ctx, rel, &entries); err != nil {
			return ListResult{}, err
		}
	} else {
		children, err := w.readEntries(ctx, rel)
		if err != nil {
			return ListResult{}, err
		}
		entries = append(entries, children...)
	}
	slices.SortFunc(entries, func(left, right ListEntry) int {
		return cmp.Compare(left.Path, right.Path)
	})
	truncated := len(entries) > MaxListEntries
	if truncated {
		entries = entries[:MaxListEntries]
	}
	return ListResult{Entries: entries, Truncated: truncated}, nil
}

// walkEntries appends rel's children and, recursively, their children.
func (w *Workspace) walkEntries(ctx context.Context, rel string, entries *[]ListEntry) error {
	children, err := w.readEntries(ctx, rel)
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := ctx.Err(); err != nil {
			return err
		}
		*entries = append(*entries, child)
		if !child.IsDir {
			continue
		}
		if err := w.walkEntries(ctx, filepath.FromSlash(child.Path), entries); err != nil {
			return err
		}
	}
	return nil
}

// readEntries reads one directory level and drops the entries no tool may name.
func (w *Workspace) readEntries(ctx context.Context, rel string) ([]ListEntry, error) {
	dirEntries, err := w.fs.readDir(rel)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", filepath.ToSlash(rel), err)
	}
	entries := make([]ListEntry, 0, len(dirEntries))
	for _, entry := range dirEntries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entry.isLink || strings.HasPrefix(entry.name, reservedPrefix) {
			continue
		}
		if !entry.isDir && !entry.isFile {
			continue
		}
		var size int64
		if !entry.isDir {
			size = entry.size
		}
		entries = append(entries, ListEntry{
			Path:  filepath.ToSlash(filepath.Join(rel, entry.name)),
			IsDir: entry.isDir,
			Size:  size,
		})
	}
	return entries, nil
}
