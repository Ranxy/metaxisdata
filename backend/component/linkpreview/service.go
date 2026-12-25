package linkpreview

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/iam"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// previewTimeout is the internal deadline for resolving and authorizing a
	// callback. Feishu allows three seconds and the transport gives the handler
	// 2.5s; keep enough headroom for the best-effort token write and response
	// encoding so a slow persistence write cannot make the transport send the
	// generic fallback while this service records an ok outcome.
	previewTimeout = 2000 * time.Millisecond
	// maxInflight bounds concurrent callback resolutions. Over the bound a
	// callback degrades to the generic title instead of queueing past the
	// deadline.
	maxInflight = 64
	// persistenceTimeout bounds the best-effort preview-token write. The
	// response does not depend on it; together with previewTimeout it stays
	// under the 2.5s transport budget.
	persistenceTimeout  = 300 * time.Millisecond
	maxLabelRunes       = 80
	maxInlineTitleRunes = 200
)

// Request is the provider-neutral input of one link-preview callback.
type Request struct {
	AppID             string
	TenantKey         string
	OperatorOpenID    string
	OperatorTenantKey string
	URL               string
	Host              string
	PreviewToken      string
	OpenMessageID     string
	OpenChatID        string
}

// Response is the preview text. Title is the fallback for clients that do not
// use i18n_title; I18nTitle carries the localized titles. Cards are a later
// release and are not part of this response.
type Response struct {
	Title     string
	I18nTitle map[string]string
}

// Store is the read/record surface the preview service needs.
type Store interface {
	GetWorkspaceID(ctx context.Context) (string, error)
	GetWorkspaceGeneralSetting(ctx context.Context) (*storepb.WorkspaceProfileSetting, error)
	ResolveFeishuPreviewViewer(ctx context.Context, appID, openID string) (*store.FeishuPreviewViewer, error)
	GetQualityIssue(ctx context.Context, find *store.FindQualityIssueMessage) (*store.QualityIssueMessage, error)
	GetQualityRuleByID(ctx context.Context, id int64) (*store.QualityRuleMessage, error)
	GetReportByResourceID(ctx context.Context, resourceID string) (*store.ReportMessage, error)
	GetUserByID(ctx context.Context, id int) (*store.UserMessage, error)
	UpsertFeishuLinkPreview(ctx context.Context, input *store.UpsertFeishuLinkPreviewInput) error
}

// ReportAccess is the report object gate. The RPC and preview must share one
// decision; ReportService implements it for a caller that is not in the
// request context.
type ReportAccess interface {
	CanViewReportForPrincipal(ctx context.Context, user *store.UserMessage, report *store.ReportMessage) (bool, error)
}

// Service resolves one Feishu link-preview callback. It is safe for concurrent
// use; the store and authorizer are the only shared state.
type Service struct {
	store    Store
	iam      iam.PermissionChecker
	reports  ReportAccess
	metrics  *metrics.Metrics
	status   *StatusBoard
	now      func() time.Time
	inflight chan struct{}
}

// NewService builds the preview service. status is optional and receives the
// last callback outcome for the settings page's verification view.
func NewService(stores Store, checker iam.PermissionChecker, reports ReportAccess, m *metrics.Metrics, status *StatusBoard) *Service {
	return &Service{
		store:    stores,
		iam:      checker,
		reports:  reports,
		metrics:  m,
		status:   status,
		now:      func() time.Time { return time.Now().UTC() },
		inflight: make(chan struct{}, maxInflight),
	}
}

// Handle resolves one callback and always returns a usable inline response.
// Every failure path degrades to the generic title; it never returns an error
// to the transport because Feishu does not retry a callback.
func (s *Service) Handle(ctx context.Context, req Request) Response {
	started := s.now()
	ctx, cancel := context.WithTimeout(ctx, previewTimeout)
	defer cancel()

	select {
	case s.inflight <- struct{}{}:
		defer func() { <-s.inflight }()
	default:
		s.observe("overloaded", "other", started)
		s.recordStatus(req.AppID, "overloaded", "other")
		return genericResponse()
	}
	if s.metrics != nil {
		s.metrics.AddFeishuLinkPreviewInflight(1)
		defer s.metrics.AddFeishuLinkPreviewInflight(-1)
	}

	outcome, kind, response := s.resolve(ctx, req)
	s.observe(outcome, kind, started)
	s.recordStatus(req.AppID, outcome, kind)
	if outcome == "error" || outcome == "timeout" {
		slog.Warn("feishu link preview degraded", slog.String("outcome", outcome), slog.String("kind", kind))
	}
	if response.Title == "" && len(response.I18nTitle) == 0 {
		return genericResponse()
	}
	return response
}

