package v1

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestAttachOpenLineageTaskDatasets(t *testing.T) {
	t.Parallel()

	task := &v1pb.OpenLineageTask{}
	attachOpenLineageTaskDatasets(task, []*store.OpenLineageJobDataset{
		{Namespace: "postgres://db", Name: "e2e.mart", Direction: store.OpenLineageDatasetDirectionInput, RunCount: 2},
		{Namespace: "postgres://db", Name: "e2e.fct", Direction: store.OpenLineageDatasetDirectionOutput, RunCount: 1},
	})

	require.Len(t, task.InputDatasets, 1)
	require.Len(t, task.OutputDatasets, 1)
	assert.Equal(t, "e2e.mart", task.InputDatasets[0].Name)
	assert.Equal(t, "postgres://db", task.InputDatasets[0].Namespace)
	assert.Equal(t, int32(2), task.InputDatasets[0].RunCount)
	assert.Equal(t, "e2e.fct", task.OutputDatasets[0].Name)
	assert.Equal(t, int32(1), task.OutputDatasets[0].RunCount)
}

func TestAttachOpenLineageRunDatasets(t *testing.T) {
	t.Parallel()

	run := &v1pb.OpenLineageRun{}
	attachOpenLineageRunDatasets(run, []*store.OpenLineageJobDataset{
		{Namespace: "", Name: "default_catalog.default_database.mysql_cdc_customers", Direction: store.OpenLineageDatasetDirectionInput},
		{Namespace: "postgres://db", Name: "e2e.e2e_flink.customers", Direction: store.OpenLineageDatasetDirectionOutput},
		{Namespace: "ignored", Name: "ignored", Direction: "unexpected"},
	})

	require.Len(t, run.InputDatasets, 1)
	require.Len(t, run.OutputDatasets, 1)
	assert.Equal(t, "default_catalog.default_database.mysql_cdc_customers", run.InputDatasets[0].Name)
	assert.Equal(t, "", run.InputDatasets[0].Namespace)
	assert.Equal(t, "e2e.e2e_flink.customers", run.OutputDatasets[0].Name)
	assert.Equal(t, "postgres://db", run.OutputDatasets[0].Namespace)
}
