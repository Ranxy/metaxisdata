package report

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// The anchor codecs the first two formats register. The server validates the
// kind against the format and the sizes of the fields, and never interprets a
// coordinate: locating and highlighting belong to the client codec.
const (
	AnchorKindMarkdown = "markdown"
	AnchorKindHTML     = "html"
)

const (
	// MaxCommentBody is the largest stored comment, in runes.
	MaxCommentBody = 10_000
	// MaxAnchorQuote is the largest normalized selection the server keeps.
	MaxAnchorQuote = 500
	// CommentEditWindow is how long an author may still edit a comment.
	CommentEditWindow = 15 * time.Minute
	// MaxThreadReplies bounds one thread. A report page renders a page of roots
	// with every reply of each root; without a per-thread bound one busy or
	// malicious member could make every later read of that page unbounded. The
	// answer is actionable: start a new thread for a new subject.
	MaxThreadReplies = 50
)

// Anchor is one comment's typed location, as the API layer decodes it. The
// component validates its shape and size; the selector stays opaque.
type Anchor struct {
	Kind         string
	Quote        string
	SectionID    string
	SectionLabel string
	BlockIndex   int32
	CharOffset   int32
	X            float64
	Y            float64
	Path         string
}

// ValidateCommentBody normalizes and bounds one comment's text.
func ValidateCommentBody(body string) (string, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return "", common.Errorf(common.Invalid, "a comment needs a message")
	}
	if utf8.RuneCountInString(body) > MaxCommentBody {
		return "", common.Errorf(common.Invalid, "the comment is too long (max %d characters)", MaxCommentBody)
	}
	return body, nil
}

// ValidateCommentAnchor checks a root comment's anchor against the report's
// format. v1 has no whole-document comment: without an anchor there is nothing
// to locate when the thread is reopened.
func ValidateCommentAnchor(format Format, anchor *Anchor) error {
	if anchor == nil || strings.TrimSpace(anchor.Kind) == "" {
		return common.Errorf(common.Invalid, "a comment needs an anchor")
	}
	if !slicesContains(format.AnchorKinds, anchor.Kind) {
		return common.Errorf(common.Invalid, "the %s format does not support the %q anchor", format.ContentType, anchor.Kind)
	}
	quote := normalizeSpace(anchor.Quote)
	if quote == "" {
		return common.Errorf(common.Invalid, "the anchor needs the selected text")
	}
	if utf8.RuneCountInString(anchor.SectionLabel) > 200 {
		return common.Errorf(common.Invalid, "the anchor's section label is too long")
	}
	if len(anchor.SectionID) > 200 || len(anchor.Path) > 1024 {
		return common.Errorf(common.Invalid, "the anchor's location is too long")
	}
	if anchor.BlockIndex < 0 || anchor.CharOffset < 0 {
		return common.Errorf(common.Invalid, "the anchor's offsets must not be negative")
	}
	return nil
}

// NormalizedAnchorQuote returns the quote the server stores.
func NormalizedAnchorQuote(quote string) string {
	quote = normalizeSpace(quote)
	if runes := []rune(quote); len(runes) > MaxAnchorQuote {
		return string(runes[:MaxAnchorQuote])
	}
	return quote
}

func slicesContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func normalizeSpace(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// ErrCommentEditWindow is returned when an author tries to edit too late.
var ErrCommentEditWindow = errors.New("the comment can no longer be edited")
