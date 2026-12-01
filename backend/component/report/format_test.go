package report

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestFormatRegistryResolvesExtensionsAndContentTypes(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		ext         string
		contentType string
		viewer      Viewer
	}{
		{ext: ".md", contentType: "text/markdown", viewer: ViewerMarkdown},
		{ext: ".markdown", contentType: "text/markdown", viewer: ViewerMarkdown},
		{ext: ".html", contentType: "text/html", viewer: ViewerHTML},
		{ext: ".htm", contentType: "text/html", viewer: ViewerHTML},
	} {
		t.Run(testCase.ext, func(t *testing.T) {
			t.Parallel()
			format, ok := FormatForExtension(testCase.ext)
			require.True(t, ok)
			require.Equal(t, testCase.contentType, format.ContentType)
			require.Equal(t, testCase.viewer, format.Viewer)
		})
	}
	_, ok := FormatForExtension(".pdf")
	require.False(t, ok)
}

func TestUnregisteredContentTypeIsRejectedWithTheSupportedList(t *testing.T) {
	t.Parallel()

	_, ok := FormatForContentType("application/pdf")
	require.False(t, ok)
	require.Equal(t, []string{"text/html", "text/markdown"}, SupportedContentTypes())
}

func TestAgentReportCapDoesNotRaiseTheFormatCeiling(t *testing.T) {
	t.Parallel()

	markdown, ok := FormatForContentType("text/markdown")
	require.True(t, ok)
	require.LessOrEqual(t, AgentReportMaxBytes, markdown.MaxBytes)
	html, ok := FormatForContentType("text/html")
	require.True(t, ok)
	require.LessOrEqual(t, AgentReportMaxBytes, html.MaxBytes)
}

func TestCanViewIsOwnerOrAdministratorAndRequiresAReadyLiveReport(t *testing.T) {
	t.Parallel()

	ready := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	report := &store.ReportMessage{OwnerPrincipalID: 7, ReadyAt: &ready}

	require.True(t, CanView(report, 7, false, false), "the owner reads their report")
	require.True(t, CanView(report, 9, true, false), "an administrator reads any report")
	require.False(t, CanView(report, 9, false, false), "an unrelated member does not")
	require.True(t, CanView(report, 9, false, true), "a member the report is shared with does")
	workspace := &store.ReportMessage{OwnerPrincipalID: 7, ReadyAt: &ready, WorkspaceVisible: true}
	require.True(t, CanView(workspace, 9, false, false), "a workspace-visible report reaches every member")

	pending := &store.ReportMessage{OwnerPrincipalID: 7}
	require.False(t, CanView(pending, 7, true, false), "a PENDING report is unreadable even to an administrator")

	deleted := &store.ReportMessage{OwnerPrincipalID: 7, ReadyAt: &ready, DeletedAt: &ready}
	require.False(t, CanView(deleted, 7, true, false), "a deleted report is unreadable even to an administrator")

	require.False(t, CanView(nil, 7, true, false))
}

func TestTitleFallbackUsesTheFirstMarkdownHeading(t *testing.T) {
	t.Parallel()

	require.Equal(t, "Quality report", titleFromContent([]byte("# Quality report\nbody\n"), "text/markdown"))
	require.Equal(t, "Second", titleFromContent([]byte("\n## Second\n"), "text/markdown"))
	require.Empty(t, titleFromContent([]byte("<h1>HTML</h1>"), "text/html"))
}
