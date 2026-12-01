package agentrunner

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// ownerReferenceLimit bounds how many distinct quality references one owner-facing
// message may resolve. A message that names more than this has stopped being a
// message; the rest stay verbatim rather than turning the wake into a bulk read.
// A citation number resolves in one batch query per kind, so the cap is a guard
// against a pathological model output, not a cost bound: a real report cites tens
// of entities, and the message's own byte budget is the effective limit.
const ownerReferenceLimit = 50

// ownerReferenceCollection is one resource collection an owner-facing message can
// name, and the reference kind its route belongs to.
type ownerReferenceCollection struct {
	Name string
	Kind dataquality.ReferenceKind
}

var ownerReferenceCollections = []ownerReferenceCollection{
	{Name: "qualityIssues", Kind: dataquality.ReferenceKindIssue},
	{Name: "qualityRules", Kind: dataquality.ReferenceKindRule},
	{Name: "qualityExecutions", Kind: dataquality.ReferenceKindExecution},
	{Name: "qualitySuggestions", Kind: dataquality.ReferenceKindSuggestion},
}

// ownerReferenceKindByName maps a resource collection to its kind.
var ownerReferenceKindByName = func() map[string]dataquality.ReferenceKind {
	kinds := make(map[string]dataquality.ReferenceKind, len(ownerReferenceCollections))
	for _, collection := range ownerReferenceCollections {
		kinds[collection.Name] = collection.Kind
	}
	return kinds
}()

// ownerReferenceRouteSegment maps a collection to the route segment the app uses
// for its detail page.
var ownerReferenceRouteSegment = map[string]string{
	"qualityIssues":     "issues",
	"qualityRules":      "rules",
	"qualityExecutions": "executions",
}

var (
	// A short resource name as the agent tools print it: qualityIssues/<id>. The id
	// charset is deliberately wide: random ids are mixed case and may start with a
	// digit, while an execution id is the row id.
	shortReference = regexp.MustCompile(`^(qualityIssues|qualityRules|qualityExecutions|qualitySuggestions)/([A-Za-z0-9]{1,32})`)
	// The full workspace resource name, which the model may copy from an envelope.
	fullReference = regexp.MustCompile(`^workspaces/([A-Za-z0-9_-]{1,64})/(qualityIssues|qualityRules|qualityExecutions|qualitySuggestions)/([A-Za-z0-9]{1,32})`)
	// The app route of a quality resource, which the model may copy from a link.
	referenceRoute = regexp.MustCompile(`^/data-quality/(issues|rules|executions)/workspaces/([A-Za-z0-9_-]{1,64})/(quality(?:Issues|Rules|Executions))/([A-Za-z0-9]{1,32})$`)
	// The agent's own draft-queue route, which names a draft in its query.
	suggestionRouteReference = regexp.MustCompile(`^/data-quality/agents/[A-Za-z0-9_-]{1,64}/[A-Za-z0-9_-]{1,64}/drafts\?draft=workspaces/([A-Za-z0-9_-]{1,64})/qualitySuggestions/([A-Za-z0-9]{1,32})$`)
)

// ownerReferenceToken is one recognized quality resource name and the byte range it
// occupies. A token that spans a whole markdown link replaces the link, so the
// model's own (possibly stale) destination never reaches the owner.
type ownerReferenceToken struct {
	Start, End int
	Kind       dataquality.ReferenceKind
	Workspace  string
	ID         string
	// Number is the public citation number a "#125" token names. It is zero for a
	// resource-name token; the kind of a number is resolved, not written.
	Number int64
}

// ownerReferenceKey is the resolved identity of one token: a number token keys by
// its number, a resource-name token by its kind and id.
type ownerReferenceKey struct {
	Kind   dataquality.ReferenceKind
	ID     string
	Number int64
}

func (token ownerReferenceToken) key() ownerReferenceKey {
	if token.Number > 0 {
		return ownerReferenceKey{Number: token.Number}
	}
	return ownerReferenceKey{Kind: token.Kind, ID: token.ID}
}

// parseOwnerReferences finds the quality references an owner-facing text names. It
// skips fenced code blocks and inline code spans (except a span whose whole content
// is one reference, which is the shape a model usually writes), and treats a
// markdown link whose destination is a resource name or a known detail route as one
// reference.
func parseOwnerReferences(text, workspaceID string) []ownerReferenceToken {
	if !strings.Contains(text, "quality") && !strings.Contains(text, "#") {
		return nil
	}
	var tokens []ownerReferenceToken
	inFence := false
	var fenceChar byte
	fenceLen := 0
	offset := 0
	for _, line := range strings.SplitAfter(text, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if inFence {
			if closesFence(trimmed, fenceChar, fenceLen) {
				inFence = false
			}
			offset += len(line)
			continue
		}
		if char, length := openingFence(trimmed); length >= 3 {
			inFence = true
			fenceChar = char
			fenceLen = length
			offset += len(line)
			continue
		}
		tokens = append(tokens, parseOwnerReferenceLine(line, offset, workspaceID)...)
		offset += len(line)
	}
	return capOwnerReferences(tokens)
}

// openingFence reports the fence a line opens: the marker rune and its length.
func openingFence(line string) (byte, int) {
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

// closesFence reports whether the line closes the open fence. A fence closes on a
// line of the same marker at least as long as the one that opened it.
func closesFence(line string, char byte, length int) bool {
	if len(line) == 0 || line[0] != char {
		return false
	}
	run := 0
	for run < len(line) && line[run] == char {
		run++
	}
	return run >= length
}

// codeSpan is one inline code span, delimiters included; ContentStart/ContentEnd
// bound the text between the backticks.
type codeSpan struct {
	Start, End, ContentStart, ContentEnd int
}

// inlineCodeSpans finds the inline code spans of one line. Runs of backticks open a
// span that closes on a run of the same length, which is the markdown rule that
// lets a span contain single backticks.
func inlineCodeSpans(line string) []codeSpan {
	var spans []codeSpan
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
		spans = append(spans, codeSpan{
			Start:        open,
			End:          closeAt,
			ContentStart: open + width,
			ContentEnd:   closeAt - width,
		})
		index = closeAt
	}
	return spans
}

