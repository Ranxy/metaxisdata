package v1

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	clog "github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// RunQualityRules plans one execution per selected rule, queues the executions
// grouped into one batch per target and returns them as PENDING. Clients poll
// GetQualityExecution for each execution's state and outcome.
func (s *DataQualityService) RunQualityRules(ctx context.Context, req *connect.Request[v1pb.RunQualityRulesRequest]) (*connect.Response[v1pb.RunQualityRulesResponse], error) {
	workspaceID, err := s.workspaceID(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	rules, err := s.selectQualityRulesForRun(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	if len(rules) == 0 {
		return nil, connectErrorInvalid("no enabled quality rules match the selection")
	}
	for _, rule := range rules {
		if err := s.requireQualityTargetPermission(ctx, permission.DataQualityRulesRun, rule.TargetGUID); err != nil {
			return nil, err
		}
	}

	groups := groupQualityRulesForManualRun(rules)
	if len(groups) == 0 {
		return nil, connectErrorInvalid("the selected rules have no resolvable instance")
	}
	// Check the whole selection before planning any group: the split is one batch
	// per target, and failing halfway would leave the earlier targets running while
	// the request reports an error, so a retry would duplicate their executions.
	if s.executionScheduler != nil && !s.executionScheduler.HasQualityExecutionQueueRoom(len(groups)) {
		return nil, connect.NewError(connect.CodeResourceExhausted,
			errors.New("the quality runner queue is full; retry the run later"))
	}
	callerID := principalIDPointer(currentUserID(ctx))
	now := time.Now()

	response := &v1pb.RunQualityRulesResponse{}
	for _, group := range groups {
		batch, planned, err := s.planManualQualityExecutions(ctx, group, callerID, now)
		if err != nil {
			return nil, err
		}
		if s.executionScheduler != nil && !s.executionScheduler.EnqueueQualityExecutions(batch.ID, group.instance, qualityExecutionIDs(planned)) {
			for range planned {
				s.metrics.CountQualityExecutionAbandoned(metrics.QualityAbandonedQueueFull)
			}
			s.abandonQualityBatch(ctx, batch.ID, len(planned), now)
			return nil, connect.NewError(connect.CodeResourceExhausted,
				errors.New("the quality runner queue is full; retry the run later"))
		}
		ruleNames := make(map[int64]string, len(group.rules))
		for _, rule := range group.rules {
			ruleNames[rule.ID] = formatQualityRuleName(workspaceID, rule.ResourceID)
		}
		for _, execution := range planned {
			response.Executions = append(response.Executions, convertQualityExecution(workspaceID, execution, ruleNames[execution.RuleID]))
		}
	}
	return connect.NewResponse(response), nil
}

// planManualQualityExecutions creates the internal dispatch batch for one target
// and plans one PENDING execution per selected rule of that target. The batch
// carries the target identity; the executions are what the caller receives.
func (s *DataQualityService) planManualQualityExecutions(ctx context.Context, group *manualRunGroup, initiator *int32, at time.Time) (*store.QualityRunMessage, []*store.QualityExecutionMessage, error) {
	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to generate the quality batch id")
	}
	targetPath := group.targetPath
	if targetPath == nil {
		targetPath = &storepb.QualityTargetPath{}
	}
	batch, err := s.store.CreateQualityRun(ctx, &store.QualityRunMessage{
		ResourceID:         resourceID,
		InstanceResourceID: group.instance,
		TargetGUID:         group.targetGUID,
		TargetType:         group.targetType,
		TargetPath:         targetPath,
		Trigger:            storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_MANUAL,
		Status:             storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_PENDING,
		InitiatorID:        initiator,
	})
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to create the quality batch")
	}

	planned := make([]*store.QualityExecutionMessage, 0, len(group.rules))
	for _, rule := range group.rules {
		planned = append(planned, &store.QualityExecutionMessage{
			RunID:              batch.ID,
			RuleID:             rule.ID,
			RuleRevision:       rule.Revision,
			RuleEngineVersion:  dataquality.EngineVersion,
			TargetGUID:         rule.TargetGUID,
			TargetType:         rule.TargetType,
			TargetPath:         rule.TargetPath,
			InstanceResourceID: group.instance,
			Trigger:            storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_MANUAL,
			InitiatorID:        initiator,
			StartedAt:          at,
		})
	}
	if err := s.store.PlanQualityExecutions(ctx, planned); err != nil {
		for range planned {
			s.metrics.CountQualityExecutionAbandoned(metrics.QualityAbandonedPlanFailed)
		}
		s.abandonQualityBatch(ctx, batch.ID, 0, at)
		return nil, nil, errors.Wrap(err, "failed to plan the quality executions")
	}
	for range planned {
		s.metrics.CountQualityExecutionCreated(metrics.QualityTriggerManual)
	}
	return batch, planned, nil
}

