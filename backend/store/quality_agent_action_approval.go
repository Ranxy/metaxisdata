package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

const qualityAgentActionApprovalColumns = `id, resource_id, workspace_id, agent_id, conversation_id,
	request_room_message_id, requester_principal_id, requester_name, approver_principal_id,
	action, plan, plan_hash, dedupe_key, summary, risk, status, revision,
	decided_by, decided_at, execution_started_at, executed_at, execution_result, error,
	status_reason, attempts, expires_at, created_at, updated_at`

// QualityAgentActionApprovalMessage is one row of
// quality_agent_action_approval: a frozen publish plan and its lifecycle.
type QualityAgentActionApprovalMessage struct {
	ID                   int64
	ResourceID           string
	WorkspaceID          string
	AgentID              int64
	ConversationID       int64
	RequestRoomMessageID *int64
	RequesterPrincipalID *int32
	RequesterName        string
	ApproverPrincipalID  *int32
	Action               storepb.QualityAgentActionKind
	Plan                 *storepb.QualityAgentActionPlan
	PlanHash             string
	DedupeKey            string
	Summary              string
	Risk                 string
	Status               storepb.QualityAgentActionApprovalStatus
	Revision             int32
	DecidedBy            *int32
	DecidedAt            *time.Time
	ExecutionStartedAt   *time.Time
	ExecutedAt           *time.Time
	ExecutionResult      *storepb.QualityAgentActionExecutionResult
	Error                string
	StatusReason         string
	Attempts             int32
	ExpiresAt            time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// CreateQualityAgentActionApprovalInput creates one pending approval. A repeated
// request with the same dedupe key returns the active row instead of a second
// approval.
type CreateQualityAgentActionApprovalInput struct {
	WorkspaceID          string
	AgentID              int64
	ConversationID       int64
	RequestRoomMessageID int64
	RequesterPrincipalID int32
	RequesterName        string
	Action               storepb.QualityAgentActionKind
	Plan                 *storepb.QualityAgentActionPlan
	PlanHash             string
	DedupeKey            string
	Summary              string
	Risk                 string
	GroupNotice          string
	ExpiresAt            time.Time
}

// FindQualityAgentActionApprovals filters the approval list.
type FindQualityAgentActionApprovals struct {
	AgentID        int64
	ConversationID *int64
	Statuses       []storepb.QualityAgentActionApprovalStatus
	Action         storepb.QualityAgentActionKind
	Limit          int
	Offset         int
}

// QualityAgentActionApprovalAuthority is the owner check a decision performs
// under the approval row lock. ActiveOwner is the current owner when that
// principal is an active member, and nil otherwise.
type QualityAgentActionApprovalAuthority struct {
	ActiveOwnerID int32
}

// DecideQualityAgentActionApprovalInput records one owner decision.
type DecideQualityAgentActionApprovalInput struct {
	AgentID             int64
	ResourceID          string
	Approve             bool
	DecidedBy           int32
	ExpectedRevision    int32
	AllowOwnerlessAdmin bool
	Now                 time.Time
}

// FinishQualityAgentActionApprovalInput completes one execution claim.
type FinishQualityAgentActionApprovalInput struct {
	ApprovalID   int64
	Status       storepb.QualityAgentActionApprovalStatus
	Result       *storepb.QualityAgentActionExecutionResult
	ErrorMessage string
	RoomContent  string
	Now          time.Time
}

// CreateQualityAgentActionApproval inserts a pending approval and posts the
// group's "waiting for the owner" notice in the same transaction. It returns the
// existing active row when the same frozen plan is requested again.
func (s *Store) CreateQualityAgentActionApproval(ctx context.Context, input *CreateQualityAgentActionApprovalInput) (*QualityAgentActionApprovalMessage, bool, error) {
	if input == nil || input.AgentID <= 0 || input.ConversationID <= 0 || input.WorkspaceID == "" {
		return nil, false, common.Errorf(common.Invalid, "an agent, conversation and workspace are required")
	}
	if !validQualityAgentActionKind(input.Action) {
		return nil, false, common.Errorf(common.Invalid, "unknown action approval kind")
	}
	planJSON, err := marshalQualityAgentActionPlan(input.Plan)
	if err != nil {
		return nil, false, err
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to generate the action approval id")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to begin the action approval transaction")
	}
	defer func() { _ = tx.Rollback() }()
	// Resolve the agent and the room under locks so a concurrent pause, owner
	// transfer or room downgrade either commits before this request (and is seen
	// here) or waits until after it (and its cancel update sees this row).
	var (
		agentState int16
		ownerID    sql.NullInt32
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT state, owner_principal_id FROM quality_agent WHERE id = $1 FOR UPDATE`,
		input.AgentID).Scan(&agentState, &ownerID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, common.Errorf(common.NotFound, "the quality agent was not found")
		}
		return nil, false, errors.Wrap(err, "failed to lock the action approval agent")
	}
	if QualityAgentState(agentState) != QualityAgentStateActive {
		return nil, false, common.Errorf(common.Conflict, "the quality agent is not active")
	}
	var approverID sql.NullInt32
	if ownerID.Valid && ownerID.Int32 > 0 {
		var active int
		if err := tx.QueryRowContext(ctx, `
			SELECT 1 FROM principal WHERE id = $1 AND deleted = FALSE AND type = 'END_USER'`,
			ownerID.Int32).Scan(&active); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, false, errors.Wrap(err, "failed to read the quality agent owner")
		} else if err == nil {
			approverID = ownerID
		}
	}
	var (
		bindingStatus, bindingPolicy int16
		conversationWorkspace        string
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT b.status, b.policy, c.workspace_id
		FROM quality_agent_conversation_binding b
		JOIN quality_agent_conversation c ON c.id = b.conversation_id
		WHERE b.conversation_id = $1 AND c.agent_id = $2 AND b.external_chat_type = 2
		ORDER BY b.id DESC LIMIT 1 FOR SHARE OF b`,
		input.ConversationID, input.AgentID).Scan(&bindingStatus, &bindingPolicy, &conversationWorkspace); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, common.Errorf(common.Conflict, "the group binding is no longer live")
		}
		return nil, false, errors.Wrap(err, "failed to lock the group binding")
	}
	if conversationWorkspace != input.WorkspaceID {
		return nil, false, common.Errorf(common.Invalid, "the group binding belongs to another workspace")
	}
	if storepb.QualityAgentConversationBindingStatus(bindingStatus) != storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE ||
		storepb.QualityAgentConversationBindingPolicy(bindingPolicy) != storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_COLLABORATE {
		return nil, false, common.Errorf(common.Conflict, "the group is no longer collaborating")
	}
	var requesterID sql.NullInt32
	if input.RequesterPrincipalID > 0 {
		requesterID = sql.NullInt32{Int32: input.RequesterPrincipalID, Valid: true}
	}
	var requestMessageID sql.NullInt64
	if input.RequestRoomMessageID > 0 {
		requestMessageID = sql.NullInt64{Int64: input.RequestRoomMessageID, Valid: true}
	}
	now := time.Now().UTC()
	created, scanErr := scanQualityAgentActionApproval(tx.QueryRowContext(ctx, `
		INSERT INTO quality_agent_action_approval
			(resource_id, workspace_id, agent_id, conversation_id, request_room_message_id,
			 requester_principal_id, requester_name, approver_principal_id, action, plan, plan_hash,
			 dedupe_key, summary, risk, status, revision, expires_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, 1, 1, $15, $16, $16)
		ON CONFLICT (agent_id, dedupe_key) WHERE dedupe_key <> '' AND status IN (1, 2, 3) DO NOTHING
		RETURNING `+qualityAgentActionApprovalColumns,
		resourceID, input.WorkspaceID, input.AgentID, input.ConversationID, requestMessageID,
		requesterID, truncateStoreText(input.RequesterName, 200), approverID,
		int16(input.Action), planJSON, input.PlanHash, input.DedupeKey,
		truncateStoreText(input.Summary, 1000), truncateStoreText(input.Risk, 1000),
		input.ExpiresAt.UTC(), now))
	if scanErr != nil && !errors.Is(scanErr, sql.ErrNoRows) {
		return nil, false, errors.Wrap(scanErr, "failed to create the action approval")
	}
	if scanErr != nil {
		existing, findErr := scanQualityAgentActionApproval(tx.QueryRowContext(ctx, `
			SELECT `+qualityAgentActionApprovalColumns+`
			FROM quality_agent_action_approval
			WHERE agent_id = $1 AND dedupe_key = $2 AND status IN (1, 2, 3)
			ORDER BY id DESC LIMIT 1 FOR UPDATE`, input.AgentID, input.DedupeKey))
		if findErr != nil {
			return nil, false, errors.Wrap(findErr, "failed to read the existing action approval")
		}
		if err := tx.Commit(); err != nil {
			return nil, false, errors.Wrap(err, "failed to commit the action approval transaction")
		}
		return existing, false, nil
	}
	if input.GroupNotice != "" {
		if _, err := s.appendQualityAgentActionApprovalGroupNoticeTx(ctx, tx, created, input.GroupNotice,
			"action-approval-request:"+created.ResourceID); err != nil {
			return nil, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, errors.Wrap(err, "failed to commit the action approval transaction")
	}
	return created, true, nil
}

