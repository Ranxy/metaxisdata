package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lib/pq"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// QualityAgentSessionMessage is one target's durable agent conversation and wake
// schedule. "Running" is expressed by LeaseUntil only; State is the durable
// lifecycle, and every human-visible mutation bumps Revision so a stale writer is
// rejected.
type QualityAgentSessionMessage struct {
	ID                int64
	ResourceID        string
	WorkspaceID       string
	TargetGUID        string
	TargetType        storepb.MetaType
	DatabaseRef       string
	AgentID           int64
	AgentPrincipalID  int32
	State             storepb.QualityAgentSessionState
	BlockedCode       string
	BlockedReason     string
	Revision          int32
	WakeCount         int32
	Summary           string
	SummaryThroughSeq int64
	ProcessedSeq      int64
	EngineState       *storepb.QualityAgentSessionEngineState
	ContextUsage      *storepb.QualityAgentSessionContextUsage
	NextWakeAt        *time.Time
	LeaseUntil        *time.Time
	// ManualResumeAt is set when a person resumed a blocked session. The next wake
	// spends it to bypass the subagent wake guard once, so "resume" cannot be silently
	// undone by the guard it was meant to override. The workspace token limit is never
	// bypassed.
	ManualResumeAt *time.Time
	RestartCount   int32
	CreatedAt      time.Time
	UpdatedAt      time.Time
	ArchivedAt     *time.Time
	Mode           storepb.QualityAgentSessionMode
	// Role is LEAD for the owner conversation and SUBAGENT for a target thread.
	Role storepb.QualityAgentSessionRole
	// ParentSessionID is the lead a SUBAGENT reports to; nil for LEAD.
	ParentSessionID *int64
	// SubagentName is the model-facing unique name of a SUBAGENT.
	SubagentName string
	// LastReviewedAt is the last deterministic review that found nothing actionable.
	LastReviewedAt *time.Time
	// Kind is the deprecated derived form of Role: 1 for SUBAGENT, 2 for LEAD.
	// New code reads Role; it exists so the API and older tests keep compiling
	// during the orchestration refactor.
	Kind int16
	// ConversationID is the room a LEAD or COLLAB session belongs to; zero for a
	// SUBAGENT (which derives it from its lead).
	ConversationID int64
	// LastActivityAt is the newest message's created_at; set by the read queries that
	// join the transcript.
	LastActivityAt *time.Time
	// ActivityState is the runtime phase of the current wake; ActivityDetail carries
	// its tool names, ActivityTurn the model turn and ActivityAt the last heartbeat.
	// Observability only: no decision, budget or compare-and-set reads them.
	ActivityState  storepb.QualityAgentActivityState
	ActivityDetail string
	ActivityTurn   int32
	ActivityAt     *time.Time
}

const qualityAgentSessionColumns = `id, resource_id, workspace_id, target_guid, target_type,
	database_ref, agent_id,
	COALESCE((SELECT principal_id FROM quality_agent WHERE quality_agent.id = agent_id), 0) AS agent_principal_id,
	state, blocked_code, blocked_reason, revision, wake_count, summary,
	summary_through_seq, processed_seq, engine_state, next_wake_at, lease_until,
	restart_count, created_at, updated_at, archived_at, mode, role, parent_session_id,
	subagent_name, last_reviewed_at, context_usage, manual_resume_at,
	activity_state, activity_detail, activity_turn, activity_at,
	COALESCE(conversation_id, 0) AS conversation_id`

// qualityAgentSessionReadColumns adds the newest message timestamp the list and detail
// readers show as "last activity".
const qualityAgentSessionReadColumns = qualityAgentSessionColumns + `,
	(SELECT MAX(m.created_at) FROM quality_agent_message m WHERE m.session_id = quality_agent_session.id) AS last_activity_at`

// CreateQualityAgentSessionInput is one session creation. A duplicate active session
// for the same target is reported as a conflict by the partial unique index.
type CreateQualityAgentSessionInput struct {
	WorkspaceID string
	TargetGUID  string
	TargetType  storepb.MetaType
	DatabaseRef string
	AgentID     int64
	Mode        storepb.QualityAgentSessionMode
	// Role selects the lead or a target subagent. Zero derives from Kind.
	Role storepb.QualityAgentSessionRole
	// ParentSessionID is the lead a SUBAGENT reports to; nil auto-creates it.
	ParentSessionID *int64
	// SubagentName is the model-facing name; empty allocates one from the target.
	SubagentName string
	// Kind is the deprecated form of Role: 2 LEAD, 1 or 0 SUBAGENT.
	Kind int16
	// ConversationID is required for COLLAB (the group lane's one room) and
	// ignored for LEAD (the Owner DM room is resolved automatically) and
	// SUBAGENT (zero).
	ConversationID int64
	// NextWakeAt staggers admitted sessions so a batch does not all become due in the
	// same second. Nil means wake immediately.
	NextWakeAt *time.Time
}

