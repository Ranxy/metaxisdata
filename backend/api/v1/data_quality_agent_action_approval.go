package v1

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentpolicy"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	qualityAgentActionApprovalPrefix       = "actionApprovals/"
	qualityAgentActionApprovalTTL          = 24 * time.Hour
	qualityAgentActionApprovalMaxDrafts    = 20
	qualityAgentActionApprovalMaxAttempts  = 5
	qualityAgentActionApprovalClaimLease   = 10 * time.Minute
	qualityAgentActionApprovalListMax      = 100
	qualityAgentActionApprovalAuditMethod  = "qualityAgent/actionApproval"
	qualityAgentActionApprovalSummaryRunes = 500
)

// actionExecutionOutcome is what one frozen-plan execution produced.
type actionExecutionOutcome struct {
	Status       storepb.QualityAgentActionApprovalStatus
	Result       *storepb.QualityAgentActionExecutionResult
	ErrorMessage string
	RoomContent  string
}

// RequestQualityAgentActionApproval freezes one publish request into an action
// approval. The group room and request message are re-read server-side: the
// binding must be active and COLLABORATE, and the request message must come from
// an active linked product member (never a guest, external user or the agent).
func (s *DataQualityService) RequestQualityAgentActionApproval(ctx context.Context, request dataquality.AgentActionApprovalRequest) (dataquality.AgentActionApprovalResult, error) {
	agent, err := s.store.GetQualityAgentByID(ctx, request.AgentID)
	if err != nil {
		return dataquality.AgentActionApprovalResult{}, errors.Wrap(err, "failed to read the action approval agent")
	}
	if agent == nil {
		return dataquality.AgentActionApprovalResult{}, connect.NewError(connect.CodeNotFound, errors.New("the quality agent was not found"))
	}
	if agent.State != store.QualityAgentStateActive {
		return dataquality.AgentActionApprovalResult{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("the agent is not active"))
	}
	conversation, err := s.store.GetQualityAgentConversationByID(ctx, request.ConversationID)
	if err != nil {
		return dataquality.AgentActionApprovalResult{}, errors.Wrap(err, "failed to read the action approval conversation")
	}
	if conversation == nil || conversation.AgentID != agent.ID || conversation.Kind != storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP || conversation.ArchivedAt != nil {
		return dataquality.AgentActionApprovalResult{}, connect.NewError(connect.CodeNotFound, errors.New("the group conversation was not found"))
	}
	binding, err := s.store.GetQualityAgentLiveConversationBindingByConversation(ctx, conversation.ID)
	if err != nil {
		return dataquality.AgentActionApprovalResult{}, errors.Wrap(err, "failed to read the group binding")
	}
	if binding == nil || binding.Status != storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE {
		return dataquality.AgentActionApprovalResult{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("the group binding is not active"))
	}
	if binding.Policy != storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_COLLABORATE {
		return dataquality.AgentActionApprovalResult{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("this group is read-only; the owner must switch it to collaborate before actions can be requested"))
	}
	requestMessage, err := s.store.GetQualityAgentRoomMessageByID(ctx, request.RequestRoomMessageID)
	if err != nil {
		return dataquality.AgentActionApprovalResult{}, errors.Wrap(err, "failed to read the action approval request message")
	}
	if requestMessage == nil || requestMessage.ConversationID != conversation.ID ||
		requestMessage.SenderKind != storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER ||
		requestMessage.SenderPrincipalID == nil || *requestMessage.SenderPrincipalID <= 0 {
		return dataquality.AgentActionApprovalResult{}, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("a publish request must name a message from a linked workspace member in this room"))
	}
	requester, err := s.store.GetUserByID(ctx, int(*requestMessage.SenderPrincipalID))
	if err != nil {
		return dataquality.AgentActionApprovalResult{}, errors.Wrap(err, "failed to read the action approval requester")
	}
	if requester == nil || requester.MemberDeleted || requester.Type != storepb.PrincipalType_END_USER {
		return dataquality.AgentActionApprovalResult{}, connect.NewError(connect.CodePermissionDenied, errors.New("the requester is no longer an active workspace member"))
	}
	plan, err := s.planQualityAgentAction(ctx, agent, request)
	if err != nil {
		return dataquality.AgentActionApprovalResult{}, err
	}
	planHash, err := qualityAgentActionPlanHash(plan)
	if err != nil {
		return dataquality.AgentActionApprovalResult{}, connect.NewError(connect.CodeInternal, err)
	}
	requesterName := strings.TrimSpace(requester.Name)
	if requesterName == "" {
		requesterName = strings.TrimSpace(requestMessage.SenderName)
	}
	dedupeKey := fmt.Sprintf("conv:%d:requester:%d:action:%d:plan:%s", conversation.ID, requester.ID, int32(request.Action), planHash)
	summary := common.TruncateUTF8Bytes(plan.GetSummary(), qualityAgentActionApprovalSummaryRunes)
	risk := common.TruncateUTF8Bytes(plan.GetRisk(), qualityAgentActionApprovalSummaryRunes)
	groupTitle := strings.TrimSpace(conversation.Title)
	if groupTitle == "" {
		groupTitle = "group chat"
	}
	groupNotice := fmt.Sprintf("Action approval requested: %s. Requested by %s. Waiting for the agent owner's decision.",
		summary, requesterName)
	created, isNew, err := s.store.CreateQualityAgentActionApproval(ctx, &store.CreateQualityAgentActionApprovalInput{
		WorkspaceID:          conversation.WorkspaceID,
		AgentID:              agent.ID,
		ConversationID:       conversation.ID,
		RequestRoomMessageID: requestMessage.ID,
		RequesterPrincipalID: int32(requester.ID),
		RequesterName:        requesterName,
		Action:               request.Action,
		Plan:                 plan,
		PlanHash:             planHash,
		DedupeKey:            dedupeKey,
		Summary:              summary,
		Risk:                 risk,
		GroupNotice:          groupNotice,
		ExpiresAt:            time.Now().UTC().Add(qualityAgentActionApprovalTTL),
	})
	if err != nil {
		return dataquality.AgentActionApprovalResult{}, actionApprovalStoreError(err)
	}
	approvalName := qualityAgentActionApprovalName(conversation.WorkspaceID, agent.ResourceID, created.ResourceID)
	if isNew {
		s.metrics.CountAgentActionApproval(metrics.AgentActionApprovalCreated)
		ownerNotice := fmt.Sprintf("Action approval requested: %s\nRequested by %s in %q.\nOpen the agent's approvals in metaxisdata to approve or deny.",
			summary, requesterName, groupTitle)
		if noticeErr := s.store.AppendQualityAgentActionApprovalOwnerNotice(ctx, conversation.WorkspaceID, agent.ID,
			ownerNotice, "action-approval-request:"+created.ResourceID); noticeErr != nil {
			slog.Warn("failed to write the owner action approval notice",
				slog.String("approval", approvalName), log.WithError(noticeErr))
		}
		if cardErr := agentim.EnqueueQualityAgentActionApprovalCard(ctx, s.store, created); cardErr != nil {
			slog.Warn("failed to queue the owner action approval card",
				slog.String("approval", approvalName), log.WithError(cardErr))
		}
		s.notifyQualityAgentActionApproval(ctx, agent, conversation, created)
		recordQualityAgentActionApprovalAudit(ctx, s.store, agent, created, int32(requester.ID), "requested", map[string]any{
			"requestedBy":    common.FormatUserUID(requester.ID),
			"requester":      requesterName,
			"conversation":   qualityAgentImConversationName(conversation.WorkspaceID, agent.ResourceID, conversation.ResourceID),
			"requestMessage": qualityAgentRoomMessageName(conversation.WorkspaceID, agent.ResourceID, conversation.ResourceID, requestMessage.ResourceID),
			"ownerApproval":  approvalName,
		})
	} else {
		s.metrics.CountAgentActionApproval(metrics.AgentActionApprovalExisting)
	}
	return dataquality.AgentActionApprovalResult{
		ApprovalName:       approvalName,
		ApprovalResourceID: created.ResourceID,
		Status:             qualityAgentActionApprovalStatusLabel(created.Status),
		Summary:            created.Summary,
		Created:            isNew,
	}, nil
}

