package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// QualityAgentUsageDayRow is one calendar day of an agent's token ledger. The day
// label is cut in the zone the query was given, so it is the owner-facing day, not a
// UTC day.
type QualityAgentUsageDayRow struct {
	// Date is YYYY-MM-DD in the queried time zone.
	Date           string
	TotalTokens    int64
	SubagentTokens int64
	Wakes          int32
	ActiveSessions int32
}

// QualityAgentUsageSessionRow is one session's share of the current day's spend,
// with the session row a reader needs to render its state.
type QualityAgentUsageSessionRow struct {
	Session     *QualityAgentSessionMessage
	TodayTokens int64
	TodayWakes  int32
}

// qualityAgentUsageSessionColumns qualifies the session columns for a query that
// joins the transcript. The unqualified package constant would be ambiguous once
// quality_agent_message joins the session table.
const qualityAgentUsageSessionColumns = `s.id, s.resource_id, s.workspace_id, s.target_guid, s.target_type,
	s.database_ref, s.agent_id,
	COALESCE((SELECT principal_id FROM quality_agent WHERE quality_agent.id = s.agent_id), 0) AS agent_principal_id,
	s.state, s.blocked_code, s.blocked_reason, s.revision, s.wake_count, s.summary,
	s.summary_through_seq, s.processed_seq, s.engine_state, s.next_wake_at, s.lease_until,
	s.restart_count, s.created_at, s.updated_at, s.archived_at, s.mode, s.role, s.parent_session_id,
	s.subagent_name, s.last_reviewed_at, s.context_usage, s.manual_resume_at,
	s.activity_state, s.activity_detail, s.activity_turn, s.activity_at`

