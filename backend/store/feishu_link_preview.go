package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// Feishu link preview resource kinds. The columns are CHECK-constrained to
// these values and the refresh hooks below use the same literals.
const (
	feishuLinkPreviewResourceIssue  = "issue"
	feishuLinkPreviewResourceReport = "report"
)

const (
	// feishuLinkPreviewViewerLimit is how many viewers one preview keeps and
	// how many open_ids a refresh may target.
	feishuLinkPreviewViewerLimit = 100
	// feishuLinkPreviewSuccessBackoff is how soon a requested refresh may run
	// again after a successful attempt, and feishuLinkPreviewFailureBackoff
	// after a failed one.
	feishuLinkPreviewSuccessBackoff = 5 * time.Second
	feishuLinkPreviewFailureBackoff = 30 * time.Second
	// feishuLinkPreviewHookTimeout bounds the best-effort refresh request a
	// state change runs after committing.
	feishuLinkPreviewHookTimeout = 2 * time.Second
	// feishuLinkPreviewErrorLimit bounds the stored refresh error text.
	feishuLinkPreviewErrorLimit = 1024
)

// FeishuPreviewViewer is the identity fact set a url.preview.get callback's
// open_id resolves to within one app. It is a read-only snapshot: the caller
// decides whether login, active state and issuer make the viewer eligible.
type FeishuPreviewViewer struct {
	AccountID       int64
	PrincipalID     int32
	Issuer          string
	LoginEnabled    bool
	AccountActive   bool
	PrincipalActive bool
	DisplayName     string
	PrincipalName   string
}

// ResolveFeishuPreviewViewer reads the FEISHU external account and principal an
// app-scoped open_id belongs to. It never writes and never creates an alias: an
// unknown, revoked or non-Feishu row is simply nil, and the caller falls back to
// the generic preview.
func (s *Store) ResolveFeishuPreviewViewer(ctx context.Context, appID, openID string) (*FeishuPreviewViewer, error) {
	appID = strings.TrimSpace(appID)
	openID = strings.TrimSpace(openID)
	if appID == "" || openID == "" {
		return nil, nil
	}

	var (
		accountID     int64
		principalID   int32
		issuer        string
		loginEnabled  bool
		status        int16
		displayName   string
		principalName string
		deleted       bool
		principalType string
	)
	err := s.GetDB().QueryRowContext(ctx, `
		SELECT a.id, a.principal_id, a.issuer, a.login_enabled, a.status,
		       a.display_name, COALESCE(p.name, ''), COALESCE(p.deleted, FALSE),
		       COALESCE(p.type, '')
		FROM external_identifier al
		JOIN external_account a ON a.id = al.account_id
		LEFT JOIN principal p ON p.id = a.principal_id
		WHERE al.app_id = $1 AND al.alias_kind = 'open_id' AND al.alias = $2
		  AND al.status = 1 AND a.provider = $3
		ORDER BY al.id DESC
		LIMIT 1`, appID, openID, int16(storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU)).Scan(
		&accountID, &principalID, &issuer, &loginEnabled, &status,
		&displayName, &principalName, &deleted, &principalType)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to resolve the Feishu preview viewer")
	}
	return &FeishuPreviewViewer{
		AccountID:       accountID,
		PrincipalID:     principalID,
		Issuer:          issuer,
		LoginEnabled:    loginEnabled,
		AccountActive:   storepb.ExternalAccountStatus(status) == storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE,
		PrincipalActive: !deleted && principalType == "END_USER",
		DisplayName:     displayName,
		PrincipalName:   principalName,
	}, nil
}

// UpsertFeishuLinkPreviewInput records one rendered preview: the token whose
// preview Feishu may refresh, and the viewer who saw it.
type UpsertFeishuLinkPreviewInput struct {
	WorkspaceID  string
	AppID        string
	ResourceKind string // "issue" | "report"
	ResourceID   string // bare resource id
	Token        string
	ViewerOpenID string
}

// DueFeishuLinkPreview is one preview whose resource changed and that the
// refresh worker sees nothing blocking it from updating.
type DueFeishuLinkPreview struct {
	ID           int64
	AppID        string
	Token        string
	ResourceKind string
	ResourceID   string
	Viewers      []string // up to 100, most recent first
}

