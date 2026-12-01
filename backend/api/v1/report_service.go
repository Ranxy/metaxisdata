package v1

import (
	"context"
	"encoding/hex"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/component/report"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// ReportService serves durable reports. A report is owner-read in this release:
// the owner the agent published for, or an administrator holding
// reports.manageAll. Sharing and annotations extend the access rule later; the
// report row and the read contract already carry the fields they need.
type ReportService struct {
	store   *store.Store
	reports *report.Service
	iam     PermissionChecker
}

// NewReportService wires the report RPCs.
func NewReportService(stores *store.Store, reports *report.Service, iam PermissionChecker) *ReportService {
	return &ReportService{store: stores, reports: reports, iam: iam}
}

// GetReport reads one report's metadata. A caller who may not read it gets
// NotFound, so the response does not reveal that the report exists.
func (s *ReportService) GetReport(ctx context.Context, req *connect.Request[v1pb.GetReportRequest]) (*connect.Response[v1pb.Report], error) {
	workspaceID, message, err := s.reportResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	allowed, err := s.canViewReport(ctx, message)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, reportNotFound(message.ResourceID)
	}
	view, err := s.convertReport(ctx, workspaceID, message)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(view), nil
}

// ListReports lists the reports the caller may read. A member sees the reports
// they own; an administrator may list every report in the workspace.
func (s *ReportService) ListReports(ctx context.Context, req *connect.Request[v1pb.ListReportsRequest]) (*connect.Response[v1pb.ListReportsResponse], error) {
	workspaceID, err := s.reportWorkspace(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	admin, err := s.callerIsReportAdmin(ctx)
	if err != nil {
		return nil, err
	}
	offset, err := parseLimitAndOffset(&pageSize{
		token:        req.Msg.GetPageToken(),
		limit:        int(req.Msg.GetPageSize()),
		maximum:      qualityListMaximum,
		defaultLimit: qualityDefaultPageSize,
	})
	if err != nil {
		return nil, err
	}
	find := &store.FindReportMessage{
		WorkspaceID: workspaceID,
		Search:      strings.TrimSpace(req.Msg.GetSearch()),
		Limit:       offset.limit + 1,
		Offset:      offset.offset,
	}
	switch req.Msg.GetView() {
	case v1pb.ReportListView_REPORT_LIST_VIEW_AGENT:
		agentID, err := s.reportListingAgent(ctx, req.Msg.GetAgent(), admin)
		if err != nil {
			return nil, err
		}
		find.AgentID = agentID
		find.All = admin
		if !admin {
			find.OwnerPrincipalID = int32(currentUserID(ctx))
		}
	case v1pb.ReportListView_REPORT_LIST_VIEW_ALL:
		if !admin {
			return nil, connect.NewError(connect.CodePermissionDenied,
				errors.New("listing every report requires reports.manageAll"))
		}
		find.All = true
	default:
		// UNSPECIFIED and OWNED list the caller's own reports; an administrator
		// may list everything with an explicit ALL request (or when the default
		// view of an administrator is used).
		if admin {
			find.All = true
		} else {
			find.OwnerPrincipalID = int32(currentUserID(ctx))
		}
	}
	reports, err := s.reports.List(ctx, find)
	if err != nil {
		return nil, err
	}
	more := len(reports) > offset.limit
	if more {
		reports = reports[:offset.limit]
	}
	response := &v1pb.ListReportsResponse{}
	for _, message := range reports {
		view, err := s.convertReport(ctx, workspaceID, message)
		if err != nil {
			return nil, err
		}
		response.Reports = append(response.Reports, view)
	}
	if more {
		nextPageToken, err := offset.getNextPageToken()
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to marshal next page token"))
		}
		response.NextPageToken = nextPageToken
	}
	return connect.NewResponse(response), nil
}

// GetReportContent returns one report's exact bytes. The read re-checks access
// and READY state; the bytes never pass through the list projection.
func (s *ReportService) GetReportContent(ctx context.Context, req *connect.Request[v1pb.GetReportContentRequest]) (*connect.Response[v1pb.GetReportContentResponse], error) {
	_, message, err := s.reportResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	allowed, err := s.canViewReport(ctx, message)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, reportNotFound(message.ResourceID)
	}
	content, err := s.reports.Content(ctx, message)
	if err != nil {
		if common.ErrorCode(err) == common.NotFound {
			return nil, reportNotFound(message.ResourceID)
		}
		return nil, connect.NewError(connect.CodeInternal, errors.New("the report bytes could not be read"))
	}
	return connect.NewResponse(&v1pb.GetReportContentResponse{
		Content:     content,
		ContentType: message.ContentType,
		Sha256:      hex.EncodeToString(message.SHA256),
	}), nil
}