// qualityExecutionIDs collects the row ids of a planned batch, for the enqueue
// call.
func qualityExecutionIDs(executions []*store.QualityExecutionMessage) []int64 {
	ids := make([]int64, 0, len(executions))
	for _, execution := range executions {
		ids = append(ids, execution.ID)
	}
	return ids
}

// abandonQualityBatch closes a batch whose executions were never planned or
// queued. It is best effort: the caller is already returning an error, and the
// stale sweep is the backstop if either write fails.
func (s *DataQualityService) abandonQualityBatch(ctx context.Context, batchID int64, planned int, at time.Time) {
	if _, err := s.store.AbandonQualityExecutions(ctx, batchID, at); err != nil {
		slog.Warn("failed to abandon the quality executions of a failed batch",
			slog.Int64("batch_id", batchID), clog.WithError(err))
	}
	counts := &storepb.QualityStatusCounts{Total: int32(planned)}
	// The batch executed nothing, so it has no rollup outcome: ABANDONED with an
	// absent outcome is the honest state (the runner uses the same for a batch
	// whose admission never succeeded).
	finishErr := s.store.FinishQualityRun(ctx, batchID,
		storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_ABANDONED,
		storepb.QualityStatus_QUALITY_STATUS_UNSPECIFIED, counts, at)
	if finishErr != nil {
		slog.Warn("failed to abandon the quality batch",
			slog.Int64("batch_id", batchID), clog.WithError(finishErr))
	}
}

// selectQualityRulesForRun resolves the request's selection to enabled rules.
func (s *DataQualityService) selectQualityRulesForRun(ctx context.Context, request *v1pb.RunQualityRulesRequest) ([]*store.QualityRuleMessage, error) {
	named := request.GetRules()
	instance := strings.TrimSpace(request.GetInstance())
	targetGUID := strings.TrimSpace(request.GetTargetGuid())
	if len(named) > 0 && (instance != "" || targetGUID != "") {
		return nil, connectErrorInvalid("rules cannot be combined with instance or target_guid")
	}
	if len(named) > qualityRuleSelectionLimit {
		return nil, connect.NewError(connect.CodeResourceExhausted,
			errors.Errorf("select at most %d rules per run, got %d", qualityRuleSelectionLimit, len(named)))
	}

	if len(named) > 0 {
		resourceIDs := make([]string, 0, len(named))
		for _, name := range named {
			_, resourceID, err := s.ruleResourceID(ctx, name)
			if err != nil {
				return nil, err
			}
			resourceIDs = append(resourceIDs, resourceID)
		}
		rules, err := s.store.ListQualityRulesByResourceIDs(ctx, resourceIDs)
		if err != nil {
			return nil, errors.Wrap(err, "failed to resolve the selected quality rules")
		}
		selected := make([]*store.QualityRuleMessage, 0, len(rules))
		for _, rule := range rules {
			if rule.State == storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED {
				selected = append(selected, rule)
			}
		}
		return selected, nil
	}

	if instance == "" && targetGUID == "" {
		return nil, connectErrorInvalid("at least one of rules, instance or target_guid is required")
	}
	find := &store.FindQualityRuleMessage{State: storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED}
	if instance != "" {
		instanceID, err := common.GetInstanceID(instance)
		if err != nil {
			return nil, connectErrorInvalid("invalid instance %q", instance)
		}
		find.Instance = instanceID
	}
	if targetGUID != "" {
		find.TargetGUID = &targetGUID
	}
	count, err := s.store.CountQualityRules(ctx, find)
	if err != nil {
		return nil, errors.Wrap(err, "failed to count the selected quality rules")
	}
	if count == 0 {
		return nil, nil
	}
	if count > qualityRuleSelectionLimit {
		return nil, connect.NewError(connect.CodeResourceExhausted,
			errors.Errorf("select at most %d rules per run, the selection matches %d", qualityRuleSelectionLimit, count))
	}
	limit := qualityRuleSelectionLimit
	find.Limit = &limit
	return s.store.ListQualityRules(ctx, find)
}

