package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/lib/pq"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// ReportSource is what produced a report; it is validated by the store rather
// than by a CHECK constraint so a future source does not need a migration.
const (
	ReportSourceAgent  = "AGENT"
	ReportSourceSystem = "SYSTEM"
	ReportSourceUser   = "USER"
)

// ReportMessage is one durable report row. The bytes are not here: the row
// names a filestore blob, and only a READY row may serve content.
type ReportMessage struct {
	ID                   int64
	ResourceID           string
	WorkspaceID          string
	OwnerPrincipalID     int32
	CreatedByPrincipalID int32
	AgentID              int64
	SessionID            int64
	Source               string
	Title                string
	Summary              string
	ContentType          string
	SizeBytes            int64
	SHA256               []byte
	BlobStore            string
	BlobKey              string
	PeriodStart          *time.Time
	PeriodEnd            *time.Time
	WorkspaceVisible     bool
	ReadyAt              *time.Time
	IdempotencyKey       string
	CreatedAt            time.Time
	DeletedAt            *time.Time
}

const reportColumns = `id, resource_id, workspace_id,
	COALESCE(owner_principal_id, 0), COALESCE(created_by_principal_id, 0),
	COALESCE(agent_id, 0), COALESCE(session_id, 0), source, title, summary,
	content_type, size_bytes, sha256, blob_store, blob_key, period_start,
	period_end, workspace_visible, ready_at, idempotency_key,
	created_at, deleted_at`

// CreateReport inserts one report row in PENDING state. The caller stores the
// bytes and then marks it READY; a row that never becomes READY is invisible to
// every reader. A retried publish converges on the existing row through one of
// the two idempotency indexes and returns created=false.
func (s *Store) CreateReport(ctx context.Context, message *ReportMessage) (*ReportMessage, bool, error) {
	if message == nil || message.WorkspaceID == "" || message.ContentType == "" || message.BlobKey == "" {
		return nil, false, common.Errorf(common.Invalid, "a report needs a workspace, a content type and a blob key")
	}
	if message.Source != ReportSourceAgent && message.Source != ReportSourceSystem && message.Source != ReportSourceUser {
		return nil, false, common.Errorf(common.Invalid, "unknown report source %q", message.Source)
	}
	resourceID := message.ResourceID
	var err error
	if resourceID == "" {
		resourceID, err = common.RandomString(12)
		if err != nil {
			return nil, false, errors.Wrap(err, "failed to generate the report id")
		}
	}
	row := s.GetDB().QueryRowContext(ctx, `
		INSERT INTO report
			(resource_id, workspace_id, owner_principal_id, created_by_principal_id,
			 agent_id, session_id, source, title, summary, content_type, size_bytes,
			 sha256, blob_store, blob_key, period_start, period_end,
			 workspace_visible, idempotency_key)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14,
			$15, $16, $17, $18)
		ON CONFLICT DO NOTHING
		RETURNING `+reportColumns,
		resourceID, message.WorkspaceID, nullInt32(message.OwnerPrincipalID),
		nullInt32(message.CreatedByPrincipalID), nullInt64(message.AgentID),
		nullInt64(message.SessionID), message.Source, message.Title, message.Summary,
		message.ContentType, message.SizeBytes, message.SHA256, message.BlobStore,
		message.BlobKey, message.PeriodStart, message.PeriodEnd,
		message.WorkspaceVisible, message.IdempotencyKey)
	created, err := scanReport(row)
	if err == nil {
		return created, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, errors.Wrap(err, "failed to create the report")
	}
	existing, readErr := s.findReportByIdempotencyKey(ctx, message)
	if readErr != nil {
		return nil, false, readErr
	}
	if existing == nil {
		return nil, false, errors.New("the report conflicted but no row was found")
	}
	return existing, false, nil
}

func (s *Store) findReportByIdempotencyKey(ctx context.Context, message *ReportMessage) (*ReportMessage, error) {
	if message.IdempotencyKey == "" {
		return nil, nil
	}
	if message.Source == ReportSourceAgent {
		if message.SessionID == 0 {
			return nil, nil
		}
		return scanReport(s.GetDB().QueryRowContext(ctx,
			`SELECT `+reportColumns+` FROM report
			 WHERE session_id = $1 AND idempotency_key = $2`,
			message.SessionID, message.IdempotencyKey))
	}
	return scanReport(s.GetDB().QueryRowContext(ctx,
		`SELECT `+reportColumns+` FROM report
		 WHERE workspace_id = $1 AND source = $2 AND idempotency_key = $3`,
		message.WorkspaceID, message.Source, message.IdempotencyKey))
}

