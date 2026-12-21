package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/lib/pq"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// MaxQualityAgentMessageAttachments is the hard ceiling of files one owner-visible
// message may deliver. The workspace setting is the product quota; this constant is
// the store's own defense, so a caller that skips the setting still cannot attach an
// unbounded list.
const MaxQualityAgentMessageAttachments = 20

// QualityAgentFile is one uploaded file of a quality agent conversation: the
// metadata and lifecycle row. The bytes live behind the filestore interface,
// addressed by BlobStore and BlobKey; the file is readable through the API only
// once an owner-visible message attaches it.
type QualityAgentFile struct {
	ID             int64
	ResourceID     string
	WorkspaceID    string
	AgentID        int64
	SessionID      int64
	DisplayName    string
	ContentType    string
	SizeBytes      int64
	SHA256         []byte
	BlobStore      string
	BlobKey        string
	IdempotencyKey string
	// ReadyAt is nil while the bytes are not durably stored; a PENDING row is never
	// delivered and is reclaimed by the maintenance pass.
	ReadyAt   *time.Time
	CreatedAt time.Time
}

// CreateQualityAgentFileInput is one upload's metadata. The store owns the file's
// identity: it generates ResourceID and, unless BlobKey overrides it, BlobKey.
type CreateQualityAgentFileInput struct {
	WorkspaceID string
	AgentID     int64
	SessionID   int64
	DisplayName string
	ContentType string
	SizeBytes   int64
	SHA256      []byte
	// BlobStore names the filestore backend; empty means the PostgreSQL backend,
	// whose bytes live in file_blob.
	BlobStore string
	// BlobKey defaults to the generated resource id. Only a non-PostgreSQL backend
	// names a key itself.
	BlobKey string
	// IdempotencyKey is the upload tool's retry key: a second create with the same
	// key and session returns the first row instead of writing a second file.
	IdempotencyKey string
}

const qualityAgentFileColumns = `id, resource_id, workspace_id, agent_id, session_id, display_name,
	content_type, size_bytes, sha256, blob_store, blob_key, idempotency_key, ready_at, created_at`

// qualityAgentFileScanDest lists the scan destinations of qualityAgentFileColumns.
// readyAt carries the nullable ready_at so the row and the attachment readers share
// one projection.
func qualityAgentFileScanDest(file *QualityAgentFile, readyAt *sql.NullTime) []any {
	return []any{
		&file.ID, &file.ResourceID, &file.WorkspaceID, &file.AgentID, &file.SessionID,
		&file.DisplayName, &file.ContentType, &file.SizeBytes, &file.SHA256,
		&file.BlobStore, &file.BlobKey, &file.IdempotencyKey, readyAt, &file.CreatedAt,
	}
}

func setQualityAgentFileReadyAt(file *QualityAgentFile, readyAt sql.NullTime) {
	if !readyAt.Valid {
		return
	}
	value := readyAt.Time
	file.ReadyAt = &value
}

// scanQualityAgentFile reads one quality_agent_file row.
func scanQualityAgentFile(scanner rowScanner) (*QualityAgentFile, error) {
	var (
		file    QualityAgentFile
		readyAt sql.NullTime
	)
	if err := scanner.Scan(qualityAgentFileScanDest(&file, &readyAt)...); err != nil {
		return nil, err
	}
	setQualityAgentFileReadyAt(&file, readyAt)
	return &file, nil
}

// scanQualityAgentMessageAttachment reads one row of the attachment read: the
// message id followed by the file projection.
func scanQualityAgentMessageAttachment(scanner rowScanner) (int64, *QualityAgentFile, error) {
	var (
		messageID int64
		file      QualityAgentFile
		readyAt   sql.NullTime
	)
	dest := append([]any{&messageID}, qualityAgentFileScanDest(&file, &readyAt)...)
	if err := scanner.Scan(dest...); err != nil {
		return 0, nil, err
	}
	setQualityAgentFileReadyAt(&file, readyAt)
	return messageID, &file, nil
}

