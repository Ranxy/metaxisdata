//go:build integration

package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/plugin/openlineage"
)

// A lineage response has to name an OpenLineage job and its run by the
// integration they were stored with, so a graph can label the tool instead of
// the protocol without a second, separately permitted RPC.
func TestLineageOpenLineageSourceLabelsRealServerIntegration(t *testing.T) {
	t.Parallel()

	env := sharedPostgresServiceEnvNoReset(t)
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 10 * time.Second}

	key, _, err := env.Store.CreateOpenLineageAPIKey(ctx, "integration-lineage-source", "integration-test", "")
	require.NoError(t, err)

	namespace := "integration-lineage-source-ns"
	jobName := "integration-lineage-source-job"
	eventTime := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	body, err := json.Marshal([]map[string]any{{
		"eventType": "COMPLETE",
		"eventTime": eventTime.Format(time.RFC3339Nano),
		"run":       map[string]any{"runId": "run-1"},
		"job": map[string]any{
			"namespace": namespace,
			"name":      jobName,
			"facets": map[string]any{
				"jobType": map[string]any{
					"jobType":        "TASK",
					"integration":    "AIRFLOW",
					"processingType": "BATCH",
				},
			},
		},
		"producer": "integration-test",
		"inputs":   []map[string]any{{"namespace": namespace, "name": "source-table"}},
		"outputs":  []map[string]any{{"namespace": namespace, "name": "target-table"}},
	}})
	require.NoError(t, err)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, env.BaseURL+"/api/v1/lineage/batch", bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	taskGUID := openlineage.BuildOpenLineageTaskGUID(namespace, jobName, "TASK")
	runGUID := openlineage.BuildOpenLineageRunGUID(namespace, jobName, "TASK", "run-1")
	inputGUID := openlineage.FormatExternalGUID(namespace, "source-table")
	labelsOf := func(sources []*v1pb.OpenLineageSourceInfo) map[string]string {
		labels := make(map[string]string, len(sources))
		for _, source := range sources {
			labels[source.GetGuid()] = source.GetIntegration()
		}
		return labels
	}

	client := v1connect.NewLineageServiceClient(httpClient, env.BaseURL)
	lineage, err := client.GetLineage(ctx, withToken(env.AdminToken(), &v1pb.GetLineageRequest{
		Guid:        inputGUID,
		MetaType:    v1pb.MetaType_EXTERNAL_DATASET,
		LineageType: v1pb.LineageType_TARGET,
	}))
	require.NoError(t, err)
	labels := labelsOf(lineage.Msg.GetOpenlineageSources())
	require.Equal(t, "AIRFLOW", labels[taskGUID])
	require.Equal(t, "AIRFLOW", labels[runGUID])

	graph, err := client.GetLineageGraph(ctx, withToken(env.AdminToken(), &v1pb.GetLineageGraphRequest{
		Guid:        inputGUID,
		MetaType:    v1pb.MetaType_EXTERNAL_DATASET,
		LineageType: v1pb.LineageType_TARGET,
		Depth:       1,
	}))
	require.NoError(t, err)
	labels = labelsOf(graph.Msg.GetOpenlineageSources())
	require.Equal(t, "AIRFLOW", labels[taskGUID])
	require.Equal(t, "AIRFLOW", labels[runGUID])
}