// GetReportByIdempotencyKey reads the row a retried publish already wrote.
func (s *Store) GetReportByIdempotencyKey(ctx context.Context, sessionID int64, workspaceID, source, key string) (*ReportMessage, error) {
	message, err := s.findReportByIdempotencyKey(ctx, &ReportMessage{
		SessionID: sessionID, WorkspaceID: workspaceID, Source: source, IdempotencyKey: key,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the idempotent report")
	}
	return message, nil
}

// GetReportByResourceID reads one report by its API identity; nil means absent.
func (s *Store) GetReportByResourceID(ctx context.Context, resourceID string) (*ReportMessage, error) {
	if resourceID == "" {
		return nil, nil
	}
	message, err := scanReport(s.GetDB().QueryRowContext(ctx,
		`SELECT `+reportColumns+` FROM report WHERE resource_id = $1`, resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the report")
	}
	return message, nil
}

// SoftDeleteReport hides one report from every read. The row is kept as a
// tombstone for the conversation card and is reclaimed by the maintenance pass
// after its grace window; the bytes go with it then.
//
// The idempotency key is released in the same statement: a producer that retries
// after the owner deleted the artifact (saving the same export again) must write
// a new report rather than converge on the tombstone. The unique indexes exclude
// the empty key, so the row stays free for the next attempt.
func (s *Store) SoftDeleteReport(ctx context.Context, reportID int64, now time.Time) error {
	if reportID <= 0 {
		return common.Errorf(common.Invalid, "a report id is required")
	}
	if _, err := s.GetDB().ExecContext(ctx,
		`UPDATE report SET deleted_at = $2, idempotency_key = '' WHERE id = $1 AND deleted_at IS NULL`,
		reportID, now); err != nil {
		return errors.Wrap(err, "failed to delete the report")
	}
	return nil
}

// ReleaseDeletedReportIdempotencyKey frees the key of a soft-deleted row. It is
// the repair for rows deleted before SoftDeleteReport released the key on its
// own: without it, a retried save keeps finding the tombstone through the
// workspace idempotency index and can never write the replacement report.
func (s *Store) ReleaseDeletedReportIdempotencyKey(ctx context.Context, reportID int64) error {
	if reportID <= 0 {
		return nil
	}
	if _, err := s.GetDB().ExecContext(ctx,
		`UPDATE report SET idempotency_key = '' WHERE id = $1 AND deleted_at IS NOT NULL`, reportID); err != nil {
		return errors.Wrap(err, "failed to release the deleted report's idempotency key")
	}
	return nil
}

// DeletePendingReport removes a row whose bytes were never stored. It refuses a
// READY row: deleting a readable report goes through the soft-delete path, not
// through cleanup.
func (s *Store) DeletePendingReport(ctx context.Context, reportID int64) error {
	if reportID <= 0 {
		return nil
	}
	if _, err := s.GetDB().ExecContext(ctx,
		`DELETE FROM report WHERE id = $1 AND ready_at IS NULL`, reportID); err != nil {
		return errors.Wrap(err, "failed to remove the pending report")
	}
	return nil
}

// CountAgentReportsSince counts one agent's reports and bytes created since a
// cutoff. It is the agent report quota's read: every row counts, READY or not,
// deleted or not, so deleting a report inside the window cannot refill the day's
// budget.
func (s *Store) CountAgentReportsSince(ctx context.Context, agentID int64, since time.Time) (int64, int64, error) {
	if agentID <= 0 {
		return 0, 0, nil
	}
	var count, bytes int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(size_bytes), 0) FROM report
		WHERE agent_id = $1 AND source = $2 AND created_at >= $3`,
		agentID, ReportSourceAgent, since).Scan(&count, &bytes); err != nil {
		return 0, 0, errors.Wrap(err, "failed to count the agent's reports")
	}
	return count, bytes, nil
}

// GetReportByID reads one report by its numeric id; nil means absent.
func (s *Store) GetReportByID(ctx context.Context, reportID int64) (*ReportMessage, error) {
	if reportID <= 0 {
		return nil, nil
	}
	message, err := scanReport(s.GetDB().QueryRowContext(ctx,
		`SELECT `+reportColumns+` FROM report WHERE id = $1`, reportID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the report")
	}
	return message, nil
}

// MarkReportReady makes the stored bytes readable. The row keeps the first
// completion instant, so a duplicate write cannot move it.
func (s *Store) MarkReportReady(ctx context.Context, reportID int64) error {
	if reportID <= 0 {
		return common.Errorf(common.Invalid, "a report id is required")
	}
	if _, err := s.GetDB().ExecContext(ctx,
		`UPDATE report SET ready_at = COALESCE(ready_at, NOW()) WHERE id = $1`, reportID); err != nil {
		return errors.Wrap(err, "failed to mark the report ready")
	}
	return nil
}

// ReportResourceIDsByID resolves report row ids to their resource ids in one
// read, for a page projection that must not turn one page into one query per
// row. Only a READY, live report resolves: a tombstone or a PENDING row cannot
// be opened, so a link to it must not be projected.
func (s *Store) ReportResourceIDsByID(ctx context.Context, reportIDs []int64) (map[int64]string, error) {
	if len(reportIDs) == 0 {
		return nil, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT id, resource_id FROM report
		WHERE id = ANY($1) AND ready_at IS NOT NULL AND deleted_at IS NULL`, pq.Array(reportIDs))
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the report resource ids")
	}
	defer rows.Close()
	resolved := make(map[int64]string, len(reportIDs))
	for rows.Next() {
		var id int64
		var resourceID string
		if err := rows.Scan(&id, &resourceID); err != nil {
			return nil, errors.Wrap(err, "failed to scan the report resource id")
		}
		resolved[id] = resourceID
	}
	return resolved, rows.Err()
}