// planQualityAgentAction validates one request against the current case, check,
// drafts and policies, and returns the frozen plan.
func (s *DataQualityService) planQualityAgentAction(ctx context.Context, agent *store.QualityAgentMessage, request dataquality.AgentActionApprovalRequest) (*storepb.QualityAgentActionPlan, error) {
	switch request.Action {
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_RUN_CHECK:
		return s.planRunAgentAction(ctx, agent, request)
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_REPAIR_CHECK:
		return s.planRepairAgentAction(ctx, agent, request)
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_CONTROL_CHECK:
		return s.planControlAgentAction(ctx, agent, request)
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_ADOPT_PENDING_DRAFTS:
		return s.planAdoptAgentAction(ctx, agent, request)
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_UNSPECIFIED:
		return nil, connectErrorInvalid("an action approval needs a known action")
	default:
		return nil, connectErrorInvalid("an action approval needs a known action")
	}
}

func (s *DataQualityService) planRunAgentAction(ctx context.Context, agent *store.QualityAgentMessage, request dataquality.AgentActionApprovalRequest) (*storepb.QualityAgentActionPlan, error) {
	openCase, _, err := s.agentCaseForRepair(ctx, int32(agent.PrincipalID), request.Case, permission.DataQualityRulesRun)
	if err != nil {
		return nil, actionPlanningError(err)
	}
	if openCase.State != store.QualityAgentCaseStateDiagnosed {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("only a diagnosed case can request a run"))
	}
	if openCase.RuleID == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the case is not about one check"))
	}
	rule, err := s.store.GetQualityRuleByID(ctx, *openCase.RuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the action approval check")
	}
	if rule == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("the case's check no longer exists"))
	}
	if rule.State != storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the check is paused, so it cannot run"))
	}
	if err := s.requireAgentRunBudget(ctx, agent, rule.ID); err != nil {
		return nil, err
	}
	policy, err := s.agentPolicy(ctx, agent, openCase.TargetGUID)
	if err != nil {
		return nil, err
	}
	plan := qualityAgentCaseActionPlan(openCase, rule, policy)
	plan.Summary = fmt.Sprintf("Run check %s now", qualityAgentCheckLabel(rule))
	plan.Impact = "Plans one immediate execution; the check's verdict closes or advances the case."
	plan.Risk = "Executes the check and spends one run from the agent's daily run budget for this check."
	return plan, nil
}

func (s *DataQualityService) planRepairAgentAction(ctx context.Context, agent *store.QualityAgentMessage, request dataquality.AgentActionApprovalRequest) (*storepb.QualityAgentActionPlan, error) {
	openCase, _, err := s.agentCaseForRepair(ctx, int32(agent.PrincipalID), request.Case, permission.DataQualityRulesRepair)
	if err != nil {
		return nil, actionPlanningError(err)
	}
	if openCase.RuleID == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the case is not about one check"))
	}
	rule, err := s.store.GetQualityRuleByID(ctx, *openCase.RuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the action approval check")
	}
	if rule == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("the case's check no longer exists"))
	}
	if rule.State != storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the check is paused, so a repair could never be verified"))
	}
	field := strings.TrimSpace(request.Field)
	if field == "" && request.Value != "" {
		return nil, connectErrorInvalid("repair_check without a field does not take a value")
	}
	if field != "" && request.Value == "" {
		return nil, connectErrorInvalid("repair_check needs a value for the field it names")
	}
	policy, err := s.agentPolicy(ctx, agent, openCase.TargetGUID)
	if err != nil {
		return nil, err
	}
	diagnosis, err := s.agentCaseDiagnosis(ctx, rule, openCase)
	if err != nil {
		return nil, err
	}
	config, err := s.revisedAgentConfig(ctx, rule, field, request.Value)
	if err != nil {
		return nil, actionPlanningError(err)
	}
	replay := dataquality.Replay{}
	if field != "" {
		executions, err := s.recentRuleExecutions(ctx, rule.ID, dataquality.ReplayWindow)
		if err != nil {
			return nil, err
		}
		settings, err := dataquality.LoadSettings(ctx, s.store)
		if err != nil {
			return nil, err
		}
		replay = dataquality.ReplayRule(dataquality.ReplayRequest{
			RuleType:         rule.RuleType,
			Proposed:         config,
			Current:          rule.Config,
			CurrentRevision:  rule.Revision,
			Executions:       executions,
			BaselineDefaults: settings.BaselineDefaults,
		})
	}
	verdict := policy.DecideRevise(agentpolicy.CaseFacts{
		State:           openCase.State,
		Attempts:        openCase.Attempts,
		Diagnosis:       diagnosis,
		ManualLock:      rule.ManualLock,
		PinnedFields:    rule.PinnedFields,
		ReplayAvailable: replay.Available,
	}, agentpolicy.FieldChange{Field: field})
	if !verdict.Allowed {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New(verdict.Reason))
	}
	if len(replay.Loosened) > 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf(
			"the change would turn failing runs into passes (%s), so it is not a repair; propose it instead",
			strings.Join(replay.Loosened, ", ")))
	}
	if err := s.requireAgentRepairBudget(ctx, agent); err != nil {
		return nil, err
	}
	plan := qualityAgentCaseActionPlan(openCase, rule, policy)
	if field != "" {
		current := qualityAgentConfigFieldValue(rule.Config, field)
		plan.Field = field
		plan.CurrentValue = current
		plan.ProposedValue = request.Value
		plan.Summary = fmt.Sprintf("Change %s on check %s from %s to %s",
			field, qualityAgentCheckLabel(rule), qualityAgentValueOrUnset(current), request.Value)
		plan.Impact = "Rewrites the check definition; a verification run follows."
		plan.Risk = "Changes what the check accepts or how it measures; the agent's daily repair budget is spent and the next run verifies it."
		return plan, nil
	}
	plan.CurrentValue = qualityAgentSchemaSnapshotSummary(rule.Config)
	plan.ProposedValue = qualityAgentSchemaSnapshotSummary(config)
	if plan.CurrentValue == "" && plan.ProposedValue == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the check has no column snapshot to align"))
	}
	plan.Summary = fmt.Sprintf("Align check %s column snapshot with the registry", qualityAgentCheckLabel(rule))
	plan.Impact = "Updates the check's expected column snapshot so it can run against the current registry."
	plan.Risk = "Rewrites the check definition's column snapshot; the agent's daily repair budget is spent and the next run verifies it."
	return plan, nil
}

