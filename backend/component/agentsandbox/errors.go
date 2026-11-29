package agentsandbox

import "errors"

// Sentinel errors. The tool layer matches them with errors.Is and translates
// them into messages a model can read; NewError attaches the failing path and a
// detail to one.
var (
	// ErrInvalidPath reports a model path that is absolute, escapes the
	// workspace, contains a NUL byte, or uses the reserved .tmp area.
	ErrInvalidPath = errors.New("invalid workspace path")
	// ErrNotFound reports a path that does not exist in the workspace.
	ErrNotFound = errors.New("workspace file not found")
	// ErrNotDir reports a path that exists but is not a directory.
	ErrNotDir = errors.New("not a directory")
	// ErrNotFile reports a path that is not a regular file.
	ErrNotFile = errors.New("not a regular file")
	// ErrBinary reports a file that is not UTF-8 text.
	ErrBinary = errors.New("not UTF-8 text")
	// ErrTooLarge reports content that exceeds a per-call or per-file limit.
	ErrTooLarge = errors.New("file is too large")
	// ErrQuota reports a write that would exceed a workspace budget.
	ErrQuota = errors.New("workspace quota exceeded")
	// ErrNoMatch reports an Edit whose target string does not occur.
	ErrNoMatch = errors.New("edit target not found")
	// ErrAmbiguous reports an Edit whose target string occurs more than once
	// and replaceAll was not requested.
	ErrAmbiguous = errors.New("edit target is not unique")
	// ErrEmpty reports a file that must hold content but does not, such as a
	// report handed to ReadForPublish with nothing in it.
	ErrEmpty = errors.New("file is empty")
)

// errClosed is returned by every workspace operation after the manager shut
// down. It is not a tool-layer error: the lifecycle, not the model, caused it.
var errClosed = errors.New("agentsandbox: workspace manager is shut down")

// kindError is one sentinel with the path and detail that explain a failure.
type kindError struct {
	kind   error
	path   string
	detail string
}

// NewError returns an error that matches kind with errors.Is and renders as
// "<detail>: <path>".
func NewError(kind error, path, detail string) error {
	return &kindError{kind: kind, path: path, detail: detail}
}

func (e *kindError) Error() string {
	switch {
	case e.detail != "" && e.path != "":
		return e.detail + ": " + e.path
	case e.detail != "":
		return e.detail
	case e.path != "":
		return e.path
	default:
		return e.kind.Error()
	}
}

// Unwrap returns the sentinel so errors.Is matches it.
func (e *kindError) Unwrap() error {
	return e.kind
}
