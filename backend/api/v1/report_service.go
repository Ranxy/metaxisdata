package v1

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/notification"
	"github.com/Ranxy/metaxisdata/backend/component/report"
	"github.com/Ranxy/metaxisdata/backend/component/state"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// ReportService serves durable reports. A report is owner-read in this release:
// the owner the agent published for, or an administrator holding
// reports.manageAll. Sharing and annotations extend the access rule later; the
// report row and the read contract already carry the fields they need.
type ReportService struct {
	store          *store.Store
	reports        *report.Service
	iam            PermissionChecker
	stateCfg       *state.State
	notifier       *notification.Service
	metrics        *metrics.Metrics
	qualityReports QualityReportSource
}

// NewReportService wires the report RPCs.
func NewReportService(stores *store.Store, reports *report.Service, iam PermissionChecker, stateCfg *state.State, notifier *notification.Service, m *metrics.Metrics) *ReportService {
	return &ReportService{store: stores, reports: reports, iam: iam, stateCfg: stateCfg, notifier: notifier, metrics: m}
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
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), qualityListMaximum, qualityDefaultPageSize)
	if err != nil {
		return nil, err
	}
	startAt, endAt, err := reportListWindow(req.Msg.GetStartTime(), req.Msg.GetEndTime())
	if err != nil {
		return nil, err
	}
	find := &store.FindReportMessage{
		WorkspaceID: workspaceID,
		SharedWith:  []string{},
		Search:      strings.TrimSpace(req.Msg.GetSearch()),
		StartAt:     startAt,
		EndAt:       endAt,
		Limit:       offset.limit + 1,
		Offset:      offset.offset,
	}
	switch req.Msg.GetView() {
	case v1pb.ReportListView_REPORT_LIST_VIEW_SHARED:
		members, err := s.callerReportMembers(ctx)
		if err != nil {
			return nil, err
		}
		find.SharedOnly = true
		find.SharedWith = members
		find.OwnerPrincipalID = int32(currentUserID(ctx))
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
	case v1pb.ReportListView_REPORT_LIST_VIEW_OWNED:
		find.OwnerPrincipalID = int32(currentUserID(ctx))
	default:
		// UNSPECIFIED defaults to the caller's own reports for a member and to
		// everything for an administrator; an explicit OWNED stays owner-only.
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
	counts, err := s.reportCommentCounts(ctx, reports)
	if err != nil {
		return nil, err
	}
	names, err := s.reportDisplayNamesForPage(ctx, reports)
	if err != nil {
		return nil, err
	}
	response := &v1pb.ListReportsResponse{}
	for _, message := range reports {
		view, err := s.convertReportWithCounts(ctx, workspaceID, message, false, counts[message.ID], names)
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

// reportListWindow maps the request's optional create_time bounds onto the
// store's created_at window, the half-open interval [start, end). An unset bound
// leaves that side open. A timestamp outside the calendar PostgreSQL can store
// or an inverted window is the caller's error, not an empty answer.
func reportListWindow(start, end *timestamppb.Timestamp) (*time.Time, *time.Time, error) {
	startAt, err := reportListTimeBound("start_time", start)
	if err != nil {
		return nil, nil, err
	}
	endAt, err := reportListTimeBound("end_time", end)
	if err != nil {
		return nil, nil, err
	}
	if startAt != nil && endAt != nil && startAt.After(*endAt) {
		return nil, nil, connectErrorInvalid("start_time must not be after end_time")
	}
	return startAt, endAt, nil
}

// reportListTimeBound reads one bound. AsTime is best-effort, so a timestamp
// outside 0001-9999 is refused here rather than reaching the timestamp column
// and failing the read as an internal error.
func reportListTimeBound(field string, bound *timestamppb.Timestamp) (*time.Time, error) {
	if bound == nil {
		return nil, nil
	}
	if err := bound.CheckValid(); err != nil {
		return nil, connectErrorInvalid("%s is not a valid timestamp", field)
	}
	at := bound.AsTime()
	return &at, nil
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
	s.metrics.ObserveReportContentRead(reportViewerLabel(message.ContentType))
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
	user, ok := GetUserFromContext(ctx)
	if !ok || user == nil {
		return false, nil
	}
	return s.CanViewReportForPrincipal(ctx, user, message)
}

// CanViewReportForPrincipal is the object-level read gate for a caller that is
// not carried in the request context, such as a Feishu link-preview viewer. It
// must stay identical to canViewReport; both use this decision.
func (s *ReportService) CanViewReportForPrincipal(ctx context.Context, user *store.UserMessage, message *store.ReportMessage) (bool, error) {
	if user == nil || message == nil {
		return false, nil
	}
	admin, err := s.reportAdminFor(ctx, user)
	if err != nil {
		return false, err
	}
	if admin || message.WorkspaceVisible {
		return report.CanView(message, int32(user.ID), admin, false), nil
	}
	members, err := s.reportMembersFor(ctx, user.ID)
	if err != nil {
		return false, err
	}
	shared, err := s.store.ReportSharedWith(ctx, message.ID, members)
	if err != nil {
		return false, err
	}
	return report.CanView(message, int32(user.ID), false, shared), nil
}

// callerReportMembers is the caller's canonical member set for the share
// predicate.
func (s *ReportService) callerReportMembers(ctx context.Context) ([]string, error) {
	return s.reportMembersFor(ctx, currentUserID(ctx))
}

// reportMembersFor is the caller's canonical member set: the user principal plus
// every group the caller currently belongs to. Group membership is read live; a
// share never materializes it.
func (s *ReportService) reportMembersFor(ctx context.Context, userID int) ([]string, error) {
	if userID == 0 {
		return nil, nil
	}
	members := []string{common.FormatUserUID(userID)}
	groups, err := s.store.ListUserGroupEmails(ctx, int32(userID))
	if err != nil {
		return nil, err
	}
	for _, email := range groups {
		members = append(members, common.FormatGroupEmail(email))
	}
	return members, nil
}

// callerCanManageReport is the write gate: the caller can see the report and is
// its owner or an administrator. It answers 404 before 403 so a private report
// cannot be enumerated.
func (s *ReportService) callerCanManageReport(ctx context.Context, message *store.ReportMessage) (bool, error) {
	admin, err := s.callerIsReportAdmin(ctx)
	if err != nil {
		return false, err
	}
	if admin {
		return true, nil
	}
	return message.OwnerPrincipalID > 0 && int32(currentUserID(ctx)) == message.OwnerPrincipalID, nil
}

// callerIsReportAdmin answers whether the caller may manage every report.
func (s *ReportService) callerIsReportAdmin(ctx context.Context) (bool, error) {
	user, ok := GetUserFromContext(ctx)
	if !ok || user == nil {
		return false, nil
	}
	return s.reportAdminFor(ctx, user)
}

// reportAdminFor is callerIsReportAdmin for an explicit principal.
func (s *ReportService) reportAdminFor(ctx context.Context, user *store.UserMessage) (bool, error) {
	if s.iam == nil || user == nil {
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

// reportCommentCounts reads one page's comment counts in one query. A report
// with no comments has no row in the map, which is the zero count.
func (s *ReportService) reportCommentCounts(ctx context.Context, reports []*store.ReportMessage) (map[int64]store.ReportCommentCounts, error) {
	ids := make([]int64, 0, len(reports))
	for _, message := range reports {
		if message != nil {
			ids = append(ids, message.ID)
		}
	}
	counts, err := s.store.CommentCountsForReports(ctx, ids)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to count the report comments"))
	}
	return counts, nil
}

// reportDisplayNames is one page's batched display directory: owner names and
// agent resource ids, read once for the page instead of a row per report.
type reportDisplayNames struct {
	users  map[int]string
	agents map[int64]string
}

// reportDisplayNamesForPage batches the owner and agent display reads of one
// list page. The agent directory is small and its own list read, so it is read
// only when the page carries an agent.
func (s *ReportService) reportDisplayNamesForPage(ctx context.Context, reports []*store.ReportMessage) (*reportDisplayNames, error) {
	ownerIDs := make([]int, 0, len(reports))
	agentIDs := make([]int64, 0, len(reports))
	for _, message := range reports {
		if message == nil {
			continue
		}
		if message.OwnerPrincipalID > 0 {
			ownerIDs = append(ownerIDs, int(message.OwnerPrincipalID))
		}
		if message.AgentID > 0 {
			agentIDs = append(agentIDs, message.AgentID)
		}
	}
	users, err := s.store.GetUserDisplayNames(ctx, ownerIDs)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the report owner names"))
	}
	names := &reportDisplayNames{users: users, agents: make(map[int64]string, len(agentIDs))}
	if len(agentIDs) > 0 {
		agents, err := s.store.ListQualityAgents(ctx)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the report agents"))
		}
		wanted := make(map[int64]bool, len(agentIDs))
		for _, id := range agentIDs {
			wanted[id] = true
		}
		for _, agent := range agents {
			if wanted[agent.ID] {
				names.agents[agent.ID] = agent.ResourceID
			}
		}
	}
	return names, nil
}

// reportOwnerDisplayName is the owner's display name from the page batch, or the
// one row read on a single-item path.
func (s *ReportService) reportOwnerDisplayName(ctx context.Context, message *store.ReportMessage, names *reportDisplayNames) string {
	if names != nil {
		return displayNameFor(names.users, message.OwnerPrincipalID)
	}
	if owner, err := s.store.GetUserByID(ctx, int(message.OwnerPrincipalID)); err == nil && owner != nil {
		return owner.Name
	}
	return ""
}

// reportAgentResourceID is the agent's resource id from the page batch, or the
// one row read on a single-item path.
func (s *ReportService) reportAgentResourceID(ctx context.Context, message *store.ReportMessage, names *reportDisplayNames) string {
	if names != nil {
		return names.agents[message.AgentID]
	}
	if agent, err := s.store.GetQualityAgentByID(ctx, message.AgentID); err == nil && agent != nil {
		return agent.ResourceID
	}
	return ""
}

// displayNameFor projects one principal id through a batched name map. An absent
// id is the empty display name, not a failure: the projection keeps rendering a
// page whose account row is gone.
func displayNameFor(names map[int]string, principalID int32) string {
	if principalID <= 0 {
		return ""
	}
	return names[int(principalID)]
}

// convertReport projects one row into the API message. It is the single-item
// path, so it reads the one owner and agent row the view needs; the list path
// batches those reads in reportDisplayNamesForPage.
func (s *ReportService) convertReport(ctx context.Context, workspaceID string, message *store.ReportMessage) (*v1pb.Report, error) {
	counts, err := s.reportCommentCounts(ctx, []*store.ReportMessage{message})
	if err != nil {
		return nil, err
	}
	return s.convertReportWithCounts(ctx, workspaceID, message, true, counts[message.ID], nil)
}

// convertReportWithCounts is convertReport with the comment counts and display
// names the caller already batched for a page. A nil names means the single-item
// path: the one owner and agent row are read directly.
func (s *ReportService) convertReportWithCounts(ctx context.Context, workspaceID string, message *store.ReportMessage, withSharing bool, counts store.ReportCommentCounts, names *reportDisplayNames) (*v1pb.Report, error) {
	view := &v1pb.Report{
		Name:                   common.FormatReport(workspaceID, message.ResourceID),
		Title:                  message.Title,
		Summary:                message.Summary,
		Format:                 reportFormatToV1(message.ContentType),
		SizeBytes:              message.SizeBytes,
		Sha256:                 hex.EncodeToString(message.SHA256),
		Source:                 reportSourceToV1(message.Source),
		CreateTime:             timestamppb.New(message.CreatedAt),
		CommentCount:           counts.Total,
		UnresolvedCommentCount: counts.Unresolved,
	}
	if message.AgentID > 0 {
		if resourceID := s.reportAgentResourceID(ctx, message, names); resourceID != "" {
			view.Agent = common.FormatWorkspace(workspaceID) + "/" + qualityAgentPrefix + resourceID
		}
	}
	if message.OwnerPrincipalID > 0 {
		view.Owner = common.FormatUserUID(int(message.OwnerPrincipalID))
		view.OwnerDisplayName = s.reportOwnerDisplayName(ctx, message, names)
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
	view.ViewerPermissions = reportViewerPermissions(int32(currentUserID(ctx)), message, admin)
	view.SharedWithYou = !admin &&
		(message.OwnerPrincipalID <= 0 || int32(currentUserID(ctx)) != message.OwnerPrincipalID)
	if withSharing && (admin || (message.OwnerPrincipalID > 0 && int32(currentUserID(ctx)) == message.OwnerPrincipalID)) {
		sharing, err := s.reportSharing(ctx, message)
		if err != nil {
			return nil, err
		}
		view.Sharing = sharing
	}
	return view, nil
}

// reportViewerPermissions is the per-object action answer of one report. The
// values are the short names the client compares (manageAll, manage, comment,
// read); a client never derives them from a permission check.
func reportViewerPermissions(callerID int32, message *store.ReportMessage, admin bool) []string {
	permissions := make([]string, 0, 4)
	switch {
	case admin:
		permissions = append(permissions, "manageAll", "manage")
	case message.OwnerPrincipalID > 0 && callerID == message.OwnerPrincipalID:
		permissions = append(permissions, "manage")
	default:
	}
	permissions = append(permissions, "comment")
	return append(permissions, "read")
}

// reportSharing projects the member list for the owner/administrator. Display
// names come from the same principal/group rows the picker reads. The public
// link state and the workspace switch ride along so the share dialog can render
// both blocks from one read.
func (s *ReportService) reportSharing(ctx context.Context, message *store.ReportMessage) (*v1pb.ReportSharing, error) {
	shares, err := s.store.ListReportShares(ctx, message.ID)
	if err != nil {
		return nil, err
	}
	sharing := &v1pb.ReportSharing{WorkspaceVisible: message.WorkspaceVisible}
	for _, share := range shares {
		view := &v1pb.ReportShare{Member: share.Member, MemberType: reportShareMemberTypeToV1(share.MemberType)}
		switch share.MemberType {
		case "GROUP":
			if email, err := common.GetGroupEmail(share.Member); err == nil {
				if group, err := s.store.GetGroup(ctx, email); err == nil && group != nil {
					view.DisplayName = group.Title
				}
			}
		default:
			if id, err := common.GetUserID(share.Member); err == nil {
				if user, err := s.store.GetUserByID(ctx, id); err == nil && user != nil {
					view.DisplayName = user.Name
				}
			}
		}
		sharing.Shares = append(sharing.Shares, view)
	}
	link, err := s.store.GetReportShareLink(ctx, message.ID)
	if err != nil {
		return nil, err
	}
	sharing.Link = reportShareLinkToV1(link, time.Now())
	settings, err := dataquality.LoadSettings(ctx, s.store)
	if err != nil {
		return nil, err
	}
	sharing.PublicLinksEnabled = settings.ReportPublicLinksEnabled
	return sharing, nil
}

// reportShareMemberTypeToV1 maps the stored member type onto the API enum. The
// store keeps the string because the column predates the enum and a share is
// canonicalized once; the API exposes the closed set.
func reportShareMemberTypeToV1(memberType string) v1pb.ReportShareMemberType {
	switch memberType {
	case "GROUP":
		return v1pb.ReportShareMemberType_REPORT_SHARE_MEMBER_TYPE_GROUP
	case "USER":
		return v1pb.ReportShareMemberType_REPORT_SHARE_MEMBER_TYPE_USER
	default:
		return v1pb.ReportShareMemberType_REPORT_SHARE_MEMBER_TYPE_UNSPECIFIED
	}
}

// reportShareLinkToV1 projects the newest link row. Exists is the live answer:
// an expired or revoked link is reported for the owner to see, but it no longer
// opens the report.
func reportShareLinkToV1(link *store.ReportShareLinkMessage, now time.Time) *v1pb.ReportShareLink {
	if link == nil {
		return nil
	}
	view := &v1pb.ReportShareLink{
		Exists:      link.Active(now),
		Fingerprint: link.TokenFingerprint,
		Revoked:     link.RevokedAt != nil,
		CreateTime:  timestamppb.New(link.CreatedAt),
	}
	if link.ExpiresAt != nil {
		view.ExpiresAt = timestamppb.New(*link.ExpiresAt)
	}
	return view
}

// reportFormatToV1 projects the format registry's capability descriptor. The
// client chooses its viewer and anchor codec from this, so a new format needs no
// client-side content-type table.
func reportFormatToV1(contentType string) *v1pb.ReportFormat {
	format, ok := report.FormatForContentType(contentType)
	if !ok {
		return &v1pb.ReportFormat{ContentType: contentType, Viewer: v1pb.ReportViewer_REPORT_VIEWER_DOWNLOAD}
	}
	return &v1pb.ReportFormat{
		ContentType: contentType,
		Viewer:      reportViewerToV1(format.Viewer),
		AnchorKinds: format.AnchorKinds,
		MaxBytes:    format.MaxBytes,
	}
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
			Format:     reportFormatToV1(message.ContentType),
			SizeBytes:  message.SizeBytes,
			Sha256:     hex.EncodeToString(message.SHA256),
			Source:     reportSourceToV1(message.Source),
			CreateTime: timestamppb.New(message.CreatedAt),
			Deleted:    message.DeletedAt != nil,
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

// SetReportSharing replaces a report's members and workspace visibility. The
// owner and administrators may share; every member is validated first so a
// failed write changes nothing. Sharing a group is live membership: the report
// stores the group, never a snapshot of its members.
func (s *ReportService) SetReportSharing(ctx context.Context, req *connect.Request[v1pb.SetReportSharingRequest]) (*connect.Response[v1pb.Report], error) {
	workspaceID, message, err := s.reportResourceID(ctx, req.Msg.GetReport())
	if err != nil {
		return nil, err
	}
	visible, err := s.canViewReport(ctx, message)
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, reportNotFound(message.ResourceID)
	}
	allowed, err := s.callerCanManageReport(ctx, message)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("sharing a report requires its owner or an administrator"))
	}
	members, err := s.validateReportShareMembers(ctx, req.Msg.GetMembers())
	if err != nil {
		return nil, err
	}
	// The added set comes back from the replace, computed under the report row
	// lock: the people new to the report are the ones who get the doorbell, and two
	// concurrent writes of the same member notify once.
	added, err := s.store.ReplaceReportShares(ctx, message.ID, members, req.Msg.GetWorkspaceVisible(), int32(currentUserID(ctx)))
	if err != nil {
		if common.ErrorCode(err) == common.NotFound {
			return nil, reportNotFound(message.ResourceID)
		}
		if errors.Is(err, store.ErrReportShareGroupGone) {
			// The group was deleted after the member validation: the write changed
			// nothing, so the dialog can reopen with a fresh member list.
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to update the report sharing"))
	}
	message.WorkspaceVisible = req.Msg.GetWorkspaceVisible()
	scope := "member"
	if message.WorkspaceVisible {
		scope = "workspace"
	}
	s.metrics.ObserveReportShared(scope)
	s.notifyNewShares(ctx, workspaceID, message, added)
	// A sharing change can remove or add a viewer's access; refresh existing
	// Feishu link previews so the next pull reflects the new rule. This is
	// best-effort and never fails the sharing write; a disconnecting client must
	// not drop it.
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if _, refreshErr := s.store.MarkFeishuLinkPreviewRefresh(hookCtx, "report", message.ResourceID); refreshErr != nil {
		slog.Warn("failed to request link preview refresh after sharing change", log.WithError(refreshErr))
	}
	view, err := s.convertReport(ctx, workspaceID, message)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(view), nil
}

// notifyNewShares rings the inbox of every member a sharing write added, as the
// store reported the additions under its lock. A group is expanded at send time,
// so the people who are in it now are the ones told; a self-share and a
// workspace-wide visibility notify nobody.
func (s *ReportService) notifyNewShares(ctx context.Context, workspaceID string, message *store.ReportMessage, added []string) {
	recipients := make(map[int32]bool)
	for _, member := range added {
		switch {
		case strings.HasPrefix(member, common.UserNamePrefix):
			id, err := common.GetUserID(member)
			if err == nil && id > 0 {
				recipients[int32(id)] = true
			}
		case strings.HasPrefix(member, common.GroupPrefix):
			email, err := common.GetGroupEmail(member)
			if err != nil {
				continue
			}
			ids, err := s.store.ListGroupPrincipalIDs(ctx, email)
			if err != nil {
				slog.Warn("failed to expand a shared group for its notification",
					slog.String("group", email), log.WithError(err))
				continue
			}
			for _, id := range ids {
				recipients[id] = true
			}
		default:
		}
	}
	// A person removed from the report and added again is a new audience, so the
	// dedupe key carries this write's generation. A retried request does not ring
	// twice for a different reason: the replace computes the added set under the
	// report lock, so nobody is new and no notification is attempted at all.
	reportName := common.FormatReport(workspaceID, message.ResourceID)
	generationNano := time.Now().UTC().UnixNano()
	for recipientID := range recipients {
		s.notifyReport(ctx, recipientID,
			fmt.Sprintf("report-share:%s:%d:%d", reportName, recipientID, generationNano),
			storepb.ReportNotificationKind_REPORT_NOTIFICATION_KIND_SHARED,
			workspaceID, message, "", "", false)
	}
}

// ListReportShareCandidates searches the members a report can be shared with.
// It is a bounded display-name read: it never returns an email address for a
// user, and a group's canonical member (the group email) is all a group needs.
func (s *ReportService) ListReportShareCandidates(ctx context.Context, req *connect.Request[v1pb.ListReportShareCandidatesRequest]) (*connect.Response[v1pb.ListReportShareCandidatesResponse], error) {
	if _, err := s.reportWorkspace(ctx, req.Msg.GetParent()); err != nil {
		return nil, err
	}
	if !s.allowReportShareCandidateSearch(ctx, time.Now()) {
		return nil, connectThrottled()
	}
	limit := int(req.Msg.GetPageSize())
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	candidates, err := s.store.SearchReportShareCandidates(ctx, strings.TrimSpace(req.Msg.GetQuery()), limit)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to search the share candidates"))
	}
	response := &v1pb.ListReportShareCandidatesResponse{}
	for _, candidate := range candidates {
		response.Candidates = append(response.Candidates, &v1pb.ReportShareCandidate{
			Member:      candidate.Member,
			MemberType:  reportShareMemberTypeToV1(candidate.MemberType),
			DisplayName: candidate.DisplayName,
		})
	}
	return connect.NewResponse(response), nil
}

