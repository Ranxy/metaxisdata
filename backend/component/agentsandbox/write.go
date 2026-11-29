package agentsandbox

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
)

// WriteResult is one Write or Edit answer.
type WriteResult struct {
	// Path is the workspace-relative path that was written.
	Path string
	// Created reports that Write created a new file rather than replacing one.
	Created bool
	// Bytes is the size of the file after the operation.
	Bytes int
}

// Write replaces path with content, creating any missing parent directories.
// The content becomes visible atomically: a failed write leaves the previous
// file untouched and no temporary file behind.
func (w *Workspace) Write(ctx context.Context, path string, content []byte) (WriteResult, error) {
	rel, err := normalizePath(path, false)
	if err != nil {
		return WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	if len(content) > MaxWriteBytes {
		return WriteResult{}, NewError(ErrTooLarge, filepath.ToSlash(rel),
			fmt.Sprintf("content is %d bytes, write limit %d", len(content), MaxWriteBytes))
	}
	if len(content) > MaxFileBytes {
		return WriteResult{}, NewError(ErrTooLarge, filepath.ToSlash(rel),
			fmt.Sprintf("content is %d bytes, file limit %d", len(content), MaxFileBytes))
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return WriteResult{}, errClosed
	}

	info, statErr := w.fs.stat(rel)
	created := statErr != nil && isNotExist(statErr)
	if statErr != nil && !created {
		return WriteResult{}, statErr
	}
	if !created && info.isDir {
		return WriteResult{}, NewError(ErrNotFile, filepath.ToSlash(rel), "is a directory")
	}
	if err := w.checkWriteQuota(rel, len(content), created, info); err != nil {
		return WriteResult{}, err
	}
	if parent := filepath.Dir(rel); parent != "." {
		if err := w.fs.mkdirAll(parent); err != nil {
			return WriteResult{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	if err := w.fs.writeFile(rel, content); err != nil {
		return WriteResult{}, err
	}
	return WriteResult{Path: filepath.ToSlash(rel), Created: created, Bytes: len(content)}, nil
}

// checkWriteQuota rejects a write that would push the workspace past a budget.
// created reports that rel does not exist as a file yet; info is the existing
// entry when it does.
func (w *Workspace) checkWriteQuota(rel string, size int, created bool, info entryInfo) error {
	used := w.usage()
	byteDelta := int64(size)
	fileDelta := 1
	if !created && info.isFile {
		byteDelta -= info.size
		fileDelta = 0
	}
	if used.files+fileDelta > MaxFiles {
		return NewError(ErrQuota, filepath.ToSlash(rel),
			fmt.Sprintf("workspace holds %d files, limit %d", used.files, MaxFiles))
	}
	if used.bytes+byteDelta > MaxWorkspaceBytes {
		return NewError(ErrQuota, filepath.ToSlash(rel),
			fmt.Sprintf("workspace uses %d bytes, limit %d", used.bytes, MaxWorkspaceBytes))
	}
	return nil
}

// isNotExist reports whether err says the path does not exist; a path whose
// parent is a file has no entry either way.
func isNotExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist)
}
