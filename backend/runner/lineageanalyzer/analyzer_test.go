package lineageanalyzer

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/catalog"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/engines"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestBuildSQL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		objectName  string
		engine      storepb.Engine
		metaType    storepb.MetaType
		resource    *store.MetaRegistryResource
		wantDef     string
		wantWrapped string
	}{
		// One golden per quoting family, plus ClickHouse: it spells an identifier in the
		// backtick family, but its real definitions arrive as whole CREATE statements, so
		// only this golden reaches the wrapper. The parse test below wraps a reserved name
		// and parses it for every registered engine, MariaDB and the StarRocks/Doris pair
		// included.
		{
			name:        "mysql view uses backticks",
			engine:      storepb.Engine_MYSQL,
			metaType:    storepb.MetaType_VIEW,
			resource:    &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_ViewMetadata{ViewMetadata: &storepb.ViewMetadata{Definition: "SELECT id FROM users"}}}},
			wantDef:     "SELECT id FROM users",
			wantWrapped: "CREATE VIEW `active_users` AS SELECT id FROM users",
		},
		{
			name:        "clickhouse view uses backticks",
			engine:      storepb.Engine_CLICKHOUSE,
			metaType:    storepb.MetaType_VIEW,
			resource:    &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_ViewMetadata{ViewMetadata: &storepb.ViewMetadata{Definition: "SELECT id FROM users"}}}},
			wantDef:     "SELECT id FROM users",
			wantWrapped: "CREATE VIEW `active_users` AS SELECT id FROM users",
		},
		{
			name:        "postgres view uses double quotes",
			engine:      storepb.Engine_POSTGRES,
			metaType:    storepb.MetaType_VIEW,
			resource:    &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_ViewMetadata{ViewMetadata: &storepb.ViewMetadata{Definition: "SELECT id FROM users"}}}},
			wantDef:     "SELECT id FROM users",
			wantWrapped: `CREATE VIEW "active_users" AS SELECT id FROM users`,
		},
		{
			name:        "postgres materialized view uses correct keyword",
			engine:      storepb.Engine_POSTGRES,
			metaType:    storepb.MetaType_MATERIALIZED_VIEW,
			resource:    &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_MaterializedViewMetadata{MaterializedViewMetadata: &storepb.MaterializedViewMetadata{Definition: "SELECT id FROM users"}}}},
			wantDef:     "SELECT id FROM users",
			wantWrapped: `CREATE MATERIALIZED VIEW "active_users" AS SELECT id FROM users`,
		},
		{
			name:        "unsupported engine falls back to bare identifier",
			engine:      storepb.Engine_ENGINE_UNSPECIFIED,
			metaType:    storepb.MetaType_VIEW,
			resource:    &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_ViewMetadata{ViewMetadata: &storepb.ViewMetadata{Definition: "SELECT id FROM users"}}}},
			wantDef:     "SELECT id FROM users",
			wantWrapped: "CREATE VIEW active_users AS SELECT id FROM users",
		},
		{
			name:        "manual sql uses raw statement",
			engine:      storepb.Engine_POSTGRES,
			metaType:    storepb.MetaType_MANUAL_SQL,
			resource:    &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_ManualSqlMetadata{ManualSqlMetadata: &storepb.ManualSQLMetadata{SqlText: "INSERT INTO summary SELECT id, name FROM users"}}}},
			wantDef:     "INSERT INTO summary SELECT id, name FROM users",
			wantWrapped: "INSERT INTO summary SELECT id, name FROM users",
		},
		{
			// StarRocks stores SHOW CREATE MATERIALIZED VIEW output verbatim, so
			// the definition is already a statement and must not be wrapped
			// again ("... AS CREATE MATERIALIZED VIEW ..." does not parse).
			name:     "starrocks materialized view definition is already a statement",
			engine:   storepb.Engine_STARROCKS,
			metaType: storepb.MetaType_MATERIALIZED_VIEW,
			resource: &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_MaterializedViewMetadata{MaterializedViewMetadata: &storepb.MaterializedViewMetadata{
				Definition: "CREATE MATERIALIZED VIEW `mv1` (`id`, `cnt`)\nDISTRIBUTED BY HASH(`id`)\nREFRESH ASYNC\nAS SELECT id, count(*) AS cnt FROM t1 GROUP BY id",
			}}}},
			wantDef:     "CREATE MATERIALIZED VIEW `mv1` (`id`, `cnt`)\nDISTRIBUTED BY HASH(`id`)\nREFRESH ASYNC\nAS SELECT id, count(*) AS cnt FROM t1 GROUP BY id",
			wantWrapped: "CREATE MATERIALIZED VIEW `mv1` (`id`, `cnt`)\nDISTRIBUTED BY HASH(`id`)\nREFRESH ASYNC\nAS SELECT id, count(*) AS cnt FROM t1 GROUP BY id",
		},
		{
			// T-SQL brackets an identifier and escapes a closing bracket by doubling it.
			name:        "mssql view quotes a reserved name",
			objectName:  "order",
			engine:      storepb.Engine_MSSQL,
			metaType:    storepb.MetaType_VIEW,
			resource:    &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_ViewMetadata{ViewMetadata: &storepb.ViewMetadata{Definition: "SELECT id FROM users"}}}},
			wantDef:     "SELECT id FROM users",
			wantWrapped: "CREATE VIEW [order] AS SELECT id FROM users",
		},
		{
			name:        "mysql view escapes a backtick in the name",
			objectName:  "a`b",
			engine:      storepb.Engine_MYSQL,
			metaType:    storepb.MetaType_VIEW,
			resource:    &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_ViewMetadata{ViewMetadata: &storepb.ViewMetadata{Definition: "SELECT id FROM users"}}}},
			wantDef:     "SELECT id FROM users",
			wantWrapped: "CREATE VIEW `a``b` AS SELECT id FROM users",
		},
		{
			// A complete DDL is commonly stored with a leading comment. It must not be
			// wrapped again; "-- note\nCREATE MATERIALIZED VIEW ..." parses as a whole
			// statement, while "CREATE ... AS -- note\nCREATE ..." does not.
			name:     "starrocks materialized view with a leading line comment stays as-is",
			engine:   storepb.Engine_STARROCKS,
			metaType: storepb.MetaType_MATERIALIZED_VIEW,
			resource: &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_MaterializedViewMetadata{MaterializedViewMetadata: &storepb.MaterializedViewMetadata{
				Definition: "-- refreshed hourly\nCREATE MATERIALIZED VIEW `mv1` AS SELECT id FROM t1",
			}}}},
			wantDef:     "-- refreshed hourly\nCREATE MATERIALIZED VIEW `mv1` AS SELECT id FROM t1",
			wantWrapped: "-- refreshed hourly\nCREATE MATERIALIZED VIEW `mv1` AS SELECT id FROM t1",
		},
		{
			name:     "starrocks materialized view with a leading block comment stays as-is",
			engine:   storepb.Engine_STARROCKS,
			metaType: storepb.MetaType_MATERIALIZED_VIEW,
			resource: &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_MaterializedViewMetadata{MaterializedViewMetadata: &storepb.MaterializedViewMetadata{
				Definition: "/* owner: data-platform */\nCREATE MATERIALIZED VIEW `mv1` AS SELECT id FROM t1",
			}}}},
			wantDef:     "/* owner: data-platform */\nCREATE MATERIALIZED VIEW `mv1` AS SELECT id FROM t1",
			wantWrapped: "/* owner: data-platform */\nCREATE MATERIALIZED VIEW `mv1` AS SELECT id FROM t1",
		},
		{
			name:     "starrocks materialized view with CREATE on its own line stays as-is",
			engine:   storepb.Engine_STARROCKS,
			metaType: storepb.MetaType_MATERIALIZED_VIEW,
			resource: &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_MaterializedViewMetadata{MaterializedViewMetadata: &storepb.MaterializedViewMetadata{
				Definition: "CREATE\nMATERIALIZED VIEW `mv1` AS SELECT id FROM t1",
			}}}},
			wantDef:     "CREATE\nMATERIALIZED VIEW `mv1` AS SELECT id FROM t1",
			wantWrapped: "CREATE\nMATERIALIZED VIEW `mv1` AS SELECT id FROM t1",
		},
		{
			// A comment-prefixed bare body is still a body: the comment is not a
			// complete statement, so it must be wrapped.
			name:        "a bare body with a leading comment is still wrapped",
			engine:      storepb.Engine_MYSQL,
			metaType:    storepb.MetaType_VIEW,
			resource:    &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_ViewMetadata{ViewMetadata: &storepb.ViewMetadata{Definition: "-- note\nSELECT id FROM users"}}}},
			wantDef:     "-- note\nSELECT id FROM users",
			wantWrapped: "CREATE VIEW `active_users` AS -- note\nSELECT id FROM users",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			objectName := tt.objectName
			if objectName == "" {
				objectName = "active_users"
			}
			gotDef, gotWrapped, err := buildSQL(objectName, tt.engine, tt.metaType, tt.resource)
			if err != nil {
				t.Fatalf("buildSQL() error = %v", err)
			}
			if gotDef != tt.wantDef {
				t.Fatalf("buildSQL() definition = %q, want %q", gotDef, tt.wantDef)
			}
			if gotWrapped != tt.wantWrapped {
				t.Fatalf("buildSQL() wrapped = %q, want %q", gotWrapped, tt.wantWrapped)
			}
		})
	}
}