// FindReportMessage filters a report list.
type FindReportMessage struct {
	WorkspaceID string
	// OwnerPrincipalID keeps the caller's own reports. Zero means no owner filter.
	OwnerPrincipalID int32
	// AgentID keeps one agent's reports. Zero means no agent filter.
	AgentID int64
	// SharedOnly lists the reports visible through a share or workspace
	// visibility but not owned by the caller.
	SharedOnly bool
	// SharedWith is the caller's canonical member strings (users/{id} and the
	// group emails the caller belongs to); it feeds the shared predicate.
	SharedWith []string
	// All drops the owner/agent filter; the caller is an administrator.
	All bool
	// Search is a case-insensitive title match.
	Search string
	// StartAt and EndAt bound created_at, the instant the report row was created,
	// as the half-open interval [StartAt, EndAt). A nil bound leaves that side
	// unbounded, so "one day" is that day's start and the next day's start.
	StartAt *time.Time
	EndAt   *time.Time
	Limit   int
	Offset  int
}

// listReportsQuery lists the READY, live reports a caller may read, newest
// first. The last two parameters are the optional created_at window; passing
// NULL for either leaves that side of the window open.
const listReportsQuery = `
		SELECT ` + reportColumns + ` FROM report
		WHERE workspace_id = $1
			AND ready_at IS NOT NULL AND deleted_at IS NULL
			AND (
				$2
				OR ($3 AND (
					workspace_visible
					OR EXISTS (
						SELECT 1 FROM report_share
						WHERE report_share.report_id = report.id
							AND report_share.member = ANY($4)
					)
				) AND COALESCE(owner_principal_id, 0) <> $5)
				OR (NOT $3 AND owner_principal_id = $5)
			)
			AND ($6 = 0 OR agent_id = $6)
			AND ($7 = '' OR title ILIKE '%' || $7 || '%')
			AND ($10::timestamptz IS NULL OR created_at >= $10)
			AND ($11::timestamptz IS NULL OR created_at < $11)
		ORDER BY created_at DESC, id DESC
		LIMIT $8 OFFSET $9`

// listReportsArgs binds listReportsQuery's parameters. The window is bound last,
// and its two bounds are not interchangeable: swapping them answers the
// complement of the window the caller asked for. The query guard cannot see the
// binding, so TestListReportsArgsBindTheWindowLast pins it.
func listReportsArgs(find *FindReportMessage, limit int) []any {
	return []any{
		find.WorkspaceID, find.All, find.SharedOnly, pq.Array(find.SharedWith),
		find.OwnerPrincipalID, find.AgentID, find.Search, limit, maxInt(find.Offset, 0),
		find.StartAt, find.EndAt,
	}
}

