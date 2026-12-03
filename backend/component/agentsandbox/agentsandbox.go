// Package agentsandbox provides a process-local, fenced scratch workspace for
// quality agents. Every model-supplied path is resolved inside a per-session
// root: on Linux the resolution is fenced with openat2 so no path or symlink
// can leave that root.
package agentsandbox

// Config configures the workspace manager.
type Config struct {
	// Root is the absolute directory that holds every workspace. NewManager
	// creates it with 0700 and removes any leftover content: a workspace is
	// process-local and does not survive a restart.
	Root string
}

// Limits are the workspace budgets, in bytes and items.
const (
	// MaxWorkspaceBytes is the total byte budget of one workspace.
	MaxWorkspaceBytes = 32 << 20
	// MaxFiles is the number of files one workspace may hold.
	MaxFiles = 200
	// MaxFileBytes is the largest file one tool call may read.
	MaxFileBytes = 4 << 20
	// MaxWriteBytes bounds the content of one Write or Edit call.
	MaxWriteBytes = 256 << 10
	// MaxReadBytes bounds the content of one Read window.
	MaxReadBytes = 64 << 10
	// MaxReadLines bounds the number of lines in one Read window.
	MaxReadLines = 2000
	// MaxLineChars bounds one returned line, counted in runes.
	MaxLineChars = 2000
	// MaxSearchMatches bounds one Search result.
	MaxSearchMatches = 100
	// MaxListEntries bounds one List result.
	MaxListEntries = 200
	// MaxPublishBytes is the largest report ReadForPublish accepts. It matches
	// the single-write ceiling so an agent can publish any file it could write.
	MaxPublishBytes = MaxWriteBytes
	// MaxUploadBytes is the hard ceiling of what the upload tool may copy out
	// of a workspace. A workspace setting can only tighten it, never raise it.
	MaxUploadBytes = MaxFileBytes
)
