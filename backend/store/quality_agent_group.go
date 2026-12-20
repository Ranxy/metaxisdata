package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

const qualityAgentConversationBindingAliasedColumns = `b.id, b.resource_id, b.conversation_id,
	b.channel_id, b.external_chat_id, b.external_chat_type, b.external_chat_mode,
	b.external_tenant_key, b.status, b.policy, b.wake_policy, b.storage_policy, b.allow_guests,
	b.added_by_external_id, b.approved_by_principal_id, b.approved_at, b.expires_at,
	b.last_event_at, b.revoked_at, b.suspended_by_agent, b.created_at, b.updated_at`

// DefaultQualityAgentGroupBindingTTL is how long a pending group binding waits
// for the agent owner's approval before it expires and is revoked.
const DefaultQualityAgentGroupBindingTTL = 7 * 24 * time.Hour

// QualityAgentGroupBindingMessage is one external group chat bound to a room,
// with the room and channel metadata the API and the agent runtime read.
type QualityAgentGroupBindingMessage struct {
	ID                int64
	ResourceID        string
	AgentID           int64
	ChannelID         int64
	ChannelResourceID string
	ChannelDisplay    string
	ConversationID    int64
	ChatID            string
	ChatTitle         string
	ChatMode          string
	ChatType          string
	TenantKey         string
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

// CreateQualityAgentGroupBindingInput asks for one group chat to be bound to a
// new room of the agent. Existing live bindings for the chat are returned as-is
// so a repeated bot-added event or reconcile pass is idempotent.
type CreateQualityAgentGroupBindingInput struct {
	WorkspaceID       string
	AgentID           int64
	ChannelID         int64
	ExternalChatID    string
	ExternalChatMode  string
	ExternalTenantKey string
	Title             string
	AddedByExternalID string
	// AutoApprove activates the binding immediately; the owner added the bot or
	// is the chat's owner. Otherwise it starts PENDING with a TTL.
	AutoApprove bool
	ApprovedBy  *int32
	PendingTTL  time.Duration
}

// CreateQualityAgentGroupBinding creates the group room and its binding in one
// transaction. The returned bool reports whether a new binding was created.
func (s *Store) CreateQualityAgentGroupBinding(ctx context.Context, input *CreateQualityAgentGroupBindingInput) (*QualityAgentGroupBindingMessage, bool, error) {
	if input == nil || input.WorkspaceID == "" || input.AgentID <= 0 || input.ChannelID <= 0 ||
		strings.TrimSpace(input.ExternalChatID) == "" {
		return nil, false, common.Errorf(common.Invalid, "a workspace, agent, channel and chat are required")
	}
	now := time.Now().UTC()
	ttl := input.PendingTTL
	if ttl <= 0 {
		ttl = DefaultQualityAgentGroupBindingTTL
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to begin the group binding transaction")
	}
	defer func() { _ = tx.Rollback() }()

	var channelBound int64
	if err := tx.QueryRowContext(ctx, `
		SELECT channel_id FROM quality_agent_channel_binding
		WHERE channel_id = $1 AND agent_id = $2 AND status = 1`, input.ChannelID, input.AgentID).Scan(&channelBound); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, common.Errorf(common.Conflict, "the channel is not bound to this agent")
		}
		return nil, false, errors.Wrap(err, "failed to read the channel binding")
	}
	// Serialize bindings for one chat so two concurrent bot-added events or a
	// reconcile pass cannot create two rooms for the same group.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`,
		"quality-agent-group:"+input.ExternalChatID); err != nil {
		return nil, false, errors.Wrap(err, "failed to serialize the group binding")
	}
	existing, err := scanQualityAgentConversationBinding(tx.QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingColumns+`
		FROM quality_agent_conversation_binding
		WHERE channel_id = $1 AND external_chat_id = $2 AND external_chat_type = 2
		  AND status IN (1, 2, 3)
		ORDER BY id DESC LIMIT 1 FOR UPDATE`, input.ChannelID, input.ExternalChatID))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, false, errors.Wrap(err, "failed to read the group binding")
	}
	if existing != nil {
		if err := tx.Commit(); err != nil {
			return nil, false, errors.Wrap(err, "failed to commit the group binding")
		}
		hydrated, err := s.loadQualityAgentGroupBinding(ctx, existing)
		return hydrated, false, err
	}

	conversationResourceID, err := common.RandomString(12)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to generate the group conversation id")
	}
	conversation, err := scanQualityAgentConversation(tx.QueryRowContext(ctx, `
		INSERT INTO quality_agent_conversation (resource_id, workspace_id, agent_id, kind, title, version)
		VALUES ($1, $2, $3, 2, $4, 0)
		RETURNING `+qualityAgentConversationColumns,
		conversationResourceID, input.WorkspaceID, input.AgentID, truncateStoreText(input.Title, 200)))
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to create the group conversation")
	}
	bindingResourceID, err := common.RandomString(12)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to generate the group binding id")
	}
	status := storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING
	var approvedBy sql.NullInt32
	var approvedAt, expiresAt sql.NullTime
	if input.AutoApprove {
		status = storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE
		approvedAt = sql.NullTime{Time: now, Valid: true}
		if input.ApprovedBy != nil && *input.ApprovedBy > 0 {
			approvedBy = sql.NullInt32{Int32: *input.ApprovedBy, Valid: true}
		}
	} else {
		expiresAt = sql.NullTime{Time: now.Add(ttl), Valid: true}
	}
	created, err := scanQualityAgentConversationBinding(tx.QueryRowContext(ctx, `
		INSERT INTO quality_agent_conversation_binding
			(resource_id, conversation_id, channel_id, external_chat_id,
			 external_chat_type, external_chat_mode, external_tenant_key, status,
			 policy, wake_policy, storage_policy, allow_guests,
			 added_by_external_id, approved_by_principal_id, approved_at,
			 expires_at, last_event_at)
		VALUES ($1, $2, $3, $4, 2, $5, $6, $7, 1, 1, 1, FALSE, $8, $9, $10, $11, $12)
		RETURNING `+qualityAgentConversationBindingColumns,
		bindingResourceID, conversation.ID, input.ChannelID, input.ExternalChatID,
		truncateStoreText(input.ExternalChatMode, 32), input.ExternalTenantKey,
		int16(status), truncateStoreText(input.AddedByExternalID, 128),
		approvedBy, approvedAt, expiresAt, now))
	if err != nil {
		if isUniqueViolation(err) {
			return nil, false, common.Errorf(common.Conflict, "the chat is already bound to another conversation")
		}
		return nil, false, errors.Wrap(err, "failed to create the group binding")
	}
	// Seed the cursor to zero so the room's first message is unread; without a
	// row the unread query treats the room as caught up to its current version.
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO quality_agent_room_cursor (agent_id, conversation_id, processed_version, updated_at)
		VALUES ($1, $2, 0, $3)
		ON CONFLICT (agent_id, conversation_id) DO NOTHING`,
		input.AgentID, conversation.ID, now); err != nil {
		return nil, false, errors.Wrap(err, "failed to seed the group room cursor")
	}
	if err := tx.Commit(); err != nil {
		return nil, false, errors.Wrap(err, "failed to commit the group binding")
	}
	hydrated, err := s.loadQualityAgentGroupBinding(ctx, created)
	if err != nil {
		return nil, false, err
	}
	// Keep the conversation's title visible on the returned binding.
	if hydrated != nil {
		hydrated.ChatTitle = conversation.Title
	}
	return hydrated, true, nil
}

// loadQualityAgentGroupBinding joins a binding with its room and channel.
func (s *Store) loadQualityAgentGroupBinding(ctx context.Context, binding *QualityAgentConversationBindingMessage) (*QualityAgentGroupBindingMessage, error) {
	if binding == nil {
		return nil, nil
	}
	conversation, err := s.GetQualityAgentConversationByID(ctx, binding.ConversationID)
	if err != nil {
		return nil, err
	}
	if conversation == nil {
		return nil, nil
	}
	channel, err := s.GetQualityAgentChannelByID(ctx, binding.ChannelID)
	if err != nil {
		return nil, err
	}
	message := &QualityAgentGroupBindingMessage{
		ID:                binding.ID,
		ResourceID:        binding.ResourceID,
		AgentID:           conversation.AgentID,
		ChannelID:         binding.ChannelID,
		ConversationID:    binding.ConversationID,
		ChatID:            binding.ExternalChatID,
		ChatTitle:         conversation.Title,
		ChatMode:          binding.ExternalChatMode,
		ChatType:          qualityAgentChatTypeName(binding.ExternalChatType),
		TenantKey:         binding.ExternalTenantKey,
		Status:            binding.Status,
		Policy:            binding.Policy,
		WakePolicy:        binding.WakePolicy,
		StoragePolicy:     binding.StoragePolicy,
		AllowGuests:       binding.AllowGuests,
		AddedByExternalID: binding.AddedByExternalID,
		ApprovedBy:        binding.ApprovedBy,
		ApprovedAt:        binding.ApprovedAt,
		ExpiresAt:         binding.ExpiresAt,
		LastEventAt:       binding.LastEventAt,
		RevokedAt:         binding.RevokedAt,
		SuspendedByAgent:  binding.SuspendedByAgent,
		CreatedAt:         binding.CreatedAt,
		UpdatedAt:         binding.UpdatedAt,
	}
	if channel != nil {
		message.ChannelResourceID = channel.ResourceID
		message.ChannelDisplay = channel.DisplayName
	}
	return message, nil
}

func qualityAgentChatTypeName(chatType storepb.QualityAgentConversationBindingChatType) string {
	switch chatType {
	case storepb.QualityAgentConversationBindingChatType_QUALITY_AGENT_CONVERSATION_BINDING_CHAT_TYPE_P2P:
		return "p2p"
	case storepb.QualityAgentConversationBindingChatType_QUALITY_AGENT_CONVERSATION_BINDING_CHAT_TYPE_GROUP:
		return "group"
	default:
		return ""
	}
}

// GetQualityAgentGroupBinding reads one group binding of an agent; nil means none.
func (s *Store) GetQualityAgentGroupBinding(ctx context.Context, agentID int64, resourceID string) (*QualityAgentGroupBindingMessage, error) {
	if agentID <= 0 || resourceID == "" {
		return nil, nil
	}
	binding, err := scanQualityAgentConversationBinding(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingAliasedColumns+`
		FROM quality_agent_conversation_binding b
		JOIN quality_agent_conversation c ON c.id = b.conversation_id
		WHERE b.resource_id = $1 AND c.agent_id = $2 AND b.external_chat_type = 2`,
		resourceID, agentID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the group binding")
	}
	return s.loadQualityAgentGroupBinding(ctx, binding)
}

// GetQualityAgentGroupBindingByID reads one group binding row without an agent
// check; nil means none. Callers that serve a caller must verify the agent.
func (s *Store) GetQualityAgentGroupBindingByID(ctx context.Context, id int64) (*QualityAgentGroupBindingMessage, error) {
	if id <= 0 {
		return nil, nil
	}
	binding, err := scanQualityAgentConversationBinding(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingColumns+`
		FROM quality_agent_conversation_binding
		WHERE id = $1 AND external_chat_type = 2`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the group binding")
	}
	return s.loadQualityAgentGroupBinding(ctx, binding)
}

// GetQualityAgentGroupBindingByChat reads the live (pending, active or
// suspended) group binding for a chat on one channel; nil means none.
func (s *Store) GetQualityAgentGroupBindingByChat(ctx context.Context, channelID int64, externalChatID string) (*QualityAgentGroupBindingMessage, error) {
	if channelID <= 0 || externalChatID == "" {
		return nil, nil
	}
	binding, err := scanQualityAgentConversationBinding(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingColumns+`
		FROM quality_agent_conversation_binding
		WHERE channel_id = $1 AND external_chat_id = $2 AND external_chat_type = 2
		  AND status IN (1, 2, 3)
		ORDER BY id DESC LIMIT 1`, channelID, externalChatID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the group binding for the chat")
	}
	return s.loadQualityAgentGroupBinding(ctx, binding)
}

// GetQualityAgentActiveGroupBindingByConversation reads the active group binding
// that routes outbound replies for one room; nil means the group is not active.
func (s *Store) GetQualityAgentActiveGroupBindingByConversation(ctx context.Context, conversationID int64) (*QualityAgentGroupBindingMessage, error) {
	if conversationID <= 0 {
		return nil, nil
	}
	binding, err := scanQualityAgentConversationBinding(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingColumns+`
		FROM quality_agent_conversation_binding
		WHERE conversation_id = $1 AND external_chat_type = 2 AND status = 2
		ORDER BY id DESC LIMIT 1`, conversationID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the active group binding")
	}
	return s.loadQualityAgentGroupBinding(ctx, binding)
}

// GetQualityAgentLiveConversationBindingByConversation reads whichever live
// binding (p2p or group) currently routes one room; it backs the read-only
// conversation view. Nil means the room is not bound to a chat.
func (s *Store) GetQualityAgentLiveConversationBindingByConversation(ctx context.Context, conversationID int64) (*QualityAgentGroupBindingMessage, error) {
	if conversationID <= 0 {
		return nil, nil
	}
	binding, err := scanQualityAgentConversationBinding(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingColumns+`
		FROM quality_agent_conversation_binding
		WHERE conversation_id = $1 AND status IN (1, 2, 3)
		ORDER BY (external_chat_type = 2) DESC, id DESC LIMIT 1`, conversationID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the conversation binding")
	}
	hydrated, err := s.loadQualityAgentGroupBinding(ctx, binding)
	if err != nil {
		return nil, err
	}
	if hydrated != nil && binding.ExternalChatType == storepb.QualityAgentConversationBindingChatType_QUALITY_AGENT_CONVERSATION_BINDING_CHAT_TYPE_P2P {
		// A p2p binding is not addressable as a group binding: keep it in the
		// conversation view without a resource name.
		hydrated.ResourceID = ""
	}
	return hydrated, nil
}

// FindQualityAgentGroupBinding filters a group binding list.
type FindQualityAgentGroupBinding struct {
	AgentID         int64
	ChannelID       *int64
	IncludeInactive bool
}

// ListQualityAgentGroupBindings lists an agent's group bindings, pending first
// then newest activity first.
func (s *Store) ListQualityAgentGroupBindings(ctx context.Context, find *FindQualityAgentGroupBinding) ([]*QualityAgentGroupBindingMessage, error) {
	if find == nil || find.AgentID <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent id is required")
	}
	where := "c.agent_id = $1 AND b.external_chat_type = 2"
	args := []any{find.AgentID}
	if !find.IncludeInactive {
		where += " AND b.status <> 4 AND c.archived_at IS NULL"
	}
	if find.ChannelID != nil {
		args = append(args, *find.ChannelID)
		where += " AND b.channel_id = $" + strconv.Itoa(len(args))
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+qualityAgentConversationBindingAliasedColumns+`
		FROM quality_agent_conversation_binding b
		JOIN quality_agent_conversation c ON c.id = b.conversation_id
		WHERE `+where+`
		ORDER BY (b.status = 1) DESC, b.updated_at DESC, b.id DESC`, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the group bindings")
	}
	defer rows.Close()
	var bindings []*QualityAgentConversationBindingMessage
	for rows.Next() {
		binding, scanErr := scanQualityAgentConversationBinding(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan a group binding")
		}
		bindings = append(bindings, binding)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the group bindings")
	}
	loaded := make([]*QualityAgentGroupBindingMessage, 0, len(bindings))
	for _, binding := range bindings {
		hydrated, loadErr := s.loadQualityAgentGroupBinding(ctx, binding)
		if loadErr != nil {
			return nil, loadErr
		}
		if hydrated != nil {
			loaded = append(loaded, hydrated)
		}
	}
	return loaded, nil
}

// ListQualityAgentGroupBindingsByChannel lists a channel's group bindings for
// the reconcile pass; includeInactive keeps revoked rows out by default.
func (s *Store) ListQualityAgentGroupBindingsByChannel(ctx context.Context, channelID int64, includeInactive bool) ([]*QualityAgentGroupBindingMessage, error) {
	if channelID <= 0 {
		return nil, common.Errorf(common.Invalid, "a channel id is required")
	}
	where := "b.channel_id = $1 AND b.external_chat_type = 2"
	if !includeInactive {
		where += " AND b.status <> 4 AND c.archived_at IS NULL"
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+qualityAgentConversationBindingAliasedColumns+`
		FROM quality_agent_conversation_binding b
		JOIN quality_agent_conversation c ON c.id = b.conversation_id
		WHERE `+where+`
		ORDER BY b.id DESC`, channelID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the channel's group bindings")
	}
	defer rows.Close()
	var bindings []*QualityAgentConversationBindingMessage
	for rows.Next() {
		binding, scanErr := scanQualityAgentConversationBinding(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan a group binding")
		}
		bindings = append(bindings, binding)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the channel's group bindings")
	}
	loaded := make([]*QualityAgentGroupBindingMessage, 0, len(bindings))
	for _, binding := range bindings {
		hydrated, loadErr := s.loadQualityAgentGroupBinding(ctx, binding)
		if loadErr != nil {
			return nil, loadErr
		}
		if hydrated != nil {
			loaded = append(loaded, hydrated)
		}
	}
	return loaded, nil
}

// ApproveQualityAgentGroupBinding activates a pending binding or resumes a
// suspended one. Approving an active binding is an idempotent no-op; a revoked
// binding cannot be approved.
func (s *Store) ApproveQualityAgentGroupBinding(ctx context.Context, agentID int64, resourceID string, approvedBy int32) (*QualityAgentGroupBindingMessage, bool, error) {
	now := time.Now().UTC()
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to begin the approval transaction")
	}
	defer func() { _ = tx.Rollback() }()
	binding, err := lockQualityAgentGroupBindingTx(ctx, tx, agentID, resourceID)
	if err != nil {
		return nil, false, err
	}
	switch binding.Status {
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE:
		if err := tx.Commit(); err != nil {
			return nil, false, errors.Wrap(err, "failed to commit the approval transaction")
		}
		hydrated, loadErr := s.loadQualityAgentGroupBinding(ctx, binding)
		return hydrated, false, loadErr
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED:
		return nil, false, common.Errorf(common.Conflict, "the group binding was revoked and cannot be approved")
	default:
	}
	var approvedByValue sql.NullInt32
	if approvedBy > 0 {
		approvedByValue = sql.NullInt32{Int32: approvedBy, Valid: true}
	}
	updated, err := scanQualityAgentConversationBinding(tx.QueryRowContext(ctx, `
		UPDATE quality_agent_conversation_binding
		SET status = 2, approved_by_principal_id = COALESCE($2, approved_by_principal_id),
			approved_at = COALESCE(approved_at, $3), expires_at = NULL,
			revoked_at = NULL, suspended_by_agent = FALSE, updated_at = $3
		WHERE id = $1
		RETURNING `+qualityAgentConversationBindingColumns, binding.ID, approvedByValue, now))
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to approve the group binding")
	}
	if err := tx.Commit(); err != nil {
		return nil, false, errors.Wrap(err, "failed to commit the approval transaction")
	}
	hydrated, err := s.loadQualityAgentGroupBinding(ctx, updated)
	return hydrated, true, err
}

// UpdateQualityAgentGroupBindingInput carries the policy changes a masked update
// may apply. Nil fields stay unchanged.
type UpdateQualityAgentGroupBindingInput struct {
	Policy        *storepb.QualityAgentConversationBindingPolicy
	WakePolicy    *storepb.QualityAgentConversationWakePolicy
	StoragePolicy *storepb.QualityAgentConversationStoragePolicy
	AllowGuests   *bool
}

// UpdateQualityAgentGroupBinding applies a policy change to a live group binding.
func (s *Store) UpdateQualityAgentGroupBinding(ctx context.Context, agentID int64, resourceID string, input *UpdateQualityAgentGroupBindingInput) (*QualityAgentGroupBindingMessage, error) {
	if input == nil {
		return nil, common.Errorf(common.Invalid, "an update is required")
	}
	now := time.Now().UTC()
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the group binding update")
	}
	defer func() { _ = tx.Rollback() }()
	binding, err := lockQualityAgentGroupBindingTx(ctx, tx, agentID, resourceID)
	if err != nil {
		return nil, err
	}
	if binding.Status == storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED {
		return nil, common.Errorf(common.Conflict, "a revoked group binding cannot be updated")
	}
	var (
		policy, wake, storage = binding.Policy, binding.WakePolicy, binding.StoragePolicy
		allowGuests           = binding.AllowGuests
	)
	if input.Policy != nil {
		policy = *input.Policy
	}
	if input.WakePolicy != nil {
		wake = *input.WakePolicy
	}
	if input.StoragePolicy != nil {
		storage = *input.StoragePolicy
	}
	if input.AllowGuests != nil {
		allowGuests = *input.AllowGuests
	}
	downgradedToReadOnly := binding.Policy == storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_COLLABORATE &&
		policy == storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_READ_ONLY
	updated, err := scanQualityAgentConversationBinding(tx.QueryRowContext(ctx, `
		UPDATE quality_agent_conversation_binding
		SET policy = $2, wake_policy = $3, storage_policy = $4, allow_guests = $5, updated_at = $6
		WHERE id = $1
		RETURNING `+qualityAgentConversationBindingColumns,
		binding.ID, int16(policy), int16(wake), int16(storage), allowGuests, now))
	if err != nil {
		return nil, errors.Wrap(err, "failed to update the group binding")
	}
	if downgradedToReadOnly {
		if err := cancelQualityAgentActionApprovalsForConversationTx(ctx, tx, binding.ConversationID,
			"group policy changed to read-only", now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the group binding update")
	}
	return s.loadQualityAgentGroupBinding(ctx, updated)
}

// SuspendQualityAgentGroupBinding pauses a live group binding and cancels its
// queued outbound messages. Suspending an already suspended binding is a no-op.
func (s *Store) SuspendQualityAgentGroupBinding(ctx context.Context, agentID int64, resourceID string) (*QualityAgentGroupBindingMessage, bool, error) {
	now := time.Now().UTC()
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to begin the suspend transaction")
	}
	defer func() { _ = tx.Rollback() }()
	binding, err := lockQualityAgentGroupBindingTx(ctx, tx, agentID, resourceID)
	if err != nil {
		return nil, false, err
	}
	switch binding.Status {
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED:
		return nil, false, common.Errorf(common.Conflict, "a revoked group binding cannot be suspended")
	case storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED:
		if err := tx.Commit(); err != nil {
			return nil, false, errors.Wrap(err, "failed to commit the suspend transaction")
		}
		hydrated, loadErr := s.loadQualityAgentGroupBinding(ctx, binding)
		return hydrated, false, loadErr
	default:
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation_binding
		SET status = 3, suspended_by_agent = FALSE, updated_at = $2 WHERE id = $1`, binding.ID, now); err != nil {
		return nil, false, errors.Wrap(err, "failed to suspend the group binding")
	}
	if err := cancelQualityAgentConversationOutboundTx(ctx, tx, binding.ConversationID, "group binding suspended", now); err != nil {
		return nil, false, err
	}
	if err := cancelQualityAgentActionApprovalsForConversationTx(ctx, tx, binding.ConversationID,
		"group binding suspended", now); err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, errors.Wrap(err, "failed to commit the suspend transaction")
	}
	binding.Status = storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED
	binding.UpdatedAt = now
	hydrated, err := s.loadQualityAgentGroupBinding(ctx, binding)
	return hydrated, true, err
}

