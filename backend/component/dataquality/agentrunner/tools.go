package agentrunner

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/agent"
	"github.com/Ranxy/metaxisdata/backend/component/agent/tool"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/llm"
	"github.com/Ranxy/metaxisdata/backend/component/tools/quality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// toolExecutor adapts one wake's resolved tool set to the loop's executor
// contract. It journals nothing itself: the wake recorder persists the assistant
// message, the tool result and the engine notes from the event stream.
func toolExecutor(ctx context.Context, set *tool.Set, truncated map[string]bool, invocation *tool.Invocation) agent.ToolExecutor {
	// Parallel-safe calls may finish in any order, so the truncation flags they
	// report need their own lock.
	var truncatedMu sync.Mutex
	return func(call llm.ToolCall) ([]llm.ToolResult, error) {
		result := set.Execute(ctx, tool.Call{
			ID:        call.ID,
			Name:      call.GetName(),
			Arguments: json.RawMessage(call.Function.Arguments),
		}, invocation)
		if result.Truncated {
			truncatedMu.Lock()
			truncated[call.ID] = true
			truncatedMu.Unlock()
		}
		if result.IsError {
			if result.Error != nil {
				return nil, result.Error
			}
			return nil, errors.New(result.Content)
		}
		return []llm.ToolResult{{ToolCallID: call.ID, Content: result.Content}}, nil
	}
}

// handlesTool reports whether executeTool handles name. ValidateSpecs uses it so
// a declaration typo fails at startup instead of surfacing to the model as
// "unknown tool" during a wake.
func handlesTool(name string) bool {
	switch name {
	case "get_target_summary", "list_recent_executions", "inspect_check", "control_check", "run_check",
		"repair_check", "propose_revision", "flag_proposal", "withdraw_draft", "escalate_case", "get_memory",
		"record_asset_fact", "block_session", "schedule_wake", "send_lead_message",
		"get_table_context", "draft_checks",
		"get_scope_summary", "list_scope_targets", "list_pending_proposals",
		"whoami",
		"list_subagents", "get_subagent", "send_subagent_message", "list_requests",
		"answer_request", "forward_request", "reply_owner", "ask_owner", "cancel_ask", "list_asks", "list_open_cases",
		"list_issues",
		"read_room_messages", "list_subscribed_threads", "read_thread_messages", "reply_room", "ack_room", "ack_thread",
		"adopt_pending_drafts",
		"list_workspace_files", "read_workspace_file", "write_workspace_file",
		"edit_workspace_file", "search_workspace_files", "upload_workspace_file", "publish_report":
		return true
	default:
		return false
	}
}

