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
	// ManualResumeAt is set when a person resumed a blocked session. The next wake spends it to
	// bypass the hourly budget once, so "resume" cannot be silently undone by the budget it was
	// meant to override.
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
	// Attachments are the files this row delivers, in render order. Only an
	// ASSISTANT/OWNER row may carry them; the append validates it.
	Attachments []*QualityAgentFile
	// Reports are the durable reports this row delivers, in render order. Only an
	// ASSISTANT/OWNER row may carry them, and the append re-reads each row.
	Reports   []*ReportMessage
	CreatedAt time.Time
}

const qualityAgentSessionColumns = `id, resource_id, workspace_id, target_guid, target_type,
	database_ref, agent_id,
	COALESCE((SELECT principal_id FROM quality_agent WHERE quality_agent.id = agent_id), 0) AS agent_principal_id,
	state, blocked_code, blocked_reason, revision, wake_count, summary,
	summary_through_seq, processed_seq, engine_state, next_wake_at, lease_until,
	restart_count, created_at, updated_at, archived_at, mode, role, parent_session_id,
	subagent_name, last_reviewed_at, context_usage, manual_resume_at,
	activity_state, activity_detail, activity_turn, activity_at`

// qualityAgentSessionReadColumns adds the newest message timestamp the list and detail
// readers show as "last activity".
const qualityAgentSessionReadColumns = qualityAgentSessionColumns + `,
	(SELECT MAX(m.created_at) FROM quality_agent_message m WHERE m.session_id = quality_agent_session.id) AS last_activity_at`

const qualityAgentTranscriptColumns = `id, session_id, workspace_id, seq, wake, turn, role,
	origin, content, reasoning, tool_calls, tool_call_id, tool_name, reference, tokens, error,
	truncated, idempotency_key, sender_session_id, sender_name, intent, audience, reply_to,
	created_at`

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
		if input.Kind == 2 {
			role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD
		} else {
			role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT
		}
	}
	parent := input.ParentSessionID
	name := strings.TrimSpace(input.SubagentName)
	if role == storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD {
		if input.TargetGUID != "" {
			return nil, common.Errorf(common.Invalid, "the lead session has no target")
		}
		parent = nil
		name = ""
	} else {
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
			 role, parent_session_id, subagent_name, state, next_wake_at, mode)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, COALESCE($11, NOW()), $12)
		RETURNING `+qualityAgentSessionColumns,
		resourceID, input.WorkspaceID, input.TargetGUID, int16(input.TargetType),
		input.DatabaseRef, input.AgentID,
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

// validateSubagentName enforces the model-facing format and the reserved root name.
func validateSubagentName(name string) error {
	if name == "" {
		return common.Errorf(common.Invalid, "a subagent name is required")
	}
	if name == "lead" {
		return common.Errorf(common.Invalid, "%q is reserved for the lead", name)
	}
	if len(name) > 32 {
		return common.Errorf(common.Invalid, "a subagent name is at most 32 characters")
	}
	for index, char := range name {
		if index == 0 {
			if char < 'a' || char > 'z' {
				return common.Errorf(common.Invalid, "a subagent name starts with a lower-case letter")
			}
			continue
		}
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '-' {
			return common.Errorf(common.Invalid, "a subagent name uses lower-case letters, digits or hyphens")
		}
	}
	return nil
}

// allocateSubagentNameTx reuses the target's historical name, then picks the next free
// live name. The caller holds the per-agent advisory lock.
func allocateSubagentNameTx(ctx context.Context, tx *sql.Tx, agentID int64, targetGUID string) (string, error) {
	var historical string
	err := tx.QueryRowContext(ctx, `
		SELECT subagent_name FROM quality_agent_session
		WHERE agent_id = $1 AND target_guid = $2 AND role = 2 AND subagent_name <> ''
		ORDER BY id DESC LIMIT 1`, agentID, targetGUID).Scan(&historical)
	if err == nil && historical != "" && historical != "lead" {
		return historical, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", errors.Wrap(err, "failed to read the target's historical subagent name")
	}
	base := subagentNameBase(targetGUID)
	rows, err := tx.QueryContext(ctx, `
		SELECT subagent_name FROM quality_agent_session
		WHERE agent_id = $1 AND role = 2 AND archived_at IS NULL AND subagent_name <> ''`,
		agentID)
	if err != nil {
		return "", errors.Wrap(err, "failed to read the existing subagent names")
	}
	defer rows.Close()
	taken := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return "", errors.Wrap(err, "failed to scan a subagent name")
		}
		taken[name] = true
	}
	if err := rows.Err(); err != nil {
		return "", errors.Wrap(err, "failed to iterate the subagent names")
	}
	for i := 1; ; i++ {
		candidate := base
		if i > 1 {
			candidate = base + "-" + strconv.Itoa(i)
		}
		if candidate != "lead" && !taken[candidate] {
			return candidate, nil
		}
	}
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
		role := storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT
		if find.Kind == 2 {
			role = storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD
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
// than about a decision: a budget window, a transient internal error, a concurrency limit. The agent
// may not park a session for anything else — a decision belongs to a case, which the attention list
// tracks, while a parked session silenced every target it covered and no event could wake it.
func QualityAgentSessionBlockedCodeInfrastructure(code string) bool {
	return QualityAgentSessionBlockedCodeRetryable(code)
}

// QualityAgentSessionBlockedCodeRetryable reports whether a block is transient (a
// budget window, a transient internal error). The check runner uses it to keep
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

// MarkQualityAgentSessionManualResume records that a person resumed a blocked session. The next
// budget check spends the marker to allow one wake; it is not a permanent exemption.
func (s *Store) MarkQualityAgentSessionManualResume(ctx context.Context, resourceID string, at time.Time) error {
	if _, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_session SET manual_resume_at = $2, updated_at = NOW()
		WHERE resource_id = $1 AND archived_at IS NULL`, resourceID, at.UTC()); err != nil {
		return errors.Wrap(err, "failed to record a manual resume")
	}
	return nil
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
// actionable. It writes no transcript row and spends no token or wake budget.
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