// A wrapped statement must parse in its own dialect: the identifier quoting is
// the only part of the wrapper that differs by engine, and getting it wrong is a
// permanent lineage loss (the parse-failure path clears the object's edges and
// records the current hash as analyzed, so the hourly scan stops re-queueing it).
func TestBuildSQLWrapsParseForEveryRegisteredEngine(t *testing.T) {
	t.Parallel()

	analyzer := lineage.NewAnalyzer(nil, engines.Registrations()...)
	for _, registration := range engines.Registrations() {
		engine := registration.Engine
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()

			resource := &store.MetaRegistryResource{Metadata: &storepb.StoredMetadata{Type: &storepb.StoredMetadata_ViewMetadata{ViewMetadata: &storepb.ViewMetadata{Definition: "SELECT 1 AS id"}}}}
			_, wrapped, err := buildSQL("order", engine, storepb.MetaType_VIEW, resource)
			require.NoError(t, err)
			_, err = analyzer.Analyze(context.Background(), engine, wrapped)
			require.NoErrorf(t, err, "engine %s cannot parse its own wrapped view %q", engine, wrapped)
		})
	}
}

// An object is re-analyzed when it was never analyzed, when its metadata changed,
// or when the stored result came from different analyzer rules. The last case is
// what makes a deployment that changes the analyzers refresh lineage by itself.
func TestNeedsAnalysis(t *testing.T) {
	t.Parallel()

	hash := []byte("meta-hash")
	tests := []struct {
		name     string
		resource *store.MetaRegistryResource
		version  *store.ColumnLineageVersion
		want     bool
	}{
		{
			name:     "never analyzed",
			resource: &store.MetaRegistryResource{MetaHash: hash},
			want:     true,
		},
		{
			name:     "same hash and analyzer version",
			resource: &store.MetaRegistryResource{MetaHash: hash},
			version:  &store.ColumnLineageVersion{MetaHash: hash, AnalyzerVersion: lineage.AnalyzerVersion},
			want:     false,
		},
		{
			name:     "metadata changed",
			resource: &store.MetaRegistryResource{MetaHash: []byte("new-hash")},
			version:  &store.ColumnLineageVersion{MetaHash: hash, AnalyzerVersion: lineage.AnalyzerVersion},
			want:     true,
		},
		{
			name:     "analyzer version changed",
			resource: &store.MetaRegistryResource{MetaHash: hash},
			version:  &store.ColumnLineageVersion{MetaHash: hash, AnalyzerVersion: "0"},
			want:     true,
		},
		{
			// The output rules that shipped as analyzer version 10 changed, so an object
			// whose metadata hash is unchanged is still re-analyzed under the current
			// build.
			name:     "the previous analyzer version is older than this build",
			resource: &store.MetaRegistryResource{MetaHash: hash},
			version:  &store.ColumnLineageVersion{MetaHash: hash, AnalyzerVersion: "10"},
			want:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, needsAnalysis(tt.resource, tt.version))
		})
	}
}