func (s *DataQualityService) planControlAgentAction(ctx context.Context, agent *store.QualityAgentMessage, request dataquality.AgentActionApprovalRequest) (*storepb.QualityAgentActionPlan, error) {
	action := strings.ToUpper(strings.TrimSpace(request.ControlAction))
	if action != "PAUSE" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("only PAUSE is a supported control action"))
	}
	openCase, _, err := s.agentCaseForRepair(ctx, int32(agent.PrincipalID), request.Case, permission.DataQualityRulesRepair)
	if err != nil {
		return nil, actionPlanningError(err)
	}
	if openCase.RuleID == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the case is not about one check"))
	}
	rule, err := s.store.GetQualityRuleByID(ctx, *openCase.RuleID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the action approval check")
	}
	if rule == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("the case's check no longer exists"))
	}
	policy, err := s.agentPolicy(ctx, agent, openCase.TargetGUID)
	if err != nil {
		return nil, err
	}
	diagnosis, err := s.agentCaseDiagnosis(ctx, rule, openCase)
	if err != nil {
		return nil, err
	}
	verdict := policy.DecideControl(agentpolicy.CaseFacts{
		State:        openCase.State,
		Attempts:     openCase.Attempts,
		Diagnosis:    diagnosis,
		ManualLock:   rule.ManualLock,
		PinnedFields: rule.PinnedFields,
	}, agentpolicy.ControlAction(action))
	if !verdict.Allowed {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New(verdict.Reason))
	}
	if err := s.requireAgentRepairBudget(ctx, agent); err != nil {
		return nil, err
	}
	plan := qualityAgentCaseActionPlan(openCase, rule, policy)
	plan.ControlAction = action
	plan.Summary = fmt.Sprintf("Pause check %s", qualityAgentCheckLabel(rule))
	plan.Impact = "Pauses the check and escalates its case so a person decides whether to resume, archive or replace it."
	plan.Risk = "The check stops running immediately; the agent's daily repair budget is spent."
	return plan, nil
}

func (s *DataQualityService) planAdoptAgentAction(ctx context.Context, agent *store.QualityAgentMessage, request dataquality.AgentActionApprovalRequest) (*storepb.QualityAgentActionPlan, error) {
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return nil, err
	}
	target := strings.TrimSpace(request.Target)
	draftIDs := dedupeNonEmptyStrings(request.DraftIDs)
	var drafts []*store.QualitySuggestionMessage
	if len(draftIDs) > 0 {
		if len(draftIDs) > qualityAgentActionApprovalMaxDrafts {
			return nil, connectErrorInvalid("at most %d drafts can be adopted in one approval", qualityAgentActionApprovalMaxDrafts)
		}
		for _, id := range draftIDs {
			suggestion, err := s.ownerAdoptionDraft(ctx, workspaceID, agent.ID, id)
			if err != nil {
				return nil, actionPlanningError(err)
			}
			if target != "" && suggestion.TargetGUID != target {
				return nil, connectErrorInvalid("draft %q belongs to another target", suggestion.ResourceID)
			}
			drafts = append(drafts, suggestion)
		}
	} else {
		if target == "" {
			return nil, connectErrorInvalid("name a target or the drafts to adopt")
		}
		if inScope, err := s.adoptionTargetInScope(ctx, agent, target); err != nil {
			return nil, err
		} else if !inScope {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the target is outside the agent's database scope"))
		}
		pending, err := s.store.ListQualitySuggestions(ctx, &store.FindQualitySuggestionMessage{
			AgentID:    &agent.ID,
			TargetGUID: &target,
			Statuses:   []storepb.QualitySuggestionStatus{storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING},
			Kinds:      []storepb.QualitySuggestionKind{storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT},
			Limit:      intPointer(qualityAgentActionApprovalMaxDrafts + 1),
		})
		if err != nil {
			return nil, err
		}
		if len(pending) == 0 {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the target has no pending drafts to adopt"))
		}
		if len(pending) > qualityAgentActionApprovalMaxDrafts {
			return nil, connect.NewError(connect.CodeFailedPrecondition,
				errors.Errorf("the target has more than %d pending drafts; name the drafts to adopt", qualityAgentActionApprovalMaxDrafts))
		}
		drafts = pending
	}
	if len(drafts) == 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no pending drafts to adopt"))
	}
	// Explicit ids may name the same draft in short and full form; the frozen
	// plan must carry each resolved draft once or revalidation rejects it.
	seenDrafts := make(map[string]struct{}, len(drafts))
	uniqueDrafts := drafts[:0]
	for _, draft := range drafts {
		if _, duplicate := seenDrafts[draft.ResourceID]; duplicate {
			continue
		}
		seenDrafts[draft.ResourceID] = struct{}{}
		uniqueDrafts = append(uniqueDrafts, draft)
	}
	drafts = uniqueDrafts
	for _, draft := range drafts {
		inScope, err := s.adoptionTargetInScope(ctx, agent, draft.TargetGUID)
		if err != nil {
			return nil, err
		}
		if !inScope {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("draft %q belongs to a target outside the agent's database scope", draft.ResourceID))
		}
	}
	slices.SortFunc(drafts, func(a, b *store.QualitySuggestionMessage) int {
		if c := strings.Compare(a.TargetGUID, b.TargetGUID); c != 0 {
			return c
		}
		if a.Number != b.Number {
			if a.Number < b.Number {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ResourceID, b.ResourceID)
	})
	plan := &storepb.QualityAgentActionPlan{}
	targets := make(map[string]struct{})
	titles := make([]string, 0, len(drafts))
	for _, draft := range drafts {
		title := strings.TrimSpace(draft.Payload.GetRule().GetTitle())
		if title == "" {
			title = draft.ResourceID
		}
		fullID := common.FormatWorkspace(workspaceID) + "/qualitySuggestions/" + draft.ResourceID
		plan.DraftIds = append(plan.DraftIds, fullID)
		plan.Drafts = append(plan.Drafts, &storepb.QualityAgentPlannedDraft{
			Id:         fullID,
			Title:      title,
			Number:     draft.Number,
			Target:     draft.TargetGUID,
			TargetType: int32(draft.TargetType),
			Summary:    common.TruncateUTF8Bytes(strings.TrimSpace(draft.Payload.GetRule().GetRationale()), 200),
		})
		titles = append(titles, title)
		targets[draft.TargetGUID] = struct{}{}
	}
	if target == "" && len(targets) == 1 {
		for value := range targets {
			target = value
		}
	}
	if target != "" {
		plan.Target = target
		plan.TargetDisplay = qualityAgentTargetDisplay(nil, target)
		if len(drafts) > 0 {
			plan.TargetType = int32(drafts[0].TargetType)
		}
	} else {
		plan.TargetDisplay = "multiple targets"
	}
	plan.Summary = fmt.Sprintf("Adopt %d pending draft(s): %s", len(drafts), strings.Join(titles, ", "))
	plan.Impact = "Creates the drafted checks on their targets."
	plan.Risk = "Creates enabled checks from pending drafts; the owner's approval is the decision, and the agent's automatic adoption guardrails do not apply."
	return plan, nil
}

