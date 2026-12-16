package v1

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	openlineageplugin "github.com/Ranxy/metaxisdata/backend/plugin/openlineage"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// OpenLineageService implements the OpenLineageServiceHandler for managing namespace mappings and API keys.
type OpenLineageService struct {
	v1connect.UnimplementedOpenLineageServiceHandler
	store *store.Store
}

// NewOpenLineageService creates a new OpenLineageService.
func NewOpenLineageService(s *store.Store) *OpenLineageService {
	return &OpenLineageService{store: s}
}

func (s *OpenLineageService) ListOpenLineageTasks(ctx context.Context, req *connect.Request[v1pb.ListOpenLineageTasksRequest]) (*connect.Response[v1pb.ListOpenLineageTasksResponse], error) {
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), 1000, 0)
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	find := &store.FindOpenLineageTaskMessage{
		Limit:  &limitPlusOne,
		Offset: &offset.offset,
	}
	if req.Msg.GetJobNamespace() != "" {
		jobNamespace := req.Msg.GetJobNamespace()
		find.JobNamespace = &jobNamespace
	}
	if req.Msg.GetJobName() != "" {
		jobName := req.Msg.GetJobName()
		find.JobName = &jobName
	}
	if req.Msg.GetJobType() != "" {
		jobType := req.Msg.GetJobType()
		find.JobType = &jobType
	}
	if req.Msg.GetLineageOnly() {
		lineageOnly := true
		find.LineageOnly = &lineageOnly
	}
	if search := strings.TrimSpace(req.Msg.GetSearch()); search != "" {
		find.Search = &search
	}

	list, err := s.store.ListOpenLineageTask(ctx, find)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list openlineage tasks"))
	}

	list, nextPageToken, err := paginate(list, offset)
	if err != nil {
		return nil, err
	}

	resp := &v1pb.ListOpenLineageTasksResponse{NextPageToken: nextPageToken}
	for _, task := range list {
		resp.Tasks = append(resp.Tasks, convertOpenLineageTask(task))
	}
	return connect.NewResponse(resp), nil
}

func (s *OpenLineageService) GetOpenLineageTask(ctx context.Context, req *connect.Request[v1pb.GetOpenLineageTaskRequest]) (*connect.Response[v1pb.OpenLineageTask], error) {
	guid, err := common.GetOpenLineageTaskGUID(req.Msg.GetName())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	task, err := s.store.GetOpenLineageTask(ctx, &store.FindOpenLineageTaskMessage{GUID: &guid})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get openlineage task"))
	}
	if task == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("openlineage task %q not found", req.Msg.GetName()))
	}

	result := convertOpenLineageTask(task)
	datasets, err := s.store.ListOpenLineageTaskDatasets(ctx, guid)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list openlineage task datasets"))
	}
	attachOpenLineageTaskDatasets(result, datasets)
	return connect.NewResponse(result), nil
}

// attachOpenLineageTaskDatasets fills the task detail's dataset lists from the
// references its runs stored. The lists page does not read them, so only the
// detail handler pays for the query.
func attachOpenLineageTaskDatasets(task *v1pb.OpenLineageTask, datasets []*store.OpenLineageJobDataset) {
	for _, dataset := range datasets {
		item := &v1pb.OpenLineageTaskDataset{
			Namespace: dataset.Namespace,
			Name:      dataset.Name,
			RunCount:  dataset.RunCount,
		}
		switch dataset.Direction {
		case store.OpenLineageDatasetDirectionInput:
			task.InputDatasets = append(task.InputDatasets, item)
		case store.OpenLineageDatasetDirectionOutput:
			task.OutputDatasets = append(task.OutputDatasets, item)
		default:
			continue
		}
	}
}

// attachOpenLineageRunDatasets fills the run detail's dataset lists from the
// references the run stored. The run list does not read them, so only the
// detail handler pays for the query.
func attachOpenLineageRunDatasets(run *v1pb.OpenLineageRun, datasets []*store.OpenLineageJobDataset) {
	for _, dataset := range datasets {
		item := &v1pb.OpenLineageRunDataset{
			Namespace: dataset.Namespace,
			Name:      dataset.Name,
		}
		switch dataset.Direction {
		case store.OpenLineageDatasetDirectionInput:
			run.InputDatasets = append(run.InputDatasets, item)
		case store.OpenLineageDatasetDirectionOutput:
			run.OutputDatasets = append(run.OutputDatasets, item)
		default:
			continue
		}
	}
}

