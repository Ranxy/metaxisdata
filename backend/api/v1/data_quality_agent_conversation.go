package v1

import (
	"context"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	maxQualityAgentConversationText = 16 << 10
	qualityAgentAskPrefix           = "qualityAgentAsks/"
)

// qualityAgentOwnerSend is one owner turn entering the owner lane. The product
// RPC and the external channel bridge share it so validation, the workspace
// token limit, ask answers and the wake are identical on both paths.
type qualityAgentOwnerSend struct {
	principalID      int32
	content          string
	answers          []*v1pb.QualityAgentAnswer
	replyTo          string
	dismiss          bool
	key              string
	origin           storepb.QualityAgentMessageOrigin
	intent           storepb.QualityAgentMessageIntent
	roomMessageID    *int64
	senderExternalID string
}

// SendQualityAgentMessage appends the owner's message to the agent conversation and
// wakes it. Only the owner may send; an administrator may read the conversation but
// cannot speak as the owner.
//
// A message with reply_to answers that ask. The answer is validated against the ask's
// questions, written and delivered to the requests behind the ask in one transaction,
// so neither a model nor the UI has to infer which question a sentence belongs to. A
// message without reply_to is ordinary conversation and closes no ask.
func (s *DataQualityService) SendQualityAgentMessage(ctx context.Context, req *connect.Request[v1pb.SendQualityAgentMessageRequest]) (*connect.Response[v1pb.QualityAgentSessionMessage], error) {
	workspaceID, agent, err := s.qualityAgentForRequest(ctx, req.Msg.GetName(), true)
	if err != nil {
		return nil, err
	}
	requestID := strings.TrimSpace(req.Msg.GetRequestId())
	if len(requestID) > 128 {
		return nil, connectErrorInvalid("request_id is too long (max 128 bytes)")
	}
	key := "ask:" + requestID
	if requestID == "" {
		random, err := common.RandomString(12)
		if err != nil {
			return nil, errors.Wrap(err, "failed to generate the message id")
		}
		key = "ask:" + random
	}
	conversation, message, err := s.sendOwnerConversationMessage(ctx, workspaceID, agent, qualityAgentOwnerSend{
		principalID: int32(currentUserID(ctx)),
		content:     req.Msg.GetMessageBody(),
		answers:     req.Msg.GetAnswers(),
		replyTo:     req.Msg.GetReplyTo(),
		dismiss:     req.Msg.GetIntent() == v1pb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_DISMISS,
		key:         key,
		origin:      storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		intent:      storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_MESSAGE,
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(convertQualityAgentMessageToV1(workspaceID, conversation.ResourceID, message)), nil
}

// ReceiveOwnerChannelMessage is the external channel bridge's entry into the
// owner lane. It verifies that the sender is the active owner and then applies
// exactly the product send path, with origin CHANNEL and the pre-inserted room
// message linked so the bridge's message idempotency survives retries.
func (s *DataQualityService) ReceiveOwnerChannelMessage(ctx context.Context, input agentim.OwnerChannelMessage) (*agentim.OwnerChannelResult, error) {
	if input.AgentID <= 0 || input.PrincipalID <= 0 {
		return nil, connectErrorInvalid("an agent and a principal are required")
	}
	agent, err := s.store.GetQualityAgentByID(ctx, input.AgentID)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("the quality agent was not found"))
	}
	if agent.OwnerPrincipalID == nil || *agent.OwnerPrincipalID != input.PrincipalID {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("only the agent's owner may talk to it"))
	}
	owner, err := s.store.GetUserByID(ctx, int(input.PrincipalID))
	if err != nil {
		return nil, err
	}
	if owner == nil || owner.MemberDeleted || owner.Type != storepb.PrincipalType_END_USER {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("the agent's owner is no longer an active member"))
	}
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	key := strings.TrimSpace(input.IdempotencyKey)
	if key == "" {
		random, randomErr := common.RandomString(12)
		if randomErr != nil {
			return nil, errors.Wrap(randomErr, "failed to generate the channel message id")
		}
		key = "channel:" + random
	}
	var roomMessageID *int64
	if input.RoomMessageID > 0 {
		value := input.RoomMessageID
		roomMessageID = &value
	}
	conversation, message, err := s.sendOwnerConversationMessage(ctx, workspaceID, agent, qualityAgentOwnerSend{
		principalID:      input.PrincipalID,
		content:          input.Content,
		replyTo:          input.ReplyToAsk,
		key:              key,
		origin:           storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_CHANNEL,
		intent:           storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_MESSAGE,
		roomMessageID:    roomMessageID,
		senderExternalID: input.SenderExternalID,
	})
	if err != nil {
		return nil, err
	}
	return &agentim.OwnerChannelResult{
		AgentResourceID:        agent.ResourceID,
		ConversationResourceID: conversation.ResourceID,
		Seq:                    message.Seq,
		AnsweredAsk:            strings.TrimSpace(input.ReplyToAsk) != "",
	}, nil
}