// AppendQualityAgentActionApprovalOwnerNotice writes the non-model owner row
// that announces an approval request. It enters the owner room and product
// transcript but never model context and never the Feishu outbox: the approval
// card is the external copy.
func (s *Store) AppendQualityAgentActionApprovalOwnerNotice(ctx context.Context, workspaceID string, agentID int64, content, idempotencyKey string) error {
	if strings.TrimSpace(content) == "" || strings.TrimSpace(idempotencyKey) == "" {
		return common.Errorf(common.Invalid, "a notice and an idempotency key are required")
	}
	lead, err := s.EnsureQualityAgentConversation(ctx, workspaceID, agentID)
	if err != nil {
		return err
	}
	if lead == nil {
		return common.Errorf(common.NotFound, "the agent's owner conversation was not found")
	}
	_, err = s.AppendQualityAgentTranscriptMessage(ctx, &QualityAgentTranscriptMessage{
		SessionID:      lead.ID,
		WorkspaceID:    workspaceID,
		Wake:           lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_NOTICE,
		Content:        content,
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_NOTICE,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: idempotencyKey,
	})
	return err
}

// GetQualityAgentActionApproval reads one approval by agent and resource id.
func (s *Store) GetQualityAgentActionApproval(ctx context.Context, agentID int64, resourceID string) (*QualityAgentActionApprovalMessage, error) {
	message, err := scanQualityAgentActionApproval(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentActionApprovalColumns+`
		FROM quality_agent_action_approval
		WHERE agent_id = $1 AND resource_id = $2`, agentID, resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the action approval")
	}
	return message, nil
}

