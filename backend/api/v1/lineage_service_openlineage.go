package v1

import (
	"context"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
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

// openLineageDatasetJob is one job a dataset's runs belong to. Direction is the
// dataset's relation to the job: "input" means the job reads the dataset and is
// downstream of it; "output" means the job writes it and is upstream of it.
type openLineageDatasetJob struct {
	TaskGUID  string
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
		switch dataset.Direction {
		case store.OpenLineageDatasetDirectionInput:
			if !includeSource {
				continue
			}
			edges = append(edges, buildOpenLineageJobStoreEdge(jobGUID, dataset.GUID, dataset.MetaType, dataset.Direction))
		case store.OpenLineageDatasetDirectionOutput:
			if !includeTarget {
				continue
			}
			edges = append(edges, buildOpenLineageJobStoreEdge(jobGUID, dataset.GUID, dataset.MetaType, dataset.Direction))
		default:
			continue
		}
	}
	return edges, nil
}

// openLineageDatasetJobs finds the jobs whose runs named a dataset. It is the
// reverse lookup that lets a graph rooted at a dataset show the jobs that read
// or wrote it, just as a graph rooted at a job shows its datasets.
func (s *LineageService) openLineageDatasetJobs(ctx context.Context, datasetGUID string) ([]openLineageDatasetJob, error) {
	if datasetGUID == "" {
		return nil, nil
	}

	type jobKey struct {
		taskGUID  string
		direction string
	}
	seen := make(map[jobKey]struct{})
	add := func(taskGUID, direction string) {
		if taskGUID == "" {
			return
		}
		switch direction {
		case store.OpenLineageDatasetDirectionInput, store.OpenLineageDatasetDirectionOutput:
			seen[jobKey{taskGUID: taskGUID, direction: direction}] = struct{}{}
		default:
			return
		}
	}

	if openlineage.IsExternalGUID(datasetGUID) {
		refs, err := s.store.ListOpenLineageDatasetJobReferencesByExternalGUID(ctx, datasetGUID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to list OpenLineage jobs for dataset %q", datasetGUID))
		}
		for _, ref := range refs {
			add(ref.TaskGUID, ref.Direction)
		}
	} else {
		names := openLineageDatasetNameCandidates(datasetGUID)
		if len(names) == 0 {
			return nil, nil
		}
		refs, err := s.store.ListOpenLineageDatasetJobReferencesByNames(ctx, names)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to list OpenLineage jobs for dataset %q", datasetGUID))
		}
		resolver := openlineage.NewRequestScopedResolver(s.store)
		for _, ref := range refs {
			resolved, resolveErr := resolver.ResolveDatasetPreview(ctx, ref.Namespace, ref.Name)
			if resolveErr != nil || resolved == nil || resolved.GUID != datasetGUID {
				continue
			}
			add(ref.TaskGUID, ref.Direction)
		}
	}

	jobs := make([]openLineageDatasetJob, 0, len(seen))
	for key := range seen {
		jobs = append(jobs, openLineageDatasetJob{TaskGUID: key.taskGUID, Direction: key.direction})
	}
	slices.SortFunc(jobs, func(a, b openLineageDatasetJob) int {
		if a.TaskGUID != b.TaskGUID {
			return strings.Compare(a.TaskGUID, b.TaskGUID)
		}
		return strings.Compare(a.Direction, b.Direction)
	})
	return jobs, nil
}

// openLineageDatasetJobRelations turns the jobs that touched a dataset into the
// edges the dataset's graph draws: a job that wrote it is upstream, a job that
// read it is downstream.
func (s *LineageService) openLineageDatasetJobRelations(ctx context.Context, datasetGUID string, datasetType v1pb.MetaType) ([]*v1pb.LineageRelation, []*v1pb.LineageRelation, error) {
	jobs, err := s.openLineageDatasetJobs(ctx, datasetGUID)
	if err != nil {
		return nil, nil, err
	}
	var source, target []*v1pb.LineageRelation
	for _, job := range jobs {
		relation := buildOpenLineageJobRelation(job.TaskGUID, openLineageJobDataset{
			GUID:      datasetGUID,
			MetaType:  datasetType,
			Direction: job.Direction,
		})
		switch job.Direction {
		case store.OpenLineageDatasetDirectionOutput:
			source = append(source, relation)
		case store.OpenLineageDatasetDirectionInput:
			target = append(target, relation)
		default:
			continue
		}
	}
	return source, target, nil
}