// sendOwnerConversationMessage is the one write path for an owner turn. It
// validates the message, checks the workspace monthly token limit, routes an ask
// answer or dismissal, appends the transcript and wakes the lead.
func (s *DataQualityService) sendOwnerConversationMessage(ctx context.Context, workspaceID string, agent *store.QualityAgentMessage, input qualityAgentOwnerSend) (*store.QualityAgentSessionMessage, *store.QualityAgentTranscriptMessage, error) {
	if agent.OwnerPrincipalID != nil && *agent.OwnerPrincipalID != input.principalID {
		return nil, nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("only the agent's owner may talk to it"))
	}
	if agent.OwnerPrincipalID != nil {
		owner, err := s.store.GetUserByID(ctx, int(*agent.OwnerPrincipalID))
		if err != nil {
			return nil, nil, err
		}
		if owner == nil || owner.MemberDeleted || owner.Type != storepb.PrincipalType_END_USER {
			return nil, nil, connect.NewError(connect.CodePermissionDenied,
				errors.New("the agent's owner is no longer an active member"))
		}
	}
	if agent.State == store.QualityAgentStateDisabled {
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("the agent is disabled; it can no longer answer"))
	}
	content := strings.TrimSpace(input.content)
	answers := input.answers
	if content == "" && len(answers) == 0 {
		return nil, nil, connectErrorInvalid("a message or an answer is required")
	}
	if len(content) > maxQualityAgentConversationText {
		return nil, nil, connectErrorInvalid("the message is too long (max %d bytes)", maxQualityAgentConversationText)
	}
	replyTo := strings.TrimSpace(input.replyTo)
	if input.dismiss && replyTo == "" {
		return nil, nil, connectErrorInvalid("a dismissal needs the ask it closes")
	}
	if input.dismiss && len(answers) > 0 {
		return nil, nil, connectErrorInvalid("a dismissal carries no answer")
	}
	if len(answers) > 0 && replyTo == "" {
		return nil, nil, connectErrorInvalid("an answer needs the ask it answers")
	}
	var ask *store.QualityAgentAskMessage
	if replyTo != "" {
		stored, askErr := s.qualityAgentAskForReply(ctx, workspaceID, agent.ID, replyTo)
		if askErr != nil {
			return nil, nil, askErr
		}
		ask = stored
		// A successful answer or dismissal closes the ask. Resolve the same key
		// first so a lost response can be retried without a false "no longer open".
		if conversation, message, found, replayErr := s.replayedOwnerMessage(ctx, ask, input.key); replayErr != nil || found {
			return conversation, message, replayErr
		}
		if ask.Status != store.QualityAgentAskStatusOpen {
			return nil, nil, connect.NewError(connect.CodeFailedPrecondition,
				errors.New("the question is no longer open"))
		}
	}
	// A plain message retried with the same key returns the row it already wrote,
	// even if the limit was spent after that row landed.
	if replyTo == "" && input.key != "" {
		conversation, replayErr := s.store.GetQualityAgentConversation(ctx, agent.ID)
		if replayErr != nil {
			return nil, nil, replayErr
		}
		if conversation != nil {
			existing, readErr := s.store.GetQualityAgentTranscriptMessageByKey(ctx, conversation.ID, input.key)
			if readErr != nil {
				return nil, nil, readErr
			}
			if existing != nil {
				return conversation, existing, nil
			}
		}
	}
	// The budget check comes after input validation and idempotent replay: a retried
	// message that was already accepted must return its stored row, not be refused
	// because the limit was spent after it landed.
	if err := s.ensureWorkspaceAgentTokenBudget(ctx, workspaceID); err != nil {
		return nil, nil, err
	}
	if ask != nil && !input.dismiss {
		if len(answers) == 0 {
			// A legacy text answer is still a valid custom answer to a single
			// question; a multi-question ask has no way to tell which one it means.
			if len(ask.Questions) > 1 {
				return nil, nil, connectErrorInvalid("this question has several parts; answer each one")
			}
			questionID := "q1"
			if len(ask.Questions) == 1 && strings.TrimSpace(ask.Questions[0].Id) != "" {
				questionID = strings.TrimSpace(ask.Questions[0].Id)
			}
			answers = []*v1pb.QualityAgentAnswer{{Id: questionID, Custom: content}}
		}
		input.answers = answers
		return s.answerQualityAgentAsk(ctx, workspaceID, agent, ask, answers, input)
	}
	if ask != nil && input.dismiss {
		return s.dismissQualityAgentAsk(ctx, workspaceID, agent, ask, content, input)
	}
	origin := input.origin
	if origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_UNSPECIFIED {
		origin = storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK
	}
	intent := input.intent
	if intent == storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_UNSPECIFIED {
		intent = storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_MESSAGE
	}
	var conversation *store.QualityAgentSessionMessage
	var message *store.QualityAgentTranscriptMessage
	var err error
	lockErr := s.store.WithQualityAgentAdvisoryLock(ctx, fmt.Sprintf("dqchat:%d", agent.ID), func() error {
		conversation, err = s.store.EnsureQualityAgentConversation(ctx, workspaceID, agent.ID)
		if err != nil {
			return err
		}
		message, err = s.store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
			SessionID:         conversation.ID,
			WorkspaceID:       workspaceID,
			Wake:              conversation.WakeCount + 1,
			Role:              storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
			Origin:            origin,
			Content:           content,
			Intent:            intent,
			Audience:          storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
			ReplyTo:           replyTo,
			RoomMessageID:     input.roomMessageID,
			SenderExternalID:  input.senderExternalID,
			SenderPrincipalID: principalIDPointer(int(input.principalID)),
			IdempotencyKey:    input.key,
		})
		if err != nil {
			return err
		}
		_, err = s.store.AdvanceQualityAgentSessionWake(ctx, conversation.ResourceID, time.Now().UTC())
		return err
	})
	if lockErr != nil {
		if errors.Is(lockErr, store.ErrQualityAgentBusy) {
			return nil, nil, connect.NewError(connect.CodeAborted,
				errors.New("another message is being sent; retry"))
		}
		return nil, nil, lockErr
	}
	return conversation, message, nil
}