// RevokeQualityAgentGroupBinding ends a group binding: the binding is revoked,
// its room is archived, queued outbound messages are cancelled and thread
// subscriptions are dropped so the room can never wake the agent again.
func (s *Store) RevokeQualityAgentGroupBinding(ctx context.Context, agentID int64, resourceID string) (*QualityAgentGroupBindingMessage, bool, error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to begin the revoke transaction")
	}
	defer func() { _ = tx.Rollback() }()
	binding, err := lockQualityAgentGroupBindingTx(ctx, tx, agentID, resourceID)
	if err != nil {
		return nil, false, err
	}
	changed, err := revokeQualityAgentGroupBindingTx(ctx, tx, binding, "group binding revoked", time.Now().UTC())
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, errors.Wrap(err, "failed to commit the revoke transaction")
	}
	hydrated, err := s.loadQualityAgentGroupBinding(ctx, binding)
	return hydrated, changed, err
}

// RevokeQualityAgentGroupBindingByChat revokes whichever live group binding a
// chat has on one channel. It is the lifecycle path for a removed bot, a
// disbanded chat or an externalized chat; nil means the chat was not bound.
func (s *Store) RevokeQualityAgentGroupBindingByChat(ctx context.Context, channelID int64, externalChatID, reason string) (*QualityAgentGroupBindingMessage, bool, error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to begin the revoke transaction")
	}
	defer func() { _ = tx.Rollback() }()
	binding, err := scanQualityAgentConversationBinding(tx.QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingColumns+`
		FROM quality_agent_conversation_binding
		WHERE channel_id = $1 AND external_chat_id = $2 AND external_chat_type = 2
		  AND status IN (1, 2, 3)
		ORDER BY id DESC LIMIT 1 FOR UPDATE`, channelID, externalChatID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, errors.Wrap(err, "failed to read the group binding")
	}
	if reason == "" {
		reason = "group binding revoked"
	}
	changed, err := revokeQualityAgentGroupBindingTx(ctx, tx, binding, reason, time.Now().UTC())
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, errors.Wrap(err, "failed to commit the revoke transaction")
	}
	hydrated, err := s.loadQualityAgentGroupBinding(ctx, binding)
	return hydrated, changed, err
}