// markdownLinkSpan is one markdown link or image on a line: the whole span, the
// label a plain rendering keeps, and the destination it points at. A link whose
// destination names a quality resource is also a reference.
type markdownLinkSpan struct {
	Start, End  int
	Label       string
	Destination string
	Kind        dataquality.ReferenceKind
	Workspace   string
	ID          string
	Reference   bool
}

// parseMarkdownLinks scans one line for `[label](destination "title")` links and
// `![alt](...)` images. It covers the common cases of CommonMark rather than the
// full grammar — a label with balanced brackets, a destination that is `<...>` or a
// run of non-space bytes with balanced parentheses, and an optional title — because
// a regex cannot: a valid destination may contain spaces or parentheses, and a miss
// would leave the rewriter corrupting the link from the inside.
func parseMarkdownLinks(line string) []markdownLinkSpan {
	var spans []markdownLinkSpan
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
		destination, end, ok := scanLinkDestination(line, labelEnd+2)
		if !ok {
			index = open + 1
			continue
		}
		spans = append(spans, markdownLinkSpan{
			Start: start, End: end,
			Label: line[open+1 : labelEnd], Destination: destination,
		})
		index = end
	}
	return spans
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
// after `](`, returning the destination text and the byte after the closing `)`.
func scanLinkDestination(line string, index int) (destination string, end int, ok bool) {
	for index < len(line) && (line[index] == ' ' || line[index] == '\t') {
		index++
	}
	if index >= len(line) {
		return "", 0, false
	}
	if line[index] == '<' {
		destinationStart := index + 1
		index = destinationStart
		for index < len(line) && line[index] != '>' {
			index++
		}
		if index >= len(line) {
			return "", 0, false
		}
		destination = line[destinationStart:index]
		index++
	} else {
		destination, index = scanBareLinkDestination(line, index)
	}
	for index < len(line) && (line[index] == ' ' || line[index] == '\t') {
		index++
	}
	if index < len(line) && line[index] != ')' {
		titleEnd, titleOK := skipLinkTitle(line, index)
		if !titleOK {
			return "", 0, false
		}
		index = titleEnd
		for index < len(line) && (line[index] == ' ' || line[index] == '\t') {
			index++
		}
	}
	if index >= len(line) || line[index] != ')' {
		return "", 0, false
	}
	return destination, index + 1, true
}

// scanBareLinkDestination consumes a destination that is not angle-bracketed: a run
// of non-space bytes in which parentheses must balance.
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

// markdownLinkSpans filters the line's links to those outside code and classifies
// the ones whose destination names a quality resource.
func markdownLinkSpans(line string, workspaces []codeSpan) []markdownLinkSpan {
	links := parseMarkdownLinks(line)
	if len(links) == 0 {
		return nil
	}
	spans := make([]markdownLinkSpan, 0, len(links))
	for _, link := range links {
		// A link inside a code span is code, not a link.
		if overlapsAny(link.Start, link.End, workspaces) {
			continue
		}
		if kind, workspace, id, ok := referenceFromDestination(link.Destination); ok {
			link.Kind = kind
			link.Workspace = workspace
			link.ID = id
			link.Reference = true
		}
		spans = append(spans, link)
	}
	return spans
}

// parseOwnerReferenceLine scans one line outside a code fence. The order matters:
// a link is replaced as a whole, a code span is replaced as a whole, and only then
// is a bare reference matched.
func parseOwnerReferenceLine(line string, base int, workspaceID string) []ownerReferenceToken {
	codeSpans := inlineCodeSpans(line)
	links := markdownLinkSpans(line, codeSpans)
	var tokens []ownerReferenceToken
	for index := 0; index < len(line); {
		if link, ok := linkAt(links, index); ok {
			if link.Reference && (link.Workspace == "" || link.Workspace == workspaceID) {
				if number, isCitation := citationTokenText(link.Label); isCitation {
					// This is the link the normalizer itself wrote ("[#125](...)"): keep
					// the number, so a second pass re-renders the same text.
					tokens = append(tokens, ownerReferenceToken{
						Start: base + link.Start, End: base + link.End, Number: number,
					})
				} else {
					tokens = append(tokens, ownerReferenceToken{
						Start: base + link.Start, End: base + link.End,
						Kind: link.Kind, Workspace: link.Workspace, ID: link.ID,
					})
				}
			}
			index = link.End
			continue
		}
		if span, ok := codeSpanAt(codeSpans, index); ok {
			content := line[span.ContentStart:span.ContentEnd]
			if kind, workspace, id, ok := exactReference(content); ok && (workspace == "" || workspace == workspaceID) {
				tokens = append(tokens, ownerReferenceToken{
					Start: base + span.Start, End: base + span.End,
					Kind: kind, Workspace: workspace, ID: id,
				})
			}
			index = span.End
			continue
		}
		if index > 0 && isReferenceByte(line[index-1]) {
			index++
			continue
		}
		if insideURL(line, index) {
			index++
			continue
		}
		if end, number, ok := citationAt(line, index); ok {
			tokens = append(tokens, ownerReferenceToken{Start: base + index, End: base + end, Number: number})
			index = end
			continue
		}
		start := index
		if end, kind, workspace, id, ok := referenceAt(line, start); ok {
			index = end
			if workspace != "" && workspace != workspaceID {
				continue
			}
			tokens = append(tokens, ownerReferenceToken{
				Start: base + start, End: base + end,
				Kind: kind, Workspace: workspace, ID: id,
			})
			continue
		}
		index++
	}
	return tokens
}