// GetQualityAgentActionApprovalByID reads one approval by row id.
func (s *Store) GetQualityAgentActionApprovalByID(ctx context.Context, id int64) (*QualityAgentActionApprovalMessage, error) {
	message, err := scanQualityAgentActionApproval(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentActionApprovalColumns+`
		FROM quality_agent_action_approval WHERE id = $1`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the action approval")
	}
	return message, nil
}

// ListQualityAgentActionApprovals lists one agent's approvals newest first.
func (s *Store) ListQualityAgentActionApprovals(ctx context.Context, find *FindQualityAgentActionApprovals) ([]*QualityAgentActionApprovalMessage, error) {
	if find == nil || find.AgentID <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent id is required")
	}
	where := "agent_id = $1"
	args := []any{find.AgentID}
	if find.ConversationID != nil && *find.ConversationID > 0 {
		args = append(args, *find.ConversationID)
		where += " AND conversation_id = $" + strconv.Itoa(len(args))
	}
	if find.Action != storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_UNSPECIFIED {
		args = append(args, int16(find.Action))
		where += " AND action = $" + strconv.Itoa(len(args))
	}
	if len(find.Statuses) > 0 {
		placeholders := make([]string, 0, len(find.Statuses))
		for _, status := range find.Statuses {
			args = append(args, int16(status))
			placeholders = append(placeholders, "$"+strconv.Itoa(len(args)))
		}
		where += " AND status IN (" + strings.Join(placeholders, ", ") + ")"
	}
	limit := find.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	args = append(args, limit)
	query := `SELECT ` + qualityAgentActionApprovalColumns + ` FROM quality_agent_action_approval WHERE ` + where + `
		ORDER BY created_at DESC, id DESC LIMIT $` + strconv.Itoa(len(args))
	if find.Offset > 0 {
		args = append(args, find.Offset)
		query += " OFFSET $" + strconv.Itoa(len(args))
	}
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the action approvals")
	}
	defer rows.Close()
	var messages []*QualityAgentActionApprovalMessage
	for rows.Next() {
		message, scanErr := scanQualityAgentActionApproval(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan an action approval")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the action approvals")
	}
	return messages, nil
}

