package agentsandbox

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A reserved .tmp component is refused at any depth: accounting and search skip
// that prefix at every level, so a nested one would hold storage no quota sees.
func TestReservedPrefixIsRefusedAtEveryDepth(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	for _, path := range []string{
		".tmp/report.md",
		"drafts/.tmp-report.md",
		"drafts/.tmpdir/report.md",
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			_, err := workspace.Write(context.Background(), path, []byte("x"))
			require.ErrorIs(t, err, ErrInvalidPath)
		})
	}
}

// An edit can grow the file by every occurrence; the growth is bounded before the
// replacement is built, not after it has already allocated the result.
func TestEditGrowthIsBoundedBeforeReplacement(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	content := strings.Repeat("a", 64<<10)
	mustWrite(t, workspace, "draft.md", content)

	newString := strings.Repeat("b", 60<<10)
	_, err := workspace.Edit(context.Background(), "draft.md", "a", newString, true)
	require.ErrorIs(t, err, ErrTooLarge)
	unchanged, err := workspace.ReadForPublish(context.Background(), "draft.md")
	require.NoError(t, err)
	require.Equal(t, content, string(unchanged), "a refused edit leaves the file unchanged")
}

// One write cannot create an unbounded tree: deep paths are refused before any
// directory is created.
func TestDeepPathsAreRefused(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	path := strings.Repeat("a/", maxPathComponents) + "file.md"
	_, err := workspace.Write(context.Background(), path, []byte("x"))
	require.ErrorIs(t, err, ErrInvalidPath)
}

// A hard link planted in the workspace points at an inode outside it; openat2
// fences paths, not inode identity, so reads refuse a linked inode.
func TestHardLinkedFileIsNotReadable(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the hard-link refusal is enforced by the Linux fence")
	}
	t.Parallel()

	workspace := newTestWorkspace(t)
	outside := filepath.Join(filepath.Dir(workspace.root), "outside.md")
	require.NoError(t, os.WriteFile(outside, []byte("secret"), 0o600))
	require.NoError(t, os.Link(outside, filepath.Join(workspace.root, "linked.md")))

	_, err := workspace.Read(context.Background(), "linked.md", 1, 10)
	require.ErrorIs(t, err, ErrNotFile)
	_, err = workspace.ReadForPublish(context.Background(), "linked.md")
	require.ErrorIs(t, err, ErrNotFile)
	_, err = workspace.ReadForUpload(context.Background(), "linked.md")
	require.ErrorIs(t, err, ErrNotFile)
}

// Writing over a symlink replaces the link entry, never the target it points at.
func TestWriteOverASymlinkLeavesTheTargetAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs extra privileges on Windows")
	}
	t.Parallel()

	workspace := newTestWorkspace(t)
	outside := filepath.Join(filepath.Dir(workspace.root), "outside.md")
	require.NoError(t, os.WriteFile(outside, []byte("original"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(workspace.root, "linked.md")))

	mustWrite(t, workspace, "linked.md", "replacement")
	content, err := os.ReadFile(outside)
	require.NoError(t, err)
	require.Equal(t, "original", string(content), "the link target is untouched")
	require.Equal(t, "replacement", mustRead(t, workspace, "linked.md"))
}

// A symlinked directory is listed as a link but never descended, so a recursive
// walk cannot leave the workspace or loop.
func TestRecursiveListAndSearchDoNotFollowDirectoryLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs extra privileges on Windows")
	}
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "real/inside.md", "needle")
	require.NoError(t, os.Symlink("real", filepath.Join(workspace.root, "alias")))

	list, err := workspace.List(context.Background(), ".", true)
	require.NoError(t, err)
	for _, entry := range list.Entries {
		require.NotContains(t, entry.Path, "alias/", "a symlinked directory is not walked")
	}

	search, err := workspace.Search(context.Background(), "needle", ".", "")
	require.NoError(t, err)
	require.Len(t, search.Matches, 1)
	require.Equal(t, "real/inside.md", search.Matches[0].Path)
}
