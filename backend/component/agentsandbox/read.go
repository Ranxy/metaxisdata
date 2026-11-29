package agentsandbox

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// ReadResult is one Read window.
type ReadResult struct {
	// Path is the workspace-relative path that was read.
	Path string
	// StartLine is the 1-based line the caller asked for.
	StartLine int
	// EndLine is the last line returned; it is zero when nothing was returned.
	EndLine int
	// TotalLines is the number of lines in the whole file.
	TotalLines int
	// Content is the returned window with lines joined by "\n" and no line
	// numbers.
	Content string
	// Truncated reports that the file has lines after EndLine.
	Truncated bool
	// LineTruncated reports that at least one returned line was cut at
	// MaxLineChars.
	LineTruncated bool
}

// Read returns a window of a text file. offset is the 1-based first line;
// offset < 1 means line 1 and limit < 1 (or above MaxReadLines) means
// MaxReadLines. The window stops at MaxReadBytes as well, always on a line
// boundary.
func (w *Workspace) Read(ctx context.Context, path string, offset, limit int) (ReadResult, error) {
	rel, err := normalizePath(path, false)
	if err != nil {
		return ReadResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return ReadResult{}, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return ReadResult{}, errClosed
	}
	info, err := statWorkspaceFile(w.fs, rel)
	if err != nil {
		return ReadResult{}, err
	}
	if !info.isFile {
		return ReadResult{}, NewError(ErrNotFile, filepath.ToSlash(rel), "not a regular file")
	}
	if info.size > MaxFileBytes {
		return ReadResult{}, NewError(ErrTooLarge, filepath.ToSlash(rel),
			fmt.Sprintf("file is %d bytes, limit %d", info.size, MaxFileBytes))
	}
	data, err := w.fs.readFile(rel)
	if err != nil {
		return ReadResult{}, err
	}
	if !isText(data) {
		return ReadResult{}, NewError(ErrBinary, filepath.ToSlash(rel), "file is not UTF-8 text")
	}
	return readWindow(ctx, rel, data, offset, limit)
}

// readWindow projects a file's lines onto the requested window.
func readWindow(ctx context.Context, rel string, data []byte, offset, limit int) (ReadResult, error) {
	lines := splitLines(data)
	start := offset
	if start < 1 {
		start = 1
	}
	if limit < 1 || limit > MaxReadLines {
		limit = MaxReadLines
	}
	result := ReadResult{
		Path:       filepath.ToSlash(rel),
		StartLine:  start,
		TotalLines: len(lines),
	}
	if start > len(lines) {
		return result, nil
	}

	// MaxLineChars (2000 runes) bounds a returned line well below MaxReadBytes,
	// so the first line of a window always fits and the byte cap below can
	// always stop on a line boundary.
	var builder strings.Builder
	end := start - 1
	for index := start - 1; index < len(lines) && index < start-1+limit; index++ {
		if index%64 == 0 {
			if err := ctx.Err(); err != nil {
				return ReadResult{}, err
			}
		}
		line, clipped := truncateLine(lines[index])
		if builder.Len() > 0 && builder.Len()+1+len(line) > MaxReadBytes {
			break
		}
		if builder.Len() > 0 {
			_ = builder.WriteByte('\n')
		}
		_, _ = builder.WriteString(line)
		result.LineTruncated = result.LineTruncated || clipped
		end = index + 1
	}
	result.EndLine = end
	result.Content = builder.String()
	result.Truncated = end < len(lines)
	return result, nil
}

// ReadForPublish returns the bytes of a report file. Only a non-empty UTF-8
// text file up to MaxPublishBytes is publishable.
func (w *Workspace) ReadForPublish(ctx context.Context, path string) ([]byte, error) {
	rel, err := normalizePath(path, false)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil, errClosed
	}
	info, err := statWorkspaceFile(w.fs, rel)
	if err != nil {
		return nil, err
	}
	if !info.isFile {
		return nil, NewError(ErrNotFile, filepath.ToSlash(rel), "not a regular file")
	}
	if info.size == 0 {
		return nil, NewError(ErrEmpty, filepath.ToSlash(rel), "file is empty")
	}
	if info.size > MaxPublishBytes {
		return nil, NewError(ErrTooLarge, filepath.ToSlash(rel),
			fmt.Sprintf("file is %d bytes, publish limit %d", info.size, MaxPublishBytes))
	}
	data, err := w.fs.readFile(rel)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, NewError(ErrEmpty, filepath.ToSlash(rel), "file is empty")
	}
	if len(data) > MaxPublishBytes {
		return nil, NewError(ErrTooLarge, filepath.ToSlash(rel),
			fmt.Sprintf("file is %d bytes, publish limit %d", len(data), MaxPublishBytes))
	}
	if !isText(data) {
		return nil, NewError(ErrBinary, filepath.ToSlash(rel), "file is not UTF-8 text")
	}
	return data, nil
}

// ReadForUpload returns a workspace file's exact bytes for durable storage.
// Unlike Read and ReadForPublish it does not require text; it refuses an empty
// file, a non-regular file, a hard-linked inode or a file above MaxFileBytes.
func (w *Workspace) ReadForUpload(ctx context.Context, path string) ([]byte, error) {
	rel, err := normalizePath(path, false)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil, errClosed
	}
	info, err := statWorkspaceFile(w.fs, rel)
	if err != nil {
		return nil, err
	}
	if !info.isFile {
		return nil, NewError(ErrNotFile, filepath.ToSlash(rel), "not a regular file")
	}
	if info.size == 0 {
		return nil, NewError(ErrEmpty, filepath.ToSlash(rel), "file is empty")
	}
	if info.size > MaxFileBytes {
		return nil, NewError(ErrTooLarge, filepath.ToSlash(rel),
			fmt.Sprintf("file is %d bytes, upload limit %d", info.size, MaxFileBytes))
	}
	data, err := w.fs.readFile(rel)
	if err != nil {
		return nil, err
	}
	// The stat above and the open are separate steps: a file replaced between
	// them must still land inside the same bounds.
	if len(data) == 0 {
		return nil, NewError(ErrEmpty, filepath.ToSlash(rel), "file is empty")
	}
	if len(data) > MaxFileBytes {
		return nil, NewError(ErrTooLarge, filepath.ToSlash(rel),
			fmt.Sprintf("file is %d bytes, upload limit %d", len(data), MaxFileBytes))
	}
	return data, nil
}
