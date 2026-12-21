package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/lib/pq"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// QualityAgentAskKind is what the lead is telling the owner.
type QualityAgentAskKind int16

const (
	QualityAgentAskKindQuestion QualityAgentAskKind = 1
	QualityAgentAskKindAnomaly  QualityAgentAskKind = 2
	QualityAgentAskKindApproval QualityAgentAskKind = 3
)

// QualityAgentAskStatus is the ask's lifecycle.
type QualityAgentAskStatus int16

const (
	QualityAgentAskStatusOpen      QualityAgentAskStatus = 1
	QualityAgentAskStatusAnswered  QualityAgentAskStatus = 2
	QualityAgentAskStatusResolved  QualityAgentAskStatus = 3
	QualityAgentAskStatusDismissed QualityAgentAskStatus = 4
	QualityAgentAskStatusCancelled QualityAgentAskStatus = 5
)

// QualityAgentAskMessage is one owner-facing question from the lead. It can cover
// several requests through quality_agent_request.ask_id.
type QualityAgentAskMessage struct {
	ID                    int64
	ResourceID            string
	WorkspaceID           string
	AgentID               int64
	ConversationSessionID *int64
	Kind                  QualityAgentAskKind
	MessageSeq            int64
	Title                 string
	Question              string
	// Questions is the structured decision the ask puts to the owner. A legacy ask
	// has none and the text Question is the whole question.
	Questions []*storepb.QualityAgentAskQuestion
	// Answers is the owner's structured answer; empty until answered.
	Answers []*storepb.QualityAgentAskAnswer
	// TargetGUID is the target an approval ask is about; empty for an agent-level ask.
	TargetGUID string
	TargetType storepb.MetaType
	// DedupeKey keeps one active ask per (agent, key); empty means not deduped.
	DedupeKey        string
	Status           QualityAgentAskStatus
	AnsweredBy       *int32
	AnsweredAt       *time.Time
	AnswerMessageSeq int64
	ResolvedAt       *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

const qualityAgentAskColumns = `id, resource_id, workspace_id, agent_id,
	conversation_session_id, kind, message_seq, title, question, questions, answers,
	target_guid, target_type, dedupe_key, status, answered_by, answered_at,
	answer_message_seq, resolved_at, created_at, updated_at`

// CreateQualityAgentAsk inserts one owner-facing question.
func (s *Store) CreateQualityAgentAsk(ctx context.Context, message *QualityAgentAskMessage) (*QualityAgentAskMessage, error) {
	if message == nil || message.AgentID <= 0 || message.WorkspaceID == "" {
		return nil, common.Errorf(common.Invalid, "an ask needs an agent and a workspace")
	}
	if message.Kind == 0 {
		message.Kind = QualityAgentAskKindQuestion
	}
	if message.Status == 0 {
		message.Status = QualityAgentAskStatusOpen
	}
	now := time.Now().UTC()
	if message.CreatedAt.IsZero() {
		message.CreatedAt = now
	}
	if message.UpdatedAt.IsZero() {
		message.UpdatedAt = now
	}
	resourceID := message.ResourceID
	var err error
	if resourceID == "" {
		resourceID, err = common.RandomString(12)
		if err != nil {
			return nil, errors.Wrap(err, "failed to generate the ask id")
		}
	}
	questions, err := encodeQualityAgentAskQuestions(message.Questions)
	if err != nil {
		return nil, err
	}
	answers, err := encodeQualityAgentAskAnswers(message.Answers)
	if err != nil {
		return nil, err
	}
	created, err := scanQualityAgentAsk(s.GetDB().QueryRowContext(ctx, `
		INSERT INTO quality_agent_ask
			(resource_id, workspace_id, agent_id, conversation_session_id, kind, message_seq,
			 title, question, questions, answers, target_guid, target_type, dedupe_key, status,
			 created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		RETURNING `+qualityAgentAskColumns,
		resourceID, message.WorkspaceID, message.AgentID, message.ConversationSessionID,
		int16(message.Kind), message.MessageSeq, message.Title, message.Question,
		questions, answers, message.TargetGUID, int16(message.TargetType), message.DedupeKey,
		int16(message.Status), message.CreatedAt, message.UpdatedAt))
	if err != nil {
		return nil, errors.Wrap(err, "failed to create the quality agent ask")
	}
	return created, nil
}

func encodeQualityAgentAskQuestions(questions []*storepb.QualityAgentAskQuestion) ([]byte, error) {
	if questions == nil {
		questions = []*storepb.QualityAgentAskQuestion{}
	}
	encoded, err := protojson.Marshal(&storepb.QualityAgentAskQuestionList{Questions: questions})
	if err != nil {
		return nil, errors.Wrap(err, "failed to encode the ask questions")
	}
	return encoded, nil
}

func encodeQualityAgentAskAnswers(answers []*storepb.QualityAgentAskAnswer) ([]byte, error) {
	if answers == nil {
		answers = []*storepb.QualityAgentAskAnswer{}
	}
	encoded, err := protojson.Marshal(&storepb.QualityAgentAskAnswerList{Answers: answers})
	if err != nil {
		return nil, errors.Wrap(err, "failed to encode the ask answers")
	}
	return encoded, nil
}

// GetQualityAgentAskByResourceID reads one ask; nil means absent.
func (s *Store) GetQualityAgentAskByResourceID(ctx context.Context, resourceID string) (*QualityAgentAskMessage, error) {
	message, err := scanQualityAgentAsk(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentAskColumns+` FROM quality_agent_ask WHERE resource_id = $1`, resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the quality agent ask")
	}
	return message, nil
}

// GetOpenQualityAgentAskByMessageSeq resolves the open ask an owner-visible
// transcript row belongs to. It is how a quoted direct-message reply finds the
// question it answers. nil means the row is not an open ask.
func (s *Store) GetOpenQualityAgentAskByMessageSeq(ctx context.Context, sessionID, seq int64) (*QualityAgentAskMessage, error) {
	if sessionID <= 0 || seq <= 0 {
		return nil, nil
	}
	message, err := scanQualityAgentAsk(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentAskColumns+` FROM quality_agent_ask
		WHERE conversation_session_id = $1 AND message_seq = $2 AND status = $3
		ORDER BY id DESC LIMIT 1`,
		sessionID, seq, int16(QualityAgentAskStatusOpen)))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the ask by message seq")
	}
	return message, nil
}

