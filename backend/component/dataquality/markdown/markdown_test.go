package markdown

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseLinksReportsDestinationsAndLabels(t *testing.T) {
	t.Parallel()

	line := `see [issue #7](/data-quality/issues/ws/qualityIssues/a1), [titled](/r "title"), ` +
		`[angle](<https://example.test/x>) and ![alt](/image_(1)) plus [nested [label]](/n)`
	links := ParseLinks(line)
	require.Len(t, links, 5)
	want := []struct {
		label       string
		destination string
	}{
		{"issue #7", "/data-quality/issues/ws/qualityIssues/a1"},
		{"titled", "/r"},
		{"angle", "https://example.test/x"},
		{"alt", "/image_(1)"},
		{"nested [label]", "/n"},
	}
	for index, link := range links {
		require.Equal(t, want[index].label, link.Label)
		require.Equal(t, want[index].destination, link.Destination)
		require.Equal(t, want[index].destination, line[link.DestinationStart:link.DestinationEnd])
	}
	require.Equal(t, "[issue #7](/data-quality/issues/ws/qualityIssues/a1)", line[links[0].Start:links[0].End])
}

func TestInlineCodeSpansRespectRuneLengths(t *testing.T) {
	t.Parallel()

	line := "`a` and ``b ` c`` and `unclosed"
	spans := InlineCodeSpans(line)
	require.Len(t, spans, 2)
	require.Equal(t, "a", line[spans[0].ContentStart:spans[0].ContentEnd])
	require.Equal(t, "b ` c", line[spans[1].ContentStart:spans[1].ContentEnd])
	require.True(t, OverlapsAny(spans[0].Start, spans[0].End, spans))
	require.False(t, OverlapsAny(spans[1].End, spans[1].End+1, spans))
}

func TestCodeFencesOpenAndClose(t *testing.T) {
	t.Parallel()

	char, length := OpeningFence("````go")
	require.Equal(t, byte('`'), char)
	require.Equal(t, 4, length)
	require.True(t, ClosesFence("````", char, length))
	require.False(t, ClosesFence("```", char, length))
	require.False(t, ClosesFence("  ````", char, length))
	char, length = OpeningFence("~~~")
	require.Equal(t, byte('~'), char)
	require.Equal(t, 3, length)
	_, length = OpeningFence("text")
	require.Zero(t, length)
}
