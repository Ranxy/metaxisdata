package v1

import (
	"context"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/plugin/openlineage"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// openLineageJobDataset is one dataset an OpenLineage job or run touched, with
// the resolved object identity the graph draws. A job/run is not a dataset, so
// its lineage is the edges between it and the datasets its runs referenced.
type openLineageJobDataset struct {
	GUID      string
	MetaType  v1pb.MetaType
	Direction string
}

// openLineageJobRelations returns the synthetic edges that connect a job/run to
// its input (upstream) and output (downstream) datasets. The job node is the
// root the caller asked for; the datasets then expand through stored lineage.
func (s *LineageService) openLineageJobRelations(ctx context.Context, jobGUID string, includeSource, includeTarget bool) ([]*v1pb.LineageRelation, []*v1pb.LineageRelation, error) {
	datasets, err := s.openLineageJobDatasets(ctx, jobGUID)
	if err != nil {
		return nil, nil, err
	}

	var source, target []*v1pb.LineageRelation
	for _, dataset := range datasets {
		switch dataset.Direction {
		case store.OpenLineageDatasetDirectionInput:
			if includeSource {
				source = append(source, buildOpenLineageJobRelation(jobGUID, dataset))
			}
		case store.OpenLineageDatasetDirectionOutput:
			if includeTarget {
				target = append(target, buildOpenLineageJobRelation(jobGUID, dataset))
			}
		default:
			continue
		}
	}
	return source, target, nil
}

// openLineageJobCounts reports how many distinct datasets a job/run reads and
// writes, which is what the graph labels its node with.
func (s *LineageService) openLineageJobCounts(ctx context.Context, jobGUID string) (*store.ColumnLineageCount, error) {
	datasets, err := s.openLineageJobDatasets(ctx, jobGUID)
	if err != nil {
		return nil, err
	}
	return countOpenLineageJobDatasets(datasets), nil
}

// openLineageJobGraphEdges converts the job's dataset references into graph
// edges. The traversal then expands each dataset through the stored lineage, so
// a job graph is the job plus the lineage of the objects its runs touched.
func (s *LineageService) openLineageJobGraphEdges(ctx context.Context, jobGUID string, includeSource, includeTarget bool, budget int) ([]*store.ColumnLineage, error) {
	if budget < 0 {
		return nil, nil
	}
	datasets, err := s.openLineageJobDatasets(ctx, jobGUID)
	if err != nil {
		return nil, err
	}

	probe := budget + 1
	edges := make([]*store.ColumnLineage, 0, min(probe, len(datasets)))
	for _, dataset := range datasets {
		if len(edges) >= probe {
			break
		}
		edge := &store.ColumnLineage{
			MetaGUID:       jobGUID,
			MetaType:       storepb.MetaType_OPENLINEAGE,
			RelationType:   model.RelationTypeDirect,
			UpdatedAt:      time.Now(),
			SourceColumn:   "",
			TargetColumn:   "",
			Transformation: nil,
		}
		switch dataset.Direction {
		case store.OpenLineageDatasetDirectionInput:
			if !includeSource {
				continue
			}
			edge.SourceGUID = dataset.GUID
			edge.SourceType = storepb.MetaType(dataset.MetaType)
			edge.TargetGUID = jobGUID
			edge.TargetType = storepb.MetaType_OPENLINEAGE
		case store.OpenLineageDatasetDirectionOutput:
			if !includeTarget {
				continue
			}
			edge.SourceGUID = jobGUID
			edge.SourceType = storepb.MetaType_OPENLINEAGE
			edge.TargetGUID = dataset.GUID
			edge.TargetType = storepb.MetaType(dataset.MetaType)
		default:
			continue
		}
		edges = append(edges, edge)
	}
	return edges, nil
}

// openLineageJobDatasets resolves the stored dataset references of one job or
// run. A task aggregates its runs; a run shows only its own references. The
// result is deduplicated by (GUID, direction) because two spellings may resolve
// to the same metadata object.
func (s *LineageService) openLineageJobDatasets(ctx context.Context, jobGUID string) ([]openLineageJobDataset, error) {
	if !openlineage.IsJobGUID(jobGUID) {
		return nil, nil
	}

	var refs []*store.OpenLineageJobDataset
	var err error
	if openlineage.IsTaskGUID(jobGUID) {
		refs, err = s.store.ListOpenLineageTaskDatasets(ctx, jobGUID)
	} else {
		refs, err = s.store.ListOpenLineageRunDatasets(ctx, jobGUID)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to list datasets of OpenLineage job %q", jobGUID))
	}
	if len(refs) == 0 {
		return nil, nil
	}

	resolver := openlineage.NewRequestScopedResolver(s.store)
	type datasetKey struct {
		guid      string
		direction string
	}
	seen := make(map[datasetKey]struct{}, len(refs))
	internalGUIDs := make([]string, 0, len(refs))
	internalSeen := make(map[string]struct{}, len(refs))
	datasets := make([]openLineageJobDataset, 0, len(refs))
	for _, ref := range refs {
		resolved, resolveErr := resolver.ResolveDatasetPreview(ctx, ref.Namespace, ref.Name)
		dataset := openLineageJobDataset{Direction: ref.Direction}
		if resolveErr != nil || resolved == nil {
			dataset.GUID = openlineage.FormatExternalGUID(ref.Namespace, ref.Name)
			dataset.MetaType = v1pb.MetaType_EXTERNAL_DATASET
		} else {
			dataset.GUID = resolved.GUID
			dataset.MetaType = v1pb.MetaType(resolved.MetaType)
			if resolved.Internal {
				if _, ok := internalSeen[dataset.GUID]; !ok {
					internalSeen[dataset.GUID] = struct{}{}
					internalGUIDs = append(internalGUIDs, dataset.GUID)
				}
			}
		}
		key := datasetKey{guid: dataset.GUID, direction: dataset.Direction}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		datasets = append(datasets, dataset)
	}

	// The resolver names every internal dataset TABLE; the registry has the
	// actual type, which is what the graph's node badge and detail panel show.
	if len(internalGUIDs) > 0 {
		metas, err := s.store.ListMetaRegistryResourceDigest(ctx, &store.FindMetaRegistryResourceMessage{GUIDs: &internalGUIDs})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the OpenLineage job datasets"))
		}
		types := make(map[string]v1pb.MetaType, len(metas))
		for _, meta := range metas {
			types[meta.GUID] = v1pb.MetaType(meta.ObjectType)
		}
		for i := range datasets {
			if metaType, ok := types[datasets[i].GUID]; ok {
				datasets[i].MetaType = metaType
			}
		}
	}

	slices.SortFunc(datasets, func(a, b openLineageJobDataset) int {
		if a.Direction != b.Direction {
			return strings.Compare(a.Direction, b.Direction)
		}
		return strings.Compare(a.GUID, b.GUID)
	})
	return datasets, nil
}

