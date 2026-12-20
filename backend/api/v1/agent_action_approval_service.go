package v1

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	qualityReportResourcePrefix              = "reports/"
	qualityAgentReportShareAuditMethod       = "qualityAgent/reportShare"
	qualityAgentReportShareSummaryRunes      = 800
	qualityAgentReportShareIdempotencyWindow = time.Minute
)

// ListQualityAgentActionApprovals lists one agent's action approvals newest
// first. It expires pending approvals whose decision window elapsed first so
// the list never shows a stale PENDING row.
func (s *QualityAgentImService) ListQualityAgentActionApprovals(ctx context.Context, req *connect.Request[v1pb.ListQualityAgentActionApprovalsRequest]) (*connect.Response[v1pb.ListQualityAgentActionApprovalsResponse], error) {
	workspaceID, agent, err := s.agentForRequest(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	if _, err := s.store.ExpireQualityAgentActionApprovals(ctx, time.Now().UTC(), 100); err != nil {
		return nil, errors.Wrap(err, "failed to expire the pending action approvals")
	}
	statuses := make([]storepb.QualityAgentActionApprovalStatus, 0, len(req.Msg.GetStatuses()))
	for _, status := range req.Msg.GetStatuses() {
		value := storepb.QualityAgentActionApprovalStatus(status)
		if value == storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_UNSPECIFIED {
			continue
		}
		if !knownQualityAgentActionApprovalStatus(value) {
			return nil, connectErrorInvalid("unknown action approval status")
		}
		statuses = append(statuses, value)
	}
	action := storepb.QualityAgentActionKind(req.Msg.GetAction())
	if action != storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_UNSPECIFIED && !knownQualityAgentActionKind(action) {
		return nil, connectErrorInvalid("unknown action approval kind")
	}
	var conversationID *int64
	if raw := strings.TrimSpace(req.Msg.GetConversation()); raw != "" {
		workspace, agentResourceID, conversationResourceID, parseErr := parseQualityAgentImConversationName(raw)
		if parseErr != nil {
			return nil, connectErrorInvalid("%v", parseErr)
		}
		if !isCurrentWorkspace(workspace, workspaceID) || agentResourceID != agent.ResourceID {
			return nil, connectErrorInvalid("the conversation filter belongs to another agent")
		}
		conversation, findErr := s.store.GetQualityAgentConversationByResourceID(ctx, conversationResourceID)
		if findErr != nil {
			return nil, errors.Wrap(findErr, "failed to read the conversation filter")
		}
		if conversation == nil || conversation.AgentID != agent.ID {
			return nil, connectErrorInvalid("the conversation filter was not found for this agent")
		}
		value := conversation.ID
		conversationID = &value
	}
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), qualityAgentActionApprovalListMax, defaultQualityAgentConversationPageSize)
	if err != nil {
		return nil, err
	}
	approvals, err := s.store.ListQualityAgentActionApprovals(ctx, &store.FindQualityAgentActionApprovals{
		AgentID:        agent.ID,
		ConversationID: conversationID,
		Statuses:       statuses,
		Action:         action,
		Limit:          offset.limit + 1,
		Offset:         offset.offset,
	})
	if err != nil {
		return nil, connectErrorStore(err, "failed to list the action approvals")
	}
	approvals, nextPageToken, err := paginate(approvals, offset)
	if err != nil {
		return nil, err
	}
	canDecide, _, err := s.actionApprovalAuthority(ctx, agent)
	if err != nil {
		return nil, err
	}
	response := &v1pb.ListQualityAgentActionApprovalsResponse{NextPageToken: nextPageToken}
	for _, approval := range approvals {
		view, convertErr := s.actionApprovalToV1(ctx, workspaceID, agent, approval, canDecide && approval.Status == storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING)
		if convertErr != nil {
			return nil, convertErr
		}
		response.QualityAgentActionApprovals = append(response.QualityAgentActionApprovals, view)
	}
	return connect.NewResponse(response), nil
}

