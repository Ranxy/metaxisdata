package maintenance

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	reportcomponent "github.com/Ranxy/metaxisdata/backend/component/report"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// passTime is the fixed clock the tests give the runner, so every cutoff can be
// asserted exactly.
var passTime = time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)

// fakeStore records the cutoffs the pass asks for and returns the configured
// counts and errors. A delete whose name is in block waits for the pass deadline,
// which is how a timeout is tested without a real slow query.
type fakeStore struct {
	mu sync.Mutex

	calls   map[string]int
	cutoffs map[string]time.Time
	deleted map[string]int64
	errs    map[string]error
	block   string

	setting    *storepb.WorkspaceProfileSetting
	settingErr error

	// Quality agent files: the prune read returns candidates, every reclaim records
	// the row it deleted, and delivered marks the candidates a message attached so
	// the re-check can be exercised.
	files         []*store.QualityAgentFile
	filesErr      error
	pendingBefore time.Time
	orphanBefore  time.Time
	pruneLimit    int
	delivered     map[int64]bool
	reclaimedIDs  []int64
	reclaimErr    error
	blobBackend   string
	// order, when set, records the blob and row deletions of one pass in sequence.
	order *[]string
	// recordDeletes adds every fake delete call's kind to order, so a test can pin
	// which reclaimer ran before the blob sweep.
	recordDeletes bool

	// Legacy patrol reports and the agent each names; linked records the artifact
	// each row was pointed at.
	legacy     []*store.QualityAgentReportMessage
	legacyErr  error
	agents     map[int64]*store.QualityAgentMessage
	linkedRows map[int64]string

	// touched is closed by the first delete call, so a test can observe Run
	// without sleeping.
	touched chan struct{}
	once    sync.Once
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		calls:   make(map[string]int),
		cutoffs: make(map[string]time.Time),
		deleted: make(map[string]int64),
		errs:    make(map[string]error),
		touched: make(chan struct{}),
	}
}

// delete is the shared body of the fake delete methods.
func (f *fakeStore) delete(ctx context.Context, name string, cutoff time.Time) (int64, error) {
	f.mu.Lock()
	f.calls[name]++
	f.cutoffs[name] = cutoff
	block := f.block == name
	f.mu.Unlock()
	f.once.Do(func() { close(f.touched) })

	if block {
		<-ctx.Done()
		return 0, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.recordDeletes {
		f.recordOrderLocked("delete:" + name)
	}
	return f.deleted[name], f.errs[name]
}

func (f *fakeStore) DeleteStalePendingReports(ctx context.Context, before time.Time, _ int) (int64, error) {
	return f.delete(ctx, "pending_reports", before)
}

func (f *fakeStore) DeleteReclaimedReports(ctx context.Context, before time.Time, _ int) (int64, error) {
	return f.delete(ctx, "deleted_reports", before)
}

func (f *fakeStore) DeleteUndeliveredAgentReports(ctx context.Context, before time.Time, _ int) (int64, error) {
	return f.delete(ctx, "undelivered_reports", before)
}

func (f *fakeStore) DeleteUndeliveredSystemReports(ctx context.Context, before time.Time, _ int) (int64, error) {
	return f.delete(ctx, "undelivered_system_reports", before)
}

func (f *fakeStore) ListLegacyQualityAgentReports(_ context.Context, _ int) ([]*store.QualityAgentReportMessage, error) {
	return f.legacy, f.legacyErr
}

func (f *fakeStore) GetQualityAgentByID(_ context.Context, agentID int64) (*store.QualityAgentMessage, error) {
	return f.agents[agentID], nil
}

func (f *fakeStore) SetQualityAgentReportReportID(_ context.Context, reportRowID int64, resourceID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.linkedRows == nil {
		f.linkedRows = make(map[int64]string)
	}
	f.linkedRows[reportRowID] = resourceID
	return nil
}

func (f *fakeStore) DeleteExpiredExplainSQLCache(ctx context.Context, olderThan time.Time) (int64, error) {
	return f.delete(ctx, "explain_sql_cache", olderThan)
}

func (f *fakeStore) DeleteExpiredLLMDebugLog(ctx context.Context, olderThan time.Time) (int64, error) {
	return f.delete(ctx, "llm_debug_log", olderThan)
}

func (f *fakeStore) DeleteExpiredRevokedTokens(ctx context.Context, before time.Time) (int64, error) {
	return f.delete(ctx, "revoked_tokens", before)
}

func (f *fakeStore) DeleteExpiredOAuthGrants(ctx context.Context, before time.Time) (int64, error) {
	return f.delete(ctx, "oauth_grants", before)
}

func (f *fakeStore) DeleteExpiredWebRefreshTokens(ctx context.Context, before time.Time) (int64, error) {
	return f.delete(ctx, "web_refresh_tokens", before)
}

func (f *fakeStore) DeleteExpiredQualityRuns(ctx context.Context, cutoff time.Time) (int64, error) {
	return f.delete(ctx, "quality_runs", cutoff)
}

func (f *fakeStore) DeleteExpiredQualityIssues(ctx context.Context, cutoff time.Time) (int64, error) {
	return f.delete(ctx, "quality_issues", cutoff)
}

func (f *fakeStore) DeleteExpiredQualitySuggestions(ctx context.Context, cutoff time.Time) (int64, error) {
	return f.delete(ctx, "quality_suggestions", cutoff)
}

func (f *fakeStore) DeleteExpiredColumnProfiles(ctx context.Context, cutoff time.Time) (int64, error) {
	return f.delete(ctx, "column_profiles", cutoff)
}

func (f *fakeStore) DeleteExpiredDataQualityLLMCache(ctx context.Context, cutoff time.Time) (int64, error) {
	return f.delete(ctx, "data_quality_llm_cache", cutoff)
}

func (f *fakeStore) DeleteExpiredExternalLinkCodes(ctx context.Context, cutoff time.Time) (int64, error) {
	return f.delete(ctx, "external_link_codes", cutoff)
}

func (f *fakeStore) PruneNotificationDeliveries(ctx context.Context, before time.Time) (int64, error) {
	return f.delete(ctx, "notification_deliveries", before)
}

func (f *fakeStore) DeleteEmptyOpenLineageDatasets(ctx context.Context, olderThan time.Time) (int64, error) {
	return f.delete(ctx, "empty_openlineage_datasets", olderThan)
}

func (f *fakeStore) DeleteOpenLineageRunsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return f.delete(ctx, "openlineage_runs", cutoff)
}

