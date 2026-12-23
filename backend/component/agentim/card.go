package agentim

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// CardActionKindActionApproval is the action kind embedded in an approval
	// card button value. The value carries only the approval id and the decision;
	// no business parameter is ever taken from the callback.
	CardActionKindActionApproval = "quality_agent_action_approval"
	CardDecisionApprove          = "approve"
	CardDecisionDeny             = "deny"
)

// CardUpdateHint is the delivery context a card callback already knows: the
// message and chat the card lives in, and the channel it arrived through.
type CardUpdateHint struct {
	ChannelID int64
	ChatID    string
	MessageID string
}

// CardActionHandler handles one parsed card callback. It returns Ignored for a
// callback that is permanent and needs no retry.
type CardActionHandler interface {
	HandleCardAction(ctx context.Context, channel *store.QualityAgentChannelMessage, action *ch.CardAction) (EventOutcome, error)
}

// DecodeQualityAgentActionApprovalCardAction validates the button value. Only
// the approval resource id and the decision are accepted; extra or wrong fields
// make the callback invalid, not a partial instruction.
func DecodeQualityAgentActionApprovalCardAction(value map[string]any) (approvalResourceID, decision string, ok bool) {
	if len(value) != 3 {
		return "", "", false
	}
	kind, kindOK := value["kind"].(string)
	approval, approvalOK := value["approval"].(string)
	decision, decisionOK := value["decision"].(string)
	if !kindOK || !approvalOK || !decisionOK {
		return "", "", false
	}
	if kind != CardActionKindActionApproval || strings.TrimSpace(approval) == "" {
		return "", "", false
	}
	decision = strings.ToLower(strings.TrimSpace(decision))
	if decision != CardDecisionApprove && decision != CardDecisionDeny {
		return "", "", false
	}
	return strings.TrimSpace(approval), decision, true
}

// QualityAgentActionApprovalCard renders the owner DM card for one approval.
// Buttons exist only while the approval is PENDING. The card carries no
// business parameters: each button value names the approval and the decision.
// The persisted content is the neutral ch.CardSpec JSON; the adapter
// renders it for its provider.
func QualityAgentActionApprovalCard(approval *store.QualityAgentActionApprovalMessage, decidedByName, cardURL string) string {
	content, err := encodeCardSpec(QualityAgentActionApprovalCardSpec(approval, decidedByName, cardURL))
	if err != nil {
		return "{}"
	}
	return content
}

// QualityAgentActionApprovalCardSpec builds the provider-neutral approval card.
func QualityAgentActionApprovalCardSpec(approval *store.QualityAgentActionApprovalMessage, decidedByName, cardURL string) ch.CardSpec {
	if approval == nil {
		return ch.CardSpec{}
	}
	title, tone := actionApprovalCardHeader(approval.Status)
	lines := make([]string, 0, 12)
	if summary := strings.TrimSpace(approval.Summary); summary != "" {
		lines = append(lines, summary)
	}
	if risk := strings.TrimSpace(approval.Risk); risk != "" {
		lines = append(lines, "Risk: "+risk)
	}
	if plan := approval.Plan; plan != nil {
		if target := strings.TrimSpace(plan.GetTargetDisplay()); target != "" {
			lines = append(lines, "Target: "+target)
		}
		if check := actionApprovalCheckLabel(plan); check != "" {
			lines = append(lines, "Check: "+check)
		}
		if plan.GetField() != "" {
			lines = append(lines, fmt.Sprintf("Change: %s %s -> %s", plan.GetField(), valueOrNone(plan.GetCurrentValue()), valueOrNone(plan.GetProposedValue())))
		} else if plan.GetCurrentValue() != "" || plan.GetProposedValue() != "" {
			lines = append(lines, fmt.Sprintf("Change: %s -> %s", valueOrNone(plan.GetCurrentValue()), valueOrNone(plan.GetProposedValue())))
		}
		if len(plan.GetDrafts()) > 0 {
			titles := make([]string, 0, len(plan.GetDrafts()))
			for _, draft := range plan.GetDrafts() {
				if draft == nil {
					continue
				}
				name := strings.TrimSpace(draft.GetTitle())
				if name == "" {
					name = draft.GetId()
				}
				titles = append(titles, name)
			}
			if len(titles) > 0 {
				lines = append(lines, "Drafts: "+strings.Join(titles, ", "))
			}
		}
	}
	requester := strings.TrimSpace(approval.RequesterName)
	if requester == "" {
		requester = "A group member"
	}
	lines = append(lines, fmt.Sprintf("Requested by %s.", requester))
	if approval.Status == storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING {
		lines = append(lines, "Expires: "+approval.ExpiresAt.UTC().Format(time.RFC3339))
	}
	if approval.DecidedAt != nil {
		actor := strings.TrimSpace(decidedByName)
		if actor == "" {
			actor = "the agent owner"
		}
		lines = append(lines, fmt.Sprintf("Decided by %s at %s.", actor, approval.DecidedAt.UTC().Format(time.RFC3339)))
	}
	if approval.ExecutionResult != nil && strings.TrimSpace(approval.ExecutionResult.GetSummary()) != "" {
		lines = append(lines, "Result: "+approval.ExecutionResult.GetSummary())
	}
	if reason := strings.TrimSpace(approval.StatusReason); reason != "" && approval.Status != storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING {
		lines = append(lines, "Status: "+reason)
	}
	if errText := strings.TrimSpace(approval.Error); errText != "" {
		lines = append(lines, "Reason: "+errText)
	}
	spec := ch.CardSpec{Title: title, Tone: tone, Lines: lines}
	if cardURL != "" {
		spec.Link = &ch.CardLink{Text: "Open in metaxisdata", URL: cardURL}
	}
	if approval.Status == storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING {
		spec.Buttons = []ch.CardButton{
			{
				Label: "Approve",
				Style: ch.CardButtonPrimary,
				Payload: map[string]any{
					"kind":     CardActionKindActionApproval,
					"approval": approval.ResourceID,
					"decision": CardDecisionApprove,
				},
			},
			{
				Label: "Deny",
				Style: ch.CardButtonDanger,
				Payload: map[string]any{
					"kind":     CardActionKindActionApproval,
					"approval": approval.ResourceID,
					"decision": CardDecisionDeny,
				},
			},
		}
	}
	return spec
}