// allowReportShareCandidateSearch charges one picker search to the caller's
// budget. Each search runs two unindexed ILIKE scans, so a scripted loop is the
// risk; the dialog's debounce keeps normal typing far below the budget.
func (s *ReportService) allowReportShareCandidateSearch(ctx context.Context, now time.Time) bool {
	if s.stateCfg == nil || s.stateCfg.ReportShareCandidateRequestLimiter == nil {
		return true
	}
	return s.stateCfg.ReportShareCandidateRequestLimiter.Allow(fmt.Sprintf("user:%d", currentUserID(ctx)), now)
}

// validateReportShareMembers checks every member exists and is a shareable
// principal. It returns the deduplicated canonical list the store writes.
func (s *ReportService) validateReportShareMembers(ctx context.Context, members []string) ([]string, error) {
	seen := make(map[string]bool, len(members))
	out := make([]string, 0, len(members))
	for _, raw := range members {
		member := strings.TrimSpace(raw)
		if member == "" || seen[member] {
			continue
		}
		seen[member] = true
		switch {
		case strings.HasPrefix(member, common.UserNamePrefix):
			userID, err := common.GetUserID(member)
			if err != nil {
				return nil, connectErrorInvalid("invalid share member %q", member)
			}
			user, err := s.store.GetUserByID(ctx, userID)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the share member"))
			}
			if user == nil || user.MemberDeleted || user.Type != storepb.PrincipalType_END_USER {
				return nil, connectErrorInvalid("share member %q is not a workspace user", member)
			}
			member = common.FormatUserUID(userID)
		case strings.HasPrefix(member, common.GroupPrefix):
			email, err := common.GetGroupEmail(member)
			if err != nil {
				return nil, connectErrorInvalid("invalid share member %q", member)
			}
			group, err := s.store.GetGroup(ctx, email)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the share group"))
			}
			if group == nil {
				return nil, connectErrorInvalid("share member %q is not a workspace group", member)
			}
			member = common.FormatGroupEmail(email)
		default:
			return nil, connectErrorInvalid("share member %q must be users/{id} or groups/{email}", member)
		}
		out = append(out, member)
	}
	return out, nil
}