// replayedOwnerMessage returns the conversation and row a retried key already
// produced. A key that belongs to another ask is not a replay, so a copied key
// cannot read an unrelated message.
func (s *DataQualityService) replayedOwnerMessage(ctx context.Context, ask *store.QualityAgentAskMessage, key string) (*store.QualityAgentSessionMessage, *store.QualityAgentTranscriptMessage, bool, error) {
	if ask == nil || ask.ConversationSessionID == nil || key == "" {
		return nil, nil, false, nil
	}
	message, err := s.store.GetQualityAgentTranscriptMessageByKey(ctx, *ask.ConversationSessionID, key)
	if err != nil {
		return nil, nil, false, err
	}
	if message == nil {
		return nil, nil, false, nil
	}
	if message.ReplyTo != dataquality.AskName(ask) {
		return nil, nil, false, connect.NewError(connect.CodeAlreadyExists,
			errors.New("request_id was already used by another message"))
	}
	conversation, err := s.store.GetQualityAgentSessionByID(ctx, *ask.ConversationSessionID)
	if err != nil {
		return nil, nil, false, err
	}
	if conversation == nil {
		return nil, nil, false, nil
	}
	return conversation, message, true, nil
}

// answerQualityAgentAsk validates one owner answer, builds the lead and per-request
// envelopes, and writes them atomically with the ask and request states.
func (s *DataQualityService) answerQualityAgentAsk(ctx context.Context, workspaceID string, agent *store.QualityAgentMessage, ask *store.QualityAgentAskMessage, answers []*v1pb.QualityAgentAnswer, input qualityAgentOwnerSend) (*store.QualityAgentSessionMessage, *store.QualityAgentTranscriptMessage, error) {
	normalized := make([]*storepb.QualityAgentAskAnswer, 0, len(answers))
	for _, answer := range answers {
		if answer == nil {
			continue
		}
		normalized = append(normalized, &storepb.QualityAgentAskAnswer{
			Id:       answer.GetId(),
			Selected: append([]string(nil), answer.GetSelected()...),
			Custom:   answer.GetCustom(),
		})
	}
	questions := dataquality.QuestionsOf(ask)
	if len(questions) == 1 {
		for _, answer := range normalized {
			if strings.TrimSpace(answer.GetId()) == "" {
				answer.Id = questions[0].GetId()
			}
		}
	}
	validated, err := dataquality.ValidateAnswers(questions, normalized)
	if err != nil {
		return nil, nil, connectErrorInvalid("%s", err.Error())
	}
	requestsByAsk, err := s.store.ListQualityAgentRequestsByAskIDs(ctx, []int64{ask.ID})
	if err != nil {
		return nil, nil, err
	}
	active := make([]*store.QualityAgentRequestMessage, 0, len(requestsByAsk[ask.ID]))
	requestNames := make([]string, 0, len(requestsByAsk[ask.ID]))
	byRequestName := make(map[string]*store.QualityAgentRequestMessage, len(requestsByAsk[ask.ID]))
	for _, request := range requestsByAsk[ask.ID] {
		if request.Status != store.QualityAgentRequestStatusOpen &&
			request.Status != store.QualityAgentRequestStatusForwarded {
			continue
		}
		name := dataquality.RequestName(request)
		active = append(active, request)
		requestNames = append(requestNames, name)
		byRequestName[name] = request
	}
	// A question's requests decide which answer reaches which subagent. A legacy
	// single question has no subset and covers every active request.
	answersByID := make(map[string]*storepb.QualityAgentAskAnswer, len(validated))
	for _, answer := range validated {
		answersByID[answer.GetId()] = answer
	}
	questionForRequest := make(map[string]*storepb.QualityAgentAskQuestion, len(requestNames))
	answerForRequest := make(map[string]*storepb.QualityAgentAskAnswer, len(requestNames))
	for _, question := range questions {
		answer := answersByID[question.GetId()]
		if answer == nil {
			continue
		}
		names := question.GetRequests()
		if len(names) == 0 {
			names = requestNames
		}
		for _, name := range names {
			if byRequestName[name] == nil {
				// A request that settled between the ask's creation and this answer
				// no longer needs a delivery; the ask's other requests still do.
				continue
			}
			if existing := questionForRequest[name]; existing != nil {
				return nil, nil, connectErrorInvalid("request %q is decided by both question %q and question %q", name, existing.GetId(), question.GetId())
			}
			questionForRequest[name] = question
			answerForRequest[name] = answer
		}
	}
	for _, name := range requestNames {
		if questionForRequest[name] == nil {
			return nil, nil, connectErrorInvalid("no question in the answer decides request %q", name)
		}
	}
	envelope, err := dataquality.BuildAnswerEnvelope(ask, validated, requestNames)
	if err != nil {
		return nil, nil, err
	}
	deliveries := make([]*store.QualityAgentRequestDelivery, 0, len(active))
	for _, request := range active {
		name := dataquality.RequestName(request)
		question := questionForRequest[name]
		answer := answerForRequest[name]
		requestEnvelope, text, buildErr := dataquality.BuildRequestAnswerEnvelope(ask, request, question, answer)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		var subagent *store.QualityAgentSessionMessage
		if request.OriginSessionID != nil {
			subagent, buildErr = s.store.GetQualityAgentSessionByID(ctx, *request.OriginSessionID)
			if buildErr != nil {
				return nil, nil, buildErr
			}
			if subagent != nil && subagent.ArchivedAt != nil {
				subagent = nil
			}
		}
		delivery := &store.QualityAgentRequestDelivery{
			Request:    request,
			Subagent:   subagent,
			Resolution: text,
		}
		if subagent != nil {
			delivery.Message = storepbRequestAnswerMessage(subagent, request, requestEnvelope)
		}
		deliveries = append(deliveries, delivery)
	}
	var conversation *store.QualityAgentSessionMessage
	var message *store.QualityAgentTranscriptMessage
	lockErr := s.store.WithQualityAgentAdvisoryLock(ctx, fmt.Sprintf("dqchat:%d", agent.ID), func() error {
		conversation, err = s.store.EnsureQualityAgentConversation(ctx, workspaceID, agent.ID)
		if err != nil {
			return err
		}
		for _, delivery := range deliveries {
			if delivery != nil && delivery.Message != nil {
				delivery.Message.SenderSessionID = &conversation.ID
			}
		}
		leadMessage := &store.QualityAgentTranscriptMessage{
			Wake:              conversation.WakeCount + 1,
			Role:              storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
			Origin:            input.origin,
			Content:           envelope,
			Intent:            storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
			Audience:          storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
			ReplyTo:           dataquality.AskName(ask),
			RoomMessageID:     input.roomMessageID,
			SenderExternalID:  input.senderExternalID,
			SenderPrincipalID: principalIDPointer(int(input.principalID)),
			IdempotencyKey:    input.key,
		}
		_, message, _, err = s.store.AnswerQualityAgentAskAtomic(ctx, ask.ResourceID, validated,
			input.principalID, leadMessage, deliveries, time.Now().UTC())
		return err
	})
	if lockErr != nil {
		if errors.Is(lockErr, store.ErrQualityAgentBusy) {
			return nil, nil, connect.NewError(connect.CodeAborted,
				errors.New("another message is being sent; retry"))
		}
		switch common.ErrorCode(lockErr) {
		case common.Conflict:
			return nil, nil, connect.NewError(connect.CodeFailedPrecondition, lockErr)
		case common.NotFound:
			return nil, nil, connect.NewError(connect.CodeNotFound, lockErr)
		}
		return nil, nil, lockErr
	}
	_, _ = s.store.AdvanceQualityAgentSessionWake(ctx, conversation.ResourceID, time.Now().UTC())
	return conversation, message, nil
}

