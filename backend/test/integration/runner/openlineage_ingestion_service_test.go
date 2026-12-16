//go:build integration

package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/plugin/openlineage"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// Ingestion maintains each task's counters incrementally instead of re-reading
// every run, so this drives the real server and checks that a redelivered run is
// not counted twice and that the stored latest run follows event_time.
func TestOpenLineageIngestionAggregatesRunsRealServerIntegration(t *testing.T) {
	t.Parallel()

	env := sharedPostgresServiceEnvNoReset(t)
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 10 * time.Second}

	key, _, err := env.Store.CreateOpenLineageAPIKey(ctx, "integration-test", "integration-test", "")
	require.NoError(t, err)

	namespace, jobName := "integration-aggregate-ns", "integration-aggregate-job"
	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

	event := func(runID string, at time.Time, withLineage bool) map[string]any {
		built := map[string]any{
			"eventType": "COMPLETE",
			"eventTime": at.Format(time.RFC3339Nano),
			"run":       map[string]any{"runId": runID},
			"job":       map[string]any{"namespace": namespace, "name": jobName},
			"producer":  "integration-test",
		}
		if withLineage {
			built["inputs"] = []map[string]any{{"namespace": namespace, "name": "in-table"}}
			built["outputs"] = []map[string]any{{"namespace": namespace, "name": "out-table"}}
		}
		return built
	}

	post := func(t *testing.T, events ...map[string]any) int {
		t.Helper()
		body, err := json.Marshal(events)
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, env.BaseURL+"/api/v1/lineage/batch", bytes.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		return resp.StatusCode
	}

	task := func(t *testing.T) *store.OpenLineageTaskMessage {
		t.Helper()
		ns, name, jobType := namespace, jobName, "UNSPECIFIED"
		got, err := env.Store.GetOpenLineageTask(ctx, &store.FindOpenLineageTaskMessage{
			JobNamespace: &ns,
			JobName:      &name,
			JobType:      &jobType,
		})
		require.NoError(t, err)
		require.NotNil(t, got)
		return got
	}

	// Two runs: run-1 has no lineage signal, run-2 is the most recent.
	require.Equal(t, http.StatusOK, post(t, event("run-1", base, false), event("run-2", base.Add(time.Hour), false)))
	aggregate := task(t)
	require.Equal(t, int32(2), aggregate.RunCount)
	require.Equal(t, int32(0), aggregate.LineageRunCount)
	require.Equal(t, "run-2", aggregate.LatestRunID)
	require.NotNil(t, aggregate.LatestEventTime)

	// Redelivering run-1 must not count it twice, and its older event time must
	// not displace the stored latest run.
	require.Equal(t, http.StatusOK, post(t, event("run-1", base, false)))
	aggregate = task(t)
	require.Equal(t, int32(2), aggregate.RunCount)
	require.Equal(t, "run-2", aggregate.LatestRunID)

	// A run older than the stored latest counts, but does not become latest.
	require.Equal(t, http.StatusOK, post(t, event("run-3", base.Add(-time.Hour), false)))
	aggregate = task(t)
	require.Equal(t, int32(3), aggregate.RunCount)
	require.Equal(t, "run-2", aggregate.LatestRunID)

	// A newer run carrying datasets becomes latest and adds to the lineage count.
	require.Equal(t, http.StatusOK, post(t, event("run-4", base.Add(2*time.Hour), true)))
	aggregate = task(t)
	require.Equal(t, int32(4), aggregate.RunCount)
	require.Equal(t, int32(1), aggregate.LineageRunCount)
	require.Equal(t, "run-4", aggregate.LatestRunID)
	require.Equal(t, base.Add(2*time.Hour).Unix(), aggregate.LatestEventTime.Unix())

	// Resolving the same dataset again must not rewrite its row.
	datasetName := "in-table"
	dataset, err := env.Store.GetExternalDataset(ctx, &store.FindExternalDatasetMessage{
		Namespace: &namespace,
		Name:      &datasetName,
	})
	require.NoError(t, err)
	require.NotNil(t, dataset)
	require.Equal(t, http.StatusOK, post(t, event("run-5", base.Add(3*time.Hour), true)))
	resolvedAgain, err := env.Store.GetExternalDataset(ctx, &store.FindExternalDatasetMessage{
		Namespace: &namespace,
		Name:      &datasetName,
	})
	require.NoError(t, err)
	require.NotNil(t, resolvedAgain)
	require.Equal(t, dataset.ID, resolvedAgain.ID)
	require.Equal(t, dataset.DatasetType, resolvedAgain.DatasetType)
	require.Equal(t, dataset.UpdatedAt, resolvedAgain.UpdatedAt, "an unchanged dataset must not be rewritten")

	aggregate = task(t)
	require.Equal(t, int32(5), aggregate.RunCount)
	require.Equal(t, int32(2), aggregate.LineageRunCount)
	require.Equal(t, "run-5", aggregate.LatestRunID)

	// A later event that names no datasets at all — the shape a Flink run's
	// COMPLETE or ABORT takes — leaves the references the run already reported in
	// place, so the lineage counter does not move.
	require.Equal(t, http.StatusOK, post(t, event("run-4", base.Add(2*time.Hour), false)))
	aggregate = task(t)
	require.Equal(t, int32(5), aggregate.RunCount)
	require.Equal(t, int32(2), aggregate.LineageRunCount)

	// A key scoped to another namespace cannot write into this one.
	scopedKey, _, err := env.Store.CreateOpenLineageAPIKey(ctx, "integration-scoped", "integration-test", "some-other-ns")
	require.NoError(t, err)
	body, err := json.Marshal([]map[string]any{event("run-6", base, false)})
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, env.BaseURL+"/api/v1/lineage/batch", bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+scopedKey)
	resp, err := httpClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
}

