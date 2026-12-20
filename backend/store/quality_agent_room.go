package store

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// QualityAgentConversationMessage is one room: the agent's Owner DM or a bound
// external group chat. Version is the monotonic room version; it is bumped in
// the same transaction as a room message.
type QualityAgentConversationMessage struct {
	ID          int64
	ResourceID  string
	WorkspaceID string
	AgentID     int64
	Kind        storepb.QualityAgentConversationKind
	Title       string
	Version     int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ArchivedAt  *time.Time
}

const qualityAgentConversationColumns = `id, resource_id, workspace_id, agent_id, kind,
	title, version, created_at, updated_at, archived_at`

func scanQualityAgentConversation(scanner rowScanner) (*QualityAgentConversationMessage, error) {
	var (
		message    QualityAgentConversationMessage
		kind       int16
		archivedAt sql.NullTime
	)
	if err := scanner.Scan(&message.ID, &message.ResourceID, &message.WorkspaceID,
		&message.AgentID, &kind, &message.Title, &message.Version,
		&message.CreatedAt, &message.UpdatedAt, &archivedAt); err != nil {
		return nil, err
	}
	message.Kind = storepb.QualityAgentConversationKind(kind)
	if archivedAt.Valid {
		value := archivedAt.Time
		message.ArchivedAt = &value
	}
	return &message, nil
}

// CreateQualityAgentConversationInput is one room creation. OWNER_DM is unique
// per agent while active; a GROUP room is created per bound chat later.
type CreateQualityAgentConversationInput struct {
	WorkspaceID string
	AgentID     int64
	Kind        storepb.QualityAgentConversationKind
	Title       string
}

// CreateQualityAgentConversation inserts one room and returns it.
func (s *Store) CreateQualityAgentConversation(ctx context.Context, input *CreateQualityAgentConversationInput) (*QualityAgentConversationMessage, error) {
	if input == nil || input.WorkspaceID == "" || input.AgentID <= 0 ||
		input.Kind == storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_UNSPECIFIED {
		return nil, common.Errorf(common.Invalid, "a workspace, agent and conversation kind are required")
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the conversation id")
	}
	message, err := scanQualityAgentConversation(s.GetDB().QueryRowContext(ctx, `
		INSERT INTO quality_agent_conversation (resource_id, workspace_id, agent_id, kind, title)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING `+qualityAgentConversationColumns,
		resourceID, input.WorkspaceID, input.AgentID, int16(input.Kind), input.Title))
	if err != nil {
		if isUniqueViolation(err) {
			return nil, common.Errorf(common.Conflict, "an active conversation of this kind already exists")
		}
		return nil, errors.Wrap(err, "failed to create the quality agent conversation")
	}
	return message, nil
}

// GetQualityAgentConversationByID reads one room by row id; nil means none.
func (s *Store) GetQualityAgentConversationByID(ctx context.Context, id int64) (*QualityAgentConversationMessage, error) {
	if id <= 0 {
		return nil, common.Errorf(common.Invalid, "a conversation id is required")
	}
	message, err := scanQualityAgentConversation(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentConversationColumns+` FROM quality_agent_conversation WHERE id = $1`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the quality agent conversation")
	}
	return message, nil
}

// GetQualityAgentConversationByResourceID reads one room by its API resource id;
// nil means none. Callers that serve a caller must check the agent and workspace.
func (s *Store) GetQualityAgentConversationByResourceID(ctx context.Context, resourceID string) (*QualityAgentConversationMessage, error) {
	if resourceID == "" {
		return nil, nil
	}
	message, err := scanQualityAgentConversation(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentConversationColumns+` FROM quality_agent_conversation WHERE resource_id = $1`, resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the quality agent conversation")
	}
	return message, nil
}

// GetQualityAgentOwnerConversation reads the agent's active OWNER_DM room; nil
// means none has been created yet.
func (s *Store) GetQualityAgentOwnerConversation(ctx context.Context, agentID int64) (*QualityAgentConversationMessage, error) {
	if agentID <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent id is required")
	}
	message, err := scanQualityAgentConversation(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentConversationColumns+` FROM quality_agent_conversation
		 WHERE agent_id = $1 AND kind = 1 AND archived_at IS NULL
		 ORDER BY id DESC LIMIT 1`, agentID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the owner conversation")
	}
	return message, nil
}

