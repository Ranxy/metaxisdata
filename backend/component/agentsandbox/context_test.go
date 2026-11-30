package agentsandbox

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOperationsHonorACanceledContext(t *testing.T) {
	t.Parallel()

	workspace := newTestWorkspace(t)
	mustWrite(t, workspace, "a.md", "hello")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{"list", func() error { _, err := workspace.List(ctx, "", false); return err }},
		{"read", func() error { _, err := workspace.Read(ctx, "a.md", 1, 1); return err }},
		{"write", func() error { _, err := workspace.Write(ctx, "b.md", []byte("x")); return err }},
		{"edit", func() error { _, err := workspace.Edit(ctx, "a.md", "hello", "hi", false); return err }},
		{"search", func() error { _, err := workspace.Search(ctx, "hello", ".", ""); return err }},
		{"publish", func() error { _, err := workspace.ReadForPublish(ctx, "a.md"); return err }},
		{"upload", func() error { _, err := workspace.ReadForUpload(ctx, "a.md"); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, tc.call(), context.Canceled)
		})
	}
}
