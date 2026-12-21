package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// QualityAgentChannelEventMessage is one inbound channel event. Payload is the
// raw platform JSON; the adapter re-parses it for the processor.
type QualityAgentChannelEventMessage struct {
	ID                int64
	ChannelID         int64
	EventID           string
	EventType         string
	ExternalMessageID string
	ExternalChatID    string
	ExternalOpenID    string
	Payload           []byte
	Status            storepb.QualityAgentChannelEventStatus
	Attempts          int32
	NextAttemptAt     time.Time
	LastError         string
	ReceivedAt        time.Time
	ProcessedAt       *time.Time
	UpdatedAt         time.Time
}

const qualityAgentChannelEventColumns = `id, channel_id, event_id, event_type,
	external_message_id, external_chat_id, external_open_id, payload, status,
	attempts, next_attempt_at, last_error, received_at, processed_at, updated_at`

func scanQualityAgentChannelEvent(scanner rowScanner) (*QualityAgentChannelEventMessage, error) {
	var (
		message     QualityAgentChannelEventMessage
		status      int16
		processedAt sql.NullTime
	)
	if err := scanner.Scan(&message.ID, &message.ChannelID, &message.EventID,
		&message.EventType, &message.ExternalMessageID, &message.ExternalChatID,
		&message.ExternalOpenID, &message.Payload, &status, &message.Attempts,
		&message.NextAttemptAt, &message.LastError, &message.ReceivedAt,
		&processedAt, &message.UpdatedAt); err != nil {
		return nil, err
	}
	message.Status = storepb.QualityAgentChannelEventStatus(status)
	if processedAt.Valid {
		value := processedAt.Time
		message.ProcessedAt = &value
	}
	return &message, nil
}

// AcceptQualityAgentChannelEventInput stores one raw event. The caller has
// already normalized the header fields it needs for indexing.
type AcceptQualityAgentChannelEventInput struct {
	ChannelID         int64
	EventID           string
	EventType         string
	ExternalMessageID string
	ExternalChatID    string
	ExternalOpenID    string
	Payload           []byte
}

// AcceptQualityAgentChannelEvent inserts one event once per (channel, event id).
// It reports whether the event was new so the caller can skip duplicate work.
func (s *Store) AcceptQualityAgentChannelEvent(ctx context.Context, input *AcceptQualityAgentChannelEventInput) (*QualityAgentChannelEventMessage, bool, error) {
	if input == nil || input.ChannelID <= 0 || input.EventID == "" {
		return nil, false, common.Errorf(common.Invalid, "a channel and event id are required")
	}
	if len(input.Payload) > 1<<20 {
		return nil, false, common.Errorf(common.Invalid, "the event payload is too large")
	}
	payload := input.Payload
	if len(payload) == 0 || !json.Valid(payload) {
		payload = []byte(`{}`)
	}
	message, err := scanQualityAgentChannelEvent(s.GetDB().QueryRowContext(ctx, `
		INSERT INTO quality_agent_channel_event
			(channel_id, event_id, event_type, external_message_id, external_chat_id,
			 external_open_id, payload)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (channel_id, event_id) DO NOTHING
		RETURNING `+qualityAgentChannelEventColumns,
		input.ChannelID, input.EventID, input.EventType, input.ExternalMessageID,
		input.ExternalChatID, input.ExternalOpenID, payload))
	if err == nil {
		return message, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, errors.Wrap(err, "failed to accept the channel event")
	}
	existing, findErr := scanQualityAgentChannelEvent(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentChannelEventColumns+`
		FROM quality_agent_channel_event
		WHERE channel_id = $1 AND event_id = $2`, input.ChannelID, input.EventID))
	if findErr != nil {
		return nil, false, errors.Wrap(findErr, "failed to read the existing channel event")
	}
	return existing, false, nil
}

// RecoverStaleQualityAgentChannelEvents resets PROCESSING events whose worker
// disappeared past the lease, so a restart resumes them.
func (s *Store) RecoverStaleQualityAgentChannelEvents(ctx context.Context, now time.Time, lease time.Duration) (int64, error) {
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_channel_event
		SET status = 1, next_attempt_at = $1,
		    last_error = CASE WHEN last_error = '' THEN 'event lease expired' ELSE last_error END,
		    updated_at = $1
		WHERE status = 2 AND updated_at < $2`, now.UTC(), now.Add(-lease).UTC())
	if err != nil {
		return 0, errors.Wrap(err, "failed to recover stale channel events")
	}
	return result.RowsAffected()
}

// ClaimQualityAgentChannelEvents leases due events for processing. FAILED rows
// below the attempt ceiling are included so a transient error retries.
func (s *Store) ClaimQualityAgentChannelEvents(ctx context.Context, now time.Time, limit int, maxAttempts int32) ([]*QualityAgentChannelEventMessage, error) {
	if limit <= 0 {
		limit = 20
	}
	if maxAttempts <= 0 {
		maxAttempts = QualityAgentOutboundMaxAttempts
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		WITH due AS (
			SELECT id FROM quality_agent_channel_event
			WHERE status IN (1, 5) AND attempts < $3 AND next_attempt_at <= $1
			ORDER BY id
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		)
		UPDATE quality_agent_channel_event e
		SET status = 2, attempts = e.attempts + 1, updated_at = $1
		FROM due
		WHERE e.id = due.id
		RETURNING `+qualifiedChannelEventColumns("e"), now.UTC(), limit, maxAttempts)
	if err != nil {
		return nil, errors.Wrap(err, "failed to claim channel events")
	}
	defer rows.Close()
	var messages []*QualityAgentChannelEventMessage
	for rows.Next() {
		message, scanErr := scanQualityAgentChannelEvent(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan a claimed channel event")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the claimed channel events")
	}
	return messages, nil
}

func qualifiedChannelEventColumns(alias string) string {
	columns := []string{
		"id", "channel_id", "event_id", "event_type", "external_message_id",
		"external_chat_id", "external_open_id", "payload", "status", "attempts",
		"next_attempt_at", "last_error", "received_at", "processed_at", "updated_at",
	}
	for index, column := range columns {
		columns[index] = alias + "." + column
	}
	return strings.Join(columns, ", ")
}

// FinishQualityAgentChannelEvent records the event's terminal or retry state.
func (s *Store) FinishQualityAgentChannelEvent(ctx context.Context, id int64, status storepb.QualityAgentChannelEventStatus, lastError string, nextAttempt time.Time) error {
	if id <= 0 {
		return common.Errorf(common.Invalid, "a channel event id is required")
	}
	now := time.Now().UTC()
	var processedAt *time.Time
	if status == storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_PROCESSED ||
		status == storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_IGNORED ||
		status == storepb.QualityAgentChannelEventStatus_QUALITY_AGENT_CHANNEL_EVENT_STATUS_FAILED {
		processedAt = &now
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_channel_event
		SET status = $2, last_error = $3, next_attempt_at = $4,
		    processed_at = COALESCE($5, processed_at), updated_at = $6
		WHERE id = $1`,
		id, int16(status), truncateStoreText(lastError, 1024), nextAttempt.UTC(),
		processedAt, now); err != nil {
		return errors.Wrap(err, "failed to finish the channel event")
	}
	return nil
}