// EnsureOwnerConversation returns the agent's one active OWNER_DM room, creating
// it on first use. The partial unique index makes concurrent creates converge.
func (s *Store) EnsureOwnerConversation(ctx context.Context, workspaceID string, agentID int64) (*QualityAgentConversationMessage, error) {
	if workspaceID == "" || agentID <= 0 {
		return nil, common.Errorf(common.Invalid, "a workspace id and agent id are required")
	}
	if existing, err := s.GetQualityAgentOwnerConversation(ctx, agentID); err != nil {
		return nil, err
	} else if existing != nil {
		return existing, nil
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the owner conversation id")
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		INSERT INTO quality_agent_conversation (resource_id, workspace_id, agent_id, kind, title)
		VALUES ($1, $2, $3, 1, '')
		ON CONFLICT (agent_id) WHERE archived_at IS NULL AND kind = 1 DO NOTHING`,
		resourceID, workspaceID, agentID); err != nil {
		return nil, errors.Wrap(err, "failed to create the owner conversation")
	}
	return s.GetQualityAgentOwnerConversation(ctx, agentID)
}

// QualityAgentRoomMessage is one append-only room-history row.
type QualityAgentRoomMessage struct {
	ID                  int64
	ResourceID          string
	ConversationID      int64
	WorkspaceID         string
	RoomVersion         int64
	SenderKind          storepb.QualityAgentRoomSenderKind
	SenderPrincipalID   *int32
	SenderExternalID    string
	SenderName          string
	Content             string
	Mentions            *storepb.QualityAgentRoomMentionList
	MentionedBot        bool
	Source              string
	ExternalMessageID   string
	ExternalThreadID    string
	ExternalRootID      string
	ExternalReplyTo     string
	ThreadRootMessageID *int64
	CreatedAt           time.Time
}

const qualityAgentRoomMessageColumns = `id, resource_id, conversation_id, workspace_id,
	room_version, sender_kind, sender_principal_id, sender_external_id, sender_name,
	content, mentions, mentioned_bot, source, external_message_id, external_thread_id,
	external_root_id, external_reply_to, thread_root_message_id, created_at`

func scanQualityAgentRoomMessage(scanner rowScanner) (*QualityAgentRoomMessage, error) {
	var (
		message       QualityAgentRoomMessage
		senderKind    int16
		principalID   sql.NullInt32
		mentionsBytes []byte
		threadRoot    sql.NullInt64
	)
	if err := scanner.Scan(&message.ID, &message.ResourceID, &message.ConversationID,
		&message.WorkspaceID, &message.RoomVersion, &senderKind, &principalID,
		&message.SenderExternalID, &message.SenderName, &message.Content,
		&mentionsBytes, &message.MentionedBot, &message.Source,
		&message.ExternalMessageID, &message.ExternalThreadID,
		&message.ExternalRootID, &message.ExternalReplyTo, &threadRoot,
		&message.CreatedAt); err != nil {
		return nil, err
	}
	message.SenderKind = storepb.QualityAgentRoomSenderKind(senderKind)
	if principalID.Valid {
		value := principalID.Int32
		message.SenderPrincipalID = &value
	}
	if threadRoot.Valid {
		value := threadRoot.Int64
		message.ThreadRootMessageID = &value
	}
	mentions := &storepb.QualityAgentRoomMentionList{}
	if len(mentionsBytes) > 0 && string(mentionsBytes) != "{}" {
		if err := common.ProtojsonUnmarshaler.Unmarshal(mentionsBytes, mentions); err != nil {
			return nil, errors.Wrap(err, "failed to decode room mentions")
		}
	}
	message.Mentions = mentions
	return &message, nil
}

// CreateQualityAgentRoomMessageInput is one room-message append. ExternalMessageID
// is the idempotency key for an external channel message: a retried event returns
// the existing row and does not bump the room version again.
type CreateQualityAgentRoomMessageInput struct {
	WorkspaceID         string
	ConversationID      int64
	SenderKind          storepb.QualityAgentRoomSenderKind
	SenderPrincipalID   *int32
	SenderExternalID    string
	SenderName          string
	Content             string
	Mentions            *storepb.QualityAgentRoomMentionList
	MentionedBot        bool
	Source              string
	ExternalMessageID   string
	ExternalThreadID    string
	ExternalRootID      string
	ExternalReplyTo     string
	ThreadRootMessageID *int64
}

// CreateQualityAgentRoomMessageBumpVersion appends one room message and bumps the
// conversation's version in one transaction. A retried external message returns
// the existing row unchanged.
func (s *Store) CreateQualityAgentRoomMessageBumpVersion(ctx context.Context, input *CreateQualityAgentRoomMessageInput) (*QualityAgentRoomMessage, error) {
	if err := validateQualityAgentRoomMessageInput(input); err != nil {
		return nil, err
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the room message transaction")
	}
	defer func() { _ = tx.Rollback() }()
	message, err := insertQualityAgentRoomMessageTx(ctx, tx, input)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the room message")
	}
	return message, nil
}

// insertQualityAgentRoomMessageTx appends one room message inside an existing
// transaction, locking the conversation and bumping its version. A retried
// external message returns the existing row unchanged.
func insertQualityAgentRoomMessageTx(ctx context.Context, tx *sql.Tx, input *CreateQualityAgentRoomMessageInput) (*QualityAgentRoomMessage, error) {
	if err := validateQualityAgentRoomMessageInput(input); err != nil {
		return nil, err
	}
	if input.Source == "" {
		input.Source = "WEB"
	}
	if input.Mentions == nil {
		input.Mentions = &storepb.QualityAgentRoomMentionList{}
	}
	mentions, err := protojson.Marshal(input.Mentions)
	if err != nil {
		return nil, errors.Wrap(err, "failed to encode room mentions")
	}
	var currentVersion int64
	if err := tx.QueryRowContext(ctx, `
		SELECT version FROM quality_agent_conversation
		WHERE id = $1 AND archived_at IS NULL FOR UPDATE`, input.ConversationID).Scan(&currentVersion); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the conversation no longer exists")
		}
		return nil, errors.Wrap(err, "failed to lock the room conversation")
	}
	if input.ExternalMessageID != "" {
		existing, findErr := scanQualityAgentRoomMessage(tx.QueryRowContext(ctx,
			`SELECT `+qualityAgentRoomMessageColumns+` FROM quality_agent_room_message
			 WHERE conversation_id = $1 AND external_message_id = $2`,
			input.ConversationID, input.ExternalMessageID))
		if findErr == nil {
			return existing, nil
		}
		if !errors.Is(findErr, sql.ErrNoRows) {
			return nil, errors.Wrap(findErr, "failed to read the existing room message")
		}
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the room message id")
	}
	nextVersion := currentVersion + 1
	message, err := scanQualityAgentRoomMessage(tx.QueryRowContext(ctx, `
		INSERT INTO quality_agent_room_message
			(resource_id, conversation_id, workspace_id, room_version, sender_kind,
			 sender_principal_id, sender_external_id, sender_name, content, mentions,
			 mentioned_bot, source, external_message_id, external_thread_id,
			 external_root_id, external_reply_to, thread_root_message_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
		RETURNING `+qualityAgentRoomMessageColumns,
		resourceID, input.ConversationID, input.WorkspaceID, nextVersion,
		int16(input.SenderKind), input.SenderPrincipalID, input.SenderExternalID,
		input.SenderName, input.Content, mentions, input.MentionedBot, input.Source,
		input.ExternalMessageID, input.ExternalThreadID, input.ExternalRootID,
		input.ExternalReplyTo, input.ThreadRootMessageID))
	if err != nil {
		if isUniqueViolation(err) {
			return nil, common.Errorf(common.Conflict, "the room message already exists")
		}
		return nil, errors.Wrap(err, "failed to create the room message")
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_conversation
		SET version = $2, updated_at = NOW()
		WHERE id = $1`, input.ConversationID, nextVersion); err != nil {
		return nil, errors.Wrap(err, "failed to bump the room version")
	}
	return message, nil
}

func validateQualityAgentRoomMessageInput(input *CreateQualityAgentRoomMessageInput) error {
	if input == nil || input.WorkspaceID == "" || input.ConversationID <= 0 ||
		input.SenderKind == storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_UNSPECIFIED {
		return common.Errorf(common.Invalid, "a workspace, conversation and sender kind are required")
	}
	return nil
}

// FindQualityAgentRoomMessage filters a room-history read.
type FindQualityAgentRoomMessage struct {
	ConversationID int64
	AfterVersion   int64
	BeforeVersion  int64
	Limit          int
	Offset         int
	NewestFirst    bool
}

// ListQualityAgentRoomMessages lists one room's messages in version order.
func (s *Store) ListQualityAgentRoomMessages(ctx context.Context, find *FindQualityAgentRoomMessage) ([]*QualityAgentRoomMessage, error) {
	if find == nil || find.ConversationID <= 0 {
		return nil, common.Errorf(common.Invalid, "a conversation id is required")
	}
	where := "conversation_id = $1"
	args := []any{find.ConversationID}
	if find.BeforeVersion > 0 {
		args = append(args, find.BeforeVersion)
		where += " AND room_version < $" + strconv.Itoa(len(args))
	} else if find.AfterVersion > 0 {
		args = append(args, find.AfterVersion)
		where += " AND room_version > $" + strconv.Itoa(len(args))
	}
	limit := find.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		limit = 500
	}
	order := "room_version ASC"
	if find.NewestFirst {
		order = "room_version DESC"
	}
	offset := find.Offset
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit)
	query := `SELECT ` + qualityAgentRoomMessageColumns + `
		FROM quality_agent_room_message WHERE ` + where + `
		ORDER BY ` + order + ` LIMIT $` + strconv.Itoa(len(args))
	if offset > 0 {
		args = append(args, offset)
		query += ` OFFSET $` + strconv.Itoa(len(args))
	}
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the room messages")
	}
	defer rows.Close()
	var messages []*QualityAgentRoomMessage
	for rows.Next() {
		message, scanErr := scanQualityAgentRoomMessage(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan a room message")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the room messages")
	}
	return messages, nil
}

