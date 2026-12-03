package agentrunner

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/agent/tool"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// maxAgentMessageBytes bounds one agent-to-agent message. The lead does not see
	// the subagent transcript, so a report must fit in one bounded message.
	maxAgentMessageBytes = 8 << 10
	// maxListedSubagents bounds one list_subagents page.
	maxListedSubagents = 50
	// maxCancelAskMessageBytes bounds the owner-facing notice on a withdrawn ask.
	maxCancelAskMessageBytes = 2 << 10
	// ownerUpdateQuietWindow is the minimum gap between two owner-visible chat
	// messages on wakes the owner did not ask for. A settled update is worth reading;
	// a second conclusion minutes later is the correction stream the quiet window
	// exists to stop. An answer to the owner and an ask are exempt: the owner is
	// already waiting on those.
	ownerUpdateQuietWindow = 10 * time.Minute
)

// resolveSubagent resolves a model-facing address to one live subagent of the
// caller's agent. Resolution grants no authority; the caller is already the lead.
func (e *Engine) resolveSubagent(ctx context.Context, session *store.QualityAgentSessionMessage, address string) (*store.QualityAgentSessionMessage, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return nil, errors.New("a subagent name or target id is required")
	}
	subagent, err := e.store.GetQualityAgentSubagentByAddress(ctx, session.AgentID, address)
	if err != nil {
		return nil, err
	}
	if subagent == nil {
		return nil, common.Errorf(common.NotFound, "no live subagent matches %q", address)
	}
	if subagent.ParentSessionID == nil || *subagent.ParentSessionID != session.ID {
		return nil, common.Errorf(common.NotAuthorized, "subagent %q is not a child of this lead", address)
	}
	return subagent, nil
}

// deliverAgentMessage appends one relay message to the recipient and wakes it.
func (e *Engine) deliverAgentMessage(ctx context.Context, sender *store.QualityAgentSessionMessage, senderName string, recipient *store.QualityAgentSessionMessage, body string, intent storepb.QualityAgentMessageIntent, replyTo string) (*store.QualityAgentTranscriptMessage, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return nil, errors.New("a message body is required")
	}
	if len(body) > maxAgentMessageBytes {
		return nil, errors.Errorf("the message is too long (max %d bytes)", maxAgentMessageBytes)
	}
	content := fmt.Sprintf("Agent %s sent a message:\n%s", senderName, body)
	input := &store.QualityAgentTranscriptMessage{
		SessionID:       recipient.ID,
		WorkspaceID:     recipient.WorkspaceID,
		Wake:            recipient.WakeCount + 1,
		Role:            storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:          storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
		Content:         content,
		SenderSessionID: &sender.ID,
		SenderName:      senderName,
		Intent:          intent,
		Audience:        storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
		ReplyTo:         replyTo,
		IdempotencyKey:  fmt.Sprintf("agentmsg:%d:%d:%x", sender.ID, recipient.ID, contentHash(content)),
	}
	return e.store.DeliverQualityAgentMessage(ctx, recipient, input)
}

// sendSubagentMessage is the lead's model tool.
func (e *Engine) sendSubagentMessage(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	if !isLeadSession(session) {
		return "", errors.New("only the lead can message a subagent")
	}
	var input struct {
		Agent   string `json:"agent"`
		Message string `json:"message"`
		Intent  string `json:"intent"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid send_subagent_message arguments")
	}
	subagent, err := e.resolveSubagent(ctx, session, input.Agent)
	if err != nil {
		return "", err
	}
	intent := parseMessageIntent(input.Intent)
	message, err := e.deliverAgentMessage(ctx, session, "lead", subagent, input.Message, intent, "")
	if err != nil {
		return "", err
	}
	// Queued is still delivered: the message waits in the transcript. Wakeable says
	// whether the recipient can consume it now, so the lead knows to involve the owner
	// instead of expecting a report.
	wakeable := subagent.State != storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED ||
		store.QualityAgentSessionBlockedCodeRetryable(subagent.BlockedCode)
	return marshalJSON(map[string]any{
		"delivered":  true,
		"wakeable":   wakeable,
		"message_id": message.ID,
		"agent":      subagent.SubagentName,
		"state":      subagent.State.String(),
		"blocked":    subagent.BlockedCode,
	})
}

// sendLeadMessage is the subagent's model tool.
func (e *Engine) sendLeadMessage(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	if !isSubagentSession(session) {
		return "", errors.New("only a subagent can message its lead")
	}
	var input struct {
		Message     string           `json:"message"`
		Intent      string           `json:"intent"`
		Case        string           `json:"case"`
		QuestionKey string           `json:"question_key"`
		Options     []askOptionInput `json:"options"`
		MultiSelect bool             `json:"multi_select"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid send_lead_message arguments")
	}
	intent := parseMessageIntent(input.Intent)
	if strings.TrimSpace(input.Intent) == "" {
		intent = storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT
	}
	if intent == storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_QUESTION {
		if strings.TrimSpace(input.Message) == "" {
			return "", errors.New("a QUESTION needs a message")
		}
		if err := caseReferenceProblem(input.Case); err != nil {
			return "", err
		}
		caseID := normalizeCaseResourceID(input.Case)
		questionKey := strings.TrimSpace(input.QuestionKey)
		if questionKey != "" && !questionKeyPattern.MatchString(questionKey) {
			return "", errors.New("question_key must be a short lowercase slug such as timeout or pause-check: 2-41 characters, starting with a letter, then letters, digits and hyphens")
		}
		dedupe := questionDedupeKey(session.TargetGUID, caseID, questionKey, input.Message)
		options := make([]*storepb.QualityAgentAskQuestionOption, 0, len(input.Options))
		for _, option := range input.Options {
			options = append(options, &storepb.QualityAgentAskQuestionOption{
				Label:       option.Label,
				Description: option.Description,
			})
		}
		if err := dataquality.ValidateAskQuestions([]*storepb.QualityAgentAskQuestion{{
			Id:          "q1",
			Question:    input.Message,
			Options:     options,
			MultiSelect: input.MultiSelect,
		}}); err != nil {
			return "", err
		}
		request, created, err := e.raiseRequest(ctx, session, store.QualityAgentRequestMessage{
			Kind:                        store.QualityAgentRequestKindQuestion,
			CaseResourceID:              input.Case,
			Title:                       "Subagent question",
			Question:                    input.Message,
			Options:                     options,
			MultiSelect:                 input.MultiSelect,
			DedupeKey:                   dedupe,
			QuestionKey:                 questionKey,
			ConflictOnDifferentQuestion: true,
		})
		if err != nil {
			return "", err
		}
		return marshalJSON(map[string]any{
			"delivered":    true,
			"to":           "lead",
			"request":      requestName(request.ResourceID),
			"duplicate":    !created,
			"question_key": request.QuestionKey,
		})
	}
	lead, err := e.leadFor(ctx, session)
	if err != nil {
		return "", err
	}
	message, err := e.deliverAgentMessage(ctx, session, session.SubagentName, lead, input.Message, intent, "")
	if err != nil {
		return "", err
	}
	return marshalJSON(map[string]any{"delivered": true, "message_id": message.ID, "to": "lead"})
}

