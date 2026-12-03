package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/lib/pq"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// ReportCommentMessage is one anchored comment or one reply. The anchor is
// format-specific: anchor_kind selects the codec and anchor_selector is the
// protojson of metaxisdata.store.ReportAnchor.
type ReportCommentMessage struct {
	ID                    int64
	ResourceID            string
	ReportID              int64
	ParentID              int64
	AuthorPrincipalID     int32
	Body                  string
	AnchorKind            string
	AnchorSelector        []byte
	QuotedText            string
	ContentSHA256         []byte
	ResolvedAt            *time.Time
	ResolvedByPrincipalID int32
	CreatedAt             time.Time
	UpdatedAt             time.Time
	DeletedAt             *time.Time
	// MaxThreadReplies bounds a reply's thread; zero means the caller enforces no
	// per-thread cap. It is a field rather than a store constant because the limit
	// is a product rule that lives with the report component.
	MaxThreadReplies int
}

// ReportCommentCounts is one report's comment summary: every live comment
// (roots and replies) and the roots that are still open.
type ReportCommentCounts struct {
	Total      int32
	Unresolved int32
}

// ErrReportCommentReplyLimit reports a thread that already holds its maximum
// number of replies. The caller maps it to a precondition the reader can act on.
var ErrReportCommentReplyLimit = errors.New("the thread has reached its reply limit")

const reportCommentColumns = `id, resource_id, report_id, COALESCE(parent_id, 0),
	author_principal_id, body, anchor_kind, anchor_selector, quoted_text,
	content_sha256, resolved_at, COALESCE(resolved_by_principal_id, 0),
	created_at, updated_at, deleted_at`

