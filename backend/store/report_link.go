package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// ReportShareLinkMessage is one anonymous public link row. The token itself is
// never stored: token_hash is the lookup key and token_fingerprint is the short
// display value the owner and the audit trail see.
type ReportShareLinkMessage struct {
	ID                   int64
	ReportID             int64
	TokenHash            []byte
	TokenFingerprint     string
	CreatedByPrincipalID int32
	ExpiresAt            *time.Time
	RevokedAt            *time.Time
	CreatedAt            time.Time
}

// Active reports whether the link may still resolve a report at now: it was not
// revoked and has not expired. The report's own state (READY, not deleted) and
// the workspace switch are separate checks.
func (m *ReportShareLinkMessage) Active(now time.Time) bool {
	if m == nil || m.RevokedAt != nil {
		return false
	}
	return m.ExpiresAt == nil || now.Before(*m.ExpiresAt)
}

const reportShareLinkColumns = `id, report_id, token_hash, token_fingerprint,
	COALESCE(created_by_principal_id, 0), expires_at, revoked_at, created_at`

// ReplaceReportShareLink rotates a report's public link: it revokes every link
// that is still live and inserts the new digest in one transaction, so a caller
// can never observe two valid tokens for one report.
func (s *Store) ReplaceReportShareLink(ctx context.Context, reportID int64, tokenHash []byte, fingerprint string, createdByPrincipalID int32, expiresAt *time.Time) (*ReportShareLinkMessage, error) {
	if reportID <= 0 || len(tokenHash) == 0 || fingerprint == "" {
		return nil, common.Errorf(common.Invalid, "a report, a token digest and a fingerprint are required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the share link transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var exists int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM report WHERE id = $1 FOR UPDATE`, reportID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the report does not exist")
		}
		return nil, errors.Wrap(err, "failed to lock the report")
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE report_share_link SET revoked_at = NOW() WHERE report_id = $1 AND revoked_at IS NULL`, reportID); err != nil {
		return nil, errors.Wrap(err, "failed to revoke the previous share link")
	}
	message := &ReportShareLinkMessage{}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO report_share_link
			(report_id, token_hash, token_fingerprint, created_by_principal_id, expires_at)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING `+reportShareLinkColumns,
		reportID, tokenHash, fingerprint, nullInt32(createdByPrincipalID), expiresAt).
		Scan(&message.ID, &message.ReportID, &message.TokenHash, &message.TokenFingerprint,
			&message.CreatedByPrincipalID, &message.ExpiresAt, &message.RevokedAt, &message.CreatedAt)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create the share link")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the share link")
	}
	return message, nil
}

// GetReportShareLink reads the report's newest link, revoked or not. It is the
// owner-facing read; a nil message means the report never had a link.
func (s *Store) GetReportShareLink(ctx context.Context, reportID int64) (*ReportShareLinkMessage, error) {
	if reportID <= 0 {
		return nil, nil
	}
	message := &ReportShareLinkMessage{}
	err := s.GetDB().QueryRowContext(ctx,
		`SELECT `+reportShareLinkColumns+` FROM report_share_link
		 WHERE report_id = $1 ORDER BY id DESC LIMIT 1`, reportID).
		Scan(&message.ID, &message.ReportID, &message.TokenHash, &message.TokenFingerprint,
			&message.CreatedByPrincipalID, &message.ExpiresAt, &message.RevokedAt, &message.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the share link")
	}
	return message, nil
}

// GetReportShareLinkByTokenHash resolves a presented token digest. The lookup is
// a unique-index probe; every failure (unknown, revoked, expired) is decided by
// the caller so the outside answer can stay one uniform NotFound.
func (s *Store) GetReportShareLinkByTokenHash(ctx context.Context, tokenHash []byte) (*ReportShareLinkMessage, error) {
	if len(tokenHash) == 0 {
		return nil, nil
	}
	message := &ReportShareLinkMessage{}
	err := s.GetDB().QueryRowContext(ctx,
		`SELECT `+reportShareLinkColumns+` FROM report_share_link WHERE token_hash = $1`, tokenHash).
		Scan(&message.ID, &message.ReportID, &message.TokenHash, &message.TokenFingerprint,
			&message.CreatedByPrincipalID, &message.ExpiresAt, &message.RevokedAt, &message.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to look up the share link")
	}
	return message, nil
}

// RevokeReportShareLink revokes every live link of a report. It reports whether
// any link was still live, which is what an audit row can usefully say.
//
// The revoke takes the report row lock for the duration, like
// ReplaceReportShareLink does, so a rotate and a revoke serialize: either the
// revoke sees the rotated link and revokes it, or the rotate runs after and the
// owner asked for revocation before rotating. Without the lock a concurrent
// revoke could answer "revoked" while the rotate's new token stayed live.
func (s *Store) RevokeReportShareLink(ctx context.Context, reportID int64) (bool, error) {
	if reportID <= 0 {
		return false, common.Errorf(common.Invalid, "a report id is required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return false, errors.Wrap(err, "failed to begin the share link transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var exists int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM report WHERE id = $1 FOR UPDATE`, reportID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, common.Errorf(common.NotFound, "the report does not exist")
		}
		return false, errors.Wrap(err, "failed to lock the report")
	}
	result, err := tx.ExecContext(ctx,
		`UPDATE report_share_link SET revoked_at = NOW() WHERE report_id = $1 AND revoked_at IS NULL`, reportID)
	if err != nil {
		return false, errors.Wrap(err, "failed to revoke the share link")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to read the revoked link count")
	}
	if err := tx.Commit(); err != nil {
		return false, errors.Wrap(err, "failed to commit the share link revocation")
	}
	return affected > 0, nil
}