func actionApprovalCardHeader(status storepb.QualityAgentActionApprovalStatus) (string, ch.CardTone) {
	switch status {
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING:
		return "Action approval needed", ch.CardToneWarning
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_APPROVED,
		storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTING:
		return "Action approved; executing", ch.CardToneInfo
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED:
		return "Action executed", ch.CardToneSuccess
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_DENIED:
		return "Action denied", ch.CardToneDanger
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED:
		return "Action failed", ch.CardToneDanger
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE:
		return "Action is stale", ch.CardToneDanger
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXPIRED:
		return "Action approval expired", ch.CardToneNeutral
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED:
		return "Action approval cancelled", ch.CardToneNeutral
	case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_UNSPECIFIED:
		return "Action approval", ch.CardToneNeutral
	default:
		return "Action approval", ch.CardToneNeutral
	}
}

// encodeCardSpec serializes the neutral card the outbox stores and the adapter
// renders.
func encodeCardSpec(spec ch.CardSpec) (string, error) {
	encoded, err := json.Marshal(spec)
	if err != nil {
		return "", errors.Wrap(err, "failed to encode the card spec")
	}
	return string(encoded), nil
}

// decodeOutboundCardSpec reads a queued CARD or CARD_UPDATE row. New rows carry
// ch.CardSpec JSON; pre-upgrade rows carry the old Feishu interactive-card
// JSON and are converted on read so an in-flight card is not lost across the
// upgrade.
func decodeOutboundCardSpec(content string) (ch.CardSpec, error) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return ch.CardSpec{}, errors.New("the card content is empty")
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &probe); err != nil {
		return ch.CardSpec{}, errors.Wrap(err, "the card content is not JSON")
	}
	if _, legacy := probe["header"]; legacy {
		return decodeLegacyFeishuCard(trimmed)
	}
	if _, legacy := probe["elements"]; legacy {
		return decodeLegacyFeishuCard(trimmed)
	}
	if _, ok := probe["Title"]; !ok {
		return ch.CardSpec{}, errors.New("the card content is neither a neutral card spec nor a legacy card")
	}
	var spec ch.CardSpec
	if err := json.Unmarshal([]byte(trimmed), &spec); err != nil {
		return ch.CardSpec{}, errors.Wrap(err, "failed to decode the card spec")
	}
	return spec, nil
}

