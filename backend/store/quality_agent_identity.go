package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// QualityAgentConversationBindingMessage is one external chat bound to a room.
type QualityAgentConversationBindingMessage struct {
	ID                int64
	ResourceID        string
	ConversationID    int64
	ChannelID         int64
	ExternalChatID    string
	ExternalChatType  storepb.QualityAgentConversationBindingChatType
	ExternalChatMode  string
	ExternalTenantKey string
	Status            storepb.QualityAgentConversationBindingStatus
	Policy            storepb.QualityAgentConversationBindingPolicy
	WakePolicy        storepb.QualityAgentConversationWakePolicy
	StoragePolicy     storepb.QualityAgentConversationStoragePolicy
	AllowGuests       bool
	AddedByExternalID string
	ApprovedBy        *int32
	ApprovedAt        *time.Time
	ExpiresAt         *time.Time
	LastEventAt       *time.Time
	RevokedAt         *time.Time
	SuspendedByAgent  bool
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

const qualityAgentConversationBindingColumns = `id, resource_id, conversation_id,
	channel_id, external_chat_id, external_chat_type, external_chat_mode,
	external_tenant_key, status, policy, wake_policy, storage_policy, allow_guests,
	added_by_external_id, approved_by_principal_id, approved_at, expires_at,
	last_event_at, revoked_at, suspended_by_agent, created_at, updated_at`

func scanQualityAgentConversationBinding(scanner rowScanner) (*QualityAgentConversationBindingMessage, error) {
	var (
		message     QualityAgentConversationBindingMessage
		chatType    int16
		status      int16
		policy      int16
		wakePolicy  int16
		storage     int16
		approvedBy  sql.NullInt32
		approvedAt  sql.NullTime
		expiresAt   sql.NullTime
		lastEventAt sql.NullTime
		revokedAt   sql.NullTime
	)
	if err := scanner.Scan(&message.ID, &message.ResourceID, &message.ConversationID,
		&message.ChannelID, &message.ExternalChatID, &chatType,
		&message.ExternalChatMode, &message.ExternalTenantKey, &status, &policy,
		&wakePolicy, &storage, &message.AllowGuests, &message.AddedByExternalID,
		&approvedBy, &approvedAt, &expiresAt, &lastEventAt, &revokedAt,
		&message.SuspendedByAgent, &message.CreatedAt, &message.UpdatedAt); err != nil {
		return nil, err
	}
	message.ExternalChatType = storepb.QualityAgentConversationBindingChatType(chatType)
	message.Status = storepb.QualityAgentConversationBindingStatus(status)
	message.Policy = storepb.QualityAgentConversationBindingPolicy(policy)
	message.WakePolicy = storepb.QualityAgentConversationWakePolicy(wakePolicy)
	message.StoragePolicy = storepb.QualityAgentConversationStoragePolicy(storage)
	if approvedBy.Valid {
		value := approvedBy.Int32
		message.ApprovedBy = &value
	}
	if approvedAt.Valid {
		value := approvedAt.Time
		message.ApprovedAt = &value
	}
	if expiresAt.Valid {
		value := expiresAt.Time
		message.ExpiresAt = &value
	}
	if lastEventAt.Valid {
		value := lastEventAt.Time
		message.LastEventAt = &value
	}
	if revokedAt.Valid {
		value := revokedAt.Time
		message.RevokedAt = &value
	}
	return &message, nil
}

// EnsureQualityAgentP2PBindingInput creates or refreshes the owner DM's p2p
// binding for one channel. The binding is what makes outbound mirroring and
// inbound owner messages possible.
type EnsureQualityAgentP2PBindingInput struct {
	ConversationID int64
	ChannelID      int64
	ExternalChatID string
	TenantKey      string
}

// EnsureQualityAgentP2PBinding activates the owner DM's p2p chat on one channel.
// A different p2p chat for the same conversation replaces the previous binding;
// a chat already bound to another conversation is a conflict.
func (s *Store) EnsureQualityAgentP2PBinding(ctx context.Context, input *EnsureQualityAgentP2PBindingInput) (*QualityAgentConversationBindingMessage, error) {
	if input == nil || input.ConversationID <= 0 || input.ChannelID <= 0 || input.ExternalChatID == "" {
		return nil, common.Errorf(common.Invalid, "a conversation, channel and chat are required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the p2p binding transaction")
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	var existing *QualityAgentConversationBindingMessage
	existing, err = scanQualityAgentConversationBinding(tx.QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingColumns+`
		FROM quality_agent_conversation_binding
		WHERE conversation_id = $1 AND status IN (1, 2, 3)
		ORDER BY id DESC LIMIT 1 FOR UPDATE`, input.ConversationID))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.Wrap(err, "failed to read the conversation binding")
	}
	if existing != nil {
		if existing.ExternalChatType == storepb.QualityAgentConversationBindingChatType_QUALITY_AGENT_CONVERSATION_BINDING_CHAT_TYPE_P2P &&
			existing.ChannelID == input.ChannelID && existing.ExternalChatID == input.ExternalChatID {
			updated, updateErr := scanQualityAgentConversationBinding(tx.QueryRowContext(ctx, `
				UPDATE quality_agent_conversation_binding
				SET status = 2, last_event_at = $2, revoked_at = NULL, updated_at = $2
				WHERE id = $1
				RETURNING `+qualityAgentConversationBindingColumns, existing.ID, now))
			if updateErr != nil {
				return nil, errors.Wrap(updateErr, "failed to refresh the p2p binding")
			}
			if err := tx.Commit(); err != nil {
				return nil, errors.Wrap(err, "failed to commit the p2p binding")
			}
			return updated, nil
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE quality_agent_conversation_binding
			SET status = 4, revoked_at = $2, updated_at = $2
			WHERE id = $1`, existing.ID, now); err != nil {
			return nil, errors.Wrap(err, "failed to revoke the previous p2p binding")
		}
	}
	var otherConversation int64
	if err := tx.QueryRowContext(ctx, `
		SELECT conversation_id FROM quality_agent_conversation_binding
		WHERE channel_id = $1 AND external_chat_id = $2 AND status IN (1, 2, 3)
		FOR UPDATE`, input.ChannelID, input.ExternalChatID).Scan(&otherConversation); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.Wrap(err, "failed to read the chat binding")
	} else if err == nil && otherConversation != input.ConversationID {
		return nil, common.Errorf(common.Conflict, "this chat is already bound to another conversation")
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the conversation binding id")
	}
	created, err := scanQualityAgentConversationBinding(tx.QueryRowContext(ctx, `
		INSERT INTO quality_agent_conversation_binding
			(resource_id, conversation_id, channel_id, external_chat_id,
			 external_chat_type, external_tenant_key, status, policy, wake_policy,
			 storage_policy, allow_guests, approved_at, last_event_at)
		VALUES ($1, $2, $3, $4, 1, $5, 2, 1, 1, 1, FALSE, $6, $6)
		RETURNING `+qualityAgentConversationBindingColumns,
		resourceID, input.ConversationID, input.ChannelID, input.ExternalChatID,
		input.TenantKey, now))
	if err != nil {
		if isUniqueViolation(err) {
			return nil, common.Errorf(common.Conflict, "the conversation or chat already has an active binding")
		}
		return nil, errors.Wrap(err, "failed to create the p2p binding")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the p2p binding")
	}
	return created, nil
}

// GetQualityAgentActiveP2PBinding reads the active p2p binding of a
// conversation; nil means none.
func (s *Store) GetQualityAgentActiveP2PBinding(ctx context.Context, conversationID int64) (*QualityAgentConversationBindingMessage, error) {
	if conversationID <= 0 {
		return nil, nil
	}
	message, err := scanQualityAgentConversationBinding(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingColumns+`
		FROM quality_agent_conversation_binding
		WHERE conversation_id = $1 AND external_chat_type = 1 AND status = 2
		ORDER BY id DESC LIMIT 1`, conversationID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the active p2p binding")
	}
	return message, nil
}

// GetQualityAgentConversationBindingByID reads one binding row; nil means none.
func (s *Store) GetQualityAgentConversationBindingByID(ctx context.Context, id int64) (*QualityAgentConversationBindingMessage, error) {
	if id <= 0 {
		return nil, nil
	}
	message, err := scanQualityAgentConversationBinding(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingColumns+`
		FROM quality_agent_conversation_binding WHERE id = $1`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the conversation binding")
	}
	return message, nil
}

// GetQualityAgentActiveP2PBindingForChannel reads the active p2p binding that
// routes owner DM traffic for one channel; nil means the channel has none.
func (s *Store) GetQualityAgentActiveP2PBindingForChannel(ctx context.Context, channelID int64) (*QualityAgentConversationBindingMessage, error) {
	if channelID <= 0 {
		return nil, nil
	}
	message, err := scanQualityAgentConversationBinding(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingColumns+`
		FROM quality_agent_conversation_binding
		WHERE channel_id = $1 AND external_chat_type = 1 AND status = 2
		ORDER BY id DESC LIMIT 1`, channelID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the channel's active p2p binding")
	}
	return message, nil
}

// revokeQualityAgentOwnerP2PForChannelTx revokes every live p2p binding on one
// channel and cancels its pending outbound messages. The caller owns the tx.
func revokeQualityAgentOwnerP2PForChannelTx(ctx context.Context, tx *sql.Tx, channelID int64, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation_binding
		SET status = 4, revoked_at = $2, updated_at = $2
		WHERE channel_id = $1 AND external_chat_type = 1 AND status IN (1, 2, 3)`,
		channelID, now); err != nil {
		return errors.Wrap(err, "failed to revoke the p2p binding")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_outbound_message
		SET state = 5, last_error = 'owner direct-message binding revoked', updated_at = NOW()
		WHERE channel_id = $1 AND conversation_id IS NOT NULL AND state IN (1, 2)
		  AND conversation_id IN (
			SELECT conversation_id FROM quality_agent_conversation_binding
			WHERE channel_id = $1 AND external_chat_type = 1
		  )`, channelID); err != nil {
		return errors.Wrap(err, "failed to cancel the p2p outbound messages")
	}
	return nil
}
