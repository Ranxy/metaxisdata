package v1

import (
	"context"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/plugin/openlineage"
)

// openLineageSources returns the integration label of every OpenLineage job or
// run GUID the response mentions, in GUID order. The lookup is batched so a page
// of relations costs one query instead of one request per node, and it lives in
// the lineage response because lineage access must not depend on the OpenLineage
// read permission.
func (s *LineageService) openLineageSources(ctx context.Context, relations []*v1pb.LineageRelation, nodes []*v1pb.LineageNode) ([]*v1pb.OpenLineageSourceInfo, error) {
	guids := collectOpenLineageSourceGUIDs(relations, nodes)
	if len(guids) == 0 {
		return nil, nil
	}

	integrations, err := s.store.ListOpenLineageSourceIntegrations(ctx, guids)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to load OpenLineage source integrations"))
	}
	return openLineageSourceInfos(guids, integrations), nil
}

// collectOpenLineageSourceGUIDs gathers the task and run GUIDs a lineage
// response names, either as a relation's writer or as a node endpoint. Sorted so
// the response does not depend on map iteration order.
func collectOpenLineageSourceGUIDs(relations []*v1pb.LineageRelation, nodes []*v1pb.LineageNode) []string {
	seen := make(map[string]struct{})
	add := func(guid string) {
		if openlineage.IsTaskGUID(guid) || openlineage.IsRunGUID(guid) {
			seen[guid] = struct{}{}
		}
	}
	for _, relation := range relations {
		if relation == nil {
			continue
		}
		add(relation.GetMetaGuid())
		add(relation.GetSourceGuid())
		add(relation.GetTargetGuid())
	}
	for _, node := range nodes {
		if node == nil {
			continue
		}
		add(node.GetGuid())
	}

	guids := make([]string, 0, len(seen))
	for guid := range seen {
		guids = append(guids, guid)
	}
	slices.Sort(guids)
	return guids
}

// openLineageSourceInfos pairs the requested GUIDs with the integrations the
// store returned, omitting a GUID that has no usable integration.
func openLineageSourceInfos(guids []string, integrations map[string]string) []*v1pb.OpenLineageSourceInfo {
	sources := make([]*v1pb.OpenLineageSourceInfo, 0, len(guids))
	for _, guid := range guids {
		if integration := strings.TrimSpace(integrations[guid]); integration != "" {
			sources = append(sources, &v1pb.OpenLineageSourceInfo{
				Guid:        guid,
				Integration: integration,
			})
		}
	}
	return sources
}
