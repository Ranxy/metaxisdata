package v1

import (
	"context"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// qualityAgentUsageSessionLimit bounds the per-session table on the usage page. An
// agent's scope can hold thousands of targets, so the page shows the day's most
// expensive sessions and points at the Team page for the whole roster.
const qualityAgentUsageSessionLimit = 200

// GetQualityAgentUsage reads one agent's model-token consumption: the day's totals
// with the lead/subagent split, the daily history cut in the workspace check time
// zone, the live runtime snapshot, the rows that actually block a subagent, and the
// day's most expensive sessions. The owner and administrators may read; it is a
// product read, so it is not audited.
func (s *DataQualityService) GetQualityAgentUsage(ctx context.Context, req *connect.Request[v1pb.GetQualityAgentUsageRequest]) (*connect.Response[v1pb.QualityAgentUsage], error) {
	workspaceID, agent, err := s.qualityAgentForRequest(ctx, req.Msg.GetName(), false)
	if err != nil {
		return nil, err
	}
	settings, err := dataquality.LoadSettings(ctx, s.store)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to load the data quality settings"))
	}
	location := settings.TimeZoneLocation()
	zone := location.String()
	now := time.Now().UTC()
	window := dataquality.AgentUsageWindowFor(now, int(req.Msg.GetDays()), location)

	days, err := s.store.SumQualityAgentTokensByDay(ctx, workspaceID, agent.ID, window.From, window.To, zone)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the agent's daily token usage"))
	}
	usage := qualityAgentUsageFromDays(window, zone, now, days)

	usage.Live, err = s.qualityAgentUsageLive(ctx, workspaceID, agent, now)
	if err != nil {
		return nil, err
	}

	dayFrom, dayTo := window.DayWindow()
	sessionRows, truncated, err := s.store.ListQualityAgentUsageSessions(ctx, workspaceID, agent.ID,
		dayFrom, dayTo, now, qualityAgentUsageSessionLimit)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the agent's session token usage"))
	}
	usage.SessionsTruncated = truncated
	for _, row := range sessionRows {
		usage.Sessions = append(usage.Sessions, convertQualityAgentUsageSessionToV1(workspaceID, row, now))
	}
	return connect.NewResponse(usage), nil
}

// qualityAgentUsageFromDays renders the window's day rows, filling a day with no
// messages as an honest zero so the chart never breaks its axis. Today is the last
// bucket and is also the totals block: one read, one `now`.
func qualityAgentUsageFromDays(window dataquality.AgentUsageWindow, zone string, now time.Time, days []*store.QualityAgentUsageDayRow) *v1pb.QualityAgentUsage {
	usage := &v1pb.QualityAgentUsage{
		TimeZone:   zone,
		Days:       int32(len(window.Dates)),
		ObservedAt: timestamppb.New(now),
	}
	byDate := make(map[string]*store.QualityAgentUsageDayRow, len(days))
	for _, day := range days {
		byDate[day.Date] = day
	}
	for _, date := range window.Dates {
		day := &v1pb.QualityAgentUsageDay{Date: date}
		if row := byDate[date]; row != nil {
			day.TotalTokens = row.TotalTokens
			day.LeadTokens = row.TotalTokens - row.SubagentTokens
			day.SubagentTokens = row.SubagentTokens
			day.Wakes = row.Wakes
			day.ActiveSessions = row.ActiveSessions
		}
		usage.Daily = append(usage.Daily, day)
	}
	today := usage.Daily[len(usage.Daily)-1]
	usage.Today = &v1pb.QualityAgentUsageTotals{
		TotalTokens:    today.TotalTokens,
		LeadTokens:     today.LeadTokens,
		SubagentTokens: today.SubagentTokens,
		Wakes:          today.Wakes,
		ActiveSessions: today.ActiveSessions,
	}
	return usage
}

// qualityAgentUsageLive reads the runtime snapshot and the budgets that actually
// block a subagent. The token ceiling is charged against the subagent share
// (four fifths of the configured hourly budget); the wake ceiling counts subagent
// wakes only. Reading the whole agent's spend beside them is reference, not a
// second ceiling.
func (s *DataQualityService) qualityAgentUsageLive(ctx context.Context, workspaceID string, agent *store.QualityAgentMessage, now time.Time) (*v1pb.QualityAgentUsageLive, error) {
	running, err := s.store.CountQualityAgentRunningSessions(ctx, workspaceID, agent.ID, now)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to count the running agent sessions"))
	}
	parked, err := s.store.CountQualityAgentParkedSessions(ctx, workspaceID, agent.ID, now)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to count the parked agent sessions"))
	}
	since := now.Add(-time.Hour)
	subagentTokens, err := s.store.SumQualityAgentSubagentTokensSince(ctx, workspaceID, agent.ID, since)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the agent's subagent token spend"))
	}
	wakes, err := s.store.CountQualityAgentSessionWakesSince(ctx, workspaceID, agent.ID, since)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the agent's wake count"))
	}
	tokensPerHour := agent.TokensPerHour
	if tokensPerHour <= 0 {
		tokensPerHour = dataquality.DefaultAgentRunnerTokensPerHour
	}
	wakesPerHour := agent.WakesPerHour
	if wakesPerHour <= 0 {
		wakesPerHour = int32(dataquality.DefaultAgentRunnerWakesPerHour)
	}
	writes, err := s.store.CountQualityAgentCaseActions(ctx, &store.FindQualityAgentCaseActionMessage{
		AgentID: agent.ID,
		Actions: []store.QualityAgentCaseActionKind{
			store.QualityAgentCaseActionRevise, store.QualityAgentCaseActionControl,
		},
		Since: now.Add(-agentBudgetWindow),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the agent's write spend"))
	}
	return &v1pb.QualityAgentUsageLive{
		RunningSessions: running,
		BlockedSessions: parked,
		Budget: &v1pb.QualityAgentUsageBudget{
			TokensPerHour:          tokensPerHour,
			SubagentTokenLimit:     tokensPerHour * 4 / 5,
			SubagentTokensLastHour: subagentTokens,
			WakesPerHour:           wakesPerHour,
			WakesLastHour:          int32(wakes),
			RetryAt:                timestamppb.New(now.Truncate(time.Hour).Add(time.Hour)),
			WritesPerDay:           agentWriteBudget(agent).Effective().RepairsPerDay,
			WritesLastDay:          writes,
		},
	}, nil
}

// convertQualityAgentUsageSessionToV1 renders one session's share of the day. The
// session name is the identity; the target is the display path the Team page uses.
func convertQualityAgentUsageSessionToV1(workspaceID string, row *store.QualityAgentUsageSessionRow, now time.Time) *v1pb.QualityAgentUsageSession {
	if row == nil || row.Session == nil {
		return nil
	}
	session := row.Session
	view := &v1pb.QualityAgentUsageSession{
		Session:          common.FormatWorkspace(workspaceID) + "/" + qualityAgentSessionPrefix + session.ResourceID,
		Target:           convertQualityAgentSessionTargetToV1(session),
		Role:             v1pb.QualityAgentSessionRole(session.Role),
		State:            v1pb.QualityAgentSessionState(session.State),
		Running:          session.LeaseUntil != nil && session.LeaseUntil.After(now),
		BlockedCode:      session.BlockedCode,
		LastActivityTime: timestampOrNil(session.ActivityAt),
		TodayTokens:      row.TodayTokens,
		TodayWakes:       row.TodayWakes,
	}
	if session.Role == storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT {
		view.SubagentName = session.SubagentName
	}
	return view
}
