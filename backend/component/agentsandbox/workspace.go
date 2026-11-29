package agentsandbox

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
)

// Workspace is one agent session's fenced scratch directory. Every operation
// takes the workspace lock, so two tool calls of one session cannot interleave
// a write with a read or another write.
type Workspace struct {
	mu     sync.Mutex
	root   string
	fs     rootFS
	closed bool
}

// usage is a workspace's current byte and file count, the input to the quota
// pre-checks.
type usage struct {
	bytes int64
	files int
}

// usage walks the workspace. Accounting is best effort: it only decides
// admission, and a file that appears or disappears during the walk cannot make
// the check unsafe.
func (w *Workspace) usage() usage {
	var used usage
	_ = filepath.WalkDir(w.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // accounting is best effort
		}
		if entry.IsDir() {
			if path != w.root && strings.HasPrefix(entry.Name(), reservedPrefix) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(entry.Name(), reservedPrefix) {
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil //nolint:nilerr // a vanished or special file has no accounting
		}
		used.bytes += info.Size()
		used.files++
		return nil
	})
	return used
}

// close releases the workspace descriptors and rejects later operations.
func (w *Workspace) close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	return w.fs.close()
}

// statWorkspaceFile stats rel and maps the only expected lookup failure to
// ErrNotFound.
func statWorkspaceFile(fsys rootFS, rel string) (entryInfo, error) {
	info, err := fsys.stat(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return entryInfo{}, NewError(ErrNotFound, filepath.ToSlash(rel), "file not found")
	}
	if err != nil {
		return entryInfo{}, err
	}
	return info, nil
}
