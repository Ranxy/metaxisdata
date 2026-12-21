package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// qualityAgentGroupEligibilitySQL selects messages whose sender may take part
// in the group lane: an active product member, or a guest when the binding and
// the workspace both allow guests. System rows, agents and unlinked external
// users are never eligible. $1 is the agent id and $2 is the workspace guest
// switch.
const qualityAgentGroupEligibilitySQL = `(
	(m.sender_kind = 1 AND EXISTS (
		SELECT 1 FROM principal p WHERE p.id = m.sender_principal_id AND p.deleted = FALSE))
	OR (m.sender_kind = 4 AND b.allow_guests AND $2::boolean)
)`

// qualityAgentGroupRelevanceSQL decides whether one eligible message counts as
// unread work for the agent. A thread reply is relevant only while the agent is
// subscribed to the thread and has not processed it; a top-level message is
// relevant when it mentions the bot or when the binding's wake policy admits it.
const qualityAgentGroupRelevanceSQL = `(
	CASE
		WHEN m.thread_root_message_id IS NOT NULL THEN EXISTS (
			SELECT 1 FROM quality_agent_thread_participant tp
			WHERE tp.conversation_id = m.conversation_id
			  AND tp.thread_root_message_id = m.thread_root_message_id
			  AND tp.agent_id = $1
			  AND m.room_version > tp.processed_version)
		ELSE m.mentioned_bot OR b.wake_policy = 1
			OR (b.wake_policy = 2 AND m.sender_principal_id = a.owner_principal_id)
	END
)`

// qualifyColumns prefixes every column of a comma-separated column list with a
// table alias, in declaration order.
func qualifyColumns(columns, alias string) string {
	parts := strings.Split(columns, ",")
	for index, part := range parts {
		parts[index] = alias + "." + strings.TrimSpace(part)
	}
	return strings.Join(parts, ", ")
}

// QualityAgentGroupRoomUpdate is one bound group room with unread work.
type QualityAgentGroupRoomUpdate struct {
	Conversation     *QualityAgentConversationMessage
	Binding          *QualityAgentGroupBindingMessage
	ProcessedVersion int64
	UnreadCount      int32
	LatestVersion    int64
}