func storepbRequestAnswerMessage(subagent *store.QualityAgentSessionMessage, request *store.QualityAgentRequestMessage, content string) *store.QualityAgentTranscriptMessage {
	return &store.QualityAgentTranscriptMessage{
		SessionID:      subagent.ID,
		WorkspaceID:    subagent.WorkspaceID,
		Wake:           subagent.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
		Content:        content,
		SenderName:     "lead",
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
		ReplyTo:        dataquality.RequestName(request),
		IdempotencyKey: fmt.Sprintf("ask-answer:%s", request.ResourceID),
	}
}

// storepbRequestDismissedMessage tells a subagent its request was dismissed. It is a
// notice, not an answer: the request is already closed and nothing will resolve it.
func storepbRequestDismissedMessage(subagent *store.QualityAgentSessionMessage, request *store.QualityAgentRequestMessage, content string) *store.QualityAgentTranscriptMessage {
	return &store.QualityAgentTranscriptMessage{
		SessionID:      subagent.ID,
		WorkspaceID:    subagent.WorkspaceID,
		Wake:           subagent.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_AGENT,
		Content:        content,
		SenderName:     "lead",
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_DISMISS,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_INTERNAL,
		ReplyTo:        dataquality.RequestName(request),
		IdempotencyKey: fmt.Sprintf("ask-dismissed:%s", request.ResourceID),
	}
}

