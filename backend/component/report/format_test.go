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

// The title fallback is a property of the format, so it moves with the registry
// entry: markdown derives the first heading, HTML derives nothing.
func TestTitleFallbackUsesTheFirstMarkdownHeading(t *testing.T) {
	t.Parallel()

	markdown, ok := FormatForContentType("text/markdown")
	require.True(t, ok)
	require.NotNil(t, markdown.TitleFromContent)
	require.Equal(t, "Quality report", markdown.TitleFromContent([]byte("# Quality report\nbody\n")))
	require.Equal(t, "Second", markdown.TitleFromContent([]byte("\n## Second\n")))
	require.Empty(t, markdown.TitleFromContent([]byte("no heading\n")))

	html, ok := FormatForContentType("text/html")
	require.True(t, ok)
	require.Nil(t, html.TitleFromContent, "an HTML report derives no title")
}

// The static-HTML contract is a property of the HTML format, not of Create: the
// registry is what a new format extends, so any format that renders as HTML must
// carry its validator or it would ship unvalidated.
func TestEveryHTMLViewerFormatCarriesAStaticValidator(t *testing.T) {
	t.Parallel()

	for _, format := range formats {
		if format.Viewer != ViewerHTML {
			continue
		}
		require.NotNil(t, format.Validate, "format %q renders as HTML but has no validator", format.ContentType)
		require.ErrorContains(t, format.Validate([]byte(`<p>hi</p><script>alert(1)</script>`)),
			"remove the <script> element")
	}

	markdown, ok := FormatForContentType("text/markdown")
	require.True(t, ok)
	require.Nil(t, markdown.Validate, "markdown is stored as written")
}
