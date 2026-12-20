package v1

import (
	"testing"

	"github.com/stretchr/testify/require"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
)

// A lineage response names OpenLineage writers and nodes through several
// fields; the label lookup must cover all of them once, in a stable order.
func TestCollectOpenLineageSourceGUIDsCoversRelationsAndNodes(t *testing.T) {
	t.Parallel()

	task := "openlineage:task:TASK:default:job"
	run := "openlineage:run:TASK:default:job:run-1"
	relations := []*v1pb.LineageRelation{
		{
			MetaGuid:   run,
			SourceGuid: "table-a",
			TargetGuid: "table-b",
		},
		{
			MetaGuid:   task,
			SourceGuid: task,
			TargetGuid: "openlineage:not-a-task-or-run",
		},
	}
	nodes := []*v1pb.LineageNode{
		{Guid: run},
		{Guid: task},
		{Guid: "table-a"},
	}

	require.Equal(t, []string{run, task}, collectOpenLineageSourceGUIDs(relations, nodes))
	require.Empty(t, collectOpenLineageSourceGUIDs(nil, nil))
}

// The response carries only labels that exist; the client falls back to the
// protocol name for every GUID a row or its integration is missing.
func TestOpenLineageSourceInfosSkipsUnusableIntegrations(t *testing.T) {
	t.Parallel()

	infos := openLineageSourceInfos(
		[]string{"a", "b", "c", "missing"},
		map[string]string{"a": "AIRFLOW", "b": "  ", "c": "DBT"},
	)
	require.Equal(t, []*v1pb.OpenLineageSourceInfo{
		{Guid: "a", Integration: "AIRFLOW"},
		{Guid: "c", Integration: "DBT"},
	}, infos)
	require.Empty(t, openLineageSourceInfos(nil, nil))
}