// UpsertQualityAgentRoomCursor advances one agent's processed version for one room.
// The update is monotonic (GREATEST): an out-of-order ack can never rewind progress.
func (s *Store) UpsertQualityAgentRoomCursor(ctx context.Context, agentID, conversationID, processedVersion int64) (int64, error) {
	if agentID <= 0 || conversationID <= 0 || processedVersion < 0 {
		return 0, common.Errorf(common.Invalid, "an agent, conversation and non-negative version are required")
	}
	var result int64
	if err := s.GetDB().QueryRowContext(ctx, `
		INSERT INTO quality_agent_room_cursor (agent_id, conversation_id, processed_version, updated_at)
		VALUES ($1, $2, $3, NOW())
		ON CONFLICT (agent_id, conversation_id) DO UPDATE
		   SET processed_version = GREATEST(quality_agent_room_cursor.processed_version, EXCLUDED.processed_version),
		       updated_at = NOW()
		RETURNING processed_version`, agentID, conversationID, processedVersion).Scan(&result); err != nil {
		return 0, errors.Wrap(err, "failed to upsert the room cursor")
	}
	return result, nil
}

// GetQualityAgentRoomCursor returns the agent's processed version; found is false
// when no cursor exists (callers treat that as caught up to the current version).
func (s *Store) GetQualityAgentRoomCursor(ctx context.Context, agentID, conversationID int64) (int64, bool, error) {
	if agentID <= 0 || conversationID <= 0 {
		return 0, false, common.Errorf(common.Invalid, "an agent and conversation are required")
	}
	var version int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT processed_version FROM quality_agent_room_cursor
		WHERE agent_id = $1 AND conversation_id = $2`, agentID, conversationID).Scan(&version); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
		return 0, false, errors.Wrap(err, "failed to read the room cursor")
	}
	return version, true, nil
}

// SeedQualityAgentRoomCursor seeds a missing cursor to the conversation's current
// version, so a newly bound agent starts caught up and sees only future messages.
func (s *Store) SeedQualityAgentRoomCursor(ctx context.Context, agentID, conversationID int64) (int64, error) {
	if agentID <= 0 || conversationID <= 0 {
		return 0, common.Errorf(common.Invalid, "an agent and conversation are required")
	}
	var currentVersion int64
	if err := s.GetDB().QueryRowContext(ctx,
		`SELECT version FROM quality_agent_conversation WHERE id = $1`, conversationID).Scan(&currentVersion); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, common.Errorf(common.NotFound, "the conversation no longer exists")
		}
		return 0, errors.Wrap(err, "failed to read the conversation version")
	}
	return s.UpsertQualityAgentRoomCursor(ctx, agentID, conversationID, currentVersion)
}

// AddQualityAgentThreadParticipant subscribes an agent to a thread. Idempotent;
// the initial cursor is seeded to the thread's current version so only future
// replies are unread, never the history before the subscription.
func (s *Store) AddQualityAgentThreadParticipant(ctx context.Context, conversationID, threadRootMessageID, agentID int64) error {
	if conversationID <= 0 || threadRootMessageID <= 0 || agentID <= 0 {
		return common.Errorf(common.Invalid, "a conversation, thread root and agent are required")
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		INSERT INTO quality_agent_thread_participant
			(conversation_id, thread_root_message_id, agent_id, processed_version)
		VALUES ($1, $2, $3, COALESCE((
			SELECT MAX(m.room_version) FROM quality_agent_room_message m
			WHERE m.conversation_id = $1
			  AND (m.id = $2 OR m.thread_root_message_id = $2)
		), 0))
		ON CONFLICT (conversation_id, thread_root_message_id, agent_id) DO NOTHING`,
		conversationID, threadRootMessageID, agentID); err != nil {
		return errors.Wrap(err, "failed to subscribe the agent to the thread")
	}
	return nil
}