func (s *Service) observe(outcome, kind string, started time.Time) {
	if s.metrics == nil {
		return
	}
	s.metrics.ObserveFeishuLinkPreview(outcome, kind, s.now().Sub(started))
}

func (s *Service) recordStatus(appID, outcome, kind string) {
	if s.status == nil || strings.TrimSpace(appID) == "" {
		return
	}
	s.status.RecordPreview(appID, outcome, kind, s.now())
}

func (s *Service) resolve(ctx context.Context, req Request) (outcome, kind string, response Response) {
	if strings.TrimSpace(req.OperatorOpenID) == "" || strings.TrimSpace(req.URL) == "" ||
		strings.TrimSpace(req.AppID) == "" || strings.TrimSpace(req.TenantKey) == "" ||
		strings.TrimSpace(req.OperatorTenantKey) == "" {
		return "unknown", "other", genericResponse()
	}
	if req.TenantKey != req.OperatorTenantKey {
		return "unlinked", "other", genericResponse()
	}
	externalURL, workspaceID, err := s.workspace(ctx)
	if err != nil {
		return failure(ctx, "other", err)
	}
	target := ParseTarget(externalURL, req.URL)
	if target.Kind == KindUnknown {
		return "unknown", "other", genericResponse()
	}
	kind = string(target.Kind)
	if target.Workspace != workspaceID {
		return "unknown", kind, genericResponse()
	}
	viewer, err := s.store.ResolveFeishuPreviewViewer(ctx, req.AppID, req.OperatorOpenID)
	if err != nil {
		return failure(ctx, kind, err)
	}
	if viewer == nil || !viewer.LoginEnabled || !viewer.AccountActive || !viewer.PrincipalActive ||
		viewer.Issuer != req.TenantKey {
		return "unlinked", kind, genericResponse()
	}
	user, err := s.store.GetUserByID(ctx, int(viewer.PrincipalID))
	if err != nil {
		return failure(ctx, kind, err)
	}
	if user == nil || user.MemberDeleted || user.Type != storepb.PrincipalType_END_USER {
		return "unlinked", kind, genericResponse()
	}

	switch target.Kind {
	case KindIssue:
		allowed, err := s.issueAllowed(ctx, user)
		if err != nil {
			return failure(ctx, kind, err)
		}
		if !allowed {
			return "denied", kind, genericResponse()
		}
		response, outcome := s.issuePreview(ctx, target.ResourceID)
		if outcome != "ok" {
			return outcome, kind, response
		}
		s.recordPreview(ctx, req, workspaceID, target, "issue")
		return "ok", kind, response
	case KindReport:
		report, err := s.store.GetReportByResourceID(ctx, target.ResourceID)
		if err != nil {
			return failure(ctx, kind, err)
		}
		if report == nil || report.WorkspaceID != workspaceID {
			return "unknown", kind, genericResponse()
		}
		if s.reports == nil {
			return "error", kind, genericResponse()
		}
		allowed, err := s.reports.CanViewReportForPrincipal(ctx, user, report)
		if err != nil {
			return failure(ctx, kind, err)
		}
		if !allowed {
			return "denied", kind, genericResponse()
		}
		s.recordPreview(ctx, req, workspaceID, target, "report")
		return "ok", kind, reportResponse(report)
	default:
		return "unknown", "other", genericResponse()
	}
}

func (s *Service) workspace(ctx context.Context) (string, string, error) {
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return "", "", err
	}
	setting, err := s.store.GetWorkspaceGeneralSetting(ctx)
	if err != nil {
		return "", "", err
	}
	parsed, err := ValidatePreviewExternalURL(setting.GetExternalUrl())
	if err != nil {
		return "", "", err
	}
	return parsed.String(), workspaceID, nil
}

func (s *Service) issueAllowed(ctx context.Context, user *store.UserMessage) (bool, error) {
	if s.iam == nil {
		return false, errors.New("the permission checker is not configured")
	}
	return s.iam.CheckPermission(ctx, permission.DataQualityIssuesGet, user)
}

