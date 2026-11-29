package agentsandbox

import (
	"path/filepath"
	"strings"
)

// reservedPrefix marks the workspace's private area: the command runner uses
// it as TMPDIR and the atomic-write temporary files share the prefix, so no
// model path may name it.
const reservedPrefix = ".tmp"

// normalizePath validates a model-supplied path and returns the cleaned
// workspace-relative path. An empty path is accepted only where the workspace
// root itself is a valid target, and then becomes ".".
func normalizePath(path string, allowRoot bool) (string, error) {
	if strings.IndexByte(path, 0) >= 0 {
		return "", NewError(ErrInvalidPath, path, "path contains a NUL byte")
	}
	if path == "" {
		if allowRoot {
			return ".", nil
		}
		return "", NewError(ErrInvalidPath, path, "path is required")
	}
	if filepath.IsAbs(path) {
		return "", NewError(ErrInvalidPath, path, "path must be relative to the workspace")
	}
	clean := filepath.Clean(path)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", NewError(ErrInvalidPath, path, "path escapes the workspace")
	}
	if clean != "." && strings.HasPrefix(firstPart(clean), reservedPrefix) {
		return "", NewError(ErrInvalidPath, path, "path uses the reserved "+reservedPrefix+" area")
	}
	return clean, nil
}

// firstPart returns the first component of a cleaned relative path.
func firstPart(clean string) string {
	if index := strings.IndexByte(clean, filepath.Separator); index >= 0 {
		return clean[:index]
	}
	return clean
}