// ListQualityAgentAsks lists an agent's asks, newest first.
func (s *Store) ListQualityAgentAsks(ctx context.Context, agentID int64, statuses []QualityAgentAskStatus, limit int) ([]*QualityAgentAskMessage, error) {
	return s.ListQualityAgentAsksPage(ctx, agentID, statuses, limit, 0)
}

// ListQualityAgentAsksPage lists one page of an agent's asks, newest first.
func (s *Store) ListQualityAgentAsksPage(ctx context.Context, agentID int64, statuses []QualityAgentAskStatus, limit, offset int) ([]*QualityAgentAskMessage, error) {
	if limit <= 0 || limit > 1001 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	query := `SELECT ` + qualityAgentAskColumns + ` FROM quality_agent_ask WHERE agent_id = $1`
	args := []any{agentID}
	if len(statuses) > 0 {
		values := make([]int16, 0, len(statuses))
		for _, status := range statuses {
			values = append(values, int16(status))
		}
		args = append(args, values)
		query += ` AND status = ANY($` + strconv.Itoa(len(args)) + `::int2[])`
	}
	args = append(args, limit, offset)
	query += ` ORDER BY created_at DESC, id DESC LIMIT $` + strconv.Itoa(len(args)-1) +
		` OFFSET $` + strconv.Itoa(len(args))
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent asks")
	}
	defer rows.Close()
	var messages []*QualityAgentAskMessage
	for rows.Next() {
		message, err := scanQualityAgentAsk(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan a quality agent ask")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the quality agent asks")
	}
	return messages, nil
}

// MarkQualityAgentAskAnswered records the owner's reply and returns the open ask.
func (s *Store) MarkQualityAgentAskAnswered(ctx context.Context, resourceID string, answeredBy int32, answerSeq int64, at time.Time) (*QualityAgentAskMessage, bool, error) {
	message, err := scanQualityAgentAsk(s.GetDB().QueryRowContext(ctx, `
		UPDATE quality_agent_ask
		SET status = $2, answered_by = $3, answered_at = $4, answer_message_seq = $5, updated_at = $4
		WHERE resource_id = $1 AND status = $6
		RETURNING `+qualityAgentAskColumns,
		resourceID, int16(QualityAgentAskStatusAnswered), answeredBy, at.UTC(), answerSeq,
		int16(QualityAgentAskStatusOpen)))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, errors.Wrap(err, "failed to mark the ask answered")
	}
	return message, true, nil
}

// ListQualityAgentAsksByIDs maps ask ids to rows, for rendering a request's ask link.
func (s *Store) ListQualityAgentAsksByIDs(ctx context.Context, ids []int64) (map[int64]*QualityAgentAskMessage, error) {
	asks := map[int64]*QualityAgentAskMessage{}
	if len(ids) == 0 {
		return asks, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, `SELECT `+qualityAgentAskColumns+` FROM quality_agent_ask WHERE id = ANY($1)`,
		pq.Array(ids))
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent asks by id")
	}
	defer rows.Close()
	for rows.Next() {
		ask, err := scanQualityAgentAsk(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan a quality agent ask")
		}
		asks[ask.ID] = ask
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the quality agent asks")
	}
	return asks, nil
}

