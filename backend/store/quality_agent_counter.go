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

// SumQualityAgentCollabTokensSince is the group lane's own token share. It is
// counted independently of subagents so neither lane can starve the other, and
// the lead keeps its reserve either way.
func (s *Store) SumQualityAgentCollabTokensSince(ctx context.Context, workspaceID string, agentID int64, since time.Time) (int64, error) {
	var total int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COALESCE(SUM(m.tokens), 0)
		FROM quality_agent_message m
		JOIN quality_agent_session s ON s.id = m.session_id
		WHERE m.workspace_id = $1 AND s.agent_id = $2 AND m.created_at > $3
			AND s.role = $4`,
		workspaceID, agentID, since,
		int16(storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB)).Scan(&total); err != nil {
		return 0, errors.Wrap(err, "failed to sum the collab tokens")
	}
	return total, nil
}

// CountQualityAgentCollabWakesSince counts the group lane's wakes since an
// instant. It is separate from the subagent wake budget so a group burst cannot
// starve target work.
func (s *Store) CountQualityAgentCollabWakesSince(ctx context.Context, workspaceID string, agentID int64, since time.Time) (int64, error) {
	var total int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM quality_agent_message m
		JOIN quality_agent_session s ON s.id = m.session_id
		WHERE m.workspace_id = $1 AND s.agent_id = $2 AND m.created_at > $3
			AND s.role = $4
			AND m.origin = $5`, workspaceID, agentID, since,
		int16(storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_COLLAB),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_WAKE)).Scan(&total); err != nil {
		return 0, errors.Wrap(err, "failed to count the collab wakes")
	}
	return total, nil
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

// CountQualityAgentConversationMessagesSince counts the owner's questions in one
// agent's conversation since an instant, the per-agent message budget. Messages
// that arrived through an external channel count too: that path is also an
// owner turn and shares the same budget and room lock.
func (s *Store) CountQualityAgentConversationMessagesSince(ctx context.Context, agentID int64, since time.Time) (int64, error) {
	var total int64
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM quality_agent_message m
		JOIN quality_agent_session s ON s.id = m.session_id
		WHERE s.agent_id = $1 AND s.role = 1 AND m.created_at > $2
			AND m.role = $3 AND m.origin IN ($4, $5)`,
		agentID, since,
		int16(storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK),
		int16(storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL)).Scan(&total); err != nil {
		return 0, errors.Wrap(err, "failed to count the agent conversation messages")
	}
	return total, nil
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