// DecideQualityAgentActionApproval applies one owner decision in a single
// transaction. The current owner is resolved under the agent row lock, so an
// ownership transfer racing the click cannot let the old owner decide. A
// non-pending row is returned unchanged for idempotent retries.
func (s *Store) DecideQualityAgentActionApproval(ctx context.Context, input *DecideQualityAgentActionApprovalInput) (*QualityAgentActionApprovalMessage, bool, error) {
	if input == nil || input.AgentID <= 0 || input.ResourceID == "" || input.DecidedBy <= 0 {
		return nil, false, common.Errorf(common.Invalid, "an agent, approval and decider are required")
	}
	now := input.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to begin the action approval decision")
	}
	defer func() { _ = tx.Rollback() }()
	var (
		ownerID    sql.NullInt32
		agentState int16
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT owner_principal_id, state FROM quality_agent WHERE id = $1 FOR UPDATE`, input.AgentID).Scan(&ownerID, &agentState); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, common.Errorf(common.NotFound, "the quality agent was not found")
		}
		return nil, false, errors.Wrap(err, "failed to lock the quality agent")
	}
	ownerActive := false
	if ownerID.Valid && ownerID.Int32 > 0 {
		var active int
		if err := tx.QueryRowContext(ctx, `
			SELECT 1 FROM principal WHERE id = $1 AND deleted = FALSE AND type = 'END_USER'`,
			ownerID.Int32).Scan(&active); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, false, errors.Wrap(err, "failed to read the quality agent owner")
		}
		ownerActive = err == nil
	}
	approval, err := scanQualityAgentActionApproval(tx.QueryRowContext(ctx, `
		SELECT `+qualityAgentActionApprovalColumns+`
		FROM quality_agent_action_approval
		WHERE agent_id = $1 AND resource_id = $2 FOR UPDATE`, input.AgentID, input.ResourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, common.Errorf(common.NotFound, "the action approval was not found")
		}
		return nil, false, errors.Wrap(err, "failed to lock the action approval")
	}
	if err := authorizeQualityAgentActionApprovalDecision(ownerID, ownerActive, input); err != nil {
		return nil, false, err
	}
	if approval.Status != storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING {
		if err := tx.Commit(); err != nil {
			return nil, false, errors.Wrap(err, "failed to commit the action approval decision")
		}
		return approval, false, nil
	}
	// A pause or lifecycle cascade that committed before this decision cancels
	// the row; if one is racing, this check refuses the approval instead of
	// approving a plan for a paused agent or a room that is no longer live.
	if QualityAgentState(agentState) != QualityAgentStateActive {
		return nil, false, common.Errorf(common.Conflict, "the quality agent is no longer active; reload the approval")
	}
	var (
		bindingStatus, bindingPolicy int16
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT status, policy FROM quality_agent_conversation_binding
		WHERE conversation_id = $1 AND external_chat_type = 2
		ORDER BY id DESC LIMIT 1`, approval.ConversationID).Scan(&bindingStatus, &bindingPolicy); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, common.Errorf(common.Conflict, "the group binding is no longer live; reload the approval")
		}
		return nil, false, errors.Wrap(err, "failed to read the group binding for the decision")
	}
	if storepb.QualityAgentConversationBindingStatus(bindingStatus) != storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE ||
		storepb.QualityAgentConversationBindingPolicy(bindingPolicy) != storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_COLLABORATE {
		return nil, false, common.Errorf(common.Conflict, "the group is no longer collaborating; reload the approval")
	}
	if input.ExpectedRevision > 0 && input.ExpectedRevision != approval.Revision {
		return nil, false, common.Errorf(common.Conflict, "the action approval changed; reload it before deciding")
	}
	if !approval.ExpiresAt.After(now) {
		updated, scanErr := scanQualityAgentActionApproval(tx.QueryRowContext(ctx, `
			UPDATE quality_agent_action_approval
			SET status = $2, status_reason = $3, revision = revision + 1, updated_at = $4
			WHERE id = $1
			RETURNING `+qualityAgentActionApprovalColumns,
			approval.ID,
			int16(storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXPIRED),
			"expired", now))
		if scanErr != nil {
			return nil, false, errors.Wrap(scanErr, "failed to expire the action approval")
		}
		if err := tx.Commit(); err != nil {
			return nil, false, errors.Wrap(err, "failed to commit the expired action approval")
		}
		return updated, true, nil
	}
	status := storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_DENIED
	statusReason := "denied by the agent owner"
	if input.Approve {
		status = storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_APPROVED
		statusReason = "approved by the agent owner"
	}
	updated, scanErr := scanQualityAgentActionApproval(tx.QueryRowContext(ctx, `
		UPDATE quality_agent_action_approval
		SET status = $2, status_reason = $3, decided_by = $4, decided_at = $5,
			revision = revision + 1, updated_at = $5
		WHERE id = $1
		RETURNING `+qualityAgentActionApprovalColumns,
		approval.ID, int16(status), statusReason, input.DecidedBy, now))
	if scanErr != nil {
		return nil, false, errors.Wrap(scanErr, "failed to decide the action approval")
	}
	if !input.Approve {
		content := "The agent owner denied the action request: " + approval.Summary + "."
		if _, err := s.appendQualityAgentActionApprovalGroupNoticeTx(ctx, tx, updated, content,
			"action-approval-denied:"+approval.ResourceID); err != nil {
			return nil, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, errors.Wrap(err, "failed to commit the action approval decision")
	}
	return updated, true, nil
}