// CreateQualityAgentSession records one enabled session. A target session is
// materialized for every discovered target in the A architecture; the lead is
// created on demand when the first subagent is materialized.
func (s *Store) CreateQualityAgentSession(ctx context.Context, input *CreateQualityAgentSessionInput) (*QualityAgentSessionMessage, error) {
	if input == nil || input.WorkspaceID == "" || input.AgentID <= 0 {
		return nil, common.Errorf(common.Invalid, "a workspace id and agent id are required")
	}
	role := input.Role
	if role == storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_UNSPECIFIED {
		switch input.Kind {
		case 2:
			role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD
		case 3:
			role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB
		default:
			role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT
		}
	}
	parent := input.ParentSessionID
	name := strings.TrimSpace(input.SubagentName)
	var conversationID int64
	switch role {
	case storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD:
		if input.TargetGUID != "" {
			return nil, common.Errorf(common.Invalid, "the lead session has no target")
		}
		parent = nil
		name = ""
		ownerConversation, err := s.EnsureOwnerConversation(ctx, input.WorkspaceID, input.AgentID)
		if err != nil {
			return nil, err
		}
		conversationID = ownerConversation.ID
	case storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB:
		if input.TargetGUID != "" || input.ParentSessionID != nil || name != "" {
			return nil, common.Errorf(common.Invalid, "the collab session has no target, parent or subagent name")
		}
		// The COLLAB session covers every bound group of the agent, so it has
		// no single room; rooms are addressed through the per-room cursor.
		conversationID = 0
	case storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT:
		if input.TargetGUID == "" {
			return nil, common.Errorf(common.Invalid, "a target session needs a target guid")
		}
		if parent == nil {
			lead, err := s.EnsureQualityAgentConversation(ctx, input.WorkspaceID, input.AgentID)
			if err != nil {
				return nil, err
			}
			parent = &lead.ID
		} else {
			var parentAgentID int64
			if err := s.GetDB().QueryRowContext(ctx,
				`SELECT agent_id FROM quality_agent_session WHERE id = $1 AND role = 1 AND archived_at IS NULL`,
				*parent).Scan(&parentAgentID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return nil, common.Errorf(common.NotFound, "the subagent's lead session was not found")
				}
				return nil, errors.Wrap(err, "failed to read the subagent's lead")
			}
			if parentAgentID != input.AgentID {
				return nil, common.Errorf(common.Invalid, "the subagent's lead belongs to another agent")
			}
		}
		if name != "" {
			if err := validateSubagentName(name); err != nil {
				return nil, err
			}
		}
	default:
		return nil, common.Errorf(common.Invalid, "unknown session role %d", role)
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the session id")
	}
	mode := input.Mode
	if mode == storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_UNSPECIFIED {
		mode = storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_MONITOR
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the session creation transaction")
	}
	defer func() { _ = tx.Rollback() }()
	if role == storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`,
			fmt.Sprintf("quality-agent-session-name:%d", input.AgentID)); err != nil {
			return nil, errors.Wrap(err, "failed to serialize the subagent name allocation")
		}
		if name == "" {
			name, err = allocateSubagentNameTx(ctx, tx, input.AgentID, input.TargetGUID)
			if err != nil {
				return nil, err
			}
		}
	}
	message, err := scanQualityAgentSession(tx.QueryRowContext(ctx, `
		INSERT INTO quality_agent_session
			(resource_id, workspace_id, target_guid, target_type, database_ref, agent_id,
			 conversation_id, role, parent_session_id, subagent_name, state, next_wake_at, mode)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, COALESCE($12, NOW()), $13)
		RETURNING `+qualityAgentSessionColumns,
		resourceID, input.WorkspaceID, input.TargetGUID, int16(input.TargetType),
		input.DatabaseRef, input.AgentID,
		sql.NullInt64{Int64: conversationID, Valid: conversationID > 0},
		int16(role), parent, name,
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED),
		input.NextWakeAt, int16(mode)))
	if err != nil {
		if isUniqueViolation(err) {
			switch constraint := uniqueViolationConstraint(err); {
			case strings.Contains(constraint, "subagent_name"):
				return nil, common.Errorf(common.Conflict, "the subagent name %q is already used", name)
			case strings.Contains(constraint, "target"):
				return nil, common.Errorf(common.Conflict, "an active session already covers this target")
			default:
				return nil, common.Errorf(common.Conflict, "a session already exists")
			}
		}
		return nil, errors.Wrap(err, "failed to create the quality agent session")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the session creation")
	}
	return message, nil
}

// uniqueViolationConstraint names the violated unique constraint, so a name clash is
// not reported as a duplicate target.
func uniqueViolationConstraint(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.ConstraintName
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		return pqErr.Constraint
	}
	return ""
}

// GetQualityAgentSession reads one session by resource id; nil means absent.
func (s *Store) GetQualityAgentSession(ctx context.Context, resourceID string) (*QualityAgentSessionMessage, error) {
	message, err := scanQualityAgentSessionRead(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentSessionReadColumns+`
		 FROM quality_agent_session WHERE resource_id = $1`, resourceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the quality agent session")
	}
	return message, nil
}

// GetQualityAgentSessionByTarget reads the target's active session; nil means none.
func (s *Store) GetQualityAgentSessionByTarget(ctx context.Context, workspaceID string, agentID int64, targetGUID string) (*QualityAgentSessionMessage, error) {
	message, err := scanQualityAgentSession(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentSessionColumns+` FROM quality_agent_session
		 WHERE workspace_id = $1 AND agent_id = $2 AND target_guid = $3
			AND role = 2 AND archived_at IS NULL`, workspaceID, agentID, targetGUID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the target's quality agent session")
	}
	return message, nil
}

// ListQualityAgentSessionsByTarget lists the target work threads covering one
// target. With overlapping agent scopes a target may have one session per agent;
// the failure-event intake appends the event to each of them.
func (s *Store) ListQualityAgentSessionsByTarget(ctx context.Context, workspaceID, targetGUID string) ([]*QualityAgentSessionMessage, error) {
	rows, err := s.GetDB().QueryContext(ctx,
		`SELECT `+qualityAgentSessionColumns+` FROM quality_agent_session
		 WHERE workspace_id = $1 AND target_guid = $2 AND role = 2 AND archived_at IS NULL
		 ORDER BY agent_id`, workspaceID, targetGUID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the sessions for a target")
	}
	defer rows.Close()
	var messages []*QualityAgentSessionMessage
	for rows.Next() {
		message, err := scanQualityAgentSession(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan a target session")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the target sessions")
	}
	return messages, nil
}

// FindQualityAgentSessionMessage filters a session list; every field is optional.
type FindQualityAgentSessionMessage struct {
	WorkspaceID *string
	AgentID     *int64
	Kind        int16
	Role        storepb.QualityAgentSessionRole
	// ParentSessionID keeps one lead's subagents. SubagentName keeps one named target.
	ParentSessionID *int64
	SubagentName    *string
	TargetGUID      *string
	DatabaseRef     *string
	States          []storepb.QualityAgentSessionState
	Mode            storepb.QualityAgentSessionMode
	// Search matches the name or target GUID; it is applied in SQL so a page is not
	// the first page of an unfiltered roster.
	Search          string
	IncludeArchived bool
	Limit           *int
	Offset          *int
}

// ListQualityAgentSessions lists sessions by newest activity first.
func (s *Store) ListQualityAgentSessions(ctx context.Context, find *FindQualityAgentSessionMessage) ([]*QualityAgentSessionMessage, error) {
	if find == nil {
		find = &FindQualityAgentSessionMessage{}
	}
	where := "1 = 1"
	args := []any{}
	arg := func(value any) string {
		args = append(args, value)
		return "$" + strconv.Itoa(len(args))
	}
	if find.WorkspaceID != nil && *find.WorkspaceID != "" {
		where += ` AND workspace_id = ` + arg(*find.WorkspaceID)
	}
	if find.AgentID != nil && *find.AgentID > 0 {
		where += ` AND agent_id = ` + arg(*find.AgentID)
	}
	if find.Role != storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_UNSPECIFIED {
		where += ` AND role = ` + arg(int16(find.Role))
	} else if find.Kind != 0 {
		var role storepb.QualityAgentSessionRole
		switch find.Kind {
		case 2:
			role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD
		case 3:
			role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB
		default:
			role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT
		}
		where += ` AND role = ` + arg(int16(role))
	}
	if find.ParentSessionID != nil && *find.ParentSessionID > 0 {
		where += ` AND parent_session_id = ` + arg(*find.ParentSessionID)
	}
	if find.SubagentName != nil && *find.SubagentName != "" {
		where += ` AND subagent_name = ` + arg(*find.SubagentName)
	}
	if find.TargetGUID != nil && *find.TargetGUID != "" {
		where += ` AND target_guid = ` + arg(*find.TargetGUID)
	}
	if find.DatabaseRef != nil && *find.DatabaseRef != "" {
		where += ` AND database_ref = ` + arg(*find.DatabaseRef)
	}
	if !find.IncludeArchived {
		where += ` AND archived_at IS NULL`
	}
	if len(find.States) > 0 {
		states := make([]int16, 0, len(find.States))
		for _, state := range find.States {
			states = append(states, int16(state))
		}
		where += ` AND state = ANY(` + arg(pq.Array(states)) + `::int2[])`
	}
	if find.Mode != storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_UNSPECIFIED {
		where += ` AND mode = ` + arg(int16(find.Mode))
	}
	if search := strings.TrimSpace(find.Search); search != "" {
		pattern := "%" + likePatternEscaper.Replace(search) + "%"
		where += ` AND (subagent_name ILIKE ` + arg(pattern) + ` ESCAPE E'\\' OR target_guid ILIKE ` + arg(pattern) + ` ESCAPE E'\\')`
	}
	limit, offset := 100, 0
	if find.Limit != nil && *find.Limit > 0 {
		limit = *find.Limit
	}
	if find.Offset != nil && *find.Offset > 0 {
		offset = *find.Offset
	}
	rows, err := s.GetDB().QueryContext(ctx, `SELECT `+qualityAgentSessionReadColumns+`
		FROM quality_agent_session WHERE `+where+`
		ORDER BY updated_at DESC, id DESC LIMIT `+arg(limit)+` OFFSET `+arg(offset), args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent sessions")
	}
	defer rows.Close()
	var messages []*QualityAgentSessionMessage
	for rows.Next() {
		message, err := scanQualityAgentSessionRead(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan a quality agent session")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the quality agent sessions")
	}
	return messages, nil
}

// retryableSessionBlockedCodes are blocked codes the runner may wake again on its
// own; anything else needs a person.
func retryableSessionBlockedCodes() []string {
	return []string{"token-budget", "wake-budget", "internal-error", "concurrency-limit"}
}

// QualityAgentSessionBlockedCodeInfrastructure reports whether a block is about the runtime rather
// than about a decision: a spent workspace token limit, a transient internal error, a concurrency limit. The agent
// may not park a session for anything else — a decision belongs to a case, which the attention list
// tracks, while a parked session silenced every target it covered and no event could wake it.
func QualityAgentSessionBlockedCodeInfrastructure(code string) bool {
	return QualityAgentSessionBlockedCodeRetryable(code)
}

// QualityAgentSessionBlockedCodeRetryable reports whether a block is transient (the
// spent workspace token limit, a transient internal error, a legacy hourly block). The check runner uses it to keep
// appending failure events while the session is parked on such a block.
func QualityAgentSessionBlockedCodeRetryable(code string) bool {
	for _, candidate := range retryableSessionBlockedCodes() {
		if candidate == code {
			return true
		}
	}
	return false
}

// claimDueQualityAgentSessionsQuery is the one wake-claim predicate: an enabled (or
// retryably blocked) session whose wake is due and whose lease is free. Keeping the
// predicate in one constant lets the store test pin it.
const claimDueQualityAgentSessionsQuery = `
		UPDATE quality_agent_session s
		SET lease_until = $2, activity_state = $7, activity_detail = '',
			activity_turn = 0, activity_at = $1, updated_at = NOW()
		WHERE s.id IN (
			SELECT id FROM quality_agent_session
			WHERE archived_at IS NULL
				AND (state = $3 OR (state = $5 AND blocked_code = ANY($6)))
				AND next_wake_at IS NOT NULL
				AND next_wake_at <= $1
				AND (lease_until IS NULL OR lease_until <= $1)
			ORDER BY (role = 1) DESC, next_wake_at ASC, id ASC
			FOR UPDATE SKIP LOCKED
			LIMIT $4
		)
		RETURNING ` + qualityAgentSessionColumns

// ClaimDueQualityAgentSessions leases up to limit runnable sessions. A session is
// runnable when it is enabled (or blocked on a retryable condition) and its wake is
// due; the lease, not a state, expresses "running".
func (s *Store) ClaimDueQualityAgentSessions(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]*QualityAgentSessionMessage, error) {
	if limit <= 0 {
		limit = 1
	}
	rows, err := s.GetDB().QueryContext(ctx, claimDueQualityAgentSessionsQuery,
		now, now.Add(lease),
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED), limit,
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED),
		pq.Array(retryableSessionBlockedCodes()),
		int16(storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_STARTING))
	if err != nil {
		return nil, errors.Wrap(err, "failed to claim the quality agent sessions")
	}
	defer rows.Close()
	var messages []*QualityAgentSessionMessage
	for rows.Next() {
		message, err := scanQualityAgentSession(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan a claimed session")
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the claimed sessions")
	}
	return messages, nil
}

// UpdateQualityAgentSessionState applies a durable state change with a revision
// compare-and-set. It clears the lease; the caller decides the next wakeup.
func (s *Store) UpdateQualityAgentSessionState(ctx context.Context, resourceID string, expectedRevision int32, state storepb.QualityAgentSessionState, blockedCode, blockedReason string, nextWakeAt *time.Time) (*QualityAgentSessionMessage, bool, error) {
	if state == storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED {
		blockedCode, blockedReason = "", ""
	}
	message, err := scanQualityAgentSession(s.GetDB().QueryRowContext(ctx, `
		UPDATE quality_agent_session
		SET state = $2, blocked_code = $3, blocked_reason = $4, next_wake_at = $5,
			restart_count = CASE WHEN $2::int2 = $7::int2 THEN 0 ELSE restart_count END,
			activity_state = $8, activity_detail = '', activity_turn = 0,
			lease_until = NULL, revision = revision + 1, updated_at = NOW()
		WHERE resource_id = $1 AND revision = $6 AND archived_at IS NULL
		RETURNING `+qualityAgentSessionColumns,
		resourceID, int16(state), blockedCode, blockedReason, nextWakeAt, expectedRevision,
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED),
		int16(storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE)))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, errors.Wrap(err, "failed to update the quality agent session")
	}
	return message, true, nil
}

// clearQualityAgentSessionRetryableBlockQuery clears a retryable block without touching
// the lease or the next wake: the wake that cleared it still owns the lease and
// schedules the next look, so a state write here would leave the release with nothing to
// release. Its shape is the invariant; the test pins it.
const clearQualityAgentSessionRetryableBlockQuery = `
		UPDATE quality_agent_session
		SET state = $2, blocked_code = '', blocked_reason = '',
			revision = revision + 1, updated_at = NOW()
		WHERE resource_id = $1 AND revision = $3 AND state = $4 AND archived_at IS NULL
		RETURNING ` + qualityAgentSessionColumns

// ClearQualityAgentSessionRetryableBlock returns a session to ENABLED without touching
// its lease or next wake. The wake that cleared the block still owns the lease and
// schedules the next look itself, so this cannot go through
// UpdateQualityAgentSessionState: a state write clears both columns, and the release
// that follows would then have no lease to release and would silently schedule nothing.
func (s *Store) ClearQualityAgentSessionRetryableBlock(ctx context.Context, resourceID string, expectedRevision int32) (*QualityAgentSessionMessage, bool, error) {
	message, err := scanQualityAgentSession(s.GetDB().QueryRowContext(ctx, clearQualityAgentSessionRetryableBlockQuery,
		resourceID,
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED),
		expectedRevision,
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED)))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, errors.Wrap(err, "failed to clear the session block")
	}
	return message, true, nil
}

// ResumeQualityAgentSessionState marks a session ENABLED and due now, clearing its
// block, lease and restart count, and records the one-wake manual-resume marker in
// the same statement. The runner reads both fields from one row, so a claim cannot
// observe a resumed session before its marker exists.
func (s *Store) ResumeQualityAgentSessionState(ctx context.Context, resourceID string, expectedRevision int32, at time.Time) (*QualityAgentSessionMessage, bool, error) {
	message, err := scanQualityAgentSession(s.GetDB().QueryRowContext(ctx, `
		UPDATE quality_agent_session
		SET state = $2, blocked_code = '', blocked_reason = '',
			next_wake_at = $3, manual_resume_at = $3,
			restart_count = 0, activity_state = $4, activity_detail = '', activity_turn = 0,
			lease_until = NULL, revision = revision + 1, updated_at = NOW()
		WHERE resource_id = $1 AND revision = $5 AND archived_at IS NULL
		RETURNING `+qualityAgentSessionColumns,
		resourceID,
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED),
		at.UTC(),
		int16(storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE),
		expectedRevision))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, errors.Wrap(err, "failed to resume the quality agent session")
	}
	return message, true, nil
}

// ClearQualityAgentSessionManualResume consumes the marker once the wake it bought has run.
func (s *Store) ClearQualityAgentSessionManualResume(ctx context.Context, resourceID string) error {
	if _, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_session SET manual_resume_at = NULL, updated_at = NOW()
		WHERE resource_id = $1 AND manual_resume_at IS NOT NULL`, resourceID); err != nil {
		return errors.Wrap(err, "failed to clear a manual resume")
	}
	return nil
}