func (e *Engine) leadFor(ctx context.Context, session *store.QualityAgentSessionMessage) (*store.QualityAgentSessionMessage, error) {
	if session.ParentSessionID != nil {
		lead, err := e.store.GetQualityAgentSessionByID(ctx, *session.ParentSessionID)
		if err != nil {
			return nil, err
		}
		if lead != nil {
			if lead.AgentID != session.AgentID || lead.ArchivedAt != nil {
				return nil, common.Errorf(common.NotAuthorized, "the subagent's lead is not available")
			}
			return lead, nil
		}
	}
	lead, err := e.store.GetQualityAgentConversation(ctx, session.AgentID)
	if err != nil {
		return nil, err
	}
	if lead == nil || lead.AgentID != session.AgentID || lead.ArchivedAt != nil {
		return nil, errors.New("the subagent has no lead conversation")
	}
	return lead, nil
}

// raiseRequest records one subagent request and tells the lead once. A retried
// request returns the existing active row and does not append a second message. The
// second result reports whether this call created the row, which lets a caller that
// raised it before a write undo its own request when that write is refused.
func (e *Engine) raiseRequest(ctx context.Context, session *store.QualityAgentSessionMessage, message store.QualityAgentRequestMessage) (*store.QualityAgentRequestMessage, bool, error) {
	message.WorkspaceID = session.WorkspaceID
	message.AgentID = session.AgentID
	message.OriginSessionID = &session.ID
	message.TargetGUID = session.TargetGUID
	message.CaseResourceID = normalizeCaseResourceID(message.CaseResourceID)
	if message.CaseResourceID != "" {
		// A case id is a namespace, not a free-form suffix: a colon would let "c1:timeout"
		// collide with case c1 plus key timeout. The row must also belong to this target, so
		// a subagent cannot address another target's case.
		if strings.Contains(message.CaseResourceID, ":") {
			return nil, false, common.Errorf(common.Invalid, "case %q is not a valid case id", message.CaseResourceID)
		}
		openCase, err := e.store.GetQualityAgentCaseByResourceID(ctx, message.CaseResourceID)
		if err != nil {
			return nil, false, err
		}
		if openCase == nil {
			return nil, false, common.Errorf(common.NotFound,
				"case %q not found: these verbs act on a work item (qualityAgentCases/<id>), not a check or an execution; a check that produced a FAIL is tracked by the issue ledger, so read list_issues and report that issue id", message.CaseResourceID)
		}
		if openCase.AgentID != session.AgentID || openCase.TargetGUID != session.TargetGUID {
			return nil, false, common.Errorf(common.Invalid, "case %q does not belong to this target", message.CaseResourceID)
		}
	}
	message.TargetType = storepb.MetaType(session.TargetType)
	if message.DedupeKey == "" {
		message.DedupeKey = fmt.Sprintf("target:%s:kind:%d", session.TargetGUID, message.Kind)
	}
	lead, err := e.leadFor(ctx, session)
	if err != nil {
		return nil, false, err
	}
	content := fmt.Sprintf("Agent %s sent a message:\n[question] %s", session.SubagentName, message.Question)
	notice := &store.QualityAgentTranscriptMessage{
		Wake:            lead.WakeCount + 1,
		Role:            storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:          storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
		Content:         content,
		SenderSessionID: &session.ID,
		SenderName:      session.SubagentName,
		Intent:          storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_QUESTION,
		Audience:        storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
		IdempotencyKey:  fmt.Sprintf("request-notice:%s:%d", message.DedupeKey, session.ID),
	}
	created, isNew, err := e.store.RaiseQualityAgentRequest(ctx, &message, lead, notice)
	if err != nil {
		return nil, false, err
	}
	return created, isNew, nil
}

// dismissRaisedRequest throws away a request this wake raised before the write it
// describes was refused. A request that already existed is left alone: it reports a
// real earlier escalation, not this attempt.
func (e *Engine) dismissRaisedRequest(ctx context.Context, request *store.QualityAgentRequestMessage, created bool, reason string) {
	if !created || request == nil || request.ResourceID == "" {
		return
	}
	if _, _, err := e.store.UpdateQualityAgentRequestStatus(ctx, request.ResourceID,
		store.QualityAgentRequestStatusOpen, store.QualityAgentRequestStatusDismissed,
		nil, reason, nil, e.now()); err != nil {
		slog.Warn("failed to dismiss a request whose write was refused",
			slog.String("request", request.ResourceID), log.WithError(err))
	}
}

// listSubagents returns a bounded page of the lead's roster. Filtering and paging are
// SQL predicates: a ten-thousand-target agent cannot be filtered in Go after a LIMIT,
// because the page would miss most matches.
func (e *Engine) listSubagents(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	if !isLeadSession(session) {
		return "", errors.New("only the lead has a subagent roster")
	}
	var input struct {
		Query  string `json:"query"`
		State  string `json:"state"`
		Mode   string `json:"mode"`
		Limit  int    `json:"limit"`
		Offset int    `json:"offset"`
	}
	if strings.TrimSpace(arguments) != "" {
		if err := json.Unmarshal([]byte(arguments), &input); err != nil {
			return "", errors.Wrap(err, "invalid list_subagents arguments")
		}
	}
	limit := input.Limit
	if limit <= 0 || limit > maxListedSubagents {
		limit = maxListedSubagents
	}
	offset := input.Offset
	if offset < 0 {
		offset = 0
	}
	find := &store.FindQualityAgentSessionMessage{
		AgentID: &session.AgentID,
		Role:    storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_SUBAGENT,
		Search:  strings.TrimSpace(input.Query),
		Limit:   &limit,
		Offset:  &offset,
	}
	if state := strings.TrimSpace(input.State); state != "" {
		key := strings.ToUpper(state)
		if !strings.HasPrefix(key, "QUALITY_AGENT_SESSION_STATE_") {
			key = "QUALITY_AGENT_SESSION_STATE_" + key
		}
		value, ok := storepb.QualityAgentSessionState_value[key]
		if !ok {
			return "", errors.Errorf("unknown subagent state %q", input.State)
		}
		find.States = []storepb.QualityAgentSessionState{storepb.QualityAgentSessionState(value)}
	}
	if mode := strings.TrimSpace(input.Mode); mode != "" {
		key := strings.ToUpper(mode)
		if !strings.HasPrefix(key, "QUALITY_AGENT_SESSION_MODE_") {
			key = "QUALITY_AGENT_SESSION_MODE_" + key
		}
		value, ok := storepb.QualityAgentSessionMode_value[key]
		if !ok {
			return "", errors.Errorf("unknown subagent mode %q", input.Mode)
		}
		find.Mode = storepb.QualityAgentSessionMode(value)
	}
	sessions, err := e.store.ListQualityAgentSessions(ctx, find)
	if err != nil {
		return "", err
	}
	rows := make([]map[string]any, 0, len(sessions))
	for _, subagent := range sessions {
		rows = append(rows, map[string]any{
			"name":          subagent.SubagentName,
			"target":        subagent.TargetGUID,
			"resource":      common.FormatWorkspace(subagent.WorkspaceID) + "/qualityAgentSessions/" + subagent.ResourceID,
			"state":         subagent.State.String(),
			"mode":          subagent.Mode.String(),
			"blocked":       subagent.BlockedCode,
			"next_wake":     subagent.NextWakeAt,
			"last_reviewed": subagent.LastReviewedAt,
		})
	}
	return marshalJSON(map[string]any{
		"subagents":   rows,
		"count":       len(rows),
		"next_offset": offset + len(rows),
		"has_more":    len(rows) == limit,
	})
}