// linkAt returns the link starting at index, when one does.
func linkAt(links []markdownLinkSpan, index int) (markdownLinkSpan, bool) {
	for _, link := range links {
		if link.Start == index {
			return link, true
		}
	}
	return markdownLinkSpan{}, false
}

// codeSpanAt returns the code span containing index, when one does.
func codeSpanAt(spans []codeSpan, index int) (codeSpan, bool) {
	for _, span := range spans {
		if span.Start <= index && index < span.End {
			return span, true
		}
	}
	return codeSpan{}, false
}

// referenceAt matches one reference starting at index, requiring the reference to
// end on a word boundary. The caller checks the start boundary.
func referenceAt(line string, index int) (end int, kind dataquality.ReferenceKind, workspace, id string, ok bool) {
	if match := fullReference.FindStringSubmatchIndex(line[index:]); match != nil && match[0] == 0 {
		end = index + match[1]
		if end == len(line) || !isReferenceByte(line[end]) {
			return end, ownerReferenceKindByName[line[index+match[4]:index+match[5]]],
				line[index+match[2] : index+match[3]], line[index+match[6] : index+match[7]], true
		}
	}
	if match := shortReference.FindStringSubmatchIndex(line[index:]); match != nil && match[0] == 0 {
		end = index + match[1]
		if end == len(line) || !isReferenceByte(line[end]) {
			return end, ownerReferenceKindByName[line[index+match[2]:index+match[3]]],
				"", line[index+match[4] : index+match[5]], true
		}
	}
	return 0, 0, "", "", false
}

// citationAt matches one public citation token (#125) starting at index. It
// requires a word boundary before the marker, a positive number without leading
// zeros, and a boundary after the digits, so C#125, ##125, #012, #125abc and a
// hexadecimal colour are not citations. The caller has already stepped over code
// spans, links and URLs.
func citationAt(line string, index int) (end int, number int64, ok bool) {
	if index < 0 || index >= len(line) || line[index] != '#' {
		return 0, 0, false
	}
	if index > 0 {
		previous := line[index-1]
		if previous == '#' || isReferenceByte(previous) {
			return 0, 0, false
		}
	}
	scan := index + 1
	if scan >= len(line) || line[scan] < '0' || line[scan] > '9' {
		return 0, 0, false
	}
	if line[scan] == '0' {
		return 0, 0, false
	}
	var value int64
	digits := 0
	for scan < len(line) && line[scan] >= '0' && line[scan] <= '9' {
		if digits >= 18 {
			return 0, 0, false
		}
		value = value*10 + int64(line[scan]-'0')
		digits++
		scan++
	}
	if scan < len(line) && (line[scan] == '#' || isReferenceByte(line[scan])) {
		return 0, 0, false
	}
	return scan, value, true
}

// citationTokenText parses a value that is exactly one citation token ("#125"),
// which is how the normalizer writes the link text; a label with anything around
// the number is not a citation.
func citationTokenText(value string) (int64, bool) {
	if !strings.HasPrefix(value, "#") {
		return 0, false
	}
	end, number, ok := citationAt(value, 0)
	if !ok || end != len(value) {
		return 0, false
	}
	return number, true
}

// exactReference matches a reference that is the whole string, which is how a code
// span names one.
func exactReference(value string) (kind dataquality.ReferenceKind, workspace, id string, ok bool) {
	if match := fullReference.FindStringSubmatchIndex(value); match != nil &&
		match[0] == 0 && match[1] == len(value) {
		return ownerReferenceKindByName[value[match[4]:match[5]]],
			value[match[2]:match[3]], value[match[6]:match[7]], true
	}
	if match := shortReference.FindStringSubmatchIndex(value); match != nil &&
		match[0] == 0 && match[1] == len(value) {
		return ownerReferenceKindByName[value[match[2]:match[3]]], "", value[match[4]:match[5]], true
	}
	return 0, "", "", false
}

// referenceFromDestination reads the quality resource a markdown link points at: a
// short/full resource name or a known detail route.
func referenceFromDestination(destination string) (kind dataquality.ReferenceKind, workspace, id string, ok bool) {
	destination = strings.TrimSpace(destination)
	// A model may copy an absolute URL of the app; the path is what names the
	// resource, and the server's own relative route is what the owner gets.
	destination = strings.ReplaceAll(destination, "%2F", "/")
	destination = strings.ReplaceAll(destination, "%2f", "/")
	if index := strings.Index(destination, "/data-quality/"); index > 0 {
		destination = destination[index:]
	}
	if match := suggestionRouteReference.FindStringSubmatch(destination); match != nil {
		return dataquality.ReferenceKindSuggestion, match[1], match[2], true
	}
	if match := referenceRoute.FindStringSubmatch(destination); match != nil {
		collection := match[3]
		if ownerReferenceRouteSegment[collection] != match[1] {
			return 0, "", "", false
		}
		return ownerReferenceKindByName[collection], match[2], match[4], true
	}
	return exactReference(destination)
}

// insideURL reports whether a bare reference at index belongs to a URL's query or
// fragment rather than to prose. Rewriting it would put a markdown link inside the
// URL the owner might need to copy.
func insideURL(line string, index int) bool {
	if index > 0 {
		switch line[index-1] {
		case '=', '&', '#', '?', ';':
			return true
		}
	}
	start := index
	for start > 0 && !strings.ContainsRune(" \t([<\"'", rune(line[start-1])) {
		start--
	}
	return strings.Contains(line[start:index], "://")
}