// RecordQualityAgentReview records one deterministic daily review that found nothing
// actionable. It writes no transcript row, calls no model and performs no wake.
func (s *Store) RecordQualityAgentReview(ctx context.Context, resourceID string, reviewedAt, nextWakeAt time.Time) (bool, error) {
	// A review that ran is a successful wake: a transient budget or infrastructure
	// block is cleared here, in the same statement that schedules the next review, so
	// the session can accept events again. A person-action block is left alone.
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_session
		SET last_reviewed_at = $2, next_wake_at = $3, lease_until = NULL,
			activity_state = $4, activity_detail = '', activity_turn = 0,
			state = CASE WHEN state = $5 AND blocked_code = ANY($6) THEN $7 ELSE state END,
			blocked_code = CASE WHEN state = $5 AND blocked_code = ANY($6) THEN '' ELSE blocked_code END,
			blocked_reason = CASE WHEN state = $5 AND blocked_code = ANY($6) THEN '' ELSE blocked_reason END,
			revision = revision + 1, updated_at = NOW()
		WHERE resource_id = $1 AND archived_at IS NULL`,
		resourceID, reviewedAt.UTC(), nextWakeAt.UTC(),
		int16(storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE),
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED),
		pq.Array(retryableSessionBlockedCodes()),
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED))
	if err != nil {
		return false, errors.Wrap(err, "failed to record the quality agent review")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the reviewed sessions")
	}
	return affected > 0, nil
}

// QualityAgentSessionWakeResult is what one wake persists on the session row.
type QualityAgentSessionWakeResult struct {
	WakeCountIncrement int32
	ProcessedSeq       int64
	EngineState        *storepb.QualityAgentSessionEngineState
	LastReviewedAt     *time.Time
}

// UpdateQualityAgentSessionProgress records what one wake produced. It only applies
// while the session is not archived, so a concurrent archive wins.
func (s *Store) UpdateQualityAgentSessionProgress(ctx context.Context, resourceID string, result *QualityAgentSessionWakeResult) (*QualityAgentSessionMessage, error) {
	if result == nil {
		return nil, common.Errorf(common.Invalid, "a wake result is required")
	}
	state := result.EngineState
	if state == nil {
		state = &storepb.QualityAgentSessionEngineState{}
	}
	payload, err := protojson.Marshal(state)
	if err != nil {
		return nil, err
	}
	message, err := scanQualityAgentSession(s.GetDB().QueryRowContext(ctx, `
		UPDATE quality_agent_session
		SET wake_count = wake_count + $2,
			processed_seq = GREATEST(processed_seq, $3), engine_state = $4,
			last_reviewed_at = COALESCE($5, last_reviewed_at),
			restart_count = 0, revision = revision + 1, updated_at = NOW()
		WHERE resource_id = $1 AND archived_at IS NULL
		RETURNING `+qualityAgentSessionColumns,
		resourceID, result.WakeCountIncrement, result.ProcessedSeq, payload, result.LastReviewedAt))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, common.Errorf(common.Conflict, "the session is no longer active")
		}
		return nil, errors.Wrap(err, "failed to update the session progress")
	}
	return message, nil
}

// updateQualityAgentSessionContextUsageQuery pins the observability contract: a
// sample never bumps revision or updated_at and never writes an archived session.
const updateQualityAgentSessionContextUsageQuery = `
	UPDATE quality_agent_session
	SET context_usage = $2
	WHERE resource_id = $1 AND archived_at IS NULL`

// UpdateQualityAgentSessionContextUsage records the engine's latest model-input
// sample. It is observability only: it neither bumps revision nor updated_at, because
// a sample must not interfere with the human state CAS or the list's activity order.
// It reports false when the session is archived.
func (s *Store) UpdateQualityAgentSessionContextUsage(ctx context.Context, resourceID string, usage *storepb.QualityAgentSessionContextUsage) (bool, error) {
	if usage == nil {
		return false, common.Errorf(common.Invalid, "a context usage sample is required")
	}
	payload, err := protojson.Marshal(usage)
	if err != nil {
		return false, err
	}
	result, err := s.GetDB().ExecContext(ctx, updateQualityAgentSessionContextUsageQuery, resourceID, payload)
	if err != nil {
		return false, errors.Wrap(err, "failed to update the session context usage")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the updated session")
	}
	return affected > 0, nil
}

// setQualityAgentSessionActivityQuery records one wake's phase. It pins the
// observability contract: no revision and no updated_at, and only while the session
// still holds the exact lease that wake claimed. The lease value is the ownership
// token: a re-claim after expiry moves it, so an orphaned wake cannot repaint the new
// owner's activity. An unchanged phase is a no-op so repeated turn events do not
// create row versions the heartbeat has to follow.
const setQualityAgentSessionActivityQuery = `
	UPDATE quality_agent_session
	SET activity_state = $2, activity_detail = $3, activity_turn = $4, activity_at = $5
	WHERE resource_id = $1 AND archived_at IS NULL AND lease_until = $6
		AND (activity_state <> $2 OR activity_detail IS DISTINCT FROM $3 OR activity_turn <> $4)`

// SetQualityAgentSessionActivity records the phase a wake reached, its tool detail and
// its model turn. leaseUntil is the lease the wake claimed; a different stored lease
// means the wake no longer owns the session. It is observability only: it never bumps
// revision or updated_at, and a false result means the session is archived, released,
// re-claimed or already in that phase.
func (s *Store) SetQualityAgentSessionActivity(ctx context.Context, resourceID string, state storepb.QualityAgentActivityState, detail string, turn int32, at, leaseUntil time.Time) (bool, error) {
	switch state {
	case storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE,
		storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_STARTING,
		storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_THINKING,
		storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_ACTING,
		storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_REVIEWING:
	case storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_UNSPECIFIED:
		return false, common.Errorf(common.Invalid, "activity state is required")
	default:
		return false, common.Errorf(common.Invalid, "activity state %v is not a stored phase", state)
	}
	if resourceID == "" {
		return false, common.Errorf(common.Invalid, "a session resource id is required")
	}
	if leaseUntil.IsZero() {
		return false, common.Errorf(common.Invalid, "the claimed lease is required")
	}
	result, err := s.GetDB().ExecContext(ctx, setQualityAgentSessionActivityQuery,
		resourceID, int16(state), detail, turn, at.UTC(), leaseUntil.UTC())
	if err != nil {
		return false, errors.Wrap(err, "failed to update the session activity")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the updated session")
	}
	return affected > 0, nil
}

// heartbeatQualityAgentSessionActivityQuery advances only the heartbeat of the lease
// this wake claimed; it never bumps revision or updated_at, and the monotonic
// predicate turns a tick that raced the release into a no-op.
const heartbeatQualityAgentSessionActivityQuery = `
	UPDATE quality_agent_session
	SET activity_at = $2
	WHERE resource_id = $1 AND archived_at IS NULL AND lease_until = $3
		AND (activity_at IS NULL OR activity_at < $2)`

// HeartbeatQualityAgentSessionActivity keeps a running session's activity fresh
// independently of what the wake is waiting on. leaseUntil is the lease the wake
// claimed; a false result also means the lease is gone or belongs to another wake.
func (s *Store) HeartbeatQualityAgentSessionActivity(ctx context.Context, resourceID string, at, leaseUntil time.Time) (bool, error) {
	if resourceID == "" {
		return false, common.Errorf(common.Invalid, "a session resource id is required")
	}
	if leaseUntil.IsZero() {
		return false, common.Errorf(common.Invalid, "the claimed lease is required")
	}
	result, err := s.GetDB().ExecContext(ctx, heartbeatQualityAgentSessionActivityQuery, resourceID, at.UTC(), leaseUntil.UTC())
	if err != nil {
		return false, errors.Wrap(err, "failed to heartbeat the session activity")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the heartbeated session")
	}
	return affected > 0, nil
}

// UpdateQualityAgentSessionCompaction stores the rolling checkpoint summary that
// replaces messages up to throughSeq in the next model context.
func (s *Store) UpdateQualityAgentSessionCompaction(ctx context.Context, resourceID, summary string, throughSeq int64) (bool, error) {
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_session
		SET summary = $2, summary_through_seq = GREATEST(summary_through_seq, $3),
			revision = revision + 1, updated_at = NOW()
		WHERE resource_id = $1 AND archived_at IS NULL`, resourceID, summary, throughSeq)
	if err != nil {
		return false, errors.Wrap(err, "failed to store the session summary")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the updated session")
	}
	return affected > 0, nil
}