// ListQualityAgentUnreadGroupRooms returns the bound group rooms whose room
// version is beyond the agent's durable cursor and that contain relevant unread
// messages, newest relevant activity first.
func (s *Store) ListQualityAgentUnreadGroupRooms(ctx context.Context, agentID int64, includeGuests bool, limit int) ([]*QualityAgentGroupRoomUpdate, error) {
	if agentID <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent id is required")
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		WITH unread AS (
			SELECT m.conversation_id,
			       COUNT(*)::int AS unread_count,
			       MAX(m.room_version) AS latest_version
			FROM quality_agent_room_message m
			JOIN quality_agent_conversation c ON c.id = m.conversation_id
			JOIN quality_agent_conversation_binding b
			  ON b.conversation_id = c.id AND b.external_chat_type = 2 AND b.status = 2
			JOIN quality_agent_channel_binding cb
			  ON cb.channel_id = b.channel_id AND cb.agent_id = c.agent_id AND cb.status = 1
			JOIN quality_agent a ON a.id = c.agent_id
			LEFT JOIN quality_agent_room_cursor rc
			  ON rc.agent_id = c.agent_id AND rc.conversation_id = c.id
			WHERE c.agent_id = $1 AND c.kind = 2 AND c.archived_at IS NULL
			  AND m.room_version > COALESCE(rc.processed_version, c.version)
			  AND `+qualityAgentGroupEligibilitySQL+`
			  AND `+qualityAgentGroupRelevanceSQL+`
			GROUP BY m.conversation_id
		)
		SELECT u.conversation_id, u.unread_count, u.latest_version,
		       COALESCE(rc.processed_version, c.version)
		FROM unread u
		JOIN quality_agent_conversation c ON c.id = u.conversation_id
		LEFT JOIN quality_agent_room_cursor rc
		  ON rc.agent_id = $1 AND rc.conversation_id = c.id
		ORDER BY u.latest_version DESC
		LIMIT $3`, agentID, includeGuests, limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the unread group rooms")
	}
	defer rows.Close()
	type unreadRoom struct {
		conversationID   int64
		unreadCount      int32
		latestVersion    int64
		processedVersion int64
	}
	var found []unreadRoom
	for rows.Next() {
		var item unreadRoom
		if scanErr := rows.Scan(&item.conversationID, &item.unreadCount,
			&item.latestVersion, &item.processedVersion); scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan an unread group room")
		}
		found = append(found, item)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the unread group rooms")
	}
	updates := make([]*QualityAgentGroupRoomUpdate, 0, len(found))
	for _, item := range found {
		conversation, convErr := s.GetQualityAgentConversationByID(ctx, item.conversationID)
		if convErr != nil {
			return nil, convErr
		}
		if conversation == nil || conversation.ArchivedAt != nil {
			continue
		}
		binding, bindingErr := s.GetQualityAgentActiveGroupBindingByConversation(ctx, item.conversationID)
		if bindingErr != nil {
			return nil, bindingErr
		}
		if binding == nil {
			continue
		}
		updates = append(updates, &QualityAgentGroupRoomUpdate{
			Conversation:     conversation,
			Binding:          binding,
			ProcessedVersion: item.processedVersion,
			UnreadCount:      item.unreadCount,
			LatestVersion:    item.latestVersion,
		})
	}
	return updates, nil
}

// ListQualityAgentUnreadGroupMessages returns relevant unread messages of one
// room in ascending room-version order, bounded by limit.
func (s *Store) ListQualityAgentUnreadGroupMessages(ctx context.Context, agentID, conversationID, afterVersion int64, includeGuests bool, limit int) ([]*QualityAgentRoomMessage, error) {
	if agentID <= 0 || conversationID <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent and conversation are required")
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+qualifyColumns(qualityAgentRoomMessageColumns, "m")+`
		FROM quality_agent_room_message m
		JOIN quality_agent_conversation c ON c.id = m.conversation_id
		JOIN quality_agent_conversation_binding b
		  ON b.conversation_id = c.id AND b.external_chat_type = 2 AND b.status = 2
		JOIN quality_agent_channel_binding cb
		  ON cb.channel_id = b.channel_id AND cb.agent_id = c.agent_id AND cb.status = 1
		JOIN quality_agent a ON a.id = c.agent_id
		WHERE c.id = $3 AND c.agent_id = $1 AND c.kind = 2 AND c.archived_at IS NULL
		  AND m.room_version > $4
		  AND `+qualityAgentGroupEligibilitySQL+`
		  AND `+qualityAgentGroupRelevanceSQL+`
		ORDER BY m.room_version ASC
		LIMIT $5`, agentID, includeGuests, conversationID, afterVersion, limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the unread group messages")
	}
	defer rows.Close()
	var messages []*QualityAgentRoomMessage
	for rows.Next() {
		message, scanErr := scanQualityAgentRoomMessage(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan an unread group message")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the unread group messages")
	}
	return messages, nil
}

// ListQualityAgentGroupThreadUpdates returns the subscribed threads of the
// agent's active group bindings with replies newer than the per-thread cursor.
func (s *Store) ListQualityAgentGroupThreadUpdates(ctx context.Context, agentID int64, includeGuests bool) ([]*QualityAgentThreadUpdate, error) {
	return s.queryQualityAgentGroupThreadUpdates(ctx, agentID, nil, includeGuests)
}

func (s *Store) queryQualityAgentGroupThreadUpdates(ctx context.Context, agentID int64, conversationID *int64, includeGuests bool) ([]*QualityAgentThreadUpdate, error) {
	if agentID <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent id is required")
	}
	args := []any{agentID, includeGuests}
	conversationFilter := ""
	if conversationID != nil {
		args = append(args, *conversationID)
		conversationFilter = " AND tp.conversation_id = $3"
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT tp.conversation_id, tp.thread_root_message_id,
		       tp.processed_version, MAX(m.room_version), COUNT(*)::int
		FROM quality_agent_thread_participant tp
		JOIN quality_agent_conversation c ON c.id = tp.conversation_id
		JOIN quality_agent_conversation_binding b
		  ON b.conversation_id = c.id AND b.external_chat_type = 2 AND b.status = 2
		JOIN quality_agent_channel_binding cb
		  ON cb.channel_id = b.channel_id AND cb.agent_id = c.agent_id AND cb.status = 1
		JOIN quality_agent a ON a.id = c.agent_id
		JOIN quality_agent_room_message m
		  ON m.conversation_id = tp.conversation_id
		 AND m.thread_root_message_id = tp.thread_root_message_id
		 AND m.room_version > tp.processed_version
		WHERE tp.agent_id = $1 AND c.agent_id = $1 AND c.archived_at IS NULL
		  AND `+qualityAgentGroupEligibilitySQL+conversationFilter+`
		GROUP BY tp.conversation_id, tp.thread_root_message_id, tp.processed_version
		ORDER BY MAX(m.room_version) DESC`, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the subscribed group thread updates")
	}
	defer rows.Close()
	var updates []*QualityAgentThreadUpdate
	for rows.Next() {
		var update QualityAgentThreadUpdate
		if scanErr := rows.Scan(&update.ConversationID, &update.ThreadRootMessageID,
			&update.ProcessedVersion, &update.LatestVersion, &update.NewReplyCount); scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan a subscribed group thread update")
		}
		updates = append(updates, &update)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the subscribed group thread updates")
	}
	return updates, nil
}