// One tick takes at most one bounded batch. A cold start queues the whole registry, and
// leaving the rest queued is what lets event-driven work interleave with the backfill.
func TestTakeAnalyzeBatchCapsAndKeepsTheRest(t *testing.T) {
	t.Parallel()

	analyzer := &Analyzer{}
	for i := range 5 {
		analyzer.QueueAnalysis(fmt.Sprintf("guid-%d", i), storepb.MetaType_VIEW)
	}

	batch := analyzer.takeAnalyzeBatch(&analyzer.analyzeMap, time.Now(), 2)
	require.Len(t, batch, 2)
	require.Equal(t, 5, queuedCount(analyzer), "selecting a batch must not delete keys; the drain consumes them")
	for _, item := range batch {
		require.True(t, consumeQueuedAnalysis(item))
	}
	require.Equal(t, 3, queuedCount(analyzer), "keys over the cap stay queued for the next tick")

	batch = analyzer.takeAnalyzeBatch(&analyzer.analyzeMap, time.Now(), maxAnalyzeBatch)
	require.Len(t, batch, 3)
}

// Event-driven work is drained before the hourly scan's backlog, so a cold-start backfill
// cannot push a just-saved statement behind the rest of the registry. An event also
// supersedes a scan entry for the same object.
func TestDrainPrefersEventsOverTheScanBacklog(t *testing.T) {
	t.Parallel()

	analyzer := &Analyzer{}
	const backlog = 5
	for i := range backlog {
		analyzer.queueScan(fmt.Sprintf("scan-%d", i), storepb.MetaType_VIEW)
	}
	analyzer.QueueAnalysis("event", storepb.MetaType_VIEW)
	require.Equal(t, backlog+1, queuedCount(analyzer))

	// The scan pass re-queueing an object an event already queued must not duplicate it.
	analyzer.queueScan("event", storepb.MetaType_VIEW)
	require.Equal(t, backlog+1, queuedCount(analyzer))

	now := time.Now()
	batch := analyzer.takeAnalyzeBatch(&analyzer.analyzeMap, now, maxAnalyzeBatch)
	require.Len(t, batch, 1)
	require.Equal(t, analyzeKey{MetaGUID: "event", MetaType: storepb.MetaType_VIEW}, batch[0].key)
}

