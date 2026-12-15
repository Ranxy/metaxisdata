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