// HasQualityAgentUnreadGroupWork reports whether the agent has any relevant
// unread group message or subscribed thread reply. It is the group-lane gate.
func (s *Store) HasQualityAgentUnreadGroupWork(ctx context.Context, agentID int64, includeGuests bool) (bool, error) {
	rooms, err := s.ListQualityAgentUnreadGroupRooms(ctx, agentID, includeGuests, 1)
	if err != nil {
		return false, err
	}
	if len(rooms) > 0 {
		return true, nil
	}
	threads, err := s.ListQualityAgentGroupThreadUpdates(ctx, agentID, includeGuests)
	if err != nil {
		return false, err
	}
	return len(threads) > 0, nil
}

// IsQualityAgentThreadParticipant reports whether the agent is subscribed to a
// thread. The inbound pipeline reads it before deciding whether a reply that
// does not mention the bot belongs to a subscribed thread.
func (s *Store) IsQualityAgentThreadParticipant(ctx context.Context, conversationID, threadRootMessageID, agentID int64) (bool, error) {
	if conversationID <= 0 || threadRootMessageID <= 0 || agentID <= 0 {
		return false, nil
	}
	var found int
	err := s.GetDB().QueryRowContext(ctx, `
		SELECT 1 FROM quality_agent_thread_participant
		WHERE conversation_id = $1 AND thread_root_message_id = $2 AND agent_id = $3
		LIMIT 1`, conversationID, threadRootMessageID, agentID).Scan(&found)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, errors.Wrap(err, "failed to read the thread participant")
	}
	return true, nil
}

// GetQualityAgentThreadProcessedVersion reads the agent's per-thread cursor.
// found is false when the agent is not subscribed to the thread.
func (s *Store) GetQualityAgentThreadProcessedVersion(ctx context.Context, conversationID, threadRootMessageID, agentID int64) (int64, bool, error) {
	if conversationID <= 0 || threadRootMessageID <= 0 || agentID <= 0 {
		return 0, false, nil
	}
	var version int64
	err := s.GetDB().QueryRowContext(ctx, `
		SELECT processed_version FROM quality_agent_thread_participant
		WHERE conversation_id = $1 AND thread_root_message_id = $2 AND agent_id = $3`,
		conversationID, threadRootMessageID, agentID).Scan(&version)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
		return 0, false, errors.Wrap(err, "failed to read the thread cursor")
	}
	return version, true, nil
}

