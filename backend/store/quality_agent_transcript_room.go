package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// afterQualityAgentTranscriptAppendTx gives an Owner-lane transcript row its
// room representation and queues the outbound copy of an owner-visible message.
// It is called inside the transcript transaction so a row can never commit
// without its room link or outbound row, and a retried append returns before
// this point.
func (*Store) afterQualityAgentTranscriptAppendTx(
	ctx context.Context,
	tx *sql.Tx,
	agentID int64,
	sessionRole int16,
	conversationID sql.NullInt64,
	message *QualityAgentTranscriptMessage,
) error {
	if sessionRole != int16(storepb.QualityAgentSessionRole_QUALITY_AGENT_SESSION_ROLE_LEAD) ||
		!conversationID.Valid {
		return nil
	}
	roomContent := qualityAgentRoomContent(message)
	if message.RoomMessageID == nil && roomContent != "" && qualityAgentRoomEligible(message) {
		var (
			ownerID   sql.NullInt32
			agentName string
			ownerName string
		)
		if err := tx.QueryRowContext(ctx, `
			SELECT a.owner_principal_id, a.display_name, COALESCE(p.name, '')
			FROM quality_agent a
			LEFT JOIN principal p ON p.id = a.owner_principal_id
			WHERE a.id = $1`, agentID).Scan(&ownerID, &agentName, &ownerName); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return errors.Wrap(err, "failed to read the room sender metadata")
		}
		input := &CreateQualityAgentRoomMessageInput{
			WorkspaceID:    message.WorkspaceID,
			ConversationID: conversationID.Int64,
			Content:        roomContent,
			Mentions:       &storepb.QualityAgentRoomMentionList{},
			Source:         "WEB",
		}
		switch message.Role {
		case storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER:
			input.SenderKind = storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER
			attributed := false
			if message.SenderPrincipalID != nil && *message.SenderPrincipalID > 0 {
				value := *message.SenderPrincipalID
				var speakerName string
				switch queryErr := tx.QueryRowContext(ctx,
					`SELECT name FROM principal WHERE id = $1`, value).Scan(&speakerName); {
				case queryErr == nil:
					input.SenderPrincipalID = &value
					input.SenderName = strings.TrimSpace(speakerName)
					attributed = true
				case errors.Is(queryErr, sql.ErrNoRows):
					// Fall back to the owner attribution below.
				default:
					return errors.Wrap(queryErr, "failed to read the transcript speaker")
				}
			}
			if !attributed {
				input.SenderName = ownerName
				if ownerID.Valid && ownerID.Int32 > 0 {
					value := ownerID.Int32
					input.SenderPrincipalID = &value
				}
			}
		case storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE,
			storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_SYSTEM:
			// Runner-written owner notices are product-side system notes: they are
			// not model prose, and the approval card is their Feishu copy.
			input.SenderKind = storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_SYSTEM
			input.SenderName = "System"
		default:
			input.SenderKind = storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT
			input.SenderName = agentName
			if input.SenderName == "" {
				input.SenderName = "Agent"
			}
		}
		room, err := insertQualityAgentRoomMessageTx(ctx, tx, input)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE quality_agent_message SET room_message_id = $2 WHERE id = $1`,
			message.ID, room.ID); err != nil {
			return errors.Wrap(err, "failed to link the transcript row to its room message")
		}
		value := room.ID
		message.RoomMessageID = &value
	}
	if message.RoomMessageID == nil || roomContent == "" || !qualityAgentOutboxEligible(message) {
		return nil
	}
	var (
		bindingID      int64
		channelID      int64
		externalChatID string
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT id, channel_id, external_chat_id
		FROM quality_agent_conversation_binding
		WHERE conversation_id = $1 AND external_chat_type = 1 AND status = 2
		ORDER BY id DESC LIMIT 1`, conversationID.Int64).Scan(&bindingID, &channelID, &externalChatID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return errors.Wrap(err, "failed to read the owner direct-message binding")
	}
	conversationValue := conversationID.Int64
	transcriptValue := message.ID
	roomValue := *message.RoomMessageID
	includeLink := message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT &&
		(len(message.Reports) > 0 || len(message.Attachments) > 0 || message.Reference != "")
	err := insertQualityAgentOutboundTx(ctx, tx, &CreateQualityAgentOutboundMessageInput{
		ConversationID:        &conversationValue,
		TranscriptMessageID:   &transcriptValue,
		RoomMessageID:         &roomValue,
		ChannelID:             channelID,
		ConversationBindingID: &bindingID,
		ExternalChatID:        externalChatID,
		Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT,
		Content:               roomContent,
		IdempotencyKey:        fmt.Sprintf("owner-outbox:%d", message.ID),
		IncludeOwnerLink:      includeLink,
	})
	if err != nil {
		return err
	}
	return enqueueOwnerOutboundFileMessages(ctx, tx, message, conversationID.Int64, channelID, bindingID, externalChatID)
}