// ReleaseQualityAgentSessionLease clears the lease and schedules the next wakeup. It
// reports false when the session is not leased any more (for example it was archived).
func (s *Store) ReleaseQualityAgentSessionLease(ctx context.Context, resourceID string, nextWakeAt *time.Time) (bool, error) {
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_session
		SET lease_until = NULL, next_wake_at = $2,
			activity_state = $3, activity_detail = '', activity_turn = 0,
			updated_at = NOW()
		WHERE resource_id = $1 AND lease_until IS NOT NULL`,
		resourceID, nextWakeAt,
		int16(storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE))
	if err != nil {
		return false, errors.Wrap(err, "failed to release the session lease")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the released session")
	}
	return affected > 0, nil
}

// ResetStaleQualityAgentSessionLeases clears leases left by a previous process and
// counts the restart. Sessions over the restart limit are parked for a person.
func (s *Store) ResetStaleQualityAgentSessionLeases(ctx context.Context, now time.Time, restartLimit int32) (int64, error) {
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_session
		SET lease_until = NULL,
			activity_state = $4, activity_detail = '', activity_turn = 0,
			restart_count = restart_count + 1,
			state = CASE WHEN restart_count + 1 > $2 THEN $3 ELSE state END,
			blocked_code = CASE WHEN restart_count + 1 > $2 THEN 'restart-limit' ELSE blocked_code END,
			blocked_reason = CASE WHEN restart_count + 1 > $2
				THEN 'the process restarted while this session was running too many times'
				ELSE blocked_reason END,
			next_wake_at = CASE WHEN restart_count + 1 > $2 THEN NULL ELSE next_wake_at END,
			revision = revision + 1,
			updated_at = NOW()
		WHERE archived_at IS NULL AND lease_until IS NOT NULL AND lease_until <= $1`,
		now, restartLimit,
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED),
		int16(storepb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE))
	if err != nil {
		return 0, errors.Wrap(err, "failed to reset the stale session leases")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, errors.Wrap(err, "failed to count the reset session leases")
	}
	return affected, nil
}