// feishuLinkPreviewTokenHash is the stored lookup key of a preview token. The
// plaintext never appears in an index or a log.
func feishuLinkPreviewTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// feishuLinkPreviewTokenAAD binds a sealed preview token to its app and hash,
// so a ciphertext copied onto another row or app does not open. The hash is
// already row-unique; the app id keeps the binding explicit.
func feishuLinkPreviewTokenAAD(appID, tokenHash string) string {
	return "feishuLinkPreview/" + appID + "/" + tokenHash
}

func validateFeishuLinkPreviewResource(resourceKind, resourceID string) error {
	switch resourceKind {
	case feishuLinkPreviewResourceIssue, feishuLinkPreviewResourceReport:
	default:
		return common.Errorf(common.Invalid, "unknown Feishu link preview resource kind %q", resourceKind)
	}
	if strings.TrimSpace(resourceID) == "" {
		return common.Errorf(common.Invalid, "a Feishu link preview resource id is required")
	}
	return nil
}

func validateUpsertFeishuLinkPreviewInput(input *UpsertFeishuLinkPreviewInput) error {
	if input == nil {
		return common.Errorf(common.Invalid, "a Feishu link preview is required")
	}
	if strings.TrimSpace(input.WorkspaceID) == "" {
		return common.Errorf(common.Invalid, "a workspace id is required")
	}
	if strings.TrimSpace(input.AppID) == "" {
		return common.Errorf(common.Invalid, "a Feishu app id is required")
	}
	if err := validateFeishuLinkPreviewResource(input.ResourceKind, input.ResourceID); err != nil {
		return err
	}
	if strings.TrimSpace(input.Token) == "" {
		return common.Errorf(common.Invalid, "a Feishu link preview token is required")
	}
	if strings.TrimSpace(input.ViewerOpenID) == "" {
		return common.Errorf(common.Invalid, "a Feishu link preview viewer open_id is required")
	}
	return nil
}

const feishuLinkPreviewMarkSet = `refresh_requested_at = NOW(), last_refresh_error = '',
	refresh_attempts = 0, updated_at = NOW()`

// feishuLinkPreviewMarkByResource is the parameterised form MarkFeishuLinkPreviewRefresh
// runs. The subquery forms below resolve a row id to its public resource id in
// one statement, so an issue-only store method does not need a second read.
const (
	feishuLinkPreviewMarkByResource = `UPDATE feishu_link_preview SET ` + feishuLinkPreviewMarkSet +
		` WHERE resource_kind = $1 AND resource_id = $2`
	feishuLinkPreviewMarkForIssue = `UPDATE feishu_link_preview SET ` + feishuLinkPreviewMarkSet +
		` WHERE resource_kind = '` + feishuLinkPreviewResourceIssue + `'
		  AND resource_id IN (SELECT resource_id FROM quality_issue WHERE id = $1)`
	feishuLinkPreviewMarkForRule = `UPDATE feishu_link_preview SET ` + feishuLinkPreviewMarkSet +
		` WHERE resource_kind = '` + feishuLinkPreviewResourceIssue + `'
		  AND resource_id IN (SELECT resource_id FROM quality_issue WHERE rule_id = $1)`
	feishuLinkPreviewMarkForReport = `UPDATE feishu_link_preview SET ` + feishuLinkPreviewMarkSet +
		` WHERE resource_kind = '` + feishuLinkPreviewResourceReport + `'
		  AND resource_id IN (SELECT resource_id FROM report WHERE id = $1)`
)