// newQualityAgentFileRow validates a create input and fills what the store owns:
// the resource id, the blob store default and the blob key default.
func newQualityAgentFileRow(input *CreateQualityAgentFileInput) (*QualityAgentFile, error) {
	if input == nil || input.WorkspaceID == "" || input.AgentID <= 0 || input.SessionID <= 0 {
		return nil, common.Errorf(common.Invalid, "a file needs a workspace, an agent and a session")
	}
	if input.DisplayName == "" {
		return nil, common.Errorf(common.Invalid, "a file needs a display name")
	}
	if input.SizeBytes < 0 {
		return nil, common.Errorf(common.Invalid, "a file size cannot be negative")
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the file resource id")
	}
	if input.BlobStore == "" {
		// The backend name has exactly one source (filestore.BackendPostgres for the
		// PostgreSQL row): defaulting it here would let the row and the registry key
		// drift, leaving PENDING rows no backend can serve.
		return nil, common.Errorf(common.Invalid, "a file needs a storage backend")
	}
	blobStore := input.BlobStore
	blobKey := input.BlobKey
	if blobKey == "" {
		blobKey = resourceID
	}
	sha256 := input.SHA256
	if sha256 == nil {
		// The column is NOT NULL, and the upload path always writes a real hash; an
		// absent one stores an empty bytea rather than a NULL bind error.
		sha256 = []byte{}
	}
	return &QualityAgentFile{
		ResourceID:     resourceID,
		WorkspaceID:    input.WorkspaceID,
		AgentID:        input.AgentID,
		SessionID:      input.SessionID,
		DisplayName:    input.DisplayName,
		ContentType:    input.ContentType,
		SizeBytes:      input.SizeBytes,
		SHA256:         sha256,
		BlobStore:      blobStore,
		BlobKey:        blobKey,
		IdempotencyKey: input.IdempotencyKey,
	}, nil
}

// createQualityAgentFileQuery inserts one metadata row in the PENDING state. A
// retried upload key conflicts on the partial unique index instead of writing a
// second row; the caller reads that row back.
const createQualityAgentFileQuery = `INSERT INTO quality_agent_file
	(resource_id, workspace_id, agent_id, session_id, display_name, content_type, size_bytes,
	 sha256, blob_store, blob_key, idempotency_key)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	ON CONFLICT (session_id, idempotency_key) WHERE idempotency_key <> '' DO NOTHING
	RETURNING ` + qualityAgentFileColumns

const qualityAgentFileByResourceIDQuery = `SELECT ` + qualityAgentFileColumns + `
	FROM quality_agent_file WHERE resource_id = $1`

const qualityAgentFileByResourceIDsQuery = `SELECT ` + qualityAgentFileColumns + `
	FROM quality_agent_file WHERE session_id = $1 AND resource_id = ANY($2) ORDER BY id`

const qualityAgentFileBySessionKeyQuery = `SELECT ` + qualityAgentFileColumns + `
	FROM quality_agent_file WHERE session_id = $1 AND idempotency_key = $2`

// The reclaim locks the candidate row before it re-checks the references: the
// lock is what serializes it against a concurrent attachment append.
const qualityAgentFileReclaimLockQuery = `SELECT ` + qualityAgentFileColumns + `
	FROM quality_agent_file WHERE id = $1 FOR UPDATE`

// A delivered message and a non-terminal file outbox row both keep the file. A
// group reply file has no product attachment, so its outbox row is the only
// reference until the file message reaches a terminal state.
const qualityAgentFileReclaimReferenceQuery = `SELECT EXISTS (
	SELECT 1 FROM quality_agent_message_attachment WHERE file_id = $1)
	OR EXISTS (
	SELECT 1 FROM quality_agent_outbound_message o
	JOIN quality_agent_file f ON f.resource_id = o.content
	WHERE f.id = $1 AND o.kind = $2 AND o.state IN ($3, $4))`