// RefreshQualityAgentAskByDedupe rewrites an open ask's wording without notifying again.
// The approval queue changes as drafts are added or decided, and a stale "3 pending"
// would mislead the owner.
func (s *Store) RefreshQualityAgentAskByDedupe(ctx context.Context, agentID int64, dedupeKey, title, question string, at time.Time) (bool, error) {
	if agentID <= 0 || dedupeKey == "" {
		return false, nil
	}
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_ask
		SET title = $3, question = $4, updated_at = $5
		WHERE agent_id = $1 AND dedupe_key = $2 AND status = $6`,
		agentID, dedupeKey, title, question, at.UTC(),
		int16(QualityAgentAskStatusOpen))
	if err != nil {
		return false, errors.Wrap(err, "failed to refresh the open ask")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the refreshed asks")
	}
	return affected > 0, nil
}

// ProposalAskDedupeKey is the one key a target's approval ask uses. Creating and
// draining it must use the same value, or the ask can never close.
func ProposalAskDedupeKey(targetGUID string) string {
	return "proposal:" + targetGUID
}

// ResolveProposalAskIfDrained closes a target's approval ask only when it has no
// pending rule draft left. A single decided draft must not close a queue that still
// holds others; the old attention writer guarded this with the same NOT EXISTS.
func (s *Store) ResolveProposalAskIfDrained(ctx context.Context, agentID int64, targetGUID, dedupeKey string, at time.Time) (bool, error) {
	if agentID <= 0 || targetGUID == "" || dedupeKey == "" {
		return false, nil
	}
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_ask a
		SET status = $3, resolved_at = $4, updated_at = $4
		WHERE a.agent_id = $1 AND a.dedupe_key = $2 AND a.status IN ($5, $6)
		  AND NOT EXISTS (
			SELECT 1 FROM quality_suggestion s
			WHERE s.agent_id = $1 AND s.target_guid = $7
			  AND s.status = $8 AND s.kind = $9
		  )`,
		agentID, dedupeKey, int16(QualityAgentAskStatusResolved), at.UTC(),
		int16(QualityAgentAskStatusOpen), int16(QualityAgentAskStatusAnswered),
		targetGUID, int16(storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING),
		int16(storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT))
	if err != nil {
		return false, errors.Wrap(err, "failed to resolve a drained proposal ask")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the resolved proposal asks")
	}
	return affected > 0, nil
}

