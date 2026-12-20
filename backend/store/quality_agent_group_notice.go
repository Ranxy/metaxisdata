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
// request notices and explicit report shares.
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
	var existingRoomID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `
		SELECT room_message_id FROM quality_agent_outbound_message
		WHERE idempotency_key = $1 AND chunk_index = 0`, input.IdempotencyKey).Scan(&existingRoomID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.Wrap(err, "failed to read the existing group message")
	} else if err == nil && existingRoomID.Valid {
		room, roomErr := scanQualityAgentRoomMessage(tx.QueryRowContext(ctx, `
			SELECT `+qualityAgentRoomMessageColumns+` FROM quality_agent_room_message WHERE id = $1`, existingRoomID.Int64))
		if roomErr != nil {
			return nil, errors.Wrap(roomErr, "failed to read the existing group message row")
		}
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "failed to commit the existing group message")
		}
		return room, nil
	}
	var (
		bindingID      int64
		channelID      int64
		externalChatID string
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT id, channel_id, external_chat_id
		FROM quality_agent_conversation_binding
		WHERE conversation_id = $1 AND external_chat_type = 2 AND status = 2
		ORDER BY id DESC LIMIT 1`, input.ConversationID).Scan(&bindingID, &channelID, &externalChatID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.Conflict, "the group binding is not active")
		}
		return nil, errors.Wrap(err, "failed to read the group binding")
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