func qualityAgentCaseActionPlan(openCase *store.QualityAgentCaseMessage, rule *store.QualityRuleMessage, policy agentpolicy.Policy) *storepb.QualityAgentActionPlan {
	targetDisplay := qualityAgentTargetDisplay(rule.TargetPath, openCase.TargetGUID)
	caseDisplay := common.TruncateUTF8Bytes(strings.TrimSpace(openCase.Summary), 300)
	if caseDisplay == "" {
		caseDisplay = openCase.ResourceID
	}
	pinned := append([]string(nil), rule.PinnedFields...)
	slices.Sort(pinned)
	workspacePrefix := common.FormatWorkspace(openCase.WorkspaceID)
	return &storepb.QualityAgentActionPlan{
		Target:                 openCase.TargetGUID,
		TargetType:             int32(openCase.TargetType),
		TargetDisplay:          targetDisplay,
		Case:                   workspacePrefix + "/qualityAgentCases/" + openCase.ResourceID,
		CaseDisplay:            caseDisplay,
		Check:                  workspacePrefix + "/qualityRules/" + rule.ResourceID,
		CheckNumber:            rule.Number,
		CheckTitle:             rule.Title,
		ExpectedRuleRevision:   rule.Revision,
		ExpectedTargetMetaHash: hex.EncodeToString(rule.TargetMetaHash),
		ExpectedCaseState:      int32(openCase.State),
		ExpectedCaseAttempts:   openCase.Attempts,
		ExpectedRuleState:      int32(rule.State),
		ExpectedManualLock:     rule.ManualLock,
		ExpectedPinnedFields:   pinned,
		ExpectedParticipation:  policy.EffectiveLevel().Name(),
	}
}

// ExecuteQualityAgentActionApproval runs one claimed approval exactly once. It
// re-validates the frozen plan and the owner's budget before applying it; a
// changed plan is STALE, a budget or validation refusal is FAILED. A transient
// error is returned so the runner retries after the claim lease.
func (s *DataQualityService) ExecuteQualityAgentActionApproval(ctx context.Context, approval *store.QualityAgentActionApprovalMessage) error {
	if approval == nil || approval.ID == 0 {
		return common.Errorf(common.Invalid, "an action approval is required")
	}
	if approval.Attempts > qualityAgentActionApprovalMaxAttempts {
		return s.finishQualityAgentActionApproval(ctx, approval, actionExecutionOutcome{
			Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED,
			ErrorMessage: "execution attempts exhausted",
			RoomContent:  "Could not execute: the approval exceeded its execution attempts and needs a new request.",
		})
	}
	agent, err := s.store.GetQualityAgentByID(ctx, approval.AgentID)
	if err != nil {
		return errors.Wrap(err, "failed to read the action approval agent")
	}
	if agent == nil {
		return s.finishQualityAgentActionApproval(ctx, approval, actionExecutionOutcome{
			Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE,
			ErrorMessage: "the agent no longer exists",
			RoomContent:  "Not executed: the agent no longer exists.",
		})
	}
	staleReason, err := s.revalidateQualityAgentAction(ctx, agent, approval, approval.Plan)
	if err != nil {
		return err
	}
	if staleReason != "" {
		return s.finishQualityAgentActionApproval(ctx, approval, actionExecutionOutcome{
			Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE,
			ErrorMessage: staleReason,
			RoomContent:  "Not applied, or applied but not confirmed after a retry: " + staleReason + ". Check the check's recent runs.",
		})
	}
	outcome, err := s.executeFrozenQualityAgentAction(ctx, agent, approval, approval.Plan)
	if err != nil {
		return err
	}
	return s.finishQualityAgentActionApproval(ctx, approval, outcome)
}

func (s *DataQualityService) executeFrozenQualityAgentAction(ctx context.Context, agent *store.QualityAgentMessage, approval *store.QualityAgentActionApprovalMessage, plan *storepb.QualityAgentActionPlan) (actionExecutionOutcome, error) {
	principalID := int32(agent.PrincipalID)
	switch approval.Action {
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_RUN_CHECK:
		result, err := s.RunAgentCheck(ctx, principalID, plan.GetCase())
		if err != nil {
			return s.mapActionExecutionError(err, "run")
		}
		execution := &storepb.QualityAgentActionExecutionResult{
			Summary:         fmt.Sprintf("Run requested for check #%d; execution #%d is queued.", result.CheckNumber, result.ExecutionNumber),
			Check:           plan.GetCheck(),
			CheckNumber:     result.CheckNumber,
			ExecutionNumber: result.ExecutionNumber,
			State:           result.State,
		}
		return actionExecutionOutcome{
			Status:      storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED,
			Result:      execution,
			RoomContent: "Action approved and executed: " + execution.Summary,
		}, nil
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_REPAIR_CHECK:
		field := plan.GetField()
		value := plan.GetProposedValue()
		if field == "" {
			value = ""
		}
		result, err := s.ReviseAgentField(ctx, principalID, plan.GetCase(), field, value)
		if err != nil {
			return s.mapActionExecutionError(err, "repair")
		}
		summary := fmt.Sprintf("Aligned check #%d's column snapshot (revision %d).", result.CheckNumber, result.Revision)
		if result.Field != "" {
			summary = fmt.Sprintf("Changed %s on check #%d to %s (revision %d).", result.Field, result.CheckNumber, qualityAgentValueOrUnset(result.To), result.Revision)
		}
		execution := &storepb.QualityAgentActionExecutionResult{
			Summary:         summary,
			Check:           plan.GetCheck(),
			CheckNumber:     result.CheckNumber,
			ExecutionNumber: result.ExecutionNumber,
			Revision:        result.Revision,
			State:           result.State,
			Field:           result.Field,
			From:            result.From,
			To:              result.To,
		}
		return actionExecutionOutcome{
			Status:      storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED,
			Result:      execution,
			RoomContent: "Action approved and executed: " + execution.Summary,
		}, nil
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_CONTROL_CHECK:
		result, err := s.ControlAgentCheck(ctx, principalID, plan.GetCase(), plan.GetControlAction())
		if err != nil {
			return s.mapActionExecutionError(err, "control")
		}
		execution := &storepb.QualityAgentActionExecutionResult{
			Summary:     fmt.Sprintf("Paused check #%d (revision %d).", result.CheckNumber, result.Revision),
			Check:       plan.GetCheck(),
			CheckNumber: result.CheckNumber,
			Revision:    result.Revision,
			State:       result.State,
		}
		return actionExecutionOutcome{
			Status:      storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED,
			Result:      execution,
			RoomContent: "Action approved and executed: " + execution.Summary,
		}, nil
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_ADOPT_PENDING_DRAFTS:
		return s.executeAdoptQualityAgentAction(ctx, agent, approval, plan)
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_UNSPECIFIED:
		return actionExecutionOutcome{}, connect.NewError(connect.CodeInvalidArgument, errors.New("the approval has no action"))
	default:
		return actionExecutionOutcome{}, connect.NewError(connect.CodeInvalidArgument, errors.New("unknown action approval kind"))
	}
}