// getSubagent returns one subagent's status and open work items.
func (e *Engine) getSubagent(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	var input struct {
		Agent string `json:"agent"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid get_subagent arguments")
	}
	subagent, err := e.resolveSubagent(ctx, session, input.Agent)
	if err != nil {
		return "", err
	}
	cases, _ := e.store.ListOpenQualityAgentCasesByTarget(ctx, session.AgentID, subagent.TargetGUID, 5)
	caseRows := openCaseRows(cases)
	return marshalJSON(map[string]any{
		"name":          subagent.SubagentName,
		"target":        subagent.TargetGUID,
		"state":         subagent.State.String(),
		"mode":          subagent.Mode.String(),
		"next_wake":     subagent.NextWakeAt,
		"last_reviewed": subagent.LastReviewedAt,
		"open_cases":    caseRows,
	})
}

func (e *Engine) listRequests(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	var input struct {
		Status string `json:"status"`
		Target string `json:"target"`
		Limit  int    `json:"limit"`
	}
	if strings.TrimSpace(arguments) != "" {
		if err := json.Unmarshal([]byte(arguments), &input); err != nil {
			return "", errors.Wrap(err, "invalid list_requests arguments")
		}
	}
	statuses := []store.QualityAgentRequestStatus{
		store.QualityAgentRequestStatusOpen,
		store.QualityAgentRequestStatusForwarded,
	}
	switch strings.ToUpper(input.Status) {
	case "OPEN":
		statuses = []store.QualityAgentRequestStatus{store.QualityAgentRequestStatusOpen}
	case "FORWARDED":
		statuses = []store.QualityAgentRequestStatus{store.QualityAgentRequestStatusForwarded}
	case "CLOSED":
		statuses = []store.QualityAgentRequestStatus{
			store.QualityAgentRequestStatusAnswered,
			store.QualityAgentRequestStatusResolved,
			store.QualityAgentRequestStatusDismissed,
		}
	case "":
	default:
		return "", errors.Errorf("unknown request status %q", input.Status)
	}
	requests, err := e.store.ListQualityAgentRequests(ctx, session.AgentID, statuses, input.Target, input.Limit)
	if err != nil {
		return "", err
	}
	askIDs := make([]int64, 0, len(requests))
	for _, request := range requests {
		if request.AskID != nil {
			askIDs = append(askIDs, *request.AskID)
		}
	}
	asksByID, err := e.store.ListQualityAgentAsksByIDs(ctx, askIDs)
	if err != nil {
		return "", err
	}
	rows := make([]map[string]any, 0, len(requests))
	for _, request := range requests {
		row := map[string]any{
			"request":      requestName(request.ResourceID),
			"target":       request.TargetGUID,
			"kind":         int(request.Kind),
			"status":       int(request.Status),
			"title":        request.Title,
			"question":     request.Question,
			"case":         request.CaseResourceID,
			"options":      requestOptionsView(request.Options),
			"multi_select": request.MultiSelect,
		}
		if request.AskID != nil {
			if ask := askResourceName(asksByID[*request.AskID]); ask != "" {
				row["ask"] = ask
			}
		}
		rows = append(rows, row)
	}
	return marshalJSON(map[string]any{"requests": rows, "count": len(rows)})
}

// askResourceName renders the ask a forwarded request belongs to. An empty string
// means the request has not been forwarded yet.
func askResourceName(ask *store.QualityAgentAskMessage) string {
	if ask == nil {
		return ""
	}
	return common.FormatWorkspace(ask.WorkspaceID) + "/" + askName(ask.ResourceID)
}

// listAsks shows the lead the questions it has already put to the owner. It is how
// a later wake finds a stale question to withdraw after compaction, when the earlier
// ask result is no longer in context.
func (e *Engine) listAsks(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	var input struct {
		Status string `json:"status"`
		Limit  int    `json:"limit"`
	}
	if strings.TrimSpace(arguments) != "" {
		if err := json.Unmarshal([]byte(arguments), &input); err != nil {
			return "", errors.Wrap(err, "invalid list_asks arguments")
		}
	}
	statuses, err := listedAskStatuses(input.Status)
	if err != nil {
		return "", err
	}
	asks, err := e.store.ListQualityAgentAsks(ctx, session.AgentID, statuses, input.Limit)
	if err != nil {
		return "", err
	}
	rows := make([]map[string]any, 0, len(asks))
	for _, ask := range asks {
		rows = append(rows, map[string]any{
			"ask":         askResourceName(ask),
			"kind":        askKindName(ask.Kind),
			"status":      askStatusName(ask.Status),
			"title":       truncateRunes(ask.Title, 200),
			"question":    truncateRunes(ask.Question, 300),
			"message_seq": ask.MessageSeq,
			"questions":   askQuestionsView(ask),
		})
	}
	return marshalJSON(map[string]any{"asks": rows, "count": len(rows)})
}

// listedAskStatuses maps the model-facing status filter to store statuses. CLOSED
// means every terminal state; ALL includes the live ones.
func listedAskStatuses(value string) ([]store.QualityAgentAskStatus, error) {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "", "OPEN":
		return []store.QualityAgentAskStatus{store.QualityAgentAskStatusOpen}, nil
	case "ANSWERED":
		return []store.QualityAgentAskStatus{store.QualityAgentAskStatusAnswered}, nil
	case "CANCELLED":
		return []store.QualityAgentAskStatus{store.QualityAgentAskStatusCancelled}, nil
	case "CLOSED":
		return []store.QualityAgentAskStatus{
			store.QualityAgentAskStatusResolved,
			store.QualityAgentAskStatusDismissed,
			store.QualityAgentAskStatusCancelled,
		}, nil
	case "ALL":
		return nil, nil
	default:
		return nil, common.Errorf(common.Invalid, "unknown ask status %q", value)
	}
}

func askKindName(kind store.QualityAgentAskKind) string {
	switch kind {
	case store.QualityAgentAskKindQuestion:
		return "QUESTION"
	case store.QualityAgentAskKindAnomaly:
		return "ANOMALY"
	case store.QualityAgentAskKindApproval:
		return "APPROVAL"
	default:
		return "UNSPECIFIED"
	}
}

func askStatusName(status store.QualityAgentAskStatus) string {
	switch status {
	case store.QualityAgentAskStatusOpen:
		return "OPEN"
	case store.QualityAgentAskStatusAnswered:
		return "ANSWERED"
	case store.QualityAgentAskStatusResolved:
		return "RESOLVED"
	case store.QualityAgentAskStatusDismissed:
		return "DISMISSED"
	case store.QualityAgentAskStatusCancelled:
		return "CANCELLED"
	default:
		return "UNSPECIFIED"
	}
}

// askQuestionsView renders one ask's questions compactly. Requests stay attached so
// the lead can tell which decisions a withdrawal would release.
func askQuestionsView(ask *store.QualityAgentAskMessage) []map[string]any {
	questions := dataquality.QuestionsOf(ask)
	view := make([]map[string]any, 0, len(questions))
	for _, question := range questions {
		if question == nil {
			continue
		}
		item := map[string]any{
			"id":       question.Id,
			"question": truncateRunes(question.Question, 300),
		}
		if question.Header != "" {
			item["header"] = question.Header
		}
		if len(question.Requests) > 0 {
			item["requests"] = question.Requests
		}
		view = append(view, item)
	}
	return view
}

// requestOptionsView renders a subagent's offered choices for list_requests.
func requestOptionsView(options []*storepb.QualityAgentAskQuestionOption) []map[string]string {
	view := make([]map[string]string, 0, len(options))
	for _, option := range options {
		if option == nil {
			continue
		}
		view = append(view, map[string]string{"label": option.Label, "description": option.Description})
	}
	return view
}

// askOptionInput is one selectable answer in the ask_owner/forward_request
// arguments. The label is both the owner-facing text and the answer value.
type askOptionInput struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// askQuestionInput is the model-facing shape of one owner decision.
type askQuestionInput struct {
	ID          string           `json:"id"`
	Question    string           `json:"question"`
	Header      string           `json:"header"`
	Detail      string           `json:"detail"`
	Options     []askOptionInput `json:"options"`
	MultiSelect bool             `json:"multi_select"`
	// Requests are the request names this question decides. A single-question ask
	// may leave it empty to cover all of the ask's requests.
	Requests []string `json:"requests"`
}

// toStore converts one model argument into the stored question.
func (input askQuestionInput) toStore(id string) *storepb.QualityAgentAskQuestion {
	options := make([]*storepb.QualityAgentAskQuestionOption, 0, len(input.Options))
	for _, option := range input.Options {
		options = append(options, &storepb.QualityAgentAskQuestionOption{
			Label:       option.Label,
			Description: option.Description,
		})
	}
	return &storepb.QualityAgentAskQuestion{
		Id:          id,
		Header:      input.Header,
		Question:    input.Question,
		Detail:      input.Detail,
		Options:     options,
		MultiSelect: input.MultiSelect,
		Requests:    append([]string(nil), input.Requests...),
	}
}

// askRequestInput is the model-facing shape of an ask_owner/forward_request call:
// either a questions batch or the legacy single question.
type askRequestInput struct {
	Requests  []string           `json:"requests"`
	Questions []askQuestionInput `json:"questions"`
	// The legacy single-question form, still accepted for an in-flight transcript.
	Question    string           `json:"question"`
	Header      string           `json:"header"`
	Detail      string           `json:"detail"`
	Options     []askOptionInput `json:"options"`
	MultiSelect bool             `json:"multi_select"`
}

// questionInputs returns the questions the call asked for. A call may use either
// the batch form or the legacy single form, never both.
func (input askRequestInput) questionInputs() ([]askQuestionInput, error) {
	if len(input.Questions) > 0 && strings.TrimSpace(input.Question) != "" {
		return nil, errors.New("use questions or question, not both")
	}
	if len(input.Questions) > 0 {
		return input.Questions, nil
	}
	if strings.TrimSpace(input.Question) == "" {
		return nil, errors.New("an ask needs a question")
	}
	return []askQuestionInput{{
		Question:    input.Question,
		Header:      input.Header,
		Detail:      input.Detail,
		Options:     input.Options,
		MultiSelect: input.MultiSelect,
	}}, nil
}

// storeQuestions assigns the stable question ids and converts them to the store
// shape. The answer echoes these ids.
func (input askRequestInput) storeQuestions() ([]*storepb.QualityAgentAskQuestion, []string, error) {
	inputs, err := input.questionInputs()
	if err != nil {
		return nil, nil, err
	}
	questions := make([]*storepb.QualityAgentAskQuestion, 0, len(inputs))
	ids := make([]string, 0, len(inputs))
	for index, question := range inputs {
		id := strings.TrimSpace(question.ID)
		if id == "" {
			id = fmt.Sprintf("q%d", index+1)
		}
		questions = append(questions, question.toStore(id))
		ids = append(ids, id)
	}
	return questions, ids, nil
}

// cancelAsk withdraws an open question the lead no longer needs answered. Its
// forwarded requests return to OPEN, so the lead can answer them or put them in a new
// ask; the owner sees the lead's notice instead of a card that silently vanished.
func (e *Engine) cancelAsk(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string, control *wakeControl) (string, error) {
	var input struct {
		Ask     string `json:"ask"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid cancel_ask arguments")
	}
	ask, err := e.askByAddress(ctx, session, input.Ask)
	if err != nil {
		return "", err
	}
	if ask.Status != store.QualityAgentAskStatusOpen {
		return "", common.Errorf(common.Conflict, "ask %q is no longer open", askName(ask.ResourceID))
	}
	switch ask.Kind {
	case store.QualityAgentAskKindQuestion, store.QualityAgentAskKindAnomaly:
	case store.QualityAgentAskKindApproval:
		return "", common.Errorf(common.Invalid, "approval asks are managed by the adoption queue")
	default:
		return "", common.Errorf(common.Invalid, "ask %q cannot be withdrawn", askName(ask.ResourceID))
	}
	notice := strings.TrimSpace(input.Message)
	if notice == "" {
		return "", errors.New("a cancellation needs a message for the owner")
	}
	if len(notice) > maxCancelAskMessageBytes {
		return "", common.Errorf(common.Invalid, "the cancellation message is too long (max %d bytes)", maxCancelAskMessageBytes)
	}
	if control != nil {
		control.ownerFacing = true
		control.ownerMessageWritten = true
	}
	// The withdrawal notice is owner-facing prose like a reply: a bare issue id in it
	// is normalized before it is stored, while the length bound above is the model's.
	notice, _ = e.normalizeOwnerText(ctx, session, notice)
	_, _, released, err := e.store.CancelQualityAgentAskAtomic(ctx, ask.ResourceID, &store.QualityAgentTranscriptMessage{
		Wake:           session.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content:        notice,
		SenderName:     "lead",
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_NOTICE,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		Reference:      askName(ask.ResourceID),
		IdempotencyKey: fmt.Sprintf("cancel-ask:%s", ask.ResourceID),
	}, e.now())
	if err != nil {
		return "", err
	}
	// A withdrawal notice is card state, not the wake's chat message: it does not
	// spend the one-message slot, because cancelling several obsolete cards in one
	// wake is legitimate cleanup.
	e.metrics.ObserveAgentOwnerMessage("notice")
	return marshalJSON(map[string]any{
		"ask":               askName(ask.ResourceID),
		"status":            "CANCELLED",
		"released_requests": released,
	})
}

