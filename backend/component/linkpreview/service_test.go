package linkpreview

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common/permission"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

type fakeStore struct {
	workspaceID string
	externalURL string
	viewer      *store.FeishuPreviewViewer
	viewerErr   error
	issue       *store.QualityIssueMessage
	issueErr    error
	rule        *store.QualityRuleMessage
	ruleErr     error
	report      *store.ReportMessage
	reportErr   error
	user        *store.UserMessage
	userErr     error
	upserts     []*store.UpsertFeishuLinkPreviewInput
	upsertErr   error
	block       bool
}

func (f *fakeStore) GetWorkspaceID(ctx context.Context) (string, error) {
	if f.block {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return f.workspaceID, nil
}

func (f *fakeStore) GetWorkspaceGeneralSetting(context.Context) (*storepb.WorkspaceProfileSetting, error) {
	return &storepb.WorkspaceProfileSetting{ExternalUrl: f.externalURL}, nil
}

func (f *fakeStore) ResolveFeishuPreviewViewer(context.Context, string, string) (*store.FeishuPreviewViewer, error) {
	return f.viewer, f.viewerErr
}

func (f *fakeStore) GetQualityIssue(context.Context, *store.FindQualityIssueMessage) (*store.QualityIssueMessage, error) {
	return f.issue, f.issueErr
}

func (f *fakeStore) GetQualityRuleByID(context.Context, int64) (*store.QualityRuleMessage, error) {
	return f.rule, f.ruleErr
}

func (f *fakeStore) GetReportByResourceID(context.Context, string) (*store.ReportMessage, error) {
	return f.report, f.reportErr
}

func (f *fakeStore) GetUserByID(context.Context, int) (*store.UserMessage, error) {
	return f.user, f.userErr
}

func (f *fakeStore) UpsertFeishuLinkPreview(_ context.Context, input *store.UpsertFeishuLinkPreviewInput) error {
	f.upserts = append(f.upserts, input)
	return f.upsertErr
}

type fakeChecker struct {
	allowed bool
	err     error
	calls   int
	perm    permission.Permission
}

func (f *fakeChecker) CheckPermission(_ context.Context, perm permission.Permission, _ *store.UserMessage) (bool, error) {
	f.calls++
	f.perm = perm
	return f.allowed, f.err
}

type fakeReportAccess struct {
	allowed bool
	err     error
	calls   int
}

func (f *fakeReportAccess) CanViewReportForPrincipal(context.Context, *store.UserMessage, *store.ReportMessage) (bool, error) {
	f.calls++
	return f.allowed, f.err
}

const (
	testBaseURL   = "https://tunnel-test.metaxisdata.com"
	testIssueURL  = testBaseURL + "/data-quality/issues/workspaces/ws-1/qualityIssues/issue-1"
	testReportURL = testBaseURL + "/reports/ws-1/report-1"
)

func newTestService(t *testing.T) (*Service, *fakeStore, *fakeChecker, *fakeReportAccess) {
	t.Helper()
	fs := &fakeStore{
		workspaceID: "ws-1",
		externalURL: testBaseURL,
		viewer: &store.FeishuPreviewViewer{
			PrincipalID:     7,
			Issuer:          "tenant-1",
			LoginEnabled:    true,
			AccountActive:   true,
			PrincipalActive: true,
		},
		issue: &store.QualityIssueMessage{
			ResourceID: "issue-1",
			Number:     125,
			RuleID:     3,
			Status:     storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN,
		},
		rule: &store.QualityRuleMessage{
			Title: "Null rate",
			TargetPath: &storepb.QualityTargetPath{
				Instance: "prod", Database: "shop", Object: "orders",
			},
		},
		report: &store.ReportMessage{
			ResourceID:  "report-1",
			WorkspaceID: "ws-1",
			Title:       "Weekly quality report",
		},
		user: &store.UserMessage{ID: 7, Type: storepb.PrincipalType_END_USER},
	}
	checker := &fakeChecker{allowed: true}
	reports := &fakeReportAccess{allowed: true}
	return NewService(fs, checker, reports, nil, nil), fs, checker, reports
}

func testRequest(url string) Request {
	return Request{
		AppID:             "cli_app",
		TenantKey:         "tenant-1",
		OperatorOpenID:    "ou_viewer",
		OperatorTenantKey: "tenant-1",
		URL:               url,
		PreviewToken:      "preview-token",
	}
}

func TestServiceRecordsPreviewStatus(t *testing.T) {
	t.Parallel()
	service, _, checker, reports := newTestService(t)
	board := NewStatusBoard()
	service.status = board

	service.Handle(context.Background(), testRequest(testIssueURL))
	got := board.LastPreview("cli_app")
	if got.Outcome != "ok" || got.Kind != "issue" || got.At.IsZero() {
		t.Fatalf("after issue preview = %+v", got)
	}

	checker.allowed = false
	service.Handle(context.Background(), testRequest(testIssueURL))
	got = board.LastPreview("cli_app")
	if got.Outcome != "denied" || got.Kind != "issue" {
		t.Fatalf("after denied preview = %+v", got)
	}

	reports.allowed = false
	service.Handle(context.Background(), testRequest(testReportURL))
	got = board.LastPreview("cli_app")
	if got.Outcome != "denied" || got.Kind != "report" {
		t.Fatalf("after denied report = %+v", got)
	}
}

func TestServiceIssuePreview(t *testing.T) {
	t.Parallel()
	service, fs, checker, _ := newTestService(t)

	got := service.Handle(context.Background(), testRequest(testIssueURL))
	if got.I18nTitle["en_us"] != "Issue #125 · Null rate · OPEN" {
		t.Fatalf("en_us = %q", got.I18nTitle["en_us"])
	}
	if got.I18nTitle["zh_cn"] != "问题 #125 · Null rate · 待处理" {
		t.Fatalf("zh_cn = %q", got.I18nTitle["zh_cn"])
	}
	if got.Title != got.I18nTitle["en_us"] {
		t.Fatalf("fallback title = %q", got.Title)
	}
	if checker.calls != 1 || checker.perm != permission.DataQualityIssuesGet {
		t.Fatalf("permission check = %d %q", checker.calls, checker.perm)
	}
	if len(fs.upserts) != 1 {
		t.Fatalf("upserts = %d, want 1", len(fs.upserts))
	}
	upsert := fs.upserts[0]
	if upsert.WorkspaceID != "ws-1" || upsert.AppID != "cli_app" || upsert.ResourceKind != "issue" ||
		upsert.ResourceID != "issue-1" || upsert.Token != "preview-token" || upsert.ViewerOpenID != "ou_viewer" {
		t.Fatalf("unexpected upsert %+v", upsert)
	}
}

func TestServiceReportPreview(t *testing.T) {
	t.Parallel()
	service, fs, _, reports := newTestService(t)

	got := service.Handle(context.Background(), testRequest(testReportURL))
	if got.I18nTitle["en_us"] != "Report · Weekly quality report" {
		t.Fatalf("en_us = %q", got.I18nTitle["en_us"])
	}
	if got.I18nTitle["zh_cn"] != "报告 · Weekly quality report" {
		t.Fatalf("zh_cn = %q", got.I18nTitle["zh_cn"])
	}
	if reports.calls != 1 {
		t.Fatalf("report gate calls = %d", reports.calls)
	}
	if len(fs.upserts) != 1 || fs.upserts[0].ResourceKind != "report" || fs.upserts[0].ResourceID != "report-1" {
		t.Fatalf("unexpected report upsert %+v", fs.upserts)
	}
}

func TestServiceGenericFallbacks(t *testing.T) {
	t.Parallel()
	generic := genericResponse()
	cases := []struct {
		name   string
		url    string
		modify func(*fakeStore, *fakeChecker, *fakeReportAccess)
	}{
		{"unknown route", testBaseURL + "/data-quality/rules/ws-1/qualityRules/r-1", nil},
		{"workspace mismatch", testBaseURL + "/reports/other/report-1", nil},
		{"unlinked viewer", testIssueURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) { fs.viewer = nil }},
		{"login disabled", testIssueURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) { fs.viewer.LoginEnabled = false }},
		{"issuer mismatch", testIssueURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) { fs.viewer.Issuer = "other" }},
		{"inactive account", testIssueURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) { fs.viewer.AccountActive = false }},
		{"inactive principal", testIssueURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) { fs.viewer.PrincipalActive = false }},
		{"deleted principal", testReportURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) { fs.user.MemberDeleted = true }},
		{"non END_USER principal", testIssueURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) {
			fs.user.Type = storepb.PrincipalType_SERVICE_ACCOUNT
		}},
		{"missing principal", testIssueURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) { fs.user = nil }},
		{"issue denied", testIssueURL, func(_ *fakeStore, c *fakeChecker, _ *fakeReportAccess) { c.allowed = false }},
		{"issue missing", testIssueURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) { fs.issue = nil }},
		{"rule missing", testIssueURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) { fs.rule = nil }},
		{"report denied", testReportURL, func(_ *fakeStore, _ *fakeChecker, r *fakeReportAccess) { r.allowed = false }},
		{"report missing", testReportURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) { fs.report = nil }},
		{"report other workspace", testReportURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) { fs.report.WorkspaceID = "other" }},
		{"invalid external URL", testIssueURL, func(fs *fakeStore, _ *fakeChecker, _ *fakeReportAccess) { fs.externalURL = "http://localhost:8083" }},
		{"tenant mismatch", testIssueURL, nil},
		{"operator tenant missing", testIssueURL, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			service, fs, checker, reports := newTestService(t)
			if tc.modify != nil {
				tc.modify(fs, checker, reports)
			}
			req := testRequest(tc.url)
			if tc.name == "tenant mismatch" {
				req.OperatorTenantKey = "tenant-2"
			}
			if tc.name == "operator tenant missing" {
				req.OperatorTenantKey = ""
			}
			got := service.Handle(context.Background(), req)
			if got.I18nTitle["en_us"] != generic.I18nTitle["en_us"] || got.I18nTitle["zh_cn"] != generic.I18nTitle["zh_cn"] {
				t.Fatalf("response = %+v, want generic", got)
			}
			if len(fs.upserts) != 0 {
				t.Fatalf("generic preview stored %d tokens", len(fs.upserts))
			}
		})
	}
}

