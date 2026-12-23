package agentrunner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentcapability"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// collabPublishArguments is the union of the COLLABORATE group-lane request
// tools. Every tool requires room and request_message_id so the server can
// resolve the room's policy and the requester from the request message.
type collabPublishArguments struct {
	Room             string   `json:"room"`
	RequestMessageID string   `json:"request_message_id"`
	Case             string   `json:"case"`
	Field            string   `json:"field"`
	Value            string   `json:"value"`
	Action           string   `json:"action"`
	Target           string   `json:"target"`
	DraftIDs         []string `json:"draft_ids"`
}

// collabActionContext is the requester context of one group-lane action. The
// message named by request_message_id is the authority for who asked; the room
// binding is the authority for whether the room may collaborate.
type collabActionContext struct {
	Room           *store.QualityAgentConversationMessage
	Binding        *store.QualityAgentGroupBindingMessage
	RequestMessage *store.QualityAgentRoomMessage
	RequesterID    int32
	RequesterName  string
}

// resolveCollabAction proves that the room is COLLABORATE and that the request
// message was written by an active linked workspace member. Guests, external
// senders, agent/system rows and unlinked senders can never originate a write
// request.
func (e *Engine) resolveCollabAction(ctx context.Context, session *store.QualityAgentSessionMessage, _ *store.QualityAgentMessage, roomRef, requestRef string) (*collabActionContext, error) {
	room, binding, err := e.collabRoom(ctx, session, roomRef)
	if err != nil {
		return nil, err
	}
	if binding.Policy != storepb.QualityAgentConversationBindingPolicy_QUALITY_AGENT_CONVERSATION_BINDING_POLICY_COLLABORATE {
		return nil, common.Errorf(common.Invalid,
			"room %q is read-only; only a COLLABORATE room accepts proposals and action requests", room.Title)
	}
	return e.resolveCollabMemberRequest(ctx, room, binding, requestRef)
}

// resolveCollabMemberRequest proves that requestRef names a message from an
// active linked workspace member. It does not check the room policy: a file reply
// is a read-only answer allowed in either policy, while an action request adds
// the COLLABORATE check in resolveCollabAction before calling this.
func (e *Engine) resolveCollabMemberRequest(ctx context.Context, room *store.QualityAgentConversationMessage, binding *store.QualityAgentGroupBindingMessage, requestRef string) (*collabActionContext, error) {
	if strings.TrimSpace(requestRef) == "" {
		return nil, errors.New("request_message_id is required: pass the roomMessage that asked for this action")
	}
	requestMessage, err := e.collabMessage(ctx, room, requestRef)
	if err != nil {
		return nil, err
	}
	if requestMessage.SenderKind != storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER ||
		requestMessage.SenderPrincipalID == nil || *requestMessage.SenderPrincipalID <= 0 {
		return nil, common.Errorf(common.Invalid,
			"the request message must be from a linked workspace member, not the agent, a system note, a guest or an external sender")
	}
	requester, err := e.store.GetUserByID(ctx, int(*requestMessage.SenderPrincipalID))
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the action requester")
	}
	if requester == nil || requester.MemberDeleted || requester.Type != storepb.PrincipalType_END_USER {
		return nil, common.Errorf(common.Invalid, "the action requester is no longer an active workspace member")
	}
	name := strings.TrimSpace(requester.Name)
	if name == "" {
		name = strings.TrimSpace(requestMessage.SenderName)
	}
	return &collabActionContext{
		Room:           room,
		Binding:        binding,
		RequestMessage: requestMessage,
		RequesterID:    int32(requester.ID),
		RequesterName:  name,
	}, nil
}

// requestCollabAction routes run_check, repair_check, control_check and
// adopt_pending_drafts to the frozen-plan approval path. None of them executes
// the action: the owner approves the materialized plan first.
func (e *Engine) requestCollabAction(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, action storepb.QualityAgentActionKind, arguments string) (string, error) {
	var input collabPublishArguments
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid "+collabActionName(action)+" arguments")
	}
	actionContext, err := e.resolveCollabAction(ctx, session, agent, input.Room, input.RequestMessageID)
	if err != nil {
		return "", err
	}
	if e.actionApproval == nil {
		return "", errors.New("action approvals are not configured in this process")
	}
	result, err := e.actionApproval(ctx, dataquality.AgentActionApprovalRequest{
		AgentID:              session.AgentID,
		ConversationID:       actionContext.Room.ID,
		RequestRoomMessageID: actionContext.RequestMessage.ID,
		Action:               action,
		Case:                 input.Case,
		Field:                input.Field,
		Value:                input.Value,
		ControlAction:        input.Action,
		Target:               input.Target,
		DraftIDs:             input.DraftIDs,
	})
	if err != nil {
		return "", err
	}
	message := "The request was written as a frozen plan and sent to the agent owner for approval. The group has been notified; do not claim the action was executed."
	if !result.Created {
		message = "An approval for this frozen plan is already pending with the agent owner. The group has been notified; do not claim the action was executed."
	}
	return marshalJSON(map[string]any{
		"status":          "action_approval_requested",
		"approval":        result.ApprovalName,
		"approval_status": result.Status,
		"created":         result.Created,
		"summary":         result.Summary,
		"message":         message,
	})
}