// countRunningQualityAgentSubagentsQuery is the background digest on the agent home: a
// target session with a live lease is doing work, and the lead is not.
// The role is a literal so the partial index on the leased target set can be used;
// the count is proportional to running wakes, not to the agent's discovered targets.
const countRunningQualityAgentSubagentsQuery = `
	SELECT COUNT(*) FROM quality_agent_session
	WHERE agent_id = $1 AND archived_at IS NULL AND role = 2 AND lease_until > $2`

// CountRunningQualityAgentSubagents counts the agent's target sessions with a live
// lease. It reads the session table only and is not the agent's status.
func (s *Store) CountRunningQualityAgentSubagents(ctx context.Context, agentID int64, now time.Time) (int32, error) {
	if agentID <= 0 {
		return 0, common.Errorf(common.Invalid, "an agent id is required")
	}
	var total int64
	if err := s.GetDB().QueryRowContext(ctx, countRunningQualityAgentSubagentsQuery,
		agentID, now.UTC()).Scan(&total); err != nil {
		return 0, errors.Wrap(err, "failed to count the running subagent sessions")
	}
	return int32(total), nil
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
func (*Store) appendQualityAgentTranscriptTx(ctx context.Context, tx *sql.Tx, input *QualityAgentTranscriptMessage) (*QualityAgentTranscriptMessage, error) {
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
			input.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK:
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
	var sessionID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM quality_agent_session WHERE id = $1 FOR UPDATE`,
		input.SessionID).Scan(&sessionID); err != nil {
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
			 sender_session_id, sender_name, intent, audience, reply_to)
		VALUES ($1, $2,
			(SELECT COALESCE(MAX(seq), 0) + 1 FROM quality_agent_message WHERE session_id = $1),
			$3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)
		RETURNING `+qualityAgentTranscriptColumns,
		input.SessionID, input.WorkspaceID, input.Wake, input.Turn, int16(input.Role),
		int16(input.Origin), input.Content, input.Reasoning, toolCalls, input.ToolCallID,
		input.ToolName, input.Reference, input.Tokens, input.Error, input.Truncated,
		input.IdempotencyKey, input.SenderSessionID, input.SenderName,
		int16(input.Intent), int16(input.Audience), input.ReplyTo))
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
		WHERE session_id = $1 AND seq > $2 AND role = $3 AND origin IN ($4, $5, $6, $7)
			AND idempotency_key NOT LIKE $8`

// MaxQualityAgentInputSeqAfter is the highest seq of an external input (event or
// person's question) after the given watermark. The runner compares it with the wake's
// consumed watermark to decide whether another wake is immediately due; transcript rows
// the engine writes (assistant, tool, engine) must never count, and neither must the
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
	// (user + ASK) or an assistant answer. It is applied in SQL so pagination and the
	// after_seq watermark count only visible rows.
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
		where += ` AND role = $` + strconv.Itoa(len(args)-4) + ` AND origin IN ($` +
			strconv.Itoa(len(args)-3) + `, $` + strconv.Itoa(len(args)-2) + `, $` +
			strconv.Itoa(len(args)-1) + `, $` + strconv.Itoa(len(args)) + `)`
	}
	if find.FrontOfficeOnly {
		args = append(args, int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER))
		args = append(args, int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK))
		args = append(args, int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT))
		args = append(args, int16(storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER))
		where += ` AND ((role = $` + strconv.Itoa(len(args)-3) + ` AND origin = $` +
			strconv.Itoa(len(args)-2) + `) OR (role = $` + strconv.Itoa(len(args)-1) +
			` AND audience = $` + strconv.Itoa(len(args)) + `))`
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

// SumQualityAgentSessionTokensSince is one agent's total token spend since an
// instant. It is not the ceiling the runner enforces: subagents are held to the
// subagent share (SumQualityAgentSubagentTokensSince), because the lead keeps a
// reserve so it can still answer the owner.
func (s *Store) SumQualityAgentSessionTokensSince(ctx context.Context, workspaceID string, agentID int64, since time.Time) (int64, error) {
	var total int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COALESCE(SUM(m.tokens), 0)
		FROM quality_agent_message m
		JOIN quality_agent_session s ON s.id = m.session_id
		WHERE m.workspace_id = $1 AND s.agent_id = $2 AND m.created_at > $3`,
		workspaceID, agentID, since).Scan(&total); err != nil {
		return 0, errors.Wrap(err, "failed to sum the session tokens")
	}
	return total, nil
}