func (s *DataQualityService) executeAdoptQualityAgentAction(ctx context.Context, agent *store.QualityAgentMessage, approval *store.QualityAgentActionApprovalMessage, plan *storepb.QualityAgentActionPlan) (actionExecutionOutcome, error) {
	approverID := int32(0)
	if approval.DecidedBy != nil {
		approverID = *approval.DecidedBy
	}
	ownerID := approverID
	if agent.OwnerPrincipalID != nil {
		if owner, err := s.store.GetUserByID(ctx, int(*agent.OwnerPrincipalID)); err == nil && owner != nil && !owner.MemberDeleted && owner.Type == storepb.PrincipalType_END_USER {
			ownerID = *agent.OwnerPrincipalID
		}
	}
	if ownerID <= 0 {
		ownerID = approverID
	}
	agentActor, err := s.store.GetUserByID(ctx, agent.PrincipalID)
	if err != nil {
		return actionExecutionOutcome{}, errors.Wrap(err, "failed to read the agent principal for the adoption")
	}
	if agentActor == nil {
		return actionExecutionOutcome{
			Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED,
			ErrorMessage: "the agent principal no longer exists",
			RoomContent:  "Could not execute: the agent principal no longer exists.",
		}, nil
	}
	// The rule-create path checks the target permission of the context actor. The
	// executor is a background runner with no RPC caller, so it acts as the agent
	// principal (the same actor the autonomous adoption uses) while the owner stays
	// the credited approver and rule owner.
	adoptCtx := context.WithValue(ctx, common.UserContextKey, agentActor)
	drafts := make([]*store.QualitySuggestionMessage, 0, len(plan.GetDrafts()))
	for _, planned := range plan.GetDrafts() {
		suggestion, err := s.ownerAdoptionDraft(ctx, approval.WorkspaceID, agent.ID, planned.GetId())
		if err != nil {
			if actionStaleAdoptionError(err) {
				return actionExecutionOutcome{
					Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE,
					ErrorMessage: fmt.Sprintf("draft %s cannot be adopted: %v", planned.GetId(), err),
					RoomContent:  fmt.Sprintf("Not applied, or applied but not confirmed after a retry: draft %s cannot be adopted: %v", planned.GetId(), err),
				}, nil
			}
			return actionExecutionOutcome{}, err
		}
		if planned.GetTarget() != "" && suggestion.TargetGUID != planned.GetTarget() {
			return actionExecutionOutcome{
				Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE,
				ErrorMessage: "the frozen draft target changed",
				RoomContent:  "Not executed: the frozen draft target changed.",
			}, nil
		}
		drafts = append(drafts, suggestion)
	}
	var (
		outcome actionExecutionOutcome
		drained = make(map[agentTargetKey]struct{})
	)
	lockErr := s.store.WithQualityAgentAdvisoryLock(ctx, fmt.Sprintf("dqadopt:%d", agent.ID), func() error {
		// Re-read the claim under the same lock the other adoption paths use: a
		// draft withdrawn or adopted between the plan and this point makes the
		// frozen set stale before anything is written.
		for _, suggestion := range drafts {
			current, err := s.ownerAdoptionDraft(ctx, approval.WorkspaceID, agent.ID, qualityAgentSuggestionName(approval.WorkspaceID, suggestion.ResourceID))
			if err != nil {
				if actionStaleAdoptionError(err) {
					outcome = actionExecutionOutcome{
						Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE,
						ErrorMessage: fmt.Sprintf("draft %s cannot be adopted: %v", suggestion.ResourceID, err),
						RoomContent:  fmt.Sprintf("Not applied, or applied but not confirmed after a retry: draft %s cannot be adopted: %v", suggestion.ResourceID, err),
					}
					return nil
				}
				return err
			}
			if current.TargetGUID != suggestion.TargetGUID {
				outcome = actionExecutionOutcome{
					Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE,
					ErrorMessage: "the frozen draft target changed",
					RoomContent:  "Not executed: the frozen draft target changed.",
				}
				return nil
			}
		}
		result := &storepb.QualityAgentActionExecutionResult{State: "EXECUTED"}
		adopted := 0
		for _, suggestion := range drafts {
			state, err := s.approveAgentDraft(adoptCtx, approval.WorkspaceID, agent, suggestion, ownerID, approverID, drained)
			if err != nil {
				result.FailedDrafts = append(result.FailedDrafts, qualityAgentSuggestionName(approval.WorkspaceID, suggestion.ResourceID))
				outcome = actionExecutionOutcome{
					Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED,
					Result:       result,
					ErrorMessage: "draft adoption failed: " + err.Error(),
					RoomContent:  "Could not execute: draft adoption failed.",
				}
				return err
			}
			switch state {
			case agentDraftApproved:
				adopted++
				result.DraftIds = append(result.DraftIds, qualityAgentSuggestionName(approval.WorkspaceID, suggestion.ResourceID))
				result.AdoptedDrafts = append(result.AdoptedDrafts, qualityAgentSuggestionName(approval.WorkspaceID, suggestion.ResourceID))
			case agentDraftSkipped:
				result.SkippedDrafts = append(result.SkippedDrafts, qualityAgentSuggestionName(approval.WorkspaceID, suggestion.ResourceID))
			case agentDraftFailed:
				result.FailedDrafts = append(result.FailedDrafts, qualityAgentSuggestionName(approval.WorkspaceID, suggestion.ResourceID))
			default:
			}
		}
		result.Summary = fmt.Sprintf("Adopted %d of %d draft(s).", adopted, len(drafts))
		switch {
		case len(result.FailedDrafts) > 0:
			outcome = actionExecutionOutcome{
				Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED,
				Result:       result,
				ErrorMessage: "some drafts could not be adopted",
				RoomContent:  "Could not execute: " + result.Summary,
			}
		case len(result.SkippedDrafts) > 0:
			outcome = actionExecutionOutcome{
				Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE,
				Result:       result,
				ErrorMessage: "some drafts were no longer pending",
				RoomContent:  "Not applied completely, or applied but not confirmed after a retry: " + result.Summary,
			}
		default:
			outcome = actionExecutionOutcome{
				Status:      storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED,
				Result:      result,
				RoomContent: "Action approved and executed: " + result.Summary,
			}
		}
		return nil
	})
	if lockErr != nil {
		if errors.Is(lockErr, store.ErrQualityAgentBusy) {
			return actionExecutionOutcome{}, connect.NewError(connect.CodeAborted, errors.New("another adoption pass is running; retry shortly"))
		}
		if outcome.Status != storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_UNSPECIFIED {
			return outcome, nil
		}
		return actionExecutionOutcome{}, lockErr
	}
	if outcome.Status == storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED {
		s.resolveDrainedProposalAsks(ctx, drained)
	}
	return outcome, nil
}