func (s *OpenLineageService) ListOpenLineageRuns(ctx context.Context, req *connect.Request[v1pb.ListOpenLineageRunsRequest]) (*connect.Response[v1pb.ListOpenLineageRunsResponse], error) {
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), 1000, 0)
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	find := &store.FindOpenLineageRunMessage{
		Limit:  &limitPlusOne,
		Offset: &offset.offset,
	}
	if req.Msg.GetJobNamespace() != "" {
		jobNamespace := req.Msg.GetJobNamespace()
		find.JobNamespace = &jobNamespace
	}
	if req.Msg.GetJobName() != "" {
		jobName := req.Msg.GetJobName()
		find.JobName = &jobName
	}
	if req.Msg.GetTaskGuid() != "" {
		taskGUID := req.Msg.GetTaskGuid()
		find.TaskGUID = &taskGUID
	}
	if req.Msg.GetJobType() != "" {
		jobType := req.Msg.GetJobType()
		find.JobType = &jobType
	}
	if req.Msg.GetEventType() != "" {
		eventType := req.Msg.GetEventType()
		find.EventType = &eventType
	}
	if req.Msg.GetHasLineage() {
		hasLineage := true
		find.HasLineage = &hasLineage
	}
	if search := strings.TrimSpace(req.Msg.GetSearch()); search != "" {
		find.Search = &search
	}

	list, err := s.store.ListOpenLineageRun(ctx, find)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list openlineage runs"))
	}

	list, nextPageToken, err := paginate(list, offset)
	if err != nil {
		return nil, err
	}

	resp := &v1pb.ListOpenLineageRunsResponse{NextPageToken: nextPageToken}
	for _, run := range list {
		resp.Runs = append(resp.Runs, convertOpenLineageRun(run, false))
	}
	return connect.NewResponse(resp), nil
}

func (s *OpenLineageService) GetOpenLineageRun(ctx context.Context, req *connect.Request[v1pb.GetOpenLineageRunRequest]) (*connect.Response[v1pb.OpenLineageRun], error) {
	guid, err := common.GetOpenLineageRunGUID(req.Msg.GetName())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	run, err := s.store.GetOpenLineageRun(ctx, &store.FindOpenLineageRunMessage{GUID: &guid, IncludePayload: true})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get openlineage run"))
	}
	if run == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("openlineage run %q not found", req.Msg.GetName()))
	}

	result := convertOpenLineageRun(run, true)
	datasets, err := s.store.ListOpenLineageRunDatasets(ctx, guid)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list openlineage run datasets"))
	}
	attachOpenLineageRunDatasets(result, datasets)
	return connect.NewResponse(result), nil
}

func (s *OpenLineageService) CreateNamespaceMapping(ctx context.Context, req *connect.Request[v1pb.CreateNamespaceMappingRequest]) (*connect.Response[v1pb.NamespaceMapping], error) {
	mapping := req.Msg.GetMapping()
	if mapping.GetNamespace() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("namespace is required"))
	}
	if mapping.GetInstanceResourceId() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("instance_resource_id is required"))
	}

	result, err := s.store.CreateNamespaceMapping(ctx, &store.NamespaceMappingMessage{
		Namespace:          mapping.GetNamespace(),
		InstanceResourceID: mapping.GetInstanceResourceId(),
		DatabaseName:       mapping.GetDatabaseName(),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to create namespace mapping"))
	}

	return connect.NewResponse(convertNamespaceMapping(result)), nil
}

func (s *OpenLineageService) ListNamespaceMappings(ctx context.Context, req *connect.Request[v1pb.ListNamespaceMappingsRequest]) (*connect.Response[v1pb.ListNamespaceMappingsResponse], error) {
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), 1000, defaultSettingsPageSize)
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1
	list, err := s.store.ListNamespaceMapping(ctx, &store.FindNamespaceMappingMessage{
		Limit:  &limitPlusOne,
		Offset: &offset.offset,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list namespace mappings"))
	}
	page, nextPageToken, err := paginate(list, offset)
	if err != nil {
		return nil, err
	}

	resp := &v1pb.ListNamespaceMappingsResponse{NextPageToken: nextPageToken}
	for _, m := range page {
		resp.Mappings = append(resp.Mappings, convertNamespaceMapping(m))
	}
	return connect.NewResponse(resp), nil
}

