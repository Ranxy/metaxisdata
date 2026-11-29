package agentsandbox

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// Edit replaces oldString with newString in a text file. Without replaceAll,
// oldString must occur exactly once. A failed edit leaves the file untouched.
func (w *Workspace) Edit(ctx context.Context, path, oldString, newString string, replaceAll bool) (WriteResult, error) {
	rel, err := normalizePath(path, false)
	if err != nil {
		return WriteResult{}, err
	}
	if oldString == "" {
		return WriteResult{}, NewError(ErrNoMatch, filepath.ToSlash(rel), "old string is empty")
	}
	if len(oldString)+len(newString) > MaxWriteBytes {
		return WriteResult{}, NewError(ErrTooLarge, filepath.ToSlash(rel),
			fmt.Sprintf("edit input is %d bytes, write limit %d", len(oldString)+len(newString), MaxWriteBytes))
	}
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return WriteResult{}, errClosed
	}
	info, err := statWorkspaceFile(w.fs, rel)
	if err != nil {
		return WriteResult{}, err
	}
	if !info.isFile {
		return WriteResult{}, NewError(ErrNotFile, filepath.ToSlash(rel), "not a regular file")
	}
	if info.size > MaxFileBytes {
		return WriteResult{}, NewError(ErrTooLarge, filepath.ToSlash(rel),
			fmt.Sprintf("file is %d bytes, limit %d", info.size, MaxFileBytes))
	}
	data, err := w.fs.readFile(rel)
	if err != nil {
		return WriteResult{}, err
	}
	if !isText(data) {
		return WriteResult{}, NewError(ErrBinary, filepath.ToSlash(rel), "file is not UTF-8 text")
	}
	content := string(data)
	occurrences := strings.Count(content, oldString)
	if occurrences == 0 {
		return WriteResult{}, NewError(ErrNoMatch, filepath.ToSlash(rel), "old string not found")
	}
	if occurrences > 1 && !replaceAll {
		return WriteResult{}, NewError(ErrAmbiguous, filepath.ToSlash(rel),
			fmt.Sprintf("old string occurs %d times", occurrences))
	}
	// Bound the result before allocating it: ReplaceAll multiplies the growth by
	// every occurrence, so a small edit over a 256 KiB file can otherwise build
	// gigabytes before the size check rejects it.
	predicted := int64(len(content)) + int64(occurrences)*int64(len(newString)-len(oldString))
	if predicted > MaxFileBytes {
		return WriteResult{}, NewError(ErrTooLarge, filepath.ToSlash(rel),
			fmt.Sprintf("edited file would be %d bytes, file limit %d", predicted, MaxFileBytes))
	}
	used := w.usage()
	if used.bytes-info.size+predicted > MaxWorkspaceBytes {
		return WriteResult{}, NewError(ErrQuota, filepath.ToSlash(rel),
			fmt.Sprintf("workspace uses %d bytes, limit %d", used.bytes, MaxWorkspaceBytes))
	}
	// Without replaceAll, occurrences was checked to be exactly one above, so
	// replacing every occurrence is the same as replacing that one.
	replaced := strings.ReplaceAll(content, oldString, newString)
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	if err := w.fs.writeFile(rel, []byte(replaced)); err != nil {
		return WriteResult{}, err
	}
	return WriteResult{Path: filepath.ToSlash(rel), Created: false, Bytes: len(replaced)}, nil
}
