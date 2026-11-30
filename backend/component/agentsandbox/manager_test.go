package agentsandbox

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewManagerCreatesItsRootAndWipesLeftovers(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "root")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "stale"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(root, rootMarkerName), []byte("managed"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "stale", "report.md"), []byte("old"), 0o600))

	manager, err := NewManager(Config{Root: root})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, manager.Shutdown(context.Background()))
	})

	info, err := os.Stat(root)
	require.NoError(t, err)
	require.True(t, info.IsDir())
	require.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Len(t, entries, 1, "leftovers from the previous process are gone; only the ownership marker remains")
	require.Equal(t, rootMarkerName, entries[0].Name())
}

// An existing directory without the ownership marker is never cleared: a typo in
// --agent-workspace-root must not delete a directory this subsystem does not own.
func TestNewManagerRefusesAForeignRoot(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "root")
	require.NoError(t, os.MkdirAll(root, 0o700))
	foreign := filepath.Join(root, "important.txt")
	require.NoError(t, os.WriteFile(foreign, []byte("keep me"), 0o600))

	_, err := NewManager(Config{Root: root})
	require.Error(t, err)
	require.Contains(t, err.Error(), "not a managed workspace root")
	content, readErr := os.ReadFile(foreign)
	require.NoError(t, readErr)
	require.Equal(t, "keep me", string(content), "a foreign root is left untouched")
}

func TestNewManagerRejectsInvalidRoots(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		root string
	}{
		{"empty", ""},
		{"relative", filepath.Join("tmp", "agentsandbox-root")},
		{"filesystem root", string(filepath.Separator)},
		{"top-level directory", filepath.Join(string(filepath.Separator), "tmp")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := NewManager(Config{Root: tc.root})
			require.Error(t, err)
		})
	}
}

func TestWorkspaceIsIdempotentPerIdentity(t *testing.T) {
	t.Parallel()

	manager, err := NewManager(Config{Root: filepath.Join(t.TempDir(), "root")})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, manager.Shutdown(context.Background()))
	})

	first, err := manager.Workspace("workspace-1", 7, "session-1")
	require.NoError(t, err)
	second, err := manager.Workspace("workspace-1", 7, "session-1")
	require.NoError(t, err)
	require.Same(t, first, second, "the same tuple returns the same workspace")
	mustWrite(t, first, "notes.md", "hello")
	require.Equal(t, "hello", mustRead(t, second, "notes.md"))

	other, err := manager.Workspace("workspace-1", 8, "session-1")
	require.NoError(t, err)
	require.NotSame(t, first, other)
	_, err = other.Read(context.Background(), "notes.md", 1, 1)
	require.ErrorIs(t, err, ErrNotFound, "another agent's workspace is separate")
}

func TestShutdownClosesWorkspacesAndRemovesTheRoot(t *testing.T) {
	t.Parallel()

	root := filepath.Join(t.TempDir(), "root")
	manager, err := NewManager(Config{Root: root})
	require.NoError(t, err)
	workspace, err := manager.Workspace("workspace-1", 7, "session-1")
	require.NoError(t, err)
	mustWrite(t, workspace, "notes.md", "hello")

	require.NoError(t, manager.Shutdown(context.Background()))
	_, err = os.Stat(root)
	require.ErrorIs(t, err, fs.ErrNotExist)

	_, err = manager.Workspace("workspace-1", 7, "session-1")
	require.ErrorIs(t, err, errClosed)
	_, err = workspace.Read(context.Background(), "notes.md", 1, 1)
	require.ErrorIs(t, err, errClosed)
	_, err = workspace.ReadForUpload(context.Background(), "notes.md")
	require.ErrorIs(t, err, errClosed)
	require.Zero(t, manager.UsedBytes())
	require.NoError(t, manager.Shutdown(context.Background()), "shutdown is idempotent")
}

func TestUsedBytesSumsActiveWorkspaces(t *testing.T) {
	t.Parallel()

	manager, err := NewManager(Config{Root: filepath.Join(t.TempDir(), "root")})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, manager.Shutdown(context.Background()))
	})
	first, err := manager.Workspace("workspace-1", 1, "session-1")
	require.NoError(t, err)
	second, err := manager.Workspace("workspace-2", 2, "session-2")
	require.NoError(t, err)

	mustWrite(t, first, "a.md", "abc")
	mustWrite(t, second, "b.md", "defgh")
	require.Equal(t, int64(8), manager.UsedBytes())
}