// GetQualityAgentActionApproval reads one approval with its frozen plan.
func (s *QualityAgentImService) GetQualityAgentActionApproval(ctx context.Context, req *connect.Request[v1pb.GetQualityAgentActionApprovalRequest]) (*connect.Response[v1pb.QualityAgentActionApproval], error) {
	workspaceID, agent, resourceID, err := s.actionApprovalForRequest(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	if _, err := s.store.ExpireQualityAgentActionApprovals(ctx, time.Now().UTC(), 100); err != nil {
		return nil, errors.Wrap(err, "failed to expire the pending action approvals")
	}
	approval, err := s.store.GetQualityAgentActionApproval(ctx, agent.ID, resourceID)
	if err != nil {
		return nil, connectErrorStore(err, "failed to read the action approval")
	}
	if approval == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("action approval %q not found", resourceID))
	}
	canDecide, _, err := s.actionApprovalAuthority(ctx, agent)
	if err != nil {
		return nil, err
	}
	view, err := s.actionApprovalToV1(ctx, workspaceID, agent, approval, canDecide && approval.Status == storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(view), nil
}

// ApproveQualityAgentActionApproval approves one pending frozen plan.
func (s *QualityAgentImService) ApproveQualityAgentActionApproval(ctx context.Context, req *connect.Request[v1pb.ApproveQualityAgentActionApprovalRequest]) (*connect.Response[v1pb.QualityAgentActionApproval], error) {
	return s.decideQualityAgentActionApproval(ctx, req.Msg.GetName(), true, req.Msg.GetExpectedRevision())
}

// DenyQualityAgentActionApproval denies one pending frozen plan.
func (s *QualityAgentImService) DenyQualityAgentActionApproval(ctx context.Context, req *connect.Request[v1pb.DenyQualityAgentActionApprovalRequest]) (*connect.Response[v1pb.QualityAgentActionApproval], error) {
	return s.decideQualityAgentActionApproval(ctx, req.Msg.GetName(), false, req.Msg.GetExpectedRevision())
}

func (s *QualityAgentImService) decideQualityAgentActionApproval(ctx context.Context, name string, approve bool, expectedRevision int32) (*connect.Response[v1pb.QualityAgentActionApproval], error) {
	workspaceID, agent, resourceID, err := s.actionApprovalForRequest(ctx, name)
	if err != nil {
		return nil, err
	}
	allowed, ownerlessAdmin, err := s.actionApprovalAuthority(ctx, agent)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only the agent's current owner (or an administrator when the agent has no active owner) may decide an action approval"))
	}
	deciderID := int32(currentUserID(ctx))
	updated, changed, err := s.store.DecideQualityAgentActionApproval(ctx, &store.DecideQualityAgentActionApprovalInput{
		AgentID:             agent.ID,
		ResourceID:          resourceID,
		Approve:             approve,
		DecidedBy:           deciderID,
		ExpectedRevision:    expectedRevision,
		AllowOwnerlessAdmin: ownerlessAdmin,
		Now:                 time.Now().UTC(),
	})
	if err != nil {
		return nil, actionApprovalStoreError(err)
	}
	event := "approved"
	if !approve {
		event = "denied"
	}
	if cardErr := agentim.UpdateQualityAgentActionApprovalCard(ctx, s.store, updated, agentim.CardUpdateHint{}); cardErr != nil {
		slog.Warn("failed to update the owner action approval card",
			slog.String("approval", qualityAgentActionApprovalName(workspaceID, agent.ResourceID, updated.ResourceID)),
			log.WithError(cardErr))
	}
	if changed {
		switch updated.Status {
		case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_APPROVED:
			if approve {
				s.metrics.CountAgentActionApproval(metrics.AgentActionApprovalApproved)
			}
		case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_DENIED:
			if !approve {
				s.metrics.CountAgentActionApproval(metrics.AgentActionApprovalDenied)
			}
		case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXPIRED:
			event = "expired"
			s.metrics.CountAgentActionApproval(metrics.AgentActionApprovalExpired)
		case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED:
			event = "cancelled"
		default:
		}
		recordQualityAgentActionApprovalAudit(ctx, s.store, agent, updated, deciderID, event, map[string]any{
			"approvedBy": common.FormatUserUID(int(deciderID)),
		})
	}
	view, err := s.actionApprovalToV1(ctx, workspaceID, agent, updated, allowed && updated.Status == storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(view), nil
}

