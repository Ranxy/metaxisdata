//go:build integration

package qualityagent

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// feishuPreviewViewerOpenID keeps numeric ordering and lexicographic ordering aligned
// (higher index = lexicographically smaller id), so a viewer-selection tie on
// last_seen_at still keeps the newer viewer and the list order stays newest
// first however PostgreSQL breaks the tie.
func feishuPreviewViewerOpenID(sequence int64, index int) string {
	return fmt.Sprintf("ou_preview_%d_%03d", sequence, 1000-index)
}

func feishuLinkPreviewRow(t *testing.T, appID, resourceKind, resourceID string) (id int64, requestedAt sql.NullTime, attempts int32, lastAttempt sql.NullTime, lastRefresh sql.NullTime, errText string) {
	t.Helper()
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(context.Background(), `
		SELECT id, refresh_requested_at, refresh_attempts, last_refresh_attempt_at,
		       last_refresh_at, last_refresh_error
		FROM feishu_link_preview
		WHERE app_id = $1 AND resource_kind = $2 AND resource_id = $3`,
		appID, resourceKind, resourceID).Scan(&id, &requestedAt, &attempts, &lastAttempt, &lastRefresh, &errText))
	return id, requestedAt, attempts, lastAttempt, lastRefresh, errText
}

func dueFeishuLinkPreviewByID(previews []*store.DueFeishuLinkPreview, id int64) *store.DueFeishuLinkPreview {
	for _, preview := range previews {
		if preview.ID == id {
			return preview
		}
	}
	return nil
}

