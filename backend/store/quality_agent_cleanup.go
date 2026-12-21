package store

import (
	"context"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
)

const (
	// QualityAgentEventMaxAttempts is the automatic retry budget of one inbound
	// channel event. A FAILED row below it is still retried and must not be swept.
	QualityAgentEventMaxAttempts int32 = 6
	// qualityAgentCleanupBatch bounds one retention delete so a large backlog
	// cannot hold a long lock on the live tables.
	qualityAgentCleanupBatch = 1000
)

// DeleteQualityAgentRoomMessagesBefore removes processed group room messages
// older than before in bounded batches. Unread work, unread thread replies and
// thread roots that still have a subscription are never removed.
func (s *Store) DeleteQualityAgentRoomMessagesBefore(ctx context.Context, workspaceID string, before time.Time, limit int) (int64, error) {
	if workspaceID == "" {
		return 0, common.Errorf(common.Invalid, "a workspace id is required")
	}
	if limit <= 0 || limit > qualityAgentCleanupBatch {
		limit = qualityAgentCleanupBatch
	}
	result, err := s.GetDB().ExecContext(ctx, `
		DELETE FROM quality_agent_room_message
		WHERE id IN (
			SELECT m.id
			FROM quality_agent_room_message m
			JOIN quality_agent_conversation c ON c.id = m.conversation_id
			LEFT JOIN quality_agent_room_cursor rc
			  ON rc.agent_id = c.agent_id AND rc.conversation_id = c.id
			WHERE c.workspace_id = $1 AND c.kind = 2 AND m.created_at < $2
			  AND m.room_version <= COALESCE(rc.processed_version, c.version)
			  AND NOT EXISTS (
				SELECT 1 FROM quality_agent_thread_participant tp
				WHERE tp.thread_root_message_id = m.id)
			  AND (m.thread_root_message_id IS NULL OR NOT EXISTS (
				SELECT 1 FROM quality_agent_thread_participant tp
				WHERE tp.conversation_id = m.conversation_id
				  AND tp.thread_root_message_id = m.thread_root_message_id
				  AND tp.agent_id = c.agent_id
				  AND tp.processed_version < m.room_version))
			ORDER BY m.id
			LIMIT $3)`, workspaceID, before.UTC(), limit)
	if err != nil {
		return 0, errors.Wrap(err, "failed to delete the expired room messages")
	}
	return result.RowsAffected()
}

// DeleteQualityAgentChannelEventsBefore removes terminal inbound channel events
// older than before in bounded batches. A FAILED row still inside its retry
// budget is not terminal and stays.
func (s *Store) DeleteQualityAgentChannelEventsBefore(ctx context.Context, before time.Time, limit int) (int64, error) {
	if limit <= 0 || limit > qualityAgentCleanupBatch {
		limit = qualityAgentCleanupBatch
	}
	result, err := s.GetDB().ExecContext(ctx, `
		DELETE FROM quality_agent_channel_event
		WHERE id IN (
			SELECT id FROM quality_agent_channel_event
			WHERE (status IN (3, 4) OR (status = 5 AND attempts >= $3))
			  AND COALESCE(processed_at, updated_at) < $1
			ORDER BY id
			LIMIT $2)`, before.UTC(), limit, QualityAgentEventMaxAttempts)
	if err != nil {
		return 0, errors.Wrap(err, "failed to delete the expired channel events")
	}
	return result.RowsAffected()
}

// DeleteQualityAgentOutboundMessagesBefore removes terminal outbound rows older
// than before in bounded batches. Pending and in-flight rows are never removed.
func (s *Store) DeleteQualityAgentOutboundMessagesBefore(ctx context.Context, before time.Time, limit int) (int64, error) {
	if limit <= 0 || limit > qualityAgentCleanupBatch {
		limit = qualityAgentCleanupBatch
	}
	result, err := s.GetDB().ExecContext(ctx, `
		DELETE FROM quality_agent_outbound_message
		WHERE id IN (
			SELECT id FROM quality_agent_outbound_message
			WHERE state IN (3, 4, 5) AND updated_at < $1
			ORDER BY id
			LIMIT $2)`, before.UTC(), limit)
	if err != nil {
		return 0, errors.Wrap(err, "failed to delete the expired outbound messages")
	}
	return result.RowsAffected()
}