// UpsertFeishuLinkPreview stores the token (hashed as the key, sealed with the
// deployment data key) and records the viewer. The same token upserted again
// refreshes its resource mapping, last-seen time and the 100-viewer cap; the
// refresh bookkeeping is left untouched.
func (s *Store) UpsertFeishuLinkPreview(ctx context.Context, input *UpsertFeishuLinkPreviewInput) error {
	if err := validateUpsertFeishuLinkPreviewInput(input); err != nil {
		return err
	}
	// The lookup columns are trimmed so the same logical value written by the
	// preview callback and read by the hooks matches; the token itself is
	// hashed verbatim because it is opaque.
	workspaceID := strings.TrimSpace(input.WorkspaceID)
	appID := strings.TrimSpace(input.AppID)
	resourceID := strings.TrimSpace(input.ResourceID)
	viewerOpenID := strings.TrimSpace(input.ViewerOpenID)
	tokenHash := feishuLinkPreviewTokenHash(input.Token)
	cipher, err := s.credentialCipher()
	if err != nil {
		return errors.Wrap(err, "failed to encrypt the Feishu link preview token")
	}
	ciphertext, err := cipher.EncryptWithAAD(input.Token, feishuLinkPreviewTokenAAD(appID, tokenHash))
	if err != nil {
		return errors.Wrap(err, "failed to encrypt the Feishu link preview token")
	}

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to begin the Feishu link preview transaction")
	}
	defer tx.Rollback()

	var previewID int64
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO feishu_link_preview
			(workspace_id, app_id, resource_kind, resource_id, token_hash, token_ciphertext)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (app_id, token_hash) DO UPDATE
		SET workspace_id = EXCLUDED.workspace_id,
		    resource_kind = EXCLUDED.resource_kind,
		    resource_id = EXCLUDED.resource_id,
		    token_ciphertext = EXCLUDED.token_ciphertext,
		    updated_at = NOW()
		RETURNING id`,
		workspaceID, appID, input.ResourceKind, resourceID,
		tokenHash, ciphertext,
	).Scan(&previewID); err != nil {
		return errors.Wrap(err, "failed to upsert the Feishu link preview")
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO feishu_link_preview_viewer (preview_id, open_id, first_seen_at, last_seen_at)
		VALUES ($1, $2, NOW(), NOW())
		ON CONFLICT (preview_id, open_id) DO UPDATE SET last_seen_at = NOW()`,
		previewID, viewerOpenID); err != nil {
		return errors.Wrap(err, "failed to record the Feishu link preview viewer")
	}

	// Keep the most recent viewers only. The ordering matches ListDue, so the
	// viewers a refresh targets are exactly the ones retained here.
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM feishu_link_preview_viewer
		WHERE preview_id = $1
		  AND id NOT IN (
		      SELECT id FROM feishu_link_preview_viewer
		      WHERE preview_id = $1
		      ORDER BY last_seen_at DESC, open_id
		      LIMIT $2
		  )`, previewID, feishuLinkPreviewViewerLimit); err != nil {
		return errors.Wrap(err, "failed to trim the Feishu link preview viewers")
	}

	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "failed to commit the Feishu link preview transaction")
	}
	return nil
}

// MarkFeishuLinkPreviewRefresh requests a refresh for every preview of one
// resource and returns how many previews were marked. The error and attempt
// count are reset so a change after a failure retries on the next worker pass.
func (s *Store) MarkFeishuLinkPreviewRefresh(ctx context.Context, resourceKind, resourceID string) (int64, error) {
	resourceID = strings.TrimSpace(resourceID)
	if err := validateFeishuLinkPreviewResource(resourceKind, resourceID); err != nil {
		return 0, err
	}
	result, err := s.GetDB().ExecContext(ctx, feishuLinkPreviewMarkByResource, resourceKind, resourceID)
	if err != nil {
		return 0, errors.Wrap(err, "failed to mark the Feishu link previews for refresh")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, errors.Wrap(err, "failed to report the marked Feishu link previews")
	}
	return affected, nil
}

type feishuLinkPreviewDueRow struct {
	id           int64
	appID        string
	tokenHash    string
	ciphertext   string
	resourceKind string
	resourceID   string
}

const feishuLinkPreviewDueStatement = `
	SELECT id, app_id, token_hash, token_ciphertext, resource_kind, resource_id
	FROM feishu_link_preview
	WHERE refresh_requested_at IS NOT NULL
	  AND (
	      last_refresh_attempt_at IS NULL
	      OR (last_refresh_error = '' AND last_refresh_attempt_at <= $1)
	      OR (last_refresh_error <> '' AND last_refresh_attempt_at <= $2)
	  )
	ORDER BY refresh_requested_at, id
	LIMIT $3`

func (s *Store) listDueFeishuLinkPreviewRows(ctx context.Context, now time.Time, limit int) ([]feishuLinkPreviewDueRow, error) {
	rows, err := s.GetDB().QueryContext(ctx, feishuLinkPreviewDueStatement,
		now.Add(-feishuLinkPreviewSuccessBackoff),
		now.Add(-feishuLinkPreviewFailureBackoff),
		limit,
	)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query the due Feishu link previews")
	}
	defer rows.Close()

	var due []feishuLinkPreviewDueRow
	for rows.Next() {
		var row feishuLinkPreviewDueRow
		if err := rows.Scan(&row.id, &row.appID, &row.tokenHash, &row.ciphertext,
			&row.resourceKind, &row.resourceID); err != nil {
			return nil, errors.Wrap(err, "failed to scan a due Feishu link preview")
		}
		due = append(due, row)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the due Feishu link previews")
	}
	return due, nil
}

// listFeishuLinkPreviewViewers loads each preview's up-to-100 viewers, most
// recent first, in one window query.
func (s *Store) listFeishuLinkPreviewViewers(ctx context.Context, previewIDs []int64) (map[int64][]string, error) {
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT preview_id, open_id
		FROM (
			SELECT preview_id, open_id,
			       ROW_NUMBER() OVER (PARTITION BY preview_id ORDER BY last_seen_at DESC, open_id) AS position
			FROM feishu_link_preview_viewer
			WHERE preview_id = ANY($1)
		) ranked
		WHERE position <= $2
		ORDER BY preview_id, position`, pq.Array(previewIDs), feishuLinkPreviewViewerLimit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query the Feishu link preview viewers")
	}
	defer rows.Close()

	viewers := make(map[int64][]string, len(previewIDs))
	for rows.Next() {
		var (
			previewID int64
			openID    string
		)
		if err := rows.Scan(&previewID, &openID); err != nil {
			return nil, errors.Wrap(err, "failed to scan a Feishu link preview viewer")
		}
		viewers[previewID] = append(viewers[previewID], openID)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the Feishu link preview viewers")
	}
	return viewers, nil
}