// manualRunGroup is one target's share of a manual selection: the checks to run
// and the batch identity the run will carry. A manual selection that spans
// targets becomes one batch per target, matching the one-target-per-batch model.
type manualRunGroup struct {
	instance   string
	targetGUID string
	targetType storepb.MetaType
	targetPath *storepb.QualityTargetPath
	rules      []*store.QualityRuleMessage
}

// manualTargetKey identifies one target inside a manual selection: the GUID alone
// is not unique across object types.
type manualTargetKey struct {
	guid     string
	metaType storepb.MetaType
}

// groupQualityRulesForManualRun groups the selection by instance and target. A
// rule whose GUID has no instance segment is dropped: a rule that was validated at
// save time always has one. Groups are ordered deterministically (instance, then
// target identity) and each group's rules by id, so the planned executions and the
// response are reproducible regardless of the client's selection order.
func groupQualityRulesForManualRun(rules []*store.QualityRuleMessage) []*manualRunGroup {
	byTarget := make(map[manualTargetKey]*manualRunGroup, len(rules))
	order := make([]manualTargetKey, 0, len(rules))
	for _, rule := range rules {
		instance, ok := common.GetInstanceFromGUID(rule.TargetGUID)
		if !ok {
			continue
		}
		key := manualTargetKey{guid: rule.TargetGUID, metaType: rule.TargetType}
		group, exists := byTarget[key]
		if !exists {
			group = &manualRunGroup{
				instance:   instance,
				targetGUID: rule.TargetGUID,
				targetType: rule.TargetType,
				targetPath: rule.TargetPath,
			}
			byTarget[key] = group
			order = append(order, key)
		}
		group.rules = append(group.rules, rule)
	}

	groups := make([]*manualRunGroup, 0, len(order))
	for _, key := range order {
		group := byTarget[key]
		slices.SortStableFunc(group.rules, func(left, right *store.QualityRuleMessage) int {
			return cmp.Compare(left.ID, right.ID)
		})
		groups = append(groups, group)
	}
	slices.SortFunc(groups, func(left, right *manualRunGroup) int {
		if diff := cmp.Compare(left.instance, right.instance); diff != 0 {
			return diff
		}
		if diff := cmp.Compare(left.targetGUID, right.targetGUID); diff != 0 {
			return diff
		}
		return cmp.Compare(left.targetType, right.targetType)
	})
	return groups
}

