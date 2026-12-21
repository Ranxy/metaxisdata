package store

import (
	"context"
	"database/sql"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	md "github.com/Ranxy/metaxisdata/backend/component/dataquality/markdown"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

const (
	// QualityAgentOutboundChunkRunes keeps one Feishu post message comfortably
	// below the platform's 30 KB request body limit while leaving room for the
	// owner link.
	QualityAgentOutboundChunkRunes = 3000
	// QualityAgentOutboundMaxAttempts is the automatic retry budget of one chunk.
	QualityAgentOutboundMaxAttempts = 6
)

// QualityAgentOutboundMessage is one queued outbound chunk.
type QualityAgentOutboundMessage struct {
	ID                    int64
	ResourceID            string
	ConversationID        *int64
	TranscriptMessageID   *int64
	RoomMessageID         *int64
	ChannelID             int64
	ConversationBindingID *int64
	ExternalChatID        string
	ReplyToExternalID     string
	ReplyInThread         bool
	Kind                  storepb.QualityAgentOutboundKind
	Content               string
	ChunkIndex            int32
	ChunkCount            int32
	IdempotencyKey        string
	UUID                  string
	IncludeOwnerLink      bool
	State                 storepb.QualityAgentOutboundState
	Attempts              int32
	NextAttemptAt         time.Time
	LastError             string
	ExternalMessageID     string
	SentAt                *time.Time
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

const qualityAgentOutboundColumns = `id, resource_id, conversation_id,
	transcript_message_id, room_message_id, channel_id, conversation_binding_id,
	external_chat_id, reply_to_external_id, reply_in_thread, kind, content,
	chunk_index, chunk_count, idempotency_key, uuid, include_owner_link, state,
	attempts, next_attempt_at, last_error, external_message_id, sent_at,
	created_at, updated_at`

func scanQualityAgentOutbound(scanner rowScanner) (*QualityAgentOutboundMessage, error) {
	var (
		message               QualityAgentOutboundMessage
		conversationID        sql.NullInt64
		transcriptMessageID   sql.NullInt64
		roomMessageID         sql.NullInt64
		conversationBindingID sql.NullInt64
		kind                  int16
		state                 int16
		sentAt                sql.NullTime
	)
	if err := scanner.Scan(&message.ID, &message.ResourceID, &conversationID,
		&transcriptMessageID, &roomMessageID, &message.ChannelID,
		&conversationBindingID, &message.ExternalChatID,
		&message.ReplyToExternalID, &message.ReplyInThread, &kind,
		&message.Content, &message.ChunkIndex, &message.ChunkCount,
		&message.IdempotencyKey, &message.UUID, &message.IncludeOwnerLink,
		&state, &message.Attempts, &message.NextAttemptAt, &message.LastError,
		&message.ExternalMessageID, &sentAt, &message.CreatedAt,
		&message.UpdatedAt); err != nil {
		return nil, err
	}
	if conversationID.Valid {
		value := conversationID.Int64
		message.ConversationID = &value
	}
	if transcriptMessageID.Valid {
		value := transcriptMessageID.Int64
		message.TranscriptMessageID = &value
	}
	if roomMessageID.Valid {
		value := roomMessageID.Int64
		message.RoomMessageID = &value
	}
	if conversationBindingID.Valid {
		value := conversationBindingID.Int64
		message.ConversationBindingID = &value
	}
	if sentAt.Valid {
		value := sentAt.Time
		message.SentAt = &value
	}
	message.Kind = storepb.QualityAgentOutboundKind(kind)
	message.State = storepb.QualityAgentOutboundState(state)
	return &message, nil
}

// CreateQualityAgentOutboundMessageInput is one logical outbound message.
// Markdown text is split into chunks; card content is sent as one message.
type CreateQualityAgentOutboundMessageInput struct {
	ConversationID        *int64
	TranscriptMessageID   *int64
	RoomMessageID         *int64
	ChannelID             int64
	ConversationBindingID *int64
	ExternalChatID        string
	ReplyToExternalID     string
	ReplyInThread         bool
	Kind                  storepb.QualityAgentOutboundKind
	Content               string
	IdempotencyKey        string
	IncludeOwnerLink      bool
}

// EnqueueQualityAgentOutboundMessage queues one message, returning the rows that
// exist for its idempotency key (new or already queued). A retry returns the
// same rows without enqueueing a second send.
func (s *Store) EnqueueQualityAgentOutboundMessage(ctx context.Context, input *CreateQualityAgentOutboundMessageInput) ([]*QualityAgentOutboundMessage, error) {
	if input == nil {
		return nil, common.Errorf(common.Invalid, "an outbound message is required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the outbound enqueue transaction")
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertQualityAgentOutboundTx(ctx, tx, input); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the outbound enqueue")
	}
	return s.listQualityAgentOutboundByIdempotency(ctx, input.IdempotencyKey)
}

// insertQualityAgentOutboundTx queues one message inside an existing
// transaction. The unique (idempotency_key, chunk_index) index makes a retried
// enqueue a no-op.
func insertQualityAgentOutboundTx(ctx context.Context, tx *sql.Tx, input *CreateQualityAgentOutboundMessageInput) error {
	if input == nil || input.ChannelID <= 0 || input.ExternalChatID == "" ||
		strings.TrimSpace(input.IdempotencyKey) == "" {
		return common.Errorf(common.Invalid, "an outbound message needs a channel, chat and idempotency key")
	}
	kind := input.Kind
	if kind == storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_UNSPECIFIED {
		kind = storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT
	}
	chunks := []string{input.Content}
	if kind == storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT {
		chunks = splitQualityAgentOutboundText(input.Content, QualityAgentOutboundChunkRunes)
	}
	if len(chunks) == 0 {
		return common.Errorf(common.Invalid, "an outbound message needs content")
	}
	now := time.Now().UTC()
	for index, chunk := range chunks {
		resourceID, err := common.RandomString(12)
		if err != nil {
			return errors.Wrap(err, "failed to generate the outbound message id")
		}
		uuid, err := common.RandomResourceID(24)
		if err != nil {
			return errors.Wrap(err, "failed to generate the outbound uuid")
		}
		_, err = scanQualityAgentOutbound(tx.QueryRowContext(ctx, `
			INSERT INTO quality_agent_outbound_message
				(resource_id, conversation_id, transcript_message_id, room_message_id,
				 channel_id, conversation_binding_id, external_chat_id,
				 reply_to_external_id, reply_in_thread, kind, content,
				 chunk_index, chunk_count, idempotency_key, uuid,
				 include_owner_link, state, next_attempt_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14,
				$15, $16, 1, $17)
			ON CONFLICT (idempotency_key, chunk_index) DO NOTHING
			RETURNING `+qualityAgentOutboundColumns,
			resourceID, input.ConversationID, input.TranscriptMessageID,
			input.RoomMessageID, input.ChannelID, input.ConversationBindingID,
			input.ExternalChatID, input.ReplyToExternalID, input.ReplyInThread,
			int16(kind), chunk, index, len(chunks), input.IdempotencyKey, uuid,
			input.IncludeOwnerLink, now))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				// Already queued by an earlier attempt with the same key.
				continue
			}
			return errors.Wrap(err, "failed to queue the outbound message")
		}
	}
	return nil
}

