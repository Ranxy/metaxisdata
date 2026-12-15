package v1

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/openlineage"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func graphTestEdge(source, target string) *store.ColumnLineage {
	return &store.ColumnLineage{SourceGUID: source, TargetGUID: target}
}

func graphTestNode(guid string, distance int32) *lineageGraphNode {
	return &lineageGraphNode{guid: guid, distance: distance}
}

func graphTestFetcher(edges ...*store.ColumnLineage) jobLineageFetcher {
	return func(context.Context, string, int) ([]*store.ColumnLineage, error) {
		return edges, nil
	}
}

func TestMaterializeJobLineageRemovesReadOnlyJob(t *testing.T) {
	t.Parallel()

	root := "test-pg-1;db;public;orders"
	job := openlineage.BuildOpenLineageTaskGUID("ns", "orders.test", "TEST")
	nodes := []*lineageGraphNode{graphTestNode(root, 0), graphTestNode(job, 1)}
	edges := []*store.ColumnLineage{graphTestEdge(root, job)}

	gotNodes, gotEdges, _, err := materializeJobLineageGraph(t.Context(), nodes, edges, root, true, true,
		lineageGraphLimits{nodes: 500, edges: 10000},
		graphTestFetcher(graphTestEdge(root, job)))
	require.NoError(t, err)
	require.Len(t, gotNodes, 1)
	require.Equal(t, root, gotNodes[0].guid)
	require.Empty(t, gotEdges)
}

func TestMaterializeJobLineageExpandsJobOutputAtTheSameDepth(t *testing.T) {
	t.Parallel()

	root := "test-pg-1;db;public;input"
	output := "test-pg-1;db;public;output"
	job := openlineage.BuildOpenLineageTaskGUID("ns", "input.build", "MODEL")
	nodes := []*lineageGraphNode{graphTestNode(root, 0), graphTestNode(job, 1)}
	edges := []*store.ColumnLineage{graphTestEdge(root, job)}
	fetched := []*store.ColumnLineage{
		graphTestEdge(root, job),
		graphTestEdge(job, output),
	}

	gotNodes, gotEdges, _, err := materializeJobLineageGraph(t.Context(), nodes, edges, root, true, true,
		lineageGraphLimits{nodes: 500, edges: 10000},
		graphTestFetcher(fetched...))
	require.NoError(t, err)
	require.Len(t, gotNodes, 3)
	var outputNode *lineageGraphNode
	for _, node := range gotNodes {
		if node.guid == output {
			outputNode = node
		}
	}
	require.NotNil(t, outputNode)
	require.Equal(t, int32(1), outputNode.distance, "the output dataset shares the job's data depth")
	require.Len(t, gotEdges, 2)
}

func TestMaterializeJobLineageExpandsJobInputAndSharesDepth(t *testing.T) {
	t.Parallel()

	root := "test-pg-1;db;public;output"
	input := "test-pg-1;db;public;input"
	job := openlineage.BuildOpenLineageTaskGUID("ns", "output.build", "MODEL")
	nodes := []*lineageGraphNode{graphTestNode(root, 0), graphTestNode(job, -1)}
	edges := []*store.ColumnLineage{graphTestEdge(job, root)}
	fetched := []*store.ColumnLineage{
		graphTestEdge(input, job),
		graphTestEdge(job, root),
	}

	gotNodes, gotEdges, _, err := materializeJobLineageGraph(t.Context(), nodes, edges, root, true, true,
		lineageGraphLimits{nodes: 500, edges: 10000},
		graphTestFetcher(fetched...))
	require.NoError(t, err)
	require.Len(t, gotNodes, 3)
	var inputNode *lineageGraphNode
	for _, node := range gotNodes {
		if node.guid == input {
			inputNode = node
		}
	}
	require.NotNil(t, inputNode)
	require.Equal(t, int32(-1), inputNode.distance, "the input dataset shares the job's data depth")
	require.Len(t, gotEdges, 2)
}

func TestMaterializeJobLineageRespectsTheWalkDirection(t *testing.T) {
	t.Parallel()

	const input = "test-pg-1;db;public;input"
	const output = "test-pg-1;db;public;output"
	const otherInput = "test-pg-1;db;public;other_input"
	const otherOutput = "test-pg-1;db;public;other_output"

	downstreamJob := openlineage.BuildOpenLineageTaskGUID("ns", "input.build", "MODEL")
	downstream, _, _, err := materializeJobLineageGraph(t.Context(),
		[]*lineageGraphNode{graphTestNode(input, 0), graphTestNode(downstreamJob, 1)},
		[]*store.ColumnLineage{graphTestEdge(input, downstreamJob)}, input, false, true,
		lineageGraphLimits{nodes: 500, edges: 10000},
		graphTestFetcher(
			graphTestEdge(input, downstreamJob),
			graphTestEdge(otherInput, downstreamJob),
			graphTestEdge(downstreamJob, output),
			graphTestEdge(downstreamJob, otherOutput),
		))
	require.NoError(t, err)
	require.Len(t, downstream, 4, "a TARGET-only walk adds every output but no other input")

	upstreamJob := openlineage.BuildOpenLineageTaskGUID("ns", "output.build", "MODEL")
	upstream, _, _, err := materializeJobLineageGraph(t.Context(),
		[]*lineageGraphNode{graphTestNode(output, 0), graphTestNode(upstreamJob, -1)},
		[]*store.ColumnLineage{graphTestEdge(upstreamJob, output)}, output, true, false,
		lineageGraphLimits{nodes: 500, edges: 10000},
		graphTestFetcher(
			graphTestEdge(upstreamJob, output),
			graphTestEdge(upstreamJob, otherOutput),
			graphTestEdge(input, upstreamJob),
			graphTestEdge(otherInput, upstreamJob),
		))
	require.NoError(t, err)
	require.Len(t, upstream, 4, "a SOURCE-only walk adds every input but no other output")
}

func TestMaterializeJobLineageKeepsReadOnlyRoot(t *testing.T) {
	t.Parallel()

	root := openlineage.BuildOpenLineageTaskGUID("ns", "orders.test", "TEST")
	input := "test-pg-1;db;public;orders"
	nodes := []*lineageGraphNode{graphTestNode(root, 0), graphTestNode(input, -1)}
	edges := []*store.ColumnLineage{graphTestEdge(input, root)}

	gotNodes, gotEdges, _, err := materializeJobLineageGraph(t.Context(), nodes, edges, root, true, true,
		lineageGraphLimits{nodes: 500, edges: 10000},
		graphTestFetcher(graphTestEdge(input, root)))
	require.NoError(t, err)
	require.Len(t, gotNodes, 2)
	require.Len(t, gotEdges, 1)
}