// collabDraftChecks is the COLLABORATE draft_checks tool: it drafts checks for
// an explicit target after proving the room, requester and agent capability.
func (e *Engine) collabDraftChecks(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, arguments string, control *wakeControl, callID string) (string, error) {
	var input struct {
		Room             string   `json:"room"`
		RequestMessageID string   `json:"request_message_id"`
		Target           string   `json:"target"`
		Intent           string   `json:"intent"`
		Columns          []string `json:"columns"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid draft_checks arguments")
	}
	if _, err := e.resolveCollabAction(ctx, session, agent, input.Room, input.RequestMessageID); err != nil {
		return "", err
	}
	if agent == nil || !slices.Contains(agent.Capabilities, agentcapability.Suggest) {
		return "", errors.New("drafting is not enabled for this agent: it needs the suggest capability")
	}
	if strings.TrimSpace(input.Target) == "" {
		return "", errors.New("draft_checks needs a target in the group lane")
	}
	targetArguments, err := marshalJSON(map[string]any{"target": input.Target})
	if err != nil {
		return "", err
	}
	targetSession, err := e.leadTargetSession(ctx, session, targetArguments)
	if err != nil {
		return "", err
	}
	if err := e.requireLeadTarget(ctx, session, targetSession.TargetGUID); err != nil {
		return "", err
	}
	cleaned, err := marshalJSON(map[string]any{"intent": input.Intent, "columns": input.Columns})
	if err != nil {
		return "", err
	}
	if err := control.checkModelCall(ctx); err != nil {
		return "", err
	}
	content, usage, draftErr := e.agentTools().DraftChecks(ctx, targetSession, cleaned)
	if control != nil {
		control.recordToolUsage(callID, usage)
	}
	if draftErr != nil {
		return "", draftErr
	}
	return content, nil
}

// collabProposeRevision is the COLLABORATE propose_revision tool: the proposal
// is recorded and escalated to the lead so the owner sees it, while the room's
// requester stays the actor in the audit context.
func (e *Engine) collabProposeRevision(ctx context.Context, session *store.QualityAgentSessionMessage, agent *store.QualityAgentMessage, arguments string) (string, error) {
	var input struct {
		Room             string `json:"room"`
		RequestMessageID string `json:"request_message_id"`
		Case             string `json:"case"`
		Field            string `json:"field"`
		Value            string `json:"value"`
		Rationale        string `json:"rationale"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid propose_revision arguments")
	}
	actionContext, err := e.resolveCollabAction(ctx, session, agent, input.Room, input.RequestMessageID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(input.Case) == "" || strings.TrimSpace(input.Field) == "" || input.Value == "" {
		return "", errors.New("propose_revision needs a case, a field and a value")
	}
	if err := caseReferenceProblem(input.Case); err != nil {
		return "", err
	}
	cleaned, err := marshalJSON(map[string]any{
		"case":      input.Case,
		"field":     input.Field,
		"value":     input.Value,
		"rationale": input.Rationale,
	})
	if err != nil {
		return "", err
	}
	content, proposeErr := e.agentTools().ProposeRevision(ctx, agentSessionOf(session), cleaned)
	if proposeErr != nil {
		return "", proposeErr
	}
	// A group proposal still has to reach the owner. It becomes a request on the
	// lead, the same way a target's propose_revision does; the group lane cannot
	// answer it or read the owner's conversation.
	if openCase, caseErr := e.store.GetQualityAgentCaseByResourceID(ctx, normalizeCaseResourceID(input.Case)); caseErr == nil && openCase != nil && openCase.AgentID == session.AgentID {
		proposalSession := *session
		proposalSession.TargetGUID = openCase.TargetGUID
		proposalSession.TargetType = openCase.TargetType
		proposalSession.SubagentName = "group chat"
		question := fmt.Sprintf("%s proposed %s = %s on check %s: %s (group %q, requested by %s)",
			agent.DisplayName, input.Field, input.Value, input.Case, strings.TrimSpace(input.Rationale), actionContext.Room.Title, actionContext.RequesterName)
		proposalDigest := sha256.Sum256([]byte(input.Field + "\x00" + input.Value + "\x00" + input.Rationale))
		if _, _, requestErr := e.raiseRequest(ctx, &proposalSession, store.QualityAgentRequestMessage{
			Kind:           store.QualityAgentRequestKindProposal,
			CaseResourceID: openCase.ResourceID,
			Title:          "A group member proposed a check change",
			Question:       question,
			DedupeKey:      fmt.Sprintf("collab:%d:case:%s:proposal:%s", actionContext.Room.ID, openCase.ResourceID, hex.EncodeToString(proposalDigest[:8])),
		}); requestErr != nil {
			return "", errors.Wrap(requestErr, "the proposal was recorded, but notifying the owner failed")
		}
	}
	return content, nil
}

func collabActionName(action storepb.QualityAgentActionKind) string {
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
		return "action"
	default:
		return "action"
	}
}
