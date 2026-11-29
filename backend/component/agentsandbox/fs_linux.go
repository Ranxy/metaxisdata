//go:build linux

package agentsandbox

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// resolveFlags is the fence openat2 applies to every model path: resolution may
// not leave the directory it started from, and no /proc-style magic link may be
// traversed. Absolute symlinks are rejected even when they point inside the
// workspace; relative ones are followed while the result stays beneath it.
const resolveFlags = unix.RESOLVE_BENEATH | unix.RESOLVE_NO_MAGICLINKS

// linuxRootFS keeps an O_PATH descriptor for the workspace root and resolves
// every model path through openat2 relative to it.
type linuxRootFS struct {
	fd int
}

// newRootFS opens root, the directory that fences one workspace, and proves the
// kernel has openat2. Older kernels are refused rather than falling back to a
// weaker symlink check: the fence is the containment.
func newRootFS(root string) (rootFS, error) {
	fd, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open workspace root: %w", err)
	}
	probe, err := openBeneath(fd, ".", unix.O_PATH|unix.O_DIRECTORY, 0)
	if err != nil {
		_ = unix.Close(fd)
		if errors.Is(err, unix.ENOSYS) {
			return nil, fmt.Errorf("the workspace needs Linux 5.6 or newer (openat2): %w", err)
		}
		return nil, fmt.Errorf("probe workspace root: %w", err)
	}
	_ = unix.Close(probe)
	return &linuxRootFS{fd: fd}, nil
}

func (r *linuxRootFS) close() error {
	return unix.Close(r.fd)
}

// openBeneath opens name relative to dirfd, fenced to dirfd's subtree.
func openBeneath(dirfd int, name string, flags int, mode uint32) (int, error) {
	how := unix.OpenHow{
		Flags:   uint64(flags | unix.O_CLOEXEC),
		Mode:    uint64(mode),
		Resolve: resolveFlags,
	}
	return unix.Openat2(dirfd, name, &how)
}

// mapFenceError converts the kernel's containment refusals into the package's
// sentinel errors.
func mapFenceError(rel string, err error) error {
	switch {
	case errors.Is(err, unix.EXDEV):
		return NewError(ErrInvalidPath, filepath.ToSlash(rel), "path escapes the workspace")
	case errors.Is(err, unix.ELOOP):
		return NewError(ErrInvalidPath, filepath.ToSlash(rel), "path contains a disallowed symlink")
	case errors.Is(err, unix.ENOENT), errors.Is(err, unix.ENOTDIR):
		return fs.ErrNotExist
	default:
		return err
	}
}

// openParent opens the directory that holds rel and returns its descriptor plus
// the final component. The descriptor is fenced to the workspace root.
func (r *linuxRootFS) openParent(rel string) (dirfd int, base string, err error) {
	dir, base := path.Split(rel)
	dir = strings.TrimSuffix(dir, "/")
	if dir == "" {
		dir = "."
	}
	dirfd, err = openBeneath(r.fd, dir, unix.O_PATH|unix.O_DIRECTORY, 0)
	if err != nil {
		return -1, "", mapFenceError(rel, err)
	}
	return dirfd, base, nil
}

// entryInfoFromStat converts one struct stat to the platform-neutral shape.
func entryInfoFromStat(stat *unix.Stat_t) entryInfo {
	return entryInfo{
		isDir:  stat.Mode&unix.S_IFMT == unix.S_IFDIR,
		isFile: stat.Mode&unix.S_IFMT == unix.S_IFREG,
		size:   stat.Size,
	}
}

func (r *linuxRootFS) stat(rel string) (entryInfo, error) {
	if rel == "." {
		var stat unix.Stat_t
		if err := unix.Fstat(r.fd, &stat); err != nil {
			return entryInfo{}, err
		}
		return entryInfoFromStat(&stat), nil
	}
	dirfd, base, err := r.openParent(rel)
	if err != nil {
		return entryInfo{}, err
	}
	defer func() { _ = unix.Close(dirfd) }()
	var stat unix.Stat_t
	if err := unix.Fstatat(dirfd, base, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ENOTDIR) {
			return entryInfo{}, fs.ErrNotExist
		}
		return entryInfo{}, err
	}
	return entryInfoFromStat(&stat), nil
}