// ExpireQualityAgentPendingGroupBindings revokes pending bindings whose approval
// window elapsed. It returns the bindings it revoked so the caller can notify
// their owners.
func (s *Store) ExpireQualityAgentPendingGroupBindings(ctx context.Context, now time.Time, limit int) ([]*QualityAgentGroupBindingMessage, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+qualityAgentConversationBindingAliasedColumns+`
		FROM quality_agent_conversation_binding b
		JOIN quality_agent_conversation c ON c.id = b.conversation_id
		WHERE b.external_chat_type = 2 AND b.status = 1
		  AND b.expires_at IS NOT NULL AND b.expires_at <= $1
		  AND c.archived_at IS NULL
		ORDER BY b.id LIMIT $2`, now, limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the expired pending group bindings")
	}
	defer rows.Close()
	var bindings []*QualityAgentConversationBindingMessage
	for rows.Next() {
		binding, scanErr := scanQualityAgentConversationBinding(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan an expired group binding")
		}
		bindings = append(bindings, binding)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the expired group bindings")
	}
	var revoked []*QualityAgentGroupBindingMessage
	for _, binding := range bindings {
		tx, beginErr := s.GetDB().BeginTx(ctx, nil)
		if beginErr != nil {
			return nil, errors.Wrap(beginErr, "failed to begin the expiry transaction")
		}
		locked, lockErr := scanQualityAgentConversationBinding(tx.QueryRowContext(ctx, `
			SELECT `+qualityAgentConversationBindingColumns+`
			FROM quality_agent_conversation_binding
			WHERE id = $1 AND status = 1 AND expires_at IS NOT NULL AND expires_at <= $2
			FOR UPDATE`, binding.ID, now))
		if lockErr != nil {
			_ = tx.Rollback()
			if errors.Is(lockErr, sql.ErrNoRows) {
				continue
			}
			return nil, errors.Wrap(lockErr, "failed to lock the expired group binding")
		}
		changed, revokeErr := revokeQualityAgentGroupBindingTx(ctx, tx, locked, "group binding expired", now)
		if revokeErr != nil {
			_ = tx.Rollback()
			return nil, revokeErr
		}
		if err := tx.Commit(); err != nil {
			return nil, errors.Wrap(err, "failed to commit the expiry transaction")
		}
		if !changed {
			continue
		}
		hydrated, loadErr := s.loadQualityAgentGroupBinding(ctx, locked)
		if loadErr != nil {
			return nil, loadErr
		}
		if hydrated != nil {
			revoked = append(revoked, hydrated)
		}
	}
	return revoked, nil
}