// isReferenceByte reports whether a byte may continue a resource name; it is what
// keeps a reference from matching inside a longer token.
func isReferenceByte(char byte) bool {
	switch {
	case char >= 'a' && char <= 'z':
		return true
	case char >= 'A' && char <= 'Z':
		return true
	case char >= '0' && char <= '9':
		return true
	case char == '_', char == '/', char == '-':
		return true
	default:
		return false
	}
}

func overlapsAny(start, end int, spans []codeSpan) bool {
	for _, span := range spans {
		if start < span.End && span.Start < end {
			return true
		}
	}
	return false
}

// capOwnerReferences keeps the first ownerReferenceLimit distinct references and
// drops later token occurrences of a dropped id. Resolution happens later; this is
// what bounds it.
func capOwnerReferences(tokens []ownerReferenceToken) []ownerReferenceToken {
	if len(tokens) == 0 {
		return nil
	}
	kept := make([]ownerReferenceToken, 0, len(tokens))
	seen := make(map[ownerReferenceKey]bool, len(tokens))
	for _, token := range tokens {
		key := token.key()
		if !seen[key] {
			if len(seen) >= ownerReferenceLimit {
				continue
			}
			seen[key] = true
		}
		kept = append(kept, token)
	}
	slices.SortFunc(kept, func(a, b ownerReferenceToken) int { return a.Start - b.Start })
	return kept
}

// resolveOwnerReferences resolves the quality resources a message names into their
// owner-facing references. It never fails the caller: an unreadable, out-of-scope
// or unknown reference is simply left out, and the raw text survives.
//
// A resource-name token is resolved by kind and id; a citation number is resolved
// through the quality_numbered_entity view first, because a number does not carry
// its kind. Both feed the same per-kind reads, so one message pays at most one
// query per kind, and a number the session may not read stays verbatim.
func (e *Engine) resolveOwnerReferences(ctx context.Context, session *store.QualityAgentSessionMessage, tokens []ownerReferenceToken) map[ownerReferenceKey]dataquality.Reference {
	references := map[ownerReferenceKey]dataquality.Reference{}
	keys := make([]ownerReferenceKey, 0, ownerReferenceLimit)
	seen := make(map[ownerReferenceKey]bool, len(tokens))
	for _, token := range tokens {
		key := token.key()
		if seen[key] {
			continue
		}
		if len(keys) >= ownerReferenceLimit {
			// The union of several ask fields can name more than one message should
			// resolve; the rest stays verbatim.
			continue
		}
		seen[key] = true
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return references
	}

	idsByKind := map[dataquality.ReferenceKind][]string{}
	numbers := make([]int64, 0, len(keys))
	for _, key := range keys {
		if key.Number > 0 {
			numbers = append(numbers, key.Number)
			continue
		}
		idsByKind[key.Kind] = append(idsByKind[key.Kind], key.ID)
	}
	numbersByKind := e.ownerReferenceNumbersByKind(ctx, numbers)

	// One kind failing to read must not cost the others their links: each helper logs
	// and returns what it could keep, and the caller leaves the rest as written.
	inScope := e.ownerReferenceScope(ctx, session)
	issues, _ := e.ownerReferenceIssues(ctx, session, inScope,
		idsByKind[dataquality.ReferenceKindIssue], numbersByKind[dataquality.ReferenceKindIssue])
	rules, _ := e.ownerReferenceRules(ctx, session, inScope,
		idsByKind[dataquality.ReferenceKindRule], numbersByKind[dataquality.ReferenceKindRule])
	executions, _ := e.ownerReferenceExecutions(ctx, session, inScope,
		idsByKind[dataquality.ReferenceKindExecution], numbersByKind[dataquality.ReferenceKindExecution])
	suggestions, _ := e.ownerReferenceSuggestions(ctx, session, inScope,
		idsByKind[dataquality.ReferenceKindSuggestion], numbersByKind[dataquality.ReferenceKindSuggestion])
	if len(issues) == 0 && len(rules) == 0 && len(executions) == 0 && len(suggestions) == 0 {
		return references
	}

	// The check title labels an issue and a run as well; one batch read serves both.
	ruleIDs := make([]int64, 0, len(issues)+len(executions))
	for _, issue := range issues {
		ruleIDs = append(ruleIDs, issue.RuleID)
	}
	for _, execution := range executions {
		ruleIDs = append(ruleIDs, execution.RuleID)
	}
	rulesByID, _ := e.ownerReferenceRuleHeads(ctx, ruleIDs)
	if rulesByID == nil {
		rulesByID = map[int64]*store.QualityRuleMessage{}
	}

	// A fetched row may have been named by a resource name, by a citation number or
	// by both; the same reference answers all of them, so both keys point at it.
	remember := func(nameKey ownerReferenceKey, reference dataquality.Reference) {
		references[nameKey] = reference
		if reference.Number > 0 {
			references[ownerReferenceKey{Number: reference.Number}] = reference
		}
	}

	for _, issue := range issues {
		path := dataquality.TargetPathFromGUID(issue.TargetGUID)
		title := ""
		if rule := rulesByID[issue.RuleID]; rule != nil {
			title = rule.Title
			// A scanned snapshot is never nil, but it can be the empty object; an empty
			// path must fall back to the identity the issue's GUID carries.
			if rule.TargetPath != nil && dataquality.TargetDisplayPath(rule.TargetPath) != "" {
				path = rule.TargetPath
			}
		}
		if reference, ok := dataquality.IssueReference(session.WorkspaceID, issue.ResourceID, title, path); ok {
			reference.Number = issue.Number
			remember(ownerReferenceKey{Kind: dataquality.ReferenceKindIssue, ID: issue.ResourceID}, reference)
		}
	}
	for _, rule := range rules {
		if reference, ok := dataquality.RuleReference(session.WorkspaceID, rule.ResourceID, rule.Title, rule.TargetPath); ok {
			reference.Number = rule.Number
			remember(ownerReferenceKey{Kind: dataquality.ReferenceKindRule, ID: rule.ResourceID}, reference)
		}
	}
	for _, execution := range executions {
		path := execution.TargetPath
		if path == nil || dataquality.TargetDisplayPath(path) == "" {
			path = dataquality.TargetPathFromGUID(execution.TargetGUID)
		}
		title := ""
		if rule := rulesByID[execution.RuleID]; rule != nil {
			title = rule.Title
		}
		at := execution.FinishedAt
		if at.IsZero() {
			at = execution.StartedAt
		}
		resourceID := strconv.FormatInt(execution.ID, 10)
		if reference, ok := dataquality.ExecutionReference(session.WorkspaceID, resourceID, title, path,
			shortEnum(execution.Status.String(), "QUALITY_STATUS_"),
			shortEnum(execution.State.String(), "QUALITY_EXECUTION_STATE_"), at); ok {
			reference.Number = execution.Number
			remember(ownerReferenceKey{Kind: dataquality.ReferenceKindExecution, ID: resourceID}, reference)
		}
	}
	if len(suggestions) > 0 && session.AgentID > 0 {
		agent, agentErr := e.store.GetQualityAgentByID(ctx, session.AgentID)
		if agentErr == nil && agent != nil && agent.ResourceID != "" {
			for _, suggestion := range suggestions {
				path := dataquality.TargetPathFromGUID(suggestion.TargetGUID)
				title := suggestion.Payload.GetRule().GetTitle()
				if reference, ok := dataquality.SuggestionReference(session.WorkspaceID, agent.ResourceID,
					suggestion.ResourceID, title, path); ok {
					reference.Number = suggestion.Number
					remember(ownerReferenceKey{Kind: dataquality.ReferenceKindSuggestion, ID: suggestion.ResourceID}, reference)
				}
			}
		}
	}
	return references
}