// scanQualityAgentSession reads one quality_agent_session row without the joined
// last-activity column.
func scanQualityAgentSession(scanner rowScanner) (*QualityAgentSessionMessage, error) {
	return scanQualityAgentSessionFields(scanner, false)
}

// scanQualityAgentSessionRead reads one session row with its joined last-activity.
func scanQualityAgentSessionRead(scanner rowScanner) (*QualityAgentSessionMessage, error) {
	return scanQualityAgentSessionFields(scanner, true)
}

func scanQualityAgentSessionFields(scanner rowScanner, withLastActivity bool) (*QualityAgentSessionMessage, error) {
	var (
		message      QualityAgentSessionMessage
		targetType   int16
		state        int16
		engineState  []byte
		contextUsage []byte
		agentID      int64
		agentPrinID  int32
		mode         int16
		role         int16
		parentID     sql.NullInt64
		lastReviewed sql.NullTime
		activity     int16
	)
	dest := []any{
		&message.ID, &message.ResourceID, &message.WorkspaceID, &message.TargetGUID,
		&targetType, &message.DatabaseRef, &agentID, &agentPrinID,
		&state, &message.BlockedCode, &message.BlockedReason, &message.Revision,
		&message.WakeCount, &message.Summary,
		&message.SummaryThroughSeq, &message.ProcessedSeq, &engineState,
		&message.NextWakeAt, &message.LeaseUntil, &message.RestartCount,
		&message.CreatedAt, &message.UpdatedAt, &message.ArchivedAt,
		&mode, &role, &parentID, &message.SubagentName, &lastReviewed,
		&contextUsage, &message.ManualResumeAt,
		&activity, &message.ActivityDetail, &message.ActivityTurn, &message.ActivityAt,
		&message.ConversationID,
	}
	if withLastActivity {
		dest = append(dest, &message.LastActivityAt)
	}
	if err := scanner.Scan(dest...); err != nil {
		return nil, err
	}
	message.TargetType = storepb.MetaType(targetType)
	message.State = storepb.QualityAgentSessionState(state)
	message.ActivityState = storepb.QualityAgentActivityState(activity)
	message.AgentID = agentID
	message.AgentPrincipalID = agentPrinID
	message.Role = storepb.QualityAgentSessionRole(role)
	switch message.Role {
	case storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD:
		message.Kind = 2
	case storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB:
		message.Kind = 3
	default:
		message.Kind = 1
	}
	if parentID.Valid {
		value := parentID.Int64
		message.ParentSessionID = &value
	}
	if lastReviewed.Valid {
		value := lastReviewed.Time
		message.LastReviewedAt = &value
	}
	message.Mode = storepb.QualityAgentSessionMode(mode)
	engineStateMessage := &storepb.QualityAgentSessionEngineState{}
	if len(engineState) > 0 && string(engineState) != "{}" {
		if err := common.ProtojsonUnmarshaler.Unmarshal(engineState, engineStateMessage); err != nil {
			return nil, errors.Wrap(err, "failed to decode the session engine state")
		}
	}
	message.EngineState = engineStateMessage
	if len(contextUsage) > 0 && string(contextUsage) != "{}" {
		usage := &storepb.QualityAgentSessionContextUsage{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(contextUsage, usage); err != nil {
			return nil, errors.Wrap(err, "failed to decode the session context usage")
		}
		message.ContextUsage = usage
	}
	return &message, nil
}

// AdvanceQualityAgentSessionWake makes a runnable session due now without touching
// its lease (a wake already running keeps it) or its state. A retryably blocked
// session is runnable too: an owner message or event after the token limit is raised
// must be able to wake it, and the runner re-checks the limit and re-blocks it if it
// is still spent. Non-retryable blocks (a person's decision, the subagent wake guard)
// stay parked.
func (s *Store) AdvanceQualityAgentSessionWake(ctx context.Context, resourceID string, now time.Time) (bool, error) {
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_session
		SET next_wake_at = LEAST(COALESCE(next_wake_at, $2), $2), updated_at = NOW()
		WHERE resource_id = $1 AND archived_at IS NULL
			AND (state = $3 OR (state = $4 AND blocked_code = ANY($5)))`,
		resourceID, now,
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED),
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED),
		pq.Array(retryableSessionBlockedCodes()))
	if err != nil {
		return false, errors.Wrap(err, "failed to advance the session wake")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the advanced session")
	}
	return affected > 0, nil
}

// UpdateQualityAgentSessionMode switches a session between monitoring and triage. It
// does not touch the wake schedule; the caller decides whether the change is due now.
func (s *Store) UpdateQualityAgentSessionMode(ctx context.Context, resourceID string, mode storepb.QualityAgentSessionMode) (bool, error) {
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_session
		SET mode = $2, revision = revision + 1, updated_at = NOW()
		WHERE resource_id = $1 AND archived_at IS NULL`, resourceID, int16(mode))
	if err != nil {
		return false, errors.Wrap(err, "failed to update the session mode")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the updated session mode")
	}
	return affected > 0, nil
}