func (f *fakeStore) GetWorkspaceGeneralSetting(ctx context.Context) (*storepb.WorkspaceProfileSetting, error) {
	f.mu.Lock()
	f.calls["workspace_setting"]++
	setting, err := f.setting, f.settingErr
	f.mu.Unlock()

	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	return setting, err
}

func (f *fakeStore) ListQualityAgentFilesForPrune(ctx context.Context, pendingBefore, orphanBefore time.Time, limit int) ([]*store.QualityAgentFile, error) {
	f.mu.Lock()
	f.calls["quality_agent_files"]++
	f.pendingBefore, f.orphanBefore, f.pruneLimit = pendingBefore, orphanBefore, limit
	files, err := f.files, f.filesErr
	f.mu.Unlock()

	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	return files, err
}

func (f *fakeStore) ReclaimUnreferencedQualityAgentFile(ctx context.Context, id int64) (*store.QualityAgentFile, error) {
	f.mu.Lock()
	f.calls["quality_agent_files"]++
	if ctxErr := ctx.Err(); ctxErr != nil {
		f.mu.Unlock()
		return nil, ctxErr
	}
	if err := f.reclaimErr; err != nil {
		f.mu.Unlock()
		return nil, err
	}
	if f.delivered[id] {
		f.mu.Unlock()
		return nil, nil
	}
	var candidate *store.QualityAgentFile
	for _, file := range f.files {
		if file.ID == id {
			candidate = file
			break
		}
	}
	if candidate == nil {
		f.mu.Unlock()
		return nil, nil
	}
	f.reclaimedIDs = append(f.reclaimedIDs, id)
	f.recordOrderLocked("row:" + strconv.FormatInt(id, 10))
	f.mu.Unlock()
	return candidate, nil
}

func (f *fakeStore) DeleteOrphanFileBlobs(ctx context.Context, olderThan time.Time, backend string) (int64, error) {
	f.mu.Lock()
	f.blobBackend = backend
	f.mu.Unlock()
	return f.delete(ctx, "file_blobs", olderThan)
}

// recordOrderLocked appends one deletion to the shared ordering log; the caller holds
// f.mu.
func (f *fakeStore) recordOrderLocked(entry string) {
	if f.order != nil {
		*f.order = append(*f.order, entry)
	}
}

func (f *fakeStore) callCount(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[name]
}