// ShareQualityAgentReport shares one agent report's summary and product link to
// a bound group room. The report must be ready and belong to this agent; the
// link needs the workspace's external_url and never grants report access by
// itself (the product enforces the caller's report permission).
func (s *QualityAgentImService) ShareQualityAgentReport(ctx context.Context, req *connect.Request[v1pb.ShareQualityAgentReportRequest]) (*connect.Response[v1pb.ShareQualityAgentReportResponse], error) {
	workspace, agentResourceID, conversationResourceID, err := parseQualityAgentImConversationName(req.Msg.GetConversation())
	if err != nil {
		return nil, connectErrorInvalid("%v", err)
	}
	workspaceID, agent, err := s.agentForRequest(ctx, qualityAgentResourceName(workspace, agentResourceID))
	if err != nil {
		return nil, err
	}
	allowed, _, err := s.actionApprovalAuthority(ctx, agent)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only the agent's current owner (or an administrator when the agent has no active owner) may share its reports"))
	}
	conversation, err := s.store.GetQualityAgentConversationByResourceID(ctx, conversationResourceID)
	if err != nil {
		return nil, connectErrorStore(err, "failed to read the report share conversation")
	}
	if conversation == nil || conversation.AgentID != agent.ID || !isCurrentWorkspace(conversation.WorkspaceID, workspaceID) ||
		conversation.Kind != storepb.QualityAgentConversationKind_QUALITY_AGENT_CONVERSATION_KIND_GROUP || conversation.ArchivedAt != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("quality agent conversation %q not found", conversationResourceID))
	}
	binding, err := s.store.GetQualityAgentLiveConversationBindingByConversation(ctx, conversation.ID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the group binding")
	}
	if binding == nil || binding.Status != storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the group binding is not active"))
	}
	reportWorkspace, reportResourceID, err := parseQualityAgentReportName(req.Msg.GetReport())
	if err != nil {
		return nil, connectErrorInvalid("%v", err)
	}
	if !isCurrentWorkspace(reportWorkspace, workspaceID) {
		return nil, connectErrorInvalid("the report belongs to another workspace")
	}
	report, err := s.store.GetReportByResourceID(ctx, reportResourceID)
	if err != nil {
		return nil, connectErrorStore(err, "failed to read the report")
	}
	if report == nil || report.DeletedAt != nil || report.ReadyAt == nil || !isCurrentWorkspace(report.WorkspaceID, workspaceID) {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("report %q not found", reportResourceID))
	}
	if report.AgentID != agent.ID {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("only one of this agent's reports can be shared from its group conversation"))
	}
	link := ""
	if setting, settingErr := s.store.GetWorkspaceGeneralSetting(ctx); settingErr == nil && setting != nil {
		if base := strings.TrimRight(strings.TrimSpace(setting.GetExternalUrl()), "/"); base != "" {
			link = base + "/reports/" + conversation.WorkspaceID + "/" + report.ResourceID
		}
	}
	content := qualityAgentReportShareContent(report, link)
	bucketSeconds := time.Now().UTC().Truncate(qualityAgentReportShareIdempotencyWindow).Unix()
	idempotencyKey := fmt.Sprintf("report-share:%d:%d:%d", report.ID, conversation.ID, bucketSeconds)
	room, err := s.store.CreateQualityAgentGroupAgentMessage(ctx, &store.CreateQualityAgentGroupAgentMessageInput{
		WorkspaceID:    conversation.WorkspaceID,
		ConversationID: conversation.ID,
		Content:        content,
		IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		return nil, actionApprovalStoreError(err)
	}
	roomName := ""
	if room != nil {
		roomName = qualityAgentRoomMessageName(conversation.WorkspaceID, agent.ResourceID, conversation.ResourceID, room.ResourceID)
	}
	recordQualityAgentReportShareAudit(ctx, s.store, agent, conversation, report, int32(currentUserID(ctx)), link, roomName)
	return connect.NewResponse(&v1pb.ShareQualityAgentReportResponse{
		Report:       req.Msg.GetReport(),
		Conversation: req.Msg.GetConversation(),
		RoomMessage:  roomName,
		Link:         link,
	}), nil
}

