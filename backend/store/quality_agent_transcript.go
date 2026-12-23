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

// QualityAgentTranscriptMessage is one append-only conversation entry of a session.
type QualityAgentTranscriptMessage struct {
	ID              int64
	SessionID       int64
	WorkspaceID     string
	Seq             int64
	Wake            int32
	Turn            int32
	Role            storepb.QualityAgentMessageRole
	Origin          storepb.QualityAgentMessageOrigin
	Content         string
	Reasoning       string
	ToolCalls       *storepb.QualityToolCallList
	ToolCallID      string
	ToolName        string
	Reference       string
	Tokens          int32
	Error           string
	Truncated       bool
	IdempotencyKey  string
	SenderSessionID *int64
	SenderName      string
	Intent          storepb.QualityAgentMessageIntent
	Audience        storepb.QualityAgentMessageAudience
	ReplyTo         string
	// RoomMessageID links an Owner-lane row to the room message it consumes or
	// produces. It is nil for rows without a room representation.
	RoomMessageID *int64
	// SenderExternalID is the platform identity of an external sender.
	SenderExternalID string
	// SenderPrincipalID is the product principal who spoke this owner-lane ASK or
	// CHANNEL row; nil for model/runner rows and rows recorded before the column.
	SenderPrincipalID *int32
	// Attachments are the files this row delivers, in render order. Only an
	// ASSISTANT/OWNER row may carry them; the append validates it.
	Attachments []*QualityAgentFile
	// Reports are the durable reports this row delivers, in render order. Only an
	// ASSISTANT/OWNER row may carry them, and the append re-reads each row.
	Reports   []*ReportMessage
	CreatedAt time.Time
}

const qualityAgentTranscriptColumns = `id, session_id, workspace_id, seq, wake, turn, role,
	origin, content, reasoning, tool_calls, tool_call_id, tool_name, reference, tokens, error,
	truncated, idempotency_key, sender_session_id, sender_name, intent, audience, reply_to,
	room_message_id, sender_external_id, sender_principal_id, created_at`

// GetQualityAgentTranscriptMessageByKey returns the row a retried write already
// appended. The API uses it to make an answer or dismissal idempotent before the
// ask's status guard would reject the retry. nil means the key has not been used.
func (s *Store) GetQualityAgentTranscriptMessageByKey(ctx context.Context, sessionID int64, idempotencyKey string) (*QualityAgentTranscriptMessage, error) {
	if sessionID == 0 || idempotencyKey == "" {
		return nil, nil
	}
	message, err := scanQualityAgentTranscript(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentTranscriptColumns+` FROM quality_agent_message
		 WHERE session_id = $1 AND idempotency_key = $2`, sessionID, idempotencyKey))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the idempotent session message")
	}
	return message, nil
}

// GetQualityAgentTranscriptMessageByID reads one transcript row by row id; nil
// means none.
func (s *Store) GetQualityAgentTranscriptMessageByID(ctx context.Context, id int64) (*QualityAgentTranscriptMessage, error) {
	if id <= 0 {
		return nil, nil
	}
	message, err := scanQualityAgentTranscript(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentTranscriptColumns+` FROM quality_agent_message WHERE id = $1`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the session message by id")
	}
	return message, nil
}

// GetQualityAgentTranscriptMessageByRoomMessageID resolves the transcript row
// that consumed or produced one room message; nil means the room row has no
// transcript link yet.
func (s *Store) GetQualityAgentTranscriptMessageByRoomMessageID(ctx context.Context, roomMessageID int64) (*QualityAgentTranscriptMessage, error) {
	if roomMessageID <= 0 {
		return nil, nil
	}
	message, err := scanQualityAgentTranscript(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentTranscriptColumns+` FROM quality_agent_message
		 WHERE room_message_id = $1 ORDER BY id LIMIT 1`, roomMessageID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the transcript row by room message")
	}
	return message, nil
}

// AppendQualityAgentTranscriptMessage appends one transcript entry. Appends to one
// session are serialized with the session row lock, so the runner and an API/event
// writer can race without allocating the same seq or losing a row to a unique
// violation. A retried idempotency key returns the existing row.
func (s *Store) AppendQualityAgentTranscriptMessage(ctx context.Context, input *QualityAgentTranscriptMessage) (*QualityAgentTranscriptMessage, error) {
	if input == nil || input.SessionID == 0 {
		return nil, common.Errorf(common.Invalid, "a session id is required")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the session message transaction")
	}
	defer func() { _ = tx.Rollback() }()
	message, err := s.appendQualityAgentTranscriptTx(ctx, tx, input)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the session message")
	}
	return message, nil
}