func (f *fakeStore) cutoff(name string) time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cutoffs[name]
}

// fakeRevalidator returns the configured counts, can report a full batch a
// configured number of times per method so a test can model a backlog, and can run
// a hook after each batch so a test can end the pass between batches.
type fakeRevalidator struct {
	mu sync.Mutex

	unresolvedCalls   int
	contradictedCalls int
	// unresolvedHasMore and contradictedHasMore are how many of each method's
	// first calls report a full batch; the call after that reports no more.
	unresolvedHasMore   int
	contradictedHasMore int

	err          error
	revalidated  int
	stillUnknown int
	onBatch      func()
}

func (f *fakeRevalidator) batch(ctx context.Context, calls *int, hasMoreCalls int) (int, int, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, false, err
	}

	f.mu.Lock()
	*calls++
	hasMore := *calls <= hasMoreCalls
	revalidated, stillUnknown, err, onBatch := f.revalidated, f.stillUnknown, f.err, f.onBatch
	f.mu.Unlock()

	if onBatch != nil {
		onBatch()
	}
	if err != nil {
		return 0, 0, false, err
	}
	return revalidated, stillUnknown, hasMore, nil
}

func (f *fakeRevalidator) RevalidateUnresolvedLineage(ctx context.Context, _ int) (int, int, bool, error) {
	return f.batch(ctx, &f.unresolvedCalls, f.unresolvedHasMore)
}

func (f *fakeRevalidator) RevalidateContradictedColumnClaims(ctx context.Context, _ int) (int, int, bool, error) {
	return f.batch(ctx, &f.contradictedCalls, f.contradictedHasMore)
}

// The backfill is not what these tests count; a no-op keeps it out of the
// revalidation call assertions while still satisfying the interface.
func (*fakeRevalidator) BackfillOpenLineageJobLineage(context.Context, int) (int, int, bool, error) {
	return 0, 0, false, nil
}

func (f *fakeRevalidator) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.unresolvedCalls + f.contradictedCalls
}

func (f *fakeRevalidator) unresolvedCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.unresolvedCalls
}

func (f *fakeRevalidator) contradictedCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.contradictedCalls
}

// newTestRunner wires the pass to the fakes with the production fields replaced by
// deterministic ones.
func newTestRunner(stores maintenanceStore, revalidator LineageRevalidator) *Runner {
	return &Runner{
		store:       stores,
		revalidator: revalidator,
		now:         func() time.Time { return passTime },
		interval:    time.Millisecond,
		passTimeout: time.Minute,
	}
}

// An item that fails must not abort the pass: the tables after it are pruned and
// the summary names the failure.
func TestFailedItemDoesNotStopLaterItems(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.errs["explain_sql_cache"] = errors.New("table is locked")
	stores.deleted["llm_debug_log"] = 3
	stores.deleted["revoked_tokens"] = 5
	revalidator := &fakeRevalidator{revalidated: 2}

	summary := newTestRunner(stores, revalidator).runOnce(context.Background())

	require.Equal(t, []string{"explain_sql_cache"}, summary.failed)
	require.NotContains(t, summary.counts, "explain_sql_cache")
	require.Equal(t, int64(3), summary.counts["llm_debug_log"])
	require.Equal(t, int64(5), summary.counts["revoked_tokens"])
	for _, name := range []string{"llm_debug_log", "revoked_tokens", "oauth_grants", "web_refresh_tokens", "empty_openlineage_datasets"} {
		require.Equal(t, 1, stores.callCount(name), name)
	}
	require.Equal(t, 2, revalidator.callCount(), "both revalidations must still run")
}

// A failed setting read skips the retention item only: the sweep of what other
// deletions left behind and both revalidations still run.
func TestSettingErrorSkipsOnlyRetention(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.settingErr = errors.New("connection refused")
	stores.deleted["llm_debug_log"] = 1
	stores.deleted["empty_openlineage_datasets"] = 2
	revalidator := &fakeRevalidator{revalidated: 1}

	summary := newTestRunner(stores, revalidator).runOnce(context.Background())

	for _, name := range []string{"explain_sql_cache", "llm_debug_log", "revoked_tokens", "oauth_grants", "web_refresh_tokens", "empty_openlineage_datasets"} {
		require.Equal(t, 1, stores.callCount(name), name)
	}
	require.Equal(t, 2, revalidator.callCount())
	require.Equal(t, 0, stores.callCount("openlineage_runs"))
	require.Equal(t, "workspace setting unavailable", summary.retentionSkipped)
	require.Empty(t, summary.failed, "a setting read failure is a skipped item, not a failed pass")
}

