package report

import (
	"bytes"
	"strings"
)

func splitLines(content []byte) [][]byte {
	return bytes.Split(content, []byte("\n"))
}

func trimSpace(value string) string {
	return strings.TrimSpace(value)
}