// ownerReferenceNumbersByKind maps citation numbers to the reference kind of the
// entity each names. The quality_numbered_entity view is the one place that knows
// a number's kind; an unknown number is simply absent, which leaves its token
// verbatim.
func (e *Engine) ownerReferenceNumbersByKind(ctx context.Context, numbers []int64) map[dataquality.ReferenceKind][]int64 {
	byKind := map[dataquality.ReferenceKind][]int64{}
	if len(numbers) == 0 {
		return byKind
	}
	entities, err := e.store.FindQualityNumberedEntities(ctx, numbers)
	if err != nil {
		slog.Debug("failed to resolve owner-facing citation numbers", slog.Any("error", err))
		return byKind
	}
	// One sequence allocates every number, so two view rows for one number is a data
	// inconsistency. The token stays verbatim rather than resolving to a guess.
	counts := make(map[int64]int, len(entities))
	for _, entity := range entities {
		counts[entity.Number]++
	}
	for _, entity := range entities {
		if counts[entity.Number] > 1 {
			slog.Error("a quality citation number resolved to more than one entity",
				slog.Int64("number", entity.Number))
			continue
		}
		kind := ownerReferenceKindOfEntity(entity.Kind)
		if kind == dataquality.ReferenceKindUnspecified {
			continue
		}
		byKind[kind] = append(byKind[kind], entity.Number)
	}
	return byKind
}

// ownerReferenceKindOfEntity maps the view's kind column to a reference kind. An
// unknown kind is not rendered rather than guessed.
func ownerReferenceKindOfEntity(kind store.QualityEntityKind) dataquality.ReferenceKind {
	switch kind {
	case store.QualityEntityKindIssue:
		return dataquality.ReferenceKindIssue
	case store.QualityEntityKindExecution:
		return dataquality.ReferenceKindExecution
	case store.QualityEntityKindSuggestion:
		return dataquality.ReferenceKindSuggestion
	case store.QualityEntityKindRule:
		return dataquality.ReferenceKindRule
	default:
		return dataquality.ReferenceKindUnspecified
	}
}

// ownerReferenceIssues reads the issues a message names, keeping only the targets
// the session may already read.
func (e *Engine) ownerReferenceIssues(ctx context.Context, session *store.QualityAgentSessionMessage, inScope func(string) bool, ids []string, numbers []int64) ([]*store.QualityIssueMessage, error) {
	if len(ids) == 0 && len(numbers) == 0 {
		return nil, nil
	}
	// A store filter ANDs its predicates, so one read could not match both a
	// resource id and a number; the two reference forms are alternatives. Reading
	// each form separately also keeps a mixed message working when only one of its
	// forms resolves.
	found := make(map[int64]*store.QualityIssueMessage, len(ids)+len(numbers))
	reads := []*store.FindQualityIssueMessage{}
	if len(ids) > 0 {
		reads = append(reads, &store.FindQualityIssueMessage{ResourceIDs: ids})
	}
	if len(numbers) > 0 {
		reads = append(reads, &store.FindQualityIssueMessage{Numbers: numbers})
	}
	for _, find := range reads {
		issues, err := e.store.ListQualityIssues(ctx, find)
		if err != nil {
			slog.Debug("failed to resolve owner-facing issue references",
				slog.String("session", session.ResourceID), slog.Any("error", err))
			return nil, err
		}
		for _, issue := range issues {
			if issue != nil {
				found[issue.ID] = issue
			}
		}
	}
	kept := make([]*store.QualityIssueMessage, 0, len(found))
	for _, issue := range found {
		if inScope(issue.TargetGUID) {
			kept = append(kept, issue)
		}
	}
	return kept, nil
}