func (e *Engine) answerRequest(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string) (string, error) {
	var input struct {
		Request  string   `json:"request"`
		Answer   string   `json:"answer"`
		Selected []string `json:"selected"`
		Custom   string   `json:"custom"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid answer_request arguments")
	}
	resolution := strings.TrimSpace(input.Answer)
	if resolution == "" {
		values := append([]string(nil), input.Selected...)
		if custom := strings.TrimSpace(input.Custom); custom != "" {
			values = append(values, custom)
		}
		resolution = strings.Join(values, ", ")
	}
	if resolution == "" {
		return "", errors.New("an answer needs text or a selection")
	}
	request, err := e.answerableRequest(ctx, session, input.Request)
	if err != nil {
		return "", err
	}
	if request.OriginSessionID == nil {
		return "", errors.New("the request has no origin subagent")
	}
	subagent, err := e.store.GetQualityAgentSessionByID(ctx, *request.OriginSessionID)
	if err != nil {
		return "", err
	}
	if subagent == nil || subagent.AgentID != session.AgentID || subagent.ArchivedAt != nil {
		return "", common.Errorf(common.NotFound, "the request's subagent is no longer available")
	}
	content := dataquality.BuildDecisionAnswerEnvelope(request, input.Answer, input.Selected, input.Custom)
	_, _, applied, err := e.store.AnswerQualityAgentRequestAtomic(ctx, request.ResourceID,
		request.Status, resolution, subagent, &store.QualityAgentTranscriptMessage{
			Wake:            subagent.WakeCount + 1,
			Role:            storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
			Origin:          storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
			Content:         content,
			SenderSessionID: &session.ID,
			SenderName:      "lead",
			Intent:          storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
			Audience:        storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
			ReplyTo:         common.FormatWorkspace(session.WorkspaceID) + "/qualityAgentRequests/" + request.ResourceID,
			IdempotencyKey:  fmt.Sprintf("answer:%s", request.ResourceID),
		}, e.now())
	if err != nil {
		return "", err
	}
	if !applied {
		return marshalJSON(map[string]any{"answered": false, "reason": "the request already moved on"})
	}
	return marshalJSON(map[string]any{"answered": true, "request": requestName(request.ResourceID)})
}

func (e *Engine) forwardRequest(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string, control *wakeControl) (string, error) {
	var input askRequestInput
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid forward_request arguments")
	}
	questions, ids, err := input.storeQuestions()
	if err != nil {
		return "", err
	}
	requests := make([]*store.QualityAgentRequestMessage, 0, len(input.Requests))
	for _, name := range input.Requests {
		request, err := e.openRequest(ctx, session, name)
		if err != nil {
			return "", err
		}
		requests = append(requests, request)
	}
	// A single forwarded request can hand its own choices to the owner. With more
	// than one request the choices may conflict, so the lead authors the batch.
	if len(requests) == 1 && len(questions) == 1 && len(questions[0].Options) == 0 && len(requests[0].Options) > 0 {
		questions[0].Options = cloneAskOptions(requests[0].Options)
		questions[0].MultiSelect = requests[0].MultiSelect
	}
	ask, err := e.createOwnerAsk(ctx, session, questions, requests, control)
	if err != nil {
		return "", err
	}
	return marshalJSON(map[string]any{"ask": askName(ask.ResourceID), "questions": ids, "requests": len(requests)})
}

func (e *Engine) askOwner(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string, control *wakeControl) (string, error) {
	var input askRequestInput
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid ask_owner arguments")
	}
	questions, ids, err := input.storeQuestions()
	if err != nil {
		return "", err
	}
	requests := make([]*store.QualityAgentRequestMessage, 0, len(input.Requests))
	for _, name := range input.Requests {
		request, err := e.openRequest(ctx, session, name)
		if err != nil {
			return "", err
		}
		requests = append(requests, request)
	}
	ask, err := e.createOwnerAsk(ctx, session, questions, requests, control)
	if err != nil {
		return "", err
	}
	return marshalJSON(map[string]any{"ask": askName(ask.ResourceID), "questions": ids, "requests": len(requests)})
}

func cloneAskOptions(options []*storepb.QualityAgentAskQuestionOption) []*storepb.QualityAgentAskQuestionOption {
	cloned := make([]*storepb.QualityAgentAskQuestionOption, 0, len(options))
	for _, option := range options {
		if option == nil {
			continue
		}
		cloned = append(cloned, &storepb.QualityAgentAskQuestionOption{
			Label:       option.Label,
			Description: option.Description,
		})
	}
	return cloned
}

func (e *Engine) replyOwner(ctx context.Context, session *store.QualityAgentSessionMessage, arguments string, control *wakeControl) (string, error) {
	var input struct {
		Message string   `json:"message"`
		Files   []string `json:"files"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return "", errors.Wrap(err, "invalid reply_owner arguments")
	}
	files, err := e.resolveDeliverableFiles(ctx, session, control, input.Files)
	if err != nil {
		return "", err
	}
	// A message may carry only files: the owner sees the cards and no prose.
	if strings.TrimSpace(input.Message) == "" && len(files) == 0 {
		return "", tool.NewError(tool.CodeInvalidArgument, "reply_owner needs a message or at least one attached file")
	}
	key := ownerMessageIdempotencyKey(session, input.Message, files)
	if control != nil {
		if control.ownerChatWritten {
			// A retried delivery of the message this wake already wrote is allowed: the
			// append is idempotent by key, and both bounds would otherwise refuse the
			// retry of a message the owner already has. A different message is refused:
			// one wake is one publication, and a wake that has spoken must stop.
			if key != control.ownerChatKey {
				e.metrics.ObserveAgentOwnerMessageRefused("one-per-wake")
				return "", ownerMessageOncePerWakeError()
			}
		} else if !control.ownerAsked {
			if refused := e.ownerQuietWindow(ctx, session, control, key); refused != nil {
				e.metrics.ObserveAgentOwnerMessageRefused("quiet-window")
				return "", refused
			}
		}
	}
	if err := e.appendOwnerMessage(ctx, session, input.Message, files, control); err != nil {
		return "", err
	}
	return marshalJSON(map[string]any{"delivered": true, "to": "owner", "files": len(files)})
}

