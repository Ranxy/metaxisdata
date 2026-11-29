package agentsandbox

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// binaryProbeBytes bounds the NUL scan of the binary check.
const binaryProbeBytes = 8192

// isText reports whether data is UTF-8 text: no NUL in its first 8 KiB and
// valid UTF-8 throughout.
func isText(data []byte) bool {
	probe := data
	if len(probe) > binaryProbeBytes {
		probe = probe[:binaryProbeBytes]
	}
	if bytes.IndexByte(probe, 0) >= 0 {
		return false
	}
	return utf8.Valid(data)
}

// splitLines splits file content into lines. A trailing newline ends the last
// line instead of starting an empty one, and empty content has no lines.
func splitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// truncateLine cuts line at MaxLineChars runes and reports whether it did.
func truncateLine(line string) (string, bool) {
	if utf8.RuneCountInString(line) <= MaxLineChars {
		return line, false
	}
	runes := 0
	for index := range line {
		if runes == MaxLineChars {
			return line[:index], true
		}
		runes++
	}
	return line, false
}