// reportForManagement applies the write gate shared by the sharing and link
// RPCs: a caller who may not see the report gets NotFound, a reader who is
// neither its owner nor an administrator gets PermissionDenied.
func (s *ReportService) reportForManagement(ctx context.Context, name string) (string, *store.ReportMessage, error) {
	workspaceID, message, err := s.reportResourceID(ctx, name)
	if err != nil {
		return "", nil, err
	}
	visible, err := s.canViewReport(ctx, message)
	if err != nil {
		return "", nil, err
	}
	if !visible {
		return "", nil, reportNotFound(message.ResourceID)
	}
	allowed, err := s.callerCanManageReport(ctx, message)
	if err != nil {
		return "", nil, err
	}
	if !allowed {
		return "", nil, connect.NewError(connect.CodePermissionDenied,
			errors.New("managing a report requires its owner or an administrator"))
	}
	return workspaceID, message, nil
}

// CreateReportShareLink mints the report's anonymous link. The workspace switch
// is checked before anything is written; a second call rotates, which revokes
// the previous token in the same transaction. The plaintext token is returned
// once and is redacted from the ledger by its field name.
func (s *ReportService) CreateReportShareLink(ctx context.Context, req *connect.Request[v1pb.CreateReportShareLinkRequest]) (*connect.Response[v1pb.CreateReportShareLinkResponse], error) {
	workspaceID, message, err := s.reportForManagement(ctx, req.Msg.GetReport())
	if err != nil {
		return nil, err
	}
	settings, err := dataquality.LoadSettings(ctx, s.store)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the workspace settings"))
	}
	if !settings.ReportPublicLinksEnabled {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("public report links are disabled in this workspace"))
	}
	expiresAt, err := shareLinkExpiry(req.Msg.GetExpiresAt(), time.Now())
	if err != nil {
		return nil, err
	}
	token, hash, fingerprint, err := report.NewShareLinkToken()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if _, err := s.store.ReplaceReportShareLink(ctx, message.ID, hash, fingerprint, int32(currentUserID(ctx)), expiresAt); err != nil {
		if common.ErrorCode(err) == common.NotFound {
			return nil, reportNotFound(message.ResourceID)
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to create the report share link"))
	}
	s.metrics.ObserveReportPublicLinkCreated()
	view, err := s.convertReport(ctx, workspaceID, message)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1pb.CreateReportShareLinkResponse{Token: token, Report: view}), nil
}