// ListDueFeishuLinkPreviews returns up to limit previews whose refresh is due at
// now, oldest request first, with their tokens decrypted and their most recent
// viewers. A row whose token cannot be opened with this deployment's data key is
// skipped with a warning rather than blocking the rest of the batch; it stays
// due and is reclaimed by the retention pass. A non-positive limit is a no-op.
func (s *Store) ListDueFeishuLinkPreviews(ctx context.Context, now time.Time, limit int) ([]*DueFeishuLinkPreview, error) {
	if limit <= 0 {
		return nil, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	due, err := s.listDueFeishuLinkPreviewRows(ctx, now, limit)
	if err != nil || len(due) == 0 {
		return nil, err
	}

	cipher, err := s.credentialCipher()
	if err != nil {
		return nil, errors.Wrap(err, "failed to decrypt the Feishu link preview tokens")
	}

	previews := make([]*DueFeishuLinkPreview, 0, len(due))
	previewIDs := make([]int64, 0, len(due))
	for _, row := range due {
		token, err := cipher.DecryptWithAAD(row.ciphertext, feishuLinkPreviewTokenAAD(row.appID, row.tokenHash))
		if err != nil {
			slog.Warn("Skipping a Feishu link preview whose token cannot be decrypted",
				"preview_id", row.id, "error", err)
			// The row can never be refreshed with this key. Clear its pending
			// request so it cannot starve every other due row behind the scan
			// limit; the row itself still expires with normal retention.
			if _, clearErr := s.GetDB().ExecContext(ctx, `
				UPDATE feishu_link_preview
				SET refresh_requested_at = NULL,
				    last_refresh_error = $2,
				    updated_at = NOW()
				WHERE id = $1 AND refresh_requested_at IS NOT NULL`,
				row.id, "the preview token could not be decrypted"); clearErr != nil {
				slog.Warn("failed to clear an undecryptable Feishu link preview refresh",
					"preview_id", row.id, "error", clearErr)
			}
			continue
		}
		previews = append(previews, &DueFeishuLinkPreview{
			ID:           row.id,
			AppID:        row.appID,
			Token:        token,
			ResourceKind: row.resourceKind,
			ResourceID:   row.resourceID,
		})
		previewIDs = append(previewIDs, row.id)
	}
	if len(previews) == 0 {
		return nil, nil
	}

	viewers, err := s.listFeishuLinkPreviewViewers(ctx, previewIDs)
	if err != nil {
		return nil, err
	}
	for _, preview := range previews {
		preview.Viewers = viewers[preview.ID]
	}
	return previews, nil
}

// RecordFeishuLinkPreviewRefresh records one refresh attempt's outcome in a
// single UPDATE. A success clears the pending request only when that request is
// not newer than the attempt (a state change during the call must not be
// swallowed) and stamps last_refresh_at; a failure keeps the request and the
// error so the worker retries after the failure backoff.
func (s *Store) RecordFeishuLinkPreviewRefresh(ctx context.Context, id int64, attemptedAt time.Time, refreshErr string) error {
	if id <= 0 {
		return common.Errorf(common.Invalid, "a Feishu link preview id is required")
	}
	if attemptedAt.IsZero() {
		attemptedAt = time.Now().UTC()
	}
	errText := truncateStoreText(strings.TrimSpace(refreshErr), feishuLinkPreviewErrorLimit)

	if _, err := s.GetDB().ExecContext(ctx, `
		UPDATE feishu_link_preview
		SET last_refresh_attempt_at = $2,
		    refresh_attempts = CASE WHEN $3 = '' THEN 0 ELSE refresh_attempts + 1 END,
		    last_refresh_error = $3,
		    refresh_requested_at = CASE
		        WHEN $3 = '' AND refresh_requested_at IS NOT NULL AND refresh_requested_at <= $2 THEN NULL
		        ELSE refresh_requested_at
		    END,
		    last_refresh_at = CASE WHEN $3 = '' THEN $2 ELSE last_refresh_at END,
		    updated_at = NOW()
		WHERE id = $1`, id, attemptedAt, errText); err != nil {
		return errors.Wrap(err, "failed to record the Feishu link preview refresh")
	}
	return nil
}

// DeleteExpiredFeishuLinkPreviews removes tokens created before cutoff and
// their viewers (cascade), returning how many previews were removed.
func (s *Store) DeleteExpiredFeishuLinkPreviews(ctx context.Context, cutoff time.Time) (int64, error) {
	if cutoff.IsZero() {
		return 0, common.Errorf(common.Invalid, "a cutoff is required")
	}
	result, err := s.GetDB().ExecContext(ctx,
		`DELETE FROM feishu_link_preview WHERE created_at < $1`, cutoff)
	if err != nil {
		return 0, errors.Wrap(err, "failed to delete the expired Feishu link previews")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, errors.Wrap(err, "failed to report the deleted Feishu link previews")
	}
	return affected, nil
}

// markFeishuLinkPreviewRefreshBestEffort requests a refresh after a committed
// state change. It runs on a context detached from the request's cancellation
// (a client disconnect must not drop the refresh) and only logs a failure: the
// state change is the authoritative outcome, never failed for a stale preview.
func (s *Store) markFeishuLinkPreviewRefreshBestEffort(ctx context.Context, resourceKind, resourceID string) {
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), feishuLinkPreviewHookTimeout)
	defer cancel()
	if _, err := s.MarkFeishuLinkPreviewRefresh(hookCtx, resourceKind, resourceID); err != nil {
		slog.Warn("failed to request a Feishu link preview refresh",
			"resource_kind", resourceKind, "error", err)
	}
}

// markFeishuLinkPreviewRefreshHook runs one of the subquery refresh statements
// best-effort, matching markFeishuLinkPreviewRefreshBestEffort's failure
// contract.
func (s *Store) markFeishuLinkPreviewRefreshHook(ctx context.Context, statement string, rowID int64) {
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), feishuLinkPreviewHookTimeout)
	defer cancel()
	if _, err := s.GetDB().ExecContext(hookCtx, statement, rowID); err != nil {
		slog.Warn("failed to request a Feishu link preview refresh", "error", err)
	}
}