// A key still inside its retry backoff is not part of a batch, and it stays queued.
func TestTakeAnalyzeBatchSkipsBackingOffKeys(t *testing.T) {
	t.Parallel()

	analyzer := &Analyzer{}
	key := analyzeKey{MetaGUID: "guid", MetaType: storepb.MetaType_VIEW}
	analyzer.QueueAnalysis(key.MetaGUID, key.MetaType)
	analyzer.retryAfterFailure(queuedItem(t, analyzer, key))

	require.Empty(t, analyzer.takeAnalyzeBatch(&analyzer.analyzeMap, time.Now(), maxAnalyzeBatch))
	require.Equal(t, 1, queuedCount(analyzer))

	due := time.Now().Add(analysisRetryBackoff(1) + time.Second)
	batch := analyzer.takeAnalyzeBatch(&analyzer.analyzeMap, due, maxAnalyzeBatch)
	require.Len(t, batch, 1)
	require.Equal(t, key, batch[0].key)
	require.True(t, consumeQueuedAnalysis(batch[0]))
	require.Zero(t, queuedCount(analyzer))
}

// An analysis cut short by its deadline, or by the runner shutting down, says nothing about
// the statement: it is retried and its stored lineage is left alone. A parse error is not
// transient and takes the deterministic failure path.
func TestAnalysisTimedOut(t *testing.T) {
	t.Parallel()

	require.True(t, analysisTimedOut(context.Background(), context.DeadlineExceeded))
	require.True(t, analysisTimedOut(context.Background(), fmt.Errorf("lookup: %w", context.DeadlineExceeded)))
	require.True(t, analysisTimedOut(context.Background(), context.Canceled))
	require.False(t, analysisTimedOut(context.Background(), errors.New("a statement the parser could not read")))

	expired, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()
	// Even an error that does not wrap a context error is transient when the context expired
	// underneath it: a driver may report the cancellation in its own words.
	require.True(t, analysisTimedOut(expired, errors.New("the database is gone")))
}

func queuedCount(analyzer *Analyzer) int {
	count := 0
	for _, queue := range []*sync.Map{&analyzer.analyzeMap, &analyzer.scanMap} {
		queue.Range(func(_, _ any) bool {
			count++
			return true
		})
	}
	return count
}

// A failed analysis is retried with a backoff bounded by the hourly full scan it
// exists to replace: each attempt waits longer than the last, and none waits so
// long that the scan would be the one to queue the object again.
func TestAnalyzerRetryBackoffStaysBoundedByTheScanInterval(t *testing.T) {
	t.Parallel()

	previous := time.Duration(0)
	for attempts := 1; attempts <= maxAnalysisRetries; attempts++ {
		backoff := analysisRetryBackoff(attempts)
		require.Greater(t, backoff, previous, "a retry must wait longer the more attempts it takes")
		require.Less(t, backoff, lineageAnalysisInterval, "a retry must resume before the hourly scan")
		previous = backoff
	}
}