// lockQualityAgentGroupBindingTx locks one group binding and verifies it belongs
// to the agent.
func lockQualityAgentGroupBindingTx(ctx context.Context, tx *sql.Tx, agentID int64, resourceID string) (*QualityAgentConversationBindingMessage, error) {
	if agentID <= 0 || resourceID == "" {
		return nil, common.Errorf(common.Invalid, "an agent and group binding id are required")
	}
	binding, err := scanQualityAgentConversationBinding(tx.QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingAliasedColumns+`
		FROM quality_agent_conversation_binding b
		JOIN quality_agent_conversation c ON c.id = b.conversation_id
		WHERE b.resource_id = $1 AND c.agent_id = $2 AND b.external_chat_type = 2
		FOR UPDATE OF b`, resourceID, agentID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the group binding was not found")
		}
		return nil, errors.Wrap(err, "failed to lock the group binding")
	}
	return binding, nil
}

// revokeQualityAgentGroupBindingTx applies the revoke state change inside the
// caller's transaction. The binding's status is updated in place.
func revokeQualityAgentGroupBindingTx(ctx context.Context, tx *sql.Tx, binding *QualityAgentConversationBindingMessage, reason string, now time.Time) (bool, error) {
	if binding.Status == storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation_binding
		SET status = 4, revoked_at = $2, expires_at = NULL, suspended_by_agent = FALSE, updated_at = $2
		WHERE id = $1`, binding.ID, now); err != nil {
		return false, errors.Wrap(err, "failed to revoke the group binding")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation
		SET archived_at = COALESCE(archived_at, $2), updated_at = $2
		WHERE id = $1`, binding.ConversationID, now); err != nil {
		return false, errors.Wrap(err, "failed to archive the group conversation")
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM quality_agent_thread_participant WHERE conversation_id = $1`,
		binding.ConversationID); err != nil {
		return false, errors.Wrap(err, "failed to drop the group thread subscriptions")
	}
	if err := cancelQualityAgentConversationOutboundTx(ctx, tx, binding.ConversationID, reason, now); err != nil {
		return false, err
	}
	if err := cancelQualityAgentActionApprovalsForConversationTx(ctx, tx, binding.ConversationID, reason, now); err != nil {
		return false, err
	}
	binding.Status = storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED
	binding.RevokedAt = &now
	binding.ExpiresAt = nil
	binding.UpdatedAt = now
	return true, nil
}

// cancelQualityAgentConversationOutboundTx cancels a room's pending and claimed
// outbound messages inside the caller's transaction.
func cancelQualityAgentConversationOutboundTx(ctx context.Context, tx *sql.Tx, conversationID int64, reason string, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_outbound_message
		SET state = 5, last_error = $3, updated_at = $2
		WHERE conversation_id = $1 AND state IN (1, 2)`,
		conversationID, now, truncateStoreText(reason, 256)); err != nil {
		return errors.Wrap(err, "failed to cancel the conversation's outbound messages")
	}
	return nil
}

