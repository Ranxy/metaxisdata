package agentsandbox

import (
	"path/filepath"
	"strings"
)

// reservedPrefix marks the workspace's private area: the command runner uses
// it as TMPDIR and the atomic-write temporary files share the prefix, so no
// model path may name it. The prefix is reserved in every path component, not
// only the first: accounting and search skip such names at every depth, so a
// nested reserved name would hold storage no quota sees.
const reservedPrefix = ".tmp"

// Path bounds. They keep one write from creating an unbounded tree, and keep
// every later walk (usage, recursive list, search) shallow.
const (
	maxPathBytes      = 1024
	maxPathComponents = 64
)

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
	if len(path) > maxPathBytes {
		return "", NewError(ErrInvalidPath, path, "path is too long")
	}
	clean := filepath.Clean(path)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", NewError(ErrInvalidPath, path, "path escapes the workspace")
	}
	if clean == "." {
		if allowRoot {
			return clean, nil
		}
		return "", NewError(ErrInvalidPath, path, "path is required")
	}
	components := strings.Split(clean, string(filepath.Separator))
	if len(components) > maxPathComponents {
		return "", NewError(ErrInvalidPath, path, "path has too many components")
	}
	for _, component := range components {
		if strings.HasPrefix(component, reservedPrefix) {
			return "", NewError(ErrInvalidPath, path, "path uses the reserved "+reservedPrefix+" area")
		}
	}
	return clean, nil
}
