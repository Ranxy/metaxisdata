package agentim

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestOutboundFileNameKeepsTheExtensionWhenItTruncates(t *testing.T) {
	t.Parallel()
	longTitle := strings.Repeat("数", outboxMaxFileNameRunes+20) + ".md"
	tests := []struct {
		name     string
		input    string
		fallback string
		want     string
	}{
		{name: "keeps a safe name", input: "report.md", fallback: "file", want: "report.md"},
		{name: "uses the fallback for an empty name", input: "   ", fallback: "file", want: "file"},
		{name: "flattens path separators", input: "../../etc/passwd", fallback: "file", want: "..-..-etc-passwd"},
		{name: "drops control characters", input: "a\nb\t.txt", fallback: "file", want: "ab.txt"},
		{name: "drops reserved characters", input: `a<b>:c|d?e*f`, fallback: "file", want: "abcdef"},
		{name: "truncates while keeping the extension", input: longTitle, fallback: "file", want: strings.Repeat("数", outboxMaxFileNameRunes-len(".md")) + ".md"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := outboundFileName(test.input, test.fallback)
			require.Equal(t, test.want, got)
			require.LessOrEqual(t, utf8.RuneCountInString(got), outboxMaxFileNameRunes)
		})
	}
}

func TestReportOutboundFileNameUsesTheTitleAndFormatExtension(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		title   string
		content string
		want    string
	}{
		{name: "markdown", title: "Quality status", content: "text/markdown", want: "Quality status.md"},
		{name: "markdown title already has the extension", title: "Quality status.md", content: "text/markdown", want: "Quality status.md"},
		{name: "empty title falls back to report", title: "  ", content: "text/markdown", want: "report.md"},
		{name: "html", title: "Quality status", content: "text/html", want: "Quality status.html"},
		{name: "title separators are flattened", title: "Q1/Q2", content: "text/markdown", want: "Q1-Q2.md"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := reportOutboundFileName(&store.ReportMessage{Title: test.title, ContentType: test.content})
			require.NoError(t, err)
			require.Equal(t, test.want, got)
		})
	}

	_, err := reportOutboundFileName(&store.ReportMessage{Title: "x", ContentType: "application/pdf"})
	require.Error(t, err)
}

func TestOutboundFileKindsUseTheFileMetricLabel(t *testing.T) {
	t.Parallel()
	require.Equal(t, metrics.AgentChannelKindFile,
		outboundKindLabel(storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_FILE))
	require.Equal(t, metrics.AgentChannelKindFile,
		outboundKindLabel(storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_REPORT_FILE))
}

func TestTransientOutboxErrorsAreRetryable(t *testing.T) {
	t.Parallel()
	require.True(t, retryableOutboundError(&transientOutboxError{err: errors.New("database unavailable")}))
	require.False(t, retryableOutboundError(errors.New("the file is empty")))
}