// DismissQualityAgentAskAtomic closes one open ask, appends the owner's dismissal and
// tells the subagents whose requests it closes, all in one transaction. A dismissal is
// not an answer: no request records a resolution and no subagent receives a decision
// it never got. The ask's status is the concurrency guard, so a second dismissal waits
// on the row lock and then fails instead of closing it twice.
func (s *Store) DismissQualityAgentAskAtomic(ctx context.Context, resourceID string, ownerMessage *QualityAgentTranscriptMessage, notices []*QualityAgentRequestDelivery, at time.Time) (*QualityAgentAskMessage, *QualityAgentTranscriptMessage, []*QualityAgentRequestMessage, error) {
	if resourceID == "" || ownerMessage == nil {
		return nil, nil, nil, common.Errorf(common.Invalid, "a dismissal needs an ask and a message")
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, nil, errors.Wrap(err, "failed to begin the ask dismissal")
	}
	defer func() { _ = tx.Rollback() }()
	locked, err := scanQualityAgentAsk(tx.QueryRowContext(ctx,
		`SELECT `+qualityAgentAskColumns+` FROM quality_agent_ask WHERE resource_id = $1 FOR UPDATE`,
		resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, nil, common.Errorf(common.NotFound, "the ask was not found")
		}
		return nil, nil, nil, errors.Wrap(err, "failed to lock the ask")
	}
	if locked.Status != QualityAgentAskStatusOpen {
		return nil, nil, nil, common.Errorf(common.Conflict, "the ask is no longer open")
	}
	if locked.ConversationSessionID == nil {
		return nil, nil, nil, common.Errorf(common.Invalid, "the ask has no conversation")
	}
	ownerMessage.SessionID = *locked.ConversationSessionID
	ownerMessage.WorkspaceID = locked.WorkspaceID
	createdMessage, err := s.appendQualityAgentTranscriptTx(ctx, tx, ownerMessage)
	if err != nil {
		return nil, nil, nil, err
	}
	dismissedAsk, err := scanQualityAgentAsk(tx.QueryRowContext(ctx, `
		UPDATE quality_agent_ask
		SET status = $2, resolved_at = $3, updated_at = $3
		WHERE id = $1 AND status = $4
		RETURNING `+qualityAgentAskColumns,
		locked.ID, int16(QualityAgentAskStatusDismissed), at.UTC(),
		int16(QualityAgentAskStatusOpen)))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, nil, common.Errorf(common.Conflict, "the ask is no longer open")
		}
		return nil, nil, nil, errors.Wrap(err, "failed to dismiss the ask")
	}
	byRequest := make(map[string]*QualityAgentRequestDelivery, len(notices))
	for _, notice := range notices {
		if notice != nil && notice.Request != nil {
			byRequest[notice.Request.ResourceID] = notice
		}
	}
	active, err := func() ([]*QualityAgentRequestMessage, error) {
		rows, queryErr := tx.QueryContext(ctx, `SELECT `+qualityAgentRequestColumns+`
			FROM quality_agent_request WHERE ask_id = $1 AND status IN ($2, $3) FOR UPDATE`,
			locked.ID, int16(QualityAgentRequestStatusOpen), int16(QualityAgentRequestStatusForwarded))
		if queryErr != nil {
			return nil, errors.Wrap(queryErr, "failed to read the ask's requests")
		}
		defer rows.Close()
		var requests []*QualityAgentRequestMessage
		for rows.Next() {
			request, scanErr := scanQualityAgentRequest(rows)
			if scanErr != nil {
				return nil, errors.Wrap(scanErr, "failed to scan an ask request")
			}
			requests = append(requests, request)
		}
		if err := rows.Err(); err != nil {
			return nil, errors.Wrap(err, "failed to iterate the ask's requests")
		}
		return requests, nil
	}()
	if err != nil {
		return nil, nil, nil, err
	}
	closed := make([]*QualityAgentRequestMessage, 0, len(active))
	for _, request := range active {
		dismissed, err := scanQualityAgentRequest(tx.QueryRowContext(ctx, `
			UPDATE quality_agent_request
			SET status = $2, resolved_at = $3, updated_at = $3
			WHERE id = $1 AND status IN ($4, $5)
			RETURNING `+qualityAgentRequestColumns,
			request.ID, int16(QualityAgentRequestStatusDismissed), at.UTC(),
			int16(QualityAgentRequestStatusOpen), int16(QualityAgentRequestStatusForwarded)))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return nil, nil, nil, errors.Wrap(err, "failed to dismiss an ask request")
		}
		notice := byRequest[request.ResourceID]
		if notice != nil && notice.Subagent != nil && notice.Message != nil {
			notice.Message.SessionID = notice.Subagent.ID
			notice.Message.WorkspaceID = notice.Subagent.WorkspaceID
			if _, err := s.appendQualityAgentTranscriptTx(ctx, tx, notice.Message); err != nil {
				return nil, nil, nil, err
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE quality_agent_session
				SET next_wake_at = LEAST(COALESCE(next_wake_at, $2), $2), updated_at = NOW()
				WHERE id = $1 AND archived_at IS NULL`, notice.Subagent.ID, at.UTC()); err != nil {
				return nil, nil, nil, errors.Wrap(err, "failed to wake the dismissed subagent")
			}
		}
		closed = append(closed, dismissed)
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, nil, errors.Wrap(err, "failed to commit the ask dismissal")
	}
	return dismissedAsk, createdMessage, closed, nil
}

// CancelQualityAgentAskAtomic withdraws an open question the lead no longer needs
// answered. The requests behind it are released back to OPEN for the lead to answer or
// forward into a new ask; they are not dismissed and no subagent notice is written,
// because the lead still owns the decision. The ask row is the concurrency guard: a
// question the owner already answered cannot be withdrawn.
func (s *Store) CancelQualityAgentAskAtomic(ctx context.Context, resourceID string, leadMessage *QualityAgentTranscriptMessage, at time.Time) (*QualityAgentAskMessage, *QualityAgentTranscriptMessage, int64, error) {
	if resourceID == "" || leadMessage == nil {
		return nil, nil, 0, common.Errorf(common.Invalid, "a cancellation needs an ask and a message")
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, 0, errors.Wrap(err, "failed to begin the ask cancellation")
	}
	defer func() { _ = tx.Rollback() }()
	locked, err := scanQualityAgentAsk(tx.QueryRowContext(ctx,
		`SELECT `+qualityAgentAskColumns+` FROM quality_agent_ask WHERE resource_id = $1 FOR UPDATE`,
		resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, 0, common.Errorf(common.NotFound, "the ask was not found")
		}
		return nil, nil, 0, errors.Wrap(err, "failed to lock the ask")
	}
	if locked.Status != QualityAgentAskStatusOpen {
		return nil, nil, 0, common.Errorf(common.Conflict, "the ask is no longer open")
	}
	if locked.ConversationSessionID == nil {
		return nil, nil, 0, common.Errorf(common.Invalid, "the ask has no conversation")
	}
	leadMessage.SessionID = *locked.ConversationSessionID
	leadMessage.WorkspaceID = locked.WorkspaceID
	createdMessage, err := s.appendQualityAgentTranscriptTx(ctx, tx, leadMessage)
	if err != nil {
		return nil, nil, 0, err
	}
	cancelled, err := scanQualityAgentAsk(tx.QueryRowContext(ctx, `
		UPDATE quality_agent_ask
		SET status = $2, resolved_at = $3, updated_at = $3
		WHERE id = $1 AND status = $4
		RETURNING `+qualityAgentAskColumns,
		locked.ID, int16(QualityAgentAskStatusCancelled), at.UTC(),
		int16(QualityAgentAskStatusOpen)))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, 0, common.Errorf(common.Conflict, "the ask is no longer open")
		}
		return nil, nil, 0, errors.Wrap(err, "failed to cancel the ask")
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_request
		SET status = $2, ask_id = NULL, forwarded_at = NULL, resolved_at = NULL,
			resolution = '', resolved_by = NULL, updated_at = $3
		WHERE ask_id = $1 AND status IN ($4, $5)`,
		locked.ID, int16(QualityAgentRequestStatusOpen), at.UTC(),
		int16(QualityAgentRequestStatusOpen), int16(QualityAgentRequestStatusForwarded))
	if err != nil {
		return nil, nil, 0, errors.Wrap(err, "failed to release the ask's requests")
	}
	released, err := result.RowsAffected()
	if err != nil {
		return nil, nil, 0, errors.Wrap(err, "failed to count the released requests")
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, 0, errors.Wrap(err, "failed to commit the ask cancellation")
	}
	return cancelled, createdMessage, released, nil
}