// splitQualityAgentOutboundText splits Markdown text between blocks first, so a
// table, paragraph or fenced code block stays in one message when it fits. A
// block larger than the limit falls back to a rune boundary, preferring a
// newline or space in the second half so a word is not cut.
func splitQualityAgentOutboundText(content string, limit int) []string {
	if content == "" {
		return nil
	}
	if limit <= 0 || utf8.RuneCountInString(content) <= limit {
		return []string{content}
	}
	chunks := make([]string, 0, (utf8.RuneCountInString(content)+limit-1)/limit)
	var current strings.Builder
	currentRunes := 0
	flush := func() {
		if current.Len() == 0 {
			return
		}
		chunks = append(chunks, current.String())
		current.Reset()
		currentRunes = 0
	}
	for _, block := range markdownBlocks(content) {
		blockRunes := utf8.RuneCountInString(block)
		if blockRunes > limit {
			flush()
			chunks = append(chunks, splitQualityAgentOutboundLongBlock(block, limit)...)
			continue
		}
		if currentRunes > 0 && currentRunes+blockRunes > limit {
			flush()
		}
		_, _ = current.WriteString(block)
		currentRunes += blockRunes
	}
	flush()
	return chunks
}

// markdownBlocks splits content at blank lines outside fenced code. Each block
// keeps its trailing blank lines, so concatenating the blocks reproduces the input.
func markdownBlocks(content string) []string {
	var blocks []string
	var current strings.Builder
	inFence := false
	var fenceChar byte
	fenceLen := 0
	for _, line := range strings.SplitAfter(content, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if inFence {
			_, _ = current.WriteString(line)
			if md.ClosesFence(trimmed, fenceChar, fenceLen) {
				inFence = false
			}
			continue
		}
		if char, length := md.OpeningFence(trimmed); length >= 3 {
			inFence = true
			fenceChar = char
			fenceLen = length
			_, _ = current.WriteString(line)
			continue
		}
		_, _ = current.WriteString(line)
		if strings.TrimSpace(line) == "" {
			blocks = append(blocks, current.String())
			current.Reset()
		}
	}
	if current.Len() > 0 {
		blocks = append(blocks, current.String())
	}
	return blocks
}