// ListQualityAgentThreadMessages lists a thread's root and replies in ascending
// room-version order, after the given version when positive.
func (s *Store) ListQualityAgentThreadMessages(ctx context.Context, conversationID, threadRootMessageID, afterVersion int64, limit int) ([]*QualityAgentRoomMessage, error) {
	if conversationID <= 0 || threadRootMessageID <= 0 {
		return nil, common.Errorf(common.Invalid, "a conversation and thread root are required")
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if afterVersion < 0 {
		afterVersion = 0
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+qualityAgentRoomMessageColumns+`
		FROM quality_agent_room_message
		WHERE conversation_id = $1
		  AND (id = $2 OR thread_root_message_id = $2)
		  AND room_version > $3
		ORDER BY room_version ASC
		LIMIT $4`, conversationID, threadRootMessageID, afterVersion, limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the thread messages")
	}
	defer rows.Close()
	var messages []*QualityAgentRoomMessage
	for rows.Next() {
		message, scanErr := scanQualityAgentRoomMessage(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan a thread message")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the thread messages")
	}
	return messages, nil
}

// GetQualityAgentRoomMessageByID reads one room message by row id.
func (s *Store) GetQualityAgentRoomMessageByID(ctx context.Context, id int64) (*QualityAgentRoomMessage, error) {
	if id <= 0 {
		return nil, nil
	}
	message, err := scanQualityAgentRoomMessage(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentRoomMessageColumns+` FROM quality_agent_room_message WHERE id = $1`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the room message")
	}
	return message, nil
}

// GetQualityAgentRoomMessageByResourceID reads one room message by its API id.
func (s *Store) GetQualityAgentRoomMessageByResourceID(ctx context.Context, conversationID int64, resourceID string) (*QualityAgentRoomMessage, error) {
	if conversationID <= 0 || resourceID == "" {
		return nil, nil
	}
	message, err := scanQualityAgentRoomMessage(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentRoomMessageColumns+`
		FROM quality_agent_room_message
		WHERE conversation_id = $1 AND resource_id = $2`, conversationID, resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the room message")
	}
	return message, nil
}

// GetQualityAgentRoomMessageByExternalMessageID reads the room message a
// platform message id maps to; nil means the message is not in room history.
func (s *Store) GetQualityAgentRoomMessageByExternalMessageID(ctx context.Context, conversationID int64, externalMessageID string) (*QualityAgentRoomMessage, error) {
	if conversationID <= 0 || externalMessageID == "" {
		return nil, nil
	}
	message, err := scanQualityAgentRoomMessage(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentRoomMessageColumns+`
		FROM quality_agent_room_message
		WHERE conversation_id = $1 AND external_message_id = $2`, conversationID, externalMessageID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the room message by external id")
	}
	return message, nil
}

// ResolveQualityAgentThreadRoot maps an inbound thread reply onto the canonical
// root room message. The Feishu thread id is preferred; a first reply that
// carries only root_id/parent_id is resolved through the referenced room
// message (or its own thread root). Nil means the reply belongs to no known
// thread.
func (s *Store) ResolveQualityAgentThreadRoot(ctx context.Context, conversationID int64, externalThreadID, rootExternalID, parentExternalID string) (*int64, error) {
	if conversationID <= 0 {
		return nil, nil
	}
	if externalThreadID != "" {
		var rootID int64
		err := s.GetDB().QueryRowContext(ctx, `
			SELECT COALESCE(thread_root_message_id, id)
			FROM quality_agent_room_message
			WHERE conversation_id = $1 AND external_thread_id = $2
			ORDER BY room_version ASC LIMIT 1`, conversationID, externalThreadID).Scan(&rootID)
		if err == nil {
			return &rootID, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, errors.Wrap(err, "failed to resolve the thread root by thread id")
		}
	}
	for _, externalID := range []string{rootExternalID, parentExternalID} {
		if externalID == "" {
			continue
		}
		var rootID int64
		err := s.GetDB().QueryRowContext(ctx, `
			SELECT COALESCE(thread_root_message_id, id)
			FROM quality_agent_room_message
			WHERE conversation_id = $1 AND external_message_id = $2
			ORDER BY room_version ASC LIMIT 1`, conversationID, externalID).Scan(&rootID)
		if err == nil {
			return &rootID, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, errors.Wrap(err, "failed to resolve the thread root by message id")
		}
	}
	return nil, nil
}

// QualityAgentRoomAckResult is what ack_room reports: the resulting cursor, or
// the subscribed threads that still have unread replies and block the ack.
type QualityAgentRoomAckResult struct {
	ProcessedVersion int64
	PendingThreads   []*QualityAgentThreadUpdate
}

// AckQualityAgentRoom advances the agent's room cursor, refusing while any
// subscribed thread in the room still has unread replies (the ack guard). The
// update is monotonic and clamped to the conversation's current version.
func (s *Store) AckQualityAgentRoom(ctx context.Context, agentID, conversationID, processedVersion int64, includeGuests bool) (*QualityAgentRoomAckResult, error) {
	if agentID <= 0 || conversationID <= 0 || processedVersion <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent, conversation and positive processed version are required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the room ack transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var (
		currentVersion    int64
		conversationAgent int64
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT version, agent_id FROM quality_agent_conversation
		WHERE id = $1 AND archived_at IS NULL FOR UPDATE`, conversationID).Scan(&currentVersion, &conversationAgent); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the conversation was not found")
		}
		return nil, errors.Wrap(err, "failed to lock the conversation")
	}
	if conversationAgent != agentID {
		return nil, common.Errorf(common.NotFound, "the conversation was not found")
	}
	pending, err := s.queryQualityAgentGroupThreadUpdates(ctx, agentID, &conversationID, includeGuests)
	if err != nil {
		return nil, err
	}
	if len(pending) > 0 {
		var current int64
		if err := tx.QueryRowContext(ctx, `
			SELECT COALESCE(processed_version, 0) FROM quality_agent_room_cursor
			WHERE agent_id = $1 AND conversation_id = $2`, agentID, conversationID).Scan(&current); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, errors.Wrap(err, "failed to read the room cursor")
		}
		return &QualityAgentRoomAckResult{ProcessedVersion: current, PendingThreads: pending}, nil
	}
	target := processedVersion
	if target > currentVersion {
		target = currentVersion
	}
	var result int64
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO quality_agent_room_cursor (agent_id, conversation_id, processed_version, updated_at)
		VALUES ($1, $2, $3, NOW())
		ON CONFLICT (agent_id, conversation_id) DO UPDATE
		   SET processed_version = GREATEST(quality_agent_room_cursor.processed_version, EXCLUDED.processed_version),
		       updated_at = NOW()
		RETURNING processed_version`, agentID, conversationID, target).Scan(&result); err != nil {
		return nil, errors.Wrap(err, "failed to advance the room cursor")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the room ack")
	}
	return &QualityAgentRoomAckResult{ProcessedVersion: result}, nil
}

// AckQualityAgentThread advances the agent's per-thread cursor (monotonic,
// clamped to the room's current version). The agent must be subscribed.
func (s *Store) AckQualityAgentThread(ctx context.Context, agentID, conversationID, threadRootMessageID, processedVersion int64) (int64, error) {
	if agentID <= 0 || conversationID <= 0 || threadRootMessageID <= 0 || processedVersion <= 0 {
		return 0, common.Errorf(common.Invalid, "an agent, conversation, thread root and positive processed version are required")
	}
	var currentVersion int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT version FROM quality_agent_conversation WHERE id = $1 AND archived_at IS NULL`, conversationID).Scan(&currentVersion); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, common.Errorf(common.NotFound, "the conversation was not found")
		}
		return 0, errors.Wrap(err, "failed to read the conversation version")
	}
	target := processedVersion
	if target > currentVersion {
		target = currentVersion
	}
	return s.UpsertQualityAgentThreadCursor(ctx, conversationID, threadRootMessageID, agentID, target)
}

// QualityAgentRoomReplyInput is one agent reply to a group room. The reply is
// written with its room message, sender cursor, transcript row and outbound
// message in one transaction.
type QualityAgentRoomReplyInput struct {
	AgentID              int64
	ConversationID       int64
	BaseVersion          int64
	ReplyToRoomMessageID *int64
	Content              string
	// TranscriptSessionID appends the reply to the agent's context in the same
	// transaction; zero skips the context row (tests that read only the room).
	TranscriptSessionID int64
	TranscriptWake      int32
	TranscriptTurn      int32
	IdempotencyKey      string
	SenderName          string
	// Files are generated attachments delivered by this reply. They belong to
	// the group session and are queued as their own file messages after the text.
	Files []*QualityAgentFile
}

// QualityAgentRoomReplyResult is either the committed reply or the conflict
// payload telling the agent which newer messages it missed.
type QualityAgentRoomReplyResult struct {
	Conflict         bool
	CurrentVersion   int64
	ProcessedVersion int64
	RoomMessage      *QualityAgentRoomMessage
	NewMessages      []*QualityAgentRoomMessage
}

// maxQualityAgentRoomReplyBytes bounds one model-authored group reply.
const maxQualityAgentRoomReplyBytes = 32 << 10

// ReplyQualityAgentRoom appends an agent reply, cancels-on-conflict, and queues
// its outbound delivery. A stale base_version returns Conflict and the newer
// messages instead of writing.
func (s *Store) ReplyQualityAgentRoom(ctx context.Context, input *QualityAgentRoomReplyInput) (*QualityAgentRoomReplyResult, error) {
	if input == nil || input.AgentID <= 0 || input.ConversationID <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent and conversation are required")
	}
	content := strings.TrimSpace(input.Content)
	if content == "" {
		return nil, common.Errorf(common.Invalid, "the reply content is empty")
	}
	if len(content) > maxQualityAgentRoomReplyBytes {
		return nil, common.Errorf(common.Invalid, "the reply is too long (max %d bytes)", maxQualityAgentRoomReplyBytes)
	}
	if input.BaseVersion <= 0 {
		return nil, common.Errorf(common.Invalid, "base_version is required so the reply cannot silently overwrite newer messages")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the room reply transaction")
	}
	defer func() { _ = tx.Rollback() }()
	var (
		currentVersion int64
		agentID        int64
		workspaceID    string
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT version, agent_id, workspace_id FROM quality_agent_conversation
		WHERE id = $1 AND archived_at IS NULL FOR UPDATE`, input.ConversationID).Scan(
		&currentVersion, &agentID, &workspaceID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the conversation was not found")
		}
		return nil, errors.Wrap(err, "failed to lock the conversation")
	}
	if agentID != input.AgentID {
		return nil, common.Errorf(common.NotFound, "the conversation was not found")
	}
	if input.BaseVersion != currentVersion {
		newer, err := listQualityAgentRoomMessagesAfterTx(ctx, tx, input.ConversationID, input.BaseVersion, 10)
		if err != nil {
			return nil, err
		}
		return &QualityAgentRoomReplyResult{
			Conflict:       true,
			CurrentVersion: currentVersion,
			NewMessages:    newer,
		}, nil
	}
	binding, err := scanQualityAgentConversationBinding(tx.QueryRowContext(ctx, `
		SELECT `+qualityAgentConversationBindingColumns+`
		FROM quality_agent_conversation_binding
		WHERE conversation_id = $1 AND external_chat_type = 2 AND status = 2
		ORDER BY id DESC LIMIT 1 FOR UPDATE`, input.ConversationID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.Conflict, "the group binding is not active")
		}
		return nil, errors.Wrap(err, "failed to read the active group binding")
	}
	files, err := validateQualityAgentReplyFiles(ctx, tx, input.TranscriptSessionID, input.Files)
	if err != nil {
		return nil, err
	}
	if len(files) > 0 && input.ReplyToRoomMessageID == nil {
		return nil, common.Errorf(common.Invalid, "a group file reply must reply to the requesting member's message")
	}
	senderName := strings.TrimSpace(input.SenderName)
	if senderName == "" {
		senderName = "Agent"
	}
	var (
		threadRootID       *int64
		replyToExternalID  string
		replyInThread      bool
		replyTargetVersion int64
	)
	if input.ReplyToRoomMessageID != nil {
		target, err := scanQualityAgentRoomMessage(tx.QueryRowContext(ctx, `
			SELECT `+qualityAgentRoomMessageColumns+`
			FROM quality_agent_room_message
			WHERE id = $1 AND conversation_id = $2`, *input.ReplyToRoomMessageID, input.ConversationID))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, common.Errorf(common.Invalid, "the message to reply to was not found in this room")
			}
			return nil, errors.Wrap(err, "failed to read the reply target")
		}
		root := target.ID
		if target.ThreadRootMessageID != nil {
			root = *target.ThreadRootMessageID
		}
		threadRootID = &root
		replyTargetVersion = target.RoomVersion
		// Subscribe the agent to the thread before recording the reply; the
		// seed is the thread's current latest version so only future replies
		// are unread.
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO quality_agent_thread_participant
				(conversation_id, thread_root_message_id, agent_id, processed_version)
			VALUES ($1, $2, $3, COALESCE((
				SELECT MAX(m.room_version) FROM quality_agent_room_message m
				WHERE m.conversation_id = $1
				  AND (m.id = $2 OR m.thread_root_message_id = $2)
			), $4))
			ON CONFLICT (conversation_id, thread_root_message_id, agent_id) DO NOTHING`,
			input.ConversationID, root, input.AgentID, replyTargetVersion); err != nil {
			return nil, errors.Wrap(err, "failed to subscribe the agent to the reply thread")
		}
		if target.ExternalMessageID != "" {
			replyToExternalID = target.ExternalMessageID
			replyInThread = true
		}
	}
	room, err := insertQualityAgentRoomMessageTx(ctx, tx, &CreateQualityAgentRoomMessageInput{
		WorkspaceID:         workspaceID,
		ConversationID:      input.ConversationID,
		SenderKind:          storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT,
		SenderName:          senderName,
		Content:             content,
		Mentions:            &storepb.QualityAgentRoomMentionList{},
		Source:              "AGENT",
		ThreadRootMessageID: threadRootID,
	})
	if err != nil {
		return nil, err
	}
	processedVersion, err := upsertQualityAgentRoomCursorTx(ctx, tx, input.AgentID, input.ConversationID, room.RoomVersion)
	if err != nil {
		return nil, err
	}
	conversationValue := input.ConversationID
	roomValue := room.ID
	bindingValue := binding.ID
	var transcriptPtr *int64
	if input.TranscriptSessionID > 0 {
		key := input.IdempotencyKey
		if key == "" {
			key = fmt.Sprintf("room-reply:%d", room.ID)
		}
		roomMessageID := room.ID
		transcript, err := s.appendQualityAgentTranscriptTx(ctx, tx, &QualityAgentTranscriptMessage{
			SessionID:      input.TranscriptSessionID,
			WorkspaceID:    workspaceID,
			Wake:           input.TranscriptWake,
			Turn:           input.TranscriptTurn,
			Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
			Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
			Content:        content,
			Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_CONVERSATION,
			RoomMessageID:  &roomMessageID,
			IdempotencyKey: key,
		})
		if err != nil {
			return nil, err
		}
		transcriptValue := transcript.ID
		transcriptPtr = &transcriptValue
	}
	if err := insertQualityAgentOutboundTx(ctx, tx, &CreateQualityAgentOutboundMessageInput{
		ConversationID:        &conversationValue,
		TranscriptMessageID:   transcriptPtr,
		RoomMessageID:         &roomValue,
		ChannelID:             binding.ChannelID,
		ConversationBindingID: &bindingValue,
		ExternalChatID:        binding.ExternalChatID,
		ReplyToExternalID:     replyToExternalID,
		ReplyInThread:         replyInThread,
		Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT,
		Content:               content,
		IdempotencyKey:        fmt.Sprintf("room-reply:%d", room.ID),
	}); err != nil {
		return nil, err
	}
	for index, file := range files {
		if err := insertQualityAgentOutboundTx(ctx, tx, &CreateQualityAgentOutboundMessageInput{
			ConversationID:        &conversationValue,
			TranscriptMessageID:   transcriptPtr,
			ChannelID:             binding.ChannelID,
			ConversationBindingID: &bindingValue,
			ExternalChatID:        binding.ExternalChatID,
			ReplyToExternalID:     replyToExternalID,
			ReplyInThread:         replyInThread,
			Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_FILE,
			Content:               file.ResourceID,
			IdempotencyKey:        fmt.Sprintf("room-reply:%d:file:%d", room.ID, index),
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the room reply")
	}
	return &QualityAgentRoomReplyResult{
		CurrentVersion:   room.RoomVersion,
		ProcessedVersion: processedVersion,
		RoomMessage:      room,
	}, nil
}

// validateQualityAgentReplyFiles proves every file a group reply attaches is
// READY and belongs to the group's session, and locks the rows so the reclaimer
// cannot delete them before the reply's outbox rows commit. The files are not
// attached to the product transcript: the group room shows the reply text, and
// the Feishu file message is the delivery.
func validateQualityAgentReplyFiles(ctx context.Context, tx *sql.Tx, sessionID int64, files []*QualityAgentFile) ([]*QualityAgentFile, error) {
	if len(files) == 0 {
		return nil, nil
	}
	if sessionID <= 0 {
		return nil, common.Errorf(common.Invalid, "a group file reply needs the group session")
	}
	seen := make(map[int64]bool, len(files))
	cleaned := make([]*QualityAgentFile, 0, len(files))
	ids := make([]int64, 0, len(files))
	for _, file := range files {
		if file == nil || file.ID <= 0 || strings.TrimSpace(file.ResourceID) == "" {
			return nil, common.Errorf(common.Invalid, "a group reply file must name a stored file")
		}
		if seen[file.ID] {
			continue
		}
		seen[file.ID] = true
		cleaned = append(cleaned, file)
		ids = append(ids, file.ID)
	}
	if len(cleaned) > MaxQualityAgentMessageAttachments {
		return nil, common.Errorf(common.Invalid, "a group reply may carry at most %d files", MaxQualityAgentMessageAttachments)
	}
	if err := lockQualityAgentAttachments(ctx, tx, sessionID, ids); err != nil {
		return nil, err
	}
	return cleaned, nil
}

// listQualityAgentRoomMessagesAfterTx reads messages newer than a version inside
// the caller's transaction.
func listQualityAgentRoomMessagesAfterTx(ctx context.Context, tx *sql.Tx, conversationID, afterVersion int64, limit int) ([]*QualityAgentRoomMessage, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT `+qualityAgentRoomMessageColumns+`
		FROM quality_agent_room_message
		WHERE conversation_id = $1 AND room_version > $2
		ORDER BY room_version ASC LIMIT $3`, conversationID, afterVersion, limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the room messages")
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

// upsertQualityAgentRoomCursorTx advances one room cursor inside the caller's
// transaction.
func upsertQualityAgentRoomCursorTx(ctx context.Context, tx *sql.Tx, agentID, conversationID, processedVersion int64) (int64, error) {
	var result int64
	if err := tx.QueryRowContext(ctx, `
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