// ownerReferenceRules reads the checks a message names. Archived and soft-deleted
// heads are kept: a check that was deleted after the wake read it is still what the
// message is about. Its route still opens the check's target workspace; the target
// page drops the drawer of a check it no longer lists, so the link degrades to the
// workspace rather than to a missing page.
func (e *Engine) ownerReferenceRules(ctx context.Context, session *store.QualityAgentSessionMessage, inScope func(string) bool, ids []string, numbers []int64) ([]*store.QualityRuleMessage, error) {
	if len(ids) == 0 && len(numbers) == 0 {
		return nil, nil
	}
	// The two reference forms are alternatives, not one ANDed filter (a store
	// filter ANDs its predicates).
	limit := len(ids) + len(numbers)
	found := make(map[int64]*store.QualityRuleMessage, limit)
	reads := []*store.FindQualityRuleMessage{}
	if len(ids) > 0 {
		reads = append(reads, &store.FindQualityRuleMessage{
			ResourceIDs:     ids,
			IncludeDeleted:  true,
			IncludeArchived: true,
			Limit:           &limit,
		})
	}
	if len(numbers) > 0 {
		reads = append(reads, &store.FindQualityRuleMessage{
			Numbers:         numbers,
			IncludeDeleted:  true,
			IncludeArchived: true,
			Limit:           &limit,
		})
	}
	for _, find := range reads {
		rules, err := e.store.ListQualityRules(ctx, find)
		if err != nil {
			slog.Debug("failed to resolve owner-facing check references",
				slog.String("session", session.ResourceID), slog.Any("error", err))
			return nil, err
		}
		for _, rule := range rules {
			if rule != nil {
				found[rule.ID] = rule
			}
		}
	}
	kept := make([]*store.QualityRuleMessage, 0, len(found))
	for _, rule := range found {
		if inScope(rule.TargetGUID) {
			kept = append(kept, rule)
		}
	}
	return kept, nil
}

// ownerReferenceExecutions reads the runs a message names. The public resource id of
// a run is its row id, so the batch is parsed into row ids first.
func (e *Engine) ownerReferenceExecutions(ctx context.Context, session *store.QualityAgentSessionMessage, inScope func(string) bool, ids []string, numbers []int64) ([]*store.QualityExecutionMessage, error) {
	if len(ids) == 0 && len(numbers) == 0 {
		return nil, nil
	}
	executionIDs := make([]int64, 0, len(ids))
	for _, id := range ids {
		executionID, err := strconv.ParseInt(id, 10, 64)
		if err != nil || executionID <= 0 {
			continue
		}
		executionIDs = append(executionIDs, executionID)
	}
	if len(executionIDs) == 0 && len(numbers) == 0 {
		return nil, nil
	}
	// The two reference forms are alternatives, not one ANDed filter (a store
	// filter ANDs its predicates).
	found := make(map[int64]*store.QualityExecutionMessage, len(executionIDs)+len(numbers))
	reads := []*store.FindQualityExecutionMessage{}
	if len(executionIDs) > 0 {
		reads = append(reads, &store.FindQualityExecutionMessage{IDs: executionIDs})
	}
	if len(numbers) > 0 {
		reads = append(reads, &store.FindQualityExecutionMessage{Numbers: numbers})
	}
	for _, find := range reads {
		executions, err := e.store.ListQualityExecutions(ctx, find)
		if err != nil {
			slog.Debug("failed to resolve owner-facing run references",
				slog.String("session", session.ResourceID), slog.Any("error", err))
			return nil, err
		}
		for _, execution := range executions {
			if execution != nil {
				found[execution.ID] = execution
			}
		}
	}
	kept := make([]*store.QualityExecutionMessage, 0, len(found))
	for _, execution := range found {
		if inScope(execution.TargetGUID) {
			kept = append(kept, execution)
		}
	}
	return kept, nil
}

// ownerReferenceSuggestions reads the agent's own drafts a message names. A draft
// proposed by a person or another agent is not this conversation's to open, so the
// read is filtered by the proposing agent as well as by id.
func (e *Engine) ownerReferenceSuggestions(ctx context.Context, session *store.QualityAgentSessionMessage, inScope func(string) bool, ids []string, numbers []int64) ([]*store.QualitySuggestionMessage, error) {
	if (len(ids) == 0 && len(numbers) == 0) || session.AgentID <= 0 {
		return nil, nil
	}
	agentID := session.AgentID
	limit := len(ids) + len(numbers)
	// The two reference forms are alternatives, not one ANDed filter (a store
	// filter ANDs its predicates).
	found := make(map[int64]*store.QualitySuggestionMessage, limit)
	reads := []*store.FindQualitySuggestionMessage{}
	if len(ids) > 0 {
		reads = append(reads, &store.FindQualitySuggestionMessage{
			ResourceIDs: ids,
			AgentID:     &agentID,
			Limit:       &limit,
		})
	}
	if len(numbers) > 0 {
		reads = append(reads, &store.FindQualitySuggestionMessage{
			Numbers: numbers,
			AgentID: &agentID,
			Limit:   &limit,
		})
	}
	for _, find := range reads {
		suggestions, err := e.store.ListQualitySuggestions(ctx, find)
		if err != nil {
			slog.Debug("failed to resolve owner-facing draft references",
				slog.String("session", session.ResourceID), slog.Any("error", err))
			return nil, err
		}
		for _, suggestion := range suggestions {
			if suggestion == nil || suggestion.AgentID == nil || *suggestion.AgentID != agentID {
				continue
			}
			found[suggestion.ID] = suggestion
		}
	}
	kept := make([]*store.QualitySuggestionMessage, 0, len(found))
	for _, suggestion := range found {
		if inScope(suggestion.TargetGUID) {
			kept = append(kept, suggestion)
		}
	}
	return kept, nil
}

