// Package markdown parses the small CommonMark subset the quality-agent text
// needs: fenced code, inline code spans and inline links.
package markdown

import "strings"

// OpeningFence reports the fence a line opens: the marker rune and its length.
func OpeningFence(line string) (byte, int) {
	for _, char := range []byte{'`', '~'} {
		length := 0
		for length < len(line) && line[length] == char {
			length++
		}
		if length >= 3 {
			return char, length
		}
	}
	return 0, 0
}

// ClosesFence reports whether the line closes the open fence. A fence closes on
// a line of the same marker at least as long as the one that opened it.
func ClosesFence(line string, char byte, length int) bool {
	if len(line) == 0 || line[0] != char {
		return false
	}
	run := 0
	for run < len(line) && line[run] == char {
		run++
	}
	return run >= length
}

// CodeSpan is one inline code span, delimiters included; ContentStart and
// ContentEnd bound the text between the backticks.
type CodeSpan struct {
	Start, End, ContentStart, ContentEnd int
}

// InlineCodeSpans finds the inline code spans of one line. Runs of backticks
// open a span that closes on a run of the same length.
func InlineCodeSpans(line string) []CodeSpan {
	var spans []CodeSpan
	for index := 0; index < len(line); {
		if line[index] != '`' {
			index++
			continue
		}
		open := index
		for index < len(line) && line[index] == '`' {
			index++
		}
		width := index - open
		closeAt := -1
		for scan := index; scan < len(line); {
			if line[scan] != '`' {
				scan++
				continue
			}
			runStart := scan
			for scan < len(line) && line[scan] == '`' {
				scan++
			}
			if scan-runStart == width {
				closeAt = scan
				break
			}
		}
		if closeAt < 0 {
			continue
		}
		spans = append(spans, CodeSpan{
			Start:        open,
			End:          closeAt,
			ContentStart: open + width,
			ContentEnd:   closeAt - width,
		})
		index = closeAt
	}
	return spans
}

// LinkSpan is one inline markdown link or image on a line: the whole span, its
// label, and the byte range of its destination.
type LinkSpan struct {
	Start, End                       int
	Label                            string
	Destination                      string
	DestinationStart, DestinationEnd int
}

// ParseLinks scans one line for `[label](destination "title")` links and
// `![alt](...)` images. It covers the common cases of CommonMark rather than the
// full grammar — a label with balanced brackets, a destination that is `<...>` or
// a run of non-space bytes with balanced parentheses, and an optional title.
func ParseLinks(line string) []LinkSpan {
	var spans []LinkSpan
	for index := 0; index < len(line); {
		bracket := strings.IndexByte(line[index:], '[')
		if bracket < 0 {
			break
		}
		open := index + bracket
		start := open
		if open > 0 && line[open-1] == '!' {
			start = open - 1
		}
		labelEnd := scanLinkLabelEnd(line, open)
		if labelEnd < 0 || labelEnd+1 >= len(line) || line[labelEnd+1] != '(' {
			index = open + 1
			continue
		}
		destination, destinationStart, destinationEnd, end, ok := scanLinkDestination(line, labelEnd+2)
		if !ok {
			index = open + 1
			continue
		}
		spans = append(spans, LinkSpan{
			Start:            start,
			End:              end,
			Label:            line[open+1 : labelEnd],
			Destination:      destination,
			DestinationStart: destinationStart,
			DestinationEnd:   destinationEnd,
		})
		index = end
	}
	return spans
}

// OverlapsAny reports whether the half-open byte range overlaps any code span.
func OverlapsAny(start, end int, spans []CodeSpan) bool {
	for _, span := range spans {
		if start < span.End && span.Start < end {
			return true
		}
	}
	return false
}

// scanLinkLabelEnd returns the index of a link label's closing bracket, honouring
// escapes and balanced inner brackets.
func scanLinkLabelEnd(line string, open int) int {
	depth := 1
	for index := open + 1; index < len(line); index++ {
		switch line[index] {
		case '\\':
			index++
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return index
			}
		default:
			// Any other byte is label text.
		}
	}
	return -1
}

// scanLinkDestination reads a link destination and its optional title starting
// after `](`, returning the destination, its byte range, and the byte after the
// closing `)`.
func scanLinkDestination(line string, index int) (destination string, destinationStart, destinationEnd, end int, ok bool) {
	for index < len(line) && (line[index] == ' ' || line[index] == '\t') {
		index++
	}
	if index >= len(line) {
		return "", 0, 0, 0, false
	}
	if line[index] == '<' {
		destinationStart = index + 1
		index = destinationStart
		for index < len(line) && line[index] != '>' {
			index++
		}
		if index >= len(line) {
			return "", 0, 0, 0, false
		}
		destinationEnd = index
		destination = line[destinationStart:destinationEnd]
		index++
	} else {
		destinationStart = index
		destination, index = scanBareLinkDestination(line, index)
		destinationEnd = index
	}
	for index < len(line) && (line[index] == ' ' || line[index] == '\t') {
		index++
	}
	if index < len(line) && line[index] != ')' {
		titleEnd, titleOK := skipLinkTitle(line, index)
		if !titleOK {
			return "", 0, 0, 0, false
		}
		index = titleEnd
		for index < len(line) && (line[index] == ' ' || line[index] == '\t') {
			index++
		}
	}
	if index >= len(line) || line[index] != ')' {
		return "", 0, 0, 0, false
	}
	return destination, destinationStart, destinationEnd, index + 1, true
}

// scanBareLinkDestination consumes a destination that is not angle-bracketed: a
// run of non-space bytes in which parentheses must balance.
func scanBareLinkDestination(line string, index int) (destination string, end int) {
	start := index
	depth := 0
	for index < len(line) {
		switch char := line[index]; {
		case char == '\\' && index+1 < len(line):
			index += 2
			continue
		case char == '(':
			depth++
		case char == ')':
			if depth == 0 {
				return line[start:index], index
			}
			depth--
		case char == ' ' || char == '\t':
			return line[start:index], index
		default:
			// A destination byte that needs no special handling.
		}
		index++
	}
	return line[start:index], index
}

// skipLinkTitle consumes an optional link title and returns the byte after it.
func skipLinkTitle(line string, index int) (int, bool) {
	closer := byte(0)
	switch line[index] {
	case '"', '\'':
		closer = line[index]
	case '(':
		closer = ')'
	default:
		return index, false
	}
	index++
	for index < len(line) {
		if line[index] == '\\' {
			index += 2
			continue
		}
		if line[index] == closer {
			return index + 1, true
		}
		index++
	}
	return index, false
}