// authorizeQualityAgentActionApprovalDecision enforces the current-owner
// boundary under the approval lock. A decision is valid only for the active
// owner; an administrator may act only while the agent has no active owner.
func authorizeQualityAgentActionApprovalDecision(ownerID sql.NullInt32, ownerActive bool, input *DecideQualityAgentActionApprovalInput) error {
	if ownerActive {
		if ownerID.Int32 != input.DecidedBy {
			return common.Errorf(common.NotAuthorized, "only the agent's current owner may decide this action approval")
		}
		return nil
	}
	if !input.AllowOwnerlessAdmin {
		return common.Errorf(common.NotAuthorized, "the agent has no active owner and the caller is not an administrator")
	}
	return nil
}

// ClaimQualityAgentActionApprovals claims approved approvals, including stale
// executing rows whose lease expired, and moves them to EXECUTING. The caller
// executes each returned row once; a crash leaves EXECUTING and the next claim
// after lease retries the re-validation.
func (s *Store) ClaimQualityAgentActionApprovals(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]*QualityAgentActionApprovalMessage, error) {
	if limit <= 0 {
		limit = 20
	}
	if lease <= 0 {
		lease = 10 * time.Minute
	}
	now = now.UTC()
	staleBefore := now.Add(-lease)
	rows, err := s.GetDB().QueryContext(ctx, `
		WITH due AS (
			SELECT id FROM quality_agent_action_approval
			WHERE status = $1
			   OR (status = $2 AND execution_started_at IS NOT NULL AND execution_started_at < $3)
			ORDER BY updated_at ASC, id ASC
			LIMIT $4
			FOR UPDATE SKIP LOCKED
		)
		UPDATE quality_agent_action_approval a
		SET status = $2, execution_started_at = $5, attempts = a.attempts + 1,
			revision = a.revision + 1, updated_at = $5
		FROM due WHERE a.id = due.id
		RETURNING `+prefixedQualityAgentActionApprovalColumns("a"),
		int16(storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_APPROVED),
		int16(storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTING),
		staleBefore, limit, now)
	if err != nil {
		return nil, errors.Wrap(err, "failed to claim the action approvals")
	}
	defer rows.Close()
	var claimed []*QualityAgentActionApprovalMessage
	for rows.Next() {
		message, scanErr := scanQualityAgentActionApproval(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan a claimed action approval")
		}
		claimed = append(claimed, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the claimed action approvals")
	}
	return claimed, nil
}

// FinishQualityAgentActionApproval completes one executing claim, records the
// group result and the collab-lane context notice in the same transaction. The
// room result is deterministic: the group sees it even when no model runs.
func (s *Store) FinishQualityAgentActionApproval(ctx context.Context, input *FinishQualityAgentActionApprovalInput) (*QualityAgentActionApprovalMessage, error) {
	if input == nil || input.ApprovalID <= 0 {
		return nil, common.Errorf(common.Invalid, "an approval id is required")
	}
	switch input.Status {
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED,
		storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED,
		storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE:
	default:
		return nil, common.Errorf(common.Invalid, "an execution can finish only as EXECUTED, FAILED or STALE")
	}
	now := input.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the action approval finish")
	}
	defer func() { _ = tx.Rollback() }()
	approval, err := scanQualityAgentActionApproval(tx.QueryRowContext(ctx, `
		SELECT `+qualityAgentActionApprovalColumns+`
		FROM quality_agent_action_approval WHERE id = $1 FOR UPDATE`, input.ApprovalID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.NotFound, "the action approval was not found")
		}
		return nil, errors.Wrap(err, "failed to lock the action approval")
	}
	if approval.Status != storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTING {
		return nil, common.Errorf(common.Conflict, "the action approval is not executing")
	}
	result := input.Result
	if result == nil {
		result = &storepb.QualityAgentActionExecutionResult{}
	}
	if input.RoomContent != "" {
		roomID, noticeErr := s.appendQualityAgentActionApprovalGroupNoticeTx(ctx, tx, approval, input.RoomContent,
			"action-approval-result:"+approval.ResourceID)
		if noticeErr != nil {
			return nil, noticeErr
		}
		if roomID != nil {
			room, roomErr := scanQualityAgentRoomMessage(tx.QueryRowContext(ctx, `
				SELECT `+qualityAgentRoomMessageColumns+` FROM quality_agent_room_message WHERE id = $1`, *roomID))
			if roomErr == nil {
				result.RoomMessageId = room.ResourceID
			}
		}
	}
	resultsJSON, err := marshalQualityAgentActionExecutionResult(result)
	if err != nil {
		return nil, err
	}
	// The execution outcome is recorded in error; status_reason belongs to the
	// decision or lifecycle state, so it is cleared here.
	updated, err := scanQualityAgentActionApproval(tx.QueryRowContext(ctx, `
		UPDATE quality_agent_action_approval
		SET status = $2, execution_result = $3, error = $4, status_reason = '',
			executed_at = $5, revision = revision + 1, updated_at = $5
		WHERE id = $1
		RETURNING `+qualityAgentActionApprovalColumns,
		approval.ID, int16(input.Status), resultsJSON, truncateStoreText(input.ErrorMessage, 2000), now))
	if err != nil {
		return nil, errors.Wrap(err, "failed to finish the action approval")
	}
	if input.RoomContent != "" {
		if err := s.appendQualityAgentActionApprovalCollabNoticeTx(ctx, tx, approval.AgentID, input.RoomContent,
			"action-approval-result:"+approval.ResourceID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the action approval finish")
	}
	return updated, nil
}