// CreateReportComment inserts one root or reply. The parent is re-read under the
// report lock: it must be a live root of the same report, because v1 threads are
// exactly two levels deep and a reply to a reply would have no anchor of its own.
func (s *Store) CreateReportComment(ctx context.Context, message *ReportCommentMessage) (*ReportCommentMessage, error) {
	if message == nil || message.ReportID <= 0 || message.AuthorPrincipalID <= 0 || message.ResourceID == "" {
		return nil, common.Errorf(common.Invalid, "a report, an author and a resource id are required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the comment transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var reportID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM report WHERE id = $1 FOR UPDATE`, message.ReportID).Scan(&reportID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the report does not exist")
		}
		return nil, errors.Wrap(err, "failed to lock the report")
	}
	if message.ParentID > 0 {
		var parentReportID int64
		var parentParentID int64
		var parentDeletedAt *time.Time
		if err := tx.QueryRowContext(ctx, `
			SELECT report_id, COALESCE(parent_id, 0), deleted_at
			FROM report_comment WHERE id = $1`, message.ParentID).
			Scan(&parentReportID, &parentParentID, &parentDeletedAt); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, common.Errorf(common.NotFound, "the comment being replied to does not exist")
			}
			return nil, errors.Wrap(err, "failed to read the comment being replied to")
		}
		if parentReportID != message.ReportID {
			return nil, common.Errorf(common.NotFound, "the comment being replied to does not exist")
		}
		if parentParentID != 0 || parentDeletedAt != nil {
			return nil, common.Errorf(common.Invalid, "a reply must answer a thread, not another reply")
		}
		if message.MaxThreadReplies > 0 {
			var replies int
			if err := tx.QueryRowContext(ctx,
				`SELECT COUNT(*) FROM report_comment WHERE parent_id = $1 AND deleted_at IS NULL`,
				message.ParentID).Scan(&replies); err != nil {
				return nil, errors.Wrap(err, "failed to count the thread's replies")
			}
			if replies >= message.MaxThreadReplies {
				return nil, fmt.Errorf("%w (%d); start a new thread for a new subject", ErrReportCommentReplyLimit, message.MaxThreadReplies)
			}
		}
	}
	selector := message.AnchorSelector
	if len(selector) == 0 {
		// A reply has no anchor of its own; the column is NOT NULL, so the empty
		// selector is the JSON object rather than NULL.
		selector = []byte("{}")
	}
	created := &ReportCommentMessage{}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO report_comment
			(resource_id, report_id, parent_id, author_principal_id, body,
			 anchor_kind, anchor_selector, quoted_text, content_sha256)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING `+reportCommentColumns,
		message.ResourceID, message.ReportID, nullInt64(message.ParentID),
		message.AuthorPrincipalID, message.Body, message.AnchorKind,
		selector, message.QuotedText, message.ContentSHA256).
		Scan(&created.ID, &created.ResourceID, &created.ReportID, &created.ParentID,
			&created.AuthorPrincipalID, &created.Body, &created.AnchorKind,
			&created.AnchorSelector, &created.QuotedText, &created.ContentSHA256,
			&created.ResolvedAt, &created.ResolvedByPrincipalID, &created.CreatedAt,
			&created.UpdatedAt, &created.DeletedAt)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create the comment")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the comment")
	}
	return created, nil
}

// GetReportCommentByResourceID reads one comment; nil means absent. A deleted
// row is returned so the caller can answer it as gone instead of not-yet.
func (s *Store) GetReportCommentByResourceID(ctx context.Context, resourceID string) (*ReportCommentMessage, error) {
	if resourceID == "" {
		return nil, nil
	}
	message := &ReportCommentMessage{}
	err := s.GetDB().QueryRowContext(ctx,
		`SELECT `+reportCommentColumns+` FROM report_comment WHERE resource_id = $1`, resourceID).
		Scan(&message.ID, &message.ResourceID, &message.ReportID, &message.ParentID,
			&message.AuthorPrincipalID, &message.Body, &message.AnchorKind,
			&message.AnchorSelector, &message.QuotedText, &message.ContentSHA256,
			&message.ResolvedAt, &message.ResolvedByPrincipalID, &message.CreatedAt,
			&message.UpdatedAt, &message.DeletedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the comment")
	}
	return message, nil
}

// GetReportCommentByID reads one comment by its numeric id; nil means absent.
func (s *Store) GetReportCommentByID(ctx context.Context, commentID int64) (*ReportCommentMessage, error) {
	if commentID <= 0 {
		return nil, nil
	}
	message := &ReportCommentMessage{}
	err := s.GetDB().QueryRowContext(ctx,
		`SELECT `+reportCommentColumns+` FROM report_comment WHERE id = $1`, commentID).
		Scan(&message.ID, &message.ResourceID, &message.ReportID, &message.ParentID,
			&message.AuthorPrincipalID, &message.Body, &message.AnchorKind,
			&message.AnchorSelector, &message.QuotedText, &message.ContentSHA256,
			&message.ResolvedAt, &message.ResolvedByPrincipalID, &message.CreatedAt,
			&message.UpdatedAt, &message.DeletedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the comment")
	}
	return message, nil
}

// ReportCommentCursor is the keyset position of a comment page: the created_at
// and id of the last thread root the previous page returned. Threads are ordered
// newest first, so the next page asks for the roots strictly older than it.
type ReportCommentCursor struct {
	CreatedAt time.Time
	ID        int64
}

// ListReportComments reads one page of thread roots plus every reply of those
// roots. Roots are newest first -- the rail shows the latest discussion at the
// top and a just-created thread is on the first page -- while each root's
// replies stay in creation order. includeResolved lists closed threads too; a
// deleted row is never listed.
func (s *Store) ListReportComments(ctx context.Context, reportID int64, includeResolved bool, limit int, before *ReportCommentCursor) ([]*ReportCommentMessage, error) {
	if reportID <= 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	// The page position is the last root of the previous page, not an offset: a
	// thread deleted between two pages would shift an offset and silently skip
	// the thread after it.
	var beforeCreatedAt *time.Time
	var beforeID int64
	if before != nil {
		beforeCreatedAt = &before.CreatedAt
		beforeID = before.ID
	}
	roots, err := s.scanReportComments(s.GetDB().QueryContext(ctx, `
		SELECT `+reportCommentColumns+` FROM report_comment
		WHERE report_id = $1 AND parent_id IS NULL AND deleted_at IS NULL
			AND ($2 OR resolved_at IS NULL)
			AND ($3::timestamptz IS NULL OR (created_at, id) < ($3::timestamptz, $4::bigint))
		ORDER BY created_at DESC, id DESC
		LIMIT $5`, reportID, includeResolved, beforeCreatedAt, beforeID, limit))
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the report comment threads")
	}
	if len(roots) == 0 {
		return nil, nil
	}
	rootIDs := make([]int64, 0, len(roots))
	for _, root := range roots {
		rootIDs = append(rootIDs, root.ID)
	}
	replies, err := s.scanReportComments(s.GetDB().QueryContext(ctx, `
		SELECT `+reportCommentColumns+` FROM report_comment
		WHERE parent_id = ANY($1) AND deleted_at IS NULL
		ORDER BY created_at, id`, pq.Array(rootIDs)))
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the report comment replies")
	}
	return append(roots, replies...), nil
}

// scanReportComments drains rows into messages and closes them. The caller owns
// the error wrapping.
func (*Store) scanReportComments(rows *sql.Rows, queryErr error) ([]*ReportCommentMessage, error) {
	if queryErr != nil {
		return nil, queryErr
	}
	defer rows.Close()
	var messages []*ReportCommentMessage
	for rows.Next() {
		message := &ReportCommentMessage{}
		if err := rows.Scan(&message.ID, &message.ResourceID, &message.ReportID, &message.ParentID,
			&message.AuthorPrincipalID, &message.Body, &message.AnchorKind,
			&message.AnchorSelector, &message.QuotedText, &message.ContentSHA256,
			&message.ResolvedAt, &message.ResolvedByPrincipalID, &message.CreatedAt,
			&message.UpdatedAt, &message.DeletedAt); err != nil {
			return nil, errors.Wrap(err, "failed to scan the report comment")
		}
		messages = append(messages, message)
	}
	return messages, rows.Err()
}

// CommentCountsForReports aggregates one page's comment counts in one query, so
// a report list does not read comments per row. A reply whose root was deleted
// is not shown by any read (the list starts from live roots), so it must not be
// counted: the badge and the rail would otherwise disagree.
func (s *Store) CommentCountsForReports(ctx context.Context, reportIDs []int64) (map[int64]ReportCommentCounts, error) {
	if len(reportIDs) == 0 {
		return nil, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT comment.report_id,
			COUNT(*) FILTER (WHERE comment.parent_id IS NULL OR root.deleted_at IS NULL),
			COUNT(*) FILTER (WHERE comment.parent_id IS NULL AND comment.resolved_at IS NULL)
		FROM report_comment comment
		LEFT JOIN report_comment root ON root.id = comment.parent_id
		WHERE comment.report_id = ANY($1) AND comment.deleted_at IS NULL
		GROUP BY comment.report_id`, pq.Array(reportIDs))
	if err != nil {
		return nil, errors.Wrap(err, "failed to count the report comments")
	}
	defer rows.Close()
	counts := make(map[int64]ReportCommentCounts, len(reportIDs))
	for rows.Next() {
		var reportID int64
		var count ReportCommentCounts
		if err := rows.Scan(&reportID, &count.Total, &count.Unresolved); err != nil {
			return nil, errors.Wrap(err, "failed to scan the report comment count")
		}
		counts[reportID] = count
	}
	return counts, rows.Err()
}