func (s *Service) issuePreview(ctx context.Context, resourceID string) (Response, string) {
	issue, err := s.store.GetQualityIssue(ctx, &store.FindQualityIssueMessage{ResourceID: &resourceID})
	if err != nil {
		return genericResponse(), failureOutcome(ctx, err)
	}
	if issue == nil {
		return genericResponse(), "unknown"
	}
	rule, err := s.store.GetQualityRuleByID(ctx, issue.RuleID)
	if err != nil {
		return genericResponse(), failureOutcome(ctx, err)
	}
	if rule == nil {
		return genericResponse(), "unknown"
	}
	return issueResponse(issue, rule), "ok"
}

// recordPreview stores the preview token and viewer for active refresh. It is
// best-effort: the caller already has a valid response, and a lost token only
// means an existing message cannot be refreshed.
func (s *Service) recordPreview(ctx context.Context, req Request, workspaceID string, target Target, kind string) {
	if strings.TrimSpace(req.PreviewToken) == "" {
		return
	}
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), persistenceTimeout)
	defer cancel()
	err := s.store.UpsertFeishuLinkPreview(persistCtx, &store.UpsertFeishuLinkPreviewInput{
		WorkspaceID:  workspaceID,
		AppID:        req.AppID,
		ResourceKind: kind,
		ResourceID:   target.ResourceID,
		Token:        req.PreviewToken,
		ViewerOpenID: req.OperatorOpenID,
	})
	if err != nil {
		slog.Warn("failed to record a feishu link preview token", log.WithError(err))
	}
}

func failure(ctx context.Context, kind string, err error) (string, string, Response) {
	return failureOutcome(ctx, err), kind, genericResponse()
}

func failureOutcome(ctx context.Context, err error) string {
	if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "timeout"
	}
	return "error"
}

func issueResponse(issue *store.QualityIssueMessage, rule *store.QualityRuleMessage) Response {
	label := strings.TrimSpace(rule.Title)
	if label == "" {
		label = strings.TrimSpace(dataquality.TargetDisplayPath(rule.TargetPath))
	}
	label = truncateRunes(sanitizeText(label), maxLabelRunes)
	number := issue.Number
	numberText := fmt.Sprintf("#%d", number)
	if number <= 0 {
		numberText = "#" + sanitizeText(issue.ResourceID)
	}
	zhStatus, enStatus := statusLabels(issue.Status)
	zh := composeIssueTitle("问题", numberText, label, zhStatus)
	en := composeIssueTitle("Issue", numberText, label, enStatus)
	return Response{
		Title:     en,
		I18nTitle: map[string]string{"zh_cn": zh, "en_us": en},
	}
}

func composeIssueTitle(prefix, number, label, status string) string {
	parts := []string{prefix + " " + number}
	if label != "" {
		parts = append(parts, label)
	}
	if status != "" {
		parts = append(parts, status)
	}
	return truncateRunes(strings.Join(parts, " · "), maxInlineTitleRunes)
}

func reportResponse(report *store.ReportMessage) Response {
	title := truncateRunes(sanitizeText(strings.TrimSpace(report.Title)), maxInlineTitleRunes)
	if title == "" {
		title = "Report"
	}
	zh := truncateRunes("报告 · "+title, maxInlineTitleRunes)
	en := truncateRunes("Report · "+title, maxInlineTitleRunes)
	return Response{Title: en, I18nTitle: map[string]string{"zh_cn": zh, "en_us": en}}
}

func genericResponse() Response {
	zh := "Metaxisdata · 登录后查看预览"
	en := "Metaxisdata · Sign in to preview"
	return Response{Title: "Metaxisdata", I18nTitle: map[string]string{"zh_cn": zh, "en_us": en}}
}

func statusLabels(status storepb.QualityIssueStatus) (string, string) {
	switch status {
	case storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN:
		return "待处理", "OPEN"
	case storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_ACKNOWLEDGED:
		return "已确认", "ACKNOWLEDGED"
	case storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_RESOLVED:
		return "已解决", "RESOLVED"
	default:
		return "未知", "UNKNOWN"
	}
}

func sanitizeText(value string) string {
	value = strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(value)
	return strings.TrimSpace(value)
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit-1]) + "…"
}