// A batch is persisted in the caller's order even though its tasks are locked in
// a canonical order. Getting that wrong attaches one event's lineage to another
// event's run, so this drives a batch whose task order differs from its event
// order and checks the lineage landed on the run that carried the datasets.
func TestOpenLineageBatchKeepsEventOrderRealServerIntegration(t *testing.T) {
	t.Parallel()

	env := sharedPostgresServiceEnvNoReset(t)
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 10 * time.Second}

	key, _, err := env.Store.CreateOpenLineageAPIKey(ctx, "integration-order", "integration-test", "")
	require.NoError(t, err)

	namespace := "integration-order-ns"
	// "job-z" sorts after "job-a", so the canonical task order is the reverse of
	// the event order.
	event := func(jobName, runID string, withLineage bool) map[string]any {
		built := map[string]any{
			"eventType": "COMPLETE",
			"eventTime": time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano),
			"run":       map[string]any{"runId": runID},
			"job":       map[string]any{"namespace": namespace, "name": jobName},
			"producer":  "integration-test",
		}
		if withLineage {
			built["inputs"] = []map[string]any{{"namespace": namespace, "name": "ordered-in"}}
			built["outputs"] = []map[string]any{{"namespace": namespace, "name": "ordered-out"}}
		}
		return built
	}

	// The first event carries the datasets; the second, alphabetically earlier
	// job is locked first if the batch is reordered.
	body, err := json.Marshal([]map[string]any{
		event("job-z", "run-z", true),
		event("job-a", "run-a", false),
	})
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, env.BaseURL+"/api/v1/lineage/batch", bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	runGUID := openlineage.BuildOpenLineageRunGUID(namespace, "job-z", "UNSPECIFIED", "run-z")
	relations := env.WaitForContextLineage(ctx, t, runGUID, v1pb.MetaType_OPENLINEAGE, func(relations []*v1pb.LineageRelation) bool {
		return len(relations) > 0
	})
	require.NotEmpty(t, relations)
}