// ListReports returns READY, non-deleted reports newest first.
func (s *Store) ListReports(ctx context.Context, find *FindReportMessage) ([]*ReportMessage, error) {
	if find == nil || find.WorkspaceID == "" {
		return nil, common.Errorf(common.Invalid, "a workspace is required")
	}
	limit := find.Limit
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.GetDB().QueryContext(ctx, listReportsQuery, listReportsArgs(find, limit)...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list reports")
	}
	defer rows.Close()
	var reports []*ReportMessage
	for rows.Next() {
		message, err := scanReport(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan the report list")
		}
		reports = append(reports, message)
	}
	return reports, rows.Err()
}

// ListQualityAgentMessageReports reads the reports each message delivers, keyed
// by message id and ordered by the join's ordinal. A report deleted after the
// message was written simply disappears from the projection.
func (s *Store) ListQualityAgentMessageReports(ctx context.Context, messageIDs []int64) (map[int64][]*ReportMessage, error) {
	if len(messageIDs) == 0 {
		return nil, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT j.message_id, `+reportColumns+`
		FROM quality_agent_message_report j
		JOIN report ON report.id = j.report_id
		WHERE j.message_id = ANY($1) AND report.ready_at IS NOT NULL
		ORDER BY j.message_id, j.ordinal`, pq.Array(messageIDs))
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the message reports")
	}
	defer rows.Close()
	result := make(map[int64][]*ReportMessage, len(messageIDs))
	for rows.Next() {
		var messageID int64
		message, err := scanReportWithPrefix(rows, &messageID)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan the message reports")
		}
		result[messageID] = append(result[messageID], message)
	}
	return result, rows.Err()
}

// SetQualityAgentReportReportID points a patrol report row at its durable
// artifact. A second call is a no-op once the column is set.
func (s *Store) SetQualityAgentReportReportID(ctx context.Context, reportRowID int64, reportResourceID string) error {
	if reportRowID <= 0 || reportResourceID == "" {
		return common.Errorf(common.Invalid, "a report row and a report id are required")
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_report
		SET report_id = (SELECT id FROM report WHERE resource_id = $2)
		WHERE id = $1 AND report_id IS NULL`, reportRowID, reportResourceID); err != nil {
		return errors.Wrap(err, "failed to link the patrol report artifact")
	}
	return nil
}

func scanReport(row rowScanner) (*ReportMessage, error) {
	return scanReportWithPrefix(row, nil)
}

func scanReportWithPrefix(row rowScanner, messageID *int64) (*ReportMessage, error) {
	message := &ReportMessage{}
	dest := []any{
		&message.ID, &message.ResourceID, &message.WorkspaceID,
		&message.OwnerPrincipalID, &message.CreatedByPrincipalID,
		&message.AgentID, &message.SessionID, &message.Source, &message.Title,
		&message.Summary, &message.ContentType, &message.SizeBytes, &message.SHA256,
		&message.BlobStore, &message.BlobKey, &message.PeriodStart, &message.PeriodEnd,
		&message.WorkspaceVisible, &message.ReadyAt,
		&message.IdempotencyKey, &message.CreatedAt, &message.DeletedAt,
	}
	if messageID != nil {
		dest = append([]any{messageID}, dest...)
	}
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	return message, nil
}

func nullInt32(value int32) any {
	if value == 0 {
		return nil
	}
	return value
}