// ExpireQualityAgentActionApprovals marks pending approvals past their decision
// window as EXPIRED and returns them so the caller can refresh their cards.
func (s *Store) ExpireQualityAgentActionApprovals(ctx context.Context, now time.Time, limit int) ([]*QualityAgentActionApprovalMessage, error) {
	if limit <= 0 {
		limit = 100
	}
	now = now.UTC()
	rows, err := s.GetDB().QueryContext(ctx, `
		WITH due AS (
			SELECT id FROM quality_agent_action_approval
			WHERE status = $1 AND expires_at <= $2
			ORDER BY expires_at ASC, id ASC
			LIMIT $3
			FOR UPDATE SKIP LOCKED
		)
		UPDATE quality_agent_action_approval a
		SET status = $4, status_reason = $5, revision = a.revision + 1, updated_at = $2
		FROM due WHERE a.id = due.id
		RETURNING `+prefixedQualityAgentActionApprovalColumns("a"),
		int16(storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING),
		now, limit,
		int16(storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXPIRED),
		"expired")
	if err != nil {
		return nil, errors.Wrap(err, "failed to expire the action approvals")
	}
	defer rows.Close()
	var expired []*QualityAgentActionApprovalMessage
	for rows.Next() {
		message, scanErr := scanQualityAgentActionApproval(rows)
		if scanErr != nil {
			return nil, errors.Wrap(scanErr, "failed to scan an expired action approval")
		}
		expired = append(expired, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the expired action approvals")
	}
	return expired, nil
}

// CountPendingQualityAgentActionApprovals counts the PENDING backlog for the
// approval runner's gauge.
func (s *Store) CountPendingQualityAgentActionApprovals(ctx context.Context) (int, error) {
	var count int
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quality_agent_action_approval WHERE status = $1`,
		int16(storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING)).Scan(&count); err != nil {
		return 0, errors.Wrap(err, "failed to count the pending action approvals")
	}
	return count, nil
}

// CancelQualityAgentActionApprovalsForAgent cancels pending and approved
// approvals for one agent. It is the pause/disable cascade entry point.
func (s *Store) CancelQualityAgentActionApprovalsForAgent(ctx context.Context, agentID int64, reason string, now time.Time) error {
	if agentID <= 0 {
		return nil
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return errors.Wrap(err, "failed to begin the action approval cancellation")
	}
	defer func() { _ = tx.Rollback() }()
	if err := cancelQualityAgentActionApprovalsForAgentTx(ctx, tx, agentID, reason, now); err != nil {
		return err
	}
	return tx.Commit()
}

// appendQualityAgentActionApprovalGroupNoticeTx appends one AGENT room message
// and its outbox copy for an active group binding. It is a no-op when the room
// is archived or the binding is not active.
func (*Store) appendQualityAgentActionApprovalGroupNoticeTx(ctx context.Context, tx *sql.Tx, approval *QualityAgentActionApprovalMessage, content, idempotencyKey string) (*int64, error) {
	if approval == nil || content == "" {
		return nil, nil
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
		ORDER BY id DESC LIMIT 1`, approval.ConversationID).Scan(&bindingID, &channelID, &externalChatID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the group binding for the action approval notice")
	}
	replyTo := ""
	if approval.RequestRoomMessageID != nil && *approval.RequestRoomMessageID > 0 {
		var externalID sql.NullString
		if err := tx.QueryRowContext(ctx, `
			SELECT external_message_id FROM quality_agent_room_message WHERE id = $1`,
			*approval.RequestRoomMessageID).Scan(&externalID); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, errors.Wrap(err, "failed to read the approval request message")
		}
		if externalID.Valid {
			replyTo = strings.TrimSpace(externalID.String)
		}
	}
	room, err := insertQualityAgentRoomMessageTx(ctx, tx, &CreateQualityAgentRoomMessageInput{
		WorkspaceID:    approval.WorkspaceID,
		ConversationID: approval.ConversationID,
		SenderKind:     storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT,
		SenderName:     "Agent",
		Content:        content,
		Mentions:       &storepb.QualityAgentRoomMentionList{},
		Source:         "AGENT",
	})
	if err != nil {
		if common.ErrorCode(err) == common.NotFound {
			return nil, nil
		}
		return nil, err
	}
	conversationID := approval.ConversationID
	roomID := room.ID
	if err := insertQualityAgentOutboundTx(ctx, tx, &CreateQualityAgentOutboundMessageInput{
		ConversationID:        &conversationID,
		RoomMessageID:         &roomID,
		ChannelID:             channelID,
		ConversationBindingID: &bindingID,
		ExternalChatID:        externalChatID,
		ReplyToExternalID:     replyTo,
		ReplyInThread:         replyTo != "",
		Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT,
		Content:               content,
		IdempotencyKey:        idempotencyKey,
	}); err != nil {
		return nil, err
	}
	return &roomID, nil
}