// ResolveQualityAgentAsk closes an ask once every request under it settled.
func (s *Store) ResolveQualityAgentAsk(ctx context.Context, resourceID string, status QualityAgentAskStatus, at time.Time) (bool, error) {
	if status != QualityAgentAskStatusResolved && status != QualityAgentAskStatusDismissed {
		return false, common.Errorf(common.Invalid, "an ask can only resolve or dismiss")
	}
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_ask SET status = $2, resolved_at = $3, updated_at = $3
		WHERE resource_id = $1 AND status IN ($4, $5)`,
		resourceID, int16(status), at.UTC(),
		int16(QualityAgentAskStatusOpen), int16(QualityAgentAskStatusAnswered))
	if err != nil {
		return false, errors.Wrap(err, "failed to resolve the ask")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the resolved asks")
	}
	return affected > 0, nil
}

func scanQualityAgentAsk(scanner rowScanner) (*QualityAgentAskMessage, error) {
	var (
		message      QualityAgentAskMessage
		kind         int16
		status       int16
		targetType   int16
		conversation sql.NullInt64
		answeredBy   sql.NullInt32
		answeredAt   sql.NullTime
		resolvedAt   sql.NullTime
		questions    []byte
		answers      []byte
	)
	err := scanner.Scan(
		&message.ID, &message.ResourceID, &message.WorkspaceID, &message.AgentID,
		&conversation, &kind, &message.MessageSeq, &message.Title, &message.Question,
		&questions, &answers, &message.TargetGUID, &targetType, &message.DedupeKey, &status,
		&answeredBy, &answeredAt, &message.AnswerMessageSeq, &resolvedAt,
		&message.CreatedAt, &message.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	message.Kind = QualityAgentAskKind(kind)
	message.Status = QualityAgentAskStatus(status)
	message.TargetType = storepb.MetaType(targetType)
	if len(questions) > 0 {
		decoded := &storepb.QualityAgentAskQuestionList{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(questions, decoded); err != nil {
			return nil, errors.Wrap(err, "failed to unmarshal the ask questions")
		}
		message.Questions = decoded.Questions
	}
	if len(answers) > 0 {
		decoded := &storepb.QualityAgentAskAnswerList{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(answers, decoded); err != nil {
			return nil, errors.Wrap(err, "failed to unmarshal the ask answers")
		}
		message.Answers = decoded.Answers
	}
	if conversation.Valid {
		value := conversation.Int64
		message.ConversationSessionID = &value
	}
	if answeredBy.Valid {
		value := answeredBy.Int32
		message.AnsweredBy = &value
	}
	if answeredAt.Valid {
		value := answeredAt.Time
		message.AnsweredAt = &value
	}
	if resolvedAt.Valid {
		value := resolvedAt.Time
		message.ResolvedAt = &value
	}
	return &message, nil
}

// CreateQualityAgentAskAtomic writes the owner-visible message, the ask and the
// request forwards in one transaction. A failure leaves no orphan message or ask.
func (s *Store) CreateQualityAgentAskAtomic(ctx context.Context, ask *QualityAgentAskMessage, lead *QualityAgentSessionMessage, message *QualityAgentTranscriptMessage, requests []*QualityAgentRequestMessage, at time.Time) (*QualityAgentAskMessage, error) {
	created, _, err := s.CreateQualityAgentAskDeduped(ctx, ask, lead, message, requests, at)
	return created, err
}

// CreateQualityAgentAskDeduped is CreateQualityAgentAskAtomic plus the created flag.
// When the ask carries a dedupe key and an open or answered ask already holds it, that
// row is returned and no second owner message is written.
func (s *Store) CreateQualityAgentAskDeduped(ctx context.Context, ask *QualityAgentAskMessage, lead *QualityAgentSessionMessage, message *QualityAgentTranscriptMessage, requests []*QualityAgentRequestMessage, at time.Time) (*QualityAgentAskMessage, bool, error) {
	if ask == nil || lead == nil || message == nil {
		return nil, false, common.Errorf(common.Invalid, "an ask needs a lead and a message")
	}
	if ask.AgentID <= 0 || ask.WorkspaceID == "" {
		return nil, false, common.Errorf(common.Invalid, "an ask needs an agent and a workspace")
	}
	if ask.Kind == 0 {
		ask.Kind = QualityAgentAskKindQuestion
	}
	if ask.Status == 0 {
		ask.Status = QualityAgentAskStatusOpen
	}
	if ask.ResourceID == "" {
		resourceID, err := common.RandomString(12)
		if err != nil {
			return nil, false, errors.Wrap(err, "failed to generate the ask id")
		}
		ask.ResourceID = resourceID
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	ask.CreatedAt = at
	ask.UpdatedAt = at
	ask.ConversationSessionID = &lead.ID

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to begin the ask transaction")
	}
	defer func() { _ = tx.Rollback() }()
	if ask.DedupeKey != "" {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`,
			fmt.Sprintf("quality-agent-ask:%d:%s", ask.AgentID, ask.DedupeKey)); err != nil {
			return nil, false, errors.Wrap(err, "failed to serialize the ask dedupe")
		}
		existing, findErr := scanQualityAgentAsk(tx.QueryRowContext(ctx,
			`SELECT `+qualityAgentAskColumns+` FROM quality_agent_ask
			 WHERE agent_id = $1 AND dedupe_key = $2 AND status = $3
			 ORDER BY id DESC LIMIT 1`,
			ask.AgentID, ask.DedupeKey, int16(QualityAgentAskStatusOpen)))
		if findErr == nil {
			if commitErr := tx.Commit(); commitErr != nil {
				return nil, false, errors.Wrap(commitErr, "failed to commit the duplicate ask")
			}
			return existing, false, nil
		}
		if !errors.Is(findErr, sql.ErrNoRows) {
			return nil, false, errors.Wrap(findErr, "failed to read the existing ask")
		}
		// An answered ask no longer owns the key. Close it before inserting the new
		// question so the owner does not see two cards for the same target.
		if _, err := tx.ExecContext(ctx, `
			UPDATE quality_agent_ask
			SET status = $3, resolved_at = $4, updated_at = $4
			WHERE agent_id = $1 AND dedupe_key = $2 AND status = $5`,
			ask.AgentID, ask.DedupeKey, int16(QualityAgentAskStatusResolved), at.UTC(),
			int16(QualityAgentAskStatusAnswered)); err != nil {
			return nil, false, errors.Wrap(err, "failed to close the answered ask")
		}
	}
	message.SessionID = lead.ID
	message.WorkspaceID = lead.WorkspaceID
	createdMessage, err := s.appendQualityAgentTranscriptTx(ctx, tx, message)
	if err != nil {
		return nil, false, err
	}
	ask.MessageSeq = createdMessage.Seq
	questions, err := encodeQualityAgentAskQuestions(ask.Questions)
	if err != nil {
		return nil, false, err
	}
	answers, err := encodeQualityAgentAskAnswers(ask.Answers)
	if err != nil {
		return nil, false, err
	}
	created, err := scanQualityAgentAsk(tx.QueryRowContext(ctx, `
		INSERT INTO quality_agent_ask
			(resource_id, workspace_id, agent_id, conversation_session_id, kind, message_seq,
			 title, question, questions, answers, target_guid, target_type, dedupe_key, status,
			 created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		RETURNING `+qualityAgentAskColumns,
		ask.ResourceID, ask.WorkspaceID, ask.AgentID, ask.ConversationSessionID,
		int16(ask.Kind), ask.MessageSeq, ask.Title, ask.Question,
		questions, answers, ask.TargetGUID, int16(ask.TargetType), ask.DedupeKey,
		int16(ask.Status), ask.CreatedAt, ask.UpdatedAt))
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to create the quality agent ask")
	}
	for _, request := range requests {
		result, updateErr := tx.ExecContext(ctx, `
			UPDATE quality_agent_request
			SET status = $2, ask_id = $3, forwarded_at = COALESCE(forwarded_at, $4), updated_at = $4
			WHERE resource_id = $1 AND status IN ($5, $6)`,
			request.ResourceID, int16(QualityAgentRequestStatusForwarded), created.ID, at.UTC(),
			int16(QualityAgentRequestStatusOpen), int16(QualityAgentRequestStatusForwarded))
		if updateErr != nil {
			return nil, false, errors.Wrap(updateErr, "failed to forward a quality agent request")
		}
		if affected, rowsErr := result.RowsAffected(); rowsErr != nil {
			return nil, false, errors.Wrap(rowsErr, "failed to count the forwarded request")
		} else if affected == 0 {
			return nil, false, common.Errorf(common.Conflict, "request %s moved on before it could be forwarded", request.ResourceID)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, errors.Wrap(err, "failed to commit the ask")
	}
	return created, true, nil
}