func (s *OpenLineageService) UpdateNamespaceMapping(ctx context.Context, req *connect.Request[v1pb.UpdateNamespaceMappingRequest]) (*connect.Response[v1pb.NamespaceMapping], error) {
	mapping := req.Msg.GetMapping()
	if mapping == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("mapping is required"))
	}
	mappingID, err := common.GetNamespaceMappingID(mapping.GetName())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	updateMask := req.Msg.GetUpdateMask().GetPaths()
	for _, path := range updateMask {
		switch path {
		case "namespace", "instance_resource_id", "database_name":
		default:
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.Errorf("unsupported update_mask %q", path))
		}
	}
	result, err := s.store.UpdateNamespaceMapping(ctx, mappingID, &store.NamespaceMappingMessage{
		Namespace:          mapping.GetNamespace(),
		InstanceResourceID: mapping.GetInstanceResourceId(),
		DatabaseName:       mapping.GetDatabaseName(),
	}, updateMask)
	if err != nil {
		// Let the ErrorMappingInterceptor map the store's common.Code (e.g.
		// NotFound) instead of forcing an internal status here.
		return nil, errors.Wrap(err, "failed to update namespace mapping")
	}
	return connect.NewResponse(convertNamespaceMapping(result)), nil
}

func (s *OpenLineageService) DeleteNamespaceMapping(ctx context.Context, req *connect.Request[v1pb.DeleteNamespaceMappingRequest]) (*connect.Response[emptypb.Empty], error) {
	mappingID, err := common.GetNamespaceMappingID(req.Msg.GetName())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := s.store.DeleteNamespaceMapping(ctx, mappingID); err != nil {
		return nil, errors.Wrap(err, "failed to delete namespace mapping")
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

func (s *OpenLineageService) CreateAPIKey(ctx context.Context, req *connect.Request[v1pb.CreateAPIKeyRequest]) (*connect.Response[v1pb.CreateAPIKeyResponse], error) {
	if req.Msg.GetDescription() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("description is required"))
	}

	user, ok := GetUserFromContext(ctx)
	createdBy := ""
	if ok && user != nil {
		createdBy = user.Email
	}

	plainKey, keyMsg, err := s.store.CreateOpenLineageAPIKey(ctx, req.Msg.GetDescription(), createdBy, req.Msg.GetScopeNamespace())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to create API key"))
	}

	return connect.NewResponse(&v1pb.CreateAPIKeyResponse{
		Key:    plainKey,
		ApiKey: convertAPIKey(keyMsg),
	}), nil
}

func (s *OpenLineageService) ListAPIKeys(ctx context.Context, req *connect.Request[v1pb.ListAPIKeysRequest]) (*connect.Response[v1pb.ListAPIKeysResponse], error) {
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), 1000, defaultSettingsPageSize)
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1
	list, err := s.store.ListOpenLineageAPIKey(ctx, limitPlusOne, offset.offset)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list API keys"))
	}
	page, nextPageToken, err := paginate(list, offset)
	if err != nil {
		return nil, err
	}

	resp := &v1pb.ListAPIKeysResponse{NextPageToken: nextPageToken}
	for _, k := range page {
		resp.ApiKeys = append(resp.ApiKeys, convertAPIKey(k))
	}
	return connect.NewResponse(resp), nil
}