// Without a retention window the runs are kept: the pass says why it skipped them
// and still sweeps the empty datasets.
func TestUnsetRetentionWindowDoesNotDeleteRuns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		days int32
	}{
		{name: "zero days", days: 0},
		{name: "negative days", days: -3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			stores := newFakeStore()
			stores.setting = &storepb.WorkspaceProfileSetting{OpenlineageRetentionDays: tt.days}

			summary := newTestRunner(stores, nil).runOnce(context.Background())

			require.Equal(t, 0, stores.callCount("openlineage_runs"))
			require.Equal(t, "no retention window set", summary.retentionSkipped)
			require.Equal(t, 1, stores.callCount("empty_openlineage_datasets"))
		})
	}
}

// Every cutoff is the pass start minus its window, computed once so one pass
// cannot use two different "now" values.
func TestCutoffsAreBasedOnThePassStart(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.setting = &storepb.WorkspaceProfileSetting{OpenlineageRetentionDays: 7}

	newTestRunner(stores, nil).runOnce(context.Background())

	want := map[string]time.Time{
		"explain_sql_cache":          passTime.Add(-store.ExplainSQLCacheTTL),
		"llm_debug_log":              passTime.Add(-llmDebugLogRetention),
		"revoked_tokens":             passTime,
		"oauth_grants":               passTime.Add(-connectedAppRetention),
		"web_refresh_tokens":         passTime,
		"empty_openlineage_datasets": passTime.Add(-openLineageDatasetSweepGrace),
		"openlineage_runs":           passTime.AddDate(0, 0, -7),
	}
	for name, cutoff := range want {
		require.Equalf(t, cutoff, stores.cutoff(name), "cutoff for %s", name)
	}
}

// A backlog larger than one implementation batch is drained in one pass, and the
// summary records the sum over the batches instead of only the last one.
func TestBacklogIsDrainedInOnePass(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	revalidator := &fakeRevalidator{
		revalidated:         2,
		stillUnknown:        3,
		unresolvedHasMore:   1,
		contradictedHasMore: 1,
	}

	summary := newTestRunner(stores, revalidator).runOnce(context.Background())

	require.Equal(t, 2, revalidator.unresolvedCallCount(), "a full batch earns a second call")
	require.Equal(t, 2, revalidator.contradictedCallCount())
	require.Equal(t, int64(4), summary.counts["unresolved_lineage"])
	require.Equal(t, int64(4), summary.counts["contradicted_column_claims"])
}

// A drain must stop when the pass context ends instead of calling forever, and the
// batches that already ran stay counted.
func TestBacklogDrainStopsWhenThePassEnds(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	ctx, cancel := context.WithCancel(context.Background())
	revalidator := &fakeRevalidator{revalidated: 1, unresolvedHasMore: 10}
	revalidator.onBatch = cancel

	summary := newTestRunner(stores, revalidator).runOnce(ctx)

	require.Equal(t, 1, revalidator.unresolvedCallCount(), "the drain must stop asking once its context ends")
	require.Equal(t, int64(1), summary.counts["unresolved_lineage"], "the batch that ran is still counted")
}

// A drain is bounded per pass even when the backlog never shrinks: a still unknown
// relation stays eligible, so an unbudgeted drain would rewrite the same edges for
// the whole pass.
func TestBacklogDrainIsBoundedPerPass(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	revalidator := &fakeRevalidator{
		revalidated:         1,
		unresolvedHasMore:   math.MaxInt,
		contradictedHasMore: math.MaxInt,
	}

	summary := newTestRunner(stores, revalidator).runOnce(context.Background())

	require.Equal(t, maxRevalidationBatches, revalidator.unresolvedCallCount())
	require.Equal(t, maxRevalidationBatches, revalidator.contradictedCallCount())
	require.Equal(t, int64(maxRevalidationBatches), summary.counts["unresolved_lineage"])
	require.Equal(t, int64(maxRevalidationBatches), summary.counts["contradicted_column_claims"])
}