// qualityAgentFileOutboundReferenceArgs are the kind and states the outbox
// reference checks bind: one delivered file message still PENDING or SENDING.
func qualityAgentFileOutboundReferenceArgs() []any {
	return []any{
		int16(storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_FILE),
		int16(storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_PENDING),
		int16(storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENDING),
	}
}

const qualityAgentFileReclaimDeleteQuery = `DELETE FROM quality_agent_file WHERE id = $1`

// CreateQualityAgentFile records one uploaded file in the PENDING state. The caller
// stores the bytes and marks it ready; a retried call with the same session and
// idempotency key returns the row the first call wrote, READY or still PENDING.
func (s *Store) CreateQualityAgentFile(ctx context.Context, input *CreateQualityAgentFileInput) (*QualityAgentFile, error) {
	row, err := newQualityAgentFileRow(input)
	if err != nil {
		return nil, err
	}
	created, err := scanQualityAgentFile(s.GetDB().QueryRowContext(ctx, createQualityAgentFileQuery,
		row.ResourceID, row.WorkspaceID, row.AgentID, row.SessionID, row.DisplayName,
		row.ContentType, row.SizeBytes, row.SHA256, row.BlobStore, row.BlobKey,
		row.IdempotencyKey))
	if err == nil {
		return created, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.Wrap(err, "failed to create the quality agent file")
	}
	if row.IdempotencyKey == "" {
		// An insert without a key cannot lose a conflict, so this is a driver
		// failure, not a retried upload.
		return nil, errors.Wrap(err, "failed to create the quality agent file")
	}
	// The partial unique index rejected the insert: a retried upload already owns
	// this (session, key) pair, and the tool must get that same file back.
	existing, err := scanQualityAgentFile(s.GetDB().QueryRowContext(ctx,
		qualityAgentFileBySessionKeyQuery, row.SessionID, row.IdempotencyKey))
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the existing quality agent file")
	}
	return existing, nil
}

// GetQualityAgentFileByResourceID reads one file by its API-facing resource id.
func (s *Store) GetQualityAgentFileByResourceID(ctx context.Context, resourceID string) (*QualityAgentFile, error) {
	if resourceID == "" {
		return nil, common.Errorf(common.Invalid, "a file resource id is required")
	}
	file, err := scanQualityAgentFile(s.GetDB().QueryRowContext(ctx, qualityAgentFileByResourceIDQuery, resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the quality agent file does not exist")
		}
		return nil, errors.Wrap(err, "failed to read the quality agent file")
	}
	return file, nil
}

// GetQualityAgentFileBySessionKey returns the row an upload's retry key already
// wrote, or nil when the key is unused. The upload tool asks before it enforces the
// quotas: a retry of an upload that already exists must complete or return the row,
// not be refused because the retry would have written nothing.
func (s *Store) GetQualityAgentFileBySessionKey(ctx context.Context, sessionID int64, idempotencyKey string) (*QualityAgentFile, error) {
	if sessionID <= 0 || idempotencyKey == "" {
		return nil, nil
	}
	file, err := scanQualityAgentFile(s.GetDB().QueryRowContext(ctx,
		qualityAgentFileBySessionKeyQuery, sessionID, idempotencyKey))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the quality agent file by its key")
	}
	return file, nil
}

// ListQualityAgentFilesByResourceIDs resolves the names one delivery tool call named
// to their metadata rows, scoped to the uploading session.
func (s *Store) ListQualityAgentFilesByResourceIDs(ctx context.Context, sessionID int64, resourceIDs []string) ([]*QualityAgentFile, error) {
	if sessionID <= 0 {
		return nil, common.Errorf(common.Invalid, "a session id is required")
	}
	if len(resourceIDs) == 0 {
		return nil, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, qualityAgentFileByResourceIDsQuery,
		sessionID, pq.Array(resourceIDs))
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent files")
	}
	defer rows.Close()
	files := make([]*QualityAgentFile, 0, len(resourceIDs))
	for rows.Next() {
		file, scanErr := scanQualityAgentFile(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to read a quality agent file")
		}
		files = append(files, file)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent files")
	}
	return files, nil
}