// appendQualityAgentTranscriptTx appends one row inside an existing transaction. The
// caller owns commit/rollback; the session row lock serializes seq allocation with
// every other writer of the same session.
func (s *Store) appendQualityAgentTranscriptTx(ctx context.Context, tx *sql.Tx, input *QualityAgentTranscriptMessage) (*QualityAgentTranscriptMessage, error) {
	if input == nil || input.SessionID == 0 {
		return nil, common.Errorf(common.Invalid, "a session id is required")
	}
	if input.ToolCalls == nil {
		input.ToolCalls = &storepb.QualityToolCallList{}
	}
	if input.Intent == storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_UNSPECIFIED {
		input.Intent = storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_MESSAGE
	}
	if input.Audience == storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_UNSPECIFIED {
		switch {
		case input.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER &&
			(input.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK ||
				input.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL):
			input.Audience = storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER
		case input.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT &&
			input.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_RUNNER:
			// Runner-written report-ready notes are owner-facing; model wakes set their
			// own audience explicitly so internal turns stay internal.
			input.Audience = storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER
		default:
			input.Audience = storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL
		}
	}
	toolCalls, err := protojson.Marshal(input.ToolCalls)
	if err != nil {
		return nil, err
	}
	var (
		sessionID      int64
		agentID        int64
		sessionRole    int16
		conversationID sql.NullInt64
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT id, agent_id, role, conversation_id FROM quality_agent_session WHERE id = $1 FOR UPDATE`,
		input.SessionID).Scan(&sessionID, &agentID, &sessionRole, &conversationID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the session no longer exists")
		}
		return nil, errors.Wrap(err, "failed to lock the session")
	}
	if input.IdempotencyKey != "" {
		existing, findErr := scanQualityAgentTranscript(tx.QueryRowContext(ctx,
			`SELECT `+qualityAgentTranscriptColumns+` FROM quality_agent_message
			 WHERE session_id = $1 AND idempotency_key = $2`, input.SessionID, input.IdempotencyKey))
		if findErr == nil {
			return existing, nil
		}
		if !errors.Is(findErr, sql.ErrNoRows) {
			return nil, errors.Wrap(findErr, "failed to read the existing session message")
		}
	}
	// Files are delivery, not conversation: only an owner-visible assistant row may
	// carry them, and the gate is here rather than only in the tool layer so a new
	// writer cannot bypass it. A retried key returned above before this point.
	attachments, err := validateQualityAgentAttachments(input.Role, input.Audience, input.Attachments)
	if err != nil {
		return nil, err
	}
	message, err := scanQualityAgentTranscript(tx.QueryRowContext(ctx, `
		INSERT INTO quality_agent_message
			(session_id, workspace_id, seq, wake, turn, role, origin, content, reasoning,
			 tool_calls, tool_call_id, tool_name, reference, tokens, error, truncated, idempotency_key,
			 sender_session_id, sender_name, intent, audience, reply_to,
			 room_message_id, sender_external_id, sender_principal_id)
		VALUES ($1, $2,
			(SELECT COALESCE(MAX(seq), 0) + 1 FROM quality_agent_message WHERE session_id = $1),
			$3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24)
		RETURNING `+qualityAgentTranscriptColumns,
		input.SessionID, input.WorkspaceID, input.Wake, input.Turn, int16(input.Role),
		int16(input.Origin), input.Content, input.Reasoning, toolCalls, input.ToolCallID,
		input.ToolName, input.Reference, input.Tokens, input.Error, input.Truncated,
		input.IdempotencyKey, input.SenderSessionID, input.SenderName,
		int16(input.Intent), int16(input.Audience), input.ReplyTo,
		input.RoomMessageID, input.SenderExternalID, input.SenderPrincipalID))
	if err != nil {
		return nil, errors.Wrap(err, "failed to append the session message")
	}
	if len(attachments) > 0 {
		// Same transaction as the message: a message that shows files and the join
		// rows that point at them can never commit apart.
		if err := appendQualityAgentMessageAttachmentsTx(ctx, tx, message.ID, input.SessionID, attachments); err != nil {
			return nil, err
		}
		message.Attachments = attachments
	}
	reports, err := validateQualityAgentMessageReports(ctx, tx, input, message)
	if err != nil {
		return nil, err
	}
	if len(reports) > 0 {
		if err := appendQualityAgentMessageReportsTx(ctx, tx, message.ID, reports); err != nil {
			return nil, err
		}
		message.Reports = reports
	}
	if err := s.afterQualityAgentTranscriptAppendTx(ctx, tx, agentID, sessionRole, conversationID, message); err != nil {
		return nil, err
	}
	return message, nil
}

// maxQualityAgentMessageReports bounds the reports one card may deliver. A
// message is a delivery, not a report library.
const maxQualityAgentMessageReports = 5

// validateQualityAgentMessageReports re-reads every report in the same
// transaction as the message: only an owner-visible assistant row may attach
// one, and each must be READY, not deleted, in the same workspace, and either
// published from this session or a system report for this workspace.
func validateQualityAgentMessageReports(ctx context.Context, tx *sql.Tx, input *QualityAgentTranscriptMessage, message *QualityAgentTranscriptMessage) ([]*ReportMessage, error) {
	if len(input.Reports) == 0 {
		return nil, nil
	}
	if input.Role != storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT ||
		input.Audience != storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER {
		return nil, common.Errorf(common.Invalid, "only an owner-visible assistant message may deliver a report")
	}
	if len(input.Reports) > maxQualityAgentMessageReports {
		return nil, common.Errorf(common.Invalid,
			"a message may deliver at most %d reports", maxQualityAgentMessageReports)
	}
	seen := make(map[int64]bool, len(input.Reports))
	out := make([]*ReportMessage, 0, len(input.Reports))
	for _, candidate := range input.Reports {
		if candidate == nil || candidate.ID <= 0 || seen[candidate.ID] {
			continue
		}
		seen[candidate.ID] = true
		row, err := scanReport(tx.QueryRowContext(ctx,
			`SELECT `+reportColumns+` FROM report WHERE id = $1`, candidate.ID))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, common.Errorf(common.NotFound, "the report does not exist")
			}
			return nil, errors.Wrap(err, "failed to read the message report")
		}
		if row.ReadyAt == nil || row.DeletedAt != nil || row.WorkspaceID != message.WorkspaceID {
			return nil, common.Errorf(common.Invalid, "the report is not deliverable")
		}
		if row.Source == ReportSourceAgent && row.SessionID != input.SessionID {
			return nil, common.Errorf(common.Invalid, "the report belongs to another session")
		}
		out = append(out, row)
	}
	return out, nil
}

// appendQualityAgentMessageReportsTx writes the message/report join rows in the
// message transaction, so a card and its reports can never commit apart.
func appendQualityAgentMessageReportsTx(ctx context.Context, tx *sql.Tx, messageID int64, reports []*ReportMessage) error {
	for ordinal, report := range reports {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO quality_agent_message_report (message_id, report_id, ordinal)
			VALUES ($1, $2, $3)`, messageID, report.ID, ordinal); err != nil {
			return errors.Wrap(err, "failed to append the message report")
		}
	}
	return nil
}

