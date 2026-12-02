package report

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A comment needs text, and the server bounds it before storing it; the ledger
// and the report page both read the stored form.
func TestValidateCommentBody(t *testing.T) {
	t.Parallel()

	body, err := ValidateCommentBody("  a note  ")
	require.NoError(t, err)
	require.Equal(t, "a note", body)

	_, err = ValidateCommentBody("   ")
	require.Error(t, err)

	_, err = ValidateCommentBody(strings.Repeat("a", MaxCommentBody+1))
	require.Error(t, err)

	body, err = ValidateCommentBody(strings.Repeat("a", MaxCommentBody))
	require.NoError(t, err)
	require.Len(t, body, MaxCommentBody)
}

// The anchor kind must be registered for the report's format; the server never
// interprets a coordinate, so everything it can check is shape and size.
func TestValidateCommentAnchor(t *testing.T) {
	t.Parallel()

	markdown, ok := FormatForContentType("text/markdown")
	require.True(t, ok)
	html, ok := FormatForContentType("text/html")
	require.True(t, ok)

	valid := &Anchor{Kind: AnchorKindMarkdown, Quote: "a fact", SectionID: "md-1-overview", SectionLabel: "§ 1 Overview"}
	require.NoError(t, ValidateCommentAnchor(markdown, valid))
	require.Error(t, ValidateCommentAnchor(markdown, nil), "a comment must be anchored")
	require.Error(t, ValidateCommentAnchor(markdown, &Anchor{Kind: AnchorKindHTML, Quote: "x"}),
		"the format must register the anchor kind")
	require.Error(t, ValidateCommentAnchor(markdown, &Anchor{Kind: AnchorKindMarkdown, Quote: "  "}),
		"an empty quote has nothing to locate")
	require.Error(t, ValidateCommentAnchor(markdown, &Anchor{
		Kind: AnchorKindMarkdown, Quote: "x", SectionLabel: strings.Repeat("a", 201),
	}))
	require.Error(t, ValidateCommentAnchor(html, &Anchor{
		Kind: AnchorKindHTML, Quote: "x", Path: strings.Repeat("a", 1025),
	}))
	require.Error(t, ValidateCommentAnchor(html, &Anchor{
		Kind: AnchorKindHTML, Quote: "x", BlockIndex: -1,
	}))
	require.NoError(t, ValidateCommentAnchor(html, &Anchor{Kind: AnchorKindHTML, Quote: "x", X: 10, Y: 20}))
}

// The stored quote is normalized and bounded; the reader compares it against the
// rendered document's text, which is whitespace-normalized the same way.
func TestNormalizedAnchorQuote(t *testing.T) {
	t.Parallel()

	require.Equal(t, "total revenue", NormalizedAnchorQuote("  total\n revenue "))
	long := NormalizedAnchorQuote(strings.Repeat("b", MaxAnchorQuote+10))
	require.Len(t, []rune(long), MaxAnchorQuote)
}

// The registry is what the client reads to decide whether it can annotate at
// all; both first formats must declare exactly one codec.
func TestRegisteredFormatsDeclareTheirAnchorKinds(t *testing.T) {
	t.Parallel()

	require.Equal(t, []string{AnchorKindMarkdown}, formats["text/markdown"].AnchorKinds)
	require.Equal(t, []string{AnchorKindHTML}, formats["text/html"].AnchorKinds)
}