// The token round-trip: one token keeps its viewer list capped at the 100 most
// recent viewers, refresh marking and the attempt backoff gate the due scan, a
// success clears only the request it answered, and retention drops the row with
// its viewers.
func TestFeishuLinkPreviewTokenLifecycle(t *testing.T) {
	ctx := context.Background()
	workspaceID := externalTestWorkspaceID(t)
	sequence := fixtureSequence.Add(1)
	appID := fmt.Sprintf("cli_preview_lifecycle_%d", sequence)
	token := fmt.Sprintf("preview-token-%d", sequence)
	resourceID := fmt.Sprintf("issue_preview_%d", sequence)
	db := testEnv.Store.GetDB()
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM feishu_link_preview WHERE app_id = $1`, appID)
	})

	const viewers = 105
	for i := 0; i < viewers; i++ {
		require.NoError(t, testEnv.Store.UpsertFeishuLinkPreview(ctx, &store.UpsertFeishuLinkPreviewInput{
			WorkspaceID:  workspaceID,
			AppID:        appID,
			ResourceKind: "issue",
			ResourceID:   resourceID,
			Token:        token,
			ViewerOpenID: feishuPreviewViewerOpenID(sequence, i),
		}))
	}

	var storedViewers int
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM feishu_link_preview_viewer v
		JOIN feishu_link_preview p ON p.id = v.preview_id
		WHERE p.app_id = $1`, appID).Scan(&storedViewers))
	require.Equal(t, 100, storedViewers, "the 100 most recent viewers are kept")

	marked, err := testEnv.Store.MarkFeishuLinkPreviewRefresh(ctx, "issue", resourceID)
	require.NoError(t, err)
	require.Equal(t, int64(1), marked)
	marked, err = testEnv.Store.MarkFeishuLinkPreviewRefresh(ctx, "issue", "no-such-resource")
	require.NoError(t, err)
	require.Zero(t, marked)

	id, requestedAt, attempts, lastAttempt, lastRefresh, errText := feishuLinkPreviewRow(t, appID, "issue", resourceID)
	require.True(t, requestedAt.Valid)
	require.Zero(t, attempts)
	require.False(t, lastAttempt.Valid)
	require.False(t, lastRefresh.Valid)
	require.Empty(t, errText)

	// The first pass decrypts the token and returns the retained viewers newest
	// first: the five oldest were dropped, so index 5 is the oldest returned.
	now := time.Now().UTC()
	due, err := testEnv.Store.ListDueFeishuLinkPreviews(ctx, now, 100)
	require.NoError(t, err)
	preview := dueFeishuLinkPreviewByID(due, id)
	require.NotNil(t, preview)
	require.Equal(t, appID, preview.AppID)
	require.Equal(t, token, preview.Token)
	require.Equal(t, "issue", preview.ResourceKind)
	require.Equal(t, resourceID, preview.ResourceID)
	require.Len(t, preview.Viewers, 100)
	require.Equal(t, feishuPreviewViewerOpenID(sequence, viewers-1), preview.Viewers[0])
	require.Equal(t, feishuPreviewViewerOpenID(sequence, viewers-100), preview.Viewers[99])

	// A failed attempt records the error and keeps the request; the failure
	// backoff holds it out of the due scan for 30s.
	failedAt := time.Now().UTC()
	require.NoError(t, testEnv.Store.RecordFeishuLinkPreviewRefresh(ctx, id, failedAt, "batch_update rejected"))
	_, requestedAt, attempts, lastAttempt, lastRefresh, errText = feishuLinkPreviewRow(t, appID, "issue", resourceID)
	require.True(t, requestedAt.Valid, "a failure keeps the pending request")
	require.Equal(t, int32(1), attempts)
	require.True(t, lastAttempt.Valid)
	require.WithinDuration(t, failedAt, lastAttempt.Time, time.Millisecond)
	require.False(t, lastRefresh.Valid)
	require.Equal(t, "batch_update rejected", errText)

	due, err = testEnv.Store.ListDueFeishuLinkPreviews(ctx, failedAt.Add(20*time.Second), 100)
	require.NoError(t, err)
	require.Nil(t, dueFeishuLinkPreviewByID(due, id), "a failed attempt waits 30s")
	due, err = testEnv.Store.ListDueFeishuLinkPreviews(ctx, failedAt.Add(31*time.Second), 100)
	require.NoError(t, err)
	preview = dueFeishuLinkPreviewByID(due, id)
	require.NotNil(t, preview, "the failure retry is due after 30s")
	require.Equal(t, token, preview.Token)
	require.Len(t, preview.Viewers, 100)

	// A success clears the request it answered, stamps last_refresh_at and clears
	// the error.
	succeededAt := requestedAt.Time.Add(time.Second)
	require.NoError(t, testEnv.Store.RecordFeishuLinkPreviewRefresh(ctx, id, succeededAt, ""))
	_, requestedAt, attempts, lastAttempt, lastRefresh, errText = feishuLinkPreviewRow(t, appID, "issue", resourceID)
	require.False(t, requestedAt.Valid, "a success clears the pending request")
	require.Zero(t, attempts, "a successful refresh resets the consecutive attempt count")
	require.True(t, lastAttempt.Valid)
	require.WithinDuration(t, succeededAt, lastAttempt.Time, time.Millisecond)
	require.True(t, lastRefresh.Valid)
	require.WithinDuration(t, succeededAt, lastRefresh.Time, time.Millisecond)
	require.Empty(t, errText)
	due, err = testEnv.Store.ListDueFeishuLinkPreviews(ctx, succeededAt.Add(time.Minute), 100)
	require.NoError(t, err)
	require.Nil(t, dueFeishuLinkPreviewByID(due, id), "a satisfied request is no longer due")

	// A state change during an attempt must survive that attempt's success: the
	// request is newer than the attempt, so only the backoff window opens.
	marked, err = testEnv.Store.MarkFeishuLinkPreviewRefresh(ctx, "issue", resourceID)
	require.NoError(t, err)
	require.Equal(t, int64(1), marked)
	_, requestedAt, _, _, _, _ = feishuLinkPreviewRow(t, appID, "issue", resourceID)
	require.True(t, requestedAt.Valid)
	racedAttemptAt := requestedAt.Time.Add(-2 * time.Second)
	require.NoError(t, testEnv.Store.RecordFeishuLinkPreviewRefresh(ctx, id, racedAttemptAt, ""))
	_, requestedAt, attempts, _, _, errText = feishuLinkPreviewRow(t, appID, "issue", resourceID)
	require.True(t, requestedAt.Valid, "a newer request is not swallowed by an older success")
	require.Zero(t, attempts, "a successful attempt resets the counter even when a newer request survives it")
	require.Empty(t, errText)

	due, err = testEnv.Store.ListDueFeishuLinkPreviews(ctx, requestedAt.Time, 100)
	require.NoError(t, err)
	require.Nil(t, dueFeishuLinkPreviewByID(due, id), "the empty-error backoff is 5s")
	due, err = testEnv.Store.ListDueFeishuLinkPreviews(ctx, requestedAt.Time.Add(3*time.Second), 100)
	require.NoError(t, err)
	require.NotNil(t, dueFeishuLinkPreviewByID(due, id), "a pending request is due after the 5s backoff")

	// Retention removes the preview row and cascades its viewers.
	oldResourceID := fmt.Sprintf("report_preview_%d", sequence)
	oldToken := fmt.Sprintf("preview-old-token-%d", sequence)
	require.NoError(t, testEnv.Store.UpsertFeishuLinkPreview(ctx, &store.UpsertFeishuLinkPreviewInput{
		WorkspaceID:  workspaceID,
		AppID:        appID,
		ResourceKind: "report",
		ResourceID:   oldResourceID,
		Token:        oldToken,
		ViewerOpenID: feishuPreviewViewerOpenID(sequence, viewers),
	}))
	oldID, _, _, _, _, _ := feishuLinkPreviewRow(t, appID, "report", oldResourceID)
	_, err = db.ExecContext(ctx, `UPDATE feishu_link_preview SET created_at = $2 WHERE id = $1`,
		oldID, time.Now().UTC().Add(-48*time.Hour))
	require.NoError(t, err)

	deleted, err := testEnv.Store.DeleteExpiredFeishuLinkPreviews(ctx, time.Now().UTC().Add(-24*time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(1), deleted)
	var remaining int
	require.NoError(t, db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM feishu_link_preview_viewer WHERE preview_id = $1`, oldID).Scan(&remaining))
	require.Zero(t, remaining, "deleting a preview cascades its viewers")
}

// Viewer resolution is a read-only alias lookup that returns facts, not a
// decision: login, active flags, issuer and names come back so the caller can
// apply its own eligibility rule, and an unknown or non-Feishu alias is nil.
func TestFeishuLinkPreviewViewerResolution(t *testing.T) {
	ctx := context.Background()
	owner := newIntegrationMember(t, "preview-viewer", "Preview Viewer")
	principalID := int32(owner.ID)
	sequence := fixtureSequence.Add(1)
	appID := fmt.Sprintf("cli_preview_viewer_%d", sequence)
	openID := fmt.Sprintf("ou_preview_viewer_%d", sequence)
	issuer := fmt.Sprintf("tenant_preview_%d", sequence)
	subject := fmt.Sprintf("on_preview_%d", sequence)
	accountResourceID := fmt.Sprintf("ext_preview_%d", sequence)
	db := testEnv.Store.GetDB()

	var accountID int64
	require.NoError(t, db.QueryRowContext(ctx, `
		INSERT INTO external_account
			(resource_id, principal_id, provider, issuer, subject, display_name, status, login_enabled)
		VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE)
		RETURNING id`,
		accountResourceID, principalID,
		int16(storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU),
		issuer, subject, "Preview Display",
		int16(storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE),
	).Scan(&accountID))
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM external_account WHERE id = $1`, accountID)
	})
	require.NoError(t, db.QueryRowContext(ctx, `
		INSERT INTO external_identifier (account_id, app_id, alias_kind, alias, display_name, status)
		VALUES ($1, $2, 'open_id', $3, 'Alias Display', $4)
		RETURNING id`,
		accountID, appID, openID,
		int16(storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE),
	).Scan(new(int64)))
	var lastSeenAt time.Time
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT last_seen_at FROM external_identifier WHERE app_id = $1 AND alias = $2`, appID, openID).Scan(&lastSeenAt))

	viewer, err := testEnv.Store.ResolveFeishuPreviewViewer(ctx, appID, openID)
	require.NoError(t, err)
	require.NotNil(t, viewer)
	require.Equal(t, accountID, viewer.AccountID)
	require.Equal(t, principalID, viewer.PrincipalID)
	require.Equal(t, issuer, viewer.Issuer)
	require.True(t, viewer.LoginEnabled)
	require.True(t, viewer.AccountActive)
	require.True(t, viewer.PrincipalActive)
	require.Equal(t, "Preview Display", viewer.DisplayName)
	require.Equal(t, "Preview Viewer", viewer.PrincipalName)

	// Read-only: resolving must not touch the alias's seen timestamps.
	var afterSeenAt time.Time
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT last_seen_at FROM external_identifier WHERE app_id = $1 AND alias = $2`, appID, openID).Scan(&afterSeenAt))
	require.WithinDuration(t, lastSeenAt, afterSeenAt, time.Microsecond)

	for name, pair := range map[string][2]string{
		"other app":    {appID + "_other", openID},
		"other openid": {appID, openID + "_other"},
	} {
		viewer, err = testEnv.Store.ResolveFeishuPreviewViewer(ctx, pair[0], pair[1])
		require.NoError(t, err, name)
		require.Nil(t, viewer, name)
	}

	// Each fact is reported rather than pre-decided.
	_, err = db.ExecContext(ctx, `UPDATE external_account SET login_enabled = FALSE WHERE id = $1`, accountID)
	require.NoError(t, err)
	viewer, err = testEnv.Store.ResolveFeishuPreviewViewer(ctx, appID, openID)
	require.NoError(t, err)
	require.NotNil(t, viewer)
	require.False(t, viewer.LoginEnabled)
	require.True(t, viewer.AccountActive)
	require.True(t, viewer.PrincipalActive)
	_, err = db.ExecContext(ctx, `UPDATE external_account SET login_enabled = TRUE WHERE id = $1`, accountID)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `UPDATE external_account SET status = $2 WHERE id = $1`,
		accountID, int16(storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_REVOKED))
	require.NoError(t, err)
	viewer, err = testEnv.Store.ResolveFeishuPreviewViewer(ctx, appID, openID)
	require.NoError(t, err)
	require.NotNil(t, viewer)
	require.False(t, viewer.AccountActive)
	require.True(t, viewer.PrincipalActive)
	_, err = db.ExecContext(ctx, `UPDATE external_account SET status = $2 WHERE id = $1`,
		accountID, int16(storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE))
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `UPDATE principal SET deleted = TRUE WHERE id = $1`, principalID)
	require.NoError(t, err)
	viewer, err = testEnv.Store.ResolveFeishuPreviewViewer(ctx, appID, openID)
	require.NoError(t, err)
	require.NotNil(t, viewer)
	require.False(t, viewer.PrincipalActive)
	_, err = db.ExecContext(ctx, `UPDATE principal SET deleted = FALSE WHERE id = $1`, principalID)
	require.NoError(t, err)

	// A revoked alias is no viewer, and neither is an account of another provider.
	_, err = db.ExecContext(ctx, `UPDATE external_identifier SET status = $2 WHERE app_id = $1 AND alias = $3`,
		appID, int16(storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_REVOKED), openID)
	require.NoError(t, err)
	viewer, err = testEnv.Store.ResolveFeishuPreviewViewer(ctx, appID, openID)
	require.NoError(t, err)
	require.Nil(t, viewer)
	_, err = db.ExecContext(ctx, `UPDATE external_identifier SET status = $2 WHERE app_id = $1 AND alias = $3`,
		appID, int16(storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE), openID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE external_account SET provider = $2 WHERE id = $1`,
		accountID, int16(storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP))
	require.NoError(t, err)
	viewer, err = testEnv.Store.ResolveFeishuPreviewViewer(ctx, appID, openID)
	require.NoError(t, err)
	require.Nil(t, viewer)
}

// Every state change that alters what an issue or report preview renders marks
// the matching preview for refresh and resets its failure bookkeeping, while an
// unrelated resource or a non-changing rule edit stays untouched.
func TestFeishuLinkPreviewRefreshHooks(t *testing.T) {
	ctx := context.Background()
	workspaceID := externalTestWorkspaceID(t)
	owner := newIntegrationMember(t, "preview-hooks", "Preview Hooks")
	ownerID := int32(owner.ID)
	sequence := fixtureSequence.Add(1)
	appID := fmt.Sprintf("cli_preview_hooks_%d", sequence)
	db := testEnv.Store.GetDB()
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM feishu_link_preview WHERE app_id = $1`, appID)
	})
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `
			DELETE FROM quality_issue
			WHERE resource_id IN ($1, $2)`,
			fmt.Sprintf("issue_preview_hooks_a_%d", sequence),
			fmt.Sprintf("issue_preview_hooks_b_%d", sequence))
		_, _ = db.ExecContext(context.Background(), `
			DELETE FROM quality_rule
			WHERE resource_id IN ($1, $2)`,
			fmt.Sprintf("rule_preview_hooks_a_%d", sequence),
			fmt.Sprintf("rule_preview_hooks_b_%d", sequence))
	})

	newRule := func(label string) int64 {
		var ruleID int64
		require.NoError(t, db.QueryRowContext(ctx, `
			INSERT INTO quality_rule
				(resource_id, title, dimension, rule_type, target_guid, target_type, severity)
			VALUES ($1, $2, 1, 1, 'target_preview', 1, 1)
			RETURNING id`,
			fmt.Sprintf("rule_preview_hooks_%s_%d", label, sequence), "Preview rule "+label).Scan(&ruleID))
		return ruleID
	}
	ruleA := newRule("a")
	ruleB := newRule("b")
	newIssue := func(label string, ruleID int64) *store.QualityIssueMessage {
		resourceID := fmt.Sprintf("issue_preview_hooks_%s_%d", label, sequence)
		issue, err := testEnv.Store.OpenQualityIssue(ctx, &store.QualityIssueMessage{
			ResourceID: resourceID,
			RuleID:     ruleID,
			TargetGUID: "target_preview",
			TargetType: storepb.MetaType_TABLE,
			Severity:   storepb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		})
		require.NoError(t, err)
		require.NotNil(t, issue)
		return issue
	}
	issueA := newIssue("a", ruleA)
	issueB := newIssue("b", ruleB)

	previewIssue := func(issue *store.QualityIssueMessage, token string) {
		require.NoError(t, testEnv.Store.UpsertFeishuLinkPreview(ctx, &store.UpsertFeishuLinkPreviewInput{
			WorkspaceID:  workspaceID,
			AppID:        appID,
			ResourceKind: "issue",
			ResourceID:   issue.ResourceID,
			Token:        token,
			ViewerOpenID: fmt.Sprintf("ou_preview_hooks_%d", sequence),
		}))
	}
	previewIssue(issueA, fmt.Sprintf("preview-hooks-a-%d", sequence))
	previewIssue(issueB, fmt.Sprintf("preview-hooks-b-%d", sequence))

	// A previous failure must be cleared, the attempts reset and the request
	// stamped by the next state change.
	seedFailure := func(resourceKind, resourceID string) {
		_, err := db.ExecContext(ctx, `
			UPDATE feishu_link_preview
			SET refresh_requested_at = NULL, last_refresh_error = 'previous failure',
			    refresh_attempts = 4, last_refresh_attempt_at = NOW()
			WHERE app_id = $1 AND resource_kind = $2 AND resource_id = $3`,
			appID, resourceKind, resourceID)
		require.NoError(t, err)
	}
	requireMarked := func(resourceKind, resourceID string, want bool) {
		t.Helper()
		_, requestedAt, attempts, _, _, errText := feishuLinkPreviewRow(t, appID, resourceKind, resourceID)
		require.Equal(t, want, requestedAt.Valid, "refresh_requested_at for %s %s", resourceKind, resourceID)
		if want {
			require.Zero(t, attempts)
			require.Empty(t, errText)
		}
	}
	seedFailure("issue", issueA.ResourceID)
	seedFailure("issue", issueB.ResourceID)

	// Acknowledge, resolve and a management patch each mark the issue preview.
	require.NoError(t, testEnv.Store.AcknowledgeQualityIssue(ctx, issueA.ID, ownerID, time.Now().UTC()))
	requireMarked("issue", issueA.ResourceID, true)
	requireMarked("issue", issueB.ResourceID, false)

	seedFailure("issue", issueA.ResourceID)
	require.NoError(t, testEnv.Store.ResolveQualityIssue(ctx, issueA.ID,
		storepb.QualityResolutionReason_QUALITY_RESOLUTION_REASON_NO_ACTION_NEEDED, "preview test", time.Now().UTC()))
	requireMarked("issue", issueA.ResourceID, true)

	seedFailure("issue", issueA.ResourceID)
	note := "updated while resolved"
	_, err := testEnv.Store.UpdateQualityIssue(ctx, issueA.ResourceID, &store.UpdateQualityIssueMessage{ResolutionNote: &note})
	require.NoError(t, err)
	requireMarked("issue", issueA.ResourceID, true)

	// Renaming a rule refreshes previews of its issues only.
	seedFailure("issue", issueA.ResourceID)
	seedFailure("issue", issueB.ResourceID)
	newTitle := "Renamed preview rule"
	_, err = testEnv.Store.UpdateQualityRule(ctx, fmt.Sprintf("rule_preview_hooks_a_%d", sequence),
		&store.UpdateQualityRuleMessage{Title: &newTitle})
	require.NoError(t, err)
	requireMarked("issue", issueA.ResourceID, true)
	requireMarked("issue", issueB.ResourceID, false)

	// Rewriting the same title is not a change; nothing is marked.
	seedFailure("issue", issueA.ResourceID)
	sameTitle := newTitle
	_, err = testEnv.Store.UpdateQualityRule(ctx, fmt.Sprintf("rule_preview_hooks_a_%d", sequence),
		&store.UpdateQualityRuleMessage{Title: &sameTitle})
	require.NoError(t, err)
	requireMarked("issue", issueA.ResourceID, false)

	// Soft-deleting a report marks the report preview.
	report, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:           fmt.Sprintf("report_preview_hooks_%d", sequence),
		WorkspaceID:          workspaceID,
		OwnerPrincipalID:     ownerID,
		CreatedByPrincipalID: ownerID,
		Source:               store.ReportSourceSystem,
		Title:                "Preview report",
		ContentType:          "text/html",
		SizeBytes:            4,
		SHA256:               []byte("preview-report-hash"),
		BlobStore:            "test",
		BlobKey:              fmt.Sprintf("preview-hooks-%d", sequence),
	})
	require.NoError(t, err)
	require.True(t, created)
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM report WHERE id = $1`, report.ID)
	})
	require.NoError(t, testEnv.Store.UpsertFeishuLinkPreview(ctx, &store.UpsertFeishuLinkPreviewInput{
		WorkspaceID:  workspaceID,
		AppID:        appID,
		ResourceKind: "report",
		ResourceID:   report.ResourceID,
		Token:        fmt.Sprintf("preview-hooks-report-%d", sequence),
		ViewerOpenID: fmt.Sprintf("ou_preview_hooks_report_%d", sequence),
	}))
	seedFailure("report", report.ResourceID)
	require.NoError(t, testEnv.Store.SoftDeleteReport(ctx, report.ID, time.Now().UTC()))
	requireMarked("report", report.ResourceID, true)
}

func TestFeishuLinkPreviewUndecryptableRowDoesNotStarveRefresh(t *testing.T) {
	ctx := context.Background()
	workspaceID := externalTestWorkspaceID(t)
	sequence := fixtureSequence.Add(1)
	appID := fmt.Sprintf("cli_preview_bad_%d", sequence)
	db := testEnv.Store.GetDB()
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM feishu_link_preview WHERE app_id = $1`, appID)
	})

	for _, resourceID := range []string{"bad", "good"} {
		require.NoError(t, testEnv.Store.UpsertFeishuLinkPreview(ctx, &store.UpsertFeishuLinkPreviewInput{
			WorkspaceID:  workspaceID,
			AppID:        appID,
			ResourceKind: "issue",
			ResourceID:   resourceID,
			Token:        fmt.Sprintf("token-%s-%d", resourceID, sequence),
			ViewerOpenID: fmt.Sprintf("ou_%s_%d", resourceID, sequence),
		}))
	}
	badID, _, _, _, _, _ := feishuLinkPreviewRow(t, appID, "issue", "bad")
	goodID, _, _, _, _, _ := feishuLinkPreviewRow(t, appID, "issue", "good")
	// Corrupt the older row's ciphertext and make both due; the bad row must not
	// consume the scan forever.
	_, err := db.ExecContext(ctx, `
		UPDATE feishu_link_preview
		SET token_ciphertext = 'not-a-valid-token',
		    refresh_requested_at = NOW() - INTERVAL '2 minutes'
		WHERE id = $1`, badID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `
		UPDATE feishu_link_preview
		SET refresh_requested_at = NOW() - INTERVAL '1 minute'
		WHERE id = $1`, goodID)
	require.NoError(t, err)

	due, err := testEnv.Store.ListDueFeishuLinkPreviews(ctx, time.Now().UTC(), 20)
	require.NoError(t, err)
	require.NotNil(t, dueFeishuLinkPreviewByID(due, goodID), "a healthy due row is still returned")
	require.Nil(t, dueFeishuLinkPreviewByID(due, badID), "an undecryptable row is skipped")
	_, requestedAt, _, _, _, errText := feishuLinkPreviewRow(t, appID, "issue", "bad")
	require.False(t, requestedAt.Valid, "the undecryptable row no longer occupies the due scan")
	require.Contains(t, errText, "could not be decrypted")
}