func TestScheduleRetryBacksOffAndGivesUp(t *testing.T) {
	t.Parallel()

	analyzer := &Analyzer{}
	key := analyzeKey{MetaGUID: "guid", MetaType: storepb.MetaType_VIEW}

	analyzer.QueueAnalysis(key.MetaGUID, key.MetaType)
	analyzer.retryAfterFailure(queuedItem(t, analyzer, key))
	entry, ok := analyzer.retryMap.Load(key)
	require.True(t, ok)
	require.Equal(t, 1, entry.(analysisRetry).attempts)
	_, queued := analyzer.analyzeMap.Load(key)
	require.True(t, queued, "a retry must stay queued")

	analyzer.retryAfterFailure(queuedItem(t, analyzer, key))
	require.Equal(t, 2, mustRetry(t, analyzer, key).attempts)

	// A fresh queue request supersedes the pending backoff.
	analyzer.QueueAnalysis(key.MetaGUID, key.MetaType)
	_, ok = analyzer.retryMap.Load(key)
	require.False(t, ok)

	// After the last allowed attempt the object is left to the full scan: the
	// next failure is the one that exceeds the cap.
	for range maxAnalysisRetries + 1 {
		analyzer.retryAfterFailure(queuedItem(t, analyzer, key))
	}
	_, ok = analyzer.retryMap.Load(key)
	require.False(t, ok)
	_, queued = analyzer.analyzeMap.Load(key)
	require.False(t, queued)
}

// queuedItem returns the entry currently stored for key, as the drain would capture it
// before analyzing.
func queuedItem(t *testing.T, analyzer *Analyzer, key analyzeKey) queuedAnalysis {
	t.Helper()
	item, ok := analyzer.queued(key)
	require.True(t, ok)
	return item
}

// A request that arrives while an analysis is running is newer work than the generation the
// drain selected. CompareAndDelete leaves that entry queued, so the request survives instead
// of being deleted along with the old one.
func TestRequeueDuringAnalysisSurvivesTheDrain(t *testing.T) {
	t.Parallel()

	analyzer := &Analyzer{}
	key := analyzeKey{MetaGUID: "guid", MetaType: storepb.MetaType_VIEW}
	analyzer.QueueAnalysis(key.MetaGUID, key.MetaType)

	batch := analyzer.takeAnalyzeBatch(&analyzer.analyzeMap, time.Now(), maxAnalyzeBatch)
	require.Len(t, batch, 1)
	analyzed := batch[0]

	// The object is reported again before the drain finishes the first attempt.
	analyzer.QueueAnalysis(key.MetaGUID, key.MetaType)
	require.False(t, consumeQueuedAnalysis(analyzed), "the old generation must not delete the new queue entry")
	require.Equal(t, 1, queuedCount(analyzer))

	next := analyzer.takeAnalyzeBatch(&analyzer.analyzeMap, time.Now(), maxAnalyzeBatch)
	require.Len(t, next, 1)
	require.Greater(t, next[0].generation, analyzed.generation, "the fresh request carries a newer generation")
	require.True(t, consumeQueuedAnalysis(next[0]))
	require.Zero(t, queuedCount(analyzer))
}

// A failure installs its backoff only while the entry it analyzed is still the current
// request. A newer request that arrived during the analysis must not be delayed by the old
// attempt's backoff, whether it replaced an event entry or superseded the scan backlog.
func TestStaleFailureDoesNotClobberNewerQueueEntry(t *testing.T) {
	t.Parallel()

	t.Run("event queue", func(t *testing.T) {
		t.Parallel()

		analyzer := &Analyzer{}
		key := analyzeKey{MetaGUID: "event", MetaType: storepb.MetaType_VIEW}
		analyzer.QueueAnalysis(key.MetaGUID, key.MetaType)
		failed := queuedItem(t, analyzer, key)

		// A fresh request replaces the entry while the analysis runs.
		analyzer.QueueAnalysis(key.MetaGUID, key.MetaType)
		analyzer.retryAfterFailure(failed)

		_, ok := analyzer.retryMap.Load(key)
		require.False(t, ok, "a stale failure must not install a backoff")
		batch := analyzer.takeAnalyzeBatch(&analyzer.analyzeMap, time.Now(), maxAnalyzeBatch)
		require.Len(t, batch, 1, "the fresh request stays queued and ready")
		require.Greater(t, batch[0].generation, failed.generation)
	})

	t.Run("scan backlog superseded by an event", func(t *testing.T) {
		t.Parallel()

		analyzer := &Analyzer{}
		key := analyzeKey{MetaGUID: "scan", MetaType: storepb.MetaType_VIEW}
		analyzer.queueScan(key.MetaGUID, key.MetaType)
		failed := queuedItem(t, analyzer, key)

		// The event path supersedes the scan entry while the analysis runs.
		analyzer.QueueAnalysis(key.MetaGUID, key.MetaType)
		analyzer.retryAfterFailure(failed)

		_, ok := analyzer.retryMap.Load(key)
		require.False(t, ok)
		batch := analyzer.takeAnalyzeBatch(&analyzer.analyzeMap, time.Now(), maxAnalyzeBatch)
		require.Len(t, batch, 1, "the event request stays queued and ready")
		require.Greater(t, batch[0].generation, failed.generation)
	})
}