// reportResourceID parses a report name, canonicalizes its workspace and reads
// the row. A missing, foreign-workspace or unreadable row is the caller's
// NotFound; the caller checks the access rule next.
func (s *ReportService) reportResourceID(ctx context.Context, name string) (string, *store.ReportMessage, error) {
	tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, common.ReportPrefix)
	if err != nil {
		return "", nil, connectErrorInvalid("invalid report name")
	}
	workspaceID, err := s.reportWorkspace(ctx, common.FormatWorkspace(tokens[0]))
	if err != nil {
		return "", nil, err
	}
	message, err := s.reports.Get(ctx, tokens[1])
	if err != nil {
		return "", nil, err
	}
	if message == nil || message.WorkspaceID != workspaceID || message.ReadyAt == nil || message.DeletedAt != nil {
		return "", nil, reportNotFound(tokens[1])
	}
	return workspaceID, message, nil
}

// reportWorkspace resolves "workspaces/-" and proves the workspace exists.
func (s *ReportService) reportWorkspace(ctx context.Context, workspace string) (string, error) {
	workspace = strings.TrimPrefix(workspace, common.WorkspacePrefix)
	current, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return "", connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	if workspace == "-" || workspace == "" {
		return current, nil
	}
	if workspace != current {
		return "", connect.NewError(connect.CodeNotFound, errors.Errorf("workspace %q not found", common.FormatWorkspace(workspace)))
	}
	return workspace, nil
}

// canViewReport is the one object-level read gate. It is deliberately not the
// workspace permission: reports.read is in the member baseline so the RPC is
// callable, and this decision is what makes a report readable.
func (s *ReportService) canViewReport(ctx context.Context, message *store.ReportMessage) (bool, error) {
	if message == nil {
		return false, nil
	}
	admin, err := s.callerIsReportAdmin(ctx)
	if err != nil {
		return false, err
	}
	return report.CanView(message, int32(currentUserID(ctx)), admin), nil
}

// callerIsReportAdmin answers whether the caller may manage every report.
func (s *ReportService) callerIsReportAdmin(ctx context.Context) (bool, error) {
	if s.iam == nil {
		return false, nil
	}
	user, ok := GetUserFromContext(ctx)
	if !ok || user == nil {
		return false, nil
	}
	allowed, err := s.iam.CheckPermission(ctx, permission.ReportsManageAll, user)
	if err != nil {
		return false, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to check the report permission"))
	}
	return allowed, nil
}

// reportListingAgent resolves the agent of an AGENT-view list. A caller who
// does not own the agent cannot use it as a filter; the answer is NotFound so
// the caller learns nothing about another agent's existence.
func (s *ReportService) reportListingAgent(ctx context.Context, agentName string, admin bool) (int64, error) {
	tokens, err := common.GetNameParentTokens(agentName, common.WorkspacePrefix, qualityAgentPrefix)
	if err != nil {
		return 0, connectErrorInvalid("agent is required for REPORT_LIST_VIEW_AGENT")
	}
	agent, err := s.store.GetQualityAgentByResourceID(ctx, tokens[1])
	if err != nil {
		return 0, err
	}
	if agent == nil {
		return 0, connect.NewError(connect.CodeNotFound, errors.Errorf("quality agent %q not found", tokens[1]))
	}
	if admin {
		return agent.ID, nil
	}
	if agent.OwnerPrincipalID == nil || int32(currentUserID(ctx)) != *agent.OwnerPrincipalID {
		return 0, connect.NewError(connect.CodeNotFound, errors.Errorf("quality agent %q not found", tokens[1]))
	}
	return agent.ID, nil
}