// EnsureQualityAgentConversation returns the agent's one LEAD session, creating it
// on first use. The partial unique index makes concurrent creates converge.
func (s *Store) EnsureQualityAgentConversation(ctx context.Context, workspaceID string, agentID int64) (*QualityAgentSessionMessage, error) {
	if workspaceID == "" || agentID <= 0 {
		return nil, common.Errorf(common.Invalid, "a workspace id and agent id are required")
	}
	if existing, err := s.GetQualityAgentConversation(ctx, agentID); err != nil {
		return nil, err
	} else if existing != nil {
		return existing, nil
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the conversation id")
	}
	room, err := s.EnsureOwnerConversation(ctx, workspaceID, agentID)
	if err != nil {
		return nil, err
	}
	_, err = s.GetDB().ExecContext(ctx, `
		INSERT INTO quality_agent_session
			(resource_id, workspace_id, target_guid, target_type, database_ref, agent_id,
			 conversation_id, role, parent_session_id, subagent_name, state, next_wake_at, mode)
		VALUES ($1, $2, '', 0, '', $3, $4, $5, NULL, '', $6, NULL, $7)
		ON CONFLICT (agent_id) WHERE archived_at IS NULL AND role = 1 DO NOTHING`,
		resourceID, workspaceID, agentID, room.ID,
		int16(storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD),
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED),
		int16(storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_UNSPECIFIED))
	if err != nil {
		return nil, errors.Wrap(err, "failed to create the agent conversation")
	}
	return s.GetQualityAgentConversation(ctx, agentID)
}