// UpsertQualityAgentThreadCursor advances one agent's processed version for one
// thread (monotonic).
func (s *Store) UpsertQualityAgentThreadCursor(ctx context.Context, conversationID, threadRootMessageID, agentID, processedVersion int64) (int64, error) {
	if conversationID <= 0 || threadRootMessageID <= 0 || agentID <= 0 || processedVersion < 0 {
		return 0, common.Errorf(common.Invalid, "a conversation, thread root, agent and non-negative version are required")
	}
	var result int64
	if err := s.GetDB().QueryRowContext(ctx, `
		UPDATE quality_agent_thread_participant
		SET processed_version = GREATEST(processed_version, $4), updated_at = NOW()
		WHERE conversation_id = $1 AND thread_root_message_id = $2 AND agent_id = $3
		RETURNING processed_version`,
		conversationID, threadRootMessageID, agentID, processedVersion).Scan(&result); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, common.Errorf(common.NotFound, "the agent is not subscribed to this thread")
		}
		return 0, errors.Wrap(err, "failed to update the thread cursor")
	}
	return result, nil
}

// QualityAgentThreadUpdate is one subscribed thread with unread replies.
type QualityAgentThreadUpdate struct {
	ConversationID      int64
	ThreadRootMessageID int64
	ProcessedVersion    int64
	LatestVersion       int64
	NewReplyCount       int32
}