func (s *OpenLineageService) RevokeAPIKey(ctx context.Context, req *connect.Request[v1pb.RevokeAPIKeyRequest]) (*connect.Response[emptypb.Empty], error) {
	keyID, err := common.GetAPIKeyID(req.Msg.GetName())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := s.store.RevokeOpenLineageAPIKey(ctx, keyID); err != nil {
		return nil, errors.Wrap(err, "failed to revoke API key")
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

func convertNamespaceMapping(m *store.NamespaceMappingMessage) *v1pb.NamespaceMapping {
	return &v1pb.NamespaceMapping{
		Name:               common.FormatNamespaceMapping(m.ID),
		Namespace:          m.Namespace,
		InstanceResourceId: m.InstanceResourceID,
		DatabaseName:       m.DatabaseName,
		CreatedAt:          timestamppb.New(m.CreatedAt),
		UpdatedAt:          timestamppb.New(m.UpdatedAt),
	}
}

func convertAPIKey(k *store.OpenLineageAPIKeyMessage) *v1pb.APIKey {
	res := &v1pb.APIKey{
		Name:           common.FormatAPIKey(k.ID),
		MaskedKey:      k.MaskedKey,
		Description:    k.Description,
		CreatedBy:      k.CreatedBy,
		CreatedAt:      timestamppb.New(k.CreatedAt),
		ScopeNamespace: k.ScopeNamespace,
	}
	if k.LastUsedAt != nil {
		res.LastUsedAt = timestamppb.New(*k.LastUsedAt)
	}
	if k.RevokedAt != nil {
		res.RevokedAt = timestamppb.New(*k.RevokedAt)
	}
	return res
}

func convertOpenLineageRun(run *store.OpenLineageRunMessage, includePayload bool) *v1pb.OpenLineageRun {
	airflowLinks := openlineageplugin.AirflowLinksFromRunLogURL(run.AirflowRunLogURL)
	res := &v1pb.OpenLineageRun{
		Name:               common.FormatOpenLineageRun(run.GUID),
		Guid:               run.GUID,
		TaskGuid:           run.TaskGUID,
		RunId:              run.RunID,
		JobNamespace:       run.JobNamespace,
		JobName:            run.JobName,
		JobType:            run.JobType,
		EventType:          run.EventType,
		Producer:           run.Producer,
		Source:             run.Source,
		Integration:        run.Integration,
		ProcessingType:     run.ProcessingType,
		ParentJobNamespace: run.ParentJobNamespace,
		ParentJobName:      run.ParentJobName,
		ParentRunId:        run.ParentRunID,
		RootJobNamespace:   run.RootJobNamespace,
		RootJobName:        run.RootJobName,
		RootRunId:          run.RootRunID,
		InputCount:         run.InputCount,
		OutputCount:        run.OutputCount,
		HasLineage:         run.HasLineage,
		AirflowDagUrl:      airflowLinks.DagURL,
		AirflowRunLogUrl:   airflowLinks.RunLogURL,
		CreatedAt:          timestamppb.New(run.CreatedAt),
		UpdatedAt:          timestamppb.New(run.UpdatedAt),
	}
	if run.EventTime != nil {
		res.EventTime = timestamppb.New(*run.EventTime)
	}
	if includePayload {
		res.RawPayload = string(run.RawPayload)
	}
	return res
}

func convertOpenLineageTask(task *store.OpenLineageTaskMessage) *v1pb.OpenLineageTask {
	airflowLinks := openlineageplugin.AirflowLinksFromRunLogURL(task.LatestAirflowRunLogURL)
	res := &v1pb.OpenLineageTask{
		Name:               common.FormatOpenLineageTask(task.GUID),
		Guid:               task.GUID,
		JobNamespace:       task.JobNamespace,
		JobName:            task.JobName,
		JobType:            task.JobType,
		Integration:        task.Integration,
		ProcessingType:     task.ProcessingType,
		ParentJobNamespace: task.ParentJobNamespace,
		ParentJobName:      task.ParentJobName,
		RootJobNamespace:   task.RootJobNamespace,
		RootJobName:        task.RootJobName,
		LatestRunGuid:      task.LatestRunGUID,
		LatestRunId:        task.LatestRunID,
		LatestEventType:    task.LatestEventType,
		LatestProducer:     task.LatestProducer,
		LatestSource:       task.LatestSource,
		AirflowDagUrl:      airflowLinks.DagURL,
		RunCount:           task.RunCount,
		LineageRunCount:    task.LineageRunCount,
		CreatedAt:          timestamppb.New(task.CreatedAt),
		UpdatedAt:          timestamppb.New(task.UpdatedAt),
	}
	if task.LatestEventTime != nil {
		res.LatestEventTime = timestamppb.New(*task.LatestEventTime)
	}
	return res
}