func (r *linuxRootFS) readDir(rel string) ([]dirEntry, error) {
	fd, err := openBeneath(r.fd, rel, unix.O_RDONLY|unix.O_DIRECTORY, 0)
	if err != nil {
		return nil, mapFenceError(rel, err)
	}
	defer func() { _ = unix.Close(fd) }()

	// Read entries with the directory descriptor rather than an os.File: the
	// lazy Info of an os.File DirEntry would lstat a process-relative name.
	var names []string
	buffer := make([]byte, 32<<10)
	for {
		count, err := unix.Getdents(fd, buffer)
		if err != nil {
			return nil, err
		}
		if count == 0 {
			break
		}
		_, _, names = unix.ParseDirent(buffer[:count], -1, names)
	}

	entries := make([]dirEntry, 0, len(names))
	for _, name := range names {
		var stat unix.Stat_t
		if err := unix.Fstatat(fd, name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			if errors.Is(err, unix.ENOENT) {
				// The entry vanished between getdents and lstat; a listing is
				// a snapshot, so dropping it is correct.
				continue
			}
			return nil, err
		}
		info := entryInfoFromStat(&stat)
		entries = append(entries, dirEntry{
			name:   name,
			isDir:  info.isDir,
			isFile: info.isFile,
			isLink: stat.Mode&unix.S_IFMT == unix.S_IFLNK,
			size:   info.size,
		})
	}
	return entries, nil
}

func (r *linuxRootFS) readFile(rel string) ([]byte, error) {
	fd, err := openBeneath(r.fd, rel, unix.O_RDONLY, 0)
	if err != nil {
		return nil, mapFenceError(rel, err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("stat %s: %w", filepath.ToSlash(rel), err)
	}
	// openat2 fences path resolution, not inode identity: a hard link planted in
	// the workspace would let a read reach a file outside it. Nothing the tools do
	// creates links, so a linked inode is refused rather than trusted.
	if stat.Nlink > 1 {
		_ = unix.Close(fd)
		return nil, NewError(ErrNotFile, filepath.ToSlash(rel), "hard-linked file is not readable")
	}
	file := os.NewFile(uintptr(fd), rel)
	defer func() { _ = file.Close() }()
	return readLimited(file, rel)
}

func (r *linuxRootFS) writeFile(rel string, content []byte) error {
	dirfd, base, err := r.openParent(rel)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Close(dirfd) }()
	temp := newTempName()
	fd, err := openBeneath(dirfd, temp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o600)
	if err != nil {
		return mapFenceError(rel, err)
	}
	file := os.NewFile(uintptr(fd), temp)
	if err := writeAndSync(file, content); err != nil {
		_ = file.Close()
		_ = unix.Unlinkat(dirfd, temp, 0)
		return fmt.Errorf("write %s: %w", filepath.ToSlash(rel), err)
	}
	if err := file.Close(); err != nil {
		_ = unix.Unlinkat(dirfd, temp, 0)
		return fmt.Errorf("write %s: %w", filepath.ToSlash(rel), err)
	}
	if err := unix.Renameat(dirfd, temp, dirfd, base); err != nil {
		_ = unix.Unlinkat(dirfd, temp, 0)
		return fmt.Errorf("publish %s: %w", filepath.ToSlash(rel), err)
	}
	return nil
}

// mkdirAll creates rel's parents one level at a time, opening each level with
// openat2 first so every component stays under the root.
func (r *linuxRootFS) mkdirAll(rel string) error {
	if rel == "." {
		return nil
	}
	current, err := openBeneath(r.fd, ".", unix.O_PATH|unix.O_DIRECTORY, 0)
	if err != nil {
		return mapFenceError(rel, err)
	}
	parts := strings.Split(rel, "/")
	for index, part := range parts {
		next, err := openBeneath(current, part, unix.O_PATH|unix.O_DIRECTORY, 0)
		if err == nil {
			_ = unix.Close(current)
			current = next
			continue
		}
		if !errors.Is(err, unix.ENOENT) {
			_ = unix.Close(current)
			return mkdirError(parts[:index+1], rel, err)
		}
		if err := unix.Mkdirat(current, part, 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
			_ = unix.Close(current)
			return fmt.Errorf("create directory %s: %w", filepath.ToSlash(rel), err)
		}
		next, err = openBeneath(current, part, unix.O_PATH|unix.O_DIRECTORY, 0)
		if err != nil {
			_ = unix.Close(current)
			return mkdirError(parts[:index+1], rel, err)
		}
		_ = unix.Close(current)
		current = next
	}
	_ = unix.Close(current)
	return nil
}

// mkdirError maps a failure to open one parent component. A component that is
// a file (ENOTDIR) is the one model-fixable case.
func mkdirError(prefix []string, rel string, err error) error {
	if errors.Is(err, unix.ENOTDIR) {
		return NewError(ErrNotDir, filepath.ToSlash(strings.Join(prefix, "/")), "not a directory")
	}
	return mapFenceError(rel, err)
}