// ListQualityAgentThreadUpdates returns every subscribed thread with replies newer
// than the agent's per-thread processed version. Guest replies count when
// includeGuests is on; system and agent rows never do.
func (s *Store) ListQualityAgentThreadUpdates(ctx context.Context, agentID int64, includeGuests bool) ([]*QualityAgentThreadUpdate, error) {
	if agentID <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent id is required")
	}
	senderCondition := `m.sender_kind = 1 AND EXISTS (SELECT 1 FROM principal p WHERE p.id = m.sender_principal_id AND p.deleted = FALSE)`
	if includeGuests {
		senderCondition = "(" + senderCondition + " OR m.sender_kind = 4)"
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT tp.conversation_id, tp.thread_root_message_id,
		       tp.processed_version, MAX(m.room_version), COUNT(*)::int
		FROM quality_agent_thread_participant tp
		JOIN quality_agent_room_message m
		  ON m.conversation_id = tp.conversation_id
		 AND m.thread_root_message_id = tp.thread_root_message_id
		 AND m.room_version > tp.processed_version
		WHERE tp.agent_id = $1 AND (`+senderCondition+`)
		GROUP BY tp.conversation_id, tp.thread_root_message_id, tp.processed_version
		ORDER BY MAX(m.room_version) DESC`, agentID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the subscribed thread updates")
	}
	defer rows.Close()
	var updates []*QualityAgentThreadUpdate
	for rows.Next() {
		var update QualityAgentThreadUpdate
		if err := rows.Scan(&update.ConversationID, &update.ThreadRootMessageID,
			&update.ProcessedVersion, &update.LatestVersion, &update.NewReplyCount); err != nil {
			return nil, errors.Wrap(err, "failed to scan a subscribed thread update")
		}
		updates = append(updates, &update)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the subscribed thread updates")
	}
	return updates, nil
}

// QualityAgentRoomWakePolicy values; the per-room policy is stored by the channel
// binding (B2/B3) and passed to the unread query.
const (
	QualityAgentRoomWakePolicyAll         = "all"
	QualityAgentRoomWakePolicyOwnerAll    = "owner_all"
	QualityAgentRoomWakePolicyMentionOnly = "mention_only"
)

// FindQualityAgentUnreadRoomMessage selects unread rooms for one agent.
type FindQualityAgentUnreadRoomMessage struct {
	AgentID          int64
	WakePolicy       string
	OwnerPrincipalID int32
	IncludeGuests    bool
	Limit            int
}

// QualityAgentRoomUpdate is one room with unread relevant messages.
type QualityAgentRoomUpdate struct {
	ConversationID   int64
	CurrentVersion   int64
	ProcessedVersion int64
	Title            string
	Kind             storepb.QualityAgentConversationKind
	NewMessageCount  int32
}

// buildQualityAgentUnreadRoomQuery builds the room-unread query and its bind
// arguments. It is separate so the relevance predicate (sender eligibility, @,
// subscribed threads and wake_policy) can be unit-tested without a database.
func buildQualityAgentUnreadRoomQuery(find *FindQualityAgentUnreadRoomMessage) (string, []any) {
	args := []any{find.AgentID}
	eligibility := `m.sender_kind = 1 AND EXISTS (
		SELECT 1 FROM principal p WHERE p.id = m.sender_principal_id AND p.deleted = FALSE)`
	if find.IncludeGuests {
		eligibility = "(" + eligibility + " OR m.sender_kind = 4)"
	}
	mention := "m.mentioned_bot = TRUE"
	thread := `(m.thread_root_message_id IS NOT NULL AND EXISTS (
		SELECT 1 FROM quality_agent_thread_participant tp
		WHERE tp.conversation_id = m.conversation_id
		  AND tp.thread_root_message_id = m.thread_root_message_id
		  AND tp.agent_id = $1))`
	policy := "(" + thread + " OR " + mention + ")"
	switch find.WakePolicy {
	case QualityAgentRoomWakePolicyAll, "":
		policy = "(m.thread_root_message_id IS NULL OR " + thread + " OR " + mention + ")"
	case QualityAgentRoomWakePolicyOwnerAll:
		if find.OwnerPrincipalID > 0 {
			args = append(args, find.OwnerPrincipalID)
			policy = "((m.thread_root_message_id IS NULL AND m.sender_principal_id = $" +
				strconv.Itoa(len(args)) + ") OR " + thread + " OR " + mention + ")"
		}
	case QualityAgentRoomWakePolicyMentionOnly:
		// default above
	default:
		policy = "(m.thread_root_message_id IS NULL OR " + thread + " OR " + mention + ")"
	}
	relevant := eligibility + " AND " + policy
	limit := find.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	args = append(args, limit)
	query := `SELECT c.id, c.version, COALESCE(rc.processed_version, c.version),
		c.title, c.kind,
		(SELECT COUNT(*)::int FROM quality_agent_room_message m
		  WHERE m.conversation_id = c.id
		    AND m.room_version > COALESCE(rc.processed_version, c.version)
		    AND (` + relevant + `)) AS new_message_count
	FROM quality_agent_conversation c
	LEFT JOIN quality_agent_room_cursor rc
	  ON rc.agent_id = $1 AND rc.conversation_id = c.id
	WHERE c.agent_id = $1 AND c.archived_at IS NULL
	  AND EXISTS (
	        SELECT 1 FROM quality_agent_room_message m
	        WHERE m.conversation_id = c.id
	          AND m.room_version > COALESCE(rc.processed_version, c.version)
	          AND (` + relevant + `)
	      )
	ORDER BY c.updated_at DESC
	LIMIT $` + strconv.Itoa(len(args))
	return query, args
}

// ListQualityAgentUnreadRooms returns rooms whose room_version is beyond the
// agent's durable cursor and that contain at least one relevant unread message.
func (s *Store) ListQualityAgentUnreadRooms(ctx context.Context, find *FindQualityAgentUnreadRoomMessage) ([]*QualityAgentRoomUpdate, error) {
	if find == nil || find.AgentID <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent id is required")
	}
	query, args := buildQualityAgentUnreadRoomQuery(find)
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the unread rooms")
	}
	defer rows.Close()
	var updates []*QualityAgentRoomUpdate
	for rows.Next() {
		var (
			update QualityAgentRoomUpdate
			kind   int16
		)
		if err := rows.Scan(&update.ConversationID, &update.CurrentVersion,
			&update.ProcessedVersion, &update.Title, &kind, &update.NewMessageCount); err != nil {
			return nil, errors.Wrap(err, "failed to scan an unread room")
		}
		update.Kind = storepb.QualityAgentConversationKind(kind)
		updates = append(updates, &update)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the unread rooms")
	}
	return updates, nil
}

// HasQualityAgentUnreadRooms reports whether any room has relevant unread work.
func (s *Store) HasQualityAgentUnreadRooms(ctx context.Context, find *FindQualityAgentUnreadRoomMessage) (bool, error) {
	if find == nil || find.AgentID <= 0 {
		return false, common.Errorf(common.Invalid, "an agent id is required")
	}
	copied := *find
	if copied.Limit <= 0 || copied.Limit > 1 {
		copied.Limit = 1
	}
	query, args := buildQualityAgentUnreadRoomQuery(&copied)
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return false, errors.Wrap(err, "failed to check the unread rooms")
	}
	defer rows.Close()
	return rows.Next(), rows.Err()
}

// FindQualityAgentConversationMessage filters a room listing.
type FindQualityAgentConversationMessage struct {
	AgentID        *int64
	Kind           storepb.QualityAgentConversationKind
	IncludeArchive bool
	Limit          int
	Offset         int
}

// ListQualityAgentConversations lists an agent's rooms, newest activity first.
func (s *Store) ListQualityAgentConversations(ctx context.Context, find *FindQualityAgentConversationMessage) ([]*QualityAgentConversationMessage, error) {
	if find == nil || find.AgentID == nil || *find.AgentID <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent id is required")
	}
	where := "agent_id = $1"
	args := []any{*find.AgentID}
	if find.Kind != storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_UNSPECIFIED {
		args = append(args, int16(find.Kind))
		where += " AND kind = $" + strconv.Itoa(len(args))
	}
	if !find.IncludeArchive {
		where += " AND archived_at IS NULL"
	}
	limit := find.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := find.Offset
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit, offset)
	rows, err := s.GetDB().QueryContext(ctx,
		`SELECT `+qualityAgentConversationColumns+` FROM quality_agent_conversation
		 WHERE `+where+` ORDER BY updated_at DESC, id DESC
		 LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent conversations")
	}
	defer rows.Close()
	var conversations []*QualityAgentConversationMessage
	for rows.Next() {
		conversation, err := scanQualityAgentConversation(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan a conversation")
		}
		conversations = append(conversations, conversation)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the conversations")
	}
	return conversations, nil
}
