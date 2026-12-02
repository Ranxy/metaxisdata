package maintenance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	reportcomponent "github.com/Ranxy/metaxisdata/backend/component/report"
)

// SetReportCreator wires the report component the patrol backfill creates
// artifacts with. Nil skips the backfill.
func (r *Runner) SetReportCreator(creator reportArtifactCreator) {
	r.reports = creator
}

// pruneReports reclaims one bounded batch of report rows that are already
// invisible: a PENDING row from a crashed write, a soft-deleted row past its
// grace, and a READY agent report no message ever delivered. The row goes first;
// its bytes become orphans and the file_blobs sweep reclaims them on a later pass,
// so a crash between the two can only leave bytes, never a row that names nothing.
func (r *Runner) pruneReports(ctx context.Context, now time.Time) (int64, error) {
	pending, pendingErr := r.store.DeleteStalePendingReports(ctx, now.Add(-reportPendingGrace), reportReclaimBatch)
	deleted, deletedErr := r.store.DeleteReclaimedReports(ctx, now.Add(-reportDeletedGrace), reportReclaimBatch)
	undelivered, undeliveredErr := r.store.DeleteUndeliveredAgentReports(ctx, now.Add(-reportUndeliveredGrace), reportReclaimBatch)
	system, systemErr := r.store.DeleteUndeliveredSystemReports(ctx, now.Add(-reportUndeliveredGrace), reportReclaimBatch)
	reclaimed := pending + deleted + undelivered + system
	failure := errors.Join(pendingErr, deletedErr, undeliveredErr, systemErr)
	if reclaimed > 0 {
		slog.Info("Reclaimed report rows",
			slog.Int64("pending", pending), slog.Int64("deleted", deleted),
			slog.Int64("undelivered", undelivered), slog.Int64("undelivered_system", system))
	}
	return reclaimed, failure
}

// backfillPatrolReports turns legacy patrol reports (rows that predate the report
// artifact) into durable reports and points the row at the artifact. The key is
// the patrol row's own resource id -- the same key the patrol runner uses -- so a
// row whose artifact was already created but not linked (a crash between the two)
// reuses that artifact instead of creating an orphan and a duplicate. A failure
// keeps the legacy markdown and is retried on the next pass, so a report
// generator never blocks on the backfill.
func (r *Runner) backfillPatrolReports(ctx context.Context) (int64, error) {
	if r.reports == nil {
		return 0, nil
	}
	legacy, err := r.store.ListLegacyQualityAgentReports(ctx, patrolBackfillBatch)
	if err != nil {
		return 0, err
	}
	linked := int64(0)
	failed := 0
	for _, row := range legacy {
		if row == nil {
			continue
		}
		agent, err := r.store.GetQualityAgentByID(ctx, row.AgentID)
		if err != nil {
			failed++
			slog.Warn("Failed to read the agent of a legacy patrol report",
				slog.Int64("reportRow", row.ID), log.WithError(err))
			continue
		}
		ownerID := int32(0)
		createdByID := int32(0)
		if agent != nil {
			if agent.OwnerPrincipalID != nil {
				ownerID = *agent.OwnerPrincipalID
			}
			createdByID = int32(agent.PrincipalID)
		}
		artifact, _, err := r.reports.Create(ctx, &reportcomponent.CreateInput{
			WorkspaceID:          row.WorkspaceID,
			OwnerPrincipalID:     ownerID,
			CreatedByPrincipalID: createdByID,
			AgentID:              row.AgentID,
			Source:               reportcomponent.SourceSystem,
			Title:                fmt.Sprintf("Quality patrol report %s", row.PeriodKey),
			ContentType:          "text/markdown",
			Content:              []byte(row.BodyMarkdown),
			PeriodStart:          &row.PeriodStart,
			PeriodEnd:            &row.PeriodEnd,
			IdempotencyKey:       reportcomponent.PatrolReportIdempotencyKey(row.ResourceID),
		})
		if err != nil {
			failed++
			slog.Warn("Failed to backfill a legacy patrol report",
				slog.Int64("reportRow", row.ID), log.WithError(err))
			continue
		}
		if err := r.store.SetQualityAgentReportReportID(ctx, row.ID, artifact.ResourceID); err != nil {
			failed++
			slog.Warn("Failed to link a backfilled patrol report",
				slog.Int64("reportRow", row.ID), log.WithError(err))
			continue
		}
		linked++
	}
	if failed > 0 {
		return linked, fmt.Errorf("backfilled %d of %d legacy patrol reports; %d will retry", linked, len(legacy), failed)
	}
	return linked, nil
}