func qualityAgentReportShareContent(report *store.ReportMessage, link string) string {
	var builder strings.Builder
	title := strings.TrimSpace(report.Title)
	if title == "" {
		title = report.ResourceID
	}
	fmt.Fprintf(&builder, "Report: %s\n", title)
	if summary := strings.TrimSpace(report.Summary); summary != "" {
		_, _ = builder.WriteString("\n")
		_, _ = builder.WriteString(common.TruncateUTF8Bytes(summary, qualityAgentReportShareSummaryRunes))
		_, _ = builder.WriteString("\n")
	}
	if link != "" {
		fmt.Fprintf(&builder, "\nOpen in metaxisdata: %s\n", link)
	} else {
		_, _ = builder.WriteString("\nOpen the report in metaxisdata.\n")
	}
	_, _ = builder.WriteString("\nShared by the agent owner.")
	return builder.String()
}

func recordQualityAgentReportShareAudit(ctx context.Context, stores *store.Store, agent *store.QualityAgentMessage, conversation *store.QualityAgentConversationMessage, report *store.ReportMessage, actorID int32, link, roomName string) {
	if stores == nil || agent == nil || conversation == nil || report == nil {
		return
	}
	request, err := structpb.NewStruct(map[string]any{
		"report":       qualityAgentReportName(conversation.WorkspaceID, report.ResourceID),
		"conversation": qualityAgentImConversationName(conversation.WorkspaceID, agent.ResourceID, conversation.ResourceID),
		"roomMessage":  roomName,
		"link":         link,
		"sharedBy":     common.FormatUserUID(int(actorID)),
	})
	if err != nil {
		return
	}
	response, _ := structpb.NewStruct(map[string]any{"roomMessage": roomName})
	user := ""
	if actorID > 0 {
		user = common.FormatUserUID(int(actorID))
	}
	if _, auditErr := stores.CreateAuditLog(ctx, &storepb.AuditLog{
		Parent:   common.FormatWorkspace(conversation.WorkspaceID),
		Method:   qualityAgentReportShareAuditMethod,
		Resource: qualityAgentReportName(conversation.WorkspaceID, report.ResourceID),
		User:     user,
		Severity: storepb.AuditLogSeverity_INFO,
		Request:  request,
		Response: response,
		Status:   &storepb.AuditLogStatus{Message: "ok"},
	}); auditErr != nil {
		slog.Warn("failed to write the report share audit row", log.WithError(auditErr))
	}
}

func (s *QualityAgentImService) actionApprovalForRequest(ctx context.Context, name string) (string, *store.QualityAgentMessage, string, error) {
	workspace, agentResourceID, approvalResourceID, err := parseQualityAgentActionApprovalName(name)
	if err != nil {
		return "", nil, "", connectErrorInvalid("%v", err)
	}
	workspaceID, agent, err := s.agentForRequest(ctx, qualityAgentResourceName(workspace, agentResourceID))
	if err != nil {
		return "", nil, "", err
	}
	return workspaceID, agent, approvalResourceID, nil
}

// actionApprovalAuthority reports whether the caller may decide this agent's
// approvals. Administrator fallback applies only while the agent has no active
// owner; an active owner's approval is required otherwise.
func (s *QualityAgentImService) actionApprovalAuthority(ctx context.Context, agent *store.QualityAgentMessage) (bool, bool, error) {
	user, _ := GetUserFromContext(ctx)
	return qualityAgentActionApprovalAuthorityFor(ctx, s.store, s.iam, agent, int32(currentUserID(ctx)), user)
}

func qualityAgentActionApprovalAuthorityFor(ctx context.Context, stores *store.Store, iam PermissionChecker, agent *store.QualityAgentMessage, principalID int32, user *store.UserMessage) (bool, bool, error) {
	if agent == nil || principalID <= 0 {
		return false, false, nil
	}
	ownerActive := false
	if agent.OwnerPrincipalID != nil {
		owner, err := stores.GetUserByID(ctx, int(*agent.OwnerPrincipalID))
		if err != nil {
			return false, false, errors.Wrap(err, "failed to read the quality agent owner")
		}
		ownerActive = owner != nil && !owner.MemberDeleted && owner.Type == storepb.PrincipalType_END_USER
	}
	isOwner := ownerActive && agent.OwnerPrincipalID != nil && *agent.OwnerPrincipalID == principalID
	admin := iam == nil
	if iam != nil {
		if user == nil {
			admin = false
		} else {
			granted, err := iam.CheckPermission(ctx, permission.DataQualityAgentsManage, user)
			if err != nil {
				return false, false, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to check the caller permission"))
			}
			admin = granted
		}
	}
	ownerlessAdmin := admin && !ownerActive
	return isOwner || ownerlessAdmin, ownerlessAdmin, nil
}

