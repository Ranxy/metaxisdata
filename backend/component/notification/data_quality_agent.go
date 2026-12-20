package notification

import (
	"context"
	"strings"

	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// QualityAgentAskMessage builds the in-app envelope of one owner-facing question.
func QualityAgentAskMessage(severity storepb.NotificationSeverity, detail *storepb.QualityAgentAskDetail) *storepb.Notification {
	return &storepb.Notification{
		Type:     storepb.NotificationType_NOTIFICATION_TYPE_DATA_QUALITY_AGENT,
		Severity: severity,
		Detail:   &storepb.Notification_QualityAgentAsk{QualityAgentAsk: boundQualityAgentAskDetail(detail)},
	}
}

// SendQualityAgentAsk writes the owner's inbox row for a new ask. The ask row is the
// durable to-do; this notification is only the doorbell, sent once at creation.
func (s *Service) SendQualityAgentAsk(ctx context.Context, ownerID int32, dedupeKey string, detail *storepb.QualityAgentAskDetail) error {
	if ownerID <= 0 {
		return errors.New("a quality agent owner is required")
	}
	if detail == nil {
		return errors.New("a quality agent ask detail is required")
	}
	message := QualityAgentAskMessage(storepb.NotificationSeverity_NOTIFICATION_SEVERITY_WARNING, detail)
	message.RecipientId = ownerID
	message.DedupeKey = dedupeKey
	return s.Send(ctx, message)
}

// SendQualityAgentAskToAdmins delivers an ask when the agent has no owner.
func (s *Service) SendQualityAgentAskToAdmins(ctx context.Context, dedupeKey string, detail *storepb.QualityAgentAskDetail) error {
	if detail == nil {
		return errors.New("a quality agent ask detail is required")
	}
	message := QualityAgentAskMessage(storepb.NotificationSeverity_NOTIFICATION_SEVERITY_WARNING, detail)
	message.DedupeKey = dedupeKey
	return s.SendToWorkspaceAdmins(ctx, message)
}

// SendQualityAgentOwnership tells a member that an agent was transferred to
// them. It is an in-app notice; the agent's own owner conversation is the
// outbound path, so no notification channel subscribes to this type.
func (s *Service) SendQualityAgentOwnership(ctx context.Context, newOwnerID int32, detail *storepb.QualityAgentOwnershipDetail) error {
	if newOwnerID <= 0 || detail == nil {
		return errors.New("a new owner and an ownership detail are required")
	}
	message := &storepb.Notification{
		Type:        storepb.NotificationType_NOTIFICATION_TYPE_QUALITY_AGENT_OWNERSHIP,
		Severity:    storepb.NotificationSeverity_NOTIFICATION_SEVERITY_INFO,
		RecipientId: newOwnerID,
		Detail: &storepb.Notification_QualityAgentOwnership{
			QualityAgentOwnership: &storepb.QualityAgentOwnershipDetail{
				Agent:             strings.TrimSpace(detail.GetAgent()),
				AgentName:         truncateBytes(detail.GetAgentName()),
				PreviousOwnerName: truncateBytes(detail.GetPreviousOwnerName()),
				NewOwnerName:      truncateBytes(detail.GetNewOwnerName()),
			},
		},
	}
	return s.Send(ctx, message)
}

func boundQualityAgentAskDetail(detail *storepb.QualityAgentAskDetail) *storepb.QualityAgentAskDetail {
	if detail == nil {
		return nil
	}
	return &storepb.QualityAgentAskDetail{
		Agent:        strings.TrimSpace(detail.GetAgent()),
		Ask:          strings.TrimSpace(detail.GetAsk()),
		Kind:         detail.GetKind(),
		Title:        truncateBytes(detail.GetTitle()),
		Question:     truncateBytes(detail.GetQuestion()),
		RequestCount: detail.GetRequestCount(),
		Targets:      detail.GetTargets(),
		Options:      detail.GetOptions(),
	}
}
