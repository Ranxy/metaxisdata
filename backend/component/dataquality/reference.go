package dataquality

import (
	"strings"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// ReferenceKind names the kind of quality resource an owner-facing reference
// points at. Only issues are rendered today; the type exists so a later kind
// reuses one reference model instead of growing a second one.
type ReferenceKind int

const (
	ReferenceKindUnspecified ReferenceKind = iota
	// ReferenceIssue is one problem-ledger row.
	ReferenceIssue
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
	// ResourceID is the bare resource id, e.g. "Rkur80IfwLi9".
	ResourceID string
	// Resource is the short resource name the agent writes, e.g.
	// "qualityIssues/Rkur80IfwLi9"; it is the token normalization replaces.
	Resource string
	// Label is the owner-facing identity, "<title> — <target path>", unescaped.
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
	label, ok := RenderReferenceLabel(title, path)
	if !ok || workspaceID == "" || resourceID == "" {
		return Reference{}, false
	}
	return Reference{
		Kind:       ReferenceIssue,
		ResourceID: resourceID,
		Resource:   "qualityIssues/" + resourceID,
		Label:      label,
		Path:       "/data-quality/issues/" + common.FormatWorkspace(workspaceID) + "/qualityIssues/" + resourceID,
	}, true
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
	if len(label) > maxReferenceLabelBytes {
		label = common.TruncateUTF8Bytes(label, maxReferenceLabelBytes-3) + "…"
	}
	return label, true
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