// QualityAgentDeferredOwnerUpdateKeyPrefix marks the runtime's own deferred owner
// update notice in a transcript. The notice is pending input for the wake that opens
// the quiet window, but it is not newly arrived work: the wake's release must not use
// it to schedule an immediate follow-up, or that wake consumes the notice before the
// window opens and the withheld conclusion has no wake left to publish it.
const QualityAgentDeferredOwnerUpdateKeyPrefix = "deferred-owner-update:"

// maxQualityAgentInputSeqAfterQuery reads the newest external input after a wake's
// consumed watermark, excluding the runtime's own deferred-publication notice: that
// notice is pending input for the wake that opens the window, not new work.
const maxQualityAgentInputSeqAfterQuery = `
		SELECT COALESCE(MAX(seq), 0) FROM quality_agent_message
		WHERE session_id = $1 AND seq > $2 AND role = $3 AND origin IN ($4, $5, $6, $7, $8)
			AND idempotency_key NOT LIKE $9`

// MaxQualityAgentInputSeqAfter is the highest seq of an external input (event, a
// person's question, or a message from the owner's external channel) after the
// given watermark. The runner compares it with the wake's consumed watermark to
// decide whether another wake is immediately due; transcript rows the engine
// writes (assistant, tool, engine) must never count, and neither must the
// runtime's own deferred-publication notice.
func (s *Store) MaxQualityAgentInputSeqAfter(ctx context.Context, sessionID int64, afterSeq int64) (int64, error) {
	var seq int64
	if err := s.GetDB().QueryRowContext(ctx, maxQualityAgentInputSeqAfterQuery,
		sessionID, afterSeq,
		int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_EVENT),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_NOTICE),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL),
		QualityAgentDeferredOwnerUpdateKeyPrefix+"%").Scan(&seq); err != nil {
		return 0, errors.Wrap(err, "failed to read the pending session inputs")
	}
	return seq, nil
}

