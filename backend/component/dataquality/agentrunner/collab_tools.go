package agentrunner

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// lastResourceID returns the last path segment of a resource name, or the value
// itself when it is already a bare id. Room and message references accept both
// forms so a schema-obedient model can pass the full name the batch printed.
func lastResourceID(value string) string {
	value = strings.TrimSpace(value)
	if index := strings.LastIndex(value, "/"); index >= 0 {
		return value[index+1:]
	}
	return value
}

// collabLimit resolves a room-history page size: the default when unset and the
// hard bound when oversized.
func collabLimit(requested int) int {
	switch {
	case requested <= 0:
		return collabToolDefaultLimit
	case requested > collabToolLimit:
		return collabToolLimit
	default:
		return requested
	}
}

// collabRoom resolves a room reference (a full resource name or a bare id) to a
// room of the session's agent that still has an active group binding. A room of
// another agent or workspace, an archived room or a revoked binding is not
// found: the group lane only touches the rooms its own agent is bound to.
func (e *Engine) collabRoom(ctx context.Context, session *store.QualityAgentSessionMessage, reference string) (*store.QualityAgentConversationMessage, *store.QualityAgentGroupBindingMessage, error) {
	roomID := lastResourceID(reference)
	if roomID == "" {
		return nil, nil, errors.New("a room is required: pass the room resource name or its id")
	}
	room, err := e.store.GetQualityAgentConversationByResourceID(ctx, roomID)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to read the room")
	}
	if room == nil || room.AgentID != session.AgentID || room.WorkspaceID != session.WorkspaceID ||
		room.Kind != storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP || room.ArchivedAt != nil {
		return nil, nil, common.Errorf(common.NotFound, "room %q is not a bound group room of this agent", reference)
	}
	binding, err := e.store.GetQualityAgentActiveGroupBindingByConversation(ctx, room.ID)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to read the room's binding")
	}
	if binding == nil {
		return nil, nil, common.Errorf(common.NotFound, "room %q has no active group binding", reference)
	}
	return room, binding, nil
}

// collabMessage resolves one room message reference (a full roomMessage
// resource name or a bare id) inside a room.
func (e *Engine) collabMessage(ctx context.Context, room *store.QualityAgentConversationMessage, reference string) (*store.QualityAgentRoomMessage, error) {
	messageID := lastResourceID(reference)
	if messageID == "" {
		return nil, errors.New("a message is required: pass the roomMessage resource name or its id")
	}
	message, err := e.store.GetQualityAgentRoomMessageByResourceID(ctx, room.ID, messageID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the room message")
	}
	if message == nil || message.ConversationID != room.ID {
		return nil, common.Errorf(common.NotFound, "message %q was not found in this room", reference)
	}
	return message, nil
}

// collabThreadRoot resolves a thread root reference in one room and returns the
// canonical root row. A reply's reference resolves to its thread's root.
func (e *Engine) collabThreadRoot(ctx context.Context, room *store.QualityAgentConversationMessage, reference string) (*store.QualityAgentRoomMessage, error) {
	message, err := e.collabMessage(ctx, room, reference)
	if err != nil {
		return nil, err
	}
	if message.ThreadRootMessageID == nil || *message.ThreadRootMessageID == message.ID {
		return message, nil
	}
	root, err := e.store.GetQualityAgentRoomMessageByID(ctx, *message.ThreadRootMessageID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the thread root")
	}
	if root == nil || root.ConversationID != room.ID {
		return nil, common.Errorf(common.NotFound, "the thread root of %q was not found in this room", reference)
	}
	return root, nil
}

