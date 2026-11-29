package agentsandbox

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWriteStopsAtTheFileCountBudget(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	for index := range MaxFiles {
		_, err := workspace.Write(context.Background(), fmt.Sprintf("file-%03d.md", index), []byte("x"))
		require.NoError(t, err)
	}

	_, err := workspace.Write(context.Background(), "overflow.md", []byte("x"))
	require.ErrorIs(t, err, ErrQuota)
	_, err = os.Stat(filepath.Join(workspace.root, "overflow.md"))
	require.ErrorIs(t, err, fs.ErrNotExist, "a rejected write creates nothing")
}

func TestWriteStopsAtTheWorkspaceByteBudget(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	// Fill the workspace directly on disk: the per-call write limit (256 KiB)
	// makes the public API unable to reach the 32 MiB workspace budget.
	chunk := bytes.Repeat([]byte("x"), MaxFileBytes)
	for index := range MaxWorkspaceBytes / MaxFileBytes {
		name := fmt.Sprintf("big-%d.bin", index)
		require.NoError(t, os.WriteFile(filepath.Join(workspace.root, name), chunk, 0o600))
	}

	_, err := workspace.Write(context.Background(), "new.md", []byte("x"))
	require.ErrorIs(t, err, ErrQuota)

	// Replacing a large file with less content lowers usage, so it is allowed.
	result, err := workspace.Write(context.Background(), "big-0.bin", []byte("x"))
	require.NoError(t, err)
	require.False(t, result.Created)
}

func TestReadForPublishAcceptsASmallReport(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "report.md", "# Report\n")
	data, err := workspace.ReadForPublish(context.Background(), "report.md")
	require.NoError(t, err)
	require.Equal(t, "# Report\n", string(data))
}

func TestReadForPublishRejectsUnpublishableFiles(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		path    string
		prepare func(t *testing.T, workspace *Workspace)
		wantErr error
	}{
		{
			name: "empty file",
			path: "report.md",
			prepare: func(t *testing.T, workspace *Workspace) {
				t.Helper()
				mustWrite(t, workspace, "report.md", "")
			},
		},
		{
			name: "over the publish limit",
			path: "report.md",
			prepare: func(t *testing.T, workspace *Workspace) {
				t.Helper()
				mustWrite(t, workspace, "report.md", strings.Repeat("x", MaxPublishBytes+1))
			},
			wantErr: ErrTooLarge,
		},
		{
			name: "binary file",
			path: "report.md",
			prepare: func(t *testing.T, workspace *Workspace) {
				t.Helper()
				mustWrite(t, workspace, "report.md", "report\x00body")
			},
			wantErr: ErrBinary,
		},
		{
			name: "directory",
			path: "dir",
			prepare: func(t *testing.T, workspace *Workspace) {
				t.Helper()
				mustWrite(t, workspace, "dir/child.md", "x")
			},
			wantErr: ErrNotFile,
		},
		{
			name:    "missing file",
			path:    "missing.md",
			prepare: func(*testing.T, *Workspace) {},
			wantErr: ErrNotFound,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			workspace := newTestWorkspace(t)
			tc.prepare(t, workspace)
			_, err := workspace.ReadForPublish(context.Background(), tc.path)
			if tc.wantErr == nil {
				require.ErrorContains(t, err, "empty", "an empty file has no sentinel; the message says why")
				return
			}
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}
