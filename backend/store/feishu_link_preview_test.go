package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// The pinned digest and AAD prefix are what make a stored token row readable
// after an upgrade: changing either silently orphans every existing token.
func TestFeishuLinkPreviewTokenHashAndAAD(t *testing.T) {
	t.Parallel()

	hash := feishuLinkPreviewTokenHash("preview-token")
	require.Equal(t, "76dac3d27654e6d336c99ebb4e0f1bfe83c20accfb3775aed15bfd94fe1bf8b2", hash)
	sum := sha256.Sum256([]byte("preview-token"))
	require.Equal(t, hex.EncodeToString(sum[:]), hash)
	require.NotEqual(t, hash, feishuLinkPreviewTokenHash("another-token"))

	aad := feishuLinkPreviewTokenAAD("cli_app", hash)
	require.Equal(t, "feishuLinkPreview/cli_app/"+hash, aad)
	require.NotEqual(t, aad, feishuLinkPreviewTokenAAD("cli_other", hash))

	// A token sealed for one app does not open under another app's binding.
	cipher := newTestCipher(t)
	sealed, err := cipher.EncryptWithAAD("preview-token", aad)
	require.NoError(t, err)
	plaintext, err := cipher.DecryptWithAAD(sealed, aad)
	require.NoError(t, err)
	require.Equal(t, "preview-token", plaintext)
	_, err = cipher.DecryptWithAAD(sealed, feishuLinkPreviewTokenAAD("cli_other", hash))
	require.Error(t, err)
}

func TestUpsertFeishuLinkPreviewValidatesInput(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	stores := &Store{}
	valid := UpsertFeishuLinkPreviewInput{
		WorkspaceID:  "ws",
		AppID:        "cli_app",
		ResourceKind: "issue",
		ResourceID:   "issue-1",
		Token:        "preview-token",
		ViewerOpenID: "ou_viewer",
	}

	for name, input := range map[string]UpsertFeishuLinkPreviewInput{
		"missing workspace": {AppID: valid.AppID, ResourceKind: valid.ResourceKind, ResourceID: valid.ResourceID, Token: valid.Token, ViewerOpenID: valid.ViewerOpenID},
		"blank workspace":   {WorkspaceID: "  ", AppID: valid.AppID, ResourceKind: valid.ResourceKind, ResourceID: valid.ResourceID, Token: valid.Token, ViewerOpenID: valid.ViewerOpenID},
		"missing app":       {WorkspaceID: valid.WorkspaceID, ResourceKind: valid.ResourceKind, ResourceID: valid.ResourceID, Token: valid.Token, ViewerOpenID: valid.ViewerOpenID},
		"missing kind":      {WorkspaceID: valid.WorkspaceID, AppID: valid.AppID, ResourceID: valid.ResourceID, Token: valid.Token, ViewerOpenID: valid.ViewerOpenID},
		"unknown kind":      {WorkspaceID: valid.WorkspaceID, AppID: valid.AppID, ResourceKind: "agent", ResourceID: valid.ResourceID, Token: valid.Token, ViewerOpenID: valid.ViewerOpenID},
		"missing resource":  {WorkspaceID: valid.WorkspaceID, AppID: valid.AppID, ResourceKind: valid.ResourceKind, Token: valid.Token, ViewerOpenID: valid.ViewerOpenID},
		"missing token":     {WorkspaceID: valid.WorkspaceID, AppID: valid.AppID, ResourceKind: valid.ResourceKind, ResourceID: valid.ResourceID, ViewerOpenID: valid.ViewerOpenID},
		"blank token":       {WorkspaceID: valid.WorkspaceID, AppID: valid.AppID, ResourceKind: valid.ResourceKind, ResourceID: valid.ResourceID, Token: "  ", ViewerOpenID: valid.ViewerOpenID},
		"missing viewer":    {WorkspaceID: valid.WorkspaceID, AppID: valid.AppID, ResourceKind: valid.ResourceKind, ResourceID: valid.ResourceID, Token: valid.Token},
		"blank viewer":      {WorkspaceID: valid.WorkspaceID, AppID: valid.AppID, ResourceKind: valid.ResourceKind, ResourceID: valid.ResourceID, Token: valid.Token, ViewerOpenID: "\t"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			input := input
			err := stores.UpsertFeishuLinkPreview(ctx, &input)
			require.Error(t, err)
			require.Equal(t, common.Invalid, common.ErrorCode(err), "validation must refuse before touching the database")
		})
	}

	require.Error(t, stores.UpsertFeishuLinkPreview(ctx, nil))

	// A valid input gets past validation; it fails on the missing cipher rather
	// than on validation, which is what proves every rejection above is
	// validation and not a database or cipher error.
	err := stores.UpsertFeishuLinkPreview(ctx, &valid)
	require.Error(t, err)
	require.NotEqual(t, common.Invalid, common.ErrorCode(err))
}

func TestFeishuLinkPreviewOtherInputsValidate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	stores := &Store{}

	for name, resourceKind := range map[string]string{"empty": "", "unknown": "agent"} {
		_, err := stores.MarkFeishuLinkPreviewRefresh(ctx, resourceKind, "id-1")
		require.Equal(t, common.Invalid, common.ErrorCode(err), name)
	}
	_, err := stores.MarkFeishuLinkPreviewRefresh(ctx, "issue", "  ")
	require.Equal(t, common.Invalid, common.ErrorCode(err))

	require.Equal(t, common.Invalid, common.ErrorCode(stores.RecordFeishuLinkPreviewRefresh(ctx, 0, time.Now(), "")))
	require.Equal(t, common.Invalid, common.ErrorCode(stores.RecordFeishuLinkPreviewRefresh(ctx, -1, time.Now(), "")))

	_, err = stores.DeleteExpiredFeishuLinkPreviews(ctx, time.Time{})
	require.Equal(t, common.Invalid, common.ErrorCode(err))

	// A non-positive limit is a no-op, matching the other due-claim queries.
	for _, limit := range []int{0, -1} {
		due, err := stores.ListDueFeishuLinkPreviews(ctx, time.Now(), limit)
		require.NoError(t, err)
		require.Empty(t, due)
	}

	// Missing callback facts resolve to no viewer without a query.
	for _, pair := range [][2]string{{"", "ou_1"}, {"cli_app", ""}, {"  ", "ou_1"}, {"cli_app", " \t"}} {
		viewer, err := stores.ResolveFeishuPreviewViewer(ctx, pair[0], pair[1])
		require.NoError(t, err)
		require.Nil(t, viewer)
	}
}