func (s *QualityAgentImService) actionApprovalToV1(ctx context.Context, workspaceID string, agent *store.QualityAgentMessage, approval *store.QualityAgentActionApprovalMessage, canDecide bool) (*v1pb.QualityAgentActionApproval, error) {
	if approval == nil || agent == nil {
		return nil, nil
	}
	conversationName := ""
	conversationTitle := ""
	conversationResourceID := ""
	if conversation, err := s.store.GetQualityAgentConversationByID(ctx, approval.ConversationID); err != nil {
		return nil, errors.Wrap(err, "failed to read the action approval conversation")
	} else if conversation != nil {
		conversationTitle = conversation.Title
		if conversation.AgentID == agent.ID {
			conversationResourceID = conversation.ResourceID
			conversationName = qualityAgentImConversationName(workspaceID, agent.ResourceID, conversation.ResourceID)
		}
	}
	requestMessage := ""
	if approval.RequestRoomMessageID != nil && conversationResourceID != "" {
		if message, err := s.store.GetQualityAgentRoomMessageByID(ctx, *approval.RequestRoomMessageID); err != nil {
			return nil, errors.Wrap(err, "failed to read the action approval request message")
		} else if message != nil {
			requestMessage = qualityAgentRoomMessageName(workspaceID, agent.ResourceID, conversationResourceID, message.ResourceID)
		}
	}
	decidedByName := ""
	if approval.DecidedBy != nil {
		if user, err := s.store.GetUserByID(ctx, int(*approval.DecidedBy)); err == nil && user != nil {
			decidedByName = user.Name
		}
	}
	requester := ""
	if approval.RequesterPrincipalID != nil && *approval.RequesterPrincipalID > 0 {
		requester = common.FormatUserUID(int(*approval.RequesterPrincipalID))
	}
	decidedBy := ""
	if approval.DecidedBy != nil && *approval.DecidedBy > 0 {
		decidedBy = common.FormatUserUID(int(*approval.DecidedBy))
	}
	view := &v1pb.QualityAgentActionApproval{
		Name:              qualityAgentActionApprovalName(workspaceID, agent.ResourceID, approval.ResourceID),
		Agent:             qualityAgentResourceName(workspaceID, agent.ResourceID),
		Conversation:      conversationName,
		ConversationTitle: conversationTitle,
		RequestMessage:    requestMessage,
		Requester:         requester,
		RequesterName:     approval.RequesterName,
		Action:            v1pb.QualityAgentActionKind(approval.Action),
		Plan:              convertQualityAgentActionPlanToV1(approval.Plan),
		Summary:           approval.Summary,
		Risk:              approval.Risk,
		Status:            v1pb.QualityAgentActionApprovalStatus(approval.Status),
		DecidedBy:         decidedBy,
		DecidedByName:     decidedByName,
		ExecutionResult:   convertQualityAgentActionExecutionResultToV1(approval.ExecutionResult),
		Error:             approval.Error,
		StatusReason:      approval.StatusReason,
		Revision:          approval.Revision,
		PlanHash:          approval.PlanHash,
		CanDecide:         canDecide,
		CreateTime:        timestamppb.New(approval.CreatedAt),
		UpdateTime:        timestamppb.New(approval.UpdatedAt),
		ExpiresAt:         timestamppb.New(approval.ExpiresAt),
	}
	if approval.DecidedAt != nil {
		view.DecidedAt = timestamppb.New(*approval.DecidedAt)
	}
	if approval.ExecutionStartedAt != nil {
		view.ExecutionStartedAt = timestamppb.New(*approval.ExecutionStartedAt)
	}
	if approval.ExecutedAt != nil {
		view.ExecutedAt = timestamppb.New(*approval.ExecutedAt)
	}
	return view, nil
}