// dismissQualityAgentAsk closes one open ask without pretending it was answered. The
// owner's message, the ask/request states and the subagent notices share one
// transaction, so a dismissal can never tell only half the story.
func (s *DataQualityService) dismissQualityAgentAsk(ctx context.Context, workspaceID string, agent *store.QualityAgentMessage, ask *store.QualityAgentAskMessage, content string, input qualityAgentOwnerSend) (*store.QualityAgentSessionMessage, *store.QualityAgentTranscriptMessage, error) {
	dismissContent, err := dataquality.BuildDismissEnvelope(ask, content)
	if err != nil {
		return nil, nil, err
	}
	requestsByAsk, err := s.store.ListQualityAgentRequestsByAskIDs(ctx, []int64{ask.ID})
	if err != nil {
		return nil, nil, err
	}
	notices := make([]*store.QualityAgentRequestDelivery, 0, len(requestsByAsk[ask.ID]))
	for _, request := range requestsByAsk[ask.ID] {
		if request.Status != store.QualityAgentRequestStatusOpen &&
			request.Status != store.QualityAgentRequestStatusForwarded {
			continue
		}
		requestEnvelope, buildErr := dataquality.BuildRequestDismissedEnvelope(ask, request)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		var subagent *store.QualityAgentSessionMessage
		if request.OriginSessionID != nil {
			subagent, buildErr = s.store.GetQualityAgentSessionByID(ctx, *request.OriginSessionID)
			if buildErr != nil {
				return nil, nil, buildErr
			}
			if subagent != nil && subagent.ArchivedAt != nil {
				subagent = nil
			}
		}
		notice := &store.QualityAgentRequestDelivery{Request: request, Subagent: subagent}
		if subagent != nil {
			notice.Message = storepbRequestDismissedMessage(subagent, request, requestEnvelope)
		}
		notices = append(notices, notice)
	}
	var conversation *store.QualityAgentSessionMessage
	var message *store.QualityAgentTranscriptMessage
	lockErr := s.store.WithQualityAgentAdvisoryLock(ctx, fmt.Sprintf("dqchat:%d", agent.ID), func() error {
		conversation, err = s.store.EnsureQualityAgentConversation(ctx, workspaceID, agent.ID)
		if err != nil {
			return err
		}
		for _, notice := range notices {
			if notice != nil && notice.Message != nil {
				notice.Message.SenderSessionID = &conversation.ID
			}
		}
		leadMessage := &store.QualityAgentTranscriptMessage{
			Wake:              conversation.WakeCount + 1,
			Role:              storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
			Origin:            input.origin,
			Content:           dismissContent,
			Intent:            storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_DISMISS,
			Audience:          storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
			ReplyTo:           dataquality.AskName(ask),
			RoomMessageID:     input.roomMessageID,
			SenderExternalID:  input.senderExternalID,
			SenderPrincipalID: principalIDPointer(int(input.principalID)),
			IdempotencyKey:    input.key,
		}
		_, message, _, err = s.store.DismissQualityAgentAskAtomic(ctx, ask.ResourceID, leadMessage, notices, time.Now().UTC())
		return err
	})
	if lockErr != nil {
		if errors.Is(lockErr, store.ErrQualityAgentBusy) {
			return nil, nil, connect.NewError(connect.CodeAborted,
				errors.New("another message is being sent; retry"))
		}
		switch common.ErrorCode(lockErr) {
		case common.Conflict:
			return nil, nil, connect.NewError(connect.CodeFailedPrecondition, lockErr)
		case common.NotFound:
			return nil, nil, connect.NewError(connect.CodeNotFound, lockErr)
		}
		return nil, nil, lockErr
	}
	_, _ = s.store.AdvanceQualityAgentSessionWake(ctx, conversation.ResourceID, time.Now().UTC())
	return conversation, message, nil
}

