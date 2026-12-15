package v1

import (
	"context"

	"github.com/Ranxy/metaxisdata/backend/plugin/openlineage"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// jobLineageFetcher returns every edge that touches a job node, in both
// directions. A job node is a transformation between datasets, so its edges are
// needed even when the caller asked to walk only one direction.
type jobLineageFetcher func(ctx context.Context, jobGUID string, budget int) ([]*store.ColumnLineage, error)

// materializeJobLineageGraph makes job nodes transparent and removes read-only
// jobs from a dataset-rooted graph:
//
//   - A job with an output dataset is a transformation. Its direct input and
//     output datasets are drawn at the same dataset depth, so the job never
//     consumes a depth level and cannot look like a terminal node merely because
//     the graph stopped expanding one hop too early.
//   - A job without an output dataset is a check/read-only job. It is removed
//     unless it is the root, so checks do not become data-lineage endpoints.
//
// The root itself is kept even when it has no output: opening a check's own graph
// should still show the dataset it reads.
func materializeJobLineageGraph(
	ctx context.Context,
	nodes []*lineageGraphNode,
	edges []*store.ColumnLineage,
	root string,
	includeSource, includeTarget bool,
	limits lineageGraphLimits,
	fetchJob jobLineageFetcher,
) ([]*lineageGraphNode, []*store.ColumnLineage, bool, error) {
	nodeByGUID := make(map[string]*lineageGraphNode, len(nodes))
	jobNodes := make([]*lineageGraphNode, 0)
	for _, node := range nodes {
		nodeByGUID[node.guid] = node
		if openlineage.IsTaskGUID(node.guid) {
			jobNodes = append(jobNodes, node)
		}
	}
	if len(jobNodes) == 0 {
		return nodes, edges, false, nil
	}

	seenEdges := make(map[string]struct{}, len(edges))
	for _, edge := range edges {
		if key := columnLineageKey(edge); key != "" {
			seenEdges[key] = struct{}{}
		}
	}

	truncated := false
	pruned := make(map[string]struct{})
jobs:
	for _, jobNode := range jobNodes {
		jobGUID := jobNode.guid
		fetched, err := fetchJob(ctx, jobGUID, limits.edges)
		if err != nil {
			if ctx.Err() != nil {
				truncated = true
				break
			}
			return nil, nil, false, err
		}

		hasOutput := false
		for _, edge := range fetched {
			if edge.SourceGUID == jobGUID && edge.TargetGUID != jobGUID {
				hasOutput = true
				break
			}
		}
		if !hasOutput && jobGUID != root {
			pruned[jobGUID] = struct{}{}
			continue
		}

		isRoot := jobGUID == root
		for _, edge := range fetched {
			var peer string
			var peerIsDownstream bool
			switch {
			case edge.SourceGUID == jobGUID && edge.TargetGUID != jobGUID:
				peer, peerIsDownstream = edge.TargetGUID, true
			case edge.TargetGUID == jobGUID && edge.SourceGUID != jobGUID:
				peer, peerIsDownstream = edge.SourceGUID, false
			default:
				continue
			}
			if (peerIsDownstream && !includeTarget) || (!peerIsDownstream && !includeSource) {
				continue
			}

			if key := columnLineageKey(edge); key != "" {
				if _, ok := seenEdges[key]; ok {
					continue
				}
			}
			if len(edges) >= limits.edges {
				truncated = true
				break jobs
			}
			edges = append(edges, edge)
			if key := columnLineageKey(edge); key != "" {
				seenEdges[key] = struct{}{}
			}

			if _, ok := nodeByGUID[peer]; ok {
				continue
			}
			if len(nodes) >= limits.nodes {
				truncated = true
				break jobs
			}
			discovered := &lineageGraphNode{
				guid:     peer,
				distance: jobLineagePeerDistance(jobNode.distance, isRoot, peerIsDownstream),
			}
			nodes = append(nodes, discovered)
			nodeByGUID[peer] = discovered
		}
	}

	if len(pruned) == 0 {
		return nodes, edges, truncated, nil
	}
	keptNodes := make([]*lineageGraphNode, 0, len(nodes))
	for _, node := range nodes {
		if _, ok := pruned[node.guid]; !ok {
			keptNodes = append(keptNodes, node)
		}
	}
	keptEdges := make([]*store.ColumnLineage, 0, len(edges))
	for _, edge := range edges {
		if _, ok := pruned[edge.SourceGUID]; ok {
			continue
		}
		if _, ok := pruned[edge.TargetGUID]; ok {
			continue
		}
		keptEdges = append(keptEdges, edge)
	}
	return keptNodes, keptEdges, truncated, nil
}

// jobLineagePeerDistance keeps a job node from consuming a dataset level. A job
// reached downstream of the root (positive distance) shares its distance with
// its output datasets and sits one level below its inputs; a job reached
// upstream mirrors that. The root job itself behaves like any root.
func jobLineagePeerDistance(jobDistance int32, isRoot, peerIsDownstream bool) int32 {
	if isRoot {
		if peerIsDownstream {
			return 1
		}
		return -1
	}
	switch {
	case jobDistance > 0:
		if peerIsDownstream {
			return jobDistance
		}
		return jobDistance - 1
	case jobDistance < 0:
		if peerIsDownstream {
			return jobDistance + 1
		}
		return jobDistance
	default:
		if peerIsDownstream {
			return 1
		}
		return -1
	}
}