// ListQualityExecutions lists executions scoped to the caller's workspace,
// newest first.
func (s *DataQualityService) ListQualityExecutions(ctx context.Context, req *connect.Request[v1pb.ListQualityExecutionsRequest]) (*connect.Response[v1pb.ListQualityExecutionsResponse], error) {
	workspaceID, err := s.workspaceID(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	offset, err := parseLimitAndOffset(&pageSize{
		token:        req.Msg.GetPageToken(),
		limit:        int(req.Msg.GetPageSize()),
		maximum:      qualityListMaximum,
		defaultLimit: qualityDefaultPageSize,
	})
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	find := &store.FindQualityExecutionMessage{Limit: &limitPlusOne, Offset: &offset.offset}
	if err := s.applyQualityExecutionListFilters(ctx, find, req.Msg); err != nil {
		return nil, err
	}
	scopeFilter, err := s.qualityListScopeFilter(ctx, permission.DataQualityExecutionsList)
	if err != nil {
		return nil, err
	}
	if scopeFilter != nil {
		if len(scopeFilter) == 0 {
			return connect.NewResponse(&v1pb.ListQualityExecutionsResponse{}), nil
		}
		find.Scopes = scopeFilter
	}
	executions, err := s.store.ListQualityExecutions(ctx, find)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality executions")
	}
	executions, nextPageToken, err := paginate(executions, offset)
	if err != nil {
		return nil, err
	}
	ruleNames, err := s.qualityRuleNames(ctx, workspaceID, qualityExecutionRuleIDs(executions))
	if err != nil {
		return nil, err
	}

	response := &v1pb.ListQualityExecutionsResponse{NextPageToken: nextPageToken}
	for _, execution := range executions {
		response.QualityExecutions = append(response.QualityExecutions,
			convertQualityExecution(workspaceID, execution, ruleNames[execution.RuleID]))
	}
	return connect.NewResponse(response), nil
}

// applyQualityExecutionListFilters maps the request filters onto the store
// filter. The rule filter names another resource, so it is resolved here; every
// other filter is a direct mapping.
func (s *DataQualityService) applyQualityExecutionListFilters(ctx context.Context, find *store.FindQualityExecutionMessage, request *v1pb.ListQualityExecutionsRequest) error {
	switch state := storepb.QualityExecutionState(request.GetState()); state {
	case storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_UNSPECIFIED:
	case storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_PENDING,
		storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_RUNNING,
		storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED,
		storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_ABANDONED:
		find.States = []storepb.QualityExecutionState{state}
	default:
		return connectErrorInvalid("unknown quality execution state %d", state)
	}

	switch outcome := storepb.QualityStatus(request.GetOutcome()); outcome {
	case storepb.QualityStatus_QUALITY_STATUS_UNSPECIFIED:
	case storepb.QualityStatus_QUALITY_STATUS_PASS,
		storepb.QualityStatus_QUALITY_STATUS_WARN,
		storepb.QualityStatus_QUALITY_STATUS_FAIL,
		storepb.QualityStatus_QUALITY_STATUS_ERROR,
		storepb.QualityStatus_QUALITY_STATUS_SKIPPED,
		storepb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED:
		find.Statuses = []storepb.QualityStatus{outcome}
	default:
		return connectErrorInvalid("unknown quality status %d", outcome)
	}

	if trigger := storepb.QualityExecutionTrigger(request.GetTrigger()); trigger != storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_UNSPECIFIED {
		switch trigger {
		case storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_MANUAL,
			storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_SCHEDULED:
			find.Trigger = &trigger
		default:
			return connectErrorInvalid("unknown quality execution trigger %d", trigger)
		}
	}
	if ruleName := strings.TrimSpace(request.GetRule()); ruleName != "" {
		_, ruleResourceID, err := s.ruleResourceID(ctx, ruleName)
		if err != nil {
			return err
		}
		rule, err := s.fetchQualityRule(ctx, ruleResourceID)
		if err != nil {
			return err
		}
		find.RuleID = &rule.ID
	}
	if guid := strings.TrimSpace(request.GetTargetGuid()); guid != "" {
		find.TargetGUID = &guid
	}
	if runName := strings.TrimSpace(request.GetRun()); runName != "" {
		_, runID, err := parseQualityRunID(runName)
		if err != nil {
			return err
		}
		find.RunID = &runID
	}
	if instance := strings.TrimSpace(request.GetInstance()); instance != "" {
		instanceID, err := common.GetInstanceID(instance)
		if err != nil {
			return connectErrorInvalid("invalid instance %q", instance)
		}
		find.InstanceResourceID = &instanceID
	}
	if initiator := strings.TrimSpace(request.GetInitiator()); initiator != "" {
		id, err := common.GetUserID(initiator)
		if err != nil {
			return connectErrorInvalid("invalid initiator %q", initiator)
		}
		principalID := int32(id)
		find.InitiatorID = &principalID
	}
	if request.GetStartTime() != nil {
		startAt := request.GetStartTime().AsTime()
		find.StartAt = &startAt
	}
	if request.GetEndTime() != nil {
		endAt := request.GetEndTime().AsTime()
		find.EndAt = &endAt
	}
	return nil
}

