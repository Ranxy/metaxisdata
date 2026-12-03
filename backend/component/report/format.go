// Package report owns the durable report artifact: the format registry, the
// two-phase create path, the read projections and the per-report access rule.
// It knows nothing about HTTP or ConnectRPC; the API layer maps its errors.
package report

import "strings"

// Viewer is how a client renders a content type. The value is part of the API
// contract (ReportFormat.viewer); an unknown type falls back to download.
type Viewer int

const (
	ViewerDownload Viewer = iota
	ViewerMarkdown
	ViewerHTML
)

// Format is one registered content type. Adding a format is an entry here plus
// the matching frontend viewer; it is not a schema or proto change.
type Format struct {
	ContentType string
	Extensions  []string
	Viewer      Viewer
	// AnchorKinds are the comment anchor codecs this format's reader can create.
	// Empty means the report is read-only.
	AnchorKinds []string
	// MaxBytes is the hard ceiling for every producer.
	MaxBytes int64
	// Validate checks the bytes against the format's product contract before
	// they are stored. Nil means the format accepts the bytes as written.
	Validate func([]byte) error
	// TitleFromContent derives a fallback title when the producer omitted one.
	// Nil means the format carries no title of its own.
	TitleFromContent func([]byte) string
}

// AgentReportMaxBytes is what an agent may publish from its workspace. It
// matches the sandbox's single-write ceiling; the format's hard ceiling stays
// available to server-rendered SYSTEM reports.
const AgentReportMaxBytes int64 = 256 << 10

var formats = map[string]Format{
	"text/markdown": {
		ContentType: "text/markdown", Extensions: []string{".md", ".markdown"},
		Viewer: ViewerMarkdown, AnchorKinds: []string{AnchorKindMarkdown}, MaxBytes: 1 << 20,
		TitleFromContent: markdownTitleFromContent,
	},
	"text/html": {
		ContentType: "text/html", Extensions: []string{".html", ".htm"},
		Viewer: ViewerHTML, AnchorKinds: []string{AnchorKindHTML}, MaxBytes: 2 << 20,
		Validate: ValidateStaticHTML,
	},
}

// FormatForContentType returns the registered format, if any.
func FormatForContentType(contentType string) (Format, bool) {
	format, ok := formats[contentType]
	return format, ok
}

// FormatForExtension resolves a workspace file path's extension to a format.
func FormatForExtension(ext string) (Format, bool) {
	for _, format := range formats {
		for _, candidate := range format.Extensions {
			if candidate == ext {
				return format, true
			}
		}
	}
	return Format{}, false
}

// SupportedContentTypes lists the registered content types for an actionable
// rejection. It is sorted so the message is stable.
func SupportedContentTypes() []string {
	out := make([]string, 0, len(formats))
	for contentType := range formats {
		out = append(out, contentType)
	}
	// The map is small; a stable order keeps the model-facing error identical.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// markdownTitleFromContent derives a fallback title from the document's first
// heading. It is deliberately forgiving: the agent's title parameter is
// optional.
func markdownTitleFromContent(content []byte) string {
	for _, line := range splitLines(content) {
		trimmed := trimSpace(string(line))
		if len(trimmed) > 2 && trimmed[0] == '#' {
			text := trimSpace(strings.TrimLeft(trimmed, "#"))
			if text != "" {
				return text
			}
		}
	}
	return ""
}