func splitQualityAgentOutboundLongBlock(content string, limit int) []string {
	runes := []rune(content)
	if len(runes) <= limit {
		return []string{content}
	}
	chunks := make([]string, 0, (len(runes)+limit-1)/limit)
	for len(runes) > 0 {
		if len(runes) <= limit {
			chunks = append(chunks, string(runes))
			break
		}
		cut := limit
		for index := limit - 1; index >= limit/2; index-- {
			if runes[index] == '\n' || runes[index] == ' ' {
				cut = index + 1
				break
			}
		}
		chunks = append(chunks, string(runes[:cut]))
		runes = runes[cut:]
	}
	return chunks
}

func (s *Store) listQualityAgentOutboundByIdempotency(ctx context.Context, key string) ([]*QualityAgentOutboundMessage, error) {
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+qualityAgentOutboundColumns+`
		FROM quality_agent_outbound_message
		WHERE idempotency_key = $1
		ORDER BY chunk_index`, key)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the queued outbound messages")
	}
	defer rows.Close()
	var messages []*QualityAgentOutboundMessage
	for rows.Next() {
		message, scanErr := scanQualityAgentOutbound(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan an outbound message")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the outbound messages")
	}
	return messages, nil
}

// ListQualityAgentOutboundMessagesByIdempotencyKey returns every chunk queued
// under one logical message key; empty when nothing was queued.
func (s *Store) ListQualityAgentOutboundMessagesByIdempotencyKey(ctx context.Context, key string) ([]*QualityAgentOutboundMessage, error) {
	return s.listQualityAgentOutboundByIdempotency(ctx, key)
}

// RecoverStaleQualityAgentOutboundMessages returns SENDING rows stuck past the
// lease to PENDING so a crashed worker cannot leave a message invisible.
func (s *Store) RecoverStaleQualityAgentOutboundMessages(ctx context.Context, now time.Time, lease time.Duration) (int64, error) {
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_outbound_message
		SET state = 1,
		    next_attempt_at = $1,
		    last_error = CASE WHEN last_error = '' THEN 'delivery lease expired' ELSE last_error END,
		    updated_at = $1
		WHERE state = 2 AND updated_at < $2`, now.UTC(), now.Add(-lease).UTC())
	if err != nil {
		return 0, errors.Wrap(err, "failed to recover stale outbound messages")
	}
	return result.RowsAffected()
}

// ClaimQualityAgentOutboundMessages leases due pending chunks. Claim order is
// row-id order, so chunks of one logical message are sent in sequence.
func (s *Store) ClaimQualityAgentOutboundMessages(ctx context.Context, now time.Time, limit int) ([]*QualityAgentOutboundMessage, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		WITH due AS (
			SELECT id FROM quality_agent_outbound_message
			WHERE state = 1 AND next_attempt_at <= $1
			ORDER BY id
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		UPDATE quality_agent_outbound_message m
		SET state = 2, attempts = m.attempts + 1, updated_at = $1
		FROM due
		WHERE m.id = due.id
		RETURNING `+qualifiedOutboundColumns("m"), now.UTC(), limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to claim outbound messages")
	}
	defer rows.Close()
	var messages []*QualityAgentOutboundMessage
	for rows.Next() {
		message, scanErr := scanQualityAgentOutbound(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan a claimed outbound message")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the claimed outbound messages")
	}
	return messages, nil
}