// appendQualityAgentActionApprovalCollabNoticeTx appends a context-only notice
// to the agent's COLLAB session so the next group wake knows what executed. It
// is not a user input and does not wake the session by itself.
func (s *Store) appendQualityAgentActionApprovalCollabNoticeTx(ctx context.Context, tx *sql.Tx, agentID int64, content, idempotencyKey string) error {
	var (
		sessionID   int64
		workspaceID string
		sessionWake int32
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT id, workspace_id, wake_count FROM quality_agent_session
		WHERE agent_id = $1 AND role = 3 AND archived_at IS NULL
		ORDER BY id DESC LIMIT 1`, agentID).Scan(&sessionID, &workspaceID, &sessionWake); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return errors.Wrap(err, "failed to read the collab session for the action approval result")
	}
	_, err := s.appendQualityAgentTranscriptTx(ctx, tx, &QualityAgentTranscriptMessage{
		SessionID:      sessionID,
		WorkspaceID:    workspaceID,
		Wake:           sessionWake + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_RUNNER,
		Content:        content,
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_NOTICE,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
		IdempotencyKey: idempotencyKey,
	})
	return err
}

func cancelQualityAgentActionApprovalsForConversationTx(ctx context.Context, tx *sql.Tx, conversationID int64, reason string, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_action_approval
		SET status = $2, status_reason = $3, revision = revision + 1, updated_at = $4
		WHERE conversation_id = $1 AND status IN (1, 2)`,
		conversationID,
		int16(storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED),
		truncateStoreText(reason, 500), now.UTC()); err != nil {
		return errors.Wrap(err, "failed to cancel the conversation's action approvals")
	}
	return nil
}

func cancelQualityAgentActionApprovalsForAgentTx(ctx context.Context, tx *sql.Tx, agentID int64, reason string, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_action_approval
		SET status = $2, status_reason = $3, revision = revision + 1, updated_at = $4
		WHERE agent_id = $1 AND status IN (1, 2)`,
		agentID,
		int16(storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED),
		truncateStoreText(reason, 500), now.UTC()); err != nil {
		return errors.Wrap(err, "failed to cancel the agent's action approvals")
	}
	return nil
}

func cancelQualityAgentActionApprovalsForChannelTx(ctx context.Context, tx *sql.Tx, channelID int64, reason string, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_action_approval
		SET status = $2, status_reason = $3, revision = revision + 1, updated_at = $4
		WHERE conversation_id IN (
			SELECT conversation_id FROM quality_agent_conversation_binding WHERE channel_id = $1
		) AND status IN (1, 2)`,
		channelID,
		int16(storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED),
		truncateStoreText(reason, 500), now.UTC()); err != nil {
		return errors.Wrap(err, "failed to cancel the channel's action approvals")
	}
	return nil
}

