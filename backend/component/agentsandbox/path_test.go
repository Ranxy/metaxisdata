package agentsandbox

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPathsOutsideTheWorkspaceAreRejected(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	for _, tc := range []struct {
		name string
		path string
	}{
		{"parent escape", "../outside.md"},
		{"absolute path", "/etc/passwd"},
		{"inner parent escape", "a/../../outside.md"},
		{"NUL byte", "a\x00b.md"},
		{"reserved tmp directory", ".tmp/scratch.md"},
		{"reserved tmp root", ".tmp"},
		{"reserved temp prefix", ".tmp-0123456789abcdef"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := workspace.Write(context.Background(), tc.path, []byte("x"))
			require.ErrorIs(t, err, ErrInvalidPath)
			_, err = workspace.Read(context.Background(), tc.path, 1, 1)
			require.ErrorIs(t, err, ErrInvalidPath)
			_, err = workspace.List(context.Background(), tc.path, false)
			require.ErrorIs(t, err, ErrInvalidPath)
		})
	}
}

func TestEmptyPathIsTheWorkspaceRootForListAndSearch(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "a.md", "hello")

	result, err := workspace.List(context.Background(), "", false)
	require.NoError(t, err)
	require.Equal(t, []ListEntry{{Path: "a.md", Size: 5}}, result.Entries)

	// The search tool schema promises the root as its default path too.
	found, err := workspace.Search(context.Background(), "hello", "", "")
	require.NoError(t, err)
	require.Equal(t, []SearchMatch{{Path: "a.md", Line: 1, Text: "hello"}}, found.Matches)

	ctx := context.Background()
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"read", func() error { _, err := workspace.Read(ctx, "", 1, 1); return err }},
		{"write", func() error { _, err := workspace.Write(ctx, "", []byte("x")); return err }},
		{"edit", func() error { _, err := workspace.Edit(ctx, "", "a", "b", false); return err }},
		{"publish", func() error { _, err := workspace.ReadForPublish(ctx, ""); return err }},
		{"upload", func() error { _, err := workspace.ReadForUpload(ctx, ""); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, tc.call(), ErrInvalidPath)
		})
	}
}

func TestRelativePathsAreCleaned(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	result, err := workspace.Write(context.Background(), "./notes/../a.md", []byte("x"))
	require.NoError(t, err)
	require.Equal(t, "a.md", result.Path)
	require.Equal(t, "x", mustRead(t, workspace, "a.md"))
}
