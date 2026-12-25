package linkpreview

import (
	"net/url"
	"strings"
)

// Kind is the product resource a preview URL points at.
type Kind string

const (
	// KindUnknown is a URL outside the preview allowlist. It never exposes data.
	KindUnknown Kind = ""
	// KindIssue is one data-quality issue.
	KindIssue Kind = "issue"
	// KindReport is one published report.
	KindReport Kind = "report"
)

const (
	maxPreviewURLLength = 2048
	issuePathPrefix     = "data-quality/issues/workspaces/"
	reportPathPrefix    = "reports/"
)

// Target is the resource a preview URL names.
type Target struct {
	Kind       Kind
	Workspace  string
	ResourceID string
}

// ParseTarget maps a link to one allowlisted product resource. The link must
// share the external URL's origin; its query and fragment are ignored. A URL
// outside the allowlist, another origin, a malformed path or a workspace
// shorthand yields KindUnknown. Parsing never fetches or resolves the URL.
func ParseTarget(externalURL, rawURL string) Target {
	rawURL = strings.TrimSpace(rawURL)
	if len(rawURL) == 0 || len(rawURL) > maxPreviewURLLength {
		return Target{}
	}
	base, err := ValidatePreviewExternalURL(externalURL)
	if err != nil {
		return Target{}
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return Target{}
	}
	if !sameOrigin(base, parsed) {
		return Target{}
	}
	if parsed.User != nil {
		return Target{}
	}
	escapedPath := parsed.EscapedPath()
	lowerPath := strings.ToLower(escapedPath)
	if strings.Contains(lowerPath, "%2f") || strings.Contains(lowerPath, "%5c") {
		return Target{}
	}
	path := parsed.Path
	for _, segment := range strings.Split(path, "/") {
		if segment == ".." {
			return Target{}
		}
	}
	basePath := strings.TrimRight(base.Path, "/")
	if basePath != "" && basePath != "/" {
		if path != basePath && !strings.HasPrefix(path, basePath+"/") {
			return Target{}
		}
		path = strings.TrimPrefix(path, basePath)
	}
	path = strings.TrimPrefix(path, "/")
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		return Target{}
	}
	segments := strings.Split(path, "/")
	for _, segment := range segments {
		if segment == "" {
			return Target{}
		}
	}
	switch {
	case strings.HasPrefix(path, issuePathPrefix):
		// data-quality/issues/workspaces/{workspace}/qualityIssues/{issue}
		if len(segments) != 6 || segments[0] != "data-quality" || segments[1] != "issues" ||
			segments[2] != "workspaces" || segments[4] != "qualityIssues" {
			return Target{}
		}
		return target(KindIssue, segments[3], segments[5])
	case strings.HasPrefix(path, reportPathPrefix):
		// reports/{workspace}/{report}
		if len(segments) != 3 || segments[0] != "reports" {
			return Target{}
		}
		return target(KindReport, segments[1], segments[2])
	default:
		return Target{}
	}
}

func target(kind Kind, workspace, resourceID string) Target {
	workspace = strings.TrimSpace(workspace)
	resourceID = strings.TrimSpace(resourceID)
	if workspace == "" || workspace == "-" || resourceID == "" {
		return Target{}
	}
	return Target{Kind: kind, Workspace: workspace, ResourceID: resourceID}
}

// sameOrigin compares scheme, host (case-insensitively) and effective port.
func sameOrigin(base, candidate *url.URL) bool {
	baseScheme := strings.ToLower(base.Scheme)
	candidateScheme := strings.ToLower(candidate.Scheme)
	if baseScheme != candidateScheme {
		return false
	}
	if baseScheme != "http" && baseScheme != "https" {
		return false
	}
	baseHost := strings.ToLower(base.Hostname())
	candidateHost := strings.ToLower(candidate.Hostname())
	if baseHost == "" || baseHost != candidateHost {
		return false
	}
	return effectivePort(base) == effectivePort(candidate)
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}