// SumQualityAgentSubagentTokensSince is the subagent share of the token budget. The
// lead's coordination is reserved from the same hourly total, so the subagents are
// held to four fifths and the lead can still answer the owner.
func (s *Store) SumQualityAgentSubagentTokensSince(ctx context.Context, workspaceID string, agentID int64, since time.Time) (int64, error) {
	var total int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COALESCE(SUM(m.tokens), 0)
		FROM quality_agent_message m
		JOIN quality_agent_session s ON s.id = m.session_id
		WHERE m.workspace_id = $1 AND s.agent_id = $2 AND m.created_at > $3
			AND s.role = $4`,
		workspaceID, agentID, since,
		int16(storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT)).Scan(&total); err != nil {
		return 0, errors.Wrap(err, "failed to sum the subagent tokens")
	}
	return total, nil
}

// CountQualityAgentSessionWakesSince counts the wakes one agent's target sessions performed since
// an instant: the wake budget's read.
//
// Only a wake counts. An event message is not a wake — a dozen events are folded into one wake, and
// they have their own per-session ceiling (CountQualityAgentSessionEventsSince). Counting each event
// here let a burst of perception spend the capacity to think, which parked the session exactly when
// it had something to act on.
func (s *Store) CountQualityAgentSessionWakesSince(ctx context.Context, workspaceID string, agentID int64, since time.Time) (int64, error) {
	var total int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM quality_agent_message m
		JOIN quality_agent_session s ON s.id = m.session_id
		WHERE m.workspace_id = $1 AND s.agent_id = $2 AND m.created_at > $3
			AND s.role = 2
			AND m.origin = $4`, workspaceID, agentID, since,
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE)).Scan(&total); err != nil {
		return 0, errors.Wrap(err, "failed to count the session wakes")
	}
	return total, nil
}

// scanQualityAgentSession reads one quality_agent_session row without the joined
// last-activity column.
func scanQualityAgentSession(scanner interface{ Scan(dest ...any) error }) (*QualityAgentSessionMessage, error) {
	return scanQualityAgentSessionFields(scanner, false)
}

// scanQualityAgentSessionRead reads one session row with its joined last-activity.
func scanQualityAgentSessionRead(scanner interface{ Scan(dest ...any) error }) (*QualityAgentSessionMessage, error) {
	return scanQualityAgentSessionFields(scanner, true)
}

