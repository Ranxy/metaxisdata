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
const ownerReferenceLimit = 8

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
	// A markdown link. Owner surfaces render markdown, so a model-authored link is
	// the second shape a reference can take.
	markdownLink = regexp.MustCompile(`\[([^\[\]]{0,300})\]\(([^()\s]{1,400})\)`)
)

// ownerReferenceToken is one recognized quality resource name and the byte range it
// occupies. A token that spans a whole markdown link replaces the link, so the
// model's own (possibly stale) destination never reaches the owner.
type ownerReferenceToken struct {
	Start, End int
	Kind       dataquality.ReferenceKind
	Workspace  string
	ID         string
}

// ownerReferenceKey is the resolved identity of one token.
type ownerReferenceKey struct {
	Kind dataquality.ReferenceKind
	ID   string
}

func (token ownerReferenceToken) key() ownerReferenceKey {
	return ownerReferenceKey{Kind: token.Kind, ID: token.ID}
}

// parseOwnerReferences finds the quality references an owner-facing text names. It
// skips fenced code blocks and inline code spans (except a span whose whole content
// is one reference, which is the shape a model usually writes), and treats a
// markdown link whose destination is a resource name or a known detail route as one
// reference.
func parseOwnerReferences(text, workspaceID string) []ownerReferenceToken {
	if !strings.Contains(text, "quality") {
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

// markdownLinkSpan is one markdown link on a line; a link whose destination names a
// quality resource is a reference spanning the whole link.
type markdownLinkSpan struct {
	Start, End int
	Kind       dataquality.ReferenceKind
	Workspace  string
	Reference  bool
	ID         string
}

func markdownLinkSpans(line string, workspaces []codeSpan) []markdownLinkSpan {
	matches := markdownLink.FindAllStringSubmatchIndex(line, -1)
	if len(matches) == 0 {
		return nil
	}
	spans := make([]markdownLinkSpan, 0, len(matches))
	for _, match := range matches {
		// A link inside a code span is code, not a link.
		if overlapsAny(match[0], match[1], workspaces) {
			continue
		}
		span := markdownLinkSpan{Start: match[0], End: match[1]}
		if destinationStart, destinationEnd := match[4], match[5]; destinationStart >= 0 {
			if kind, workspace, id, ok := referenceFromDestination(line[destinationStart:destinationEnd]); ok {
				span.Kind = kind
				span.Workspace = workspace
				span.ID = id
				span.Reference = true
			}
		}
		spans = append(spans, span)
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
				tokens = append(tokens, ownerReferenceToken{
					Start: base + link.Start, End: base + link.End,
					Kind: link.Kind, Workspace: link.Workspace, ID: link.ID,
				})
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
	if match := referenceRoute.FindStringSubmatch(destination); match != nil {
		collection := match[3]
		if ownerReferenceRouteSegment[collection] != match[1] {
			return 0, "", "", false
		}
		return ownerReferenceKindByName[collection], match[2], match[4], true
	}
	return exactReference(destination)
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
	for _, key := range keys {
		idsByKind[key.Kind] = append(idsByKind[key.Kind], key.ID)
	}

	// One kind failing to read must not cost the others their links: each helper logs
	// and returns what it could keep, and the caller leaves the rest as written.
	issues, _ := e.ownerReferenceIssues(ctx, session, idsByKind[dataquality.ReferenceKindIssue])
	rules, _ := e.ownerReferenceRules(ctx, session, idsByKind[dataquality.ReferenceKindRule])
	executions, _ := e.ownerReferenceExecutions(ctx, session, idsByKind[dataquality.ReferenceKindExecution])
	suggestions, _ := e.ownerReferenceSuggestions(ctx, session, idsByKind[dataquality.ReferenceKindSuggestion])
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

	for _, issue := range issues {
		path := dataquality.TargetPathFromGUID(issue.TargetGUID)
		title := ""
		if rule := rulesByID[issue.RuleID]; rule != nil {
			title = rule.Title
			if rule.TargetPath != nil {
				path = rule.TargetPath
			}
		}
		if reference, ok := dataquality.IssueReference(session.WorkspaceID, issue.ResourceID, title, path); ok {
			references[ownerReferenceKey{Kind: dataquality.ReferenceKindIssue, ID: issue.ResourceID}] = reference
		}
	}
	for _, rule := range rules {
		if reference, ok := dataquality.RuleReference(session.WorkspaceID, rule.ResourceID, rule.Title, rule.TargetPath); ok {
			references[ownerReferenceKey{Kind: dataquality.ReferenceKindRule, ID: rule.ResourceID}] = reference
		}
	}
	for _, execution := range executions {
		path := execution.TargetPath
		if path == nil {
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
			references[ownerReferenceKey{Kind: dataquality.ReferenceKindExecution, ID: resourceID}] = reference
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
					references[ownerReferenceKey{Kind: dataquality.ReferenceKindSuggestion, ID: suggestion.ResourceID}] = reference
				}
			}
		}
	}
	return references
}

// ownerReferenceIssues reads the issues a message names, keeping only the targets
// the session may already read.
func (e *Engine) ownerReferenceIssues(ctx context.Context, session *store.QualityAgentSessionMessage, ids []string) ([]*store.QualityIssueMessage, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	issues, err := e.store.ListQualityIssues(ctx, &store.FindQualityIssueMessage{ResourceIDs: ids})
	if err != nil {
		slog.Debug("failed to resolve owner-facing issue references",
			slog.String("session", session.ResourceID), slog.Any("error", err))
		return nil, err
	}
	kept := make([]*store.QualityIssueMessage, 0, len(issues))
	for _, issue := range issues {
		if issue != nil && e.ownerReferenceInScope(ctx, session, issue.TargetGUID) {
			kept = append(kept, issue)
		}
	}
	return kept, nil
}

// ownerReferenceRules reads the checks a message names. Archived and soft-deleted
// heads are kept: a check that was deleted after the wake read it is still what the
// message is about, and the route falls back to the checks directory.
func (e *Engine) ownerReferenceRules(ctx context.Context, session *store.QualityAgentSessionMessage, ids []string) ([]*store.QualityRuleMessage, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	limit := len(ids)
	rules, err := e.store.ListQualityRules(ctx, &store.FindQualityRuleMessage{
		ResourceIDs:     ids,
		IncludeDeleted:  true,
		IncludeArchived: true,
		Limit:           &limit,
	})
	if err != nil {
		slog.Debug("failed to resolve owner-facing check references",
			slog.String("session", session.ResourceID), slog.Any("error", err))
		return nil, err
	}
	kept := make([]*store.QualityRuleMessage, 0, len(rules))
	for _, rule := range rules {
		if rule != nil && e.ownerReferenceInScope(ctx, session, rule.TargetGUID) {
			kept = append(kept, rule)
		}
	}
	return kept, nil
}

// ownerReferenceExecutions reads the runs a message names. The public resource id of
// a run is its row id, so the read is by row.
func (e *Engine) ownerReferenceExecutions(ctx context.Context, session *store.QualityAgentSessionMessage, ids []string) ([]*store.QualityExecutionMessage, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	kept := make([]*store.QualityExecutionMessage, 0, len(ids))
	for _, id := range ids {
		executionID, err := strconv.ParseInt(id, 10, 64)
		if err != nil || executionID <= 0 {
			continue
		}
		execution, err := e.store.GetQualityExecution(ctx, executionID)
		if err != nil {
			slog.Debug("failed to resolve an owner-facing run reference",
				slog.String("session", session.ResourceID), slog.Any("error", err))
			return nil, err
		}
		if execution != nil && e.ownerReferenceInScope(ctx, session, execution.TargetGUID) {
			kept = append(kept, execution)
		}
	}
	return kept, nil
}

// ownerReferenceSuggestions reads the agent's own drafts a message names. A draft
// proposed by a person or another agent is not this conversation's to open.
func (e *Engine) ownerReferenceSuggestions(ctx context.Context, session *store.QualityAgentSessionMessage, ids []string) ([]*store.QualitySuggestionMessage, error) {
	if len(ids) == 0 || session.AgentID <= 0 {
		return nil, nil
	}
	agentID := session.AgentID
	one := 1
	kept := make([]*store.QualitySuggestionMessage, 0, len(ids))
	for _, id := range ids {
		resourceID := id
		rows, err := e.store.ListQualitySuggestions(ctx, &store.FindQualitySuggestionMessage{
			ResourceID: &resourceID,
			AgentID:    &agentID,
			Limit:      &one,
		})
		if err != nil {
			slog.Debug("failed to resolve an owner-facing draft reference",
				slog.String("session", session.ResourceID), slog.Any("error", err))
			return nil, err
		}
		for _, suggestion := range rows {
			if suggestion == nil || suggestion.AgentID == nil || *suggestion.AgentID != agentID {
				continue
			}
			if e.ownerReferenceInScope(ctx, session, suggestion.TargetGUID) {
				kept = append(kept, suggestion)
			}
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

// ownerReferenceInScope reports whether the session may already read the target the
// reference names. Normalization must not turn a hallucinated id into a readable
// title for a target the agent was never delegated: the target session is bound to
// its one target, and the lead reuses the enrollment rule its other reads use.
func (e *Engine) ownerReferenceInScope(ctx context.Context, session *store.QualityAgentSessionMessage, targetGUID string) bool {
	if targetGUID == "" {
		return false
	}
	if !isLeadSession(session) {
		return targetGUID == session.TargetGUID
	}
	return e.requireLeadTarget(ctx, session, targetGUID) == nil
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
	"\n", " ",
	"\r", " ",
)

func escapeMarkdownLabel(label string) string {
	return markdownLabelEscaper.Replace(label)
}

// renderOwnerMarkdown replaces each resolved token with a markdown link to its
// canonical route; an unresolved token keeps the text the model wrote.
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
			_, _ = builder.WriteString("[")
			_, _ = builder.WriteString(escapeMarkdownLabel(reference.Label))
			_, _ = builder.WriteString("](")
			_, _ = builder.WriteString(reference.Path)
			_, _ = builder.WriteString(")")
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
// need: a reference becomes its label, and every markdown link (not only a resolved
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
			_, _ = builder.WriteString(reference.Label)
		} else {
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
	if !strings.Contains(text, "](") {
		return text
	}
	return markdownLink.ReplaceAllString(text, "$1")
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
