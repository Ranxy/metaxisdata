package agentsandbox

import (
	"context"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// newTestWorkspace returns a workspace inside its own manager and temporary
// root, torn down with the test.
func newTestWorkspace(t *testing.T) *Workspace {
	t.Helper()
	manager, err := NewManager(Config{Root: filepath.Join(t.TempDir(), "root")})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, manager.Shutdown(context.Background()))
	})
	workspace, err := manager.Workspace("workspace-1", 7, "session-1")
	require.NoError(t, err)
	return workspace
}

// mustWrite writes content through the public API.
func mustWrite(t *testing.T, workspace *Workspace, path, content string) WriteResult {
	t.Helper()
	result, err := workspace.Write(context.Background(), path, []byte(content))
	require.NoError(t, err)
	return result
}

// mustRead returns a small file's full content through the public API.
func mustRead(t *testing.T, workspace *Workspace, path string) string {
	t.Helper()
	result, err := workspace.Read(context.Background(), path, 1, MaxReadLines)
	require.NoError(t, err)
	return result.Content
}

// entryPaths projects listing entries onto their paths.
func entryPaths(entries []ListEntry) []string {
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		paths = append(paths, entry.Path)
	}
	return paths
}

// tempNames returns every reserved temporary path under root, so a test can
// assert that no write leaked one.
func tempNames(t *testing.T, root string) []string {
	t.Helper()
	var names []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasPrefix(entry.Name(), reservedPrefix) {
			names = append(names, path)
		}
		return nil
	})
	require.NoError(t, err)
	return names
}
