package notification

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// ReportMessage builds the in-app envelope of one report activity. It is a
// doorbell: the report page and its comment threads are the durable state.
func ReportMessage(kind storepb.ReportNotificationKind, detail *storepb.ReportDetail) *storepb.Notification {
	if detail == nil {
		detail = &storepb.ReportDetail{}
	}
	detail.Kind = kind
	return &storepb.Notification{
		Type:     storepb.NotificationType_NOTIFICATION_TYPE_REPORT,
		Severity: storepb.NotificationSeverity_NOTIFICATION_SEVERITY_INFO,
		Detail:   &storepb.Notification_Report{Report: boundReportDetail(detail)},
	}
}

// SendReport delivers one report notification to one recipient. The message is
// suppressed when its dedupe key was already used, so a retried request or a
// re-resolved thread does not ring twice.
func (s *Service) SendReport(ctx context.Context, recipientID int32, dedupeKey string, message *storepb.Notification) error {
	if recipientID <= 0 {
		return errors.New("a report notification needs a recipient")
	}
	if message == nil {
		return errors.New("a report notification is required")
	}
	message.RecipientId = recipientID
	message.DedupeKey = dedupeKey
	return s.Send(ctx, message)
}

// boundReportDetail bounds every free-text field before it enters a permanently
// kept inbox row.
func boundReportDetail(detail *storepb.ReportDetail) *storepb.ReportDetail {
	return &storepb.ReportDetail{
		Kind:             detail.GetKind(),
		Report:           strings.TrimSpace(detail.GetReport()),
		ReportTitle:      truncateField(detail.GetReportTitle(), 200),
		ActorDisplayName: truncateField(detail.GetActorDisplayName(), 200),
		Comment:          strings.TrimSpace(detail.GetComment()),
		QuotedText:       truncateField(detail.GetQuotedText(), 500),
		Resolved:         detail.GetResolved(),
	}
}

// truncateField bounds a display string by bytes and repairs a cut rune.
func truncateField(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) <= limit {
		return value
	}
	cut := value[:limit]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut
}
