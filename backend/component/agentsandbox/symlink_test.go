package agentsandbox

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// newWorkspaceWithOutside creates a workspace whose parent also holds an
// outside directory, so escaping symlinks have a real target.
func newWorkspaceWithOutside(t *testing.T) (*Workspace, string) {
	t.Helper()
	base := t.TempDir()
	outside := filepath.Join(base, "outside")
	require.NoError(t, os.MkdirAll(outside, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret.md"), []byte("secret"), 0o600))

	manager, err := NewManager(Config{Root: filepath.Join(base, "root")})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, manager.Shutdown(context.Background()))
	})
	workspace, err := manager.Workspace("workspace-1", 7, "session-1")
	require.NoError(t, err)

	// The workspace directory is <base>/root/<hash>, so two levels up is <base>.
	require.NoError(t, os.Symlink(filepath.Join("..", "..", "outside"), filepath.Join(workspace.root, "escape")))
	require.NoError(t, os.Symlink(outside, filepath.Join(workspace.root, "absolute-escape")))
	return workspace, outside
}

func TestSymlinksThatEscapeTheWorkspaceAreRejected(t *testing.T) {
	t.Parallel()

	workspace, _ := newWorkspaceWithOutside(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"read through relative escape", func() error {
			_, err := workspace.Read(ctx, "escape/secret.md", 1, 1)
			return err
		}},
		{"write through relative escape", func() error {
			_, err := workspace.Write(ctx, "escape/new.md", []byte("x"))
			return err
		}},
		{"list through relative escape", func() error {
			_, err := workspace.List(ctx, "escape/sub", false)
			return err
		}},
		{"read through absolute escape", func() error {
			_, err := workspace.Read(ctx, "absolute-escape/secret.md", 1, 1)
			return err
		}},
		{"search through relative escape", func() error {
			_, err := workspace.Search(ctx, "secret", "escape/sub", "")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, tc.call(), ErrInvalidPath)
		})
	}
}

// The upload read is not a second, weaker read path: it is fenced exactly like
// Read, so a symlink that leaves the workspace is refused before any byte is
// returned.
func TestReadForUploadRefusesSymlinkEscape(t *testing.T) {
	t.Parallel()

	workspace, outside := newWorkspaceWithOutside(t)
	// The escape must reach a real out-of-workspace file, not a missing path.
	require.FileExists(t, filepath.Join(outside, "secret.md"))
	ctx := context.Background()
	for _, path := range []string{"escape/secret.md", "absolute-escape/secret.md"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			_, err := workspace.ReadForUpload(ctx, path)
			require.ErrorIs(t, err, ErrInvalidPath)
		})
	}
}

func TestSymlinkFinalTargetsAreRejected(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "real.md", "hello")
	require.NoError(t, os.Symlink("real.md", filepath.Join(workspace.root, "alias.md")))

	_, err := workspace.Read(context.Background(), "alias.md", 1, 1)
	require.ErrorIs(t, err, ErrNotFile)
	_, err = workspace.ReadForUpload(context.Background(), "alias.md")
	require.ErrorIs(t, err, ErrNotFile)
	_, err = workspace.List(context.Background(), "alias.md", false)
	require.ErrorIs(t, err, ErrNotDir)

	// Symlink entries are hidden, so every listed path is readable.
	result, err := workspace.List(context.Background(), "", false)
	require.NoError(t, err)
	require.Equal(t, []string{"real.md"}, entryPaths(result.Entries))
}

func TestRelativeSymlinkInsideTheWorkspaceIsFollowed(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "real/x.md", "inside")
	require.NoError(t, os.Symlink("real", filepath.Join(workspace.root, "link")))

	require.Equal(t, "inside", mustRead(t, workspace, "link/x.md"))

	result, err := workspace.Write(context.Background(), "link/y.md", []byte("written"))
	require.NoError(t, err)
	require.True(t, result.Created)
	onDisk, err := os.ReadFile(filepath.Join(workspace.root, "real", "y.md"))
	require.NoError(t, err)
	require.Equal(t, "written", string(onDisk))
}

// openat2's RESOLVE_BENEATH rejects every absolute symlink, including one whose
// target is inside the workspace. The policy is pinned here because it is a
// property of the fence, not of the target.
func TestAbsoluteSymlinkIsRejectedEvenWhenItPointsInside(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "real/x.md", "inside")
	require.NoError(t, os.Symlink(filepath.Join(workspace.root, "real"), filepath.Join(workspace.root, "abs-link")))

	_, err := workspace.Read(context.Background(), "abs-link/x.md", 1, 1)
	require.ErrorIs(t, err, ErrInvalidPath)
}