// One row holds one run's latest known state, and a finished run is terminal:
// the payload its lineage came from has to survive a redelivered START, which a
// producer retrying its post really sends. A run that fails is the other half of
// this: Airflow reports a failed task as FAIL and never sends a COMPLETE, so
// without these rows a failure leaves no trace in the product at all.
func TestOpenLineageIngestionKeepsRunLifecycleRealServerIntegration(t *testing.T) {
	t.Parallel()

	env := sharedPostgresServiceEnvNoReset(t)
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 10 * time.Second}

	key, _, err := env.Store.CreateOpenLineageAPIKey(ctx, "integration-lifecycle", "integration-test", "")
	require.NoError(t, err)

	// Unique per run: the shared env keeps its state across tests.
	uniqueNano := time.Now().UnixNano()
	namespace := fmt.Sprintf("lifecycle-ns-%d", uniqueNano)
	jobName := fmt.Sprintf("lifecycle-job-%d", uniqueNano)
	base := time.Date(2024, 3, 1, 0, 0, 0, 0, time.UTC)

	event := func(eventType, runID string, at time.Time, withDatasets bool) map[string]any {
		built := map[string]any{
			"eventType": eventType,
			"eventTime": at.Format(time.RFC3339Nano),
			"run":       map[string]any{"runId": runID},
			"job":       map[string]any{"namespace": namespace, "name": jobName},
			"producer":  "integration-test",
		}
		if withDatasets {
			built["inputs"] = []map[string]any{{"namespace": namespace, "name": "lifecycle-in"}}
			built["outputs"] = []map[string]any{{"namespace": namespace, "name": "lifecycle-out"}}
		}
		return built
	}

	post := func(t *testing.T, one map[string]any) {
		t.Helper()
		body, err := json.Marshal(one)
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, env.BaseURL+"/api/v1/lineage", bytes.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
	}

	run := func(t *testing.T, runID string) *store.OpenLineageRunMessage {
		t.Helper()
		ns, name, jobType := namespace, jobName, "UNSPECIFIED"
		got, err := env.Store.GetOpenLineageRun(ctx, &store.FindOpenLineageRunMessage{
			JobNamespace: &ns,
			JobName:      &name,
			JobType:      &jobType,
			RunID:        &runID,
			// This accessor asserts the stored payload, which the list
			// projection deliberately leaves out.
			IncludePayload: true,
		})
		require.NoError(t, err)
		require.NotNil(t, got, "run %q left no row", runID)
		return got
	}

	task := func(t *testing.T) *store.OpenLineageTaskMessage {
		t.Helper()
		ns, name, jobType := namespace, jobName, "UNSPECIFIED"
		got, err := env.Store.GetOpenLineageTask(ctx, &store.FindOpenLineageTaskMessage{
			JobNamespace: &ns,
			JobName:      &name,
			JobType:      &jobType,
		})
		require.NoError(t, err)
		require.NotNil(t, got)
		return got
	}

	startEvent := event("START", "run-1", base, false)
	post(t, startEvent)
	started := run(t, "run-1")
	require.Equal(t, "START", started.EventType)
	require.False(t, started.HasLineage)

	post(t, event("COMPLETE", "run-1", base.Add(time.Minute), true))
	finished := run(t, "run-1")
	require.Equal(t, "COMPLETE", finished.EventType)
	require.True(t, finished.HasLineage)
	require.Equal(t, int32(1), finished.InputCount)

	// A redelivered START must leave the finished run, and the payload its
	// lineage was derived from, exactly as they were.
	post(t, startEvent)
	redelivered := run(t, "run-1")
	require.Equal(t, "COMPLETE", redelivered.EventType)
	require.True(t, redelivered.HasLineage)
	require.Equal(t, int32(1), redelivered.InputCount)
	// The payload is what lineage evidence is read from, so compare the parsed
	// event rather than the stored text: JSONB rewrites the text it was given.
	var payload openlineage.RunEvent
	require.NoError(t, json.Unmarshal(redelivered.RawPayload, &payload))
	require.Equal(t, "COMPLETE", payload.EventType)
	require.Equal(t, finished.UpdatedAt, redelivered.UpdatedAt, "a refused delivery must not rewrite the row")

	aggregate := task(t)
	require.Equal(t, int32(1), aggregate.RunCount, "one run is one row however many states it reported")
	require.Equal(t, "COMPLETE", aggregate.LatestEventType)

	// A run that only ever failed is a task a directory can show.
	post(t, event("FAIL", "run-2", base.Add(2*time.Minute), true))
	failed := run(t, "run-2")
	require.Equal(t, "FAIL", failed.EventType)
	aggregate = task(t)
	require.Equal(t, int32(2), aggregate.RunCount)
	require.Equal(t, "run-2", aggregate.LatestRunID)
	require.Equal(t, "FAIL", aggregate.LatestEventType)
}

