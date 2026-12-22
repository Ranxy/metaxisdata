package v1

import (
	"context"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// qualityAgentSessionStaleAfter is how long a leased session may go without a
// heartbeat before its status is reported as stale. The runner writes one every 15
// seconds, so this is eight missed beats: a live process cannot be silent this long
// while a wake is in flight, however slow the model or the tool is.
const qualityAgentSessionStaleAfter = 2 * time.Minute

// GetQualityAgentActivity reads what an agent's lead conversation is doing right now.
// It is the agent-level status: the lead is the session the owner talks to, while the
// target subagents are a background count. The owner and administrators may read; the
// read never creates the conversation, so polling it cannot mutate.
func (s *DataQualityService) GetQualityAgentActivity(ctx context.Context, req *connect.Request[v1pb.GetQualityAgentActivityRequest]) (*connect.Response[v1pb.QualityAgentActivity], error) {
	workspaceID, resourceID, err := s.qualityAgentResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	agent := s.fetchQualityAgentForCaller(ctx, resourceID)
	if agent == nil {
		return nil, connect.NewError(connect.CodeNotFound,
			errors.Errorf("quality agent %q not found", resourceID))
	}
	now := time.Now().UTC()
	settings, err := dataquality.LoadSettings(ctx, s.store)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to load the data quality settings"))
	}
	conversation, err := s.store.GetQualityAgentConversation(ctx, agent.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the agent conversation"))
	}
	running, err := s.store.CountRunningQualityAgentSubagents(ctx, agent.ID, now)
	if err != nil {
		// The count is a digest beside the status, not the status: losing it must not
		// hide the lead's phase.
		slog.Warn("failed to count the running subagents",
			slog.String("agent", resourceID), slog.Any("error", err))
		running = 0
	}
	pending := qualityAgentActivityPending(conversation, now, settings.AgentRunnerEnabled)
	leadRunning := conversation != nil && conversation.LeaseUntil != nil && conversation.LeaseUntil.After(now)
	activity := &v1pb.QualityAgentActivity{
		Conversation:     qualityAgentConversationName(workspaceID, conversation),
		Activity:         convertQualityAgentSessionActivity(conversation, now),
		RunnerEnabled:    settings.AgentRunnerEnabled,
		Pending:          pending,
		RunningSubagents: running,
		ObservedAt:       timestamppb.New(now),
	}
	if conversation != nil {
		activity.NextWakeTime = timestampOrNil(conversation.NextWakeAt)
		activity.BlockedCode, activity.BlockedReason = qualityAgentBlocked(conversation, leadRunning, pending)
	}
	return connect.NewResponse(activity), nil
}

// convertQualityAgentSessionActivity renders one session's runtime phase. The lease is
// the authority: without a live lease the session is idle whatever phase is stored, so
// a missed clearing path can never make an idle session look busy. A phase with an old
// heartbeat is reported as STALE, which is derived here and never stored.
func convertQualityAgentSessionActivity(conversation *store.QualityAgentSessionMessage, now time.Time) *v1pb.QualityAgentSessionActivity {
	idle := &v1pb.QualityAgentSessionActivity{
		State: v1pb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_IDLE,
	}
	if conversation == nil || conversation.LeaseUntil == nil || !conversation.LeaseUntil.After(now) {
		return idle
	}
	state := v1pb.QualityAgentActivityState(conversation.ActivityState)
	if state == v1pb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_UNSPECIFIED {
		// A claimed wake always writes STARTING; a missing phase still means a wake is
		// running, so report the phase a claim produces instead of "unknown".
		state = v1pb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_STARTING
	}
	if conversation.ActivityAt == nil || now.Sub(*conversation.ActivityAt) > qualityAgentSessionStaleAfter {
		state = v1pb.QualityAgentActivityState_QUALITY_AGENT_ACTIVITY_STATE_STALE
	}
	return &v1pb.QualityAgentSessionActivity{
		State:         state,
		Detail:        conversation.ActivityDetail,
		Turn:          conversation.ActivityTurn,
		HeartbeatTime: timestampOrNil(conversation.ActivityAt),
	}
}

// qualityAgentBlocked reports the lead's runtime block only while it is actually
// parked. A retryably blocked session is claimed again when its window opens without
// clearing the code first, so during that retry the row still carries the old block
// while a wake is queued or running; reporting it then would contradict the phase.
func qualityAgentBlocked(conversation *store.QualityAgentSessionMessage, running, pending bool) (string, string) {
	if conversation == nil || running || pending {
		return "", ""
	}
	return conversation.BlockedCode, conversation.BlockedReason
}

// qualityAgentActivityPending reports the gap between a message landing and the claim
// tick taking it: the lead is due but no wake owns it yet. It is not "starting"
// because nothing is running, and it is false for a parked lead (a spent workspace
// token limit is a block, not a queue) or when the workspace runtime is off.
func qualityAgentActivityPending(conversation *store.QualityAgentSessionMessage, now time.Time, runnerEnabled bool) bool {
	if !runnerEnabled || conversation == nil || conversation.ArchivedAt != nil {
		return false
	}
	// The claim also takes a retryably blocked session (a spent token limit, an
	// internal error), so a due wake in that state is queued too, not parked.
	retryableBlock := conversation.State == storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED &&
		store.QualityAgentSessionBlockedCodeRetryable(conversation.BlockedCode)
	if conversation.State != storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED && !retryableBlock {
		return false
	}
	if conversation.LeaseUntil != nil && conversation.LeaseUntil.After(now) {
		return false
	}
	return conversation.NextWakeAt != nil && !conversation.NextWakeAt.After(now)
}