// ensureWorkspaceAgentTokenBudget refuses an owner turn before it is stored when
// the workspace's monthly quality-agent token limit is already spent. The wake
// runner enforces the same limit again, so a concurrent turn cannot slip past it.
func (s *DataQualityService) ensureWorkspaceAgentTokenBudget(ctx context.Context, workspaceID string) error {
	settings, err := dataquality.LoadSettings(ctx, s.store)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to load the data quality settings"))
	}
	from, _ := dataquality.AgentTokenBudgetWindowFor(time.Now().UTC(), settings.TimeZoneLocation())
	used, err := s.store.SumQualityAgentWorkspaceTokensSince(ctx, workspaceID, from)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the workspace agent token spend"))
	}
	limit := settings.AgentMonthlyTokenLimit
	if limit <= 0 {
		limit = dataquality.DefaultAgentMonthlyTokenLimit
	}
	if used >= limit {
		return connect.NewError(connect.CodeFailedPrecondition, dataquality.ErrWorkspaceTokenBudgetExhausted)
	}
	return nil
}

// qualityAgentAskForReply resolves the ask an owner's message answers and proves
// it belongs to the same agent. A stale or foreign ask is refused rather than
// silently answering a question the owner was not looking at.
func (s *DataQualityService) qualityAgentAskForReply(ctx context.Context, workspaceID string, agentID int64, name string) (*store.QualityAgentAskMessage, error) {
	resourceID := strings.TrimPrefix(strings.TrimSpace(name), qualityAgentAskPrefix)
	if resourceID == "" || strings.Contains(resourceID, "/") {
		tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, qualityAgentAskPrefix)
		if err != nil {
			return nil, connectErrorInvalid("invalid quality agent ask name")
		}
		if tokens[0] != workspaceID {
			return nil, connectErrorInvalid("the ask belongs to another workspace")
		}
		resourceID = tokens[1]
	}
	ask, err := s.store.GetQualityAgentAskByResourceID(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if ask == nil || ask.AgentID != agentID {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("the ask was not found"))
	}
	return ask, nil
}