// RevokeReportShareLink revokes every live link of a report. Revoking when no
// link is live is a no-op, and it still answers the current sharing state.
func (s *ReportService) RevokeReportShareLink(ctx context.Context, req *connect.Request[v1pb.RevokeReportShareLinkRequest]) (*connect.Response[v1pb.RevokeReportShareLinkResponse], error) {
	workspaceID, message, err := s.reportForManagement(ctx, req.Msg.GetReport())
	if err != nil {
		return nil, err
	}
	if _, err := s.store.RevokeReportShareLink(ctx, message.ID); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to revoke the report share link"))
	}
	view, err := s.convertReport(ctx, workspaceID, message)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1pb.RevokeReportShareLinkResponse{Report: view}), nil
}

// shareLinkExpiry validates an owner-requested expiration. No expiration means
// an unexpiring link; an explicit one must be in the future and inside the
// deployment's maximum lifetime.
func shareLinkExpiry(value *timestamppb.Timestamp, now time.Time) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if err := value.CheckValid(); err != nil {
		return nil, connectErrorInvalid("expires_at is not a valid timestamp")
	}
	expiresAt := value.AsTime()
	if !expiresAt.After(now) {
		return nil, connectErrorInvalid("expires_at must be in the future")
	}
	if expiresAt.Sub(now) > report.MaxShareLinkLifetime {
		return nil, connectErrorInvalid("expires_at must be at most %d days from now", int(report.MaxShareLinkLifetime.Hours()/24))
	}
	return &expiresAt, nil
}