// ownerQuietWindow refuses an owner update that lands inside the quiet window of the
// previous chat message. The refusal schedules the wake for the instant the window
// opens, because nothing else would: without it the settled conclusion the update was
// carrying waits for the idle cadence (a day). A wake the owner asked for is exempt
// (it is an answer, and silence is not an option while the owner is waiting), and a
// failed read does not silence the channel.
func (e *Engine) ownerQuietWindow(ctx context.Context, session *store.QualityAgentSessionMessage, control *wakeControl, key string) error {
	lastAt, lastKey, ok, err := e.store.LatestQualityAgentOwnerChatMessage(ctx, session.ID)
	if err != nil {
		slog.Warn("failed to read the last owner chat message; the update is allowed",
			slog.String("session", session.ResourceID), log.WithError(err))
		return nil
	}
	if !ok {
		return nil
	}
	// The newest row is the message a retried wake is writing again. Its append is
	// idempotent by key, so it must not be refused as a second publication.
	if lastKey == key {
		return nil
	}
	elapsed := e.now().Sub(lastAt)
	if elapsed >= ownerUpdateQuietWindow {
		return nil
	}
	open := lastAt.Add(ownerUpdateQuietWindow + time.Second)
	if !open.After(e.now()) {
		// The window edge is behind this process's clock (skew, or a retry that
		// landed right on the boundary): retry in a minute instead of spinning a
		// past-due wake that would be refused again.
		open = e.now().Add(time.Minute)
	}
	if control != nil && (control.nextWake == nil || control.nextWake.After(open)) {
		control.nextWake = ptrTime(open)
		control.scheduleReason = "the owner update window opens"
	}
	e.deferOwnerUpdate(ctx, session, open)
	if control != nil {
		control.deferredOwnerUpdateDue = ptrTime(open)
	}
	refused := tool.NewError(tool.CodeResourceExhausted,
		fmt.Sprintf("the owner received a message from you %s ago; the owner update window is %d minutes",
			elapsed.Round(time.Second), int(ownerUpdateQuietWindow/time.Minute)))
	refused.Hint = "End the wake. The wake that opens the window has been scheduled; attempt the one consolidated message then, or call ask_owner now if the owner must decide something."
	return refused
}

// deferredOwnerUpdateDue returns the instant a pending deferred-publication notice is
// due. The key carries the instant so an intervening wake can compare it with its own
// clock instead of trusting the wake prompt.
func deferredOwnerUpdateDue(pending []*store.QualityAgentTranscriptMessage) (time.Time, bool) {
	for _, message := range pending {
		rest, ok := strings.CutPrefix(message.IdempotencyKey, store.QualityAgentDeferredOwnerUpdateKeyPrefix)
		if !ok {
			continue
		}
		// The key is prefix + wake + ":" + RFC3339; the timestamp itself carries colons.
		parts := strings.SplitN(rest, ":", 2)
		if len(parts) != 2 {
			continue
		}
		due, err := time.Parse(time.RFC3339, parts[1])
		if err != nil {
			continue
		}
		return due, true
	}
	return time.Time{}, false
}