// GetQualityExecution reads one execution.
func (s *DataQualityService) GetQualityExecution(ctx context.Context, req *connect.Request[v1pb.GetQualityExecutionRequest]) (*connect.Response[v1pb.QualityExecution], error) {
	workspaceID, executionID, err := s.executionResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	execution, err := s.fetchQualityExecution(ctx, executionID)
	if err != nil {
		return nil, err
	}
	ruleNames, err := s.qualityRuleNames(ctx, workspaceID, []int64{execution.RuleID})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(convertQualityExecution(workspaceID, execution, ruleNames[execution.RuleID])), nil
}

// qualityExecutionRuleIDs collects the distinct rule ids of the given executions.
func qualityExecutionRuleIDs(executions []*store.QualityExecutionMessage) []int64 {
	ruleIDs := make([]int64, 0, len(executions))
	for _, execution := range executions {
		ruleIDs = append(ruleIDs, execution.RuleID)
	}
	return dedupeInt64(ruleIDs)
}

// latestQualityExecutions returns each rule's newest terminal execution keyed by
// rule id.
func (s *DataQualityService) latestQualityExecutions(ctx context.Context, rules []*store.QualityRuleMessage) (map[int64]*store.QualityExecutionMessage, error) {
	ruleIDs := make([]int64, 0, len(rules))
	for _, rule := range rules {
		ruleIDs = append(ruleIDs, rule.ID)
	}
	latest, err := s.store.ListLatestQualityExecutions(ctx, ruleIDs)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the rules' latest executions")
	}
	return latest, nil
}

// targetSchemaChanges reports, per rule id, whether the target's current
// structure differs from the snapshot taken when the rule was saved. A rule
// without a snapshot is absent from the map; a target without a fingerprint
// reports false rather than a change.
func (s *DataQualityService) targetSchemaChanges(ctx context.Context, rules []*store.QualityRuleMessage) (map[int64]bool, error) {
	changed := make(map[int64]bool, len(rules))
	snapshots := make(map[int64][]byte, len(rules))
	keys := make([]store.MetaGUIDKey, 0, len(rules))
	index := make(map[store.MetaGUIDKey][]int64, len(rules))
	for _, rule := range rules {
		if len(rule.TargetMetaHash) == 0 {
			continue
		}
		key := store.MetaGUIDKey{GUID: rule.TargetGUID, ObjectType: rule.TargetType}
		if _, ok := index[key]; !ok {
			keys = append(keys, key)
		}
		index[key] = append(index[key], rule.ID)
		snapshots[rule.ID] = rule.TargetMetaHash
	}
	if len(keys) == 0 {
		return changed, nil
	}
	signals, err := s.store.ListMetaRegistrySchemaSignals(ctx, keys)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the targets' current schema signals")
	}
	for key, ruleIDs := range index {
		signal, ok := signals[key]
		if !ok {
			continue
		}
		for _, ruleID := range ruleIDs {
			changed[ruleID] = qualitySchemaChangedSince(snapshots[ruleID], signal)
		}
	}
	return changed, nil
}