// GetSharedReport reads one public link's report metadata without a credential.
// The answer is the SharedReport whitelist: no resource name, no sharing graph,
// no content hash and no owner identity beyond a display name.
func (s *ReportService) GetSharedReport(ctx context.Context, req *connect.Request[v1pb.GetSharedReportRequest]) (*connect.Response[v1pb.SharedReport], error) {
	message, err := s.sharedReportFor(ctx, req.Msg.GetToken())
	if err != nil {
		return nil, err
	}
	view := &v1pb.SharedReport{
		Title:      message.Title,
		Summary:    message.Summary,
		Format:     reportFormatToV1(message.ContentType),
		SizeBytes:  message.SizeBytes,
		CreateTime: timestamppb.New(message.CreatedAt),
	}
	if message.OwnerPrincipalID > 0 {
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
	return connect.NewResponse(view), nil
}

// GetSharedReportContent reads one public link's exact bytes. It is the
// anonymous counterpart of GetReportContent and answers the same NotFound for
// every refused link.
func (s *ReportService) GetSharedReportContent(ctx context.Context, req *connect.Request[v1pb.GetSharedReportContentRequest]) (*connect.Response[v1pb.GetSharedReportContentResponse], error) {
	message, err := s.sharedReportFor(ctx, req.Msg.GetToken())
	if err != nil {
		return nil, err
	}
	content, err := s.reports.Content(ctx, message)
	if err != nil {
		if common.ErrorCode(err) == common.NotFound {
			return nil, sharedReportNotFound()
		}
		return nil, connect.NewError(connect.CodeInternal, errors.New("the report bytes could not be read"))
	}
	return connect.NewResponse(&v1pb.GetSharedReportContentResponse{
		Content:     content,
		ContentType: message.ContentType,
	}), nil
}

// sharedReportFor is the one anonymous gate: per-token budget, then the live
// link, READY report and workspace switch. Every refusal is the same NotFound
// so a caller cannot tell an unknown token from a revoked one.
func (s *ReportService) sharedReportFor(ctx context.Context, token string) (*store.ReportMessage, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		s.metrics.ObserveReportPublicRead("not-found")
		return nil, sharedReportNotFound()
	}
	hash := report.ShareLinkTokenHash(token)
	if !s.allowReportShareTokenRead(hash, time.Now()) {
		s.metrics.ObserveReportPublicRead("throttled")
		return nil, connectThrottled()
	}
	link, err := s.store.GetReportShareLinkByTokenHash(ctx, hash)
	if err != nil {
		s.metrics.ObserveReportPublicRead("error")
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the share link"))
	}
	if link == nil {
		s.metrics.ObserveReportPublicRead("not-found")
		return nil, sharedReportNotFound()
	}
	message, err := s.store.GetReportByID(ctx, link.ReportID)
	if err != nil {
		s.metrics.ObserveReportPublicRead("error")
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the shared report"))
	}
	settings, err := dataquality.LoadSettings(ctx, s.store)
	if err != nil {
		s.metrics.ObserveReportPublicRead("error")
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the workspace settings"))
	}
	if !report.PublicLinkReachable(message, link, settings.ReportPublicLinksEnabled, time.Now()) {
		s.metrics.ObserveReportPublicRead("not-found")
		return nil, sharedReportNotFound()
	}
	s.metrics.ObserveReportPublicRead("ok")
	return message, nil
}