const markQualityAgentFileReadyQuery = `UPDATE quality_agent_file
	SET ready_at = COALESCE(ready_at, $2) WHERE id = $1`

// MarkQualityAgentFileReady records that the bytes are durably stored. The first
// ready timestamp wins, so a retried upload does not move the file's age.
func (s *Store) MarkQualityAgentFileReady(ctx context.Context, id int64, readyAt time.Time) error {
	if id <= 0 {
		return common.Errorf(common.Invalid, "a file id is required")
	}
	if readyAt.IsZero() {
		return common.Errorf(common.Invalid, "a ready time is required")
	}
	result, err := s.GetDB().ExecContext(ctx, markQualityAgentFileReadyQuery, id, readyAt.UTC())
	if err != nil {
		return errors.Wrap(err, "failed to mark the quality agent file ready")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return errors.Wrap(err, "failed to count the marked quality agent file")
	}
	if affected == 0 {
		return common.Errorf(common.NotFound, "the quality agent file does not exist")
	}
	return nil
}

const countQualityAgentFilesSinceQuery = `SELECT COUNT(*), COALESCE(SUM(size_bytes), 0)
	FROM quality_agent_file WHERE agent_id = $1 AND created_at > $2`

// CountQualityAgentFilesSince counts the files and bytes one agent uploaded since an
// instant: the rolling daily quota the upload tool checks.
func (s *Store) CountQualityAgentFilesSince(ctx context.Context, agentID int64, since time.Time) (int64, int64, error) {
	if agentID <= 0 {
		return 0, 0, common.Errorf(common.Invalid, "an agent id is required")
	}
	var (
		count int64
		bytes int64
	)
	if err := s.GetDB().QueryRowContext(ctx, countQualityAgentFilesSinceQuery, agentID, since.UTC()).
		Scan(&count, &bytes); err != nil {
		return 0, 0, errors.Wrap(err, "failed to count the quality agent files")
	}
	return count, bytes, nil
}

// qualityAgentFileDeliveredQuery is the download authorization predicate: a file is
// delivered when an owner-visible ASSISTANT message attaches it. An uploaded but
// undelivered file is not readable through the API even by the owner.
const qualityAgentFileDeliveredQuery = `SELECT EXISTS (
	SELECT 1 FROM quality_agent_message_attachment a
	JOIN quality_agent_message m ON m.id = a.message_id
	WHERE a.file_id = $1 AND m.role = $2 AND m.audience = $3)`

func qualityAgentFileDeliveredArgs(fileID int64) []any {
	return []any{
		fileID,
		int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT),
		int16(storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER),
	}
}

// QualityAgentFileIsDelivered reports whether an owner-visible message attaches the
// file.
func (s *Store) QualityAgentFileIsDelivered(ctx context.Context, fileID int64) (bool, error) {
	if fileID <= 0 {
		return false, common.Errorf(common.Invalid, "a file id is required")
	}
	var delivered bool
	if err := s.GetDB().QueryRowContext(ctx, qualityAgentFileDeliveredQuery,
		qualityAgentFileDeliveredArgs(fileID)...).Scan(&delivered); err != nil {
		return false, errors.Wrap(err, "failed to read the quality agent file delivery")
	}
	return delivered, nil
}

// qualityAgentFilePruneQuery selects the reclaimable rows in one page: the PENDING
// uploads older than $1 and the READY files no message ever attached and no
// non-terminal file outbox row still references older than $2. A referenced file
// is never selected, whatever its age.
const qualityAgentFilePruneQuery = `SELECT ` + qualityAgentFileColumns + `
	FROM quality_agent_file f
	WHERE NOT EXISTS (
		SELECT 1 FROM quality_agent_message_attachment a WHERE a.file_id = f.id)
		AND NOT EXISTS (
			SELECT 1 FROM quality_agent_outbound_message o
			WHERE o.content = f.resource_id AND o.kind = $4 AND o.state IN ($5, $6))
		AND ((f.ready_at IS NULL AND f.created_at < $1)
			OR (f.ready_at IS NOT NULL AND f.ready_at < $2))
	ORDER BY f.created_at, f.id
	LIMIT $3`

