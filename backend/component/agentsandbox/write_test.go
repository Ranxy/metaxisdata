package agentsandbox

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWriteCreatesParentDirectoriesAndReportsCreation(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	result, err := workspace.Write(context.Background(), "notes/deep/report.md", []byte("hello"))
	require.NoError(t, err)
	require.Equal(t, WriteResult{Path: "notes/deep/report.md", Created: true, Bytes: 5}, result)

	onDisk, err := filepath.Abs(filepath.Join(workspace.root, "notes", "deep", "report.md"))
	require.NoError(t, err)
	content, err := os.ReadFile(onDisk)
	require.NoError(t, err)
	require.Equal(t, "hello", string(content))

	replaced, err := workspace.Write(context.Background(), "notes/deep/report.md", []byte("world!"))
	require.NoError(t, err)
	require.False(t, replaced.Created)
	require.Equal(t, 6, replaced.Bytes)
	require.Equal(t, "world!", mustRead(t, workspace, "notes/deep/report.md"))
}

func TestWriteLeavesNoTemporaryFile(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "a.md", "hello")
	mustWrite(t, workspace, "a.md", "hello again")
	require.Empty(t, tempNames(t, workspace.root), "a successful publish removes its temporary file")

	// A path whose parent is a file cannot be created; nothing is published and
	// the existing file is untouched.
	_, err := workspace.Write(context.Background(), "a.md/child.md", []byte("x"))
	require.ErrorIs(t, err, ErrNotDir)
	require.Equal(t, "hello again", mustRead(t, workspace, "a.md"))
	require.Empty(t, tempNames(t, workspace.root), "a failed write removes its temporary file")
}

func TestWriteRejectsADirectoryTarget(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "dir/child.md", "x")
	_, err := workspace.Write(context.Background(), "dir", []byte("x"))
	require.ErrorIs(t, err, ErrNotFile)
}

func TestWriteRejectsContentOverTheCallLimit(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	_, err := workspace.Write(context.Background(), "big.md", bytes.Repeat([]byte("x"), MaxWriteBytes+1))
	require.ErrorIs(t, err, ErrTooLarge)
	_, err = os.Stat(filepath.Join(workspace.root, "big.md"))
	require.ErrorIs(t, err, fs.ErrNotExist, "a rejected write creates nothing")
}