// The pass deadline reaches every item: once it fires on a stuck delete the items
// after it fail fast instead of running unbounded.
func TestPassTimeoutBoundsTheWholePass(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.block = "explain_sql_cache"

	runner := newTestRunner(stores, &fakeRevalidator{revalidated: 1})
	runner.passTimeout = 5 * time.Millisecond

	started := time.Now()
	summary := runner.runOnce(context.Background())
	require.Less(t, time.Since(started), 5*time.Second, "the pass must end at its deadline")

	for _, name := range []string{
		"explain_sql_cache", "llm_debug_log", "revoked_tokens",
		"oauth_grants", "web_refresh_tokens",
	} {
		require.Contains(t, summary.failed, name, "the item after the stuck one still ran")
	}
	require.Equal(t, "workspace setting unavailable", summary.retentionSkipped)
}

// Run passes immediately, re-arms its jittered timer after each pass so the
// periodic pass keeps running, and exits on context cancellation.
func TestRunRepeatsPassesUntilTheContextEnds(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	runner := newTestRunner(stores, nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runner.Run(ctx)
	}()

	select {
	case <-stores.touched:
	case <-time.After(5 * time.Second):
		t.Fatal("the startup pass did not run")
	}
	require.Eventually(t, func() bool {
		return stores.callCount("explain_sql_cache") >= 2
	}, 5*time.Second, time.Millisecond)

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return when the context was cancelled")
	}
}

// TestRunOncePrunesDataQualityRetention pins the data quality cutoffs: executions go
// with their dispatch batch, only resolved issues and decided suggestions are pruned,
// and profiles and the LLM cache expire on their shorter window.
func TestRunOncePrunesDataQualityRetention(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.deleted["quality_runs"] = 2
	stores.deleted["quality_issues"] = 3
	stores.deleted["column_profiles"] = 4
	stores.deleted["data_quality_llm_cache"] = 5
	stores.deleted["quality_suggestions"] = 6

	summary := newTestRunner(stores, &fakeRevalidator{}).runOnce(context.Background())

	require.Empty(t, summary.failed)
	require.Equal(t, int64(2), summary.counts["quality_runs"])
	require.Equal(t, int64(3), summary.counts["quality_issues"])
	require.Equal(t, int64(4), summary.counts["column_profiles"])
	require.Equal(t, int64(5), summary.counts["data_quality_llm_cache"])
	require.Equal(t, int64(6), summary.counts["quality_suggestions"])

	require.Equal(t, passTime.Add(-qualityRunRetention), stores.cutoff("quality_runs"))
	require.Equal(t, passTime.Add(-qualityIssueRetention), stores.cutoff("quality_issues"))
	require.Equal(t, passTime.Add(-qualityProfileRetention), stores.cutoff("column_profiles"))
	require.Equal(t, passTime.Add(-qualityLLMCacheRetention), stores.cutoff("data_quality_llm_cache"))
	require.Equal(t, passTime.Add(-qualitySuggestionRetention), stores.cutoff("quality_suggestions"))
}

func TestRunOncePrunesExternalLinkCodes(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.deleted["external_link_codes"] = 4

	summary := newTestRunner(stores, &fakeRevalidator{}).runOnce(context.Background())

	require.Empty(t, summary.failed)
	require.Equal(t, int64(4), summary.counts["external_link_codes"])
	require.Equal(t, passTime.Add(-externalLinkCodeRetention), stores.cutoff("external_link_codes"))
}

// One pass records one pass counter and one deleted-rows entry per item; the
// lineage edge counts stay out of it, and a failed item is visible as such.
func TestPassMetricsRecordOutcomeAndItems(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.deleted["llm_debug_log"] = 3
	stores.errs["revoked_tokens"] = errors.New("table is locked")

	registry := prometheus.NewRegistry()
	m := metrics.New()
	require.NoError(t, m.Register(registry))

	runner := newTestRunner(stores, &fakeRevalidator{revalidated: 2})
	runner.metrics = m
	runner.runOnce(context.Background())

	require.Equal(t, 1.0, gatheredCounter(t, registry, "metaxisdata_maintenance_passes_total", map[string]string{"outcome": "partial"}))
	require.Equal(t, 3.0, gatheredCounter(t, registry, "metaxisdata_maintenance_deleted_rows_total", map[string]string{"item": "llm_debug_log"}))
	require.Equal(t, 1.0, gatheredCounter(t, registry, "metaxisdata_maintenance_item_failures_total", map[string]string{"item": "revoked_tokens"}))
	require.Equal(t, 0.0, gatheredCounter(t, registry, "metaxisdata_maintenance_deleted_rows_total", map[string]string{"item": "unresolved_lineage"}),
		"an edge count must not be reported as deleted rows")
	require.Equal(t, 0.0, gatheredCounter(t, registry, "metaxisdata_maintenance_deleted_rows_total", map[string]string{"item": "contradicted_column_claims"}),
		"an edge count must not be reported as deleted rows")
}