// rearmDeferredOwnerUpdate renews a deferral this wake consumed without publishing.
// An owner question or a subagent request can wake the lead before the window opens;
// without the re-arm that wake ends the deferral and the withheld conclusion is lost.
// When the due wake itself consumed the notice and did not publish, the model had its
// chance and the deferral ends instead of waking forever.
func (e *Engine) rearmDeferredOwnerUpdate(ctx context.Context, session *store.QualityAgentSessionMessage, control *wakeControl, due time.Time, had bool) {
	if !had || control == nil || control.ownerChatWritten || control.deferredOwnerUpdateDue != nil {
		return
	}
	if !due.After(e.now()) {
		return
	}
	e.deferOwnerUpdate(ctx, session, due)
	if control.nextWake == nil || control.nextWake.After(due) {
		control.nextWake = ptrTime(due)
		control.scheduleReason = "the owner update window opens"
	}
}

// deferOwnerUpdate leaves the pending input that makes the scheduled wake a model
// wake. The key is wake-scoped so a retry of the same wake dedupes while a later
// wake's re-arm appends a fresh row above the consumed watermark.
func (e *Engine) deferOwnerUpdate(ctx context.Context, session *store.QualityAgentSessionMessage, due time.Time) {
	notice := &store.QualityAgentTranscriptMessage{
		Wake:       session.WakeCount + 1,
		Role:       storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:     storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_NOTICE,
		Content:    fmt.Sprintf("[deferred owner update] The owner update window opens at %s. Publish the settled update the previous wake withheld, or end the wake without messaging.", due.UTC().Format(time.RFC3339)),
		SenderName: "runtime",
		Intent:     storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_MESSAGE,
		Audience:   storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
		IdempotencyKey: fmt.Sprintf("%s%d:%s", store.QualityAgentDeferredOwnerUpdateKeyPrefix,
			session.WakeCount+1, due.UTC().Format(time.RFC3339)),
	}
	if _, err := e.appendMessage(ctx, session, notice); err != nil {
		slog.Warn("failed to leave the deferred owner update notice",
			slog.String("session", session.ResourceID), log.WithError(err))
	}
}

// ownerMessageOncePerWakeError refuses a second owner chat message in one wake. The
// owner needs one answer, not a stream of drafts; a correction belongs to a later wake
// after the investigation settles.
func ownerMessageOncePerWakeError() error {
	refused := tool.NewError(tool.CodeResourceExhausted, "this wake already wrote its one owner message")
	refused.Hint = "End the wake. One investigation produces one message; a correction belongs to a later wake after it is verified."
	return refused
}