// UpdateReportCommentBody rewrites one comment's text. The caller has already
// proved the author and the edit window; the update is conditional on the row
// still being live so a concurrent delete wins.
func (s *Store) UpdateReportCommentBody(ctx context.Context, commentID int64, body string, now time.Time) (*ReportCommentMessage, error) {
	if commentID <= 0 {
		return nil, common.Errorf(common.Invalid, "a comment id is required")
	}
	message := &ReportCommentMessage{}
	err := s.GetDB().QueryRowContext(ctx, `
		UPDATE report_comment SET body = $2, updated_at = $3
		WHERE id = $1 AND deleted_at IS NULL
		RETURNING `+reportCommentColumns, commentID, body, now).
		Scan(&message.ID, &message.ResourceID, &message.ReportID, &message.ParentID,
			&message.AuthorPrincipalID, &message.Body, &message.AnchorKind,
			&message.AnchorSelector, &message.QuotedText, &message.ContentSHA256,
			&message.ResolvedAt, &message.ResolvedByPrincipalID, &message.CreatedAt,
			&message.UpdatedAt, &message.DeletedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the comment does not exist")
		}
		return nil, errors.Wrap(err, "failed to update the comment")
	}
	return message, nil
}

// DeleteReportComment soft-deletes one comment. Deleting a root hides its
// replies from every read because the list starts from live roots.
func (s *Store) DeleteReportComment(ctx context.Context, commentID int64, now time.Time) error {
	if commentID <= 0 {
		return common.Errorf(common.Invalid, "a comment id is required")
	}
	if _, err := s.GetDB().ExecContext(ctx,
		`UPDATE report_comment SET deleted_at = $2 WHERE id = $1 AND deleted_at IS NULL`, commentID, now); err != nil {
		return errors.Wrap(err, "failed to delete the comment")
	}
	return nil
}

// ResolveReportComment closes or reopens one thread root. A reply is refused:
// resolution is thread state.
func (s *Store) ResolveReportComment(ctx context.Context, commentID int64, resolved bool, actorPrincipalID int32, now time.Time) (*ReportCommentMessage, error) {
	if commentID <= 0 {
		return nil, common.Errorf(common.Invalid, "a comment id is required")
	}
	var resolvedAt *time.Time
	var resolvedBy any
	if resolved {
		resolvedAt = &now
		resolvedBy = actorPrincipalID
	}
	message := &ReportCommentMessage{}
	err := s.GetDB().QueryRowContext(ctx, `
		UPDATE report_comment SET resolved_at = $2, resolved_by_principal_id = $3
		WHERE id = $1 AND parent_id IS NULL AND deleted_at IS NULL
		RETURNING `+reportCommentColumns, commentID, resolvedAt, resolvedBy).
		Scan(&message.ID, &message.ResourceID, &message.ReportID, &message.ParentID,
			&message.AuthorPrincipalID, &message.Body, &message.AnchorKind,
			&message.AnchorSelector, &message.QuotedText, &message.ContentSHA256,
			&message.ResolvedAt, &message.ResolvedByPrincipalID, &message.CreatedAt,
			&message.UpdatedAt, &message.DeletedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the thread does not exist or is a reply")
		}
		return nil, errors.Wrap(err, "failed to resolve the comment thread")
	}
	return message, nil
}