func mustRetry(t *testing.T, analyzer *Analyzer, key analyzeKey) analysisRetry {
	t.Helper()
	v, ok := analyzer.retryMap.Load(key)
	require.True(t, ok)
	entry, ok := v.(analysisRetry)
	require.True(t, ok)
	return entry
}

// An emptied definition goes through the failure write, not the deliberate-skip
// write: the previous definition's edges are cleared, so the version row must
// carry a message saying there was no SQL to analyze. A parse failure names its
// cause.
func TestAnalysisFailureMessage(t *testing.T) {
	t.Parallel()

	skipped := analysisFailureMessage(nil)
	require.Contains(t, skipped, "skipped", "an empty definition is recorded as a skip, not a parse failure")
	require.NotContains(t, skipped, "failed")

	failed := analysisFailureMessage(errors.New("unexpected token"))
	require.Contains(t, failed, "failed")
	require.Contains(t, failed, "unexpected token", "the cause is the only explanation the cleared graph offers")
}

// An empty stored definition means different things per object type: a statement
// whose text was cleared has lost the SQL its edges describe, while a view's empty
// body is a read failure (a view cannot exist without a query) and must keep the
// last correct edges.
func TestEmptyDefinitionClearsLineage(t *testing.T) {
	t.Parallel()

	require.True(t, emptyDefinitionClearsLineage(storepb.MetaType_MANUAL_SQL))
	require.True(t, emptyDefinitionClearsLineage(storepb.MetaType_APPLICATION_SQL))
	require.False(t, emptyDefinitionClearsLineage(storepb.MetaType_VIEW))
	require.False(t, emptyDefinitionClearsLineage(storepb.MetaType_MATERIALIZED_VIEW))
}

// A failed analysis maps to exactly one outcome. A stale result and a deadline are
// left to the drain, which records them and re-queues the object, so recording
// them here as well would count one attempt twice.
func TestAnalysisFailureResult(t *testing.T) {
	t.Parallel()

	require.Equal(t, metrics.AnalysisObjectGone, analysisFailureResult(context.Background(), errAnalysisGone))
	require.Equal(t, metrics.AnalysisStoreError, analysisFailureResult(context.Background(), errors.New("the store is down")))
	require.Empty(t, analysisFailureResult(context.Background(), errAnalysisStale))
	require.Empty(t, analysisFailureResult(context.Background(), fmt.Errorf("record state: %w", context.DeadlineExceeded)))

	expired, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()
	require.Empty(t, analysisFailureResult(expired, errors.New("lookup canceled by the deadline")))
	require.Equal(t, metrics.AnalysisObjectGone, analysisFailureResult(expired, errAnalysisGone),
		"a vanished object is a deterministic outcome even when the deadline expired")
}

// The interrupted branch in analyzeObject records its own outcome, so the drain
// must classify that error as not-a-timeout; otherwise the same attempt would be
// counted twice. This exercises the predicate the drain calls.
func TestDrainRecordsTimeoutOnlyForUnclassifiedDeadlines(t *testing.T) {
	t.Parallel()

	interrupted := fmt.Errorf("%w: %w", errAnalysisInterrupted, context.DeadlineExceeded)
	require.ErrorIs(t, interrupted, errAnalysisInterrupted)
	require.ErrorIs(t, interrupted, context.DeadlineExceeded)
	require.False(t, drainRecordsTimeout(interrupted), "analyzeObject already recorded interrupted")

	require.True(t, drainRecordsTimeout(fmt.Errorf("record state: %w", context.DeadlineExceeded)))
	require.True(t, drainRecordsTimeout(errors.New("unexpected")))
}

// A table-level edge names no column on either end; every other edge is
// column-level, including a dataset-level reference that names a source column.
func TestAnalysisEdgeCounts(t *testing.T) {
	t.Parallel()

	column, table := analysisEdgeCounts([]*store.ColumnLineage{
		{SourceColumn: "id", TargetColumn: "id"},
		{SourceColumn: "created_at", TargetColumn: ""},
		{SourceColumn: "", TargetColumn: ""},
	})
	require.Equal(t, 2, column)
	require.Equal(t, 1, table)
}