// convertReport projects one row into the API message. The owner display name
// is read for the list/card and is cheap (one indexed primary-key read per row
// on a bounded page).
func (s *ReportService) convertReport(ctx context.Context, workspaceID string, message *store.ReportMessage) (*v1pb.Report, error) {
	view := &v1pb.Report{
		Name:       common.FormatReport(workspaceID, message.ResourceID),
		Title:      message.Title,
		Summary:    message.Summary,
		Format:     &v1pb.ReportFormat{ContentType: message.ContentType, Viewer: reportViewerToV1(report.ViewerOf(message.ContentType))},
		SizeBytes:  message.SizeBytes,
		Sha256:     hex.EncodeToString(message.SHA256),
		Source:     reportSourceToV1(message.Source),
		CreateTime: timestamppb.New(message.CreatedAt),
	}
	if message.AgentID > 0 {
		if agent, err := s.store.GetQualityAgentByID(ctx, message.AgentID); err == nil && agent != nil {
			view.Agent = common.FormatWorkspace(workspaceID) + "/" + qualityAgentPrefix + agent.ResourceID
		}
	}
	if message.OwnerPrincipalID > 0 {
		view.Owner = common.FormatUserUID(int(message.OwnerPrincipalID))
		if owner, err := s.store.GetUserByID(ctx, int(message.OwnerPrincipalID)); err == nil && owner != nil {
			view.OwnerDisplayName = owner.Name
		}
	}
	if message.PeriodStart != nil {
		view.PeriodStart = timestamppb.New(*message.PeriodStart)
	}
	if message.PeriodEnd != nil {
		view.PeriodEnd = timestamppb.New(*message.PeriodEnd)
	}
	admin, err := s.callerIsReportAdmin(ctx)
	if err != nil {
		return nil, err
	}
	switch {
	case admin:
		view.ViewerPermissions = []string{
			string(permission.ReportsManageAll),
			string(permission.ReportsManage),
			string(permission.ReportsComment),
			string(permission.ReportsRead),
		}
	case message.OwnerPrincipalID > 0 && int32(currentUserID(ctx)) == message.OwnerPrincipalID:
		view.ViewerPermissions = []string{
			string(permission.ReportsManage),
			string(permission.ReportsComment),
			string(permission.ReportsRead),
		}
	default:
		view.ViewerPermissions = []string{string(permission.ReportsRead)}
	}
	return view, nil
}

func reportViewerToV1(viewer report.Viewer) v1pb.ReportViewer {
	switch viewer {
	case report.ViewerMarkdown:
		return v1pb.ReportViewer_REPORT_VIEWER_MARKDOWN
	case report.ViewerHTML:
		return v1pb.ReportViewer_REPORT_VIEWER_HTML
	default:
		return v1pb.ReportViewer_REPORT_VIEWER_DOWNLOAD
	}
}

func reportSourceToV1(source string) v1pb.ReportSource {
	switch source {
	case store.ReportSourceAgent:
		return v1pb.ReportSource_REPORT_SOURCE_AGENT
	case store.ReportSourceSystem:
		return v1pb.ReportSource_REPORT_SOURCE_SYSTEM
	case store.ReportSourceUser:
		return v1pb.ReportSource_REPORT_SOURCE_USER
	default:
		return v1pb.ReportSource_REPORT_SOURCE_UNSPECIFIED
	}
}

func reportNotFound(resourceID string) error {
	return connect.NewError(connect.CodeNotFound, errors.Errorf("report %q not found", resourceID))
}

// convertReportSummariesToV1 projects the reports a transcript message delivers.
// It stays metadata-only: the card needs no owner directory read, and the
// content RPC is the only way to fetch bytes.
func convertReportSummariesToV1(workspaceID string, reports []*store.ReportMessage) []*v1pb.Report {
	if len(reports) == 0 {
		return nil
	}
	out := make([]*v1pb.Report, 0, len(reports))
	for _, message := range reports {
		if message == nil {
			continue
		}
		out = append(out, &v1pb.Report{
			Name:       common.FormatReport(workspaceID, message.ResourceID),
			Title:      message.Title,
			Summary:    message.Summary,
			Format:     &v1pb.ReportFormat{ContentType: message.ContentType, Viewer: reportViewerToV1(report.ViewerOf(message.ContentType))},
			SizeBytes:  message.SizeBytes,
			Sha256:     hex.EncodeToString(message.SHA256),
			Source:     reportSourceToV1(message.Source),
			CreateTime: timestamppb.New(message.CreatedAt),
		})
	}
	return out
}

// qualityAgentMessageReports reads the reports each transcript message delivers.
// It lives here because the report projection owns the join table; the session
// handler only fills the message field.
func (s *DataQualityService) qualityAgentMessageReports(ctx context.Context, messages []*store.QualityAgentTranscriptMessage) (map[int64][]*store.ReportMessage, error) {
	ids := make([]int64, 0, len(messages))
	for _, message := range messages {
		if message != nil && message.ID > 0 {
			ids = append(ids, message.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return s.store.ListQualityAgentMessageReports(ctx, ids)
}