func convertQualityAgentActionPlanToV1(plan *storepb.QualityAgentActionPlan) *v1pb.QualityAgentActionPlan {
	if plan == nil {
		return nil
	}
	converted := &v1pb.QualityAgentActionPlan{
		Target:                 plan.GetTarget(),
		TargetType:             v1pb.MetaType(plan.GetTargetType()),
		TargetDisplay:          plan.GetTargetDisplay(),
		Case:                   plan.GetCase(),
		CaseDisplay:            plan.GetCaseDisplay(),
		Check:                  plan.GetCheck(),
		CheckNumber:            plan.GetCheckNumber(),
		CheckTitle:             plan.GetCheckTitle(),
		Field:                  plan.GetField(),
		CurrentValue:           plan.GetCurrentValue(),
		ProposedValue:          plan.GetProposedValue(),
		DraftIds:               append([]string(nil), plan.GetDraftIds()...),
		ExpectedRuleRevision:   plan.GetExpectedRuleRevision(),
		ExpectedTargetMetaHash: plan.GetExpectedTargetMetaHash(),
		ExpectedCaseState:      v1pb.QualityAgentCaseState(plan.GetExpectedCaseState()),
		ExpectedCaseAttempts:   plan.GetExpectedCaseAttempts(),
		ExpectedRuleState:      v1pb.QualityRuleState(plan.GetExpectedRuleState()),
		ExpectedManualLock:     plan.GetExpectedManualLock(),
		ExpectedPinnedFields:   append([]string(nil), plan.GetExpectedPinnedFields()...),
		ExpectedParticipation:  plan.GetExpectedParticipation(),
		ControlAction:          plan.GetControlAction(),
		Summary:                plan.GetSummary(),
		Impact:                 plan.GetImpact(),
		Risk:                   plan.GetRisk(),
	}
	for _, draft := range plan.GetDrafts() {
		if draft == nil {
			continue
		}
		converted.Drafts = append(converted.Drafts, &v1pb.QualityAgentPlannedDraft{
			Id:         draft.GetId(),
			Title:      draft.GetTitle(),
			Number:     draft.GetNumber(),
			Target:     draft.GetTarget(),
			TargetType: v1pb.MetaType(draft.GetTargetType()),
			Summary:    draft.GetSummary(),
		})
	}
	return converted
}

func convertQualityAgentActionExecutionResultToV1(result *storepb.QualityAgentActionExecutionResult) *v1pb.QualityAgentActionExecutionResult {
	if result == nil {
		return nil
	}
	return &v1pb.QualityAgentActionExecutionResult{
		Summary:         result.GetSummary(),
		Check:           result.GetCheck(),
		CheckNumber:     result.GetCheckNumber(),
		ExecutionNumber: result.GetExecutionNumber(),
		Revision:        result.GetRevision(),
		State:           result.GetState(),
		Field:           result.GetField(),
		From:            result.GetFrom(),
		To:              result.GetTo(),
		DraftIds:        append([]string(nil), result.GetDraftIds()...),
		AdoptedDrafts:   append([]string(nil), result.GetAdoptedDrafts()...),
		SkippedDrafts:   append([]string(nil), result.GetSkippedDrafts()...),
		FailedDrafts:    append([]string(nil), result.GetFailedDrafts()...),
		RoomMessageId:   result.GetRoomMessageId(),
	}
}

func parseQualityAgentActionApprovalName(name string) (string, string, string, error) {
	tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, qualityAgentPrefix, qualityAgentActionApprovalPrefix)
	if err != nil {
		return "", "", "", errors.Wrap(err, "invalid action approval name")
	}
	return tokens[0], tokens[1], tokens[2], nil
}

func parseQualityAgentReportName(name string) (string, string, error) {
	tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, qualityReportResourcePrefix)
	if err != nil {
		return "", "", errors.Wrap(err, "invalid report name")
	}
	return tokens[0], tokens[1], nil
}

func qualityAgentReportName(workspaceID, reportResourceID string) string {
	return common.FormatWorkspace(workspaceID) + "/" + qualityReportResourcePrefix + reportResourceID
}

func knownQualityAgentActionKind(action storepb.QualityAgentActionKind) bool {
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

func knownQualityAgentActionApprovalStatus(status storepb.QualityAgentActionApprovalStatus) bool {
	switch status {
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING,
		storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_APPROVED,
		storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTING,
		storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED,
		storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED,
		storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE,
		storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_DENIED,
		storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXPIRED,
		storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED:
		return true
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_UNSPECIFIED:
		return false
	default:
		return false
	}
}

func connectErrorStore(err error, message string) error {
	if err == nil {
		return nil
	}
	return connect.NewError(connect.CodeInternal, errors.Wrap(err, message))
}