// QualityAgentRequestDelivery is one request's share of an ask answer: the request to
// mark answered, the subagent that raised it, and the answer message to append. A
// delivery with no subagent still closes the request; it just cannot be told.
type QualityAgentRequestDelivery struct {
	Request    *QualityAgentRequestMessage
	Subagent   *QualityAgentSessionMessage
	Message    *QualityAgentTranscriptMessage
	Resolution string
}

// AnswerQualityAgentAskAtomic answers one open ask and delivers the answer to the
// requests behind it in one transaction. The ask's status is the concurrency guard:
// a second answer waits on the row lock and then fails instead of answering twice.
func (s *Store) AnswerQualityAgentAskAtomic(ctx context.Context, resourceID string, answers []*storepb.QualityAgentAskAnswer, answeredBy int32, leadMessage *QualityAgentTranscriptMessage, deliveries []*QualityAgentRequestDelivery, at time.Time) (*QualityAgentAskMessage, *QualityAgentTranscriptMessage, []*QualityAgentRequestMessage, error) {
	if resourceID == "" || leadMessage == nil {
		return nil, nil, nil, common.Errorf(common.Invalid, "an answer needs an ask and a message")
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	encodedAnswers, err := encodeQualityAgentAskAnswers(answers)
	if err != nil {
		return nil, nil, nil, err
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, nil, errors.Wrap(err, "failed to begin the ask answer transaction")
	}
	defer func() { _ = tx.Rollback() }()
	locked, err := scanQualityAgentAsk(tx.QueryRowContext(ctx,
		`SELECT `+qualityAgentAskColumns+` FROM quality_agent_ask WHERE resource_id = $1 FOR UPDATE`,
		resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, nil, common.Errorf(common.NotFound, "the ask was not found")
		}
		return nil, nil, nil, errors.Wrap(err, "failed to lock the ask")
	}
	if locked.Status != QualityAgentAskStatusOpen {
		return nil, nil, nil, common.Errorf(common.Conflict, "the ask is no longer open")
	}
	if locked.ConversationSessionID == nil {
		return nil, nil, nil, common.Errorf(common.Invalid, "the ask has no conversation")
	}
	leadMessage.SessionID = *locked.ConversationSessionID
	leadMessage.WorkspaceID = locked.WorkspaceID
	createdMessage, err := s.appendQualityAgentTranscriptTx(ctx, tx, leadMessage)
	if err != nil {
		return nil, nil, nil, err
	}
	updated, err := scanQualityAgentAsk(tx.QueryRowContext(ctx, `
		UPDATE quality_agent_ask
		SET status = $2, answers = $3, answered_by = $4, answered_at = $5,
			answer_message_seq = $6, updated_at = $5
		WHERE id = $1 AND status = $7
		RETURNING `+qualityAgentAskColumns,
		locked.ID, int16(QualityAgentAskStatusAnswered), encodedAnswers, answeredBy,
		at.UTC(), createdMessage.Seq, int16(QualityAgentAskStatusOpen)))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, nil, common.Errorf(common.Conflict, "the ask is no longer open")
		}
		return nil, nil, nil, errors.Wrap(err, "failed to mark the ask answered")
	}
	answered := make([]*QualityAgentRequestMessage, 0, len(deliveries))
	for _, delivery := range deliveries {
		if delivery == nil || delivery.Request == nil {
			continue
		}
		resolution := delivery.Resolution
		if resolution == "" {
			resolution = "answered"
		}
		request, err := scanQualityAgentRequest(tx.QueryRowContext(ctx, `
			UPDATE quality_agent_request
			SET status = $2, resolution = $3, resolved_by = $4, updated_at = $5
			WHERE id = $1 AND status IN ($6, $7)
			RETURNING `+qualityAgentRequestColumns,
			delivery.Request.ID, int16(QualityAgentRequestStatusAnswered), resolution,
			answeredBy, at.UTC(), int16(QualityAgentRequestStatusOpen),
			int16(QualityAgentRequestStatusForwarded)))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				// The lead already answered or closed it; the owner's answer must not
				// reopen a settled request.
				continue
			}
			return nil, nil, nil, errors.Wrap(err, "failed to answer a quality agent request")
		}
		if delivery.Subagent != nil && delivery.Message != nil {
			delivery.Message.SessionID = delivery.Subagent.ID
			delivery.Message.WorkspaceID = delivery.Subagent.WorkspaceID
			if _, err := s.appendQualityAgentTranscriptTx(ctx, tx, delivery.Message); err != nil {
				return nil, nil, nil, err
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE quality_agent_session
				SET next_wake_at = LEAST(COALESCE(next_wake_at, $2), $2), updated_at = NOW()
				WHERE id = $1 AND archived_at IS NULL`, delivery.Subagent.ID, at.UTC()); err != nil {
				return nil, nil, nil, errors.Wrap(err, "failed to wake the answered subagent")
			}
		}
		answered = append(answered, request)
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, nil, errors.Wrap(err, "failed to commit the ask answer")
	}
	if _, err := s.ResolveQualityAgentAskIfDrained(ctx, updated.ID, at); err != nil {
		// The answer was committed and delivered; failing the call now would make the
		// owner retry an already-answered question. The ask can still be resolved by
		// the next request transition.
		slog.Warn("failed to resolve a drained ask after its answer",
			slog.String("ask", updated.ResourceID), slog.Any("error", err))
	}
	return updated, createdMessage, answered, nil
}

// ResolveQualityAgentAskIfDrained closes an ask once no active request points at it.
func (s *Store) ResolveQualityAgentAskIfDrained(ctx context.Context, askID int64, at time.Time) (bool, error) {
	if askID <= 0 {
		return false, nil
	}
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_ask
		SET status = $2, resolved_at = $3, updated_at = $3
		WHERE id = $1 AND status IN ($4, $5)
		  AND NOT EXISTS (
			SELECT 1 FROM quality_agent_request
			WHERE ask_id = $1 AND status IN ($6, $7)
		  )`,
		askID, int16(QualityAgentAskStatusResolved), at.UTC(),
		int16(QualityAgentAskStatusOpen), int16(QualityAgentAskStatusAnswered),
		int16(QualityAgentRequestStatusOpen), int16(QualityAgentRequestStatusForwarded))
	if err != nil {
		return false, errors.Wrap(err, "failed to resolve the drained ask")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the drained asks")
	}
	return affected > 0, nil
}