// ownerReferenceRuleHeads reads the check titles and target snapshots of the rules
// the issues and runs name. Unlike ownerReferenceRules, a missing head is allowed:
// the issue or run still names the check by its own evidence.
func (e *Engine) ownerReferenceRuleHeads(ctx context.Context, ids []int64) (map[int64]*store.QualityRuleMessage, error) {
	if len(ids) == 0 {
		return map[int64]*store.QualityRuleMessage{}, nil
	}
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	rules, err := e.store.ListQualityRulesByIDs(ctx, unique)
	if err != nil {
		slog.Debug("failed to read the rules of owner-facing references",
			slog.Any("error", err))
		return nil, err
	}
	byID := make(map[int64]*store.QualityRuleMessage, len(rules))
	for _, rule := range rules {
		if rule != nil {
			byID[rule.ID] = rule
		}
	}
	return byID, nil
}

// shortEnum trims a proto enum name to its short form and drops UNSPECIFIED.
func shortEnum(name, prefix string) string {
	name = strings.TrimPrefix(name, prefix)
	if name == "UNSPECIFIED" {
		return ""
	}
	return name
}

// ownerReferenceScope returns the session's target-scope check, memoized per target:
// one owner-facing text can name several references on the same target, and the
// lead's guard is one enrollment read. Normalization must not turn a hallucinated id
// into a readable title for a target the agent was never delegated: the target
// session is bound to its one target, and the lead reuses the enrollment rule its
// other reads use.
func (e *Engine) ownerReferenceScope(ctx context.Context, session *store.QualityAgentSessionMessage) func(string) bool {
	known := make(map[string]bool)
	return func(targetGUID string) bool {
		if targetGUID == "" {
			return false
		}
		if allowed, seen := known[targetGUID]; seen {
			return allowed
		}
		allowed := false
		if !isLeadSession(session) {
			allowed = targetGUID == session.TargetGUID
		} else {
			allowed = e.requireLeadTarget(ctx, session, targetGUID) == nil
		}
		known[targetGUID] = allowed
		return allowed
	}
}