// FindQualityAgentTranscriptMessage filters a transcript read.
type FindQualityAgentTranscriptMessage struct {
	SessionID int64
	// AfterSeq returns messages with seq greater than this; the polling watermark.
	AfterSeq int64
	// BeforeSeq returns messages with seq less than this; the stable older-page
	// anchor. It takes precedence over AfterSeq when both are set.
	BeforeSeq int64
	// ExcludeEngine drops engine notes, which are UI/runner bookkeeping and never part
	// of the model context.
	ExcludeEngine bool
	// Role, when set, keeps only messages of that role.
	Role *storepb.QualityAgentMessageRole
	// InputsOnly keeps only external inputs (a user message whose origin is an event or
	// a person's question). It is how the wake watermark and the pending list are read.
	InputsOnly bool
	// FrontOfficeOnly keeps the owner conversation product rows: an owner question
	// (user + ASK from the product or CHANNEL from an external channel) or an
	// assistant answer. It is applied in SQL so pagination and the after_seq
	// watermark count only visible rows.
	FrontOfficeOnly bool
	Limit           int
	Offset          int
	// NewestFirst returns the most recent page first; the caller reverses it when it
	// needs chronological order.
	NewestFirst bool
}

// ListQualityAgentTranscriptMessages lists one session's transcript.
func (s *Store) ListQualityAgentTranscriptMessages(ctx context.Context, find *FindQualityAgentTranscriptMessage) ([]*QualityAgentTranscriptMessage, error) {
	if find == nil || find.SessionID == 0 {
		return nil, common.Errorf(common.Invalid, "a session id is required")
	}
	where := "session_id = $1"
	args := []any{find.SessionID}
	if find.BeforeSeq > 0 {
		args = append(args, find.BeforeSeq)
		where += " AND seq < $2"
	} else {
		args = append(args, find.AfterSeq)
		where += " AND seq > $2"
	}
	if find.ExcludeEngine {
		args = append(args, int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE))
		where += ` AND role <> $` + strconv.Itoa(len(args))
	}
	if find.Role != nil {
		args = append(args, int16(*find.Role))
		where += ` AND role = $` + strconv.Itoa(len(args))
	}
	if find.InputsOnly {
		args = append(args, int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER))
		args = append(args, int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_EVENT))
		args = append(args, int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK))
		args = append(args, int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT))
		args = append(args, int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_NOTICE))
		args = append(args, int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL))
		where += ` AND role = $` + strconv.Itoa(len(args)-5) + ` AND origin IN ($` +
			strconv.Itoa(len(args)-4) + `, $` + strconv.Itoa(len(args)-3) + `, $` +
			strconv.Itoa(len(args)-2) + `, $` + strconv.Itoa(len(args)-1) + `, $` +
			strconv.Itoa(len(args)) + `)`
	}
	if find.FrontOfficeOnly {
		args = append(args, int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER))
		args = append(args, int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK))
		args = append(args, int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL))
		args = append(args, int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT))
		args = append(args, int16(storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER))
		ownerAudience := len(args)
		assistantRole := len(args) - 1
		channelOrigin := len(args) - 2
		askOrigin := len(args) - 3
		userRole := len(args) - 4
		args = append(args, int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE))
		engineRole := len(args)
		args = append(args, int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_NOTICE))
		noticeOrigin := len(args)
		where += ` AND ((role = $` + strconv.Itoa(userRole) + ` AND origin IN ($` +
			strconv.Itoa(askOrigin) + `, $` + strconv.Itoa(channelOrigin) + `)) OR (role = $` +
			strconv.Itoa(assistantRole) + ` AND audience = $` + strconv.Itoa(ownerAudience) +
			`) OR (role = $` + strconv.Itoa(engineRole) + ` AND origin = $` + strconv.Itoa(noticeOrigin) +
			` AND audience = $` + strconv.Itoa(ownerAudience) + `))`
	}
	limit := find.Limit
	if limit <= 0 {
		limit = 200
	}
	order := "seq ASC"
	if find.NewestFirst {
		order = "seq DESC"
	}
	args = append(args, limit)
	limitArg := "$" + strconv.Itoa(len(args))
	offset := ""
	if find.Offset > 0 {
		args = append(args, find.Offset)
		offset = " OFFSET $" + strconv.Itoa(len(args))
	}
	rows, err := s.GetDB().QueryContext(ctx, `SELECT `+qualityAgentTranscriptColumns+`
		FROM quality_agent_message WHERE `+where+`
		ORDER BY `+order+` LIMIT `+limitArg+offset, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the session messages")
	}
	defer rows.Close()
	var messages []*QualityAgentTranscriptMessage
	for rows.Next() {
		message, err := scanQualityAgentTranscript(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan a session message")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the session messages")
	}
	return messages, nil
}