// openLineageDatasetJobCounts reports how many distinct jobs read and wrote a
// dataset, which is what its graph node is labelled with.
func (s *LineageService) openLineageDatasetJobCounts(ctx context.Context, datasetGUID string) (*store.ColumnLineageCount, error) {
	jobs, err := s.openLineageDatasetJobs(ctx, datasetGUID)
	if err != nil {
		return nil, err
	}
	if len(jobs) == 0 {
		return nil, nil
	}
	upstream := make(map[string]struct{}, len(jobs))
	downstream := make(map[string]struct{}, len(jobs))
	for _, job := range jobs {
		switch job.Direction {
		case store.OpenLineageDatasetDirectionOutput:
			upstream[job.TaskGUID] = struct{}{}
		case store.OpenLineageDatasetDirectionInput:
			downstream[job.TaskGUID] = struct{}{}
		default:
			continue
		}
	}
	return &store.ColumnLineageCount{
		Upstream:   int32(len(upstream)),
		Downstream: int32(len(downstream)),
	}, nil
}

// openLineageDatasetJobGraphEdges converts the jobs around a dataset into graph
// edges. A job that wrote the dataset is upstream; a job that read it is
// downstream. The budget matches the stored-edge fetcher: at most budget+1 rows
// so the traversal can tell truncation from an exact fit.
func (s *LineageService) openLineageDatasetJobGraphEdges(ctx context.Context, datasetGUID string, datasetType v1pb.MetaType, includeSource, includeTarget bool, budget int) ([]*store.ColumnLineage, error) {
	if budget < 0 {
		return nil, nil
	}
	jobs, err := s.openLineageDatasetJobs(ctx, datasetGUID)
	if err != nil {
		return nil, err
	}
	probe := budget + 1
	edges := make([]*store.ColumnLineage, 0, min(probe, len(jobs)))
	for _, job := range jobs {
		if len(edges) >= probe {
			break
		}
		switch job.Direction {
		case store.OpenLineageDatasetDirectionOutput:
			if !includeSource {
				continue
			}
		case store.OpenLineageDatasetDirectionInput:
			if !includeTarget {
				continue
			}
		default:
			continue
		}
		edges = append(edges, buildOpenLineageJobStoreEdge(job.TaskGUID, datasetGUID, datasetType, job.Direction))
	}
	return edges, nil
}

// openLineageDatasetNameCandidates lists the spellings a producer may have used
// for an internal dataset. The resolver maps a spelling to the GUID; a GUID does
// not carry its namespace, so the reverse lookup narrows by these names and then
// resolves each candidate to confirm the identity.
func openLineageDatasetNameCandidates(guid string) []string {
	parts := common.SplitMetaGUID(guid)
	if len(parts) != 4 || parts[3] == "" {
		return nil
	}
	database, schema, table := parts[1], parts[2], parts[3]
	candidates := make([]string, 0, 5)
	add := func(name string) {
		if name == "" || slices.Contains(candidates, name) {
			return
		}
		candidates = append(candidates, name)
	}
	if database != "" && schema != "" {
		add(database + "." + schema + "." + table)
	}
	if schema != "" {
		add(schema + "." + table)
	}
	if database != "" {
		add(database + "." + table)
		add(database + ".." + table)
	}
	add(table)
	return candidates
}

// openLineageDatasetMetaTypeForGUID reports whether a lineage node is a dataset
// whose graph should include the jobs that touched it.
func (s *LineageService) openLineageDatasetMetaTypeForGUID(ctx context.Context, guid string) (v1pb.MetaType, bool, error) {
	if openlineage.IsExternalGUID(guid) {
		return v1pb.MetaType_EXTERNAL_DATASET, true, nil
	}
	if len(common.SplitMetaGUID(guid)) != 4 {
		return 0, false, nil
	}
	meta, err := s.getLineageMeta(ctx, guid, 0)
	if err != nil {
		return 0, false, err
	}
	metaType := v1pb.MetaType(meta.ObjectType)
	return metaType, openLineageDatasetMetaType(metaType), nil
}