// resolveDeliverableFiles turns the addresses one delivery tool call named into the
// file rows it may attach. It accepts the full resource name the upload tool returned
// or the bare id, deduplicates preserving the model's order, and refuses a file that
// this session did not upload or has not finished storing. The quota is the wake's
// resolved one, so the delivery tools enforce the same setting as the upload tool.
func (e *Engine) resolveDeliverableFiles(ctx context.Context, session *store.QualityAgentSessionMessage, control *wakeControl, addresses []string) ([]*store.QualityAgentFile, error) {
	if len(addresses) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(addresses))
	seen := make(map[string]bool, len(addresses))
	for _, address := range addresses {
		id, err := qualityAgentFileResourceID(address)
		if err != nil {
			return nil, tool.NewError(tool.CodeInvalidArgument,
				err.Error()+"; pass a file id returned by upload_workspace_file")
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	limits := control.agentFileLimits()
	if len(ids) > limits.MaxAttachmentsPerMessage {
		attachErr := tool.NewError(tool.CodeInvalidArgument,
			fmt.Sprintf("attach at most %d files per message", limits.MaxAttachmentsPerMessage))
		attachErr.Hint = "deliver the rest in another message or in the report"
		return nil, attachErr
	}
	rows, err := e.store.ListQualityAgentFilesByResourceIDs(ctx, session.ID, ids)
	if err != nil {
		return nil, tool.NewError(tool.CodeInternal, "the attached files could not be read; try again")
	}
	byID := make(map[string]*store.QualityAgentFile, len(rows))
	for _, row := range rows {
		if row != nil {
			byID[row.ResourceID] = row
		}
	}
	files := make([]*store.QualityAgentFile, 0, len(ids))
	for _, id := range ids {
		row := byID[id]
		if row == nil {
			missingErr := tool.NewError(tool.CodeInvalidArgument,
				fmt.Sprintf("file %q is not available in this conversation; upload the file first with upload_workspace_file", id))
			missingErr.Hint = "a file uploaded in another conversation cannot be delivered here"
			return nil, missingErr
		}
		if row.ReadyAt == nil {
			pendingErr := tool.NewError(tool.CodeInvalidArgument,
				fmt.Sprintf("file %q is still being stored; upload it again with upload_workspace_file", id))
			pendingErr.Hint = "an interrupted upload must be retried before the file can be delivered"
			return nil, pendingErr
		}
		files = append(files, row)
	}
	return files, nil
}

func (e *Engine) createOwnerAsk(ctx context.Context, session *store.QualityAgentSessionMessage, questions []*storepb.QualityAgentAskQuestion, requests []*store.QualityAgentRequestMessage, control *wakeControl) (*store.QualityAgentAskMessage, error) {
	// An ask is the wake's one owner message too. Every related decision belongs in
	// one ask anyway; a second card in the same wake is the stream the quiet window
	// exists to stop.
	if control != nil && control.ownerChatWritten {
		e.metrics.ObserveAgentOwnerMessageRefused("one-per-wake")
		return nil, ownerMessageOncePerWakeError()
	}
	resolved, err := resolveAskQuestionRequestMessages(questions, requests)
	if err != nil {
		return nil, err
	}
	if err := dataquality.ValidateAskQuestions(resolved); err != nil {
		return nil, err
	}
	requestNames := make([]string, 0, len(requests))
	for _, request := range requests {
		requestNames = append(requestNames, dataquality.RequestName(request))
	}
	if err := dataquality.ValidateAskQuestionCoverage(resolved, requestNames); err != nil {
		return nil, err
	}
	// The hash and the dedupe key are computed from the raw ask: two questions that
	// differ only by an id resolving to the same label are still different
	// questions, and a retried wake must find the row it wrote. Normalization
	// produces the stored copies afterwards.
	summary := askSummary(resolved)
	dedupeKey := "lead:" + askDedupeKey(resolved, requests)
	key := fmt.Sprintf("ownerask:%d:%x", session.WakeCount+1, contentHash(summary+"|"+dedupeKey))
	normalized, summaryMarkdown, summaryPlain, _ := e.normalizeAskQuestions(ctx, session, resolved)
	now := e.now()
	ask, created, err := e.store.CreateQualityAgentAskDeduped(ctx, &store.QualityAgentAskMessage{
		WorkspaceID: session.WorkspaceID,
		AgentID:     session.AgentID,
		Kind:        store.QualityAgentAskKindQuestion,
		Title:       "The quality agent needs a decision",
		Question:    summaryPlain,
		Questions:   normalized,
		DedupeKey:   dedupeKey,
	}, session, &store.QualityAgentTranscriptMessage{
		Wake:           session.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content:        summaryMarkdown,
		SenderName:     "lead",
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_QUESTION,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: key,
	}, requests, now)
	if err != nil {
		return nil, err
	}
	// A duplicate ask finds the open card and writes no owner row: it must not count
	// as a publication, spend the wake's one chat message, or ring the doorbell a
	// second time. The slot stays free for the settled update the wake actually woke
	// to deliver.
	if created {
		e.metrics.ObserveAgentOwnerMessage("question")
		if control != nil {
			control.ownerFacing = true
			control.ownerMessageWritten = true
			control.ownerChatWritten = true
			control.ownerChatKey = key
		}
		if e.askNotifier != nil {
			targets := make([]string, 0, len(requests))
			for _, request := range requests {
				targets = append(targets, request.TargetGUID)
			}
			e.askNotifier(ctx, AskNotice{AgentID: session.AgentID, Ask: ask, RequestCount: len(requests), Targets: targets})
		}
	}
	return ask, nil
}

// askSummary is the owner-visible prose stored beside the structured questions. The
// card renders the questions; this text is the notification and legacy fallback.
func askSummary(questions []*storepb.QualityAgentAskQuestion) string {
	parts := make([]string, 0, len(questions))
	for _, question := range questions {
		if question == nil || strings.TrimSpace(question.Question) == "" {
			continue
		}
		parts = append(parts, question.Question)
	}
	return strings.Join(parts, "\n\n")
}

func resolveAskQuestionRequestMessages(questions []*storepb.QualityAgentAskQuestion, requests []*store.QualityAgentRequestMessage) ([]*storepb.QualityAgentAskQuestion, error) {
	byID := make(map[string]*store.QualityAgentRequestMessage, len(requests))
	askNames := make([]string, 0, len(requests))
	for _, request := range requests {
		byID[request.ResourceID] = request
		askNames = append(askNames, dataquality.RequestName(request))
	}
	resolved := make([]*storepb.QualityAgentAskQuestion, 0, len(questions))
	for _, question := range questions {
		if question == nil {
			continue
		}
		next := &storepb.QualityAgentAskQuestion{
			Id:          question.Id,
			Header:      question.Header,
			Question:    question.Question,
			Detail:      question.Detail,
			Options:     question.Options,
			MultiSelect: question.MultiSelect,
		}
		seen := make(map[string]bool, len(question.Requests))
		for _, address := range question.Requests {
			request := byID[normalizeRequestResourceID(address)]
			if request == nil {
				return nil, common.Errorf(common.Invalid, "question %q names request %q, which this ask does not forward", question.Id, address)
			}
			name := dataquality.RequestName(request)
			if seen[name] {
				return nil, common.Errorf(common.Invalid, "question %q repeats request %q", question.Id, name)
			}
			seen[name] = true
			next.Requests = append(next.Requests, name)
		}
		if len(next.Requests) == 0 && len(askNames) > 0 {
			if len(questions) > 1 {
				return nil, common.Errorf(common.Invalid, "question %q must name the requests it decides when the ask has several questions", question.Id)
			}
			next.Requests = askNames
		}
		resolved = append(resolved, next)
	}
	return resolved, nil
}

// normalizeRequestResourceID reduces the names the model may use — a bare id, a
// relative qualityAgentRequests/<id>, or a full resource name — to the id the store
// row carries.
func normalizeRequestResourceID(value string) string {
	value = strings.TrimSpace(value)
	if index := strings.LastIndex(value, "qualityAgentRequests/"); index >= 0 {
		value = value[index+len("qualityAgentRequests/"):]
	}
	if index := strings.Index(value, "/"); index >= 0 {
		value = value[:index]
	}
	return value
}

func (e *Engine) appendOwnerMessage(ctx context.Context, session *store.QualityAgentSessionMessage, content string, files []*store.QualityAgentFile, control *wakeControl) error {
	key := ownerMessageIdempotencyKey(session, content, files)
	// Normalize the stored copy, not the idempotency key: a retried wake hashes the
	// model's raw words and must find the row it already wrote.
	normalized, _ := e.normalizeOwnerText(ctx, session, content)
	_, err := e.appendMessage(ctx, session, &store.QualityAgentTranscriptMessage{
		Wake:           session.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content:        normalized,
		SenderName:     "lead",
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_MESSAGE,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		Attachments:    files,
		IdempotencyKey: key,
	})
	if err != nil {
		return err
	}
	e.metrics.ObserveAgentOwnerMessage("message")
	if control != nil {
		control.ownerFacing = true
		control.ownerMessageWritten = true
		control.ownerChatWritten = true
		control.ownerChatKey = key
	}
	return nil
}

// reportMessageIdempotencyKey is the identity of the owner row a publish writes.
// The digest is hex, not raw bytes: the column is TEXT, and Postgres rejects a
// binary digest as an invalid UTF-8 sequence, so a raw digest would fail the
// delivery after the tool had already reported the report as published.
func reportMessageIdempotencyKey(wake int32, artifact *store.ReportMessage, files []*store.QualityAgentFile) string {
	return fmt.Sprintf("report:%d:%s:%x", wake, artifact.ResourceID, ownerMessageHash(artifact.ResourceID, files))
}

// ownerMessageIdempotencyKey is the identity of one owner chat message. A retried
// delivery of the same wake and the same words (and files) finds the row it wrote; a
// different message is a second publication.
func ownerMessageIdempotencyKey(session *store.QualityAgentSessionMessage, content string, files []*store.QualityAgentFile) string {
	return fmt.Sprintf("ownermsg:%d:%x", session.WakeCount+1, ownerMessageHash(content, files))
}

// ownerMessageHash folds the attached file ids into a delivery's idempotency hash.
// A retried wake that lists the same files in another order must still find the row
// it wrote, so the ids are sorted first.
func ownerMessageHash(content string, files []*store.QualityAgentFile) []byte {
	if len(files) == 0 {
		return contentHash(content)
	}
	ids := make([]string, 0, len(files))
	for _, file := range files {
		if file != nil {
			ids = append(ids, file.ResourceID)
		}
	}
	slices.Sort(ids)
	return contentHash(content + "\x00" + strings.Join(ids, ","))
}

// publishReport delivers one workspace file to the owner as the wake's answer.
// The file is the source: the model wrote it with file tools, so the delivered
// text is exactly what it last edited, not a retelling. It writes an OWNER
// assistant row with the report intent, which is the same row the owner
// conversation already renders.
func (e *Engine) publishReport(ctx context.Context, session *store.QualityAgentSessionMessage, artifact *store.ReportMessage, files []*store.QualityAgentFile, control *wakeControl) error {
	if !isLeadSession(session) {
		return common.Errorf(common.NotAuthorized, "a report can be published only in the owner conversation")
	}
	if control != nil && control.publishedReport {
		return common.Errorf(common.Conflict,
			"a report was already published in this wake; edit the file and publish it in a later wake")
	}
	if artifact == nil || artifact.ReadyAt == nil || artifact.DeletedAt != nil {
		return common.Errorf(common.Invalid, "the published report is not readable")
	}
	// The report body lives in the artifact; the owner row is the card that
	// delivers it. Content stays empty so the owner does not read the same text
	// twice.
	_, err := e.appendMessage(ctx, session, &store.QualityAgentTranscriptMessage{
		Wake:           session.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		SenderName:     "lead",
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		Attachments:    files,
		Reports:        []*store.ReportMessage{artifact},
		IdempotencyKey: reportMessageIdempotencyKey(session.WakeCount+1, artifact, files),
	})
	if err != nil {
		return err
	}
	e.metrics.ObserveAgentOwnerMessage("report")
	if control != nil {
		control.ownerFacing = true
		control.ownerMessageWritten = true
		control.publishedReport = true
	}
	return nil
}

// answerableRequest resolves a request the lead may answer. A request the lead already
// forwarded to the owner is FORWARDED, not OPEN: the owner's reply is exactly the answer
// it is waiting for, so both states are valid here.
func (e *Engine) answerableRequest(ctx context.Context, session *store.QualityAgentSessionMessage, name string) (*store.QualityAgentRequestMessage, error) {
	request, err := e.requestByAddress(ctx, session, name)
	if err != nil {
		return nil, err
	}
	if request.Status != store.QualityAgentRequestStatusOpen &&
		request.Status != store.QualityAgentRequestStatusForwarded {
		return nil, common.Errorf(common.Conflict, "request %q is no longer open", name)
	}
	return request, nil
}

func (e *Engine) openRequest(ctx context.Context, session *store.QualityAgentSessionMessage, name string) (*store.QualityAgentRequestMessage, error) {
	request, err := e.requestByAddress(ctx, session, name)
	if err != nil {
		return nil, err
	}
	if request.Status != store.QualityAgentRequestStatusOpen {
		return nil, common.Errorf(common.Conflict, "request %q is no longer open", name)
	}
	return request, nil
}

// askByAddress resolves a model-facing ask name and proves it belongs to the caller's
// agent. It accepts a bare id, a qualityAgentAsks/<id> name or a full workspace name.
func (e *Engine) askByAddress(ctx context.Context, session *store.QualityAgentSessionMessage, name string) (*store.QualityAgentAskMessage, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, errors.New("an ask name is required")
	}
	resourceID := trimmed
	if index := strings.LastIndex(trimmed, "qualityAgentAsks/"); index >= 0 {
		resourceID = trimmed[index+len("qualityAgentAsks/"):]
	}
	if resourceID == "" || strings.Contains(resourceID, "/") {
		return nil, common.Errorf(common.Invalid, "invalid ask name %q", name)
	}
	ask, err := e.store.GetQualityAgentAskByResourceID(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if ask == nil {
		return nil, common.Errorf(common.NotFound, "ask %q not found", name)
	}
	if ask.AgentID != session.AgentID {
		return nil, common.Errorf(common.NotAuthorized, "ask %q belongs to another agent", name)
	}
	return ask, nil
}

// requestByAddress resolves a request name and proves it belongs to the caller's agent.
// Status is the caller's concern: forwarding and answering accept different sets.
func (e *Engine) requestByAddress(ctx context.Context, session *store.QualityAgentSessionMessage, name string) (*store.QualityAgentRequestMessage, error) {
	resourceID := strings.TrimPrefix(strings.TrimSpace(name), "qualityAgentRequests/")
	request, err := e.store.GetQualityAgentRequestByResourceID(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if request == nil {
		return nil, common.Errorf(common.NotFound, "request %q not found", name)
	}
	if request.AgentID != session.AgentID {
		return nil, common.Errorf(common.NotAuthorized, "request %q belongs to another agent", name)
	}
	return request, nil
}

func parseMessageIntent(value string) storepb.QualityAgentMessageIntent {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "REPORT":
		return storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT
	case "QUESTION":
		return storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_QUESTION
	case "ANSWER":
		return storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER
	case "ASSIGN":
		return storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ASSIGN
	case "NOTICE":
		return storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_NOTICE
	default:
		return storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_MESSAGE
	}
}

// askDedupeKey makes a retried ask_owner reuse the open question instead of writing
// the same prose twice. The option set and request set are part of the key: the same
// words with different choices are a different decision.
func askDedupeKey(questions []*storepb.QualityAgentAskQuestion, requests []*store.QualityAgentRequestMessage) string {
	parts := make([]string, 0, len(questions)*4)
	for _, question := range questions {
		if question == nil {
			continue
		}
		parts = append(parts, question.Id, question.Question)
		if question.MultiSelect {
			parts = append(parts, "multi")
		}
		for _, option := range question.Options {
			parts = append(parts, option.Label, option.Description)
		}
		questionRequests := append([]string(nil), question.Requests...)
		slices.Sort(questionRequests)
		parts = append(parts, questionRequests...)
	}
	ids := make([]string, 0, len(requests))
	for _, request := range requests {
		ids = append(ids, request.ResourceID)
	}
	slices.Sort(ids)
	return fmt.Sprintf("%x", contentHash(strings.Join(parts, "|")+"|"+strings.Join(ids, ",")))
}

// normalizeCaseResourceID reduces the three names the model may use — a bare id, a
// relative qualityAgentCases/<id>, or a full workspace resource name — to the id the
// request table stores. Without it a request never matches its case at close time.
func normalizeCaseResourceID(value string) string {
	value = strings.TrimSpace(value)
	if index := strings.LastIndex(value, "qualityAgentCases/"); index >= 0 {
		value = value[index+len("qualityAgentCases/"):]
	}
	if index := strings.Index(value, "/"); index >= 0 {
		value = value[:index]
	}
	return value
}

// caseReferenceProblem rejects a check, execution or issue reference before the write
// path turns it into a generic ownership error. These verbs act on a case; a FAIL is
// tracked by the issue ledger, and list_issues names it.
func caseReferenceProblem(value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	for _, kind := range []string{"qualityRules", "qualityExecutions", "qualityIssues"} {
		if trimmed == kind || strings.HasPrefix(trimmed, kind+"/") || strings.Contains(trimmed, "/"+kind+"/") {
			return common.Errorf(common.Invalid,
				"%q is not a work item: these verbs act on qualityAgentCases/<id>. A check that produced a FAIL has no work item because the issue ledger already reports it; read list_issues and report the issue id instead", trimmed)
		}
	}
	return nil
}

// rejectCaseReference is the run/repair dispatch guard. Those verbs parse more of the
// arguments themselves, so the dispatch only needs the one field the refusal is about.
func rejectCaseReference(toolName, arguments string) error {
	var input struct {
		Case string `json:"case"`
	}
	if err := json.Unmarshal([]byte(arguments), &input); err != nil {
		return errors.Wrapf(err, "invalid %s arguments", toolName)
	}
	return caseReferenceProblem(input.Case)
}

var questionKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,40}$`)

// questionDedupeKey is the stable identity of one question. A case scopes the first
// question; a second distinct question on that case needs an explicit slug. Without a
// case the slug is the scope, and a missing slug falls back to the question text so the
// model can never create an id it has to remember.
func questionDedupeKey(targetGUID, caseID, questionKey, question string) string {
	switch {
	case caseID != "" && questionKey != "":
		return "target:" + targetGUID + ":case:" + caseID + ":question:" + questionKey
	case caseID != "":
		return "target:" + targetGUID + ":case:" + caseID + ":question"
	case questionKey != "":
		return fmt.Sprintf("target:%s:question:%s", targetGUID, questionKey)
	default:
		normalized := strings.Join(strings.Fields(question), " ")
		return fmt.Sprintf("target:%s:question:%x", targetGUID, contentHash(normalized))
	}
}

func requestName(resourceID string) string { return "qualityAgentRequests/" + resourceID }
func askName(resourceID string) string     { return "qualityAgentAsks/" + resourceID }
