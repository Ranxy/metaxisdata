package agentsandbox

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"time"
)

// rootFS is the containment-checked view of the directory that holds one
// workspace. fs_linux.go implements it with openat2; fs_other.go keeps a
// development-only fallback for platforms without openat2.
type rootFS interface {
	stat(rel string) (entryInfo, error)
	readDir(rel string) ([]dirEntry, error)
	readFile(rel string) ([]byte, error)
	writeFile(rel string, content []byte) error
	mkdirAll(rel string) error
	close() error
}

// entryInfo describes one path without following a final symlink.
type entryInfo struct {
	isDir  bool
	isFile bool
	size   int64
}

// dirEntry is one directory entry as read from disk, without following
// symlinks.
type dirEntry struct {
	name   string
	isDir  bool
	isFile bool
	isLink bool
	size   int64
}

// maxFileReadBytes reads one byte past the file budget so a file that grew
// after the size check is detected instead of silently truncated.
const maxFileReadBytes = MaxFileBytes + 1

// readLimited reads at most the file budget from file and rejects anything
// larger.
func readLimited(file *os.File, rel string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(file, maxFileReadBytes))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxFileBytes {
		return nil, NewError(ErrTooLarge, rel, fmt.Sprintf("file is larger than %d bytes", MaxFileBytes))
	}
	return data, nil
}

// writeAndSync writes content and flushes it before the caller publishes the
// file with a rename.
func writeAndSync(file *os.File, content []byte) error {
	if _, err := file.Write(content); err != nil {
		return err
	}
	return file.Sync()
}

// newTempName returns a fresh name for the temporary file of an atomic write.
// The name shares the target's directory so publishing is a rename, and the
// .tmp prefix keeps it out of every model path.
func newTempName() string {
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		// crypto/rand only fails when the kernel entropy source is broken;
		// a timestamp keeps the write path usable anyway.
		return fmt.Sprintf(".tmp-%016x", uint64(time.Now().UnixNano()))
	}
	return ".tmp-" + hex.EncodeToString(nonce[:])
}