// ListQualityAgentFilesForPrune returns one page of files the reclaimer may delete:
// aborted uploads (PENDING before pendingBefore) and uploads no message delivered
// and no non-terminal file outbox row references (READY and unreferenced before
// orphanBefore).
func (s *Store) ListQualityAgentFilesForPrune(ctx context.Context, pendingBefore, orphanBefore time.Time, limit int) ([]*QualityAgentFile, error) {
	if limit <= 0 {
		limit = 500
	}
	args := append([]any{pendingBefore.UTC(), orphanBefore.UTC(), limit}, qualityAgentFileOutboundReferenceArgs()...)
	rows, err := s.GetDB().QueryContext(ctx, qualityAgentFilePruneQuery, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent files to prune")
	}
	defer rows.Close()
	var files []*QualityAgentFile
	for rows.Next() {
		file, scanErr := scanQualityAgentFile(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to read a quality agent file to prune")
		}
		files = append(files, file)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent files to prune")
	}
	return files, nil
}

// ReclaimUnreferencedQualityAgentFile deletes one candidate metadata row only if no
// message delivers it and no non-terminal file outbox row references it, returning
// the deleted row so the caller can remove its bytes afterwards. nil means the row
// was already gone or became referenced while the reclaimer ran.
//
// The transaction locks the row before it re-checks the reference: a concurrent
// delivery takes a shared lock on the same row, so the two serialize. The delivery
// either commits first (this call sees the attachment and keeps the file) or fails
// its attachment lookup after the delete. Deleting the row before its bytes leaves a
// window a crash can strand bytes in; the orphan-blob sweep exists for exactly that,
// while deleting bytes first would lose a file a message just delivered.
func (s *Store) ReclaimUnreferencedQualityAgentFile(ctx context.Context, id int64) (*QualityAgentFile, error) {
	if id <= 0 {
		return nil, common.Errorf(common.Invalid, "a file id is required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the file reclaim transaction")
	}
	defer func() { _ = tx.Rollback() }()
	file, err := scanQualityAgentFile(tx.QueryRowContext(ctx, qualityAgentFileReclaimLockQuery, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to lock the quality agent file to reclaim")
	}
	var referenced bool
	referenceArgs := append([]any{id}, qualityAgentFileOutboundReferenceArgs()...)
	if err := tx.QueryRowContext(ctx, qualityAgentFileReclaimReferenceQuery, referenceArgs...).
		Scan(&referenced); err != nil {
		return nil, errors.Wrap(err, "failed to re-check whether a message or file message references the quality agent file")
	}
	if referenced {
		return nil, nil
	}
	if _, err := tx.ExecContext(ctx, qualityAgentFileReclaimDeleteQuery, id); err != nil {
		return nil, errors.Wrap(err, "failed to delete the quality agent file")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the file reclaim")
	}
	return file, nil
}

// qualityAgentMessageAttachmentsQuery reads the delivered files of one page of
// messages in render order. A file that never became READY is left out rather than
// rendered as a broken attachment.
const qualityAgentMessageAttachmentsQuery = `SELECT a.message_id, ` + qualityAgentFileColumns + `
	FROM quality_agent_message_attachment a
	JOIN quality_agent_file f ON f.id = a.file_id
	WHERE a.message_id = ANY($1) AND f.ready_at IS NOT NULL
	ORDER BY a.message_id, a.ordinal`

// ListQualityAgentMessageAttachments loads the attachments of one page of messages:
// one query, keyed by message id, each list in the order the model supplied it.
func (s *Store) ListQualityAgentMessageAttachments(ctx context.Context, messageIDs []int64) (map[int64][]*QualityAgentFile, error) {
	attachments := make(map[int64][]*QualityAgentFile)
	if len(messageIDs) == 0 {
		return attachments, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, qualityAgentMessageAttachmentsQuery, pq.Array(messageIDs))
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent message attachments")
	}
	defer rows.Close()
	for rows.Next() {
		messageID, file, scanErr := scanQualityAgentMessageAttachment(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to read a quality agent message attachment")
		}
		attachments[messageID] = append(attachments[messageID], file)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent message attachments")
	}
	return attachments, nil
}