func updateQualityAgentActionApprovalApproverTx(ctx context.Context, tx *sql.Tx, agentID int64, newOwnerID int32, now time.Time) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE quality_agent_action_approval
		SET approver_principal_id = $2, updated_at = $3
		WHERE agent_id = $1 AND status = 1`,
		agentID, newOwnerID, now.UTC()); err != nil {
		return errors.Wrap(err, "failed to transfer the pending action approvals")
	}
	return nil
}

func validQualityAgentActionKind(action storepb.QualityAgentActionKind) bool {
	switch action {
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_RUN_CHECK,
		storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_REPAIR_CHECK,
		storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_CONTROL_CHECK,
		storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_ADOPT_PENDING_DRAFTS:
		return true
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_UNSPECIFIED:
		return false
	default:
		return false
	}
}

func prefixedQualityAgentActionApprovalColumns(alias string) string {
	columns := strings.Split(qualityAgentActionApprovalColumns, ",")
	for index, column := range columns {
		columns[index] = alias + "." + strings.TrimSpace(column)
	}
	return strings.Join(columns, ", ")
}

func marshalQualityAgentActionPlan(plan *storepb.QualityAgentActionPlan) ([]byte, error) {
	if plan == nil {
		return []byte("{}"), nil
	}
	encoded, err := protojson.Marshal(plan)
	if err != nil {
		return nil, errors.Wrap(err, "failed to encode the action plan")
	}
	return encoded, nil
}

func marshalQualityAgentActionExecutionResult(result *storepb.QualityAgentActionExecutionResult) ([]byte, error) {
	if result == nil {
		return []byte("{}"), nil
	}
	encoded, err := protojson.Marshal(result)
	if err != nil {
		return nil, errors.Wrap(err, "failed to encode the action execution result")
	}
	return encoded, nil
}

func scanQualityAgentActionApproval(scanner rowScanner) (*QualityAgentActionApprovalMessage, error) {
	var (
		message              QualityAgentActionApprovalMessage
		requestRoomMessageID sql.NullInt64
		requesterPrincipalID sql.NullInt32
		approverPrincipalID  sql.NullInt32
		decidedBy            sql.NullInt32
		decidedAt            sql.NullTime
		executionStartedAt   sql.NullTime
		executedAt           sql.NullTime
		action               int16
		status               int16
		planJSON             []byte
		executionResultJSON  []byte
	)
	if err := scanner.Scan(
		&message.ID, &message.ResourceID, &message.WorkspaceID, &message.AgentID,
		&message.ConversationID, &requestRoomMessageID, &requesterPrincipalID,
		&message.RequesterName, &approverPrincipalID, &action, &planJSON, &message.PlanHash,
		&message.DedupeKey, &message.Summary, &message.Risk, &status, &message.Revision,
		&decidedBy, &decidedAt, &executionStartedAt, &executedAt, &executionResultJSON,
		&message.Error, &message.StatusReason, &message.Attempts, &message.ExpiresAt,
		&message.CreatedAt, &message.UpdatedAt,
	); err != nil {
		return nil, err
	}
	message.Action = storepb.QualityAgentActionKind(action)
	message.Status = storepb.QualityAgentActionApprovalStatus(status)
	if requestRoomMessageID.Valid {
		value := requestRoomMessageID.Int64
		message.RequestRoomMessageID = &value
	}
	if requesterPrincipalID.Valid {
		value := requesterPrincipalID.Int32
		message.RequesterPrincipalID = &value
	}
	if approverPrincipalID.Valid {
		value := approverPrincipalID.Int32
		message.ApproverPrincipalID = &value
	}
	if decidedBy.Valid {
		value := decidedBy.Int32
		message.DecidedBy = &value
	}
	if decidedAt.Valid {
		value := decidedAt.Time
		message.DecidedAt = &value
	}
	if executionStartedAt.Valid {
		value := executionStartedAt.Time
		message.ExecutionStartedAt = &value
	}
	if executedAt.Valid {
		value := executedAt.Time
		message.ExecutedAt = &value
	}
	if len(planJSON) > 0 && string(planJSON) != "{}" && string(planJSON) != "null" {
		plan := &storepb.QualityAgentActionPlan{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(planJSON, plan); err != nil {
			return nil, errors.Wrap(err, "failed to decode the action plan")
		}
		message.Plan = plan
	}
	if len(executionResultJSON) > 0 && string(executionResultJSON) != "{}" && string(executionResultJSON) != "null" {
		result := &storepb.QualityAgentActionExecutionResult{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(executionResultJSON, result); err != nil {
			return nil, errors.Wrap(err, "failed to decode the action execution result")
		}
		message.ExecutionResult = result
	}
	return &message, nil
}