// scanQualityAgentMessage reads one quality_agent_message row.
func scanQualityAgentTranscript(scanner rowScanner) (*QualityAgentTranscriptMessage, error) {
	var (
		message   QualityAgentTranscriptMessage
		role      int16
		origin    int16
		toolCalls []byte
		senderID  sql.NullInt64
		intent    int16
		audience  int16
		roomID    sql.NullInt64
		speakerID sql.NullInt32
	)
	if err := scanner.Scan(
		&message.ID, &message.SessionID, &message.WorkspaceID, &message.Seq, &message.Wake,
		&message.Turn, &role, &origin, &message.Content, &message.Reasoning, &toolCalls,
		&message.ToolCallID, &message.ToolName, &message.Reference, &message.Tokens,
		&message.Error, &message.Truncated, &message.IdempotencyKey, &senderID,
		&message.SenderName, &intent, &audience, &message.ReplyTo,
		&roomID, &message.SenderExternalID, &speakerID, &message.CreatedAt,
	); err != nil {
		return nil, err
	}
	message.Role = storepb.QualityAgentMessageRole(role)
	message.Origin = storepb.QualityAgentMessageOrigin(origin)
	message.Intent = storepb.QualityAgentMessageIntent(intent)
	message.Audience = storepb.QualityAgentMessageAudience(audience)
	if senderID.Valid {
		value := senderID.Int64
		message.SenderSessionID = &value
	}
	if roomID.Valid {
		value := roomID.Int64
		message.RoomMessageID = &value
	}
	if speakerID.Valid {
		value := speakerID.Int32
		message.SenderPrincipalID = &value
	}
	toolCallList := &storepb.QualityToolCallList{}
	if len(toolCalls) > 0 && string(toolCalls) != "{}" {
		if err := common.ProtojsonUnmarshaler.Unmarshal(toolCalls, toolCallList); err != nil {
			return nil, errors.Wrap(err, "failed to decode the message tool calls")
		}
	}
	message.ToolCalls = toolCallList
	return &message, nil
}

// UpdateQualityAgentSystemMessage replaces the stored system prompt for one
// session. The language contract is rendered at wake time, so an agent language
// change updates the existing row instead of appending a second system message.
func (s *Store) UpdateQualityAgentSystemMessage(ctx context.Context, sessionID int64, content string) (bool, error) {
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_message
		SET content = $2
		WHERE session_id = $1 AND role = $3`,
		sessionID, content, int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_SYSTEM))
	if err != nil {
		return false, errors.Wrap(err, "failed to update the session system message")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to read the updated system message count")
	}
	return affected > 0, nil
}

// latestQualityAgentOwnerChatMessageQuery reads the newest model-authored owner chat
// row of one session: a reply, an answer or an ask. A withdrawal notice and a
// published report are card state, and a runner note is not the model's chat, so none
// of them start the owner update window. The intent list names the chat intents a
// future writer may use rather than excluding NOTICE and REPORT, so a new
// card-state intent cannot silently start the window. The audience index
// (session_id, audience, seq) bounds the scan; the origin and intent filters are
// applied per row.
const latestQualityAgentOwnerChatMessageQuery = `
		SELECT created_at, idempotency_key FROM quality_agent_message
		WHERE session_id = $1 AND role = $2 AND audience = $3
			AND origin = $4 AND intent IN ($5, $6, $7)
		ORDER BY seq DESC LIMIT 1`

// LatestQualityAgentOwnerChatMessage reports when the session last published an owner
// chat message, and that row's idempotency key. ok is false when the conversation has
// never published one. The key lets a retried wake recognize the message it already
// landed instead of refusing its own row as a second publication.
func (s *Store) LatestQualityAgentOwnerChatMessage(ctx context.Context, sessionID int64) (time.Time, string, bool, error) {
	var at time.Time
	var key string
	err := s.GetDB().QueryRowContext(ctx, latestQualityAgentOwnerChatMessageQuery,
		sessionID,
		int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT),
		int16(storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL),
		int16(storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_MESSAGE),
		int16(storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_QUESTION),
		int16(storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER)).Scan(&at, &key)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, "", false, nil
	}
	if err != nil {
		return time.Time{}, "", false, errors.Wrap(err, "failed to read the last owner chat message")
	}
	return at, key, true, nil
}