// revalidateQualityAgentAction rechecks the frozen facts before execution. A
// non-empty reason is a STALE outcome; an error is a transient read failure.
func (s *DataQualityService) revalidateQualityAgentAction(ctx context.Context, agent *store.QualityAgentMessage, approval *store.QualityAgentActionApprovalMessage, plan *storepb.QualityAgentActionPlan) (string, error) {
	if plan == nil {
		return "the frozen plan is missing", nil
	}
	if agent.State != store.QualityAgentStateActive {
		return "the agent is paused or disabled", nil
	}
	conversation, err := s.store.GetQualityAgentConversationByID(ctx, approval.ConversationID)
	if err != nil {
		return "", err
	}
	if conversation == nil || conversation.ArchivedAt != nil {
		return "the group room is no longer active", nil
	}
	binding, err := s.store.GetQualityAgentLiveConversationBindingByConversation(ctx, conversation.ID)
	if err != nil {
		return "", err
	}
	if binding == nil || binding.Status != storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE {
		return "the group binding is no longer active", nil
	}
	if binding.Policy != storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_COLLABORATE {
		return "the group policy is no longer collaborate", nil
	}
	switch approval.Action {
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_ADOPT_PENDING_DRAFTS:
		return s.revalidateAdoptQualityAgentAction(ctx, agent, approval, plan)
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_RUN_CHECK,
		storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_REPAIR_CHECK,
		storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_CONTROL_CHECK:
		return s.revalidateCaseQualityAgentAction(ctx, agent, approval, plan)
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_UNSPECIFIED:
		return "the approval has no action", nil
	default:
		return "unknown action approval kind", nil
	}
}

func (s *DataQualityService) revalidateCaseQualityAgentAction(ctx context.Context, agent *store.QualityAgentMessage, approval *store.QualityAgentActionApprovalMessage, plan *storepb.QualityAgentActionPlan) (string, error) {
	perm := permission.DataQualityRulesRepair
	if approval.Action == storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_RUN_CHECK {
		perm = permission.DataQualityRulesRun
	}
	openCase, _, err := s.agentCaseForRepair(ctx, int32(agent.PrincipalID), plan.GetCase(), perm)
	if err != nil {
		if actionStalePlanningError(err) {
			return err.Error(), nil
		}
		return "", err
	}
	if openCase == nil {
		return "the case no longer exists", nil
	}
	if openCase.TargetGUID != plan.GetTarget() || int32(openCase.State) != plan.GetExpectedCaseState() || openCase.Attempts != plan.GetExpectedCaseAttempts() {
		return "the case changed since the plan was frozen", nil
	}
	if openCase.RuleID == nil {
		return "the case is no longer about one check", nil
	}
	rule, err := s.store.GetQualityRuleByID(ctx, *openCase.RuleID)
	if err != nil {
		return "", err
	}
	if rule == nil || common.FormatWorkspace(approval.WorkspaceID)+"/qualityRules/"+rule.ResourceID != plan.GetCheck() {
		return "the check is no longer the one in the plan", nil
	}
	if rule.Revision != plan.GetExpectedRuleRevision() || int32(rule.State) != plan.GetExpectedRuleState() ||
		hex.EncodeToString(rule.TargetMetaHash) != plan.GetExpectedTargetMetaHash() ||
		rule.ManualLock != plan.GetExpectedManualLock() {
		return "the check changed since the plan was frozen", nil
	}
	pinned := append([]string(nil), rule.PinnedFields...)
	slices.Sort(pinned)
	if !slices.Equal(pinned, plan.GetExpectedPinnedFields()) {
		return "the check's pinned fields changed since the plan was frozen", nil
	}
	policy, err := s.agentPolicy(ctx, agent, openCase.TargetGUID)
	if err != nil {
		return "", err
	}
	if policy.EffectiveLevel().Name() != plan.GetExpectedParticipation() {
		return "the agent's participation on this target changed since the plan was frozen", nil
	}
	return "", nil
}

func (s *DataQualityService) revalidateAdoptQualityAgentAction(ctx context.Context, agent *store.QualityAgentMessage, approval *store.QualityAgentActionApprovalMessage, plan *storepb.QualityAgentActionPlan) (string, error) {
	planned := plan.GetDrafts()
	if len(planned) == 0 {
		return "the frozen draft set is empty", nil
	}
	seen := make(map[string]struct{}, len(planned))
	for _, draft := range planned {
		if draft == nil || strings.TrimSpace(draft.GetId()) == "" {
			return "the frozen draft set is malformed", nil
		}
		id := draft.GetId()
		if _, duplicate := seen[id]; duplicate {
			return "the frozen draft set names a draft twice", nil
		}
		seen[id] = struct{}{}
		suggestion, err := s.ownerAdoptionDraft(ctx, approval.WorkspaceID, agent.ID, id)
		if err != nil {
			if actionStaleAdoptionError(err) {
				return fmt.Sprintf("draft %s cannot be adopted: %v", id, err), nil
			}
			return "", err
		}
		if suggestion.TargetGUID != draft.GetTarget() {
			return "the frozen draft target changed", nil
		}
		inScope, err := s.adoptionTargetInScope(ctx, agent, suggestion.TargetGUID)
		if err != nil {
			return "", err
		}
		if !inScope {
			return "a target left the agent's database scope", nil
		}
	}
	return "", nil
}

func (*DataQualityService) mapActionExecutionError(err error, verb string) (actionExecutionOutcome, error) {
	if err == nil {
		return actionExecutionOutcome{}, nil
	}
	switch connect.CodeOf(err) {
	case connect.CodeInternal, connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeCanceled, connect.CodeUnknown:
		return actionExecutionOutcome{}, err
	case connect.CodeResourceExhausted:
		message := fmt.Sprintf("%s refused: %s", verb, err.Error())
		return actionExecutionOutcome{
			Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED,
			ErrorMessage: message,
			RoomContent:  "Could not execute: " + message,
		}, nil
	case connect.CodeFailedPrecondition, connect.CodeAborted, connect.CodeNotFound, connect.CodePermissionDenied:
		message := fmt.Sprintf("the plan is stale: %s", err.Error())
		return actionExecutionOutcome{
			Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE,
			ErrorMessage: message,
			RoomContent:  "Not applied, or applied but not confirmed after a retry: " + message + ". Check the check's recent runs.",
		}, nil
	case connect.CodeInvalidArgument, connect.CodeAlreadyExists:
		message := fmt.Sprintf("%s failed: %s", verb, err.Error())
		return actionExecutionOutcome{
			Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED,
			ErrorMessage: message,
			RoomContent:  "Could not execute: " + message,
		}, nil
	default:
		message := fmt.Sprintf("%s failed: %s", verb, err.Error())
		return actionExecutionOutcome{
			Status:       storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED,
			ErrorMessage: message,
			RoomContent:  "Could not execute: " + message,
		}, nil
	}
}