// escapeMarkdownLabel makes one label safe inside markdown link text. A rule title
// is free user text, so brackets, backticks and angle brackets would otherwise
// break the link or turn its label into markup.
var markdownLabelEscaper = strings.NewReplacer(
	`\`, `\\`,
	`[`, `\[`,
	`]`, `\]`,
	"`", "\\`",
	`<`, `\<`,
	`>`, `\>`,
	`|`, `\|`,
	"\n", " ",
	"\r", " ",
)

func escapeMarkdownLabel(label string) string {
	return markdownLabelEscaper.Replace(label)
}

// renderOwnerMarkdown replaces each resolved token with a markdown link to its
// canonical route; an unresolved token keeps the text the model wrote.
//
// The link text is the citation number whenever the entity has one, no matter
// which form the model wrote: a #125 token, a short resource name, a full name, a
// detail-route link or an inline-code name all reach the owner as [#125](route).
// The label is only the fallback for a row numbered before the numbering
// migration; a model that still writes a resource name must not bring the long
// label back into owner-facing prose.
func renderOwnerMarkdown(text string, tokens []ownerReferenceToken, references map[ownerReferenceKey]dataquality.Reference) string {
	if len(tokens) == 0 {
		return text
	}
	var builder strings.Builder
	builder.Grow(len(text) + 64*len(tokens))
	previous := 0
	for _, token := range tokens {
		if token.Start < previous || token.End > len(text) {
			continue
		}
		_, _ = builder.WriteString(text[previous:token.Start])
		if reference, ok := references[token.key()]; ok {
			number := reference.Number
			if number == 0 {
				number = token.Number
			}
			_, _ = builder.WriteString("[")
			if number > 0 {
				// The number is the public identity: one link text for every form the
				// model can write, so the owner reads a citation, not a label.
				_, _ = builder.WriteString("#")
				_, _ = builder.WriteString(strconv.FormatInt(number, 10))
			} else {
				_, _ = builder.WriteString(escapeMarkdownLabel(reference.Label))
			}
			_, _ = builder.WriteString("](")
			_, _ = builder.WriteString(reference.Path)
			_, _ = builder.WriteString(")")
		} else if token.Number > 0 {
			// An unresolved citation keeps the text as written; when the text is a link
			// a previous normalization wrote, stripping it would break idempotency.
			_, _ = builder.WriteString(text[token.Start:token.End])
		} else {
			// A model-authored link to a resource that does not resolve keeps its label
			// instead of a dead link; a bare token is written through unchanged.
			_, _ = builder.WriteString(stripMarkdownLinks(text[token.Start:token.End]))
		}
		previous = token.End
	}
	_, _ = builder.WriteString(text[previous:])
	return builder.String()
}

// renderOwnerPlain renders the plain-text form the notification and the ask detail
// need: a reference becomes its citation number (or its label for a row numbered
// before the numbering migration), and every markdown link (not only a resolved
// one) degrades to its label so plain surfaces never show link syntax.
func renderOwnerPlain(text string, tokens []ownerReferenceToken, references map[ownerReferenceKey]dataquality.Reference) string {
	var builder strings.Builder
	builder.Grow(len(text))
	previous := 0
	for _, token := range tokens {
		if token.Start < previous || token.End > len(text) {
			continue
		}
		_, _ = builder.WriteString(stripMarkdownLinks(text[previous:token.Start]))
		if reference, ok := references[token.key()]; ok {
			number := reference.Number
			if number == 0 {
				number = token.Number
			}
			if number > 0 {
				// The same identity as the rendered link, so the notification and the
				// conversation name the entity the same way.
				_, _ = builder.WriteString("#")
				_, _ = builder.WriteString(strconv.FormatInt(number, 10))
			} else {
				_, _ = builder.WriteString(reference.Label)
			}
		} else {
			// A citation is not link markup: a plain surface keeps "#125" (and strips the
			// link syntax of a citation link a previous pass stored).
			_, _ = builder.WriteString(stripMarkdownLinks(text[token.Start:token.End]))
		}
		previous = token.End
	}
	_, _ = builder.WriteString(stripMarkdownLinks(text[previous:]))
	return builder.String()
}

// stripMarkdownLinks degrades each markdown link to its label. Plain owner surfaces
// interpolate prose into a notification title or a text block, where link syntax
// would be shown literally.
func stripMarkdownLinks(text string) string {
	if !strings.Contains(text, "](") && !strings.Contains(text, "![") {
		return text
	}
	var builder strings.Builder
	for _, line := range strings.SplitAfter(text, "\n") {
		_, _ = builder.WriteString(stripMarkdownLinksLine(line))
	}
	return builder.String()
}

// stripMarkdownLinksLine degrades one line's links to their labels. A link inside an
// inline code span is code and stays as written.
func stripMarkdownLinksLine(line string) string {
	links := markdownLinkSpans(line, inlineCodeSpans(line))
	if len(links) == 0 {
		return line
	}
	var builder strings.Builder
	previous := 0
	for _, link := range links {
		if link.Start < previous {
			continue
		}
		_, _ = builder.WriteString(line[previous:link.Start])
		_, _ = builder.WriteString(link.Label)
		previous = link.End
	}
	_, _ = builder.WriteString(line[previous:])
	return builder.String()
}

// normalizeOwnerText renders one owner-facing model text in both forms: markdown
// for the conversation and the ask card, plain for notifications and text fields.
// It never fails the caller: an unresolvable reference stays as written.
func (e *Engine) normalizeOwnerText(ctx context.Context, session *store.QualityAgentSessionMessage, text string) (markdown, plain string) {
	forms := e.normalizeOwnerTexts(ctx, session, []string{text})
	return forms[0][0], forms[0][1]
}

// normalizeOwnerTexts renders several model fields that share one reference set —
// the questions, headers and details of one ask — while resolving that set once.
func (e *Engine) normalizeOwnerTexts(ctx context.Context, session *store.QualityAgentSessionMessage, texts []string) [][2]string {
	parsed := make([][]ownerReferenceToken, len(texts))
	resolvable := make([]ownerReferenceToken, 0)
	for index, text := range texts {
		parsed[index] = parseOwnerReferences(text, session.WorkspaceID)
		resolvable = append(resolvable, parsed[index]...)
	}
	references := e.resolveOwnerReferences(ctx, session, resolvable)
	forms := make([][2]string, len(texts))
	for index, text := range texts {
		forms[index] = [2]string{
			renderOwnerMarkdown(text, parsed[index], references),
			renderOwnerPlain(text, parsed[index], references),
		}
	}
	return forms
}

// normalizeAskQuestions re-renders the model's ask into the form each owner
// surface needs: the question is markdown (the card renders markdown), the header
// and detail are plain text (the card renders them as text), and the notification
// summary carries no markup. The rewritten ask is validated again; if the rewrite
// cannot satisfy the ask's invariants, the raw ask is returned unchanged so
// normalization never loses an ask.
func (e *Engine) normalizeAskQuestions(ctx context.Context, session *store.QualityAgentSessionMessage, raw []*storepb.QualityAgentAskQuestion) (normalized []*storepb.QualityAgentAskQuestion, summaryMarkdown, summaryPlain string, ok bool) {
	texts := make([]string, 0, len(raw)*3)
	for _, question := range raw {
		texts = append(texts, question.GetQuestion(), question.GetHeader(), question.GetDetail())
	}
	forms := e.normalizeOwnerTexts(ctx, session, texts)
	normalized = make([]*storepb.QualityAgentAskQuestion, 0, len(raw))
	questionMarkdown := make([]string, 0, len(raw))
	questionPlain := make([]string, 0, len(raw))
	for index, question := range raw {
		markdown, plain := forms[index*3][0], forms[index*3][1]
		normalized = append(normalized, &storepb.QualityAgentAskQuestion{
			Id:          question.GetId(),
			Header:      forms[index*3+1][1],
			Question:    markdown,
			Detail:      forms[index*3+2][1],
			Options:     question.GetOptions(),
			MultiSelect: question.GetMultiSelect(),
			Requests:    question.GetRequests(),
		})
		questionMarkdown = append(questionMarkdown, markdown)
		questionPlain = append(questionPlain, plain)
	}
	if err := dataquality.ValidateAskQuestions(normalized); err != nil {
		slog.Debug("kept the raw ask: normalized questions failed validation",
			slog.String("session", session.ResourceID), slog.Any("error", err))
		rawSummary := askSummary(raw)
		return raw, rawSummary, stripMarkdownLinks(rawSummary), false
	}
	return normalized, strings.Join(questionMarkdown, "\n\n"), strings.Join(questionPlain, "\n\n"), true
}