func qualifiedOutboundColumns(alias string) string {
	columns := strings.Split(qualityAgentOutboundColumns, ",")
	for index, column := range columns {
		columns[index] = alias + "." + strings.TrimSpace(column)
	}
	return strings.Join(columns, ", ")
}

// FinishQualityAgentOutboundMessage records the outcome of one attempt.
func (s *Store) FinishQualityAgentOutboundMessage(ctx context.Context, id int64, state storepb.QualityAgentOutboundState, externalMessageID, lastError string, nextAttempt time.Time) error {
	if id <= 0 {
		return common.Errorf(common.Invalid, "an outbound message id is required")
	}
	now := time.Now().UTC()
	var sentAt *time.Time
	if state == storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT {
		sentAt = &now
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_outbound_message
		SET state = $2, external_message_id = $3, last_error = $4,
		    next_attempt_at = $5, sent_at = COALESCE($6, sent_at), updated_at = $7
		WHERE id = $1`,
		id, int16(state), externalMessageID, truncateStoreText(lastError, 1024),
		nextAttempt.UTC(), sentAt, now); err != nil {
		return errors.Wrap(err, "failed to finish the outbound message")
	}
	return nil
}

// UpdatePendingQualityAgentOutboundContent replaces the body of an outbound row
// that has not been claimed yet. It is used to refresh a card decision before
// the card is sent; once the row is SENDING or terminal the caller must update
// the delivered card instead.
func (s *Store) UpdatePendingQualityAgentOutboundContent(ctx context.Context, id int64, content string) (bool, error) {
	if id <= 0 || strings.TrimSpace(content) == "" {
		return false, common.Errorf(common.Invalid, "an outbound id and content are required")
	}
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_outbound_message
		SET content = $2, updated_at = NOW()
		WHERE id = $1 AND state = 1`, id, content)
	if err != nil {
		return false, errors.Wrap(err, "failed to update the pending outbound content")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the updated outbound row")
	}
	return affected > 0, nil
}

// CountPendingQualityAgentOutboundMessages counts the rows the outbox still has
// to deliver (PENDING or SENDING) for the runner's backlog gauge.
func (s *Store) CountPendingQualityAgentOutboundMessages(ctx context.Context) (int, error) {
	var count int
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quality_agent_outbound_message WHERE state IN (1, 2)`).Scan(&count); err != nil {
		return 0, errors.Wrap(err, "failed to count the pending agent outbound messages")
	}
	return count, nil
}

// SetQualityAgentRoomMessageExternalIDs records the platform message id, and
// for a threaded reply its thread id, on the room row it delivered.
func (s *Store) SetQualityAgentRoomMessageExternalIDs(ctx context.Context, roomMessageID int64, externalMessageID, externalThreadID string) error {
	if roomMessageID <= 0 || externalMessageID == "" {
		return nil
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_room_message
		SET external_message_id = $2,
		    external_thread_id = CASE WHEN $3 = '' THEN external_thread_id ELSE $3 END
		WHERE id = $1`, roomMessageID, externalMessageID, externalThreadID); err != nil {
		if isUniqueViolation(err) {
			return common.Errorf(common.Conflict, "the external message is already linked to another room message")
		}
		return errors.Wrap(err, "failed to record the room message external id")
	}
	return nil
}

// GetQualityAgentOutboundMessageByExternalMessageID resolves an inbound reply
// target to the outbound chunk that produced it. nil means no such message.
func (s *Store) GetQualityAgentOutboundMessageByExternalMessageID(ctx context.Context, channelID int64, externalMessageID string) (*QualityAgentOutboundMessage, error) {
	if channelID <= 0 || externalMessageID == "" {
		return nil, nil
	}
	message, err := scanQualityAgentOutbound(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentOutboundColumns+`
		FROM quality_agent_outbound_message
		WHERE channel_id = $1 AND external_message_id = $2
		ORDER BY id DESC LIMIT 1`, channelID, externalMessageID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the outbound message by external id")
	}
	return message, nil
}

// GetQualityAgentOutboundMessage reads one outbox row by id; nil means none.
func (s *Store) GetQualityAgentOutboundMessage(ctx context.Context, id int64) (*QualityAgentOutboundMessage, error) {
	if id <= 0 {
		return nil, nil
	}
	message, err := scanQualityAgentOutbound(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentOutboundColumns+`
		FROM quality_agent_outbound_message WHERE id = $1`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the outbound message")
	}
	return message, nil
}