// executeTool dispatches one model tool call. The product tools are the shared
// quality package's agent set; block_session and schedule_wake are this product's
// wake control and stay here.
func (e *Engine) executeTool(
	ctx context.Context,
	session *store.QualityAgentSessionMessage,
	agent *store.QualityAgentMessage,
	name, arguments string,
	control *wakeControl,
	callID string,
) (string, error) {
	agentSession := agentSessionOf(session)
	tools := e.agentTools()
	switch name {
	case "read_room_messages":
		return e.readCollabRoomMessages(ctx, session, agent, arguments)
	case "list_subscribed_threads":
		return e.listCollabSubscribedThreads(ctx, session, agent)
	case "read_thread_messages":
		return e.readCollabThreadMessages(ctx, session, agent, arguments)
	case "reply_room":
		return e.replyCollabRoom(ctx, session, agent, arguments, control)
	case "ack_room":
		return e.ackCollabRoom(ctx, session, agent, arguments)
	case "ack_thread":
		return e.ackCollabThread(ctx, session, agent, arguments)
	case "send_lead_message":
		return e.sendLeadMessage(ctx, session, arguments)
	case "list_subagents":
		return e.listSubagents(ctx, session, arguments)
	case "get_subagent":
		return e.getSubagent(ctx, session, arguments)
	case "send_subagent_message":
		return e.sendSubagentMessage(ctx, session, arguments)
	case "list_requests":
		return e.listRequests(ctx, session, arguments)
	case "answer_request":
		return e.answerRequest(ctx, session, arguments)
	case "forward_request":
		return e.forwardRequest(ctx, session, arguments, control)
	case "reply_owner":
		return e.replyOwner(ctx, session, arguments, control)
	case "ask_owner":
		return e.askOwner(ctx, session, arguments, control)
	case "cancel_ask":
		return e.cancelAsk(ctx, session, arguments, control)
	case "list_asks":
		return e.listAsks(ctx, session, arguments)
	case "get_target_summary":
		if usesTargetArguments(session) {
			target, err := e.leadTargetSession(ctx, session, arguments)
			if err != nil {
				return "", err
			}
			if err := e.requireLeadTarget(ctx, session, target.TargetGUID); err != nil {
				return "", err
			}
			return tools.GetTargetSummary(ctx, target)
		}
		return tools.GetTargetSummary(ctx, agentSession)
	case "list_recent_executions":
		if usesTargetArguments(session) {
			target, err := e.leadTargetSession(ctx, session, arguments)
			if err != nil {
				return "", err
			}
			if err := e.requireLeadTarget(ctx, session, target.TargetGUID); err != nil {
				return "", err
			}
			return tools.ListRecentExecutions(ctx, target)
		}
		return tools.ListRecentExecutions(ctx, agentSession)
	case "inspect_check":
		if usesTargetArguments(session) {
			target, err := e.leadTargetSession(ctx, session, arguments)
			if err != nil {
				return "", err
			}
			if err := e.requireLeadTarget(ctx, session, target.TargetGUID); err != nil {
				return "", err
			}
			return tools.InspectCheck(ctx, target, arguments)
		}
		return tools.InspectCheck(ctx, agentSession, arguments)
	case "get_memory":
		if isLeadSession(session) {
			target, err := e.leadTargetSession(ctx, session, arguments)
			if err != nil {
				return "", err
			}
			return tools.GetMemory(ctx, target)
		}
		return tools.GetMemory(ctx, agentSession)
	case "list_open_cases":
		return e.listOpenCases(ctx, session, arguments)
	case "list_issues":
		if usesTargetArguments(session) {
			target, err := e.leadTargetSession(ctx, session, arguments)
			if err != nil {
				return "", err
			}
			if err := e.requireLeadTarget(ctx, session, target.TargetGUID); err != nil {
				return "", err
			}
			return e.listIssues(ctx, target, arguments)
		}
		return e.listIssues(ctx, agentSession, arguments)
	case "control_check":
		if isCollabSession(session) {
			return e.requestCollabAction(ctx, session, agent, storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_CONTROL_CHECK, arguments)
		}
		var input struct {
			Case   string `json:"case"`
			Action string `json:"action"`
		}
		if err := json.Unmarshal([]byte(arguments), &input); err != nil {
			return "", errors.Wrap(err, "invalid control_check arguments")
		}
		if strings.TrimSpace(input.Case) == "" {
			return "", errors.New("control_check needs a case")
		}
		if err := caseReferenceProblem(input.Case); err != nil {
			return "", err
		}
		// The request is the decision record; the pause is the action. Raise it first
		// so a pause can never succeed without a lead-visible question, and dismiss it
		// if the action is refused.
		request, created, reqErr := e.raiseRequest(ctx, session, store.QualityAgentRequestMessage{
			Kind:           store.QualityAgentRequestKindDecision,
			CaseResourceID: input.Case,
			Title:          "A paused check needs a decision",
			Question:       "The check was paused because it could not produce a verdict; decide whether to resume, archive or replace it.",
			DedupeKey:      fmt.Sprintf("target:%s:case:%s:control", session.TargetGUID, normalizeCaseResourceID(input.Case)),
		})
		if reqErr != nil {
			return "", reqErr
		}
		result, err := tools.ControlCheck(ctx, agentSession, arguments)
		if err != nil {
			e.dismissRaisedRequest(ctx, request, created, "the control action was refused")
			return "", err
		}
		return result, nil
	case "run_check":
		if isCollabSession(session) {
			return e.requestCollabAction(ctx, session, agent, storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_RUN_CHECK, arguments)
		}
		if err := rejectCaseReference("run_check", arguments); err != nil {
			return "", err
		}
		return tools.RunCheck(ctx, agentSession, arguments)
	case "repair_check":
		if isCollabSession(session) {
			return e.requestCollabAction(ctx, session, agent, storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_REPAIR_CHECK, arguments)
		}
		if err := rejectCaseReference("repair_check", arguments); err != nil {
			return "", err
		}
		return tools.RepairCheck(ctx, agentSession, arguments)
	case "propose_revision":
		if isCollabSession(session) {
			return e.collabProposeRevision(ctx, session, agent, arguments)
		}
		var input struct {
			Case      string `json:"case"`
			Field     string `json:"field"`
			Value     string `json:"value"`
			Rationale string `json:"rationale"`
		}
		if err := json.Unmarshal([]byte(arguments), &input); err != nil {
			return "", errors.Wrap(err, "invalid propose_revision arguments")
		}
		if strings.TrimSpace(input.Case) == "" || strings.TrimSpace(input.Field) == "" || input.Value == "" {
			return "", errors.New("propose_revision needs a case, a field and a value")
		}
		if err := caseReferenceProblem(input.Case); err != nil {
			return "", err
		}
		question := fmt.Sprintf("propose %s = %s: %s", input.Field, input.Value, input.Rationale)
		request, created, reqErr := e.raiseRequest(ctx, session, store.QualityAgentRequestMessage{
			Kind:           store.QualityAgentRequestKindProposal,
			CaseResourceID: input.Case,
			Title:          "A check change needs approval",
			Question:       question,
			DedupeKey:      fmt.Sprintf("target:%s:case:%s:proposal", session.TargetGUID, normalizeCaseResourceID(input.Case)),
		})
		if reqErr != nil {
			return "", reqErr
		}
		result, err := tools.ProposeRevision(ctx, agentSession, arguments)
		if err != nil {
			e.dismissRaisedRequest(ctx, request, created, "the proposal was refused")
			return "", err
		}
		return result, nil
	case "flag_proposal":
		return tools.FlagProposal(ctx, agentSession, arguments)
	case "withdraw_draft":
		return tools.WithdrawDraft(ctx, agentSession, arguments)
	case "escalate_case":
		var input struct {
			Case   string `json:"case"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal([]byte(arguments), &input); err != nil {
			return "", errors.Wrap(err, "invalid escalate_case arguments")
		}
		if strings.TrimSpace(input.Case) == "" || strings.TrimSpace(input.Reason) == "" {
			return "", errors.New("escalate_case needs a case and a reason")
		}
		if err := caseReferenceProblem(input.Case); err != nil {
			return "", err
		}
		request, created, reqErr := e.raiseRequest(ctx, session, store.QualityAgentRequestMessage{
			Kind:           store.QualityAgentRequestKindDecision,
			CaseResourceID: input.Case,
			Title:          "A work item needs a decision",
			Question:       input.Reason,
			DedupeKey:      fmt.Sprintf("target:%s:case:%s:decision", session.TargetGUID, normalizeCaseResourceID(input.Case)),
		})
		if reqErr != nil {
			return "", reqErr
		}
		result, err := tools.EscalateCase(ctx, agentSession, arguments)
		if err != nil {
			e.dismissRaisedRequest(ctx, request, created, "the escalation was refused")
			return "", err
		}
		return result, nil
	case "record_asset_fact":
		return tools.RecordAssetFact(ctx, agentSession, arguments)
	case "get_table_context":
		return tools.GetTableContext(ctx, agentSession)
	case "draft_checks":
		if isCollabSession(session) {
			return e.collabDraftChecks(ctx, session, agent, arguments, control, callID)
		}
		if err := control.checkModelCall(ctx); err != nil {
			return "", err
		}
		content, usage, err := tools.DraftChecks(ctx, agentSession, arguments)
		// The drafting call is the agent's own model spend even though it happens
		// inside a tool; the caller writes it on the tool's transcript row.
		control.recordToolUsage(callID, usage)
		if err != nil {
			return "", err
		}
		return content, nil
	case "get_scope_summary", "list_scope_targets", "list_pending_proposals":
		return e.conversationToolResult(ctx, session, name)
	case "whoami":
		return e.whoami(ctx, session, agent, arguments, control)
	case "block_session":
		var input struct {
			Code   string `json:"code"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal([]byte(arguments), &input); err != nil {
			return "", errors.Wrap(err, "invalid block_session arguments")
		}
		if input.Code == "" || input.Reason == "" {
			return "", errors.New("block_session needs a code and a reason")
		}
		// A parked session silences every target it covers and nothing but a retryable budget block can
		// wake it, so a decision never parks one: it becomes an escalated case, which the owner's
		// attention list tracks and which blocks exactly one question.
		if !store.QualityAgentSessionBlockedCodeInfrastructure(input.Code) {
			return "", errors.Errorf("block_session is for infrastructure failures only; escalate the work item with "+
				"escalate_case instead of parking the session (code %q)", input.Code)
		}
		control.blocked = true
		control.blockedCode = input.Code
		control.blockedWhy = input.Reason
		// The runner parks the session after this wake and tells the lead; sending a
		// second notice here would duplicate the same fact.
		return marshalJSON(map[string]any{"blocked": true, "threshold": blockedThreshold})
	case "schedule_wake":
		var input struct {
			AfterMinutes int32  `json:"after_minutes"`
			Reason       string `json:"reason"`
		}
		if err := json.Unmarshal([]byte(arguments), &input); err != nil {
			return "", errors.Wrap(err, "invalid schedule_wake arguments")
		}
		minutes := int(input.AfterMinutes)
		if minutes < 1 {
			minutes = 1
		}
		if minutes > 10080 {
			minutes = 10080
		}
		scheduled := e.now().Add(time.Duration(minutes) * time.Minute)
		// Earliest wins: a wake the engine already scheduled (a withheld owner update,
		// for example) must not be postponed by a model that asks for a later one.
		applied := control.nextWake == nil || scheduled.Before(*control.nextWake)
		if applied {
			control.nextWake = ptrTime(scheduled)
			control.scheduleReason = truncateRunes(input.Reason, 200)
		}
		return marshalJSON(map[string]any{"scheduled": applied, "after_minutes": minutes})
	case "adopt_pending_drafts":
		if isCollabSession(session) {
			return e.requestCollabAction(ctx, session, agent, storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_ADOPT_PENDING_DRAFTS, arguments)
		}
		return e.executeAdoptPendingDrafts(ctx, session, agent, arguments, control)
	case "list_workspace_files":
		return e.workspaceList(ctx, session, arguments)
	case "read_workspace_file":
		return e.workspaceRead(ctx, session, arguments)
	case "write_workspace_file":
		return e.workspaceWrite(ctx, session, arguments)
	case "edit_workspace_file":
		return e.workspaceEdit(ctx, session, arguments)
	case "search_workspace_files":
		return e.workspaceSearch(ctx, session, arguments)
	case "upload_workspace_file":
		return e.uploadWorkspaceFile(ctx, session, arguments, control)
	case "publish_report":
		return e.executePublishReport(ctx, session, arguments, control)
	default:
		return "", fmt.Errorf("unknown tool %q", name)
	}
}

// maxAdoptionDraftIDs bounds one owner-requested adoption call. The review queue
// itself is bounded, and an oversized list is a malformed request, not a batch.
const maxAdoptionDraftIDs = 20

// executeAdoptPendingDrafts runs the one publish-class tool: an adoption the owner
// explicitly asked for in this wake. It refuses without the owner question, even
// though the tool is filtered out of the schema in that case.
func (e *Engine) executeAdoptPendingDrafts(
	ctx context.Context,
	session *store.QualityAgentSessionMessage,
	agent *store.QualityAgentMessage,
	arguments string,
	control *wakeControl,
) (string, error) {
	if !control.ownerAsked {
		return "", errors.New("adopt_pending_drafts is available only for the owner's explicit request in the current wake")
	}
	if !dataquality.AgentAdoptionReady(agent) {
		return "", errors.New("adoption is not enabled for this agent")
	}
	if e.ownerAdoption == nil {
		return "", errors.New("owner-requested adoption is not configured in this process")
	}
	var input struct {
		DraftIDs []string `json:"draft_ids"`
		Target   string   `json:"target"`
	}
	if strings.TrimSpace(arguments) != "" {
		if err := json.Unmarshal([]byte(arguments), &input); err != nil {
			return "", errors.Wrap(err, "invalid adopt_pending_drafts arguments")
		}
	}
	if len(input.DraftIDs) > maxAdoptionDraftIDs {
		return "", errors.Errorf("at most %d drafts can be adopted in one call", maxAdoptionDraftIDs)
	}
	target := strings.TrimSpace(input.Target)
	if isSubagentSession(session) && target != "" && target != session.TargetGUID {
		return "", errors.New("a target session can adopt only drafts of its own target")
	}
	report, err := e.ownerAdoption(ctx, dataquality.AgentAdoptionRequest{
		Session:    session,
		TargetGUID: target,
		DraftIDs:   input.DraftIDs,
		Wake:       control.wake,
	})
	if err != nil {
		return "", err
	}
	control.adoptionUsed = true
	return marshalJSON(report)
}

// leadTargetSession resolves a target argument into the tool package's session
// shape. The owner conversation and the group lane use it; a live subagent
// supplies the target type, and an unadmitted target is still readable with an
// unspecified type because the evidence reads key on GUID.
func (e *Engine) leadTargetSession(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (quality.AgentSession, error) {
	var input struct {
		Target string `json:"target"`
	}
	if strings.TrimSpace(arguments) != "" {
		if err := json.Unmarshal([]byte(arguments), &input); err != nil {
			return quality.AgentSession{}, errors.Wrap(err, "invalid target argument")
		}
	}
	target := strings.TrimSpace(input.Target)
	if target == "" {
		return quality.AgentSession{}, errors.New("a target is required")
	}
	targetType := storepb.MetaType(0)
	if subagent, err := e.store.GetQualityAgentSubagentByAddress(ctx, session.AgentID, target); err != nil {
		return quality.AgentSession{}, err
	} else if subagent != nil {
		target = subagent.TargetGUID
		targetType = storepb.MetaType(subagent.TargetType)
	} else if enrollment, enrollErr := e.store.GetQualityAgentEnrollmentByTarget(ctx, session.WorkspaceID, session.AgentID, target); enrollErr != nil {
		return quality.AgentSession{}, errors.Wrap(enrollErr, "failed to read the target's enrollment")
	} else if enrollment != nil {
		// A pending or dormant target may have no live subagent session; the
		// enrollment still carries the type the drafting pipeline requires.
		targetType = enrollment.TargetType
	}
	return quality.AgentSession{
		WorkspaceID:      session.WorkspaceID,
		AgentID:          session.AgentID,
		TargetGUID:       target,
		TargetType:       targetType,
		ResourceID:       session.ResourceID,
		AgentPrincipalID: session.AgentPrincipalID,
	}, nil
}

// requireLeadTarget bounds a target-argument read to the agent's enrolled
// targets. The owner conversation and the group lane can name any target, so a
// raw target GUID that is not one of the agent's enrollments must not become a
// cross-agent read.
func (e *Engine) requireLeadTarget(ctx context.Context, session *store.QualityAgentSessionMessage, targetGUID string) error {
	enrollment, err := e.store.GetQualityAgentEnrollmentByTarget(ctx, session.WorkspaceID, session.AgentID, targetGUID)
	if err != nil {
		return errors.Wrap(err, "failed to read the target's enrollment")
	}
	if enrollment == nil {
		return common.Errorf(common.NotFound, "target %q is not enrolled for this agent", targetGUID)
	}
	switch enrollment.State {
	case storepb.QualityAgentEnrollmentState_QUALITY_AGENT_ENROLLMENT_STATE_PENDING,
		storepb.QualityAgentEnrollmentState_QUALITY_AGENT_ENROLLMENT_STATE_ACTIVE,
		storepb.QualityAgentEnrollmentState_QUALITY_AGENT_ENROLLMENT_STATE_DORMANT:
		return nil
	default:
		// OUT_OF_SCOPE and GONE are historical rows: the target left the agent's
		// scope, so the lead must not read its ledger as if it were still in the team.
		return common.Errorf(common.NotFound, "target %q is no longer in this agent's scope", targetGUID)
	}
}

// listOpenCases is the target-scoped work-item read. A target session reads its
// own target; the owner conversation and the group lane name one target and must
// still find it in the agent's enrollments.
func (e *Engine) listOpenCases(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	if !usesTargetArguments(session) {
		if session.TargetGUID == "" {
			return "", errors.New("a target is required")
		}
		cases, err := e.store.ListOpenQualityAgentCasesByTarget(ctx, session.AgentID, session.TargetGUID, 10)
		if err != nil {
			return "", err
		}
		return marshalJSON(map[string]any{"cases": openCaseRows(cases)})
	}
	var input struct {
		Limit int `json:"limit"`
	}
	if strings.TrimSpace(arguments) != "" {
		if err := json.Unmarshal([]byte(arguments), &input); err != nil {
			return "", errors.Wrap(err, "invalid list_open_cases arguments")
		}
	}
	target, err := e.leadTargetSession(ctx, session, arguments)
	if err != nil {
		return "", err
	}
	if err := e.requireLeadTarget(ctx, session, target.TargetGUID); err != nil {
		return "", err
	}
	limit := input.Limit
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	cases, err := e.store.ListOpenQualityAgentCasesByTarget(ctx, session.AgentID, target.TargetGUID, limit)
	if err != nil {
		return "", err
	}
	return marshalJSON(map[string]any{"target": target.TargetGUID, "cases": openCaseRows(cases)})
}

// openCaseRows projects stored case rows for a tool result. The store message has no
// JSON tags and carries internal row ids (rule_id, execution_id); handing it to the
// model would invite it to cite one of those numbers, which resolves to nothing or to
// an unrelated entity. A case is addressed by its resource name; the check and the run
// behind it are cited by the numbers a check or run tool returned.
func openCaseRows(cases []*store.QualityAgentCaseMessage) []map[string]any {
	rows := make([]map[string]any, 0, len(cases))
	for _, openCase := range cases {
		rows = append(rows, map[string]any{
			"case":          "qualityAgentCases/" + openCase.ResourceID,
			"state":         openCase.State.Name(),
			"failure_class": openCase.FailureClass,
			"summary":       openCase.Summary,
		})
	}
	return rows
}

// agentSessionOf maps the stored session onto the shared tool package's view.
func agentSessionOf(session *store.QualityAgentSessionMessage) quality.AgentSession {
	return quality.AgentSession{
		WorkspaceID:      session.WorkspaceID,
		AgentID:          session.AgentID,
		TargetGUID:       session.TargetGUID,
		TargetType:       storepb.MetaType(session.TargetType),
		ResourceID:       session.ResourceID,
		AgentPrincipalID: session.AgentPrincipalID,
	}
}

// agentTools builds the shared agent tool set over this engine's dependencies.
// Construction is cheap (a struct over interfaces), so a wake builds it once.
func (e *Engine) agentTools() *quality.AgentTools {
	return quality.NewAgentTools(quality.AgentDeps{
		Store:        e.store,
		Now:          e.now,
		TableContext: e.tableContext,
		DraftChecks:  e.draftChecks,
		Evidence:     e.evidence,
		Control:      e.control,
		Run:          e.run,
		Propose:      e.propose,
		Revise:       e.revise,
		Flag:         e.flag,
		Withdraw:     e.withdraw,
		Escalate:     e.escalate,
	})
}