// The terminal branches record through the injected handle, not only through a
// nil one: the outcome a branch classifies must be observable on the registry.
func TestTerminalBranchesRecordTheirOutcome(t *testing.T) {
	t.Parallel()

	m := metrics.New()
	registry := prometheus.NewRegistry()
	require.NoError(t, m.Register(registry))
	analyzer := &Analyzer{metrics: m}

	require.NoError(t, analyzer.finishAnalysisWrite(context.Background(),
		storepb.MetaType_VIEW, storepb.Engine_MYSQL, metrics.AnalysisFailed, nil))
	require.NoError(t, analyzer.finishAnalysisWrite(context.Background(),
		storepb.MetaType_VIEW, storepb.Engine_MYSQL, metrics.AnalysisDefinitionCleared, errAnalysisGone),
		"a vanished object drops its result")
	require.Error(t, analyzer.finishFailedAnalysis(context.Background(),
		storepb.MetaType_MANUAL_SQL, storepb.Engine_POSTGRES, errors.New("the store is down")))
	require.Error(t, analyzer.finishFailedAnalysis(context.Background(),
		storepb.MetaType_MANUAL_SQL, storepb.Engine_POSTGRES, errAnalysisStale),
		"a stale result is retried")
	require.NoError(t, analyzer.finishFailedAnalysis(context.Background(),
		storepb.MetaType_APPLICATION_SQL, storepb.Engine_POSTGRES, errAnalysisGone))

	require.Equal(t, 1.0, analysisCounter(t, registry, metrics.AnalysisFailed, storepb.MetaType_VIEW, storepb.Engine_MYSQL))
	require.Equal(t, 1.0, analysisCounter(t, registry, metrics.AnalysisObjectGone, storepb.MetaType_VIEW, storepb.Engine_MYSQL))
	require.Equal(t, 1.0, analysisCounter(t, registry, metrics.AnalysisObjectGone, storepb.MetaType_APPLICATION_SQL, storepb.Engine_POSTGRES))
	require.Equal(t, 1.0, analysisCounter(t, registry, metrics.AnalysisStoreError, storepb.MetaType_MANUAL_SQL, storepb.Engine_POSTGRES))
	require.Zero(t, analysisCounter(t, registry, metrics.AnalysisStale, storepb.MetaType_MANUAL_SQL, storepb.Engine_POSTGRES),
		"the drain records stale")
}

// analysisCounter sums the analysis_objects_total series for one outcome, object
// type and engine.
func analysisCounter(t *testing.T, registry *prometheus.Registry, result string, metaType storepb.MetaType, engine storepb.Engine) float64 {
	t.Helper()
	families, err := registry.Gather()
	require.NoError(t, err)
	for _, family := range families {
		if family.GetName() != "metaxisdata_lineage_analysis_objects_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := make(map[string]string, len(metric.GetLabel()))
			for _, pair := range metric.GetLabel() {
				labels[pair.GetName()] = pair.GetValue()
			}
			if labels["result"] != result || labels["meta_type"] != analysisMetaTypeName(metaType) || labels["engine"] != analysisEngineName(engine) {
				continue
			}
			return metric.GetCounter().GetValue()
		}
	}
	return 0
}

func analysisMetaTypeName(metaType storepb.MetaType) string {
	switch metaType {
	case storepb.MetaType_VIEW:
		return "view"
	case storepb.MetaType_MATERIALIZED_VIEW:
		return "materialized_view"
	case storepb.MetaType_MANUAL_SQL:
		return "manual_sql"
	case storepb.MetaType_APPLICATION_SQL:
		return "application_sql"
	default:
		return "other"
	}
}

func analysisEngineName(engine storepb.Engine) string {
	switch engine {
	case storepb.Engine_MYSQL:
		return "mysql"
	case storepb.Engine_POSTGRES:
		return "postgres"
	default:
		return "unknown"
	}
}

// The batch query binds a stable, distinct relation list that leaves out the
// analyzed object: its own type is already known, and a stable order keeps the
// bound arguments reproducible.
func TestTypeLookupGUIDsExcludesTheAnalyzedObject(t *testing.T) {
	t.Parallel()

	lookups := map[string]struct{}{"a": {}, "b": {}, "self": {}}
	require.Equal(t, []string{"a", "b"}, typeLookupGUIDs(lookups, "self"))
	require.Empty(t, typeLookupGUIDs(map[string]struct{}{"self": {}}, "self"))
	require.Empty(t, typeLookupGUIDs(nil, "self"))
}