// ListQualityAgentConversationMessages reads the front-office conversation. The
// owner and administrators may read. The read model is the same as the work-session
// transcript: an offset page token walks the newest page, after_seq polls what was
// appended since a loaded row, and before_seq scrolls back into older history. The
// older history is anchored on a seq rather than the offset page token because a
// live append must not shift the window a caller is walking; a before_seq page
// therefore carries no next_page_token, and the client keeps asking with the oldest
// loaded seq for as long as the page comes back full.
func (s *DataQualityService) ListQualityAgentConversationMessages(ctx context.Context, req *connect.Request[v1pb.ListQualityAgentConversationMessagesRequest]) (*connect.Response[v1pb.ListQualityAgentConversationMessagesResponse], error) {
	workspaceID, agent, err := s.qualityAgentForRequest(ctx, req.Msg.GetParent(), false)
	if err != nil {
		return nil, err
	}
	conversation, err := s.store.EnsureQualityAgentConversation(ctx, workspaceID, agent.ID)
	if err != nil {
		return nil, err
	}
	afterSeq := req.Msg.GetAfterSeq()
	beforeSeq := req.Msg.GetBeforeSeq()
	if afterSeq < 0 {
		return nil, connectErrorInvalid("after_seq cannot be negative")
	}
	if beforeSeq < 0 {
		return nil, connectErrorInvalid("before_seq cannot be negative")
	}
	if afterSeq > 0 && beforeSeq > 0 {
		return nil, connectErrorInvalid("after_seq and before_seq are mutually exclusive")
	}
	if (afterSeq > 0 || beforeSeq > 0) && req.Msg.GetPageToken() != "" {
		return nil, connectErrorInvalid("page_token cannot be combined with after_seq or before_seq")
	}
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), qualityListMaximum, qualityDefaultPageSize)
	if err != nil {
		return nil, err
	}
	limit := offset.limit + 1
	find := &store.FindQualityAgentTranscriptMessage{
		SessionID:       conversation.ID,
		Limit:           limit,
		FrontOfficeOnly: true,
	}
	switch {
	case beforeSeq > 0:
		// Older history anchored to the oldest loaded seq, so a live append cannot
		// shift the page the caller is walking.
		find.BeforeSeq = beforeSeq
		find.NewestFirst = true
	case afterSeq > 0:
		find.AfterSeq = afterSeq
	default:
		// The newest page: read backwards, then hand the client chronological order.
		find.NewestFirst = true
		find.Offset = offset.offset
	}
	messages, err := s.store.ListQualityAgentTranscriptMessages(ctx, find)
	if err != nil {
		return nil, err
	}
	more := len(messages) > offset.limit
	if more {
		messages = messages[:offset.limit]
	}
	if find.NewestFirst {
		slicesReverse(messages)
	}
	response := &v1pb.ListQualityAgentConversationMessagesResponse{}
	if find.AfterSeq == 0 && find.BeforeSeq == 0 && more {
		nextPageToken, tokenErr := offset.getNextPageToken()
		if tokenErr != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(tokenErr, "failed to marshal next page token"))
		}
		response.NextPageToken = nextPageToken
	}
	// Visibility is owned by the store's FrontOfficeOnly filter: it keeps an owner
	// question (from the product or an external channel) and an owner-audience
	// assistant answer, in SQL, before LIMIT/OFFSET, so a page size counts only rows
	// the owner can see. Scrubbing the call payloads stays here: the model's raw tool
	// arguments are not part of the conversation.
	for _, message := range messages {
		message.ToolCalls = &storepb.QualityToolCallList{}
	}
	visible := messages
	attachments, err := s.qualityAgentMessageAttachments(ctx, visible)
	if err != nil {
		return nil, err
	}
	reports, err := s.qualityAgentMessageReports(ctx, visible)
	if err != nil {
		return nil, err
	}
	for _, message := range visible {
		converted := convertQualityAgentMessageToV1(workspaceID, conversation.ResourceID, message)
		converted.Attachments = convertQualityAgentFilesToV1(workspaceID, attachments[message.ID])
		converted.Reports = convertReportSummariesToV1(workspaceID, reports[message.ID])
		response.QualityAgentConversationMessages = append(response.QualityAgentConversationMessages, converted)
	}
	return connect.NewResponse(response), nil
}

