package linkpreview

import "testing"

func TestValidatePreviewExternalURL(t *testing.T) {
	t.Parallel()
	valid := map[string]string{
		"apex":           "https://metaxisdata.com",
		"subdomain":      "https://tunnel-test.metaxisdata.com",
		"port":           "https://metaxisdata.com:8443",
		"base path":      "https://metaxisdata.com/app",
		"trailing slash": "https://metaxisdata.com/",
	}
	for name, raw := range valid {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := ValidatePreviewExternalURL(raw); err != nil {
				t.Fatalf("ValidatePreviewExternalURL(%q) = %v", raw, err)
			}
		})
	}
	invalid := map[string]string{
		"empty":               "",
		"http":                "http://metaxisdata.com",
		"localhost":           "https://localhost:8083",
		"localhost subdomain": "https://preview.localhost",
		"ip":                  "https://10.0.0.5",
		"bare host":           "https://metaxisdata",
		"credentials":         "https://user:pass@metaxisdata.com",
		"query":               "https://metaxisdata.com?x=1",
		"fragment":            "https://metaxisdata.com#x",
		"parent path":         "https://metaxisdata.com/a/../b",
		"control":             "https://metaxisdata.com/\n",
	}
	for name, raw := range invalid {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := ValidatePreviewExternalURL(raw); err == nil {
				t.Fatalf("ValidatePreviewExternalURL(%q) accepted an invalid URL", raw)
			}
		})
	}
}

func TestParseTarget(t *testing.T) {
	t.Parallel()
	const base = "https://tunnel-test.metaxisdata.com"
	issue := base + "/data-quality/issues/workspaces/ws-1/qualityIssues/issue-1"
	report := base + "/reports/ws-1/report-1"
	cases := []struct {
		name string
		base string
		raw  string
		want Target
	}{
		{"issue", base, issue, Target{Kind: KindIssue, Workspace: "ws-1", ResourceID: "issue-1"}},
		{"issue trailing slash", base, issue + "/", Target{Kind: KindIssue, Workspace: "ws-1", ResourceID: "issue-1"}},
		{"issue query and fragment", base, issue + "?x=1#comment-1", Target{Kind: KindIssue, Workspace: "ws-1", ResourceID: "issue-1"}},
		{"report", base, report, Target{Kind: KindReport, Workspace: "ws-1", ResourceID: "report-1"}},
		{"base path", base + "/app", base + "/app" + "/reports/ws-1/report-1", Target{Kind: KindReport, Workspace: "ws-1", ResourceID: "report-1"}},
		{"explicit default port", base, "https://tunnel-test.metaxisdata.com:443/reports/ws-1/report-1", Target{Kind: KindReport, Workspace: "ws-1", ResourceID: "report-1"}},
		{"wrong host", base, "https://evil.example/data-quality/issues/workspaces/ws-1/qualityIssues/issue-1", Target{}},
		{"wrong scheme", base, "http://tunnel-test.metaxisdata.com/reports/ws-1/report-1", Target{}},
		{"wrong port", base, "https://tunnel-test.metaxisdata.com:8443/reports/ws-1/report-1", Target{}},
		{"unknown route", base, base + "/data-quality/agents/ws-1/agent-1", Target{}},
		{"issue list", base, base + "/data-quality/issues", Target{}},
		{"report list", base, base + "/reports", Target{}},
		{"public share", base, base + "/share/token", Target{}},
		{"workspace shorthand", base, base + "/reports/-/report-1", Target{}},
		{"encoded slash", base, base + "/reports/ws-1/report%2F1", Target{}},
		{"parent segment", base, base + "/reports/../reports/ws-1/report-1", Target{}},
		{"empty segment", base, base + "/reports//report-1", Target{}},
		{"missing report", base, base + "/reports/ws-1/", Target{}},
		{"login", base, base + "/login", Target{}},
		{"long", base, base + "/reports/ws-1/" + string(make([]byte, 3000)), Target{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ParseTarget(tc.base, tc.raw); got != tc.want {
				t.Fatalf("ParseTarget() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