func (s *DataQualityService) finishQualityAgentActionApproval(ctx context.Context, approval *store.QualityAgentActionApprovalMessage, outcome actionExecutionOutcome) error {
	updated, err := s.store.FinishQualityAgentActionApproval(ctx, &store.FinishQualityAgentActionApprovalInput{
		ApprovalID:   approval.ID,
		Status:       outcome.Status,
		Result:       outcome.Result,
		ErrorMessage: outcome.ErrorMessage,
		RoomContent:  outcome.RoomContent,
		Now:          time.Now().UTC(),
	})
	if err != nil {
		return actionApprovalStoreError(err)
	}
	agent, agentErr := s.store.GetQualityAgentByID(ctx, approval.AgentID)
	if agentErr == nil && agent != nil {
		if cardErr := agentim.UpdateQualityAgentActionApprovalCard(ctx, s.store, updated, agentim.CardUpdateHint{}); cardErr != nil {
			slog.Warn("failed to update the owner action approval card",
				slog.String("approval", qualityAgentActionApprovalName(updated.WorkspaceID, agent.ResourceID, updated.ResourceID)),
				log.WithError(cardErr))
		}
		actorID := requesterOrZero(updated.RequesterPrincipalID)
		event := "executed"
		switch outcome.Status {
		case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED:
			event = "failed"
			s.metrics.CountAgentActionApproval(metrics.AgentActionApprovalFailed)
		case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE:
			event = "stale"
			s.metrics.CountAgentActionApproval(metrics.AgentActionApprovalStale)
		case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED:
			s.metrics.CountAgentActionApproval(metrics.AgentActionApprovalExecuted)
		default:
		}
		recordQualityAgentActionApprovalAudit(ctx, s.store, agent, updated, actorID, event, nil)
		if wakeErr := s.store.WakeQualityAgentCollabSession(ctx, updated.WorkspaceID, updated.AgentID, time.Now().UTC()); wakeErr != nil {
			slog.Warn("failed to wake the collab session after an action approval",
				slog.String("approval", updated.ResourceID), log.WithError(wakeErr))
		}
	}
	return nil
}

func (s *DataQualityService) notifyQualityAgentActionApproval(ctx context.Context, agent *store.QualityAgentMessage, conversation *store.QualityAgentConversationMessage, approval *store.QualityAgentActionApprovalMessage) {
	if s.notifier == nil || agent == nil || conversation == nil || approval == nil {
		return
	}
	// The request read the agent before the store locked it; resolve the owner
	// again so a concurrent transfer cannot send this approval's details to the
	// previous owner.
	ownerID := int32(0)
	if current, err := s.store.GetQualityAgentByID(ctx, agent.ID); err == nil && current != nil && current.OwnerPrincipalID != nil {
		ownerID = *current.OwnerPrincipalID
	}
	if ownerID <= 0 && approval.ApproverPrincipalID != nil {
		ownerID = *approval.ApproverPrincipalID
	}
	if ownerID <= 0 {
		return
	}
	owner, err := s.store.GetUserByID(ctx, int(ownerID))
	if err != nil || owner == nil || owner.MemberDeleted || owner.Type != storepb.PrincipalType_END_USER {
		return
	}
	detail := &storepb.QualityAgentActionApprovalDetail{
		Agent:             qualityAgentResourceName(conversation.WorkspaceID, agent.ResourceID),
		AgentName:         agent.DisplayName,
		Approval:          qualityAgentActionApprovalName(conversation.WorkspaceID, agent.ResourceID, approval.ResourceID),
		ConversationTitle: conversation.Title,
		Action:            qualityAgentActionKindName(approval.Action),
		Summary:           approval.Summary,
		RequesterName:     approval.RequesterName,
		ExpiresAt:         timestamppb.New(approval.ExpiresAt),
	}
	if err := s.notifier.SendQualityAgentActionApproval(ctx, ownerID, "action-approval:"+approval.ResourceID, detail); err != nil {
		slog.Warn("failed to notify the owner about an action approval",
			slog.String("approval", approval.ResourceID), log.WithError(err))
	}
}

func recordQualityAgentActionApprovalAudit(ctx context.Context, stores *store.Store, agent *store.QualityAgentMessage, approval *store.QualityAgentActionApprovalMessage, actorID int32, event string, extra map[string]any) {
	if stores == nil || agent == nil || approval == nil {
		return
	}
	var planMap, executionMap map[string]any
	if approval.Plan != nil {
		planMap = qualityAgentProtoJSONMap(approval.Plan)
	}
	if approval.ExecutionResult != nil {
		executionMap = qualityAgentProtoJSONMap(approval.ExecutionResult)
	}
	payload := map[string]any{
		"event":         event,
		"approval":      qualityAgentActionApprovalName(approval.WorkspaceID, agent.ResourceID, approval.ResourceID),
		"action":        qualityAgentActionKindName(approval.Action),
		"status":        qualityAgentActionApprovalStatusLabel(approval.Status),
		"summary":       approval.Summary,
		"planHash":      approval.PlanHash,
		"plan":          planMap,
		"agent":         qualityAgentResourceName(approval.WorkspaceID, agent.ResourceID),
		"requester":     common.FormatUserUID(int(requesterOrZero(approval.RequesterPrincipalID))),
		"requesterName": approval.RequesterName,
		"execution":     executionMap,
	}
	if approval.DecidedBy != nil && *approval.DecidedBy > 0 {
		payload["approvedBy"] = common.FormatUserUID(int(*approval.DecidedBy))
	}
	if approval.Error != "" {
		payload["error"] = approval.Error
	}
	if conversation, convErr := stores.GetQualityAgentConversationByID(ctx, approval.ConversationID); convErr == nil && conversation != nil {
		payload["conversation"] = qualityAgentImConversationName(approval.WorkspaceID, agent.ResourceID, conversation.ResourceID)
		payload["conversationTitle"] = conversation.Title
	}
	for key, value := range extra {
		payload[key] = value
	}
	request, err := structpb.NewStruct(payload)
	if err != nil {
		slog.Warn("failed to encode the action approval audit request", log.WithError(err))
		return
	}
	response, _ := structpb.NewStruct(map[string]any{
		"status": qualityAgentActionApprovalStatusLabel(approval.Status),
	})
	user := ""
	if actorID > 0 {
		user = common.FormatUserUID(int(actorID))
	}
	severity := storepb.AuditLogSeverity_INFO
	if event == "failed" || event == "stale" || event == "denied" || event == "cancelled" {
		severity = storepb.AuditLogSeverity_WARNING
	}
	if _, auditErr := stores.CreateAuditLog(ctx, &storepb.AuditLog{
		Parent:   common.FormatWorkspace(approval.WorkspaceID),
		Method:   qualityAgentActionApprovalAuditMethod,
		Resource: qualityAgentActionApprovalName(approval.WorkspaceID, agent.ResourceID, approval.ResourceID),
		User:     user,
		Severity: severity,
		Request:  request,
		Response: response,
		Status:   &storepb.AuditLogStatus{Message: "ok"},
	}); auditErr != nil {
		slog.Warn("failed to write the action approval audit row", log.WithError(auditErr))
	}
}