func openLineageDatasetMetaType(metaType v1pb.MetaType) bool {
	switch metaType {
	case v1pb.MetaType_TABLE, v1pb.MetaType_VIEW, v1pb.MetaType_MATERIALIZED_VIEW, v1pb.MetaType_EXTERNAL_TABLE, v1pb.MetaType_EXTERNAL_DATASET:
		return true
	default:
		return false
	}
}

// buildOpenLineageJobStoreEdge is the stored form of the job↔dataset edge. The
// direction is the dataset's relation to the job: an input edge runs dataset ->
// job, an output edge runs job -> dataset.
func buildOpenLineageJobStoreEdge(jobGUID, datasetGUID string, datasetType v1pb.MetaType, datasetDirection string) *store.ColumnLineage {
	edge := &store.ColumnLineage{
		MetaGUID:     jobGUID,
		MetaType:     storepb.MetaType_OPENLINEAGE,
		RelationType: model.RelationTypeDirect,
		UpdatedAt:    time.Now(),
	}
	if datasetDirection == store.OpenLineageDatasetDirectionInput {
		edge.SourceGUID = datasetGUID
		edge.SourceType = storepb.MetaType(datasetType)
		edge.TargetGUID = jobGUID
		edge.TargetType = storepb.MetaType_OPENLINEAGE
		return edge
	}
	edge.SourceGUID = jobGUID
	edge.SourceType = storepb.MetaType_OPENLINEAGE
	edge.TargetGUID = datasetGUID
	edge.TargetType = storepb.MetaType(datasetType)
	return edge
}

// datasetLineagePage combines the synthetic job edges (placed first) with the
// stored dataset edges. The page window applies to the combined list, so an
// offset inside the job list does not skip stored rows and an offset past it
// lands in the stored rows.
func (s *LineageService) datasetLineagePage(ctx context.Context, guid string, includeSource, includeTarget bool, offset *pageOffset, jobSource, jobTarget []*v1pb.LineageRelation) (source, target []*v1pb.LineageRelation, hasMore bool, err error) {
	page := func(jobs []*v1pb.LineageRelation, find *store.FindColumnLineageMessage, direction string) ([]*v1pb.LineageRelation, bool, error) {
		jobStart := min(offset.offset, len(jobs))
		jobEnd := min(offset.offset+offset.limit, len(jobs))
		pageJobs := jobs[jobStart:jobEnd]
		remaining := offset.limit - len(pageJobs)
		storedOffset := max(0, offset.offset-len(jobs))
		probe := remaining + 1
		find.Limit = &probe
		find.Offset = &storedOffset
		lineages, err := s.store.ListColumnLineage(ctx, find)
		if err != nil {
			return nil, false, connect.NewError(connect.CodeInternal, errors.Errorf("failed to list %s lineage for %q: %v", direction, guid, err))
		}
		storedHasMore := len(lineages) > remaining
		if storedHasMore {
			lineages = lineages[:remaining]
		}
		page := make([]*v1pb.LineageRelation, 0, len(pageJobs)+len(lineages))
		page = append(page, pageJobs...)
		for _, lineage := range lineages {
			page = append(page, convertColumnLineage(lineage))
		}
		return page, jobEnd < len(jobs) || storedHasMore, nil
	}

	if includeSource {
		relations, more, err := page(jobSource, &store.FindColumnLineageMessage{TargetGUID: &guid}, "source")
		if err != nil {
			return nil, nil, false, err
		}
		source = relations
		hasMore = hasMore || more
	}
	if includeTarget {
		relations, more, err := page(jobTarget, &store.FindColumnLineageMessage{SourceGUID: &guid}, "target")
		if err != nil {
			return nil, nil, false, err
		}
		target = relations
		hasMore = hasMore || more
	}
	return source, target, hasMore, nil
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