// EnsureQualityAgentCollabSession returns the agent's one group-lane session,
// creating it due now on first use. The partial unique index makes concurrent
// creates converge.
func (s *Store) EnsureQualityAgentCollabSession(ctx context.Context, workspaceID string, agentID int64) (*QualityAgentSessionMessage, error) {
	if workspaceID == "" || agentID <= 0 {
		return nil, common.Errorf(common.Invalid, "a workspace id and agent id are required")
	}
	if existing, err := s.GetQualityAgentCollabSession(ctx, agentID); err != nil {
		return nil, err
	} else if existing != nil {
		return existing, nil
	}
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate the collab session id")
	}
	if _, err := s.GetDB().ExecContext(ctx, `
		INSERT INTO quality_agent_session
			(resource_id, workspace_id, target_guid, target_type, database_ref, agent_id,
			 conversation_id, role, parent_session_id, subagent_name, state, next_wake_at, mode)
		VALUES ($1, $2, '', 0, '', $3, NULL, $4, NULL, '', $5, NOW(), $6)
		ON CONFLICT (agent_id) WHERE archived_at IS NULL AND role = 3 DO NOTHING`,
		resourceID, workspaceID, agentID,
		int16(storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB),
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED),
		int16(storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_UNSPECIFIED)); err != nil {
		return nil, errors.Wrap(err, "failed to create the collab session")
	}
	return s.GetQualityAgentCollabSession(ctx, agentID)
}

// GetQualityAgentCollabSession reads the agent's active COLLAB session; nil
// means none has been created yet.
func (s *Store) GetQualityAgentCollabSession(ctx context.Context, agentID int64) (*QualityAgentSessionMessage, error) {
	if agentID <= 0 {
		return nil, common.Errorf(common.Invalid, "an agent id is required")
	}
	message, err := scanQualityAgentSession(s.GetDB().QueryRowContext(ctx, `
		SELECT `+qualityAgentSessionColumns+` FROM quality_agent_session
		WHERE agent_id = $1 AND role = 3 AND archived_at IS NULL
		ORDER BY id DESC LIMIT 1`, agentID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the collab session")
	}
	return message, nil
}

// WakeQualityAgentCollabSession makes the agent's group-lane session due now.
// The wake hint is best-effort: the durable unread rooms remain the source of
// truth. An already-running session keeps its lease; a retryably blocked session
// (including a spent workspace token limit) becomes due so the runner re-checks it.
func (s *Store) WakeQualityAgentCollabSession(ctx context.Context, workspaceID string, agentID int64, now time.Time) error {
	session, err := s.EnsureQualityAgentCollabSession(ctx, workspaceID, agentID)
	if err != nil {
		return err
	}
	if session == nil {
		return nil
	}
	if _, err := s.AdvanceQualityAgentSessionWake(ctx, session.ResourceID, now); err != nil {
		return errors.Wrap(err, "failed to advance the collab session wake")
	}
	return nil
}

// HasDueQualityAgentLeadSession reports whether the agent's owner-lane session
// is due now. The group lane uses it to yield to the owner lane: a due LEAD
// wake always runs before a COLLAB wake of the same agent.
func (s *Store) HasDueQualityAgentLeadSession(ctx context.Context, agentID int64, now time.Time) (bool, error) {
	if agentID <= 0 {
		return false, common.Errorf(common.Invalid, "an agent id is required")
	}
	var found int
	err := s.GetDB().QueryRowContext(ctx, `
		SELECT 1 FROM quality_agent_session
		WHERE agent_id = $1 AND role = 1 AND archived_at IS NULL
		  AND next_wake_at IS NOT NULL AND next_wake_at <= $2
		  AND (state = $3 OR (state = $4 AND blocked_code = ANY($5)))
		LIMIT 1`, agentID, now.UTC(),
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED),
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED),
		pq.Array(retryableSessionBlockedCodes())).Scan(&found)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, errors.Wrap(err, "failed to check the due lead session")
	}
	return true, nil
}

// GetQualityAgentSubagentByAddress resolves a model-facing name, target GUID or
// session resource name to one live subagent of the agent.
func (s *Store) GetQualityAgentSubagentByAddress(ctx context.Context, agentID int64, address string) (*QualityAgentSessionMessage, error) {
	if agentID <= 0 || address == "" {
		return nil, nil
	}
	// Accept the full resource name as well as the model-facing short name: the lead
	// reads names like workspaces/{ws}/qualityAgentSessions/{id} from lists.
	if index := strings.LastIndex(address, "/"); index >= 0 {
		address = address[index+1:]
	}
	message, err := scanQualityAgentSession(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentSessionColumns+` FROM quality_agent_session
		 WHERE agent_id = $1 AND role = 2 AND archived_at IS NULL
		   AND (subagent_name = $2 OR target_guid = $2 OR resource_id = $2)
		 ORDER BY id DESC LIMIT 1`, agentID, address))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to resolve the subagent address")
	}
	return message, nil
}

