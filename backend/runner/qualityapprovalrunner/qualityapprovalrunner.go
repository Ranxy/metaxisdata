// Package qualityapprovalrunner executes approved action plans independently of
// the model session: it claims APPROVED approvals, runs one frozen plan, records
// the deterministic result and expires pending approvals whose decision window
// elapsed.
package qualityapprovalrunner

import (
	"context"
	"log/slog"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	defaultInterval = 2 * time.Second
	claimLimit      = 20
	expireLimit     = 100
	claimLease      = 10 * time.Minute
)

// Executor runs one already-claimed action approval.
type Executor interface {
	ExecuteQualityAgentActionApproval(ctx context.Context, approval *store.QualityAgentActionApprovalMessage) error
}

// Runner polls approved action plans and executes them once.
type Runner struct {
	store    *store.Store
	executor Executor
	metrics  *metrics.Metrics
	now      func() time.Time
	interval time.Duration
}

// NewRunner builds the approval runner over the store and the application-layer
// executor.
func NewRunner(stores *store.Store, executor Executor) *Runner {
	return &Runner{
		store:    stores,
		executor: executor,
		now:      func() time.Time { return time.Now().UTC() },
		interval: defaultInterval,
	}
}

// SetMetrics wires approval lifecycle and backlog metrics. Nil disables them.
func (r *Runner) SetMetrics(m *metrics.Metrics) {
	r.metrics = m
}

// SetInterval overrides how often the runner claims approvals. Zero disables
// the periodic loop; tests use a short interval.
func (r *Runner) SetInterval(interval time.Duration) {
	r.interval = interval
}

// Name identifies the runner in logs.
func (*Runner) Name() string {
	return "qualityapproval"
}

// Run polls until ctx is cancelled.
func (r *Runner) Run(ctx context.Context) {
	if r.interval <= 0 || r.store == nil || r.executor == nil {
		return
	}
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()
	for {
		r.runOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *Runner) runOnce(ctx context.Context) {
	now := r.now()
	if expired, err := r.store.ExpireQualityAgentActionApprovals(ctx, now, expireLimit); err != nil {
		slog.Warn("failed to expire pending action approvals", log.WithError(err))
	} else {
		for _, approval := range expired {
			r.refreshExpiredCard(ctx, approval)
			r.metrics.CountAgentActionApproval(metrics.AgentActionApprovalExpired)
		}
	}
	claimed, err := r.store.ClaimQualityAgentActionApprovals(ctx, now, claimLimit, claimLease)
	if err != nil {
		slog.Warn("failed to claim approved action approvals", log.WithError(err))
	} else {
		for _, approval := range claimed {
			r.execute(ctx, approval)
		}
	}
	if count, err := r.store.CountPendingQualityAgentActionApprovals(ctx); err == nil {
		r.metrics.SetAgentActionApprovalsPending(count)
	}
}

func (r *Runner) execute(ctx context.Context, approval *store.QualityAgentActionApprovalMessage) {
	defer func() {
		if recovered := recover(); recovered != nil {
			slog.Error("action approval execution panicked",
				slog.Int64("approval", approval.ID), slog.Any("panic", recovered))
		}
	}()
	if err := r.executor.ExecuteQualityAgentActionApproval(ctx, approval); err != nil {
		slog.Warn("failed to execute an approved action plan",
			slog.Int64("approval", approval.ID), slog.String("resource", approval.ResourceID), log.WithError(err))
	}
}

func (r *Runner) refreshExpiredCard(ctx context.Context, approval *store.QualityAgentActionApprovalMessage) {
	if approval == nil {
		return
	}
	if err := agentim.UpdateQualityAgentActionApprovalCard(ctx, r.store, approval, agentim.CardUpdateHint{}); err != nil {
		slog.Warn("failed to refresh an expired action approval card",
			slog.String("approval", approval.ResourceID), log.WithError(err))
	}
}