// Flink reports a job's datasets only on START and sends every later state bare.
// The difference between that shape and a producer that deliberately names a
// different set on a redelivery is whether the event names any dataset at all:
// a bare event keeps the references the run already reported, while an event
// that names datasets still replaces them. This drives the real server through
// that sequence and checks that the references, the job edges, the
// schema-inferred column edges and the task counters all survive the bare
// terminal event, and that a delivery a finished run refused cannot rewrite what
// it stored.
func TestOpenLineageIngestionKeepsDatasetsReportedOnStartRealServerIntegration(t *testing.T) {
	t.Parallel()

	env := sharedPostgresServiceEnvNoReset(t)
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 10 * time.Second}

	key, _, err := env.Store.CreateOpenLineageAPIKey(ctx, "integration-flink-shape", "integration-test", "")
	require.NoError(t, err)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	namespace := "integration-flink-ns-" + suffix
	jobName := "integration-flink-job-" + suffix
	base := time.Date(2024, 4, 1, 0, 0, 0, 0, time.UTC)

	// Both datasets sit in a namespace no instance answers, so the resolver
	// stores them as external datasets: any column edge here can only come from
	// the event's schema facets, which is the path a Flink SQL job's datasets
	// take when the connector has no OpenLineage identifier of its own.
	inName, outName, finalName, otherName := "orders", "orders_out", "orders_final", "orders_other"

	post := func(t *testing.T, event map[string]any) int {
		t.Helper()
		body, err := json.Marshal(event)
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, env.BaseURL+"/api/v1/lineage", bytes.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		return resp.StatusCode
	}

	// runEvent builds one state of a run. A non-empty outputName attaches the
	// input and output with the same two column names and schema facets, the
	// shape Flink's SQL lineage produces; an empty one is a bare run event.
	// Like Flink's listener, only START carries the jobType facet; every state
	// carries the processing_engine run facet instead.
	runEvent := func(eventType, runID string, at time.Time, outputName string) map[string]any {
		job := map[string]any{"namespace": namespace, "name": jobName}
		if eventType == "START" {
			job["facets"] = map[string]any{"jobType": map[string]any{
				"jobType": "JOB", "integration": "FLINK", "processingType": "STREAMING",
			}}
		}
		built := map[string]any{
			"eventType": eventType,
			"eventTime": at.Format(time.RFC3339Nano),
			"run": map[string]any{
				"runId": runID,
				"facets": map[string]any{
					"processing_engine": map[string]any{"name": "flink", "version": "2.2.0"},
				},
			},
			"job":      job,
			"producer": "integration-test",
		}
		if outputName == "" {
			return built
		}
		schema := map[string]any{"fields": []map[string]any{
			{"name": "id", "type": "STRING"},
			{"name": "amount", "type": "STRING"},
		}}
		built["inputs"] = []map[string]any{{
			"namespace": namespace,
			"name":      inName,
			"facets":    map[string]any{"schema": schema},
		}}
		built["outputs"] = []map[string]any{{
			"namespace": namespace,
			"name":      outputName,
			"facets":    map[string]any{"schema": schema},
		}}
		return built
	}

	openLineageType := storepb.MetaType_OPENLINEAGE
	edgesOf := func(t *testing.T, metaGUID string) []*store.ColumnLineage {
		t.Helper()
		edges, err := env.Store.ListColumnLineage(ctx, &store.FindColumnLineageMessage{
			MetaGUID: &metaGUID,
			MetaType: &openLineageType,
		})
		require.NoError(t, err)
		return edges
	}
	runOf := func(t *testing.T, runID string) *store.OpenLineageRunMessage {
		t.Helper()
		ns, name, jobType, id := namespace, jobName, "JOB", runID
		got, err := env.Store.GetOpenLineageRun(ctx, &store.FindOpenLineageRunMessage{
			JobNamespace: &ns, JobName: &name, JobType: &jobType, RunID: &id,
		})
		require.NoError(t, err)
		require.NotNil(t, got)
		return got
	}
	taskOf := func(t *testing.T) *store.OpenLineageTaskMessage {
		t.Helper()
		ns, name, jobType := namespace, jobName, "JOB"
		got, err := env.Store.GetOpenLineageTask(ctx, &store.FindOpenLineageTaskMessage{
			JobNamespace: &ns, JobName: &name, JobType: &jobType,
		})
		require.NoError(t, err)
		require.NotNil(t, got)
		return got
	}
	refsOf := func(t *testing.T, runID string) []string {
		t.Helper()
		rows, err := env.Store.GetDB().QueryContext(ctx, `
			SELECT d.direction || ':' || d.name
			FROM openlineage_run_dataset d
			JOIN openlineage_run r ON r.id = d.run_pk
			WHERE r.job_namespace = $1 AND r.job_name = $2 AND r.job_type = 'JOB' AND r.run_id = $3
			ORDER BY 1
		`, namespace, jobName, runID)
		require.NoError(t, err)
		defer rows.Close()
		var refs []string
		for rows.Next() {
			var ref string
			require.NoError(t, rows.Scan(&ref))
			refs = append(refs, ref)
		}
		require.NoError(t, rows.Err())
		return refs
	}

	runGUID := func(runID string) string {
		return openlineage.BuildOpenLineageRunGUID(namespace, jobName, "JOB", runID)
	}
	taskGUID := openlineage.BuildOpenLineageTaskGUID(namespace, jobName, "JOB")
	inputGUID := openlineage.FormatExternalGUID(namespace, inName)
	outputGUID := openlineage.FormatExternalGUID(namespace, outName)

	// START carries the datasets, and lineage has to be visible right away: a
	// streaming Flink job may never send a COMPLETE.
	require.Equal(t, http.StatusOK, post(t, runEvent("START", "run-1", base, outName)))
	require.Equal(t, []string{"input:" + inName, "output:" + outName}, refsOf(t, "run-1"))
	columnEdges := edgesOf(t, runGUID("run-1"))
	require.Len(t, columnEdges, 2, "schema-inferred column edges come from the START payload")
	for _, edge := range columnEdges {
		require.Equal(t, inputGUID, edge.SourceGUID)
		require.Equal(t, outputGUID, edge.TargetGUID)
		require.Equal(t, edge.SourceColumn, edge.TargetColumn)
	}
	jobEdges := edgesOf(t, taskGUID)
	require.Len(t, jobEdges, 2, "input -> job -> output")
	tk := taskOf(t)
	require.Equal(t, int32(1), tk.RunCount)
	require.Equal(t, int32(1), tk.LineageRunCount)
	require.Equal(t, "FLINK", tk.Integration)
	require.Equal(t, "STREAMING", tk.ProcessingType)
	started := runOf(t, "run-1")
	require.Equal(t, "START", started.EventType)
	require.True(t, started.HasLineage)
	require.Equal(t, int32(1), started.InputCount)
	require.Equal(t, int32(1), started.OutputCount)
	require.Equal(t, "FLINK", started.Integration)
	require.Equal(t, "STREAMING", started.ProcessingType)

	// A checkpoint-driven RUNNING then the terminal COMPLETE arrive bare. They
	// must keep the references, the counts and the lineage flag START reported.
	require.Equal(t, http.StatusOK, post(t, runEvent("RUNNING", "run-1", base.Add(time.Minute), "")))
	require.Equal(t, http.StatusOK, post(t, runEvent("COMPLETE", "run-1", base.Add(2*time.Minute), "")))
	require.Equal(t, []string{"input:" + inName, "output:" + outName}, refsOf(t, "run-1"))
	require.Len(t, edgesOf(t, taskGUID), 2, "the bare COMPLETE must not clear the job's dataset edges")
	require.Len(t, edgesOf(t, runGUID("run-1")), 2, "the bare COMPLETE must not clear the column edges")
	finished := runOf(t, "run-1")
	require.Equal(t, "COMPLETE", finished.EventType)
	require.True(t, finished.HasLineage, "the lineage flag must survive a bare COMPLETE")
	require.Equal(t, int32(1), finished.InputCount)
	require.Equal(t, int32(1), finished.OutputCount)
	require.Equal(t, "FLINK", finished.Integration, "the bare COMPLETE must not blank the integration")
	require.Equal(t, "STREAMING", finished.ProcessingType, "the bare COMPLETE must not blank the processing type")
	tk = taskOf(t)
	require.Equal(t, int32(1), tk.RunCount)
	require.Equal(t, int32(1), tk.LineageRunCount)
	require.Equal(t, "COMPLETE", tk.LatestEventType)
	require.Equal(t, "FLINK", tk.Integration)
	require.Equal(t, "STREAMING", tk.ProcessingType)
	// The terminal event omits jobType, but Flink's processing_engine facet
	// still makes it the same JOB task: a second UNSPECIFIED task would mean the
	// run was split in two.
	unspecified := "UNSPECIFIED"
	unclassified, err := env.Store.ListOpenLineageTask(ctx, &store.FindOpenLineageTaskMessage{
		JobNamespace: &namespace, JobName: &jobName, JobType: &unspecified,
	})
	require.NoError(t, err)
	require.Empty(t, unclassified)

	// A redelivered START after the finished run that names a different dataset
	// must be refused whole: the stored COMPLETE row and its edges are the last
	// word, and the newer spelling must not enter the job edges.
	require.Equal(t, http.StatusOK, post(t, runEvent("START", "run-1", base.Add(3*time.Minute), otherName)))
	require.Equal(t, []string{"input:" + inName, "output:" + outName}, refsOf(t, "run-1"))
	require.Len(t, edgesOf(t, runGUID("run-1")), 2)
	for _, edge := range edgesOf(t, runGUID("run-1")) {
		require.Equal(t, outputGUID, edge.TargetGUID, "a refused delivery must not overwrite the stored lineage")
	}
	require.Len(t, edgesOf(t, taskGUID), 2, "a refused delivery must not add job edges")

	// A streaming job cancelled after its snapshot ends at ABORT with no datasets;
	// its START-reported lineage has to survive that too.
	require.Equal(t, http.StatusOK, post(t, runEvent("START", "run-2", base.Add(4*time.Minute), outName)))
	require.Equal(t, http.StatusOK, post(t, runEvent("ABORT", "run-2", base.Add(5*time.Minute), "")))
	require.Equal(t, []string{"input:" + inName, "output:" + outName}, refsOf(t, "run-2"))
	require.Len(t, edgesOf(t, runGUID("run-2")), 2)
	aborted := runOf(t, "run-2")
	require.Equal(t, "ABORT", aborted.EventType)
	require.True(t, aborted.HasLineage)
	require.Equal(t, "FLINK", aborted.Integration)
	require.Equal(t, "STREAMING", aborted.ProcessingType)
	tk = taskOf(t)
	require.Equal(t, int32(2), tk.RunCount)
	require.Equal(t, int32(2), tk.LineageRunCount)

	// The run detail serves the persisted references, so a page looking at this
	// run sees its datasets even though the latest payload is the bare ABORT.
	client := v1connect.NewOpenLineageServiceClient(httpClient, env.BaseURL)
	detail, err := client.GetOpenLineageRun(ctx, withToken(env.AdminToken(), &v1pb.GetOpenLineageRunRequest{
		Name: common.FormatOpenLineageRun(runGUID("run-2")),
	}))
	require.NoError(t, err)
	require.Len(t, detail.Msg.GetInputDatasets(), 1)
	require.Equal(t, namespace, detail.Msg.GetInputDatasets()[0].GetNamespace())
	require.Equal(t, inName, detail.Msg.GetInputDatasets()[0].GetName())
	require.Len(t, detail.Msg.GetOutputDatasets(), 1)
	require.Equal(t, namespace, detail.Msg.GetOutputDatasets()[0].GetNamespace())
	require.Equal(t, outName, detail.Msg.GetOutputDatasets()[0].GetName())
	require.NotContains(t, detail.Msg.GetRawPayload(), `"inputs"`, "the payload is the latest bare event")

	// An event that does name datasets still replaces the set: a COMPLETE that
	// writes a different output leaves only the new target edge behind.
	require.Equal(t, http.StatusOK, post(t, runEvent("START", "run-3", base.Add(6*time.Minute), outName)))
	require.Equal(t, http.StatusOK, post(t, runEvent("COMPLETE", "run-3", base.Add(7*time.Minute), finalName)))
	require.Equal(t, []string{"input:" + inName, "output:" + finalName}, refsOf(t, "run-3"))
	finalEdges := edgesOf(t, runGUID("run-3"))
	require.Len(t, finalEdges, 2)
	for _, edge := range finalEdges {
		require.Equal(t, openlineage.FormatExternalGUID(namespace, finalName), edge.TargetGUID)
	}
	jobEdges = edgesOf(t, taskGUID)
	require.Len(t, jobEdges, 3, "input -> job, job -> the first output, job -> the replacement output")
	var targets []string
	for _, edge := range jobEdges {
		if edge.SourceGUID == taskGUID {
			targets = append(targets, edge.TargetGUID)
		}
	}
	require.ElementsMatch(t, []string{outputGUID, openlineage.FormatExternalGUID(namespace, finalName)}, targets)
	tk = taskOf(t)
	require.Equal(t, int32(3), tk.RunCount)
	require.Equal(t, int32(3), tk.LineageRunCount)
}