// TouchQualityAgentGroupBindingEvent records the last inbound event a binding
// saw. It does not bump updated_at, so reconcile ordering is unaffected.
func (s *Store) TouchQualityAgentGroupBindingEvent(ctx context.Context, conversationID int64, at time.Time) error {
	if conversationID <= 0 {
		return nil
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_conversation_binding
		SET last_event_at = GREATEST(COALESCE(last_event_at, $2), $2)
		WHERE conversation_id = $1 AND external_chat_type = 2 AND status IN (1, 2, 3)`,
		conversationID, at.UTC()); err != nil {
		return errors.Wrap(err, "failed to touch the group binding event time")
	}
	return nil
}

// UpdateQualityAgentGroupChatMetadata refreshes the room title and chat mode a
// reconcile pass or chat-updated event observed. It reports whether the title
// changed so the caller can decide whether to write a system note.
func (s *Store) UpdateQualityAgentGroupChatMetadata(ctx context.Context, conversationID int64, title, chatMode string) (bool, error) {
	if conversationID <= 0 {
		return false, nil
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return false, errors.Wrap(err, "failed to begin the group metadata update")
	}
	defer func() { _ = tx.Rollback() }()
	var current string
	if err := tx.QueryRowContext(ctx, `
		SELECT title FROM quality_agent_conversation WHERE id = $1 FOR UPDATE`, conversationID).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, errors.Wrap(err, "failed to read the group conversation title")
	}
	if title == "" {
		title = current
	}
	changed := title != current
	if changed || chatMode != "" {
		if _, err := tx.ExecContext(ctx, `
			UPDATE quality_agent_conversation SET title = $2, updated_at = NOW()
			WHERE id = $1`, conversationID, truncateStoreText(title, 200)); err != nil {
			return false, errors.Wrap(err, "failed to update the group conversation title")
		}
		if chatMode != "" {
			if _, err := tx.ExecContext(ctx, `
				UPDATE quality_agent_conversation_binding
				SET external_chat_mode = $2, updated_at = NOW()
				WHERE conversation_id = $1 AND external_chat_type = 2 AND status IN (1, 2, 3)`,
				conversationID, truncateStoreText(chatMode, 32)); err != nil {
				return false, errors.Wrap(err, "failed to update the group binding chat mode")
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return false, errors.Wrap(err, "failed to commit the group metadata update")
	}
	return changed, nil
}