// qualityAgentFileAttachmentLookupQuery pins the delivery eligibility of one
// append: every attached file must exist, belong to the uploading session and be
// READY. FOR SHARE keeps the reclaimer from deleting a file between this check and
// the join insert.
const qualityAgentFileAttachmentLookupQuery = `SELECT id FROM quality_agent_file
	WHERE id = ANY($1) AND session_id = $2 AND ready_at IS NOT NULL
	FOR SHARE`

// validateQualityAgentAttachments is the store's own delivery gate, independent of
// the tool layer's quota: only an owner-visible assistant row may carry files, the
// list is deduplicated preserving the first occurrence, and the hard ceiling caps it.
func validateQualityAgentAttachments(role storepb.QualityAgentMessageRole, audience storepb.QualityAgentMessageAudience, attachments []*QualityAgentFile) ([]*QualityAgentFile, error) {
	if len(attachments) == 0 {
		return nil, nil
	}
	if role != storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT ||
		audience != storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER {
		return nil, common.Errorf(common.Invalid, "only an owner-visible assistant message can deliver files")
	}
	seen := make(map[int64]struct{}, len(attachments))
	files := make([]*QualityAgentFile, 0, len(attachments))
	for _, file := range attachments {
		if file == nil || file.ID <= 0 {
			return nil, common.Errorf(common.Invalid, "an attachment must name a stored file")
		}
		if _, ok := seen[file.ID]; ok {
			continue
		}
		seen[file.ID] = struct{}{}
		files = append(files, file)
	}
	if len(files) > MaxQualityAgentMessageAttachments {
		return nil, common.Errorf(common.Invalid, "a message can deliver at most %d files",
			MaxQualityAgentMessageAttachments)
	}
	return files, nil
}

// appendQualityAgentMessageAttachmentsTx writes the attachment rows of one message
// inside the append transaction. The eligibility SELECT locks the files before the
// join rows are written; a file that is missing, foreign or PENDING aborts the whole
// append, so a message never shows a file the caller may not read.
func appendQualityAgentMessageAttachmentsTx(ctx context.Context, tx *sql.Tx, messageID, sessionID int64, files []*QualityAgentFile) error {
	ids := make([]int64, 0, len(files))
	for _, file := range files {
		ids = append(ids, file.ID)
	}
	if err := lockQualityAgentAttachments(ctx, tx, sessionID, ids); err != nil {
		return err
	}
	for ordinal, file := range files {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO quality_agent_message_attachment (message_id, file_id, ordinal)
			VALUES ($1, $2, $3)`, messageID, file.ID, ordinal); err != nil {
			return errors.Wrap(err, "failed to attach a quality agent file to the message")
		}
	}
	return nil
}

// lockQualityAgentAttachments verifies and locks the files one message delivers. The
// error deliberately does not say which file failed: the caller must not learn
// whether an id exists in another session.
func lockQualityAgentAttachments(ctx context.Context, tx *sql.Tx, sessionID int64, ids []int64) error {
	rows, err := tx.QueryContext(ctx, qualityAgentFileAttachmentLookupQuery, pq.Array(ids), sessionID)
	if err != nil {
		return errors.Wrap(err, "failed to lock the delivered quality agent files")
	}
	defer rows.Close()
	found := 0
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return errors.Wrap(err, "failed to read a delivered quality agent file")
		}
		found++
	}
	if err := rows.Err(); err != nil {
		return errors.Wrap(err, "failed to lock the delivered quality agent files")
	}
	if found != len(ids) {
		return common.Errorf(common.Invalid,
			"every delivered file must be uploaded and stored in this session")
	}
	return nil
}
