package v1

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/report"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestReportViewerAndSourceMappings(t *testing.T) {
	t.Parallel()

	require.Equal(t, v1pb.ReportViewer_REPORT_VIEWER_MARKDOWN, reportViewerToV1(report.ViewerMarkdown))
	require.Equal(t, v1pb.ReportViewer_REPORT_VIEWER_HTML, reportViewerToV1(report.ViewerHTML))
	require.Equal(t, v1pb.ReportViewer_REPORT_VIEWER_DOWNLOAD, reportViewerToV1(report.ViewerDownload))
	require.Equal(t, v1pb.ReportViewer_REPORT_VIEWER_DOWNLOAD, reportViewerToV1(report.Viewer(99)))

	require.Equal(t, v1pb.ReportSource_REPORT_SOURCE_AGENT, reportSourceToV1(store.ReportSourceAgent))
	require.Equal(t, v1pb.ReportSource_REPORT_SOURCE_SYSTEM, reportSourceToV1(store.ReportSourceSystem))
	require.Equal(t, v1pb.ReportSource_REPORT_SOURCE_USER, reportSourceToV1(store.ReportSourceUser))
	require.Equal(t, v1pb.ReportSource_REPORT_SOURCE_UNSPECIFIED, reportSourceToV1("OTHER"))
}

// The conversation card is metadata-only: it must not expose the bytes or an
// owner directory read.
func TestConvertReportSummariesKeepsTheCardFields(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	out := convertReportSummariesToV1("ws", []*store.ReportMessage{{
		ResourceID: "abc", Title: "Weekly", Summary: "summary", ContentType: "text/markdown",
		SizeBytes: 123, SHA256: []byte{0xab, 0xcd}, Source: store.ReportSourceAgent, CreatedAt: created,
	}})
	require.Len(t, out, 1)
	require.Equal(t, "workspaces/ws/reports/abc", out[0].GetName())
	require.Equal(t, "Weekly", out[0].GetTitle())
	require.Equal(t, "text/markdown", out[0].GetFormat().GetContentType())
	require.Equal(t, v1pb.ReportViewer_REPORT_VIEWER_MARKDOWN, out[0].GetFormat().GetViewer())
	require.Equal(t, int64(123), out[0].GetSizeBytes())
	require.Equal(t, "abcd", out[0].GetSha256())
	require.True(t, out[0].GetCreateTime().AsTime().Equal(created))
}