// decodeLegacyFeishuCard converts a pre-upgrade Feishu interactive-card row to
// the neutral card. Only the shapes this product rendered are preserved
// (header title/template, a div body, a markdown link and an action row of
// buttons); other Feishu elements and styling are dropped, which is the
// documented residual limitation for in-flight rows across the upgrade.
func decodeLegacyFeishuCard(content string) (ch.CardSpec, error) {
	var card struct {
		Header struct {
			Title struct {
				Content string `json:"content"`
			} `json:"title"`
			Template string `json:"template"`
		} `json:"header"`
		Elements []map[string]any `json:"elements"`
	}
	if err := json.Unmarshal([]byte(content), &card); err != nil {
		return ch.CardSpec{}, errors.Wrap(err, "failed to decode the legacy card")
	}
	spec := ch.CardSpec{
		Title: strings.TrimSpace(card.Header.Title.Content),
		Tone:  legacyCardTone(card.Header.Template),
	}
	for _, element := range card.Elements {
		tag, ok := element["tag"].(string)
		if !ok {
			continue
		}
		switch tag {
		case "div":
			text, ok := element["text"].(map[string]any)
			if !ok {
				continue
			}
			if body, ok := text["content"].(string); ok && body != "" {
				spec.Lines = append(spec.Lines, strings.Split(body, "\n")...)
			}
		case "markdown":
			markdown, ok := element["content"].(string)
			if !ok || markdown == "" {
				continue
			}
			if label, target, ok := parseMarkdownLink(markdown); ok {
				spec.Link = &ch.CardLink{Text: label, URL: target}
			} else if trimmed := strings.TrimSpace(markdown); trimmed != "" {
				spec.Lines = append(spec.Lines, trimmed)
			}
		case "action":
			actions, ok := element["actions"].([]any)
			if !ok {
				continue
			}
			for _, raw := range actions {
				action, ok := raw.(map[string]any)
				if !ok || action == nil {
					continue
				}
				actionTag, ok := action["tag"].(string)
				if !ok || actionTag != "button" {
					continue
				}
				label := ""
				if text, ok := action["text"].(map[string]any); ok {
					if content, ok := text["content"].(string); ok {
						label = content
					}
				}
				style := ch.CardButtonDefault
				if buttonType, ok := action["type"].(string); ok {
					switch buttonType {
					case "primary":
						style = ch.CardButtonPrimary
					case "danger":
						style = ch.CardButtonDanger
					default:
					}
				}
				var payload map[string]any
				if value, ok := action["value"].(map[string]any); ok {
					payload = value
				}
				spec.Buttons = append(spec.Buttons, ch.CardButton{Label: label, Style: style, Payload: payload})
			}
		default:
		}
	}
	if spec.Title == "" && len(spec.Lines) == 0 && spec.Link == nil && len(spec.Buttons) == 0 {
		return ch.CardSpec{}, errors.New("the legacy card carried no renderable content")
	}
	return spec, nil
}

func legacyCardTone(template string) ch.CardTone {
	switch template {
	case "blue":
		return ch.CardToneInfo
	case "green":
		return ch.CardToneSuccess
	case "orange":
		return ch.CardToneWarning
	case "red":
		return ch.CardToneDanger
	case "grey":
		return ch.CardToneNeutral
	default:
		return ch.CardToneNeutral
	}
}

func parseMarkdownLink(markdown string) (label, target string, ok bool) {
	trimmed := strings.TrimSpace(markdown)
	if !strings.HasPrefix(trimmed, "[") || !strings.HasSuffix(trimmed, ")") {
		return "", "", false
	}
	sep := strings.Index(trimmed, "](")
	if sep <= 1 {
		return "", "", false
	}
	return trimmed[1:sep], trimmed[sep+2 : len(trimmed)-1], true
}

func actionApprovalCheckLabel(plan *storepb.QualityAgentActionPlan) string {
	if plan == nil {
		return ""
	}
	title := strings.TrimSpace(plan.GetCheckTitle())
	number := plan.GetCheckNumber()
	switch {
	case title != "" && number > 0:
		return fmt.Sprintf("%s (#%d)", title, number)
	case title != "":
		return title
	case number > 0:
		return fmt.Sprintf("#%d", number)
	default:
		return strings.TrimSpace(plan.GetCheck())
	}
}

func valueOrNone(value string) string {
	if strings.TrimSpace(value) == "" {
		return "(empty)"
	}
	return value
}