// buildOpenLineageJobRelation makes one job-to-dataset edge. Inputs point into
// the job (upstream); outputs point out of it (downstream).
func buildOpenLineageJobRelation(jobGUID string, dataset openLineageJobDataset) *v1pb.LineageRelation {
	relation := &v1pb.LineageRelation{
		MetaGuid:     jobGUID,
		MetaType:     v1pb.MetaType_OPENLINEAGE,
		RelationType: v1pb.RelationType_DIRECT,
		UpdatedAt:    timestamppb.Now(),
	}
	if dataset.Direction == store.OpenLineageDatasetDirectionInput {
		relation.SourceGuid = dataset.GUID
		relation.SourceType = dataset.MetaType
		relation.TargetGuid = jobGUID
		relation.TargetType = v1pb.MetaType_OPENLINEAGE
		return relation
	}
	relation.SourceGuid = jobGUID
	relation.SourceType = v1pb.MetaType_OPENLINEAGE
	relation.TargetGuid = dataset.GUID
	relation.TargetType = dataset.MetaType
	return relation
}

// countOpenLineageJobDatasets counts distinct objects per direction, so a
// dataset reported under two spellings is one upstream object, not two.
func countOpenLineageJobDatasets(datasets []openLineageJobDataset) *store.ColumnLineageCount {
	inputs := make(map[string]struct{}, len(datasets))
	outputs := make(map[string]struct{}, len(datasets))
	for _, dataset := range datasets {
		switch dataset.Direction {
		case store.OpenLineageDatasetDirectionInput:
			inputs[dataset.GUID] = struct{}{}
		case store.OpenLineageDatasetDirectionOutput:
			outputs[dataset.GUID] = struct{}{}
		default:
			continue
		}
	}
	return &store.ColumnLineageCount{
		Upstream:   int32(len(inputs)),
		Downstream: int32(len(outputs)),
	}
}

// openLineageJobLineagePage applies the shared page window to the two synthetic
// lists. Both lists use the same offset, as the stored-lineage path does.
func openLineageJobLineagePage(allSource, allTarget []*v1pb.LineageRelation, offset *pageOffset) (source, target []*v1pb.LineageRelation, hasMore bool) {
	page := func(relations []*v1pb.LineageRelation) []*v1pb.LineageRelation {
		start := min(offset.offset, len(relations))
		end := min(start+offset.limit, len(relations))
		return relations[start:end]
	}
	hasMore = len(allSource) > offset.offset+offset.limit || len(allTarget) > offset.offset+offset.limit
	return page(allSource), page(allTarget), hasMore
}
