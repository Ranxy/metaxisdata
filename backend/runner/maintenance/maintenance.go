// Package maintenance runs the periodic housekeeping pass: it prunes rows that
// are already invisible (expired caches) or that a retention window explicitly
// bounds (the LLM debug log, OpenLineage runs).
package maintenance

import (
	"context"
	"log/slog"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	reportcomponent "github.com/Ranxy/metaxisdata/backend/component/report"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/runner"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// interval is how often the maintenance pass runs.
	interval = 6 * time.Hour
	// passTimeout bounds one pass. A wedged delete fails its remaining items and
	// the next tick retries them instead of a pass silently swallowing the ticks
	// that follow it. It is well above the usual pass so a large retention prune
	// still fits.
	passTimeout = time.Hour
	// maxRevalidationBatches bounds how many default revalidation batches one pass
	// drains. A revalidation leaves an edge whose relation is still unknown in
	// place, so that edge stays eligible for the same query: a backlog at or above
	// one batch would otherwise be re-read and rewritten until the deadline. The
	// budget ends the drain after a bounded amount of work; the next pass resumes
	// from the oldest rows.
	maxRevalidationBatches = 10

	// llmDebugLogRetention bounds the debug log. It stores full request and
	// response bodies, so it is not kept indefinitely; only enabled debug mode
	// writes to it at all.
	llmDebugLogRetention = 7 * 24 * time.Hour

	// openLineageDatasetSweepGrace is how long a dataset aggregate is left alone
	// before the sweep may decide it has no references. An ingest holds its rows
	// for the life of one transaction, so a row touched inside the grace period may
	// still have a writer that this pass cannot see.
	openLineageDatasetSweepGrace = time.Hour

	// connectedAppRetention keeps an expired or revoked connected app visible on
	// the management page for a while after it can no longer issue anything, so
	// an operator can see what ended recently. Past the window the row is
	// reclaimed; the audit ledger remains the permanent record.
	connectedAppRetention = 7 * 24 * time.Hour

	// Data quality retention. Executions belong to their dispatch batch and go
	// with it; issues keep their history for a quarter after resolution;
	// profiles and the LLM cache are measured against the data they describe and
	// expire quickly in comparison.
	qualityRunRetention        = 90 * 24 * time.Hour
	qualityIssueRetention      = 90 * 24 * time.Hour
	qualityProfileRetention    = 7 * 24 * time.Hour
	qualityLLMCacheRetention   = 7 * 24 * time.Hour
	qualitySuggestionRetention = 90 * 24 * time.Hour
	// External link codes are one-time, 10-minute credentials; used/expired rows keep
	// no authority and are reclaimed after a short grace for support.
	externalLinkCodeRetention = 30 * 24 * time.Hour
	// A finished outbound delivery is a diagnostic record: long enough to explain
	// a missed alert, short enough that the outbox does not grow forever.
	notificationDeliveryRetention = 30 * 24 * time.Hour
	// A finished drafting job is the record of one background AI run; it is kept
	// for a quarter like the suggestions it queued, while a pending/running job is
	// never pruned.

	// Reports are persisted until an owner deletes one, so the maintenance pass is
	// the reclaimer, not a retention policy. A deleted report keeps its tombstone
	// for a grace window so a mistaken delete can be restored from a backup; a
	// PENDING row only comes from a crash between the row write and the byte write;
	// a READY agent report no message delivers comes from a crash before the owner
	// row.
	reportDeletedGrace     = 7 * 24 * time.Hour
	reportPendingGrace     = time.Hour
	reportUndeliveredGrace = 24 * time.Hour
	// reportReclaimBatch bounds one pass' report reclamation; the next pass resumes.
	reportReclaimBatch = 500
	// patrolBackfillBatch bounds how many legacy patrol reports one pass converts.
	patrolBackfillBatch = 100
)

// LineageRevalidator re-checks ingested lineage whose endpoints the metadata
// registry did not know when it was stored, and whose column claims a relation
// that appeared later contradicts.
//
// The methods revalidate or backfill one bounded batch: limit 0 asks for the
// implementation's default batch, and hasMore reports whether the batch was full,
// so a caller can keep calling to drain a larger backlog.
type LineageRevalidator interface {
	RevalidateUnresolvedLineage(ctx context.Context, limit int) (revalidated, stillUnknown int, hasMore bool, err error)
	RevalidateContradictedColumnClaims(ctx context.Context, limit int) (revalidated, stillUnknown int, hasMore bool, err error)
	BackfillOpenLineageJobLineage(ctx context.Context, limit int) (resolved, rebuilt int, hasMore bool, err error)
}

