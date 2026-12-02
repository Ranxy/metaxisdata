package notification

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// A report notification is typed and carries a bounded, display-only detail: the
// inbox row is kept forever, so no unbounded prose enters it.
func TestReportMessageIsTypedAndBounded(t *testing.T) {
	t.Parallel()

	message := ReportMessage(storepb.ReportNotificationKind_REPORT_NOTIFICATION_KIND_COMMENTED, &storepb.ReportDetail{
		Report:           "workspaces/ws/reports/r1",
		ReportTitle:      "Weekly quality",
		ActorDisplayName: "Ada",
		Comment:          "workspaces/ws/reports/r1/comments/c1",
		QuotedText:       strings.Repeat("q", 600),
	})
	require.Equal(t, storepb.NotificationType_NOTIFICATION_TYPE_REPORT, message.GetType())
	require.Equal(t, storepb.NotificationSeverity_NOTIFICATION_SEVERITY_INFO, message.GetSeverity())
	detail := message.GetReport()
	require.NotNil(t, detail)
	require.Equal(t, storepb.ReportNotificationKind_REPORT_NOTIFICATION_KIND_COMMENTED, detail.GetKind())
	require.Equal(t, "Weekly quality", detail.GetReportTitle())
	require.Len(t, detail.GetQuotedText(), 500)
}

// The sender refuses a message with no audience instead of writing a row nobody
// can read.
func TestSendReportNeedsARecipientAndAMessage(t *testing.T) {
	t.Parallel()

	var service Service
	require.Error(t, service.SendReport(t.Context(), 0, "k", ReportMessage(
		storepb.ReportNotificationKind_REPORT_NOTIFICATION_KIND_SHARED, &storepb.ReportDetail{})))
	require.Error(t, service.SendReport(t.Context(), 7, "k", nil))
}

// Resolving and reopening are distinct notifications; the shared builder keeps
// the kind the caller chose.
func TestReportMessageKeepsTheChosenKind(t *testing.T) {
	t.Parallel()

	for _, kind := range []storepb.ReportNotificationKind{
		storepb.ReportNotificationKind_REPORT_NOTIFICATION_KIND_SHARED,
		storepb.ReportNotificationKind_REPORT_NOTIFICATION_KIND_COMMENTED,
		storepb.ReportNotificationKind_REPORT_NOTIFICATION_KIND_REPLIED,
		storepb.ReportNotificationKind_REPORT_NOTIFICATION_KIND_RESOLVED,
	} {
		message := ReportMessage(kind, &storepb.ReportDetail{Resolved: true})
		require.Equal(t, kind, message.GetReport().GetKind())
		require.True(t, message.GetReport().GetResolved())
	}
}