// gatheredCounter returns one counter's value from a gathered registry, matched on
// its full label set; a series that was never recorded is 0.
func gatheredCounter(t *testing.T, registry *prometheus.Registry, name string, labels map[string]string) float64 {
	t.Helper()

	families, err := registry.Gather()
	require.NoError(t, err)
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.GetMetric() {
			if len(metric.GetLabel()) != len(labels) {
				continue
			}
			matches := true
			for _, pair := range metric.GetLabel() {
				value, ok := labels[pair.GetName()]
				if !ok || value != pair.GetValue() {
					matches = false
					break
				}
			}
			if matches && metric.GetCounter() != nil {
				return metric.GetCounter().GetValue()
			}
		}
	}
	return 0
}

// recordingFileStore is the filestore.Store the reclamation tests register. It records
// the keys it deleted in the pass' shared ordering log, so the bytes-before-row rule is
// observable, and it fails the keys a test configures.
type recordingFileStore struct {
	mu      sync.Mutex
	deleted []string
	failing map[string]error
	order   *[]string
}

func (*recordingFileStore) Put(context.Context, string, []byte) error { return nil }

func (*recordingFileStore) Get(context.Context, string) ([]byte, error) { return nil, nil }

func (s *recordingFileStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.order != nil {
		*s.order = append(*s.order, "blob:"+key)
	}
	if err := s.failing[key]; err != nil {
		return err
	}
	s.deleted = append(s.deleted, key)
	return nil
}

func (s *recordingFileStore) deletedKeys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.deleted...)
}

// The row is deleted before its bytes and each candidate is re-checked under the
// reclaimer: a message that delivered a file while the pass ran keeps both the row
// and the bytes.
func TestQualityAgentFileReclaimDeletesTheRowBeforeItsBytes(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	order := []string{}
	stores.order = &order
	stores.files = []*store.QualityAgentFile{
		{ID: 1, BlobStore: "pg", BlobKey: "file-one"},
		{ID: 2, BlobStore: "pg", BlobKey: "file-two"},
	}
	blobs := &recordingFileStore{order: &order}
	runner := newTestRunner(stores, nil)
	runner.fileStore = filestore.NewRegistry(map[string]filestore.Store{"pg": blobs})

	summary := runner.runOnce(context.Background())

	require.Empty(t, summary.failed)
	require.Equal(t, int64(2), summary.counts["quality_agent_files"])
	require.Equal(t, []string{"row:1", "blob:file-one", "row:2", "blob:file-two"}, order)
	require.Equal(t, []string{"file-one", "file-two"}, blobs.deletedKeys())

	require.Equal(t, passTime.Add(-qualityAgentPendingGrace), stores.pendingBefore)
	require.Equal(t, passTime.Add(-qualityAgentOrphanGrace), stores.orphanBefore)
	require.Equal(t, qualityAgentFilePruneBatch, stores.pruneLimit)
	require.Equal(t, 1, stores.callCount("file_blobs"), "the orphan sweep runs whether or not the row item found rows")
	require.Equal(t, passTime.Add(-fileBlobSweepGrace), stores.cutoff("file_blobs"))
	require.Equal(t, filestore.BackendPostgres, stores.blobBackend, "the sweep names the backend its rows carry")
}

// A candidate a message delivered after the prune read is kept: the reclaim re-check
// is the guard the schema comment promises, not just the list's anti-join.
func TestQualityAgentFileReclaimKeepsARowDeliveredDuringThePass(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.files = []*store.QualityAgentFile{
		{ID: 1, BlobStore: "pg", BlobKey: "file-one"},
		{ID: 2, BlobStore: "pg", BlobKey: "file-two"},
	}
	stores.delivered = map[int64]bool{2: true}
	blobs := &recordingFileStore{}
	runner := newTestRunner(stores, nil)
	runner.fileStore = filestore.NewRegistry(map[string]filestore.Store{"pg": blobs})

	summary := runner.runOnce(context.Background())

	require.Empty(t, summary.failed)
	require.Equal(t, int64(1), summary.counts["quality_agent_files"])
	require.Equal(t, []int64{1}, stores.reclaimedIDs)
	require.Equal(t, []string{"file-one"}, blobs.deletedKeys())
}