// qualitySchemaChangedSince reports whether a rule's saved structure snapshot is
// stale against the target's current signal. The legacy branch accepts the DDL
// hash as a match: a rule saved before structure fingerprints existed stored that
// hash, and on upgrade it must not read as a change. qualityTargetSchemaChangedSQL
// in the store implements the same predicate for the directory aggregate.
func qualitySchemaChangedSince(snapshot []byte, signal store.MetaRegistrySchemaSignal) bool {
	if len(snapshot) == 0 || len(signal.Fingerprint) == 0 {
		return false
	}
	if bytes.Equal(snapshot, signal.Fingerprint) {
		return false
	}
	return len(signal.LegacyDDLHash) == 0 || !bytes.Equal(snapshot, signal.LegacyDDLHash)
}

// targetOrphanReasons reports, per rule id, why the rule's target can no longer
// be resolved. It mirrors the conditions the runner's dataquality.ResolveTarget
// discovers before executing a rule: the registry row is gone, the instance was
// deleted or lost its metadata, or the database row is gone or hidden.
//
// A rule list is batched: one query for the page's registry rows, one for its
// instances, and one small cached lookup per distinct target database. A healthy
// rule is absent from the map.
func (s *DataQualityService) targetOrphanReasons(ctx context.Context, rules []*store.QualityRuleMessage) (map[int64]string, error) {
	reasons := make(map[int64]string, len(rules))
	if len(rules) == 0 {
		return reasons, nil
	}

	guids := make([]string, 0, len(rules))
	seenGUID := make(map[string]struct{}, len(rules))
	instanceIDs := make([]string, 0, len(rules))
	seenInstance := make(map[string]struct{}, len(rules))
	databaseNames := make(map[string]map[string]struct{}, len(rules))
	for _, rule := range rules {
		if _, ok := seenGUID[rule.TargetGUID]; !ok {
			seenGUID[rule.TargetGUID] = struct{}{}
			guids = append(guids, rule.TargetGUID)
		}
		instanceID := ruleTargetInstanceID(rule)
		if instanceID == "" {
			continue
		}
		if _, ok := seenInstance[instanceID]; !ok {
			seenInstance[instanceID] = struct{}{}
			instanceIDs = append(instanceIDs, instanceID)
		}
		databaseName := ruleTargetDatabaseName(rule)
		if databaseName == "" {
			continue
		}
		if databaseNames[instanceID] == nil {
			databaseNames[instanceID] = make(map[string]struct{})
		}
		databaseNames[instanceID][databaseName] = struct{}{}
	}

	resources, err := s.store.ListMetaRegistry(ctx, &store.FindMetaRegistryResourceMessage{GUIDs: &guids})
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the rules' targets")
	}
	registered := make(map[store.MetaGUIDKey]struct{}, len(resources))
	for _, resource := range resources {
		registered[resource.GUIDKey()] = struct{}{}
	}

	instances, err := s.store.ListInstances(ctx, &store.FindInstanceMessage{ResourceIDs: &instanceIDs, ShowDeleted: true})
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the rules' target instances")
	}
	type instanceState struct {
		deleted     bool
		hasMetadata bool
	}
	instanceStates := make(map[string]instanceState, len(instances))
	for _, instance := range instances {
		instanceStates[instance.ResourceID] = instanceState{
			deleted:     instance.Deleted,
			hasMetadata: instance.Metadata != nil,
		}
	}
	liveDatabases := make(map[string]map[string]bool, len(databaseNames))
	for instanceID, names := range databaseNames {
		state, ok := instanceStates[instanceID]
		if !ok || state.deleted || !state.hasMetadata {
			continue
		}
		byName := make(map[string]bool, len(names))
		for databaseName := range names {
			database, err := s.store.GetDatabase(ctx, &store.FindDatabaseMessage{
				InstanceID:   &instanceID,
				DatabaseName: &databaseName,
				ShowDeleted:  true,
			})
			if err != nil {
				return nil, errors.Wrap(err, "failed to read the rules' target databases")
			}
			// A missing row and a soft-deleted row are both unresolved.
			byName[databaseName] = database != nil && !database.Deleted
		}
		liveDatabases[instanceID] = byName
	}

	for _, rule := range rules {
		key := store.MetaGUIDKey{GUID: rule.TargetGUID, ObjectType: rule.TargetType}
		_, isRegistered := registered[key]
		instanceID := ruleTargetInstanceID(rule)
		state, instanceFound := instanceStates[instanceID]
		databaseLive := true
		if databaseName := ruleTargetDatabaseName(rule); databaseName != "" {
			if live, ok := liveDatabases[instanceID][databaseName]; ok {
				databaseLive = live
			}
		}
		reason := targetOrphanReason(rule, isRegistered, instanceFound, state.deleted, state.hasMetadata, databaseLive)
		if reason != "" {
			reasons[rule.ID] = reason
		}
	}
	return reasons, nil
}

