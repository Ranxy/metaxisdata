package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// ReportShareMessage is one member a report is shared with.
type ReportShareMessage struct {
	ID         int64
	ReportID   int64
	Member     string
	MemberType string
	CreatedAt  time.Time
}

// ReportShareCandidateMessage is one selectable member for the share picker.
type ReportShareCandidateMessage struct {
	Member      string
	MemberType  string
	DisplayName string
}

const reportShareColumns = `id, report_id, member, member_type, created_at`

// ListReportShares reads a report's members, oldest first.
func (s *Store) ListReportShares(ctx context.Context, reportID int64) ([]*ReportShareMessage, error) {
	if reportID <= 0 {
		return nil, nil
	}
	rows, err := s.GetDB().QueryContext(ctx,
		`SELECT `+reportShareColumns+` FROM report_share WHERE report_id = $1 ORDER BY id`, reportID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the report shares")
	}
	defer rows.Close()
	var shares []*ReportShareMessage
	for rows.Next() {
		share := &ReportShareMessage{}
		if err := rows.Scan(&share.ID, &share.ReportID, &share.Member, &share.MemberType, &share.CreatedAt); err != nil {
			return nil, errors.Wrap(err, "failed to scan the report share")
		}
		shares = append(shares, share)
	}
	return shares, rows.Err()
}

// ReplaceReportShares atomically replaces a report's member list and workspace
// visibility. The report row's workspace_visible column is the single source
// for "every signed-in member may read it".
func (s *Store) ReplaceReportShares(ctx context.Context, reportID int64, members []string, workspaceVisible bool, createdByPrincipalID int32) error {
	if reportID <= 0 {
		return common.Errorf(common.Invalid, "a report id is required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to begin the share transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var exists int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM report WHERE id = $1 FOR UPDATE`, reportID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return common.Errorf(common.NotFound, "the report does not exist")
		}
		return errors.Wrap(err, "failed to lock the report")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM report_share WHERE report_id = $1`, reportID); err != nil {
		return errors.Wrap(err, "failed to clear the report shares")
	}
	seen := make(map[string]bool, len(members))
	for _, member := range members {
		member = strings.TrimSpace(member)
		if member == "" || seen[member] {
			continue
		}
		seen[member] = true
		memberType := "USER"
		if strings.HasPrefix(member, "groups/") {
			memberType = "GROUP"
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO report_share (report_id, member, member_type, created_by_principal_id)
			VALUES ($1, $2, $3, $4)`, reportID, member, memberType, nullInt32(createdByPrincipalID)); err != nil {
			return errors.Wrap(err, "failed to add the report share")
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE report SET workspace_visible = $2 WHERE id = $1`, reportID, workspaceVisible); err != nil {
		return errors.Wrap(err, "failed to update the report visibility")
	}
	if err := tx.Commit(); err != nil {
		return errors.Wrap(err, "failed to commit the report shares")
	}
	return nil
}

// ListUserGroupEmails returns the groups a principal belongs to. It is the
// caller-side half of group sharing: a report shared with a group reaches every
// current member without materializing the membership on the report.
func (s *Store) ListUserGroupEmails(ctx context.Context, principalID int32) ([]string, error) {
	if principalID <= 0 {
		return nil, nil
	}
	member := common.FormatUserUID(int(principalID))
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT email FROM user_group
		WHERE payload->'members' @> $1::jsonb
		ORDER BY email`, `[{"member":`+quoteJSONString(member)+`}]`)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the caller's groups")
	}
	defer rows.Close()
	var emails []string
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			return nil, errors.Wrap(err, "failed to scan the caller's group")
		}
		emails = append(emails, email)
	}
	return emails, rows.Err()
}

// CountReportSharesForGroup counts the reports shared with one group. The group
// delete path refuses while a report still points at it, so a re-created group
// with the same email cannot resurrect access to old reports.
func (s *Store) CountReportSharesForGroup(ctx context.Context, email string) (int64, error) {
	var count int64
	if err := s.GetDB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM report_share WHERE member = $1`, "groups/"+email).Scan(&count); err != nil {
		return 0, errors.Wrap(err, "failed to count the group report shares")
	}
	return count, nil
}

// SearchReportShareCandidates returns users and groups matching a prefix. The
// result is bounded and carries display names only; it is the picker's read,
// not a member directory expansion.
func (s *Store) SearchReportShareCandidates(ctx context.Context, query string, limit int) ([]*ReportShareCandidateMessage, error) {
	if limit <= 0 {
		limit = 20
	}
	like := "%" + query + "%"
	rows, err := s.GetDB().QueryContext(ctx, `
		(SELECT 'users/' || id::text AS member, 'USER' AS member_type, name AS display_name
		 FROM principal
		 WHERE deleted = FALSE AND type = 'END_USER' AND name ILIKE $1
		 ORDER BY name LIMIT $2)
		UNION ALL
		(SELECT 'groups/' || email AS member, 'GROUP' AS member_type, name AS display_name
		 FROM user_group
		 WHERE email ILIKE $1 OR name ILIKE $1
		 ORDER BY name LIMIT $2)
		LIMIT $3`, like, limit, limit*2)
	if err != nil {
		return nil, errors.Wrap(err, "failed to search the share candidates")
	}
	defer rows.Close()
	var candidates []*ReportShareCandidateMessage
	for rows.Next() {
		candidate := &ReportShareCandidateMessage{}
		if err := rows.Scan(&candidate.Member, &candidate.MemberType, &candidate.DisplayName); err != nil {
			return nil, errors.Wrap(err, "failed to scan the share candidate")
		}
		candidates = append(candidates, candidate)
	}
	return candidates, rows.Err()
}

// quoteJSONString escapes one string for the JSONB path used by the group
// membership query. It is only used with a member string this server formats.
func quoteJSONString(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
}

// ReportSharedWith reports whether one report names any of the caller's
// members. It is the per-report half of the read decision; the list query uses
// the same member set in SQL.
func (s *Store) ReportSharedWith(ctx context.Context, reportID int64, members []string) (bool, error) {
	if reportID <= 0 || len(members) == 0 {
		return false, nil
	}
	var exists bool
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM report_share
			WHERE report_id = $1 AND member = ANY($2)
		)`, reportID, pq.Array(members)).Scan(&exists); err != nil {
		return false, errors.Wrap(err, "failed to read the report share")
	}
	return exists, nil
}

// ListGroupPrincipalIDs returns the principal ids of a group's current members.
// It is the recipient expansion of a report share notification: the report
// stores the group, so the people to notify are read at send time.
func (s *Store) ListGroupPrincipalIDs(ctx context.Context, email string) ([]int32, error) {
	if email == "" {
		return nil, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT member->>'member'
		FROM user_group, jsonb_array_elements(payload->'members') AS member
		WHERE email = $1 AND member->>'member' IS NOT NULL
		ORDER BY 1`, email)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the group members")
	}
	defer rows.Close()
	var ids []int32
	for rows.Next() {
		var member string
		if err := rows.Scan(&member); err != nil {
			return nil, errors.Wrap(err, "failed to scan the group member")
		}
		id, err := common.GetUserID(member)
		if err != nil {
			continue
		}
		ids = append(ids, int32(id))
	}
	return ids, rows.Err()
}