// A blob delete failure does not resurrect the row: the metadata row is already gone,
// the orphan-blob sweep reclaims the bytes on a later pass, and the item is reported
// failed so an operator sees the pass was incomplete.
func TestQualityAgentFileReclaimReportsABlobDeleteFailure(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.files = []*store.QualityAgentFile{
		{ID: 1, BlobStore: "pg", BlobKey: "stuck"},
		{ID: 2, BlobStore: "pg", BlobKey: "stripped"},
	}
	blobs := &recordingFileStore{failing: map[string]error{"stuck": errors.New("backend unavailable")}}
	runner := newTestRunner(stores, nil)
	runner.fileStore = filestore.NewRegistry(map[string]filestore.Store{"pg": blobs})

	summary := runner.runOnce(context.Background())

	require.Contains(t, summary.failed, "quality_agent_files")
	require.NotContains(t, summary.counts, "quality_agent_files")
	require.Equal(t, []int64{1, 2}, stores.reclaimedIDs, "both rows were reclaimed before the failed blob delete")
	require.Equal(t, []string{"stripped"}, blobs.deletedKeys())
}

// A row delete failure does not stop the rest of the batch; the failed item is
// retried next pass.
func TestQualityAgentFileReclaimReportsARowDeleteFailure(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.files = []*store.QualityAgentFile{{ID: 1, BlobStore: "pg", BlobKey: "file-one"}}
	stores.reclaimErr = errors.New("row is locked")
	blobs := &recordingFileStore{}
	runner := newTestRunner(stores, nil)
	runner.fileStore = filestore.NewRegistry(map[string]filestore.Store{"pg": blobs})

	summary := runner.runOnce(context.Background())

	require.Contains(t, summary.failed, "quality_agent_files")
	require.Empty(t, blobs.deletedKeys())
	require.Equal(t, 1, stores.callCount("file_blobs"), "the item after the failed one still runs")
}

// A failing prune read marks the file item failed and the items after it still run.
func TestQualityAgentFileReclaimReportsAPruneReadFailure(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.filesErr = errors.New("table is locked")
	runner := newTestRunner(stores, nil)
	runner.fileStore = filestore.NewRegistry(map[string]filestore.Store{"pg": &recordingFileStore{}})

	summary := runner.runOnce(context.Background())

	require.Contains(t, summary.failed, "quality_agent_files")
	require.Empty(t, stores.reclaimedIDs)
	require.Equal(t, 1, stores.callCount("file_blobs"), "the item after the failed one still runs")
}

// Without a registry the server cannot delete bytes, so both file items no-op instead
// of deleting metadata whose blobs nothing could remove.
func TestQualityAgentFileItemsAreSkippedWithoutARegistry(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()

	summary := newTestRunner(stores, nil).runOnce(context.Background())

	require.NotContains(t, summary.failed, "quality_agent_files")
	require.NotContains(t, summary.failed, "file_blobs")
	require.Equal(t, 0, stores.callCount("quality_agent_files"))
	require.Equal(t, 0, stores.callCount("file_blobs"))
}

// fakeReportCreator records the artifacts the patrol backfill creates.
type fakeReportCreator struct {
	mu      sync.Mutex
	created []*reportcomponent.CreateInput
	err     error
}

func (f *fakeReportCreator) Create(_ context.Context, input *reportcomponent.CreateInput) (*store.ReportMessage, bool, error) {
	if f.err != nil {
		return nil, false, f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, input)
	return &store.ReportMessage{ID: int64(len(f.created)), ResourceID: "RptBackfill"}, true, nil
}