// qualityAgentForRequest resolves the agent named by a parent/name field and
// enforces the access rule. Every agent-scoped RPC starts with this pair; doing
// it in one place keeps a handler from skipping the second step.
func (s *DataQualityService) qualityAgentForRequest(ctx context.Context, name string, requireOwner bool) (string, *store.QualityAgentMessage, error) {
	workspaceID, resourceID, err := s.qualityAgentResourceID(ctx, name)
	if err != nil {
		return "", nil, err
	}
	agent, err := s.qualityAgentConversationAccess(ctx, resourceID, requireOwner)
	if err != nil {
		return "", nil, err
	}
	return workspaceID, agent, nil
}

// qualityAgentConversationAccess loads the agent and enforces the owner/admin
// rule. requireOwner rejects administrators who are not the owner.
func (s *DataQualityService) qualityAgentConversationAccess(ctx context.Context, resourceID string, requireOwner bool) (*store.QualityAgentMessage, error) {
	agent, err := s.store.GetQualityAgentByResourceID(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if agent == nil {
		return nil, connect.NewError(connect.CodeNotFound,
			errors.Errorf("quality agent %q not found", resourceID))
	}
	owner, ownerActive := false, false
	if agent.OwnerPrincipalID != nil {
		if ownerUser, ownerErr := s.store.GetUserByID(ctx, int(*agent.OwnerPrincipalID)); ownerErr == nil &&
			ownerUser != nil && !ownerUser.MemberDeleted {
			ownerActive = true
			owner = int32(currentUserID(ctx)) == *agent.OwnerPrincipalID
		}
	}
	if requireOwner {
		if owner {
			return agent, nil
		}
		// An ownerless agent (the owner was deleted) falls back to the workspace
		// administrators so its escalations are not permanently stuck.
		if !ownerActive {
			admin, adminErr := s.callerIsQualityAgentAdmin(ctx)
			if adminErr == nil && admin {
				return agent, nil
			}
		}
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("only the agent's owner may talk to it"))
	}
	if owner {
		return agent, nil
	}
	admin, err := s.callerIsQualityAgentAdmin(ctx)
	if err != nil {
		return nil, err
	}
	if !admin {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("only the owner or an administrator may read this agent"))
	}
	return agent, nil
}

// qualityAgentConversationName renders the conversation's resource name for an agent
// view; an empty string means no conversation exists yet.
func qualityAgentConversationName(workspaceID string, conversation *store.QualityAgentSessionMessage) string {
	if conversation == nil {
		return ""
	}
	return common.FormatWorkspace(workspaceID) + "/" + qualityAgentSessionPrefix + conversation.ResourceID
}
