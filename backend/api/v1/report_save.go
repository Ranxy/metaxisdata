package v1

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/report"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
)

// QualityReportSource renders one target's quality report for saving: the
// document to store and the stable fingerprint the dedupe key uses. The data
// quality service implements it; the interface keeps the report service from
// depending on the whole quality surface.
type QualityReportSource interface {
	RenderQualityReportForSave(ctx context.Context, parent, targetGUID string, metaType v1pb.MetaType, trendDays int32, language string) ([]byte, string, error)
}

// SetQualityReportSource wires the renderer SaveQualityReport stores. It is a
// setter because the data quality service is constructed after the report
// service in the server wiring.
func (s *ReportService) SetQualityReportSource(source QualityReportSource) {
	s.qualityReports = source
}

// SaveQualityReport stores one rendered quality report as a durable report. It
// renders through the export path, so the saved document is the one the download
// produces and the target's own read permission is the gate; the response is the
// report, and a retried save of the same content on the same UTC day returns the
// report it already wrote.
func (s *ReportService) SaveQualityReport(ctx context.Context, req *connect.Request[v1pb.SaveQualityReportRequest]) (*connect.Response[v1pb.Report], error) {
	workspaceID, err := s.reportWorkspace(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	if s.qualityReports == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("quality report rendering is not configured"))
	}
	targetGUID := strings.TrimSpace(req.Msg.GetTargetGuid())
	if targetGUID == "" {
		return nil, connectErrorInvalid("target_guid is required")
	}
	document, fingerprint, err := s.qualityReports.RenderQualityReportForSave(ctx,
		common.FormatWorkspace(workspaceID), targetGUID, req.Msg.GetMetaType(), req.Msg.GetTrendDays(), req.Msg.GetLanguage())
	if err != nil {
		return nil, err
	}
	if expected := req.Msg.GetExpectedSizeBytes(); expected > 0 && int64(len(document)) != expected {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("the quality report changed since it was previewed; render it again"))
	}
	title := strings.TrimSpace(req.Msg.GetTitle())
	if title == "" {
		title = fmt.Sprintf("Quality report %s", time.Now().UTC().Format("2006-01-02"))
	}
	ownerID := int32(currentUserID(ctx))
	artifact, _, err := s.reports.Create(ctx, &report.CreateInput{
		WorkspaceID:          workspaceID,
		OwnerPrincipalID:     ownerID,
		CreatedByPrincipalID: ownerID,
		Source:               report.SourceUser,
		Title:                title,
		ContentType:          "text/html",
		Content:              document,
		IdempotencyKey:       qualityExportIdempotencyKey(ownerID, targetGUID, fingerprint),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to save the quality report"))
	}
	view, err := s.convertReport(ctx, workspaceID, artifact)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(view), nil
}

// qualityExportIdempotencyKey is the save's dedupe key: the same person saving
// the same report content on the same UTC day converges on one report. The owner
// is part of the key because a saved report belongs to the person who saved it --
// a workspace-wide key would hand a second saver the first saver's private
// report, which they then cannot open.
//
// The fingerprint is the only content input. The request's language, meta type
// and window are deliberately absent: the renderer normalises them (an unknown
// language falls back to English, a wider window is clamped), so keying on the
// raw spelling would let a caller mint a new key -- and a new durable 2 MiB
// report -- for a document that is byte-identical to one already stored.
func qualityExportIdempotencyKey(ownerID int32, targetGUID, fingerprint string) string {
	return fmt.Sprintf("quality-export:%d:%s:%s", ownerID, targetGUID, fingerprint)
}

// DeleteReport soft-deletes one report. Every read turns into NotFound, the
// conversation card becomes a tombstone, and a maintenance pass reclaims the row
// and bytes after the grace window. The sharing link is revoked in the same
// request so a forwarded link stops immediately rather than at row reclamation.
func (s *ReportService) DeleteReport(ctx context.Context, req *connect.Request[v1pb.DeleteReportRequest]) (*connect.Response[emptypb.Empty], error) {
	_, message, err := s.reportForManagement(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	if err := s.store.SoftDeleteReport(ctx, message.ID, time.Now().UTC()); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to delete the report"))
	}
	if _, err := s.store.RevokeReportShareLink(ctx, message.ID); err != nil {
		// The report is already unreadable; a link that cannot be revoked is a
		// problem for the maintenance pass to retry, not a reason to fail a delete
		// the owner already made.
		slog.Warn("failed to revoke a deleted report's public link",
			slog.String("report", message.ResourceID), log.WithError(err))
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}
