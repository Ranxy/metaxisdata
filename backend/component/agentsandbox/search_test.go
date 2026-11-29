package agentsandbox

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSearchReportsMatchingLines(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "a.md", "alpha\nbeta\nhello world")
	mustWrite(t, workspace, "b.txt", "hello text")
	mustWrite(t, workspace, "sub/c.md", "hello again\nno")

	result, err := workspace.Search(context.Background(), "hello", ".", "")
	require.NoError(t, err)
	require.Equal(t, []SearchMatch{
		{Path: "a.md", Line: 3, Text: "hello world"},
		{Path: "b.txt", Line: 1, Text: "hello text"},
		{Path: "sub/c.md", Line: 1, Text: "hello again"},
	}, result.Matches)
	require.False(t, result.Truncated)
}

func TestSearchFiltersByIncludeGlob(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "a.md", "needle")
	mustWrite(t, workspace, "b.txt", "needle")

	result, err := workspace.Search(context.Background(), "needle", ".", "*.md")
	require.NoError(t, err)
	require.Equal(t, []SearchMatch{{Path: "a.md", Line: 1, Text: "needle"}}, result.Matches)

	// A single-file search applies the include glob to that file's name.
	result, err = workspace.Search(context.Background(), "needle", "b.txt", "*.md")
	require.NoError(t, err)
	require.Empty(t, result.Matches)

	// Without an include glob a single file path searches just that file.
	result, err = workspace.Search(context.Background(), "needle", "b.txt", "")
	require.NoError(t, err)
	require.Equal(t, []SearchMatch{{Path: "b.txt", Line: 1, Text: "needle"}}, result.Matches)
}

func TestSearchSkipsBinaryFiles(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "text.md", "needle here")
	require.NoError(t, os.WriteFile(filepath.Join(workspace.root, "binary.dat"), []byte("needle\x00binary"), 0o600))

	result, err := workspace.Search(context.Background(), "needle", ".", "")
	require.NoError(t, err)
	require.Equal(t, []SearchMatch{{Path: "text.md", Line: 1, Text: "needle here"}}, result.Matches)
}

func TestSearchStopsAtTheMatchLimit(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "a.md", strings.Repeat("hit\n", MaxSearchMatches+20))
	result, err := workspace.Search(context.Background(), "hit", ".", "")
	require.NoError(t, err)
	require.Len(t, result.Matches, MaxSearchMatches)
	require.True(t, result.Truncated)
}

func TestSearchTruncatesLongLines(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "a.md", strings.Repeat("y", MaxLineChars+100)+" needle")
	result, err := workspace.Search(context.Background(), "needle", ".", "")
	require.NoError(t, err)
	require.Len(t, result.Matches, 1)
	require.Len(t, []rune(result.Matches[0].Text), MaxLineChars)
}

func TestSearchRejectsBadInputs(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	_, err := workspace.Search(context.Background(), "(", "", "")
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrInvalidPath)
	_, err = workspace.Search(context.Background(), "x", "", "[")
	require.Error(t, err)
	_, err = workspace.Search(context.Background(), "x", "missing", "")
	require.ErrorIs(t, err, ErrNotFound)
}
