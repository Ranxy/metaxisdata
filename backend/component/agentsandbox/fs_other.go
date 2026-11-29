//go:build !linux

package agentsandbox

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// otherRootFS is the development-only fallback for platforms without openat2.
// It resolves symlinks with filepath.EvalSymlinks and checks that the result
// stays inside the root; the real fence is the Linux implementation.
type otherRootFS struct {
	root   string
	prefix string
}

// newRootFS resolves root once and remembers the prefix every path must keep.
func newRootFS(root string) (rootFS, error) {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace root: %w", err)
	}
	return &otherRootFS{root: resolved, prefix: resolved + string(filepath.Separator)}, nil
}

func (r *otherRootFS) close() error {
	return nil
}

// contains reports whether resolved is the root or one of its descendants.
func (r *otherRootFS) contains(resolved string) bool {
	return resolved == r.root || strings.HasPrefix(resolved, r.prefix)
}

// resolve checks rel's parent and returns the fenced parent path and the final
// component.
func (r *otherRootFS) resolve(rel string) (parent, base string, err error) {
	base = filepath.Base(rel)
	dir := filepath.Dir(rel)
	if dir == "." {
		return r.root, base, nil
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(r.root, dir))
	if err != nil {
		return "", "", notExistOr(err)
	}
	if !r.contains(resolved) {
		return "", "", NewError(ErrInvalidPath, filepath.ToSlash(rel), "path escapes the workspace")
	}
	return resolved, base, nil
}

// resolveDir checks and resolves a directory target.
func (r *otherRootFS) resolveDir(rel string) (string, error) {
	if rel == "." {
		return r.root, nil
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(r.root, rel))
	if err != nil {
		return "", notExistOr(err)
	}
	if !r.contains(resolved) {
		return "", NewError(ErrInvalidPath, filepath.ToSlash(rel), "path escapes the workspace")
	}
	return resolved, nil
}

// notExistOr normalizes a lookup failure for the shared error mapping.
func notExistOr(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fs.ErrNotExist
	}
	return err
}

func (r *otherRootFS) stat(rel string) (entryInfo, error) {
	if rel == "." {
		return statPath(r.root)
	}
	parent, base, err := r.resolve(rel)
	if err != nil {
		return entryInfo{}, err
	}
	return statPath(filepath.Join(parent, base))
}

func statPath(name string) (entryInfo, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return entryInfo{}, notExistOr(err)
	}
	return entryInfo{
		isDir:  info.IsDir(),
		isFile: info.Mode().IsRegular(),
		size:   info.Size(),
	}, nil
}

func (r *otherRootFS) readDir(rel string) ([]dirEntry, error) {
	full, err := r.resolveDir(rel)
	if err != nil {
		return nil, err
	}
	osEntries, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	entries := make([]dirEntry, 0, len(osEntries))
	for _, entry := range osEntries {
		info, err := entry.Info()
		if err != nil {
			continue
		}
		entries = append(entries, dirEntry{
			name:   entry.Name(),
			isDir:  info.IsDir(),
			isFile: info.Mode().IsRegular(),
			isLink: info.Mode()&fs.ModeSymlink != 0,
			size:   info.Size(),
		})
	}
	return entries, nil
}

func (r *otherRootFS) readFile(rel string) ([]byte, error) {
	// Resolve the whole path, not only its parent: a final symlink must also land
	// inside the root before it is followed.
	resolved, err := filepath.EvalSymlinks(filepath.Join(r.root, rel))
	if err != nil {
		return nil, notExistOr(err)
	}
	if !r.contains(resolved) {
		return nil, NewError(ErrInvalidPath, filepath.ToSlash(rel), "path escapes the workspace")
	}
	file, err := os.Open(resolved)
	if err != nil {
		return nil, notExistOr(err)
	}
	defer func() { _ = file.Close() }()
	return readLimited(file, rel)
}

func (r *otherRootFS) writeFile(rel string, content []byte) error {
	parent, base, err := r.resolve(rel)
	if err != nil {
		return err
	}
	temp := filepath.Join(parent, newTempName())
	file, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := writeAndSync(file, content); err != nil {
		_ = file.Close()
		_ = os.Remove(temp)
		return fmt.Errorf("write %s: %w", filepath.ToSlash(rel), err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("write %s: %w", filepath.ToSlash(rel), err)
	}
	if err := os.Rename(temp, filepath.Join(parent, base)); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("publish %s: %w", filepath.ToSlash(rel), err)
	}
	return nil
}

func (r *otherRootFS) mkdirAll(rel string) error {
	current := r.root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		next := filepath.Join(current, part)
		info, err := os.Lstat(next)
		switch {
		case err == nil && info.IsDir():
			current = next
		case err == nil && info.Mode()&fs.ModeSymlink != 0:
			resolved, resolveErr := filepath.EvalSymlinks(next)
			if resolveErr != nil {
				return notExistOr(resolveErr)
			}
			if !r.contains(resolved) {
				return NewError(ErrInvalidPath, filepath.ToSlash(rel), "path escapes the workspace")
			}
			current = next
		case err == nil:
			return NewError(ErrNotDir, filepath.ToSlash(rel), "not a directory")
		case errors.Is(err, fs.ErrNotExist):
			if mkdirErr := os.Mkdir(next, 0o700); mkdirErr != nil && !errors.Is(mkdirErr, fs.ErrExist) {
				return mkdirErr
			}
			current = next
		default:
			return err
		}
	}
	return nil
}