// leadWakeCoalesceDelay is the debounce an agent-to-agent message adds before it
// makes the lead due. Parallel subagent reports otherwise wake the lead once per
// report, and every wake is a publication opportunity; a short delay lets the batch
// land in one wake and be read together. An owner's message takes the API path and
// wakes the lead immediately.
const leadWakeCoalesceDelay = time.Minute

// deliverQualityAgentMessageQuery makes the recipient due at the delivered instant,
// preserving an earlier due time. The coalesced instant is computed in Go so the
// policy is testable without a database.
const deliverQualityAgentMessageQuery = `
		UPDATE quality_agent_session
		SET next_wake_at = LEAST(COALESCE(next_wake_at, $2), $2), updated_at = NOW()
		WHERE id = $1 AND archived_at IS NULL`

// qualityAgentDeliveryWakeAt returns the instant a delivered message makes its
// recipient due. The lead is the one conversation that must batch parallel reports;
// a target session is woken at once.
func qualityAgentDeliveryWakeAt(role storepb.QualityAgentSessionRole, now time.Time) time.Time {
	if role == storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD {
		return now.Add(leadWakeCoalesceDelay)
	}
	return now
}

// DeliverQualityAgentMessage appends one agent-to-agent message and makes the
// recipient due. It is the only cross-session delivery path.
func (s *Store) DeliverQualityAgentMessage(ctx context.Context, session *QualityAgentSessionMessage, input *QualityAgentTranscriptMessage) (*QualityAgentTranscriptMessage, error) {
	if session == nil || input == nil || input.SessionID == 0 {
		return nil, common.Errorf(common.Invalid, "a message needs a session")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin the delivery transaction")
	}
	defer func() { _ = tx.Rollback() }()
	message, err := s.appendQualityAgentTranscriptTx(ctx, tx, input)
	if err != nil {
		return nil, err
	}
	due := qualityAgentDeliveryWakeAt(session.Role, time.Now().UTC())
	result, err := tx.ExecContext(ctx, deliverQualityAgentMessageQuery, session.ID, due)
	if err != nil {
		return nil, errors.Wrap(err, "failed to wake the message recipient")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, errors.Wrap(err, "failed to count the delivered recipient")
	}
	if affected == 0 {
		return nil, common.Errorf(common.Conflict, "the message recipient is archived")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit the delivery")
	}
	return message, nil
}

// HasActionableQualityExecutionsSince reports whether a target produced a failure,
// error or not-evaluated verdict after the last deterministic review.
func (s *Store) HasActionableQualityExecutionsSince(ctx context.Context, targetGUID string, since time.Time) (bool, error) {
	if targetGUID == "" {
		return false, nil
	}
	var exists bool
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM quality_execution
			WHERE target_guid = $1 AND COALESCE(finished_at, started_at) > $2
			  AND status IN ($3, $4, $5)
		)`, targetGUID, since,
		int16(storepb.QualityStatus_QUALITY_STATUS_FAIL),
		int16(storepb.QualityStatus_QUALITY_STATUS_ERROR),
		int16(storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED)).Scan(&exists); err != nil {
		return false, errors.Wrap(err, "failed to read the actionable executions")
	}
	return exists, nil
}

// GetQualityAgentConversation reads the agent's front-office conversation; nil when
// it has not been created yet.
func (s *Store) GetQualityAgentConversation(ctx context.Context, agentID int64) (*QualityAgentSessionMessage, error) {
	message, err := scanQualityAgentSession(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentSessionColumns+` FROM quality_agent_session
		 WHERE agent_id = $1 AND role = 1 AND archived_at IS NULL
		 ORDER BY id DESC LIMIT 1`, agentID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the agent conversation")
	}
	return message, nil
}

// ListQualityAgentSessionsByIDs reads sessions by internal id for a batch of
// readers, so an attention list can render each target without a query per row.
func (s *Store) ListQualityAgentSessionsByIDs(ctx context.Context, workspaceID string, ids []int64) (map[int64]*QualityAgentSessionMessage, error) {
	sessions := map[int64]*QualityAgentSessionMessage{}
	if len(ids) == 0 {
		return sessions, nil
	}
	rows, err := s.GetDB().QueryContext(ctx,
		`SELECT `+qualityAgentSessionColumns+` FROM quality_agent_session
		 WHERE workspace_id = $1 AND id = ANY($2)`,
		workspaceID, pq.Array(ids))
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent sessions by id")
	}
	defer rows.Close()
	for rows.Next() {
		session, err := scanQualityAgentSession(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan a quality agent session")
		}
		sessions[session.ID] = session
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the quality agent sessions")
	}
	return sessions, nil
}

// GetQualityAgentSessionByID reads one session by row id; nil means absent.
func (s *Store) GetQualityAgentSessionByID(ctx context.Context, id int64) (*QualityAgentSessionMessage, error) {
	if id <= 0 {
		return nil, nil
	}
	message, err := scanQualityAgentSession(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentSessionColumns+` FROM quality_agent_session WHERE id = $1`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the quality agent session")
	}
	return message, nil
}

// ListQualityAgentSessionsByBlockedCode reads sessions parked with one code, used
// by the runner to escalate restart-limit sessions that the lease sweep parked.
func (s *Store) ListQualityAgentSessionsByBlockedCode(ctx context.Context, code string, limit int) ([]*QualityAgentSessionMessage, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.GetDB().QueryContext(ctx,
		`SELECT `+qualityAgentSessionColumns+` FROM quality_agent_session
		 WHERE archived_at IS NULL AND blocked_code = $1
		 ORDER BY updated_at DESC LIMIT $2`, code, limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the blocked quality agent sessions")
	}
	defer rows.Close()
	var sessions []*QualityAgentSessionMessage
	for rows.Next() {
		session, err := scanQualityAgentSession(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan a blocked quality agent session")
		}
		sessions = append(sessions, session)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the blocked quality agent sessions")
	}
	return sessions, nil
}