// ResolveDrainedQualityAgentAsks closes every ask of an agent whose requests are all
// closed. Case transitions and answers call it after changing request state.
func (s *Store) ResolveDrainedQualityAgentAsks(ctx context.Context, agentID int64, at time.Time) (int64, error) {
	if agentID <= 0 {
		return 0, nil
	}
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_ask a
		SET status = $2, resolved_at = $3, updated_at = $3
		WHERE a.agent_id = $1 AND a.status IN ($4, $5)
		  -- Only a request-backed ask can drain. An anomaly or approval ask has no
		  -- requests at all, and an unrelated case ending must not close it.
		  AND EXISTS (
			SELECT 1 FROM quality_agent_request owned WHERE owned.ask_id = a.id
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM quality_agent_request r
			WHERE r.ask_id = a.id AND r.status IN ($6, $7)
		  )`,
		agentID, int16(QualityAgentAskStatusResolved), at.UTC(),
		int16(QualityAgentAskStatusOpen), int16(QualityAgentAskStatusAnswered),
		int16(QualityAgentRequestStatusOpen), int16(QualityAgentRequestStatusForwarded))
	if err != nil {
		return 0, errors.Wrap(err, "failed to resolve drained asks")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, errors.Wrap(err, "failed to count drained asks")
	}
	return affected, nil
}