func TestServiceTokenPersistenceIsBestEffort(t *testing.T) {
	t.Parallel()
	service, fs, _, _ := newTestService(t)
	fs.upsertErr = errors.New("database unavailable")
	got := service.Handle(context.Background(), testRequest(testIssueURL))
	if got.I18nTitle["en_us"] != "Issue #125 · Null rate · OPEN" {
		t.Fatalf("response = %+v, want issue preview despite persistence error", got)
	}

	service, fs, _, _ = newTestService(t)
	req := testRequest(testIssueURL)
	req.PreviewToken = ""
	service.Handle(context.Background(), req)
	if len(fs.upserts) != 0 {
		t.Fatalf("an empty preview token stored %d rows", len(fs.upserts))
	}
}

func TestServiceOverloaded(t *testing.T) {
	t.Parallel()
	service, _, _, _ := newTestService(t)
	for range maxInflight {
		service.inflight <- struct{}{}
	}
	got := service.Handle(context.Background(), testRequest(testIssueURL))
	for range maxInflight {
		<-service.inflight
	}
	generic := genericResponse()
	if got.I18nTitle["en_us"] != generic.I18nTitle["en_us"] {
		t.Fatalf("overloaded response = %+v, want generic", got)
	}
}

func TestServiceTimeout(t *testing.T) {
	t.Parallel()
	service, fs, _, _ := newTestService(t)
	fs.block = true
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	got := service.Handle(ctx, testRequest(testIssueURL))
	generic := genericResponse()
	if got.I18nTitle["en_us"] != generic.I18nTitle["en_us"] {
		t.Fatalf("timeout response = %+v, want generic", got)
	}
}

func TestServicePermissionErrorsFailClosed(t *testing.T) {
	t.Parallel()
	service, _, checker, _ := newTestService(t)
	checker.err = errors.New("iam unavailable")
	got := service.Handle(context.Background(), testRequest(testIssueURL))
	if got.I18nTitle["en_us"] != genericResponse().I18nTitle["en_us"] {
		t.Fatalf("permission error response = %+v, want generic", got)
	}

	service, _, _, reports := newTestService(t)
	reports.err = errors.New("report gate unavailable")
	got = service.Handle(context.Background(), testRequest(testReportURL))
	if got.I18nTitle["en_us"] != genericResponse().I18nTitle["en_us"] {
		t.Fatalf("report error response = %+v, want generic", got)
	}
}
