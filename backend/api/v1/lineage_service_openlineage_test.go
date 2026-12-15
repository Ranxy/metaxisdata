package v1

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestBuildOpenLineageJobRelation(t *testing.T) {
	t.Parallel()

	jobGUID := "openlineage:task:TEST:e2e-dbt:test.e2e_dbt.assert_unique"
	datasetGUID := "inst;db;schema;mart"

	input := buildOpenLineageJobRelation(jobGUID, openLineageJobDataset{
		GUID:      datasetGUID,
		MetaType:  v1pb.MetaType_VIEW,
		Direction: store.OpenLineageDatasetDirectionInput,
	})
	require.NotNil(t, input)
	assert.Equal(t, datasetGUID, input.SourceGuid)
	assert.Equal(t, v1pb.MetaType_VIEW, input.SourceType)
	assert.Equal(t, jobGUID, input.TargetGuid)
	assert.Equal(t, v1pb.MetaType_OPENLINEAGE, input.TargetType)
	assert.Equal(t, v1pb.MetaType_OPENLINEAGE, input.MetaType)
	assert.Equal(t, jobGUID, input.MetaGuid)
	assert.Equal(t, v1pb.RelationType_DIRECT, input.RelationType)
	assert.Empty(t, input.SourceColumn)
	assert.Empty(t, input.TargetColumn)

	output := buildOpenLineageJobRelation(jobGUID, openLineageJobDataset{
		GUID:      "inst;db;schema;fct",
		MetaType:  v1pb.MetaType_TABLE,
		Direction: store.OpenLineageDatasetDirectionOutput,
	})
	require.NotNil(t, output)
	assert.Equal(t, jobGUID, output.SourceGuid)
	assert.Equal(t, v1pb.MetaType_OPENLINEAGE, output.SourceType)
	assert.Equal(t, "inst;db;schema;fct", output.TargetGuid)
	assert.Equal(t, v1pb.MetaType_TABLE, output.TargetType)
}

func TestCountOpenLineageJobDatasets(t *testing.T) {
	t.Parallel()

	count := countOpenLineageJobDatasets([]openLineageJobDataset{
		{GUID: "a", Direction: store.OpenLineageDatasetDirectionInput},
		{GUID: "a", Direction: store.OpenLineageDatasetDirectionInput},
		{GUID: "b", Direction: store.OpenLineageDatasetDirectionInput},
		{GUID: "c", Direction: store.OpenLineageDatasetDirectionOutput},
		{GUID: "c", Direction: store.OpenLineageDatasetDirectionOutput},
	})
	require.NotNil(t, count)
	assert.Equal(t, int32(2), count.Upstream)
	assert.Equal(t, int32(1), count.Downstream)
}

func TestOpenLineageJobLineagePage(t *testing.T) {
	t.Parallel()

	relations := func(n int) []*v1pb.LineageRelation {
		result := make([]*v1pb.LineageRelation, 0, n)
		for i := 0; i < n; i++ {
			result = append(result, &v1pb.LineageRelation{})
		}
		return result
	}

	source, target, hasMore := openLineageJobLineagePage(relations(5), relations(2), &pageOffset{limit: 2, offset: 0})
	assert.Len(t, source, 2)
	assert.Len(t, target, 2)
	assert.True(t, hasMore)

	source, target, hasMore = openLineageJobLineagePage(relations(5), relations(2), &pageOffset{limit: 2, offset: 4})
	assert.Len(t, source, 1)
	assert.Empty(t, target)
	assert.False(t, hasMore)

	source, target, hasMore = openLineageJobLineagePage(nil, nil, &pageOffset{limit: 2, offset: 0})
	assert.Empty(t, source)
	assert.Empty(t, target)
	assert.False(t, hasMore)
}

func TestOpenLineageDatasetNameCandidates(t *testing.T) {
	t.Parallel()

	assert.Equal(t,
		[]string{"db.schema.table", "schema.table", "db.table", "db..table", "table"},
		openLineageDatasetNameCandidates("inst;db;schema;table"),
	)
	assert.Equal(t,
		[]string{"db.table", "db..table", "table"},
		openLineageDatasetNameCandidates("inst;db;;table"),
	)
	assert.Nil(t, openLineageDatasetNameCandidates("openlineage:task:TEST:ns:job"))
	assert.Nil(t, openLineageDatasetNameCandidates("inst;db;schema;table;column"))
}

func TestOpenLineageDatasetMetaType(t *testing.T) {
	t.Parallel()

	for _, metaType := range []v1pb.MetaType{
		v1pb.MetaType_TABLE,
		v1pb.MetaType_VIEW,
		v1pb.MetaType_MATERIALIZED_VIEW,
		v1pb.MetaType_EXTERNAL_TABLE,
		v1pb.MetaType_EXTERNAL_DATASET,
	} {
		assert.True(t, openLineageDatasetMetaType(metaType), "meta type %v", metaType)
	}
	for _, metaType := range []v1pb.MetaType{
		v1pb.MetaType_OPENLINEAGE,
		v1pb.MetaType_DATABASE,
		v1pb.MetaType_SCHEMA,
		v1pb.MetaType_COLUMN,
	} {
		assert.False(t, openLineageDatasetMetaType(metaType), "meta type %v", metaType)
	}
}

func TestBuildOpenLineageJobStoreEdge(t *testing.T) {
	t.Parallel()

	input := buildOpenLineageJobStoreEdge("task", "dataset", v1pb.MetaType_VIEW, store.OpenLineageDatasetDirectionInput)
	require.NotNil(t, input)
	assert.Equal(t, "dataset", input.SourceGUID)
	assert.Equal(t, v1pb.MetaType_VIEW, v1pb.MetaType(input.SourceType))
	assert.Equal(t, "task", input.TargetGUID)
	assert.Equal(t, v1pb.MetaType_OPENLINEAGE, v1pb.MetaType(input.TargetType))
	assert.Equal(t, v1pb.MetaType_OPENLINEAGE, v1pb.MetaType(input.MetaType))
	assert.Equal(t, "task", input.MetaGUID)

	output := buildOpenLineageJobStoreEdge("task", "dataset", v1pb.MetaType_VIEW, store.OpenLineageDatasetDirectionOutput)
	require.NotNil(t, output)
	assert.Equal(t, "task", output.SourceGUID)
	assert.Equal(t, v1pb.MetaType_OPENLINEAGE, v1pb.MetaType(output.SourceType))
	assert.Equal(t, "dataset", output.TargetGUID)
	assert.Equal(t, v1pb.MetaType_VIEW, v1pb.MetaType(output.TargetType))
}
