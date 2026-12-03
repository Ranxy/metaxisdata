//go:build integration

package qualityagent

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// TestQualityAgentHTTPReportPublicLink drives the anonymous link surface through
// the real server: the workspace switch gates creation, an unauthenticated client
// reads metadata and bytes by token alone, rotation invalidates the old token, the
// token never reaches the audit ledger, revocation closes the link, and the SPA
// shell carries the no-store/noindex/no-referrer headers.
func TestQualityAgentHTTPReportPublicLink(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	adminToken := testEnv.AdminToken()
	client := &http.Client{Timeout: 30 * time.Second}
	reports := v1connect.NewReportServiceClient(client, testEnv.BaseURL)
	users := v1connect.NewUserServiceClient(client, testEnv.BaseURL)
	settings := v1connect.NewSettingServiceClient(client, testEnv.BaseURL)

	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)
	current, err := users.GetCurrentUser(ctx, withToken(adminToken, &emptypb.Empty{}))
	require.NoError(t, err)
	ownerID, err := common.GetUserID(current.Msg.GetName())
	require.NoError(t, err)

	// A report row plus its bytes, created through the same two-phase store path a
	// publish uses; there is no creation RPC by design.
	content := []byte("# Public link report\n\none fact\n")
	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	row, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:       resourceID,
		WorkspaceID:      workspaceID,
		OwnerPrincipalID: int32(ownerID),
		Source:           store.ReportSourceSystem,
		Title:            "Public link report",
		ContentType:      "text/markdown",
		SizeBytes:        int64(len(content)),
		SHA256:           sum[:],
		BlobStore:        filestore.BackendPostgres,
		BlobKey:          resourceID,
		IdempotencyKey:   "it-report-public-link:" + resourceID,
	})
	require.NoError(t, err)
	require.True(t, created)
	reportName := common.FormatReport(workspaceID, resourceID)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM report WHERE id = $1`, row.ID)
		_ = testEnv.Store.DeleteFileBlob(cleanupCtx, resourceID)
		setReportPublicLinks(cleanupCtx, t, settings, adminToken, false)
	})
	require.NoError(t, testEnv.Store.PutFileBlob(ctx, resourceID, content))
	require.NoError(t, testEnv.Store.MarkReportReady(ctx, row.ID))

	// The switch is off by default, so creation is refused before anything is
	// written, and no link can be read.
	setReportPublicLinks(ctx, t, settings, adminToken, false)
	_, err = reports.CreateReportShareLink(ctx, withToken(adminToken,
		&v1pb.CreateReportShareLinkRequest{Report: reportName}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err),
		"creating a public link while the workspace switch is off must be refused: %v", err)

	setReportPublicLinks(ctx, t, settings, adminToken, true)
	createdLink, err := reports.CreateReportShareLink(ctx, withToken(adminToken,
		&v1pb.CreateReportShareLinkRequest{Report: reportName}))
	require.NoError(t, err)
	firstToken := createdLink.Msg.GetToken()
	require.Len(t, firstToken, 43, "a token is 32 random bytes in base64url")
	_, err = base64.RawURLEncoding.DecodeString(firstToken)
	require.NoError(t, err)
	require.True(t, createdLink.Msg.GetReport().GetSharing().GetLink().GetExists())
	require.Len(t, createdLink.Msg.GetReport().GetSharing().GetLink().GetFingerprint(), 6)
	require.True(t, createdLink.Msg.GetReport().GetSharing().GetPublicLinksEnabled())

	// An unauthenticated client reads metadata and bytes by presenting the token
	// in the POST body. The shared projection carries no internal identity.
	anonymous := v1connect.NewReportServiceClient(&http.Client{Timeout: 30 * time.Second}, testEnv.BaseURL)
	shared, err := anonymous.GetSharedReport(ctx, connect.NewRequest(&v1pb.GetSharedReportRequest{Token: firstToken}))
	require.NoError(t, err)
	require.Equal(t, "Public link report", shared.Msg.GetTitle())
	require.Equal(t, current.Msg.GetTitle(), shared.Msg.GetOwnerDisplayName())

	sharedContent, err := anonymous.GetSharedReportContent(ctx, connect.NewRequest(&v1pb.GetSharedReportContentRequest{Token: firstToken}))
	require.NoError(t, err)
	require.Equal(t, string(content), string(sharedContent.Msg.GetContent()))
	require.Equal(t, "text/markdown", sharedContent.Msg.GetContentType())

	// Rotating revokes the previous token in the same write.
	rotated, err := reports.CreateReportShareLink(ctx, withToken(adminToken,
		&v1pb.CreateReportShareLinkRequest{Report: reportName}))
	require.NoError(t, err)
	secondToken := rotated.Msg.GetToken()
	require.NotEqual(t, firstToken, secondToken)
	for _, read := range []func() error{
		func() error {
			_, err := anonymous.GetSharedReport(ctx, connect.NewRequest(&v1pb.GetSharedReportRequest{Token: firstToken}))
			return err
		},
		func() error {
			_, err := anonymous.GetSharedReportContent(ctx, connect.NewRequest(&v1pb.GetSharedReportContentRequest{Token: firstToken}))
			return err
		},
	} {
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(read()),
			"a rotated-away token answers the same NotFound as an unknown one")
	}
	_, err = anonymous.GetSharedReport(ctx, connect.NewRequest(&v1pb.GetSharedReportRequest{Token: secondToken}))
	require.NoError(t, err)

	// The ledger records the action and not the credential.
	var leaked int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM audit_log
		WHERE payload->>'method' = $1 AND payload::text LIKE '%' || $2 || '%'`,
		"/metaxisdata.v1.ReportService/CreateReportShareLink", secondToken).Scan(&leaked))
	require.Zero(t, leaked, "the plaintext token must not reach the audit ledger")
	var audited int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM audit_log WHERE payload->>'method' = $1`,
		"/metaxisdata.v1.ReportService/CreateReportShareLink").Scan(&audited))
	require.NotZero(t, audited, "creating a link is audited")

	// Revocation closes the link, and switching the workspace off would too.
	revoked, err := reports.RevokeReportShareLink(ctx, withToken(adminToken,
		&v1pb.RevokeReportShareLinkRequest{Report: reportName}))
	require.NoError(t, err)
	require.True(t, revoked.Msg.GetReport().GetSharing().GetLink().GetRevoked())
	_, err = anonymous.GetSharedReportContent(ctx, connect.NewRequest(&v1pb.GetSharedReportContentRequest{Token: secondToken}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// The /share/:token shell is served as a credential-bearing document: never
	// cached, indexed or used as a referrer.
	shell, err := client.Get(testEnv.BaseURL + "/share/" + secondToken)
	require.NoError(t, err)
	defer func() { _ = shell.Body.Close() }()
	require.Equal(t, "no-store", shell.Header.Get("Cache-Control"))
	require.Equal(t, "noindex", shell.Header.Get("X-Robots-Tag"))
	require.Equal(t, "no-referrer", shell.Header.Get("Referrer-Policy"))
}

// setReportPublicLinks writes the workspace switch through the settings API, the
// same path an administrator's settings page takes.
func setReportPublicLinks(ctx context.Context, t *testing.T, settings v1connect.SettingServiceClient, token string, enabled bool) {
	t.Helper()
	profile, err := settings.GetWorkspaceProfileSetting(ctx, connect.NewRequest(&v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	dataQuality := profile.Msg.GetDataQuality()
	require.NotNil(t, dataQuality)
	dataQuality.ReportPublicLinksEnabled = enabled
	_, err = settings.UpdateWorkspaceProfileSetting(ctx, withToken(token, &v1pb.UpdateWorkspaceProfileSettingRequest{
		Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: dataQuality},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
	}))
	require.NoError(t, err)
}

// Revoking a link takes the report row lock, so it serializes with a rotate: a
// revoke that starts while a rotate holds the row must revoke the link the rotate
// wrote, instead of answering success while a new token stays live.
func TestReportShareLinkRevokeSerializesWithARotate(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	db := testEnv.Store.GetDB()
	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)
	content := []byte("# Link race\n")
	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	row, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:     resourceID,
		WorkspaceID:    workspaceID,
		Source:         store.ReportSourceSystem,
		Title:          "Link race",
		ContentType:    "text/markdown",
		SizeBytes:      int64(len(content)),
		SHA256:         sum[:],
		BlobStore:      filestore.BackendPostgres,
		BlobKey:        resourceID,
		IdempotencyKey: "it-link-race:" + resourceID,
	})
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, testEnv.Store.PutFileBlob(ctx, resourceID, content))
	require.NoError(t, testEnv.Store.MarkReportReady(ctx, row.ID))
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM report WHERE id = $1`, row.ID)
		_ = testEnv.Store.DeleteFileBlob(cleanupCtx, resourceID)
	})

	firstHash := sha256.Sum256([]byte("first-token"))
	_, err = testEnv.Store.ReplaceReportShareLink(ctx, row.ID, firstHash[:], "fingerprint-1", 0, nil)
	require.NoError(t, err)

	// Hold the report row the way a rotate does; the revoke must park on it.
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	var locked int64
	require.NoError(t, tx.QueryRowContext(ctx,
		`SELECT id FROM report WHERE id = $1 FOR UPDATE`, row.ID).Scan(&locked))
	type revokeResult struct {
		live bool
		err  error
	}
	revoked := make(chan revokeResult, 1)
	go func() {
		live, revokeErr := testEnv.Store.RevokeReportShareLink(ctx, row.ID)
		revoked <- revokeResult{live: live, err: revokeErr}
	}()
	require.Eventually(t, func() bool {
		var parked int
		queryErr := db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'
				AND query LIKE '%FROM report%' AND query LIKE '%FOR UPDATE%'`).Scan(&parked)
		return queryErr == nil && parked > 0
	}, 10*time.Second, 10*time.Millisecond,
		"the revoke never parked on the report row lock")

	// Commit a rotate under the lock: revoke the live link, then insert a new one.
	_, err = tx.ExecContext(ctx,
		`UPDATE report_share_link SET revoked_at = NOW() WHERE report_id = $1 AND revoked_at IS NULL`, row.ID)
	require.NoError(t, err)
	secondHash := sha256.Sum256([]byte("second-token"))
	_, err = tx.ExecContext(ctx, `
		INSERT INTO report_share_link (report_id, token_hash, token_fingerprint)
		VALUES ($1, $2, 'fingerprint-2')`, row.ID, secondHash[:])
	require.NoError(t, err)
	require.NoError(t, tx.Commit())

	select {
	case result := <-revoked:
		require.NoError(t, result.err)
		require.True(t, result.live, "the revoke saw the rotated link")
	case <-time.After(10 * time.Second):
		t.Fatal("the revoke stayed blocked after the rotate committed")
	}
	var live int
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM report_share_link WHERE report_id = $1 AND revoked_at IS NULL`, row.ID).Scan(&live))
	require.Zero(t, live, "no token is live after the revoke")
}