func qualityAgentActionPlanHash(plan *storepb.QualityAgentActionPlan) (string, error) {
	// protojson perturbs whitespace with a per-binary seed; the plan hash is a
	// dedupe key that must survive a rebuild, so hash the deterministic wire
	// encoding instead.
	encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(plan)
	if err != nil {
		return "", errors.Wrap(err, "failed to encode the action plan")
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func qualityAgentProtoJSONMap(message proto.Message) map[string]any {
	if message == nil {
		return nil
	}
	encoded, err := protojson.Marshal(message)
	if err != nil || len(encoded) == 0 {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil
	}
	return out
}

func qualityAgentTargetDisplay(path *storepb.QualityTargetPath, fallback string) string {
	if path != nil {
		parts := make([]string, 0, 5)
		for _, value := range []string{path.GetInstance(), path.GetDatabase(), path.GetSchema(), path.GetObject(), path.GetColumn()} {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				parts = append(parts, trimmed)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, ".")
		}
	}
	return fallback
}

func qualityAgentCheckLabel(rule *store.QualityRuleMessage) string {
	if rule == nil {
		return "check"
	}
	title := strings.TrimSpace(rule.Title)
	switch {
	case title != "" && rule.Number > 0:
		return fmt.Sprintf("%s (#%d)", title, rule.Number)
	case title != "":
		return title
	case rule.Number > 0:
		return fmt.Sprintf("#%d", rule.Number)
	default:
		return rule.ResourceID
	}
}

func qualityAgentValueOrUnset(value string) string {
	if strings.TrimSpace(value) == "" {
		return "(unset)"
	}
	return value
}

func qualityAgentConfigFieldValue(config *storepb.QualityRuleConfig, field string) string {
	if config == nil {
		return ""
	}
	switch field {
	case "range.min":
		return config.GetRange().GetMin()
	case "range.max":
		return config.GetRange().GetMax()
	case "regex.pattern":
		return config.GetRegex().GetPattern()
	case "cel_expression.expression":
		return config.GetCelExpression().GetExpression()
	}
	if strings.HasPrefix(field, "filter.clauses[") {
		rest := strings.TrimPrefix(field, "filter.clauses[")
		closeIndex := strings.Index(rest, "]")
		if closeIndex > 0 {
			clauseIndex, err := strconv.Atoi(rest[:closeIndex])
			valuePart := rest[closeIndex+1:]
			if err == nil && strings.HasPrefix(valuePart, ".values[") && strings.HasSuffix(valuePart, "]") {
				valueIndex, valueErr := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(valuePart, ".values["), "]"))
				clauses := config.GetFilter().GetClauses()
				if valueErr == nil && clauseIndex >= 0 && clauseIndex < len(clauses) {
					values := clauses[clauseIndex].GetValues()
					if valueIndex >= 0 && valueIndex < len(values) {
						return values[valueIndex]
					}
				}
			}
		}
		return ""
	}
	path, index, ok := qualityAgentIndexedField(field)
	if !ok {
		return ""
	}
	switch path {
	case "null_percent.null_values":
		values := config.GetNullPercent().GetNullValues()
		if index >= 0 && index < len(values) {
			return values[index]
		}
	case "accepted_values.values":
		values := config.GetAcceptedValues().GetValues()
		if index >= 0 && index < len(values) {
			return values[index]
		}
	default:
	}
	return ""
}

func qualityAgentIndexedField(field string) (string, int, bool) {
	open := strings.LastIndex(field, "[")
	if open < 0 || !strings.HasSuffix(field, "]") {
		return "", 0, false
	}
	index, err := strconv.Atoi(field[open+1 : len(field)-1])
	if err != nil {
		return "", 0, false
	}
	return field[:open], index, true
}

func qualityAgentSchemaSnapshotSummary(config *storepb.QualityRuleConfig) string {
	columns := config.GetSchemaDrift().GetExpectedColumns()
	if len(columns) == 0 {
		return ""
	}
	parts := make([]string, 0, len(columns))
	for _, column := range columns {
		if column == nil {
			continue
		}
		name := strings.TrimSpace(column.GetName())
		if name == "" {
			continue
		}
		if kind := strings.TrimSpace(column.GetType()); kind != "" {
			name += " " + kind
		}
		parts = append(parts, name)
	}
	return common.TruncateUTF8Bytes(strings.Join(parts, ", "), 600)
}

func dedupeNonEmptyStrings(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func qualityAgentSuggestionName(workspaceID, resourceID string) string {
	return common.FormatWorkspace(workspaceID) + "/qualitySuggestions/" + resourceID
}

func qualityAgentActionKindName(action storepb.QualityAgentActionKind) string {
	switch action {
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_RUN_CHECK:
		return "run_check"
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_REPAIR_CHECK:
		return "repair_check"
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_CONTROL_CHECK:
		return "control_check"
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_ADOPT_PENDING_DRAFTS:
		return "adopt_pending_drafts"
	case storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_UNSPECIFIED:
		return "unspecified"
	default:
		return "unknown"
	}
}

func qualityAgentActionApprovalStatusLabel(status storepb.QualityAgentActionApprovalStatus) string {
	switch status {
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING:
		return "pending"
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_APPROVED:
		return "approved"
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTING:
		return "executing"
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED:
		return "executed"
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED:
		return "failed"
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE:
		return "stale"
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_DENIED:
		return "denied"
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXPIRED:
		return "expired"
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED:
		return "cancelled"
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_UNSPECIFIED:
		return "unspecified"
	default:
		return "unknown"
	}
}

func qualityAgentActionApprovalName(workspaceID, agentResourceID, approvalResourceID string) string {
	return qualityAgentResourceName(workspaceID, agentResourceID) + "/" + qualityAgentActionApprovalPrefix + approvalResourceID
}

func actionPlanningError(err error) error {
	return err
}

func actionStalePlanningError(err error) bool {
	if err == nil {
		return false
	}
	switch connect.CodeOf(err) {
	case connect.CodeInvalidArgument, connect.CodeFailedPrecondition, connect.CodeNotFound, connect.CodePermissionDenied, connect.CodeAborted:
		return true
	default:
		return false
	}
}

func actionStaleAdoptionError(err error) bool {
	if err == nil {
		return false
	}
	switch connect.CodeOf(err) {
	case connect.CodeAborted, connect.CodeNotFound, connect.CodeInvalidArgument, connect.CodeFailedPrecondition:
		return true
	default:
		return false
	}
}

func actionApprovalStoreError(err error) error {
	if err == nil {
		return nil
	}
	switch common.ErrorCode(err) {
	case common.Conflict:
		return connect.NewError(connect.CodeAborted, err)
	case common.NotAuthorized:
		return connect.NewError(connect.CodePermissionDenied, err)
	case common.NotFound:
		return connect.NewError(connect.CodeNotFound, err)
	case common.Invalid:
		return connect.NewError(connect.CodeInvalidArgument, err)
	default:
		return err
	}
}

func requesterOrZero(value *int32) int32 {
	if value == nil {
		return 0
	}
	return *value
}