// allowReportShareTokenRead charges one anonymous read to the presented token's
// own budget, so a leaked link used from many addresses is bounded independently
// of the per-address budget. The key is the digest the server computed from the
// token; every read of one link shares one bucket, and another link has its own.
func (s *ReportService) allowReportShareTokenRead(hash []byte, now time.Time) bool {
	if s.stateCfg == nil || s.stateCfg.ReportShareTokenRequestLimiter == nil {
		return true
	}
	return s.stateCfg.ReportShareTokenRequestLimiter.Allow(hex.EncodeToString(hash), now)
}

// sharedReportNotFound is the single refusal of the anonymous surface. It names
// neither the token nor the report.
func sharedReportNotFound() error {
	return connect.NewError(connect.CodeNotFound, errors.New("the shared report was not found"))
}

// connectThrottled answers an exhausted anonymous budget. Retry-After matches
// the fixed one-minute window every limiter counts over.
func connectThrottled() error {
	err := connect.NewError(connect.CodeResourceExhausted, errors.New("too many requests, try again later"))
	err.Meta().Set("Retry-After", "60")
	return err
}

// reportViewerLabel renders a stored content type as the metric label for the
// content read; the label set is the viewer registry's, so it stays bounded.
func reportViewerLabel(contentType string) string {
	switch report.ViewerOf(contentType) {
	case report.ViewerMarkdown:
		return "markdown"
	case report.ViewerHTML:
		return "html"
	default:
		return "download"
	}
}