// A legacy patrol report is backfilled to a durable artifact and its row is
// pointed at it; the artifact is a SYSTEM report carrying the row's period and
// body, and the backfill's idempotency key is per (agent, period).
func TestBackfillPatrolReportsLinksLegacyRows(t *testing.T) {
	t.Parallel()

	owner := int32(7)
	stores := newFakeStore()
	stores.legacy = []*store.QualityAgentReportMessage{{
		ID: 11, ResourceID: "RptLegacy", WorkspaceID: "ws", AgentID: 3, PeriodKey: "2026-11-30",
		PeriodStart: passTime.Add(-24 * time.Hour), PeriodEnd: passTime,
		BodyMarkdown: "# Patrol\n\nAll good.",
	}}
	stores.agents = map[int64]*store.QualityAgentMessage{3: {ID: 3, PrincipalID: 9, OwnerPrincipalID: &owner}}
	creator := &fakeReportCreator{}
	runner := newTestRunner(stores, &fakeRevalidator{})
	runner.SetReportCreator(creator)

	summary := runner.runOnce(context.Background())

	require.Equal(t, int64(1), summary.counts["patrol_report_artifacts"])
	require.Empty(t, summary.failed)
	require.Len(t, creator.created, 1)
	input := creator.created[0]
	require.Equal(t, "ws", input.WorkspaceID)
	require.Equal(t, int64(3), input.AgentID)
	require.Equal(t, owner, input.OwnerPrincipalID)
	require.Equal(t, reportcomponent.SourceSystem, input.Source)
	require.Equal(t, "text/markdown", input.ContentType)
	require.Equal(t, "# Patrol\n\nAll good.", string(input.Content))
	require.Equal(t, reportcomponent.PatrolReportIdempotencyKey("RptLegacy"), input.IdempotencyKey,
		"the backfill reuses the patrol runner's key so an unlinked artifact is adopted, not duplicated")
	require.Equal(t, "RptBackfill", stores.linkedRows[11])
}

// The report reclaimer deletes its rows before the blob sweep runs: the rows are
// already invisible when they are reclaimed, so the bytes must outlive them and the
// sweep is what finally frees the bytes. It also reclaims the SYSTEM artifact no
// patrol row and no message references, which is the crash window between creating
// an artifact and linking it.
func TestReportRowsAreReclaimedBeforeTheBlobSweep(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.recordDeletes = true
	order := []string{}
	stores.order = &order
	stores.deleted["pending_reports"] = 1
	stores.deleted["deleted_reports"] = 1
	stores.deleted["undelivered_reports"] = 1
	stores.deleted["undelivered_system_reports"] = 1
	blobs := &recordingFileStore{order: &order}
	runner := newTestRunner(stores, nil)
	runner.fileStore = filestore.NewRegistry(map[string]filestore.Store{"pg": blobs})

	summary := runner.runOnce(context.Background())

	require.Empty(t, summary.failed)
	require.Equal(t, int64(4), summary.counts["reports"])
	blobIndex := slices.Index(order, "delete:file_blobs")
	require.NotEqual(t, -1, blobIndex, "the orphan sweep runs in this pass")
	for _, name := range []string{"pending_reports", "deleted_reports", "undelivered_reports", "undelivered_system_reports"} {
		index := slices.Index(order, "delete:"+name)
		require.NotEqual(t, -1, index, "the %s reclaimer runs", name)
		require.Less(t, index, blobIndex, "%s must run before the blob sweep", name)
	}
	require.Equal(t, passTime.Add(-reportPendingGrace), stores.cutoff("pending_reports"))
	require.Equal(t, passTime.Add(-reportDeletedGrace), stores.cutoff("deleted_reports"))
	require.Equal(t, passTime.Add(-reportUndeliveredGrace), stores.cutoff("undelivered_reports"))
	require.Equal(t, passTime.Add(-reportUndeliveredGrace), stores.cutoff("undelivered_system_reports"))
}

// A failed backfill keeps the legacy row and is retried next pass; it is reported
// as a failed item rather than silently succeeding.
func TestBackfillPatrolReportsKeepsLegacyRowsOnFailure(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.legacy = []*store.QualityAgentReportMessage{{ID: 11, WorkspaceID: "ws", AgentID: 3, PeriodKey: "2026-11-30", BodyMarkdown: "# Patrol"}}
	creator := &fakeReportCreator{err: errors.New("database is down")}
	runner := newTestRunner(stores, &fakeRevalidator{})
	runner.SetReportCreator(creator)

	summary := runner.runOnce(context.Background())

	require.Contains(t, summary.failed, "patrol_report_artifacts")
	require.NotContains(t, summary.counts, "patrol_report_artifacts")
	require.Empty(t, stores.linkedRows, "a failed create links nothing")
}

// Without a wired creator the backfill is skipped, not run as a no-op item.
func TestBackfillPatrolReportsWithoutACreatorIsSkipped(t *testing.T) {
	t.Parallel()

	stores := newFakeStore()
	stores.legacy = []*store.QualityAgentReportMessage{{ID: 11, WorkspaceID: "ws", AgentID: 3, PeriodKey: "k", BodyMarkdown: "# p"}}
	summary := newTestRunner(stores, &fakeRevalidator{}).runOnce(context.Background())
	require.Zero(t, summary.counts["patrol_report_artifacts"])
	require.Empty(t, summary.failed)
}