// enqueueOwnerOutboundFileMessages queues the downloadable copies of an owner
// message: its published reports first, then the agent files it attaches. Each
// is its own outbox row, so one file's refusal cannot hold back the text or the
// other files, and the row keeps its own retry and failure state. The rows carry
// no room message id: the text rows own the room's external message id.
func enqueueOwnerOutboundFileMessages(
	ctx context.Context,
	tx *sql.Tx,
	message *QualityAgentTranscriptMessage,
	conversationID, channelID, bindingID int64,
	externalChatID string,
) error {
	if len(message.Reports) == 0 && len(message.Attachments) == 0 {
		return nil
	}
	conversationValue := conversationID
	transcriptValue := message.ID
	bindingValue := bindingID
	inputs := make([]*CreateQualityAgentOutboundMessageInput, 0, len(message.Reports)+len(message.Attachments))
	for _, report := range message.Reports {
		if report == nil || strings.TrimSpace(report.ResourceID) == "" {
			return common.Errorf(common.Invalid, "a delivered report needs a resource id")
		}
		inputs = append(inputs, &CreateQualityAgentOutboundMessageInput{
			ConversationID:        &conversationValue,
			TranscriptMessageID:   &transcriptValue,
			ChannelID:             channelID,
			ConversationBindingID: &bindingValue,
			ExternalChatID:        externalChatID,
			Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_REPORT_FILE,
			Content:               report.ResourceID,
			IdempotencyKey:        fmt.Sprintf("owner-outbox:%d:report:%s", message.ID, report.ResourceID),
		})
	}
	for _, file := range message.Attachments {
		if file == nil || strings.TrimSpace(file.ResourceID) == "" {
			return common.Errorf(common.Invalid, "a delivered file needs a resource id")
		}
		inputs = append(inputs, &CreateQualityAgentOutboundMessageInput{
			ConversationID:        &conversationValue,
			TranscriptMessageID:   &transcriptValue,
			ChannelID:             channelID,
			ConversationBindingID: &bindingValue,
			ExternalChatID:        externalChatID,
			Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_FILE,
			Content:               file.ResourceID,
			IdempotencyKey:        fmt.Sprintf("owner-outbox:%d:file:%s", message.ID, file.ResourceID),
		})
	}
	for _, input := range inputs {
		if err := insertQualityAgentOutboundTx(ctx, tx, input); err != nil {
			return err
		}
	}
	return nil
}

// qualityAgentRoomEligible reports which owner-lane rows become room history.
// Owner questions and answers (USER/ASK), owner-visible agent prose
// (ASSISTANT/OWNER), and runner-written owner notices (ENGINE/NOTICE/OWNER)
// are the room; internal prompts, tool rows and subagent traffic are not.
func qualityAgentRoomEligible(message *QualityAgentTranscriptMessage) bool {
	switch message.Role {
	case storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER:
		return message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK
	case storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT:
		return message.Audience == storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER
	case storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE:
		return message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_NOTICE &&
			message.Audience == storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER
	default:
		return false
	}
}

// qualityAgentOutboxEligible reports which room rows are mirrored to the owner's
// Feishu direct message. Feishu-origin messages are excluded: echoing them back
// would duplicate what the owner just sent.
func qualityAgentOutboxEligible(message *QualityAgentTranscriptMessage) bool {
	switch message.Role {
	case storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER:
		return message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK &&
			message.Audience == storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER
	case storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT:
		return message.Audience == storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER
	default:
		return false
	}
}

// qualityAgentRoomContent is the text a room row and its outbound copy carry.
// A report-only or attachment-only assistant row gets a short human sentence
// because the product UI renders the card, not the empty content.
func qualityAgentRoomContent(message *QualityAgentTranscriptMessage) string {
	if content := strings.TrimSpace(message.Content); content != "" {
		if message.Role == storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER &&
			message.Origin == storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK &&
			message.Intent == storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_ANSWER {
			if readable, ok := qualityAgentAnswerRoomText(content); ok {
				return readable
			}
		}
		return message.Content
	}
	if len(message.Reports) > 0 {
		titles := make([]string, 0, len(message.Reports))
		for _, report := range message.Reports {
			if report != nil && strings.TrimSpace(report.Title) != "" {
				titles = append(titles, strings.TrimSpace(report.Title))
			}
		}
		if len(titles) > 0 {
			return "Report ready: " + strings.Join(titles, ", ")
		}
		return "A report is ready in metaxisdata."
	}
	if len(message.Attachments) > 0 {
		return "The agent sent an attachment."
	}
	return ""
}

// qualityAgentAnswerRoomText turns the structured owner answer into readable
// prose for the room mirror and the Feishu outbound copy. The transcript keeps
// the envelope because the product's answer bubble parses it.
func qualityAgentAnswerRoomText(content string) (string, bool) {
	var envelope struct {
		Kind      string `json:"kind"`
		Questions []struct {
			ID       string `json:"id"`
			Header   string `json:"header"`
			Question string `json:"question"`
		} `json:"questions"`
		Answers []struct {
			ID       string   `json:"id"`
			Selected []string `json:"selected"`
			Custom   string   `json:"custom"`
		} `json:"answers"`
	}
	if err := json.Unmarshal([]byte(content), &envelope); err != nil ||
		envelope.Kind != "answer_to_ask" || len(envelope.Questions) == 0 {
		return "", false
	}
	type answerValue struct {
		Selected []string
		Custom   string
	}
	byID := make(map[string]answerValue, len(envelope.Answers))
	for _, answer := range envelope.Answers {
		byID[answer.ID] = answerValue{Selected: answer.Selected, Custom: answer.Custom}
	}
	lines := make([]string, 0, len(envelope.Questions))
	for _, question := range envelope.Questions {
		title := strings.TrimSpace(question.Header)
		if title == "" {
			title = strings.TrimSpace(question.Question)
		}
		value := byID[question.ID]
		values := append([]string(nil), value.Selected...)
		if custom := strings.TrimSpace(value.Custom); custom != "" {
			values = append(values, custom)
		}
		answer := strings.Join(values, "; ")
		if answer == "" {
			answer = "Skipped"
		}
		if title != "" {
			answer = title + ": " + answer
		}
		lines = append(lines, answer)
	}
	if len(lines) == 0 {
		return "", false
	}
	return strings.Join(lines, "\n"), true
}
