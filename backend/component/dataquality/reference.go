package dataquality

import (
	"strings"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// ReferenceKind names the kind of quality resource an owner-facing reference
// points at: a problem-ledger issue, a check, one run of a check, or a check draft.
type ReferenceKind int

const (
	ReferenceKindUnspecified ReferenceKind = iota
	// ReferenceIssue is one problem-ledger row.
	ReferenceKindIssue
	// ReferenceRule is one check (the mutable rule head).
	ReferenceKindRule
	// ReferenceExecution is one run of a check.
	ReferenceKindExecution
	// ReferenceSuggestion is one check draft waiting in the review queue.
	ReferenceKindSuggestion
)

// Bounds of one reference label. A rule title is free user text and the target
// path is a display snapshot, so the label is bounded before it reaches a tool
// result, a message or a notification.
const (
	maxReferenceTitleRunes = 80
	maxReferenceLabelBytes = 240
)

// Reference is one resolved quality resource reference: the readable label an
// owner sees and the in-app route the app opens. The server is its only producer,
// so a model can neither invent a route nor name a check it did not read.
type Reference struct {
	Kind ReferenceKind
	// Number is the public citation number an owner writes as "#125". Constructors
	// leave it zero; a resolver fills it from the numbered row, whatever form the
	// token was written in, which is how the renderer keys the reference map.
	Number int64
	// ResourceID is the bare resource id, e.g. "Rkur80IfwLi9".
	ResourceID string
	// Label is the readable identity, "<title> — <target path>", unescaped. It
	// survives in tool results and as the defensive fallback of a reference built
	// without a number; owner-facing citations render the number plus a short title.
	Label string
	// Path is the app route, e.g.
	// "/data-quality/issues/workspaces/ws/qualityIssues/Rkur80IfwLi9".
	Path string
}

// IssueReference builds one issue's reference. title is the rule's title and path
// its target snapshot; a missing title or path degrades to the other half, and a
// reference with neither is not rendered at all. Callers that cannot read the
// rule head pass TargetPathFromGUID instead of a nil path.
func IssueReference(workspaceID, resourceID, title string, path *storepb.QualityTargetPath) (Reference, bool) {
	return targetReference(ReferenceKindIssue, IssueReferencePath(workspaceID, resourceID),
		workspaceID, resourceID, title, path)
}

// RuleReference builds one check's reference. The rule route redirects to the
// target workspace with the check's drawer open, so it names the check a reader
// can edit rather than a standalone page.
func RuleReference(workspaceID, resourceID, title string, path *storepb.QualityTargetPath) (Reference, bool) {
	return targetReference(ReferenceKindRule, RuleReferencePath(workspaceID, resourceID),
		workspaceID, resourceID, title, path)
}

// ExecutionReference builds one run's reference. The run is told apart from its
// check by the verdict and the time it finished: a check that fails every hour
// produces many runs with the same title and target.
func ExecutionReference(workspaceID, resourceID, title string, path *storepb.QualityTargetPath, status, state string, at time.Time) (Reference, bool) {
	reference, ok := targetReference(ReferenceKindExecution, ExecutionReferencePath(workspaceID, resourceID),
		workspaceID, resourceID, title, path)
	if !ok {
		return Reference{}, false
	}
	if detail := executionReferenceDetail(status, state, at); detail != "" {
		reference.Label = BoundReferenceLabel(reference.Label + " — " + detail)
	}
	return reference, true
}

// SuggestionReference builds one draft's reference. It opens the agent's own draft
// queue with that draft selected: a draft lives in a review queue, not at a page of
// its own, and the owner may not hold the workspace suggest permission the global
// queue asks for.
func SuggestionReference(workspaceID, agentResourceID, resourceID, title string, path *storepb.QualityTargetPath) (Reference, bool) {
	if workspaceID == "" || agentResourceID == "" {
		return Reference{}, false
	}
	return targetReference(ReferenceKindSuggestion,
		SuggestionReferencePath(workspaceID, agentResourceID, resourceID),
		workspaceID, resourceID, title, path)
}

// SuggestionQueueReference builds a draft reference that opens the suggestion
// queue. A draft proposed by a person or by an analysis has no proposing agent, so
// there is no agent draft queue to focus; the queue is where a reviewer finds it.
func SuggestionQueueReference(workspaceID, resourceID, title string, path *storepb.QualityTargetPath) (Reference, bool) {
	return targetReference(ReferenceKindSuggestion, SuggestionQueueReferencePath(),
		workspaceID, resourceID, title, path)
}

// targetReference is the shared constructor of every target-scoped reference: the
// readable identity is the same, only the resource kind and its route differ.
func targetReference(kind ReferenceKind, route, workspaceID, resourceID, title string, path *storepb.QualityTargetPath) (Reference, bool) {
	label, ok := RenderReferenceLabel(title, path)
	if !ok || workspaceID == "" || resourceID == "" {
		return Reference{}, false
	}
	return Reference{
		Kind:       kind,
		ResourceID: resourceID,
		Label:      label,
		Path:       route,
	}, true
}

// IssueReferencePath is the app route of one issue.
func IssueReferencePath(workspaceID, resourceID string) string {
	return "/data-quality/issues/" + common.FormatWorkspace(workspaceID) + "/qualityIssues/" + resourceID
}

// RuleReferencePath is the app route of one check. The old per-rule page redirects
// to the target workspace and opens the check's drawer there.
func RuleReferencePath(workspaceID, resourceID string) string {
	return "/data-quality/rules/" + common.FormatWorkspace(workspaceID) + "/qualityRules/" + resourceID
}

// ExecutionReferencePath is the app route of one run.
func ExecutionReferencePath(workspaceID, resourceID string) string {
	return "/data-quality/executions/" + common.FormatWorkspace(workspaceID) + "/qualityExecutions/" + resourceID
}

// SuggestionQueueReferencePath is the app route of the suggestion queue.
func SuggestionQueueReferencePath() string {
	return "/data-quality/suggestions"
}

// SuggestionReferencePath opens the agent's draft queue with the draft selected.
// The queue is the draft's own page; the query is what makes the link land on the
// draft instead of the list.
func SuggestionReferencePath(workspaceID, agentResourceID, resourceID string) string {
	return "/data-quality/agents/" + workspaceID + "/" + agentResourceID +
		"/drafts?draft=" + common.FormatWorkspace(workspaceID) + "/qualitySuggestions/" + resourceID
}

// executionReferenceDetail renders the facts that tell one run from the next.
func executionReferenceDetail(status, state string, at time.Time) string {
	parts := make([]string, 0, 2)
	status = strings.TrimSpace(status)
	state = strings.TrimSpace(state)
	if status != "" {
		parts = append(parts, status)
	} else if state != "" {
		parts = append(parts, state)
	}
	if !at.IsZero() {
		parts = append(parts, at.UTC().Format("2006-01-02 15:04 UTC"))
	}
	return strings.Join(parts, " · ")
}

// RenderReferenceLabel renders the readable identity of one reference. The
// separator is an em dash rather than a word so the label stays language-neutral:
// the title and the path are data, never translated.
func RenderReferenceLabel(title string, path *storepb.QualityTargetPath) (string, bool) {
	title = strings.TrimSpace(strings.NewReplacer("\n", " ", "\r", " ").Replace(title))
	if runes := []rune(title); len(runes) > maxReferenceTitleRunes {
		title = string(runes[:maxReferenceTitleRunes]) + "…"
	}
	target := strings.TrimSpace(TargetDisplayPath(path))
	var label string
	switch {
	case title == "" && target == "":
		return "", false
	case title == "":
		label = target
	case target == "":
		label = title
	default:
		label = title + " — " + target
	}
	return BoundReferenceLabel(label), true
}

// BoundReferenceLabel keeps one label inside its byte budget without splitting a
// rune, adding the ellipsis that says it was cut.
func BoundReferenceLabel(label string) string {
	if len(label) <= maxReferenceLabelBytes {
		return label
	}
	return common.TruncateUTF8Bytes(label, maxReferenceLabelBytes-3) + "…"
}

// TargetDisplayPath renders a target path snapshot as
// instance/database/schema/object[.column], skipping the containers an engine does
// not have. It is display text, not an identity.
func TargetDisplayPath(path *storepb.QualityTargetPath) string {
	if path == nil {
		return ""
	}
	segments := make([]string, 0, 4)
	for _, segment := range []string{path.GetInstance(), path.GetDatabase(), path.GetSchema(), path.GetObject()} {
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	display := strings.Join(segments, "/")
	if path.GetColumn() != "" {
		display += "." + path.GetColumn()
	}
	return display
}

// TargetPathFromGUID reconstructs a display path from a target GUID, which is the
// identity path (`instance;database;schema;object`). The fallback exists because a
// quality issue keeps its target GUID even when its rule head is gone, so the
// reference can still say where the problem was.
func TargetPathFromGUID(guid string) *storepb.QualityTargetPath {
	segments := common.SplitMetaGUID(guid)
	if len(segments) < 2 {
		return nil
	}
	path := &storepb.QualityTargetPath{
		Instance: segments[0],
		Database: segments[1],
	}
	if len(segments) > 2 {
		path.Object = segments[2]
	}
	if len(segments) > 3 {
		path.Schema = segments[2]
		path.Object = segments[3]
	}
	return path
}
