package v1

import (
	"context"
	"log/slog"
	"strings"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/component/externalidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// HandleCardAction applies one approval-card decision. The button value carries
// only the approval id and the decision; the operator is resolved through the
// channel's linked identity and must be the current owner (or an ownerless
// administrator). A duplicate click is idempotent and refreshes the card.
func (s *DataQualityService) HandleCardAction(ctx context.Context, channel *store.QualityAgentChannelMessage, action *ch.CardAction) (agentim.EventOutcome, error) {
	if channel == nil || action == nil {
		return agentim.EventOutcome{Ignored: true, Reason: "card action has no channel or body"}, nil
	}
	approvalResourceID, decision, ok := agentim.DecodeQualityAgentActionApprovalCardAction(action.ActionValue)
	if !ok {
		return agentim.EventOutcome{Ignored: true, Reason: "card action value is not an action approval decision"}, nil
	}
	if channel.AgentID <= 0 {
		return agentim.EventOutcome{Ignored: true, Reason: "the channel is not bound to an agent"}, nil
	}
	approval, err := s.store.GetQualityAgentActionApproval(ctx, channel.AgentID, approvalResourceID)
	if err != nil {
		return agentim.EventOutcome{}, err
	}
	if approval == nil {
		return agentim.EventOutcome{Ignored: true, Reason: "the action approval no longer exists"}, nil
	}
	agent, err := s.store.GetQualityAgentByID(ctx, channel.AgentID)
	if err != nil {
		return agentim.EventOutcome{}, err
	}
	if agent == nil {
		return agentim.EventOutcome{Ignored: true, Reason: "the quality agent no longer exists"}, nil
	}
	conversation, err := s.store.GetQualityAgentConversationByID(ctx, approval.ConversationID)
	if err != nil {
		return agentim.EventOutcome{}, err
	}
	if conversation == nil {
		return agentim.EventOutcome{Ignored: true, Reason: "the approval conversation no longer exists"}, nil
	}
	binding, err := s.store.GetQualityAgentLiveConversationBindingByConversation(ctx, conversation.ID)
	if err != nil {
		return agentim.EventOutcome{}, err
	}
	if binding == nil || binding.ChannelID != channel.ID {
		return agentim.EventOutcome{Ignored: true, Reason: "the approval belongs to another channel"}, nil
	}
	resolution, err := s.store.ResolveExternalIdentity(ctx, &store.ExternalResolveInput{
		Channel: channel,
		Sender: externalidentity.Sender{
			Provider:  externalidentity.ProviderFromChannel(channel.Provider),
			Issuer:    channel.TenantKey,
			Subject:   action.Operator.Key.Subject,
			AliasKind: externalidentity.AliasKindOpenID,
			Alias:     action.Operator.ChannelLocalID,
		},
	})
	if err != nil {
		return agentim.EventOutcome{}, err
	}
	if resolution.Status != externalidentity.StatusLinked {
		return agentim.EventOutcome{Ignored: true, Reason: "the operator is not a verified linked product user"}, nil
	}
	operator, err := s.store.GetUserByID(ctx, int(resolution.PrincipalID))
	if err != nil {
		return agentim.EventOutcome{}, err
	}
	if operator == nil || operator.MemberDeleted || operator.Type != storepb.PrincipalType_END_USER {
		return agentim.EventOutcome{Ignored: true, Reason: "the operator's product account is no longer active"}, nil
	}
	allowed, ownerlessAdmin, err := qualityAgentActionApprovalAuthorityFor(ctx, s.store, s.iam, agent, int32(operator.ID), operator)
	if err != nil {
		return agentim.EventOutcome{}, err
	}
	if !allowed {
		return agentim.EventOutcome{Ignored: true, Reason: "only the agent's current owner may decide an action approval"}, nil
	}
	updated, changed, err := s.store.DecideQualityAgentActionApproval(ctx, &store.DecideQualityAgentActionApprovalInput{
		AgentID:             agent.ID,
		ResourceID:          approval.ResourceID,
		Approve:             decision == agentim.CardDecisionApprove,
		DecidedBy:           int32(operator.ID),
		AllowOwnerlessAdmin: ownerlessAdmin,
	})
	if err != nil {
		if common.ErrorCode(err) == common.NotAuthorized || common.ErrorCode(err) == common.Invalid {
			return agentim.EventOutcome{Ignored: true, Reason: err.Error()}, nil
		}
		return agentim.EventOutcome{}, err
	}
	hint := agentim.CardUpdateHint{ChannelID: channel.ID, ChatID: action.ChatID, MessageID: action.MessageID}
	if cardErr := agentim.UpdateQualityAgentActionApprovalCard(ctx, s.store, updated, hint); cardErr != nil {
		slog.Warn("failed to update the action approval card after a card click",
			slog.String("approval", updated.ResourceID), log.WithError(cardErr))
	}
	event := "approved"
	if decision == agentim.CardDecisionDeny {
		event = "denied"
	}
	if changed {
		switch updated.Status {
		case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_APPROVED:
			if decision == agentim.CardDecisionApprove {
				s.metrics.CountAgentActionApproval(metrics.AgentActionApprovalApproved)
			}
		case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_DENIED:
			if decision == agentim.CardDecisionDeny {
				s.metrics.CountAgentActionApproval(metrics.AgentActionApprovalDenied)
			}
		case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXPIRED:
			event = "expired"
			s.metrics.CountAgentActionApproval(metrics.AgentActionApprovalExpired)
		case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED:
			event = "cancelled"
		default:
		}
		auditSource := "im_card"
		if provider := agentim.ChannelProvider(channel.Provider); provider != "" {
			auditSource = strings.ToLower(string(provider)) + "_card"
		}
		recordQualityAgentActionApprovalAudit(ctx, s.store, agent, updated, int32(operator.ID), event, map[string]any{
			"approvedBy":    common.FormatUserUID(operator.ID),
			"channel":       channel.ResourceID,
			"cardMessageId": action.MessageID,
			"source":        auditSource,
		})
	}
	return agentim.EventOutcome{}, nil
}
