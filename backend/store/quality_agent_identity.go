package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// QualityAgentLinkCodeTTL is how long a direct-message link code stays valid.
const QualityAgentLinkCodeTTL = 10 * time.Minute

// QualityAgentLinkCodeAlphabet omits characters that are easy to confuse when a
// person retypes the code from the product page.
const QualityAgentLinkCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// QualityAgentLinkCodeLength is the number of characters in a link code.
const QualityAgentLinkCodeLength = 8

// Errors that the channel bridge distinguishes without parsing messages.
var (
	ErrQualityAgentLinkCodeInvalid  = errors.New("the link code is not valid")
	ErrQualityAgentLinkCodeExpired  = errors.New("the link code has expired")
	ErrQualityAgentIdentityConflict = errors.New("this Feishu account is already linked to another user")
)

// QualityAgentExternalIdentityMessage is one linked Feishu identity.
type QualityAgentExternalIdentityMessage struct {
	ID           int64
	ResourceID   string
	ChannelID    int64
	TenantKey    string
	OpenID       string
	UnionID      string
	PrincipalID  int32
	IdentityKind int16
	Status       storepb.QualityAgentExternalIdentityStatus
	DisplayName  string
	LinkedBy     *int32
	LinkedAt     time.Time
	RevokedAt    *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

const qualityAgentExternalIdentityColumns = `id, resource_id, channel_id, tenant_key,
	open_id, union_id, principal_id, identity_kind, status, display_name, linked_by,
	linked_at, revoked_at, created_at, updated_at`

func scanQualityAgentExternalIdentity(scanner rowScanner) (*QualityAgentExternalIdentityMessage, error) {
	var (
		message   QualityAgentExternalIdentityMessage
		status    int16
		linkedBy  sql.NullInt32
		revokedAt sql.NullTime
	)
	if err := scanner.Scan(&message.ID, &message.ResourceID, &message.ChannelID,
		&message.TenantKey, &message.OpenID, &message.UnionID, &message.PrincipalID,
		&message.IdentityKind, &status, &message.DisplayName, &linkedBy,
		&message.LinkedAt, &revokedAt, &message.CreatedAt, &message.UpdatedAt); err != nil {
		return nil, err
	}
	message.Status = storepb.QualityAgentExternalIdentityStatus(status)
	if linkedBy.Valid {
		value := linkedBy.Int32
		message.LinkedBy = &value
	}
	if revokedAt.Valid {
		value := revokedAt.Time
		message.RevokedAt = &value
	}
	return &message, nil
}

// QualityAgentLinkCodeMessage is one created link code.
type QualityAgentLinkCodeMessage struct {
	ResourceID  string
	WorkspaceID string
	ChannelID   int64
	PrincipalID int32
	Code        string
	ExpiresAt   time.Time
	UsedAt      *time.Time
}

// CreateQualityAgentLinkCode makes a one-time code for one member and channel.
// Earlier unused codes for the same pair are expired so only the newest works.
func (s *Store) CreateQualityAgentLinkCode(ctx context.Context, workspaceID string, channelID int64, principalID int32) (*QualityAgentLinkCodeMessage, error) {
	if workspaceID == "" || channelID <= 0 || principalID <= 0 {
		return nil, common.Errorf(common.Invalid, "a workspace, channel and principal are required")
	}
	code, err := newQualityAgentLinkCode()
	if err != nil {
		return nil, err
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the link code id")
	}
	now := time.Now().UTC()
	expiresAt := now.Add(QualityAgentLinkCodeTTL)
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the link code transaction")
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_link_code
		SET expires_at = NOW()
		WHERE channel_id = $1 AND principal_id = $2 AND used_at IS NULL AND expires_at > NOW()`,
		channelID, principalID); err != nil {
		return nil, errors.Wrap(err, "failed to retire the previous link code")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO quality_agent_link_code
			(resource_id, workspace_id, channel_id, principal_id, code, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		resourceID, workspaceID, channelID, principalID, code, expiresAt); err != nil {
		return nil, errors.Wrap(err, "failed to create the link code")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the link code")
	}
	return &QualityAgentLinkCodeMessage{
		ResourceID:  resourceID,
		WorkspaceID: workspaceID,
		ChannelID:   channelID,
		PrincipalID: principalID,
		Code:        code,
		ExpiresAt:   expiresAt,
	}, nil
}

// newQualityAgentLinkCode returns a short random code from the unambiguous
// alphabet.
func newQualityAgentLinkCode() (string, error) {
	raw := make([]byte, QualityAgentLinkCodeLength)
	if _, err := rand.Read(raw); err != nil {
		return "", errors.Wrap(err, "failed to generate the link code")
	}
	for index := range raw {
		raw[index] = QualityAgentLinkCodeAlphabet[int(raw[index])%len(QualityAgentLinkCodeAlphabet)]
	}
	return string(raw), nil
}

// ConsumeQualityAgentLinkCode validates a code and links the Feishu identity to
// the principal that requested it. The code row is the concurrency guard: a
// second consumer waits on its lock and then fails because it is used.
func (s *Store) ConsumeQualityAgentLinkCode(ctx context.Context, channelID int64, code, openID, unionID, tenantKey, displayName string) (*QualityAgentExternalIdentityMessage, error) {
	if channelID <= 0 || code == "" || openID == "" {
		return nil, ErrQualityAgentLinkCodeInvalid
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the link code consumption transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var (
		codeID      int64
		principalID int32
		expiresAt   time.Time
		usedAt      sql.NullTime
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT id, principal_id, expires_at, used_at
		FROM quality_agent_link_code
		WHERE channel_id = $1 AND code = $2 FOR UPDATE`,
		channelID, code).Scan(&codeID, &principalID, &expiresAt, &usedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrQualityAgentLinkCodeInvalid
		}
		return nil, errors.Wrap(err, "failed to read the link code")
	}
	now := time.Now().UTC()
	if usedAt.Valid {
		return nil, ErrQualityAgentLinkCodeInvalid
	}
	if !expiresAt.After(now) {
		return nil, ErrQualityAgentLinkCodeExpired
	}
	// A deleted or non-human principal must not be linked by a stale code.
	var (
		principalType string
		deleted       bool
		principalName string
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT type, deleted, name FROM principal WHERE id = $1`, principalID).Scan(&principalType, &deleted, &principalName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrQualityAgentLinkCodeInvalid
		}
		return nil, errors.Wrap(err, "failed to read the link code principal")
	}
	if deleted || principalType != "END_USER" {
		return nil, ErrQualityAgentLinkCodeInvalid
	}
	if strings.TrimSpace(displayName) == "" {
		displayName = principalName
	}
	var existingID int64
	var existingPrincipal int32
	if err := tx.QueryRowContext(ctx, `
		SELECT id, principal_id FROM quality_agent_external_identity
		WHERE channel_id = $1 AND open_id = $2 FOR UPDATE`,
		channelID, openID).Scan(&existingID, &existingPrincipal); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.Wrap(err, "failed to read the existing external identity")
	} else if err == nil && existingPrincipal != principalID {
		return nil, ErrQualityAgentIdentityConflict
	}
	// One active identity per member and channel: a member who replaces their
	// Feishu account moves the link instead of accumulating open IDs.
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_external_identity
		SET status = 2, revoked_at = $3, updated_at = $3
		WHERE channel_id = $1 AND principal_id = $2 AND status = 1 AND open_id <> $4`,
		channelID, principalID, now, openID); err != nil {
		return nil, errors.Wrap(err, "failed to revoke the previous external identity")
	}
	var identity *QualityAgentExternalIdentityMessage
	if existingID > 0 {
		identity, err = scanQualityAgentExternalIdentity(tx.QueryRowContext(ctx, `
			UPDATE quality_agent_external_identity
			SET union_id = $2, tenant_key = $3, display_name = $4, status = 1,
			    revoked_at = NULL, linked_by = $5, linked_at = $6, updated_at = $6
			WHERE id = $1
			RETURNING `+qualityAgentExternalIdentityColumns,
			existingID, unionID, tenantKey, displayName, principalID, now))
	} else {
		resourceID, idErr := common.RandomString(12)
		if idErr != nil {
			return nil, errors.Wrap(idErr, "failed to generate the external identity id")
		}
		identity, err = scanQualityAgentExternalIdentity(tx.QueryRowContext(ctx, `
			INSERT INTO quality_agent_external_identity
				(resource_id, channel_id, tenant_key, open_id, union_id, principal_id,
				 identity_kind, status, display_name, linked_by, linked_at)
			VALUES ($1, $2, $3, $4, $5, $6, 1, 1, $7, $8, $9)
			RETURNING `+qualityAgentExternalIdentityColumns,
			resourceID, channelID, tenantKey, openID, unionID, principalID,
			displayName, principalID, now))
	}
	if err != nil {
		return nil, errors.Wrap(err, "failed to link the external identity")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_link_code
		SET used_at = $2, used_open_id = $3, used_union_id = $4
		WHERE id = $1`, codeID, now, openID, unionID); err != nil {
		return nil, errors.Wrap(err, "failed to consume the link code")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the link code consumption")
	}
	return identity, nil
}

// GetQualityAgentExternalIdentity resolves one channel identity. A revoked row
// is returned as nil: callers must treat a revoked link as unlinked.
func (s *Store) GetQualityAgentExternalIdentity(ctx context.Context, channelID int64, openID string) (*QualityAgentExternalIdentityMessage, error) {
	if channelID <= 0 || openID == "" {
		return nil, nil
	}
	message, err := scanQualityAgentExternalIdentity(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentExternalIdentityColumns+`
		FROM quality_agent_external_identity
		WHERE channel_id = $1 AND open_id = $2 AND status = 1`, channelID, openID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the external identity")
	}
	return message, nil
}

// ListQualityAgentExternalIdentitiesByPrincipal returns a member's active
// channel links, keyed by channel id.
func (s *Store) ListQualityAgentExternalIdentitiesByPrincipal(ctx context.Context, principalID int32) (map[int64]*QualityAgentExternalIdentityMessage, error) {
	result := map[int64]*QualityAgentExternalIdentityMessage{}
	if principalID <= 0 {
		return result, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+qualityAgentExternalIdentityColumns+`
		FROM quality_agent_external_identity
		WHERE principal_id = $1 AND status = 1`, principalID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the external identities")
	}
	defer rows.Close()
	for rows.Next() {
		message, scanErr := scanQualityAgentExternalIdentity(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan an external identity")
		}
		result[message.ChannelID] = message
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the external identities")
	}
	return result, nil
}

// UnlinkQualityAgentIdentity revokes the caller's link on one channel. If the
// caller is the owner of the agent bound to the channel, the owner DM's p2p
// binding and pending outbound messages are revoked in the same transaction.
func (s *Store) UnlinkQualityAgentIdentity(ctx context.Context, channelID int64, principalID int32) (bool, error) {
	if channelID <= 0 || principalID <= 0 {
		return false, common.Errorf(common.Invalid, "a channel and a principal are required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return false, errors.Wrap(err, "failed to begin the identity unlink transaction")
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	result, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_external_identity
		SET status = 2, revoked_at = $3, updated_at = $3
		WHERE channel_id = $1 AND principal_id = $2 AND status = 1`, channelID, principalID, now)
	if err != nil {
		return false, errors.Wrap(err, "failed to revoke the external identity")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the revoked identity")
	}
	var isOwner bool
	if err := tx.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM quality_agent a
			JOIN quality_agent_channel_binding b ON b.agent_id = a.id AND b.status = 1
			WHERE b.channel_id = $1 AND a.owner_principal_id = $2
		)`, channelID, principalID).Scan(&isOwner); err != nil {
		return false, errors.Wrap(err, "failed to check whether the caller owns the bound agent")
	}
	if isOwner {
		if err := revokeQualityAgentOwnerP2PForChannelTx(ctx, tx, channelID, now); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, errors.Wrap(err, "failed to commit the identity unlink")
	}
	return affected > 0, nil
}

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
