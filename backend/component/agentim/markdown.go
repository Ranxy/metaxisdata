package agentim

import (
	"net/url"
	"strings"

	md "github.com/Ranxy/metaxisdata/backend/component/dataquality/markdown"
)

// absolutizeMarkdownLinks resolves product-root links against the workspace's
// external URL for the provider copy. A root-relative link would otherwise be
// unusable in a provider message; without a valid external URL the link degrades to its
// label instead of showing raw link syntax.
func absolutizeMarkdownLinks(markdown, baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base != "" {
		parsed, err := url.Parse(base)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			base = ""
		}
	}
	var builder strings.Builder
	builder.Grow(len(markdown))
	inFence := false
	var fenceChar byte
	fenceLen := 0
	for _, line := range strings.SplitAfter(markdown, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if inFence {
			if md.ClosesFence(trimmed, fenceChar, fenceLen) {
				inFence = false
			}
			_, _ = builder.WriteString(line)
			continue
		}
		if char, length := md.OpeningFence(trimmed); length >= 3 {
			inFence = true
			fenceChar = char
			fenceLen = length
			_, _ = builder.WriteString(line)
			continue
		}
		_, _ = builder.WriteString(rewriteLineLinks(line, base))
	}
	return builder.String()
}

func rewriteLineLinks(line, base string) string {
	links := md.ParseLinks(line)
	if len(links) == 0 {
		return line
	}
	codeSpans := md.InlineCodeSpans(line)
	var builder strings.Builder
	builder.Grow(len(line) + len(links)*32)
	previous := 0
	for _, link := range links {
		if md.OverlapsAny(link.Start, link.End, codeSpans) {
			continue
		}
		if !strings.HasPrefix(link.Destination, "/") || strings.HasPrefix(link.Destination, "//") {
			continue
		}
		_, _ = builder.WriteString(line[previous:link.Start])
		if base != "" {
			_, _ = builder.WriteString(line[link.Start:link.DestinationStart])
			_, _ = builder.WriteString(base)
			_, _ = builder.WriteString(link.Destination)
			_, _ = builder.WriteString(line[link.DestinationEnd:link.End])
		} else {
			_, _ = builder.WriteString(link.Label)
		}
		previous = link.End
	}
	_, _ = builder.WriteString(line[previous:])
	return builder.String()
}