// maintenanceStore is the slice of *store.Store the pass needs. Narrowing it here
// is what lets the pass be tested with a fake: the pass owns the order and error
// handling, the store owns the SQL.
type maintenanceStore interface {
	DeleteExpiredExplainSQLCache(ctx context.Context, olderThan time.Time) (int64, error)
	DeleteExpiredLLMDebugLog(ctx context.Context, olderThan time.Time) (int64, error)
	DeleteExpiredRevokedTokens(ctx context.Context, before time.Time) (int64, error)
	DeleteExpiredOAuthGrants(ctx context.Context, before time.Time) (int64, error)
	DeleteExpiredWebRefreshTokens(ctx context.Context, before time.Time) (int64, error)
	DeleteEmptyOpenLineageDatasets(ctx context.Context, olderThan time.Time) (int64, error)
	DeleteOpenLineageRunsBefore(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteExpiredQualityRuns(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteExpiredQualityIssues(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteExpiredQualitySuggestions(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteExpiredColumnProfiles(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteExpiredDataQualityLLMCache(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteExpiredExternalLinkCodes(ctx context.Context, cutoff time.Time) (int64, error)
	PruneNotificationDeliveries(ctx context.Context, before time.Time) (int64, error)
	GetWorkspaceGeneralSetting(ctx context.Context) (*storepb.WorkspaceProfileSetting, error)
	// Quality agent files reclaim their metadata rows and the bytes those rows own.
	ListQualityAgentFilesForPrune(ctx context.Context, pendingBefore, orphanBefore time.Time, limit int) ([]*store.QualityAgentFile, error)
	ReclaimUnreferencedQualityAgentFile(ctx context.Context, id int64) (*store.QualityAgentFile, error)
	DeleteOrphanFileBlobs(ctx context.Context, olderThan time.Time, backend string) (int64, error)
	// Reports: reclaim rows past their grace and backfill legacy patrol artifacts.
	DeleteStalePendingReports(ctx context.Context, before time.Time, limit int) (int64, error)
	DeleteReclaimedReports(ctx context.Context, before time.Time, limit int) (int64, error)
	DeleteUndeliveredAgentReports(ctx context.Context, before time.Time, limit int) (int64, error)
	DeleteUndeliveredSystemReports(ctx context.Context, before time.Time, limit int) (int64, error)
	ListLegacyQualityAgentReports(ctx context.Context, limit int) ([]*store.QualityAgentReportMessage, error)
	GetQualityAgentByID(ctx context.Context, agentID int64) (*store.QualityAgentMessage, error)
	SetQualityAgentReportReportID(ctx context.Context, reportRowID int64, reportResourceID string) error
}

// reportArtifactCreator is the narrow create path the patrol backfill uses. The
// report component implements it; the interface keeps the pass testable and
// independent of the component's other reads.
type reportArtifactCreator interface {
	Create(ctx context.Context, input *reportcomponent.CreateInput) (*store.ReportMessage, bool, error)
}

// Runner prunes data with a retention window.
type Runner struct {
	store       maintenanceStore
	revalidator LineageRevalidator
	// now is time.Now.UTC in production; a test fixes it so the retention and
	// grace cutoffs are exact.
	now func() time.Time
	// interval and passTimeout carry the production constants; a test overrides
	// them to keep the cadence and the pass bound observable without waiting.
	interval    time.Duration
	passTimeout time.Duration
	// metrics records pass outcomes; a nil value disables instrumentation.
	metrics *metrics.Metrics
	// reports creates the durable artifact a legacy patrol report is backfilled to.
	// Nil skips the backfill; the rows keep rendering as legacy markdown.
	reports reportArtifactCreator
	// fileStore resolves the storage backend a quality agent file row names. Nil
	// skips both file items: without it no bytes can be removed, and deleting the
	// metadata first would leave bytes nothing can ever address again.
	fileStore *filestore.Registry
}

// NewRunner creates a maintenance runner.
func NewRunner(stores *store.Store, revalidator LineageRevalidator, m *metrics.Metrics) *Runner {
	return &Runner{
		store:       stores,
		revalidator: revalidator,
		now:         func() time.Time { return time.Now().UTC() },
		interval:    interval,
		passTimeout: passTimeout,
		metrics:     m,
	}
}

// SetFileStore wires the storage registry the file reclamation deletes through. The
// server calls it after construction; nil keeps both file items no-ops.
func (r *Runner) SetFileStore(registry *filestore.Registry) {
	r.fileStore = registry
}

// Name identifies the runner in the server's lifecycle logs.
func (*Runner) Name() string { return "maintenance" }

// Run blocks until ctx is cancelled.
func (r *Runner) Run(ctx context.Context) {
	r.runOnce(ctx)

	// The wait is jittered and re-armed after each pass, so a restart does not keep
	// the maintenance prune aligned with the other periodic runners. A pass that
	// runs long delays the next tick instead of stacking one behind it.
	timer := time.NewTimer(runner.Jitter(r.interval))
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			r.runOnce(ctx)
			timer.Reset(runner.Jitter(r.interval))
		case <-ctx.Done():
			return
		}
	}
}

// maintenanceItem is one delete the pass runs. Its name keys the summary, and the
// messages are what an operator greps for.
type maintenanceItem struct {
	name    string
	failure string
	success string
	delete  func(context.Context) (int64, error)
}

// passSummary is what one pass deleted and what it could not do. It is returned
// for tests and logged as the pass' single summary line.
type passSummary struct {
	// counts holds what each item removed or revalidated, keyed by item name. It
	// is not only row deletions: the lineage items count the edges they re-checked.
	counts map[string]int64
	// failed lists the items that returned an error; the pass still ran the ones
	// after them.
	failed []string
	// retentionSkipped explains why the OpenLineage runs were not pruned, and is
	// empty when the retention item ran.
	retentionSkipped string
}

func (r *Runner) runOnce(ctx context.Context) *passSummary {
	started := r.now()
	// Every item sees the pass deadline, so a stuck delete cannot extend the pass
	// and the items after it fail fast instead of hanging.
	passCtx, cancel := context.WithTimeout(ctx, r.passTimeout)
	defer cancel()

	summary := &passSummary{counts: make(map[string]int64)}
	// The cutoffs share the pass' start time: they are the retention and grace
	// windows measured from when this pass began, not from each item's own clock.
	now := started

	items := []maintenanceItem{
		{
			name:    "explain_sql_cache",
			failure: "Failed to prune the explain SQL cache",
			success: "Pruned expired explain SQL cache entries",
			delete: func(ctx context.Context) (int64, error) {
				return r.store.DeleteExpiredExplainSQLCache(ctx, now.Add(-store.ExplainSQLCacheTTL))
			},
		},
		{
			name:    "llm_debug_log",
			failure: "Failed to prune the LLM debug log",
			success: "Pruned expired LLM debug log entries",
			delete: func(ctx context.Context) (int64, error) {
				return r.store.DeleteExpiredLLMDebugLog(ctx, now.Add(-llmDebugLogRetention))
			},
		},
		{
			// A revoked token is only kept until the token's own expiry: past that
			// its exp claim refuses it, so the record can refuse nothing.
			name:    "revoked_tokens",
			failure: "Failed to prune revoked access tokens",
			success: "Pruned expired revoked access token records",
			delete: func(ctx context.Context) (int64, error) {
				return r.store.DeleteExpiredRevokedTokens(ctx, now)
			},
		},
		{
			// A connected app past its expiry can issue nothing, and the rotation
			// path no longer drops the row it consumes (the row is the connection's
			// identity), so what is left is a connection nobody came back to. It
			// stays listed for a retention window and is then reclaimed; the web
			// session's row is reclaimed by expiry alone, as before. Reported
			// separately because a large count means different things for each.
			name:    "oauth_grants",
			failure: "Failed to prune expired OAuth grants",
			success: "Pruned expired OAuth grants",
			delete: func(ctx context.Context) (int64, error) {
				return r.store.DeleteExpiredOAuthGrants(ctx, now.Add(-connectedAppRetention))
			},
		},
		{
			name:    "web_refresh_tokens",
			failure: "Failed to prune web refresh tokens",
			success: "Pruned expired web refresh tokens",
			delete: func(ctx context.Context) (int64, error) {
				return r.store.DeleteExpiredWebRefreshTokens(ctx, now)
			},
		},
		{
			// Executions cascade with their internal dispatch batch, so this one
			// item reclaims both.
			name:    "quality_runs",
			failure: "Failed to prune expired quality runs",
			success: "Pruned expired quality runs and their executions",
			delete: func(ctx context.Context) (int64, error) {
				return r.store.DeleteExpiredQualityRuns(ctx, now.Add(-qualityRunRetention))
			},
		},
		{
			// Only resolved issues have a retention window; an open issue is the
			// current state of its rule.
			name:    "quality_issues",
			failure: "Failed to prune resolved quality issues",
			success: "Pruned resolved quality issues",
			delete: func(ctx context.Context) (int64, error) {
				return r.store.DeleteExpiredQualityIssues(ctx, now.Add(-qualityIssueRetention))
			},
		},
		{
			name:    "column_profiles",
			failure: "Failed to prune stale column profiles",
			success: "Pruned stale column profiles",
			delete: func(ctx context.Context) (int64, error) {
				return r.store.DeleteExpiredColumnProfiles(ctx, now.Add(-qualityProfileRetention))
			},
		},
		{
			name:    "data_quality_llm_cache",
			failure: "Failed to prune the data quality LLM cache",
			success: "Pruned expired data quality LLM cache entries",
			delete: func(ctx context.Context) (int64, error) {
				return r.store.DeleteExpiredDataQualityLLMCache(ctx, now.Add(-qualityLLMCacheRetention))
			},
		},
		{
			// Only closed suggestions are pruned; a pending one is still waiting
			// for a reviewer.
			name:    "quality_suggestions",
			failure: "Failed to prune closed quality suggestions",
			success: "Pruned closed quality suggestions",
			delete: func(ctx context.Context) (int64, error) {
				return r.store.DeleteExpiredQualitySuggestions(ctx, now.Add(-qualitySuggestionRetention))
			},
		},
		{
			name:    "external_link_codes",
			failure: "Failed to prune expired external link codes",
			success: "Pruned expired external link codes",
			delete: func(ctx context.Context) (int64, error) {
				return r.store.DeleteExpiredExternalLinkCodes(ctx, now.Add(-externalLinkCodeRetention))
			},
		},
		{
			// The row is deleted first, under a lock that re-checks whether a
			// message delivered it, and its bytes after; a crash between the two
			// leaves bytes the orphan-blob sweep reclaims, while the reverse order
			// could delete bytes of a file a concurrent wake just delivered.
			name:    "quality_agent_files",
			failure: "Failed to reclaim the quality agent files",
			success: "Reclaimed the quality agent files",
			delete: func(ctx context.Context) (int64, error) {
				return r.pruneQualityAgentFiles(ctx, now)
			},
		},
		{
			// Report rows are invisible long before they are reclaimed: a deleted row
			// is a tombstone, a PENDING row is a crash, and an undelivered agent row is
			// a crash before the owner message. The bytes follow the row and are swept
			// by file_blobs below.
			name:    "reports",
			failure: "Failed to reclaim the report rows",
			success: "Reclaimed the report rows",
			delete: func(ctx context.Context) (int64, error) {
				return r.pruneReports(ctx, now)
			},
		},
		{
			// A metadata-row cascade does not reach file_blob, so bytes whose row is
			// gone are swept separately; the PostgreSQL backend is the only one that
			// can leave them.
			name:    "file_blobs",
			failure: "Failed to sweep the orphan file blobs",
			success: "Swept the orphan file blobs",
			delete: func(ctx context.Context) (int64, error) {
				return r.sweepOrphanFileBlobs(ctx, now)
			},
		},
		{
			// Only terminal deliveries are pruned; a queued one is still work.
			name:    "notification_deliveries",
			failure: "Failed to prune finished notification deliveries",
			success: "Pruned finished notification deliveries",
			delete: func(ctx context.Context) (int64, error) {
				return r.store.PruneNotificationDeliveries(ctx, now.Add(-notificationDeliveryRetention))
			},
		},
	}
	for _, item := range items {
		pruneItem(passCtx, summary, item)
	}

	r.revalidateIngestedLineage(passCtx, summary)

	// A run deleted outside the store's own paths - a hand-written DELETE, or a
	// cleanup someone ran against the ledger - takes its references with it but not
	// the dataset aggregates the ingest built from them, and the pages would keep
	// offering datasets nothing references. The retention prune reconciles the
	// datasets it prunes; this sweeps what every other deletion left behind. It is
	// not a retention policy, so it runs whether or not a window is set, and before
	// the retention item whose setting read may fail.
	pruneItem(passCtx, summary, maintenanceItem{
		name:    "empty_openlineage_datasets",
		failure: "Failed to sweep the empty OpenLineage datasets",
		success: "Swept OpenLineage datasets nothing references",
		delete: func(ctx context.Context) (int64, error) {
			return r.store.DeleteEmptyOpenLineageDatasets(ctx, now.Add(-openLineageDatasetSweepGrace))
		},
	})

	// OpenLineage runs are audit data and are kept forever unless an admin sets a
	// retention window in the workspace profile setting. The setting read is a step
	// of its own: its failure skips only this retention item, never the items above.
	r.pruneOpenLineageRuns(passCtx, now, summary)

	// Legacy patrol reports become durable artifacts. This is not retention: a row
	// whose backfill fails keeps rendering as markdown and is retried next pass.
	pruneItem(passCtx, summary, maintenanceItem{
		name:    "patrol_report_artifacts",
		failure: "Failed to backfill the legacy patrol reports",
		success: "Backfilled the legacy patrol reports",
		delete: func(ctx context.Context) (int64, error) {
			return r.backfillPatrolReports(ctx)
		},
	})

	slog.Info("Maintenance pass finished",
		slog.Duration("duration", r.now().Sub(started)),
		slog.Any("counts", summary.counts),
		slog.Any("failed", summary.failed),
		slog.String("retentionSkipped", summary.retentionSkipped))
	// One observation per pass: the items are already aggregated here, and a
	// per-item hook would double count them.
	r.metrics.ObserveMaintenancePass(len(summary.failed) == 0, r.now().Sub(started), rowCounts(summary.counts), summary.failed)
	return summary
}

// rowCounts drops the lineage revalidation items from a pass summary's counts:
// they count edges re-checked rather than rows deleted, so folding them into the
// deleted-rows counter would make its value meaningless.
func rowCounts(counts map[string]int64) map[string]int64 {
	rows := make(map[string]int64, len(counts))
	for item, count := range counts {
		switch item {
		case "unresolved_lineage", "contradicted_column_claims",
			"openlineage_job_lineage_refs", "openlineage_job_lineage_tasks":
			continue
		default:
			rows[item] = count
		}
	}
	return rows
}

// pruneItem runs one delete and records its outcome. A failure is logged and the
// pass moves on: one broken table must not hold back the rest of the housekeeping
// for another tick.
func pruneItem(ctx context.Context, summary *passSummary, item maintenanceItem) {
	deleted, err := item.delete(ctx)
	if err != nil {
		summary.failed = append(summary.failed, item.name)
		slog.Error(item.failure, log.WithError(err))
		return
	}
	summary.counts[item.name] = deleted
	if deleted > 0 {
		slog.Info(item.success, slog.Int64("count", deleted))
	}
}

// revalidateIngestedLineage re-checks the ingested edges the registry can now
// judge. It runs before the retention item, so a setting read failure cannot skip
// it. Each revalidation drains as many bounded batches as the pass deadline and
// the batch budget allow, so a backlog larger than the implementation's batch is
// worked off in one pass instead of one batch per six hours.
func (r *Runner) revalidateIngestedLineage(ctx context.Context, summary *passSummary) {
	if r.revalidator == nil {
		return
	}

	// An existing deployment has OpenLineage runs whose dataset references predate
	// resolved identities and whose job edges were never stored. Resolve those
	// references and rebuild the missing job edges once; new ingestion maintains
	// them in the same transaction as the run.
	resolvedReferences, rebuiltTasks, truncatedBackfill, err := drainRevalidation(ctx, func(ctx context.Context) (int, int, bool, error) {
		return r.revalidator.BackfillOpenLineageJobLineage(ctx, 0)
	})
	if err != nil {
		summary.failed = append(summary.failed, "openlineage_job_lineage")
		slog.Error("Failed to backfill OpenLineage job lineage", log.WithError(err))
	}
	if resolvedReferences > 0 || rebuiltTasks > 0 {
		summary.counts["openlineage_job_lineage_refs"] = int64(resolvedReferences)
		summary.counts["openlineage_job_lineage_tasks"] = int64(rebuiltTasks)
		slog.Info("Backfilled OpenLineage job lineage",
			slog.Int("resolvedReferences", resolvedReferences),
			slog.Int("rebuiltTasks", rebuiltTasks),
			slog.Bool("truncated", truncatedBackfill))
	}

	// Ingested lineage that named a relation the registry did not have is
	// re-checked here: once the relation has been synced its columns can be
	// validated, and what is still unknown is counted rather than kept silent.
	revalidated, stillUnknown, truncated, err := drainRevalidation(ctx, func(ctx context.Context) (int, int, bool, error) {
		return r.revalidator.RevalidateUnresolvedLineage(ctx, 0)
	})
	if err != nil {
		summary.failed = append(summary.failed, "unresolved_lineage")
		slog.Error("Failed to revalidate lineage with an unknown endpoint", log.WithError(err))
	} else {
		summary.counts["unresolved_lineage"] = int64(revalidated)
		if revalidated > 0 || stillUnknown > 0 {
			slog.Info("Revalidated lineage with an unknown endpoint",
				slog.Int("edges", revalidated),
				slog.Int("objectsStillUnknown", stillUnknown),
				slog.Bool("backlogRemaining", truncated))
		}
	}

	// A relation that has appeared since the pass above takes its edges out of
	// that sweep - they no longer have an unknown endpoint - so the claims they
	// could not be checked against are swept on their own.
	revalidated, _, truncated, err = drainRevalidation(ctx, func(ctx context.Context) (int, int, bool, error) {
		return r.revalidator.RevalidateContradictedColumnClaims(ctx, 0)
	})
	if err != nil {
		summary.failed = append(summary.failed, "contradicted_column_claims")
		slog.Error("Failed to revalidate lineage with a contradicted column claim", log.WithError(err))
	} else {
		summary.counts["contradicted_column_claims"] = int64(revalidated)
		if revalidated > 0 {
			slog.Info("Revalidated lineage with a contradicted column claim",
				slog.Int("edges", revalidated),
				slog.Bool("backlogRemaining", truncated))
		}
	}
}

// drainRevalidation calls revalidate until it reports no more pending edges, the
// pass context ends, or the batch budget is spent, summing what the batches did.
// The pass deadline and the budget bound the drain: a truncated drain is not a
// failure, because the next pass picks up the remaining edges, so it returns what
// was done and whether more remains.
func drainRevalidation(ctx context.Context, revalidate func(context.Context) (int, int, bool, error)) (revalidated, stillUnknown int, truncated bool, err error) {
	for batches := 0; ctx.Err() == nil && batches < maxRevalidationBatches; batches++ {
		batchRevalidated, batchStillUnknown, hasMore, err := revalidate(ctx)
		if err != nil {
			return revalidated, stillUnknown, false, err
		}
		revalidated += batchRevalidated
		stillUnknown += batchStillUnknown
		if !hasMore {
			return revalidated, stillUnknown, false, nil
		}
		truncated = true
	}
	return revalidated, stillUnknown, truncated, nil
}

// pruneOpenLineageRuns applies the workspace retention window to OpenLineage runs.
// It is separate from the other items because its setting read can fail, and that
// failure must skip this item only.
func (r *Runner) pruneOpenLineageRuns(ctx context.Context, now time.Time, summary *passSummary) {
	setting, err := r.store.GetWorkspaceGeneralSetting(ctx)
	if err != nil {
		summary.retentionSkipped = "workspace setting unavailable"
		slog.Error("Failed to load the OpenLineage retention setting, skipping the retention prune", log.WithError(err))
		return
	}
	days := int(setting.GetOpenlineageRetentionDays())
	if days <= 0 {
		summary.retentionSkipped = "no retention window set"
		slog.Info("Skipping the OpenLineage retention prune: no retention window is set")
		return
	}

	deleted, err := r.store.DeleteOpenLineageRunsBefore(ctx, now.AddDate(0, 0, -days))
	if err != nil {
		summary.failed = append(summary.failed, "openlineage_runs")
		slog.Error("Failed to prune OpenLineage runs", log.WithError(err))
		return
	}
	summary.counts["openlineage_runs"] = deleted
	if deleted > 0 {
		slog.Info("Pruned expired OpenLineage runs", slog.Int64("count", deleted), slog.Int("retentionDays", days))
	}
}