// EnqueueQualityAgentActionApprovalCard queues the approval card to the current
// owner's provider direct message when one is linked and bound. No owner DM
// binding means no card: the product notification and approval list remain the
// authority.
func EnqueueQualityAgentActionApprovalCard(ctx context.Context, stores *store.Store, approval *store.QualityAgentActionApprovalMessage) error {
	if stores == nil || approval == nil {
		return nil
	}
	ownerConversation, err := stores.EnsureOwnerConversation(ctx, approval.WorkspaceID, approval.AgentID)
	if err != nil {
		return errors.Wrap(err, "failed to read the owner conversation")
	}
	binding, err := stores.GetQualityAgentActiveP2PBinding(ctx, ownerConversation.ID)
	if err != nil {
		return errors.Wrap(err, "failed to read the owner direct-message binding")
	}
	if binding == nil {
		return nil
	}
	cardURL := qualityAgentActionApprovalURL(ctx, stores, approval)
	content := QualityAgentActionApprovalCard(approval, "", cardURL)
	conversationID := ownerConversation.ID
	bindingID := binding.ID
	_, err = stores.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ConversationID:        &conversationID,
		ConversationBindingID: &bindingID,
		ChannelID:             binding.ChannelID,
		ExternalChatID:        binding.ExternalChatID,
		Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD,
		Content:               content,
		IdempotencyKey:        "approval-card:" + approval.ResourceID,
	})
	if err != nil {
		return errors.Wrap(err, "failed to queue the action approval card")
	}
	return nil
}

const approvalCardUpdateKeyPrefix = "approval-card-update:"

// approvalCardUpdateKey identifies one card refresh for an approval revision. The
// outbox uses the revision to discard a refresh that a newer transition overtook.
func approvalCardUpdateKey(resourceID string, status storepb.QualityAgentActionApprovalStatus, revision int32) string {
	return fmt.Sprintf("%s%s:%d:%d", approvalCardUpdateKeyPrefix, resourceID, status, revision)
}

// approvalCardUpdateTarget recovers the approval and revision from a card update's
// idempotency key. A key outside this format is not a guard failure: the row keeps
// the ordinary delivery path.
func approvalCardUpdateTarget(key string) (resourceID string, revision int32, ok bool) {
	rest, ok := strings.CutPrefix(key, approvalCardUpdateKeyPrefix)
	if !ok {
		return "", 0, false
	}
	revisionSep := strings.LastIndexByte(rest, ':')
	if revisionSep <= 0 {
		return "", 0, false
	}
	parsedRevision, err := strconv.ParseInt(rest[revisionSep+1:], 10, 32)
	if err != nil || parsedRevision <= 0 {
		return "", 0, false
	}
	statusSep := strings.LastIndexByte(rest[:revisionSep], ':')
	if statusSep <= 0 {
		return "", 0, false
	}
	parsedStatus, err := strconv.ParseInt(rest[statusSep+1:revisionSep], 10, 32)
	if err != nil || parsedStatus <= 0 {
		return "", 0, false
	}
	resourceID = rest[:statusSep]
	if resourceID == "" {
		return "", 0, false
	}
	return resourceID, int32(parsedRevision), true
}

