package store

import (
	"context"
	"database/sql"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// CreateQualityAgentGroupAgentMessageInput posts one deterministic AGENT message
// into a bound group room and queues its Feishu copy in the same transaction.
// The idempotency key makes a retried share or notice converge on one row.
type CreateQualityAgentGroupAgentMessageInput struct {
	WorkspaceID       string
	ConversationID    int64
	Content           string
	IdempotencyKey    string
	ReplyToExternalID string
	ReplyInThread     bool
}

// CreateQualityAgentGroupAgentMessage appends one group room message and its
// outbox copy. It is used for deterministic owner-approved results, approval
// request notices and explicit report shares. A retry with the same key reuses
// the room message; if any outbox chunk ended FAILED or CANCELLED, the retry
// re-queues those chunks with a fresh attempt budget and the current binding.
func (s *Store) CreateQualityAgentGroupAgentMessage(ctx context.Context, input *CreateQualityAgentGroupAgentMessageInput) (*QualityAgentRoomMessage, error) {
	if input == nil || input.ConversationID <= 0 || input.WorkspaceID == "" || input.Content == "" || input.IdempotencyKey == "" {
		return nil, common.Errorf(common.Invalid, "a conversation, workspace, content and idempotency key are required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the group message transaction")
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1)::bigint)`, input.IdempotencyKey); err != nil {
		return nil, errors.Wrap(err, "failed to lock the group message idempotency key")
	}
	existing, err := readQualityAgentGroupOutboundRowsTx(ctx, tx, input.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	if existing.found {
		if !existing.roomID.Valid {
			return nil, common.Errorf(common.Conflict, "the existing group message has no room message")
		}
		if !existing.terminal {
			return commitExistingQualityAgentGroupMessageTx(ctx, tx, existing.roomID.Int64)
		}
		// Terminal chunks have no retry budget left; reset them so the retry can
		// deliver without creating a second room message.
		bindingID, channelID, externalChatID, bindErr := activeQualityAgentGroupBindingTx(ctx, tx, input.ConversationID)
		if bindErr != nil {
			return nil, bindErr
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE quality_agent_outbound_message
			SET state = $2, attempts = 0, next_attempt_at = NOW(), last_error = '',
				external_message_id = '', sent_at = NULL, updated_at = NOW(),
				channel_id = $3, conversation_binding_id = $4, external_chat_id = $5
			WHERE idempotency_key = $1 AND state IN ($6, $7)`,
			input.IdempotencyKey,
			int16(storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_PENDING),
			channelID, bindingID, externalChatID,
			int16(storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_FAILED),
			int16(storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_CANCELLED)); err != nil {
			return nil, errors.Wrap(err, "failed to requeue the group message")
		}
		return commitExistingQualityAgentGroupMessageTx(ctx, tx, existing.roomID.Int64)
	}
	bindingID, channelID, externalChatID, err := activeQualityAgentGroupBindingTx(ctx, tx, input.ConversationID)
	if err != nil {
		return nil, err
	}
	room, err := insertQualityAgentRoomMessageTx(ctx, tx, &CreateQualityAgentRoomMessageInput{
		WorkspaceID:    input.WorkspaceID,
		ConversationID: input.ConversationID,
		SenderKind:     storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT,
		SenderName:     "Agent",
		Content:        input.Content,
		Mentions:       &storepb.QualityAgentRoomMentionList{},
		Source:         "AGENT",
	})
	if err != nil {
		return nil, err
	}
	conversationID := input.ConversationID
	roomID := room.ID
	if err := insertQualityAgentOutboundTx(ctx, tx, &CreateQualityAgentOutboundMessageInput{
		ConversationID:        &conversationID,
		RoomMessageID:         &roomID,
		ChannelID:             channelID,
		ConversationBindingID: &bindingID,
		ExternalChatID:        externalChatID,
		ReplyToExternalID:     input.ReplyToExternalID,
		ReplyInThread:         input.ReplyInThread,
		Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT,
		Content:               input.Content,
		IdempotencyKey:        input.IdempotencyKey,
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the group message")
	}
	return room, nil
}

type qualityAgentGroupOutboundRows struct {
	roomID   sql.NullInt64
	found    bool
	terminal bool
}

// readQualityAgentGroupOutboundRowsTx inspects every outbox chunk behind one
// deterministic message key: the rows must agree on the room message, and any
// FAILED or CANCELLED chunk needs a fresh delivery attempt.
func readQualityAgentGroupOutboundRowsTx(ctx context.Context, tx *sql.Tx, idempotencyKey string) (qualityAgentGroupOutboundRows, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT room_message_id, state FROM quality_agent_outbound_message
		WHERE idempotency_key = $1 ORDER BY chunk_index`, idempotencyKey)
	if err != nil {
		return qualityAgentGroupOutboundRows{}, errors.Wrap(err, "failed to read the existing group message")
	}
	defer rows.Close()
	var result qualityAgentGroupOutboundRows
	for rows.Next() {
		var (
			roomID sql.NullInt64
			state  int16
		)
		if err := rows.Scan(&roomID, &state); err != nil {
			return qualityAgentGroupOutboundRows{}, errors.Wrap(err, "failed to read the existing group message")
		}
		if !result.found {
			result.roomID = roomID
			result.found = true
		} else if result.roomID.Valid != roomID.Valid || (roomID.Valid && result.roomID.Int64 != roomID.Int64) {
			return qualityAgentGroupOutboundRows{}, common.Errorf(common.Conflict, "the existing group message rows disagree on the room message")
		}
		parsed := storepb.QualityAgentOutboundState(state)
		if parsed == storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_FAILED ||
			parsed == storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_CANCELLED {
			result.terminal = true
		}
	}
	if err := rows.Err(); err != nil {
		return qualityAgentGroupOutboundRows{}, errors.Wrap(err, "failed to read the existing group message")
	}
	return result, nil
}

// activeQualityAgentGroupBindingTx returns the current active group binding target
// so a requeued or newly queued message uses the current channel and chat.
func activeQualityAgentGroupBindingTx(ctx context.Context, tx *sql.Tx, conversationID int64) (bindingID, channelID int64, externalChatID string, err error) {
	if err := tx.QueryRowContext(ctx, `
		SELECT id, channel_id, external_chat_id
		FROM quality_agent_conversation_binding
		WHERE conversation_id = $1 AND external_chat_type = 2 AND status = 2
		ORDER BY id DESC LIMIT 1`, conversationID).Scan(&bindingID, &channelID, &externalChatID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, 0, "", common.Errorf(common.Conflict, "the group binding is not active")
		}
		return 0, 0, "", errors.Wrap(err, "failed to read the group binding")
	}
	return bindingID, channelID, externalChatID, nil
}

// commitExistingQualityAgentGroupMessageTx reads the existing room message and
// commits a retry that does not need a new row.
func commitExistingQualityAgentGroupMessageTx(ctx context.Context, tx *sql.Tx, roomID int64) (*QualityAgentRoomMessage, error) {
	room, err := scanQualityAgentRoomMessage(tx.QueryRowContext(ctx, `
		SELECT `+qualityAgentRoomMessageColumns+` FROM quality_agent_room_message WHERE id = $1`, roomID))
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the existing group message row")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the existing group message")
	}
	return room, nil
}