func scanQualityAgentSessionFields(scanner interface{ Scan(dest ...any) error }, withLastActivity bool) (*QualityAgentSessionMessage, error) {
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
	if message.Role == storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD {
		message.Kind = 2
	} else {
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

// scanQualityAgentMessage reads one quality_agent_message row.
func scanQualityAgentTranscript(scanner interface{ Scan(dest ...any) error }) (*QualityAgentTranscriptMessage, error) {
	var (
		message   QualityAgentTranscriptMessage
		role      int16
		origin    int16
		toolCalls []byte
		senderID  sql.NullInt64
		intent    int16
		audience  int16
	)
	if err := scanner.Scan(
		&message.ID, &message.SessionID, &message.WorkspaceID, &message.Seq, &message.Wake,
		&message.Turn, &role, &origin, &message.Content, &message.Reasoning, &toolCalls,
		&message.ToolCallID, &message.ToolName, &message.Reference, &message.Tokens,
		&message.Error, &message.Truncated, &message.IdempotencyKey, &senderID,
		&message.SenderName, &intent, &audience, &message.ReplyTo, &message.CreatedAt,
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

// AdvanceQualityAgentSessionWake makes an enabled session due now without touching its
// lease (a wake already running keeps it) or its state. An event or a person's message
// uses it to request an immediate wake.
func (s *Store) AdvanceQualityAgentSessionWake(ctx context.Context, resourceID string, now time.Time) (bool, error) {
	result, err := s.GetDB().ExecContext(ctx, `
		UPDATE quality_agent_session
		SET next_wake_at = LEAST(COALESCE(next_wake_at, $2), $2), updated_at = NOW()
		WHERE resource_id = $1 AND archived_at IS NULL AND state = $3`,
		resourceID, now,
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED))
	if err != nil {
		return false, errors.Wrap(err, "failed to advance the session wake")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, "failed to count the advanced session")
	}
	return affected > 0, nil
}

// CountQualityAgentSessionEventsSince counts the events appended to one session since
// one instant, the per-session event cap that keeps a storm of failing checks from
// flooding one conversation.
func (s *Store) CountQualityAgentSessionEventsSince(ctx context.Context, sessionID int64, since time.Time) (int64, error) {
	var count int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quality_agent_message
		WHERE session_id = $1 AND created_at > $2 AND origin = $3`,
		sessionID, since,
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_EVENT)).Scan(&count); err != nil {
		return 0, errors.Wrap(err, "failed to count the session events")
	}
	return count, nil
}

// CountQualityAgentSessionsCreatedSince counts the target sessions an agent created
// since a time. The enrollment admission path uses it to bound new sessions per hour.
func (s *Store) CountQualityAgentSessionsCreatedSince(ctx context.Context, workspaceID string, agentID int64, since time.Time) (int, error) {
	var count int
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quality_agent_session
		WHERE workspace_id = $1 AND agent_id = $2 AND role = 2 AND created_at > $3`,
		workspaceID, agentID, since).Scan(&count); err != nil {
		return 0, errors.Wrap(err, "failed to count the sessions created since")
	}
	return count, nil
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
	_, err = s.GetDB().ExecContext(ctx, `
		INSERT INTO quality_agent_session
			(resource_id, workspace_id, target_guid, target_type, database_ref, agent_id,
			 role, parent_session_id, subagent_name, state, next_wake_at, mode)
		VALUES ($1, $2, '', 0, '', $3, $4, NULL, '', $5, NULL, $6)
		ON CONFLICT (agent_id) WHERE archived_at IS NULL AND role = 1 DO NOTHING`,
		resourceID, workspaceID, agentID,
		int16(storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD),
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED),
		int16(storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_UNSPECIFIED))
	if err != nil {
		return nil, errors.Wrap(err, "failed to create the agent conversation")
	}
	return s.GetQualityAgentConversation(ctx, agentID)
}

// AllocateSubagentName returns a stable, model-facing name for one target. Callers
// persist it; the live-session unique index is the concurrency guard.
func (s *Store) AllocateSubagentName(ctx context.Context, agentID int64, targetGUID string) (string, error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return "", errors.Wrap(err, "failed to begin the name allocation transaction")
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`,
		fmt.Sprintf("quality-agent-session-name:%d", agentID)); err != nil {
		return "", errors.Wrap(err, "failed to serialize the subagent name allocation")
	}
	name, err := allocateSubagentNameTx(ctx, tx, agentID, targetGUID)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", errors.Wrap(err, "failed to commit the name allocation")
	}
	return name, nil
}

// subagentNameBase derives a lower-case ASCII name from the target's object segment.
func subagentNameBase(targetGUID string) string {
	segments := common.SplitMetaGUID(targetGUID)
	segment := ""
	for i := len(segments) - 1; i >= 0; i-- {
		if segments[i] != "" {
			segment = segments[i]
			break
		}
	}
	var builder strings.Builder
	lastHyphen := false
	for _, char := range strings.ToLower(segment) {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9':
			_, _ = builder.WriteRune(char)
			lastHyphen = false
		default:
			if builder.Len() > 0 && !lastHyphen {
				_ = builder.WriteByte('-')
				lastHyphen = true
			}
		}
	}
	name := strings.Trim(builder.String(), "-")
	if len(name) > 24 {
		name = strings.TrimRight(name[:24], "-")
	}
	if name == "" || name[0] < 'a' || name[0] > 'z' || name == "lead" {
		return "target"
	}
	return name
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

// CountQualityAgentConversationMessagesSince counts the owner's questions in one
// agent's conversation since an instant, the per-agent message budget.
func (s *Store) CountQualityAgentConversationMessagesSince(ctx context.Context, agentID int64, since time.Time) (int64, error) {
	var total int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM quality_agent_message m
		JOIN quality_agent_session s ON s.id = m.session_id
		WHERE s.agent_id = $1 AND s.role = 1 AND m.created_at > $2
			AND m.role = $3 AND m.origin = $4`,
		agentID, since,
		int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK)).Scan(&total); err != nil {
		return 0, errors.Wrap(err, "failed to count the agent conversation messages")
	}
	return total, nil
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
