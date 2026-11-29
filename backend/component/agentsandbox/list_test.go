package agentsandbox

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestListSortsEntriesAndSizesFiles(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "b.md", "bb")
	mustWrite(t, workspace, "a.md", "a")
	mustWrite(t, workspace, "dir/c.md", "ccc")

	result, err := workspace.List(context.Background(), "", false)
	require.NoError(t, err)
	require.Equal(t, []ListEntry{
		{Path: "a.md", Size: 1},
		{Path: "b.md", Size: 2},
		{Path: "dir", IsDir: true},
	}, result.Entries)
	require.False(t, result.Truncated)
}

func TestListRecursesWhenAsked(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "a.md", "a")
	mustWrite(t, workspace, "dir/c.md", "ccc")
	mustWrite(t, workspace, "dir/nested/d.md", "dddd")

	whole, err := workspace.List(context.Background(), ".", true)
	require.NoError(t, err)
	require.Equal(t, []string{"a.md", "dir", "dir/c.md", "dir/nested", "dir/nested/d.md"},
		entryPaths(whole.Entries))

	partial, err := workspace.List(context.Background(), "dir", false)
	require.NoError(t, err)
	require.Equal(t, []string{"dir/c.md", "dir/nested"}, entryPaths(partial.Entries))
}

func TestListHidesReservedTempArea(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "a.md", "a")
	require.NoError(t, os.MkdirAll(filepath.Join(workspace.root, reservedPrefix), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(workspace.root, reservedPrefix, "scratch.md"), []byte("s"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(workspace.root, reservedPrefix+"-orphan"), []byte("s"), 0o600))

	result, err := workspace.List(context.Background(), "", true)
	require.NoError(t, err)
	require.Equal(t, []string{"a.md"}, entryPaths(result.Entries))

	_, err = workspace.List(context.Background(), reservedPrefix, false)
	require.ErrorIs(t, err, ErrInvalidPath)
}

func TestListTruncatesAtMaxEntries(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	for index := range MaxListEntries + 1 {
		name := fmt.Sprintf("file-%03d.md", index)
		require.NoError(t, os.WriteFile(filepath.Join(workspace.root, name), []byte("x"), 0o600))
	}

	result, err := workspace.List(context.Background(), "", false)
	require.NoError(t, err)
	require.Len(t, result.Entries, MaxListEntries)
	require.True(t, result.Truncated)
	require.Equal(t, "file-000.md", result.Entries[0].Path)
}

func TestListRejectsFilesAndMissingPaths(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "a.md", "a")
	_, err := workspace.List(context.Background(), "a.md", false)
	require.ErrorIs(t, err, ErrNotDir)
	_, err = workspace.List(context.Background(), "missing", false)
	require.ErrorIs(t, err, ErrNotFound)
}