// collabMessageRows projects room messages for a tool result. The keys stay
// stable across batches and tool results; optional keys are omitted. Sender
// names are refreshed from the current product principal and the owner mark is
// computed for this read, never cached on the room.
func (e *Engine) collabMessageRows(ctx context.Context, agent *store.QualityAgentMessage, roomName string, messages []*store.QualityAgentRoomMessage) ([]map[string]any, error) {
	rootNames := map[int64]string{}
	speakers, err := e.resolveCollabSpeakers(ctx, agent, messages)
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		if message == nil {
			continue
		}
		kind, senderName, fromOwner := speakers.view(message)
		row := map[string]any{
			"message":     collabRoomMessageName(roomName, message.ResourceID),
			"version":     message.RoomVersion,
			"sender_kind": kind,
			"content":     truncateRunes(message.Content, collabToolContentRunes),
		}
		if senderName = strings.TrimSpace(senderName); senderName != "" {
			row["sender_name"] = senderName
		}
		if fromOwner {
			row["from_agent_owner"] = true
		}
		if message.MentionedBot {
			row["mentioned_bot"] = true
		}
		if message.ThreadRootMessageID != nil {
			rootName, resolved := rootNames[*message.ThreadRootMessageID]
			if !resolved {
				root, err := e.store.GetQualityAgentRoomMessageByID(ctx, *message.ThreadRootMessageID)
				if err != nil {
					return nil, errors.Wrap(err, "failed to read a message's thread root")
				}
				if root != nil {
					rootName = collabRoomMessageName(roomName, root.ResourceID)
				}
				rootNames[*message.ThreadRootMessageID] = rootName
			}
			if rootName != "" {
				row["thread_root"] = rootName
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// encodeCollabRows renders a fixed envelope with a row list, dropping whole
// trailing rows until the JSON fits the tool result budget so the model never
// receives a truncated document. moreKey, when non-empty, is set to true when
// rows were dropped, so the model knows to read on.
func encodeCollabRows(payload map[string]any, rowsKey, moreKey string, rows []map[string]any) (string, error) {
	for {
		payload[rowsKey] = rows
		encoded, err := marshalJSON(payload)
		if err != nil {
			return "", err
		}
		if len(encoded) <= maxCollabResultBytes || len(rows) == 0 {
			return encoded, nil
		}
		rows = rows[:len(rows)-1]
		payload["truncated"] = true
		if moreKey != "" {
			payload[moreKey] = true
		}
	}
}

// readCollabRoomMessages is read_room_messages: one page of a bound group
// room's history.
func (e *Engine) readCollabRoomMessages(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, arguments string) (string, error) {
	var input struct {
		Room          string `json:"room"`
		AfterVersion  int64  `json:"after_version"`
		BeforeVersion int64  `json:"before_version"`
		Limit         int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid read_room_messages arguments")
	}
	if input.AfterVersion < 0 {
		input.AfterVersion = 0
	}
	if input.BeforeVersion < 0 {
		input.BeforeVersion = 0
	}
	if input.AfterVersion > 0 && input.BeforeVersion > 0 {
		return "", errors.New("after_version and before_version are mutually exclusive")
	}
	limit := collabLimit(input.Limit)
	room, binding, err := e.collabRoom(ctx, session, input.Room)
	if err != nil {
		return "", err
	}
	roomName := collabRoomNameFor(collabAgentName(session.WorkspaceID, agent), room)
	find := &store.FindQualityAgentRoomMessage{ConversationID: room.ID, Limit: limit + 1}
	switch {
	case input.AfterVersion > 0:
		find.AfterVersion = input.AfterVersion
	case input.BeforeVersion > 0:
		find.BeforeVersion = input.BeforeVersion
		find.NewestFirst = true
	default:
		// No watermark means the newest page, which is what a fresh wake reads.
		find.NewestFirst = true
	}
	messages, err := e.store.ListQualityAgentRoomMessages(ctx, find)
	if err != nil {
		return "", errors.Wrap(err, "failed to read the room messages")
	}
	hasMore := len(messages) > limit
	if hasMore {
		messages = messages[:limit]
	}
	if find.NewestFirst {
		slices.Reverse(messages)
	}
	processed, found, err := e.store.GetQualityAgentRoomCursor(ctx, session.AgentID, room.ID)
	if err != nil {
		return "", errors.Wrap(err, "failed to read the room cursor")
	}
	if !found {
		// No cursor row means the agent starts caught up to the room's creation.
		processed = room.Version
	}
	rows, err := e.collabMessageRows(ctx, agent, roomName, messages)
	if err != nil {
		return "", err
	}
	payload := map[string]any{
		"room":              roomName,
		"title":             collabRoomTitle(room, binding),
		"policy":            collabBindingPolicyLabel(binding.Policy),
		"wake_policy":       collabWakePolicyLabel(binding.WakePolicy),
		"allow_guests":      binding.AllowGuests,
		"room_version":      room.Version,
		"processed_version": processed,
		"has_more":          hasMore,
	}
	return encodeCollabRows(payload, "messages", "has_more", rows)
}

// listCollabSubscribedThreads is list_subscribed_threads: the agent's
// subscribed threads with unread replies.
func (e *Engine) listCollabSubscribedThreads(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage) (string, error) {
	includeGuests, err := e.collabIncludeGuests(ctx)
	if err != nil {
		return "", err
	}
	updates, err := e.store.ListQualityAgentGroupThreadUpdates(ctx, session.AgentID, includeGuests)
	if err != nil {
		return "", errors.Wrap(err, "failed to read the subscribed threads")
	}
	agentName := collabAgentName(session.WorkspaceID, agent)
	rows := make([]map[string]any, 0, len(updates))
	for _, update := range updates {
		if update == nil {
			continue
		}
		room, convErr := e.store.GetQualityAgentConversationByID(ctx, update.ConversationID)
		if convErr != nil {
			return "", errors.Wrap(convErr, "failed to read a subscribed thread's room")
		}
		if room == nil {
			continue
		}
		roomName := collabRoomNameFor(agentName, room)
		row := map[string]any{
			"room":              roomName,
			"title":             collabRoomTitle(room, nil),
			"new_replies":       update.NewReplyCount,
			"processed_version": update.ProcessedVersion,
			"latest_version":    update.LatestVersion,
		}
		root, rootErr := e.store.GetQualityAgentRoomMessageByID(ctx, update.ThreadRootMessageID)
		if rootErr != nil {
			return "", errors.Wrap(rootErr, "failed to read a subscribed thread's root")
		}
		if root != nil {
			row["thread_root"] = collabRoomMessageName(roomName, root.ResourceID)
		}
		rows = append(rows, row)
	}
	return encodeCollabRows(map[string]any{}, "threads", "", rows)
}

// readCollabThreadMessages is read_thread_messages: one thread's root and
// replies in a bound group room.
func (e *Engine) readCollabThreadMessages(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, arguments string) (string, error) {
	var input struct {
		Room         string `json:"room"`
		ThreadRoot   string `json:"thread_root"`
		AfterVersion int64  `json:"after_version"`
		Limit        int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid read_thread_messages arguments")
	}
	if strings.TrimSpace(input.ThreadRoot) == "" {
		return "", errors.New("read_thread_messages needs thread_root: pass the thread root message resource name or id")
	}
	if input.AfterVersion < 0 {
		input.AfterVersion = 0
	}
	limit := collabLimit(input.Limit)
	room, binding, err := e.collabRoom(ctx, session, input.Room)
	if err != nil {
		return "", err
	}
	root, err := e.collabThreadRoot(ctx, room, input.ThreadRoot)
	if err != nil {
		return "", err
	}
	subscribed, err := e.store.IsQualityAgentThreadParticipant(ctx, room.ID, root.ID, session.AgentID)
	if err != nil {
		return "", errors.Wrap(err, "failed to read the thread subscription")
	}
	cursor, found, err := e.store.GetQualityAgentThreadProcessedVersion(ctx, room.ID, root.ID, session.AgentID)
	if err != nil {
		return "", errors.Wrap(err, "failed to read the thread cursor")
	}
	if !found {
		cursor = 0
	}
	messages, err := e.store.ListQualityAgentThreadMessages(ctx, room.ID, root.ID, input.AfterVersion, limit+1)
	if err != nil {
		return "", errors.Wrap(err, "failed to read the thread messages")
	}
	hasMore := len(messages) > limit
	if hasMore {
		messages = messages[:limit]
	}
	roomName := collabRoomNameFor(collabAgentName(session.WorkspaceID, agent), room)
	rows, err := e.collabMessageRows(ctx, agent, roomName, messages)
	if err != nil {
		return "", err
	}
	payload := map[string]any{
		"room":              roomName,
		"title":             collabRoomTitle(room, binding),
		"thread_root":       collabRoomMessageName(roomName, root.ResourceID),
		"subscribed":        subscribed,
		"room_version":      room.Version,
		"processed_version": cursor,
		"has_more":          hasMore,
	}
	return encodeCollabRows(payload, "messages", "has_more", rows)
}

// replyCollabRoom is reply_room: the one write of the group lane. base_version
// is required; a stale version returns the newer messages instead of posting.
func (e *Engine) replyCollabRoom(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, arguments string, control *wakeControl) (string, error) {
	var input struct {
		Room        string          `json:"room"`
		Content     string          `json:"content"`
		BaseVersion int64           `json:"base_version"`
		ReplyTo     string          `json:"reply_to"`
		Files       []roomFileInput `json:"files"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid reply_room arguments")
	}
	content := strings.TrimSpace(input.Content)
	if content == "" {
		return "", errors.New("reply_room needs content")
	}
	if input.BaseVersion <= 0 {
		return "", errors.New("reply_room needs base_version: pass the room_version you read, or reply_room cannot detect newer messages")
	}
	room, binding, err := e.collabRoom(ctx, session, input.Room)
	if err != nil {
		return "", err
	}
	var replyToID *int64
	var (
		files       []*store.QualityAgentFile
		newUploads  int
		cleanupFile func()
	)
	if len(input.Files) > 0 {
		if strings.TrimSpace(input.ReplyTo) == "" {
			return "", common.Errorf(common.Invalid,
				"file replies need reply_to naming the linked workspace member's message that asked for them")
		}
		requestContext, resolveErr := e.resolveCollabMemberRequest(ctx, room, binding, input.ReplyTo)
		if resolveErr != nil {
			return "", resolveErr
		}
		replyToID = &requestContext.RequestMessage.ID
		if deliveryErr := e.checkCollabFileDelivery(agent, control); deliveryErr != nil {
			return "", deliveryErr
		}
		files, newUploads, cleanupFile, err = e.createRoomReplyFiles(ctx, session, room, input.Files, control)
		if err != nil {
			return "", err
		}
	} else if strings.TrimSpace(input.ReplyTo) != "" {
		target, targetErr := e.collabMessage(ctx, room, input.ReplyTo)
		if targetErr != nil {
			return "", targetErr
		}
		replyToID = &target.ID
	}
	var wake, turn int32
	if control != nil {
		wake, turn = control.wake, control.turn
	}
	senderName := "Agent"
	if agent != nil && strings.TrimSpace(agent.DisplayName) != "" {
		senderName = agent.DisplayName
	}
	result, err := e.store.ReplyQualityAgentRoom(ctx, &store.QualityAgentRoomReplyInput{
		AgentID:              session.AgentID,
		ConversationID:       room.ID,
		BaseVersion:          input.BaseVersion,
		ReplyToRoomMessageID: replyToID,
		Content:              content,
		TranscriptSessionID:  session.ID,
		TranscriptWake:       wake,
		TranscriptTurn:       turn,
		SenderName:           senderName,
		Files:                files,
	})
	if err != nil {
		if cleanupFile != nil {
			cleanupFile()
		}
		return "", err
	}
	if result == nil {
		if cleanupFile != nil {
			cleanupFile()
		}
		return "", errors.New("the room reply returned no result")
	}
	roomName := collabRoomNameFor(collabAgentName(session.WorkspaceID, agent), room)
	if result.Conflict {
		if cleanupFile != nil {
			cleanupFile()
		}
		rows, rowsErr := e.collabMessageRows(ctx, agent, roomName, result.NewMessages)
		if rowsErr != nil {
			return "", rowsErr
		}
		return encodeCollabRows(map[string]any{
			"posted":          false,
			"conflict":        true,
			"room":            roomName,
			"current_version": result.CurrentVersion,
		}, "new_messages", "has_more", rows)
	}
	if result.RoomMessage == nil {
		return "", errors.New("the room reply was committed without a room message")
	}
	if control != nil {
		control.uploads += newUploads
	}
	payload := map[string]any{
		"posted":            true,
		"room":              roomName,
		"message":           collabRoomMessageName(roomName, result.RoomMessage.ResourceID),
		"room_version":      result.CurrentVersion,
		"processed_version": result.ProcessedVersion,
	}
	if len(files) > 0 {
		payload["files"] = len(files)
	}
	if result.RoomMessage.ThreadRootMessageID != nil {
		root, rootErr := e.store.GetQualityAgentRoomMessageByID(ctx, *result.RoomMessage.ThreadRootMessageID)
		if rootErr != nil {
			return "", errors.Wrap(rootErr, "failed to read the reply's thread root")
		}
		if root != nil {
			payload["thread_root"] = collabRoomMessageName(roomName, root.ResourceID)
		}
	}
	return marshalJSON(payload)
}

// ackCollabRoom is ack_room: advance the room cursor, or report the pending
// subscribed threads that refuse the ack.
func (e *Engine) ackCollabRoom(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, arguments string) (string, error) {
	var input struct {
		Room             string `json:"room"`
		ProcessedVersion int64  `json:"processed_version"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid ack_room arguments")
	}
	if input.ProcessedVersion <= 0 {
		return "", errors.New("ack_room needs processed_version: pass the room_version you processed")
	}
	room, _, err := e.collabRoom(ctx, session, input.Room)
	if err != nil {
		return "", err
	}
	includeGuests, err := e.collabIncludeGuests(ctx)
	if err != nil {
		return "", err
	}
	result, err := e.store.AckQualityAgentRoom(ctx, session.AgentID, room.ID, input.ProcessedVersion, includeGuests)
	if err != nil {
		return "", err
	}
	if result == nil {
		return "", errors.New("the room ack returned no result")
	}
	roomName := collabRoomNameFor(collabAgentName(session.WorkspaceID, agent), room)
	if len(result.PendingThreads) > 0 {
		rows := make([]map[string]any, 0, len(result.PendingThreads))
		for _, pending := range result.PendingThreads {
			if pending == nil {
				continue
			}
			row := map[string]any{
				"room":              roomName,
				"new_replies":       pending.NewReplyCount,
				"processed_version": pending.ProcessedVersion,
				"latest_version":    pending.LatestVersion,
			}
			root, rootErr := e.store.GetQualityAgentRoomMessageByID(ctx, pending.ThreadRootMessageID)
			if rootErr != nil {
				return "", errors.Wrap(rootErr, "failed to read a pending thread's root")
			}
			if root != nil {
				row["thread_root"] = collabRoomMessageName(roomName, root.ResourceID)
			}
			rows = append(rows, row)
		}
		return marshalJSON(map[string]any{
			"acked":             false,
			"room":              roomName,
			"processed_version": result.ProcessedVersion,
			"message":           "ack_room was refused: read and ack every pending thread with ack_thread before acking the room",
			"pending_threads":   rows,
		})
	}
	return marshalJSON(map[string]any{
		"acked":             true,
		"room":              roomName,
		"processed_version": result.ProcessedVersion,
	})
}

// ackCollabThread is ack_thread: advance the per-thread cursor of a subscribed
// thread so its room can be acknowledged.
func (e *Engine) ackCollabThread(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, arguments string) (string, error) {
	var input struct {
		Room             string `json:"room"`
		ThreadRoot       string `json:"thread_root"`
		ProcessedVersion int64  `json:"processed_version"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid ack_thread arguments")
	}
	if strings.TrimSpace(input.ThreadRoot) == "" {
		return "", errors.New("ack_thread needs thread_root: pass the thread root message resource name or id")
	}
	if input.ProcessedVersion <= 0 {
		return "", errors.New("ack_thread needs processed_version: pass the thread's latest_version")
	}
	room, _, err := e.collabRoom(ctx, session, input.Room)
	if err != nil {
		return "", err
	}
	root, err := e.collabThreadRoot(ctx, room, input.ThreadRoot)
	if err != nil {
		return "", err
	}
	subscribed, err := e.store.IsQualityAgentThreadParticipant(ctx, room.ID, root.ID, session.AgentID)
	if err != nil {
		return "", errors.Wrap(err, "failed to read the thread subscription")
	}
	if !subscribed {
		return "", common.Errorf(common.NotFound,
			"the agent is not subscribed to thread %q; reply in it with reply_room to subscribe", input.ThreadRoot)
	}
	cursor, err := e.store.AckQualityAgentThread(ctx, session.AgentID, room.ID, root.ID, input.ProcessedVersion)
	if err != nil {
		return "", err
	}
	roomName := collabRoomNameFor(collabAgentName(session.WorkspaceID, agent), room)
	return marshalJSON(map[string]any{
		"acked":             true,
		"room":              roomName,
		"thread_root":       collabRoomMessageName(roomName, root.ResourceID),
		"processed_version": cursor,
	})
}