// A view's or materialized view's relation target is pinned to the analyzed object's
// metaGUID so the wrapper's quoting cannot put an edge into a GUID no registry row has.
// A relation that names another object — a ClickHouse materialized view feeding a table
// with TO — is not the view, and keeps its own resolved GUID instead.
func TestViewRelationTargetGUID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		ac       catalog.AnalysisContext
		metaGUID string
		folds    bool
		target   model.ObjectIdentifier
		want     string
	}{
		{
			name:     "a clickhouse materialized view feeding a table keeps that table",
			ac:       catalog.AnalysisContext{InstanceID: "clickhouse-dev-1", Database: "lead_probe"},
			metaGUID: "clickhouse-dev-1;lead_probe;;mv_to",
			target:   model.ObjectIdentifier{Database: "lead_probe", Name: "tgt"},
			want:     "clickhouse-dev-1;lead_probe;;tgt",
		},
		{
			name:     "a TO target in another database keeps its database",
			ac:       catalog.AnalysisContext{InstanceID: "clickhouse-dev-1", Database: "lead_probe"},
			metaGUID: "clickhouse-dev-1;lead_probe;;mv_to",
			target:   model.ObjectIdentifier{Database: "other", Name: "tgt"},
			want:     "clickhouse-dev-1;other;;tgt",
		},
		{
			name:     "a view's own target pins the analyzed object",
			ac:       catalog.AnalysisContext{InstanceID: "ins", Database: "db"},
			metaGUID: "ins;db;;v",
			target:   model.ObjectIdentifier{Database: "db", Name: "v"},
			want:     "ins;db;;v",
		},
		{
			name:     "an unqualified target is completed from the context and pins",
			ac:       catalog.AnalysisContext{InstanceID: "ins", Database: "db"},
			metaGUID: "ins;db;;v",
			target:   model.ObjectIdentifier{Name: "v"},
			want:     "ins;db;;v",
		},
		{
			name:     "a wrapping-quoted target that differs only by case keeps the analyzed object",
			ac:       catalog.AnalysisContext{InstanceID: "ins", Database: "db", Schema: "dbo"},
			metaGUID: "ins;db;dbo;Orders",
			folds:    true,
			target:   model.ObjectIdentifier{Database: "db", Schema: "dbo", Name: "orders"},
			want:     "ins;db;dbo;Orders",
		},
		{
			// ClickHouse binds identifiers byte for byte, so a target that differs only
			// in case names another object and keeps its resolved GUID.
			name:     "a case-sensitive engine's differently-cased target is another object",
			ac:       catalog.AnalysisContext{InstanceID: "clickhouse-dev-1", Database: "lead_probe"},
			metaGUID: "clickhouse-dev-1;lead_probe;;Orders",
			target:   model.ObjectIdentifier{Database: "lead_probe", Name: "orders"},
			want:     "clickhouse-dev-1;lead_probe;;orders",
		},
		{
			name:     "a target that names no object falls back to the analyzed object",
			ac:       catalog.AnalysisContext{InstanceID: "ins", Database: "db"},
			metaGUID: "ins;db;;v",
			target:   model.ObjectIdentifier{Database: "db"},
			want:     "ins;db;;v",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, viewRelationTargetGUID(tc.ac, tc.metaGUID, tc.folds, tc.target))
		})
	}

	t.Run("the clickhouse analyzer's TO target reaches the helper as the table", func(t *testing.T) {
		t.Parallel()
		analyzer := lineage.NewAnalyzer(nil, engines.Registrations()...)
		ctx := catalog.WithAnalysisContext(context.Background(), catalog.AnalysisContext{InstanceID: "clickhouse-dev-1", Database: "lead_probe"})
		relations, err := analyzer.Analyze(ctx, storepb.Engine_CLICKHOUSE,
			"CREATE MATERIALIZED VIEW lead_probe.mv_to TO lead_probe.tgt (`id` UInt32, `m` String) AS SELECT id, toString(v) AS m FROM lead_probe.src")
		require.NoError(t, err)
		require.NotEmpty(t, relations)
		ac := catalog.AnalysisContext{InstanceID: "clickhouse-dev-1", Database: "lead_probe"}
		for _, relation := range relations {
			require.Equal(t, "clickhouse-dev-1;lead_probe;;tgt",
				viewRelationTargetGUID(ac, "clickhouse-dev-1;lead_probe;;mv_to", false, relation.Target.Table))
		}
	})
}