// targetOrphanReason applies the resolution conditions to one rule. instanceFound
// is false when the instance row is missing; databaseLive is only consulted when
// the rule names a database.
func targetOrphanReason(rule *store.QualityRuleMessage, registered, instanceFound, instanceDeleted, instanceHasMetadata, databaseLive bool) string {
	if !registered {
		return fmt.Sprintf("the target %q is no longer in the metadata registry", rule.TargetGUID)
	}
	instanceID := ruleTargetInstanceID(rule)
	if instanceID == "" {
		return ""
	}
	if !instanceFound || instanceDeleted {
		return fmt.Sprintf("the target's instance %q is gone", instanceID)
	}
	if !instanceHasMetadata {
		return fmt.Sprintf("the target's instance %q has no metadata", instanceID)
	}
	databaseName := ruleTargetDatabaseName(rule)
	if databaseName == "" {
		return ""
	}
	if !databaseLive {
		return fmt.Sprintf("the target's database %q is gone or hidden", databaseName)
	}
	return ""
}

// ruleTargetInstanceID returns the instance segment of a rule's target, taking it
// from the saved path snapshot when present and from the GUID otherwise.
func ruleTargetInstanceID(rule *store.QualityRuleMessage) string {
	if rule == nil {
		return ""
	}
	if instance := rule.TargetPath.GetInstance(); instance != "" {
		return instance
	}
	segments := common.SplitMetaGUID(rule.TargetGUID)
	if len(segments) < 1 {
		return ""
	}
	return segments[0]
}

// ruleTargetDatabaseName returns the database segment of a rule's target, taking
// it from the saved path snapshot when present and from the GUID otherwise.
func ruleTargetDatabaseName(rule *store.QualityRuleMessage) string {
	if rule == nil {
		return ""
	}
	if database := rule.TargetPath.GetDatabase(); database != "" {
		return database
	}
	segments := common.SplitMetaGUID(rule.TargetGUID)
	if len(segments) < 2 {
		return ""
	}
	return segments[1]
}

// targetSchemaHash returns the fingerprint of the target's current structure, to
// be stored beside a rule as the shape it was authored against. It is empty when
// the target has no fingerprint yet (a database the syncer has not reached since
// the fingerprint table landed), which leaves the rule without a snapshot: the
// schema-changed signal then stays quiet instead of claiming a change.
func (s *DataQualityService) targetSchemaHash(ctx context.Context, target dataquality.ResolvedTarget) ([]byte, error) {
	key := store.MetaGUIDKey{GUID: target.GUID, ObjectType: target.MetaType}
	fingerprints, err := s.store.ListMetaRegistrySchemaFingerprints(ctx, []store.MetaGUIDKey{key})
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the target's schema fingerprint")
	}
	return fingerprints[key], nil
}
