package agentim

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAbsolutizeMarkdownLinksRewritesProductLinks(t *testing.T) {
	t.Parallel()

	input := "see [#7439](/data-quality/issues/ws/qualityIssues/a1), [report](/reports/ws/r1) " +
		"and [docs](https://example.test/x)."
	want := "see [#7439](https://metaxisdata.example/data-quality/issues/ws/qualityIssues/a1), " +
		"[report](https://metaxisdata.example/reports/ws/r1) and [docs](https://example.test/x)."
	require.Equal(t, want, absolutizeMarkdownLinks(input, "https://metaxisdata.example/"))
}

func TestAbsolutizeMarkdownLinksPreservesCodeAndTitles(t *testing.T) {
	t.Parallel()

	input := "inline `[x](/a)`\n\n```md\n[y](/b)\n```\n\n" +
		"[z](/c \"title\") and [angle](</d>)\n"
	want := "inline `[x](/a)`\n\n```md\n[y](/b)\n```\n\n" +
		"[z](https://metaxisdata.example/c \"title\") and [angle](<https://metaxisdata.example/d>)\n"
	require.Equal(t, want, absolutizeMarkdownLinks(input, "https://metaxisdata.example"))
}

func TestAbsolutizeMarkdownLinksWithoutBaseKeepsLabels(t *testing.T) {
	t.Parallel()

	input := "[#1](/data-quality/issues/ws/qualityIssues/a1) [ext](https://example.test/x) [rel](docs/x)"
	want := "#1 [ext](https://example.test/x) [rel](docs/x)"
	require.Equal(t, want, absolutizeMarkdownLinks(input, ""))
	require.Equal(t, want, absolutizeMarkdownLinks(input, "not-a-url"))
}