// SumQualityAgentTokensByDay aggregates one agent's transcript into calendar days in
// timeZone. Days without a message are absent from the result; the caller fills them
// from the window it asked for, which keeps the series contiguous at the API edge.
//
// A session may be archived and still have spent tokens: the query reads the agent's
// sessions without an archived filter, so archived work is counted rather than
// forgotten.
//
// The shape matters: aggregating the transcript straight into days sorts every message
// row (hundreds of thousands on a busy agent). The lateral per-session pre-aggregation
// keeps only one row per session-day, and with
// idx_quality_agent_message_session_created it runs as an index-only scan over just
// this agent's sessions. Dropping that index degrades the read to a sequential scan of
// the whole table; it is the usage read's dependency, not a discretionary index.
func (s *Store) SumQualityAgentTokensByDay(ctx context.Context, workspaceID string, agentID int64, from, to time.Time, timeZone string) ([]*QualityAgentUsageDayRow, error) {
	if workspaceID == "" || agentID <= 0 {
		return nil, common.Errorf(common.Invalid, "a workspace and an agent are required")
	}
	if timeZone == "" {
		timeZone = "UTC"
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		WITH agent_sessions AS MATERIALIZED (
			SELECT id, role FROM quality_agent_session
			WHERE workspace_id = $1 AND agent_id = $2
		)
		SELECT day,
			COALESCE(SUM(total_tokens), 0)    AS total_tokens,
			COALESCE(SUM(subagent_tokens), 0) AS subagent_tokens,
			COALESCE(SUM(wakes), 0)           AS wakes,
			COUNT(*)                          AS active_sessions
		FROM (
			SELECT to_char((m.created_at AT TIME ZONE $4)::date, 'YYYY-MM-DD') AS day,
				SUM(m.tokens) AS total_tokens,
				CASE WHEN s.role = $5 THEN SUM(m.tokens) ELSE 0 END AS subagent_tokens,
				COUNT(*) FILTER (WHERE m.origin = $6) AS wakes
			FROM agent_sessions s
			CROSS JOIN LATERAL (
				SELECT m.created_at, m.tokens, m.origin
				FROM quality_agent_message m
				WHERE m.session_id = s.id
					AND m.created_at >= $3 AND m.created_at < $7
			) m
			GROUP BY s.id, s.role, 1
		) per_session_day
		GROUP BY 1
		ORDER BY 1`,
		workspaceID, agentID, from, timeZone,
		int16(storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE),
		to)
	if err != nil {
		return nil, errors.Wrap(err, "failed to sum the agent tokens by day")
	}
	defer rows.Close()
	var days []*QualityAgentUsageDayRow
	for rows.Next() {
		day := &QualityAgentUsageDayRow{}
		if err := rows.Scan(&day.Date, &day.TotalTokens, &day.SubagentTokens, &day.Wakes, &day.ActiveSessions); err != nil {
			return nil, errors.Wrap(err, "failed to scan an agent usage day")
		}
		days = append(days, day)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the agent usage days")
	}
	return days, nil
}

// ListQualityAgentUsageSessions lists the sessions that spent or woke during the
// window, the sessions running right now, and the lead, each with its window spend.
// It is bounded by limit; truncated reports that more sessions qualified. A retrying
// blocked session is included through its lease, not through a state read.
func (s *Store) ListQualityAgentUsageSessions(ctx context.Context, workspaceID string, agentID int64, from, to, now time.Time, limit int) ([]*QualityAgentUsageSessionRow, bool, error) {
	if workspaceID == "" || agentID <= 0 {
		return nil, false, common.Errorf(common.Invalid, "a workspace and an agent are required")
	}
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+qualityAgentUsageSessionColumns+`,
			COALESCE(SUM(m.tokens), 0)                          AS today_tokens,
			COALESCE(COUNT(*) FILTER (WHERE m.origin = $6), 0)  AS today_wakes
		FROM quality_agent_session s
		LEFT JOIN quality_agent_message m
			ON m.session_id = s.id AND m.created_at >= $3 AND m.created_at < $4
		WHERE s.workspace_id = $1 AND s.agent_id = $2
			AND (s.role = $5 OR m.id IS NOT NULL OR s.lease_until > $7)
		GROUP BY s.id
		ORDER BY (s.role = $5) DESC, today_tokens DESC, s.subagent_name ASC
		LIMIT $8`,
		workspaceID, agentID, from, to,
		int16(storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE),
		now, limit+1)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to list the agent usage sessions")
	}
	defer rows.Close()
	var sessions []*QualityAgentUsageSessionRow
	for rows.Next() {
		session, err := scanQualityAgentUsageSession(rows)
		if err != nil {
			return nil, false, errors.Wrap(err, "failed to scan an agent usage session")
		}
		sessions = append(sessions, session)
	}
	if err := rows.Err(); err != nil {
		return nil, false, errors.Wrap(err, "failed to iterate the agent usage sessions")
	}
	truncated := len(sessions) > limit
	if truncated {
		sessions = sessions[:limit]
	}
	return sessions, truncated, nil
}

// CountQualityAgentRunningSessions counts the agent's sessions with a live lease,
// the lead included. CountRunningQualityAgentSubagents is a different question: it
// deliberately excludes the lead because it is the activity badge's background digest.
func (s *Store) CountQualityAgentRunningSessions(ctx context.Context, workspaceID string, agentID int64, now time.Time) (int32, error) {
	var total int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quality_agent_session
		WHERE workspace_id = $1 AND agent_id = $2 AND archived_at IS NULL AND lease_until > $3`,
		workspaceID, agentID, now).Scan(&total); err != nil {
		return 0, errors.Wrap(err, "failed to count the running agent sessions")
	}
	return int32(total), nil
}

// CountQualityAgentParkedSessions counts the agent's blocked sessions that are not
// currently leased. A blocked session inside its retry window is claimed again
// without clearing the code first, so reporting it as parked would contradict the
// runtime's own retry.
func (s *Store) CountQualityAgentParkedSessions(ctx context.Context, workspaceID string, agentID int64, now time.Time) (int32, error) {
	var total int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quality_agent_session
		WHERE workspace_id = $1 AND agent_id = $2 AND archived_at IS NULL
			AND state = $3 AND (lease_until IS NULL OR lease_until <= $4)`,
		workspaceID, agentID,
		int16(storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED),
		now).Scan(&total); err != nil {
		return 0, errors.Wrap(err, "failed to count the parked agent sessions")
	}
	return int32(total), nil
}

// scanQualityAgentUsageSession reads one row of the usage session query: the session
// columns in the order of qualityAgentUsageSessionColumns, then the day's spend.
func scanQualityAgentUsageSession(scanner interface{ Scan(dest ...any) error }) (*QualityAgentUsageSessionRow, error) {
	var (
		row          QualityAgentUsageSessionRow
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
		&row.TodayTokens, &row.TodayWakes,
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
	row.Session = &message
	return &row, nil
}