func nullInt64(value int64) any {
	if value == 0 {
		return nil
	}
	return value
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// DeleteStalePendingReports removes rows whose bytes were never stored. A report
// row is written before its bytes, so only a crash or a database failure leaves a
// PENDING row behind; deleting it frees its blob key to the orphan sweep.
func (s *Store) DeleteStalePendingReports(ctx context.Context, before time.Time, limit int) (int64, error) {
	limit = boundedBatch(limit)
	result, err := s.GetDB().ExecContext(ctx, `
		DELETE FROM report WHERE id IN (
			SELECT id FROM report WHERE ready_at IS NULL AND created_at < $1 LIMIT $2
		)`, before, limit)
	if err != nil {
		return 0, errors.Wrap(err, "failed to delete the stale pending reports")
	}
	return result.RowsAffected()
}

// DeleteReclaimedReports hard-deletes soft-deleted rows past their grace window.
// The cascade removes shares, comments and conversation joins; the bytes are left
// for the orphan sweep, which is why this must run before it in a pass.
func (s *Store) DeleteReclaimedReports(ctx context.Context, before time.Time, limit int) (int64, error) {
	limit = boundedBatch(limit)
	result, err := s.GetDB().ExecContext(ctx, `
		DELETE FROM report WHERE id IN (
			SELECT id FROM report WHERE deleted_at IS NOT NULL AND deleted_at < $1 LIMIT $2
		)`, before, limit)
	if err != nil {
		return 0, errors.Wrap(err, "failed to reclaim the deleted reports")
	}
	return result.RowsAffected()
}

// deleteUndeliveredAgentReportsQuery reclaims an agent report whose message
// append never happened: a publish writes the report before the owner row, so a
// crash between the two leaves a READY artifact no conversation points at.
const deleteUndeliveredAgentReportsQuery = `
	DELETE FROM report WHERE id IN (
		SELECT report.id FROM report
		WHERE report.source = $1 AND report.ready_at IS NOT NULL
			AND report.deleted_at IS NULL AND report.created_at < $2
			AND NOT EXISTS (
				SELECT 1 FROM quality_agent_message_report j WHERE j.report_id = report.id
			)` + reportReachabilityPredicate + `
		LIMIT $3
	)`

func (s *Store) DeleteUndeliveredAgentReports(ctx context.Context, before time.Time, limit int) (int64, error) {
	limit = boundedBatch(limit)
	result, err := s.GetDB().ExecContext(ctx, deleteUndeliveredAgentReportsQuery, ReportSourceAgent, before, limit)
	if err != nil {
		return 0, errors.Wrap(err, "failed to reclaim the undelivered agent reports")
	}
	return result.RowsAffected()
}

// DeleteUndeliveredSystemReports reclaims SYSTEM reports that neither a patrol
// row nor a conversation message references. The patrol runner stores the artifact
// before it links quality_agent_report.report_id and before the transcript message
// carries it, so a crash (or a failed link) in that window leaves a READY report no
// reader can reach. It is deliberately SYSTEM-only: a USER report is somebody's
// explicit save and stays until they delete it, and AGENT reports have their own
// reclaimer.
// reportReachabilityPredicate keeps a reclaimer from hard-deleting a report a
// person can still reach. Workspace-wide visibility is stored on the report row
// (the member rows are not written for it), and a share, a public link or a
// comment thread is held by someone; deleting the row would break their access.
const reportReachabilityPredicate = `
			AND NOT report.workspace_visible
			AND NOT EXISTS (
				SELECT 1 FROM report_share s WHERE s.report_id = report.id
			)
			AND NOT EXISTS (
				SELECT 1 FROM report_share_link l WHERE l.report_id = report.id
			)
			AND NOT EXISTS (
				SELECT 1 FROM report_comment c WHERE c.report_id = report.id
			)`

// deleteUndeliveredSystemReportsQuery reclaims only a report no reader can
// reach: one never linked to a patrol row or a conversation message, and never
// shared, publicly linked or commented on.
const deleteUndeliveredSystemReportsQuery = `
	DELETE FROM report WHERE id IN (
		SELECT report.id FROM report
		WHERE report.source = $1 AND report.ready_at IS NOT NULL
			AND report.deleted_at IS NULL AND report.created_at < $2
			AND NOT EXISTS (
				SELECT 1 FROM quality_agent_message_report j WHERE j.report_id = report.id
			)
			AND NOT EXISTS (
				SELECT 1 FROM quality_agent_report r WHERE r.report_id = report.id
			)` + reportReachabilityPredicate + `
		LIMIT $3
	)`

func (s *Store) DeleteUndeliveredSystemReports(ctx context.Context, before time.Time, limit int) (int64, error) {
	limit = boundedBatch(limit)
	result, err := s.GetDB().ExecContext(ctx, deleteUndeliveredSystemReportsQuery, ReportSourceSystem, before, limit)
	if err != nil {
		return 0, errors.Wrap(err, "failed to reclaim the undelivered system reports")
	}
	return result.RowsAffected()
}

// boundedBatch keeps one maintenance batch finite.
func boundedBatch(limit int) int {
	if limit <= 0 {
		return 500
	}
	return limit
}