// UpdateQualityAgentActionApprovalCard refreshes the owner card after a decision
// or an execution. The callback hint lets a card click update the exact card;
// otherwise the original card row is looked up and updated (or, when it was
// still queued, its content is replaced before sending).
func UpdateQualityAgentActionApprovalCard(ctx context.Context, stores *store.Store, approval *store.QualityAgentActionApprovalMessage, hint CardUpdateHint) error {
	if stores == nil || approval == nil {
		return nil
	}
	// A decision handler or the executor can call this with a snapshot that a
	// faster concurrent transition already overtook. Re-read the row so an older
	// state cannot replace a newer card.
	if current, err := stores.GetQualityAgentActionApproval(ctx, approval.AgentID, approval.ResourceID); err == nil && current != nil && current.Revision > approval.Revision {
		approval = current
	}
	decidedByName := ""
	if approval.DecidedBy != nil {
		if user, err := stores.GetUserByID(ctx, int(*approval.DecidedBy)); err == nil && user != nil {
			decidedByName = user.Name
		}
	}
	cardURL := qualityAgentActionApprovalURL(ctx, stores, approval)
	content := QualityAgentActionApprovalCard(approval, decidedByName, cardURL)
	updateKey := approvalCardUpdateKey(approval.ResourceID, approval.Status, approval.Revision)
	if hint.MessageID != "" && hint.ChatID != "" {
		channelID := hint.ChannelID
		var bindingID *int64
		var conversationID *int64
		if ownerConversation, err := stores.EnsureOwnerConversation(ctx, approval.WorkspaceID, approval.AgentID); err == nil {
			value := ownerConversation.ID
			conversationID = &value
			if binding, bindErr := stores.GetQualityAgentActiveP2PBinding(ctx, ownerConversation.ID); bindErr == nil && binding != nil && (channelID == 0 || binding.ChannelID == channelID) {
				bindingValue := binding.ID
				bindingID = &bindingValue
				channelID = binding.ChannelID
			}
		}
		if channelID != 0 {
			_, err := stores.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
				ConversationID:        conversationID,
				ConversationBindingID: bindingID,
				ChannelID:             channelID,
				ExternalChatID:        hint.ChatID,
				ReplyToExternalID:     hint.MessageID,
				Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD_UPDATE,
				Content:               content,
				IdempotencyKey:        updateKey,
			})
			if err != nil {
				return errors.Wrap(err, "failed to queue the action approval card update")
			}
			return nil
		}
	}
	rows, err := stores.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "approval-card:"+approval.ResourceID)
	if err != nil {
		return errors.Wrap(err, "failed to read the action approval card")
	}
	if len(rows) == 0 {
		return nil
	}
	cardRow := rows[0]
	switch cardRow.State {
	case storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT:
		if strings.TrimSpace(cardRow.ExternalMessageID) == "" {
			return nil
		}
		_, err := stores.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
			ConversationID:        cardRow.ConversationID,
			ConversationBindingID: cardRow.ConversationBindingID,
			ChannelID:             cardRow.ChannelID,
			ExternalChatID:        cardRow.ExternalChatID,
			ReplyToExternalID:     cardRow.ExternalMessageID,
			Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD_UPDATE,
			Content:               content,
			IdempotencyKey:        updateKey,
		})
		if err != nil {
			return errors.Wrap(err, "failed to queue the action approval card update")
		}
		return nil
	case storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_PENDING:
		updated, updateErr := stores.UpdatePendingQualityAgentOutboundContent(ctx, cardRow.ID, content)
		if updateErr != nil {
			return updateErr
		}
		if updated {
			return nil
		}
		// The row raced into SENDING: fall through to a fresh decided card.
	default:
	}
	// The original card was already claimed or failed. A fresh card with the
	// decision key guarantees the owner sees the outcome instead of a stale card.
	return enqueueDecidedActionApprovalCard(ctx, stores, approval, content)
}

func enqueueDecidedActionApprovalCard(ctx context.Context, stores *store.Store, approval *store.QualityAgentActionApprovalMessage, content string) error {
	ownerConversation, err := stores.EnsureOwnerConversation(ctx, approval.WorkspaceID, approval.AgentID)
	if err != nil {
		return errors.Wrap(err, "failed to read the owner conversation")
	}
	binding, err := stores.GetQualityAgentActiveP2PBinding(ctx, ownerConversation.ID)
	if err != nil {
		return errors.Wrap(err, "failed to read the owner direct-message binding")
	}
	if binding == nil {
		return nil
	}
	conversationID := ownerConversation.ID
	bindingID := binding.ID
	_, err = stores.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ConversationID:        &conversationID,
		ConversationBindingID: &bindingID,
		ChannelID:             binding.ChannelID,
		ExternalChatID:        binding.ExternalChatID,
		Kind:                  storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD,
		Content:               content,
		IdempotencyKey:        fmt.Sprintf("approval-card-decided:%s:%d:%d", approval.ResourceID, approval.Status, approval.Revision),
	})
	if err != nil {
		return errors.Wrap(err, "failed to queue the decided action approval card")
	}
	return nil
}

func qualityAgentActionApprovalURL(ctx context.Context, stores *store.Store, approval *store.QualityAgentActionApprovalMessage) string {
	agent, err := stores.GetQualityAgentByID(ctx, approval.AgentID)
	if err != nil || agent == nil {
		return ""
	}
	setting, err := stores.GetWorkspaceGeneralSetting(ctx)
	if err != nil || setting == nil {
		return ""
	}
	base := strings.TrimRight(strings.TrimSpace(setting.GetExternalUrl()), "/")
	if base == "" {
		return ""
	}
	return base + "/data-quality/agents/" + approval.WorkspaceID + "/" + agent.ResourceID + "/approvals/" + approval.ResourceID
}
