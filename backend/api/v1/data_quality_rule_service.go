package v1

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/Ranxy/metaxisdata/backend/common"
	clog "github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/common/schedule"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dbfactory"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
	"github.com/Ranxy/metaxisdata/backend/store"
	"github.com/Ranxy/metaxisdata/backend/utils"
)

// ListQualityRules lists rules scoped to the caller's workspace.
func (s *DataQualityService) ListQualityRules(ctx context.Context, req *connect.Request[v1pb.ListQualityRulesRequest]) (*connect.Response[v1pb.ListQualityRulesResponse], error) {
	workspaceID, err := s.workspaceID(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), qualityListMaximum, qualityDefaultPageSize)
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	find := &store.FindQualityRuleMessage{Limit: &limitPlusOne, Offset: &offset.offset}
	if err := applyQualityRuleListFilters(find, req.Msg); err != nil {
		return nil, err
	}
	scopeFilter, err := s.qualityListScopeFilter(ctx, permission.DataQualityRulesList)
	if err != nil {
		return nil, err
	}
	if scopeFilter != nil {
		if len(scopeFilter) == 0 {
			return connect.NewResponse(&v1pb.ListQualityRulesResponse{}), nil
		}
		find.Scopes = scopeFilter
	}
	rules, err := s.store.ListQualityRules(ctx, find)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality rules")
	}
	rules, nextPageToken, err := paginate(rules, offset)
	if err != nil {
		return nil, err
	}

	converted, err := s.enrichQualityRules(ctx, workspaceID, rules)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1pb.ListQualityRulesResponse{
		QualityRules:  converted,
		NextPageToken: nextPageToken,
	}), nil
}

// applyQualityRuleListFilters maps the request filters onto the store filter.
func applyQualityRuleListFilters(find *store.FindQualityRuleMessage, request *v1pb.ListQualityRulesRequest) error {
	// The four path filters are GUID prefixes: the instance is the first GUID
	// segment, so an "instances/{instance}" resource name is accepted too.
	if instance := strings.TrimSpace(request.GetInstance()); instance != "" {
		find.Instance = qualityInstanceSegment(instance)
	}
	find.Database = strings.TrimSpace(request.GetDatabase())
	find.Schema = strings.TrimSpace(request.GetSchema())
	find.TablePrefix = strings.TrimSpace(request.GetTable())

	if guid := strings.TrimSpace(request.GetTargetGuid()); guid != "" {
		find.TargetGUID = &guid
	}
	find.Dimension = storepb.QualityDimension(request.GetDimension())
	find.RuleType = storepb.QualityRuleType(request.GetRuleType())
	find.Severity = storepb.QualitySeverity(request.GetSeverity())

	find.State = storepb.QualityRuleState(request.GetState())
	if find.State == storepb.QualityRuleState_QUALITY_RULE_STATE_ARCHIVED {
		// Archiving is a soft delete: an archived rule is readable only when the
		// caller asks for that state explicitly.
		find.IncludeArchived = true
		find.IncludeDeleted = true
	}
	owner := strings.TrimSpace(request.GetOwner())
	if owner != "" && request.GetOwnerUnassigned() {
		return connectErrorInvalid("owner and owner_unassigned cannot be combined")
	}
	if owner != "" {
		id, err := common.GetUserID(owner)
		if err != nil {
			return connectErrorInvalid("invalid owner %q", owner)
		}
		principalID := int32(id)
		find.OwnerID = &principalID
	}
	find.OwnerUnassigned = request.GetOwnerUnassigned()
	if search := strings.TrimSpace(request.GetSearch()); search != "" {
		find.Search = &search
	}
	return nil
}

// GetQualityRule reads one rule with its newest result summary.
func (s *DataQualityService) GetQualityRule(ctx context.Context, req *connect.Request[v1pb.GetQualityRuleRequest]) (*connect.Response[v1pb.QualityRule], error) {
	workspaceID, resourceID, err := s.ruleResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	rule, err := s.fetchQualityRule(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if err := s.requireQualityRuleRead(ctx, rule.TargetGUID); err != nil {
		return nil, err
	}
	converted, err := s.enrichQualityRule(ctx, workspaceID, rule)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(converted), nil
}

// enrichQualityRule fills the read-only projections of one rule: whether its
// target's schema changed, whether the target no longer resolves, and a summary
// of its newest execution.
func (s *DataQualityService) enrichQualityRule(ctx context.Context, workspaceID string, rule *store.QualityRuleMessage) (*v1pb.QualityRule, error) {
	converted, err := s.enrichQualityRules(ctx, workspaceID, []*store.QualityRuleMessage{rule})
	if err != nil {
		return nil, err
	}
	return converted[0], nil
}

// enrichQualityRules converts many rules and fills their read-only fields in
// three batch reads, so a list or a batch update stays a fixed number of queries
// rather than a few per rule.
func (s *DataQualityService) enrichQualityRules(ctx context.Context, workspaceID string, rules []*store.QualityRuleMessage) ([]*v1pb.QualityRule, error) {
	converted := make([]*v1pb.QualityRule, len(rules))
	for i, rule := range rules {
		converted[i] = convertQualityRule(workspaceID, rule)
	}
	latest, err := s.latestQualityExecutions(ctx, rules)
	if err != nil {
		return nil, err
	}
	schemaChanged, err := s.targetSchemaChanges(ctx, rules)
	if err != nil {
		return nil, err
	}
	orphaned, err := s.targetOrphanReasons(ctx, rules)
	if err != nil {
		return nil, err
	}
	viewer, err := s.qualityRuleViewerPermissions(ctx, rules)
	if err != nil {
		return nil, err
	}
	for i, rule := range rules {
		if execution := latest[rule.ID]; execution != nil {
			converted[i].LastResult = convertQualityExecutionSummary(workspaceID, execution)
		}
		converted[i].TargetSchemaChanged = schemaChanged[rule.ID]
		converted[i].OrphanedReason = orphaned[rule.ID]
		converted[i].ViewerPermissions = viewer[rule.ID]
	}
	return converted, nil
}

// CreateQualityRule validates, compiles and stores a rule.
func (s *DataQualityService) CreateQualityRule(ctx context.Context, req *connect.Request[v1pb.CreateQualityRuleRequest]) (*connect.Response[v1pb.QualityRule], error) {
	workspaceID, err := s.workspaceID(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	targetGUID, err := s.qualityRuleTarget(ctx, req.Msg.GetSuggestion(), req.Msg.GetRule())
	if err != nil {
		return nil, err
	}
	if err := s.requireQualityTargetPermission(ctx, permission.DataQualityRulesCreate, targetGUID); err != nil {
		return nil, err
	}
	created, suggestion, err := s.createQualityRuleFromRequest(ctx, workspaceID, req.Msg.GetRule(), req.Msg.GetSuggestion())
	if err != nil {
		return nil, err
	}
	s.resolveProposalAskForSuggestion(ctx, suggestion)
	return connect.NewResponse(created), nil
}

// createQualityRuleFromRequest implements the one create path. When suggestion
// names a pending rule draft, the draft supplies the target and is accepted once
// the rule exists; a request target that disagrees with the draft is refused.
func (s *DataQualityService) createQualityRuleFromRequest(ctx context.Context, workspaceID string, rule *v1pb.QualityRule, suggestionName string) (*v1pb.QualityRule, *store.QualitySuggestionMessage, error) {
	if rule == nil {
		return nil, nil, connectErrorInvalid("the rule is required")
	}
	if strings.TrimSpace(rule.GetTitle()) == "" {
		return nil, nil, connectErrorInvalid("title is required")
	}
	ruleType := storepb.QualityRuleType(rule.GetRuleType())
	// The dimension is a property of the rule type. A client that leaves it unset
	// (the automatic adoption path, a script, a new caller) gets the type's default
	// instead of a server-side validation failure; an explicit choice wins.
	dimension := storepb.QualityDimension(rule.GetDimension())
	if dimension == storepb.QualityDimension_QUALITY_DIMENSION_UNSPECIFIED {
		if derived, ok := dataquality.DimensionForRuleType(ruleType); ok {
			dimension = derived
		}
	}

	var suggestion *store.QualitySuggestionMessage
	if name := strings.TrimSpace(suggestionName); name != "" {
		loaded, err := s.pendingRuleDraftSuggestion(ctx, name)
		if err != nil {
			return nil, nil, err
		}
		suggestion = loaded
	}
	if err := validateRuleTargetAgainstSuggestion(rule.GetTarget(), suggestion); err != nil {
		return nil, nil, err
	}

	settings, settingsErr := dataquality.LoadSettings(ctx, s.store)
	if settingsErr != nil {
		return nil, nil, errLoadQualitySettings(settingsErr)
	}
	// Scheduling belongs to the target. The workspace default seeds the target's
	// schedule the first time the target gets a rule; an existing target keeps its
	// cadence and the new check joins the next run.
	targetSchedule, err := schedule.Parse(settings.DefaultScheduleInterval, "", "", settings.TimeZone)
	if err != nil {
		return nil, nil, connectErrorInvalid("%v", err)
	}
	frequencyTier, err := qualityFrequencyTierFromV1(rule.GetFrequencyTier())
	if err != nil {
		return nil, nil, err
	}
	config := convertQualityRuleConfigFromV1(rule.GetConfig())
	target := ruleTargetForSuggestion(rule, suggestion)
	if target == nil {
		return nil, nil, connectErrorInvalid("target is required")
	}
	// Every create path — the API, a batch item and the agent adoption path that
	// the caller cannot reach directly — passes this boundary.
	if err := s.requireQualityRuleDefinitionScope(ctx, permission.DataQualityRulesCreate, ruleType, config); err != nil {
		return nil, nil, err
	}
	validated, _, err := s.validateRuleInput(ctx, workspaceID, ruleType,
		strings.TrimSpace(target.GetMetaGuid()), storepb.MetaType(target.GetMetaType()), config)
	if err != nil {
		return nil, nil, err
	}
	if err := requireReadOnlySourceForNewRule(ruleType, validated); err != nil {
		return nil, nil, err
	}
	// The editor previews before it saves, but a batch item, a script and the
	// agent's adoption path never do. A rule that stores without a dry run can only
	// fail on its first scheduled execution, which costs a cycle and — for an
	// adopted rule — the person who has to read the failure.
	if err := s.probeSavedQualityRule(ctx, ruleType, validated); err != nil {
		return nil, nil, err
	}
	if err := requireReferenceConnectionBudget(validated); err != nil {
		return nil, nil, err
	}
	if err := s.checkQualityRuleLimits(ctx, validated.Target); err != nil {
		return nil, nil, err
	}
	schemaHash, err := s.targetSchemaHash(ctx, validated.Target)
	if err != nil {
		return nil, nil, err
	}
	ownerID, err := qualityOwnerID(rule.GetOwner())
	if err != nil {
		return nil, nil, connectErrorInvalid("%v", err)
	}

	resourceID, err := common.RandomString(12)
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to generate the quality rule id")
	}
	callerID := principalIDPointer(currentUserID(ctx))
	// Claim the draft before writing the rule. The decision's PENDING→ACCEPTED
	// guard is the idempotency key for "create a rule from this draft": two
	// concurrent creates cannot both pass it, so at most one rule is written. If the
	// rule write fails, the claim is rolled back below.
	if suggestion != nil {
		claimed, err := s.store.DecideQualitySuggestion(ctx, suggestion.ResourceID,
			storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED,
			int32(currentUserID(ctx)), "", time.Now())
		if err != nil {
			if common.ErrorCode(err) == common.Conflict {
				return nil, nil, connect.NewError(connect.CodeAborted, err)
			}
			return nil, nil, errors.Wrap(err, "failed to accept the quality suggestion a rule is created from")
		}
		suggestion = claimed
	}
	ruleState := storepb.QualityRuleState(rule.GetState())
	if ruleState == storepb.QualityRuleState_QUALITY_RULE_STATE_UNSPECIFIED {
		ruleState = storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED
	}
	enforcement, err := qualityEnforcementFromV1(rule.GetEnforcement())
	if err != nil {
		return nil, nil, err
	}
	created, err := s.store.CreateQualityRule(ctx, &store.QualityRuleMessage{
		ResourceID:     resourceID,
		Title:          rule.GetTitle(),
		Description:    rule.GetDescription(),
		Dimension:      dimension,
		RuleType:       storepb.QualityRuleType(rule.GetRuleType()),
		TargetGUID:     validated.Target.GUID,
		TargetType:     validated.Target.MetaType,
		TargetPath:     validated.Target.Path,
		TargetMetaHash: schemaHash,
		Config:         config,
		Severity:       storepb.QualitySeverity(rule.GetSeverity()),
		Enforcement:    enforcement,
		State:          ruleState,
		FrequencyTier:  frequencyTier,
		OwnerID:        ownerID,
		Tags:           append([]string(nil), rule.GetTags()...),
		MuteUntil:      protoTimeOrNil(rule.GetMuteUntil()),
		CreatedBy:      callerID,
		UpdatedBy:      callerID,
	}, targetSchedule)
	if err != nil {
		// The rule was not written, so the claim must not stand: put the draft back
		// in the queue for a retry. Best effort, like the decision itself.
		if suggestion != nil {
			// The request context may be the reason the write failed (client gone), so
			// the rollback runs detached with its own short deadline.
			rollbackCtx, cancelRollback := context.WithTimeout(context.WithoutCancel(ctx), qualitySuggestionRollbackTimeout)
			_, reopenErr := s.store.ReopenQualitySuggestion(rollbackCtx, suggestion.ResourceID)
			cancelRollback()
			if reopenErr != nil {
				slog.Warn("failed to reopen the quality suggestion a failed rule creation had claimed",
					slog.String("suggestion", suggestion.ResourceID),
					slog.Any("error", reopenErr))
			}
		}
		return nil, nil, errors.Wrap(err, "failed to create the quality rule")
	}
	// A saved rule is the fact; any pending proposal with the same identity is now
	// stale. Closing it here keeps the review queue consistent with the rule list
	// even when the rule was written by hand rather than from the draft.
	s.supersedeMatchingRuleDrafts(ctx, created)
	return convertQualityRule(workspaceID, created), suggestion, nil
}

// supersedeMatchingRuleDrafts closes pending rule-draft proposals that the saved
// rule now covers. The write is best effort: the rule is already durable, and a
// stale proposal is a queue blemish, not a correctness problem.
func (s *DataQualityService) supersedeMatchingRuleDrafts(ctx context.Context, rule *store.QualityRuleMessage) {
	if rule == nil {
		return
	}
	signature := dataquality.RuleSignature(rule.RuleType, rule.Config)
	affected, supersedeErr := s.store.SupersedePendingQualitySuggestions(ctx, rule.TargetGUID, rule.TargetType,
		[]string{signature}, "a saved rule with the same identity exists", nil, time.Now())
	if supersedeErr != nil {
		slog.Warn("failed to close a pending rule draft covered by a saved rule",
			slog.String("rule", rule.ResourceID),
			slog.String("signature", signature),
			slog.Any("error", supersedeErr))
		return
	}
	// The supersede is not scoped to this agent: it can close another agent's draft
	// for the same identity, so that agent's proposal item must close too when its
	// queue is now empty.
	for _, proposingAgentID := range affected {
		if proposingAgentID <= 0 {
			continue
		}
		s.resolveProposalAskIfDrained(ctx, agentTargetKey{agentID: proposingAgentID, targetGUID: rule.TargetGUID})
	}
}

// pendingRuleDraftSuggestion loads the rule draft a rule is created from and
// proves it is still undecided: a decided draft is a conflict, not a second
// accept.
func (s *DataQualityService) pendingRuleDraftSuggestion(ctx context.Context, name string) (*store.QualitySuggestionMessage, error) {
	_, resourceID, err := s.qualitySuggestionResourceID(ctx, name)
	if err != nil {
		return nil, err
	}
	suggestion, err := s.fetchQualitySuggestion(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if suggestion.Kind != storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT {
		return nil, connectErrorInvalid("quality suggestion %q is not a rule draft", resourceID)
	}
	if suggestion.Status != storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING {
		return nil, connect.NewError(connect.CodeAborted,
			errors.Errorf("quality suggestion %q is already decided", resourceID))
	}
	return suggestion, nil
}

// ruleTargetForSuggestion returns the identity a new rule is created for: the
// draft's target when the rule comes from a suggestion, else the request's. A
// draft can only become the rule it was written for.
func ruleTargetForSuggestion(rule *v1pb.QualityRule, suggestion *store.QualitySuggestionMessage) *v1pb.QualityTarget {
	if suggestion == nil {
		return rule.GetTarget()
	}
	return &v1pb.QualityTarget{
		MetaGuid: suggestion.TargetGUID,
		MetaType: v1pb.MetaType(suggestion.TargetType),
	}
}

// validateRuleTargetAgainstSuggestion refuses a create-from-suggestion whose
// request target names a different table. The draft's target is authoritative, so
// the editor cannot silently accept a draft while creating its rule elsewhere
// after the reader changed the target. An unset or empty request target is
// allowed: the server fills it from the suggestion.
func validateRuleTargetAgainstSuggestion(target *v1pb.QualityTarget, suggestion *store.QualitySuggestionMessage) error {
	if suggestion == nil || target == nil || strings.TrimSpace(target.GetMetaGuid()) == "" {
		return nil
	}
	if strings.TrimSpace(target.GetMetaGuid()) != suggestion.TargetGUID {
		return connectErrorInvalid("the rule target must match the suggestion's target")
	}
	if target.GetMetaType() != v1pb.MetaType_UNSPECIFIED &&
		storepb.MetaType(target.GetMetaType()) != suggestion.TargetType {
		return connectErrorInvalid("the rule target must match the suggestion's target")
	}
	return nil
}

// UpdateQualityRule applies the update mask to one rule, revalidating and probing
// the definition when the mask changes it.
func (s *DataQualityService) UpdateQualityRule(ctx context.Context, req *connect.Request[v1pb.UpdateQualityRuleRequest]) (*connect.Response[v1pb.QualityRule], error) {
	workspaceID, updated, err := s.applyQualityRuleUpdate(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	converted, err := s.enrichQualityRule(ctx, workspaceID, updated)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(converted), nil
}

// applyQualityRuleUpdate validates and stores one update, returning the stored row
// together with its workspace. It stops before the read-model enrichment, so a
// batch can enrich every updated rule in one pass instead of once per item.
func (s *DataQualityService) applyQualityRuleUpdate(ctx context.Context, msg *v1pb.UpdateQualityRuleRequest) (string, *store.QualityRuleMessage, error) {
	if msg == nil || msg.GetRule() == nil {
		return "", nil, connectErrorInvalid("the rule is required")
	}
	workspaceID, resourceID, err := s.ruleResourceID(ctx, msg.GetRule().GetName())
	if err != nil {
		return "", nil, err
	}
	current, err := s.fetchQualityRule(ctx, resourceID)
	if err != nil {
		return "", nil, err
	}
	if err := s.requireQualityTargetPermission(ctx, permission.DataQualityRulesUpdate, current.TargetGUID); err != nil {
		return "", nil, err
	}
	update, err := parseQualityRuleUpdate(msg.GetRule(), msg.GetUpdateMask().GetPaths())
	if err != nil {
		return "", nil, err
	}
	if update.TargetMoved {
		movedTo := ""
		if update.Patch.TargetGUID != nil {
			movedTo = *update.Patch.TargetGUID
		}
		if err := s.requireQualityTargetPermission(ctx, permission.DataQualityRulesUpdate, movedTo); err != nil {
			return "", nil, err
		}
	}
	if msg.GetRule().GetRevision() != 0 {
		expected := msg.GetRule().GetRevision()
		update.Patch.ExpectedRevision = &expected
	}
	update.Patch.UpdatedBy = principalIDPointer(currentUserID(ctx))

	validated, err := s.revalidateQualityRuleDefinition(ctx, workspaceID, update, current)
	if err != nil {
		return "", nil, err
	}
	if update.DefinitionChanged {
		ruleType, _, _, config := mergedQualityRuleDefinition(current, update.Patch)
		if err := s.requireQualityRuleDefinitionScope(ctx, permission.DataQualityRulesUpdate, ruleType, config); err != nil {
			return "", nil, err
		}
		// A definition edit proves the merged rule can run before it is stored, just
		// like a create: a statement that parses but fails at execution would
		// otherwise save and fail only on its next scheduled run.
		if err := s.probeSavedQualityRule(ctx, ruleType, validated); err != nil {
			return "", nil, err
		}
	}

	updated, err := s.store.UpdateQualityRule(ctx, resourceID, update.Patch)
	if err != nil {
		// A lost optimistic-concurrency race is Aborted for the client, not the
		// AlreadyExists the shared code mapping would produce for a Conflict.
		if common.ErrorCode(err) == common.Conflict {
			return "", nil, connect.NewError(connect.CodeAborted, err)
		}
		return "", nil, errors.Wrap(err, "failed to update the quality rule")
	}
	if err := s.syncQualityTargetScheduleAfterRuleUpdate(ctx, update, current, updated); err != nil {
		return "", nil, err
	}
	return workspaceID, updated, nil
}

// validateRuleInput is the save/preview pipeline plus the one API-side step it
// needs: a schema_drift rule created without an expected-column snapshot gets the
// target's current columns. Resolution therefore happens before validation, and
// the filled snapshot is included in what the store receives. It reports whether
// it filled the snapshot, so an update can persist a config it did not receive.
//
// The target's contract filter is part of the compiled statement, so validation
// loads it too: a save or a dry run must compile exactly what the runner will run.
func (s *DataQualityService) validateRuleInput(ctx context.Context, workspaceID string, ruleType storepb.QualityRuleType, guid string, metaType storepb.MetaType, config *storepb.QualityRuleConfig) (*dataquality.ValidatedRule, bool, error) {
	filled := false
	// A standard-code rule may reference a workspace code table. Resolve and
	// canonicalize the reference before validation so a saved rule always carries a
	// name the delete path can find.
	if err := s.resolveQualityCodeTableReference(ctx, workspaceID, config); err != nil {
		return nil, false, err
	}
	if ruleType == storepb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT && config != nil {
		resolution, err := dataquality.ResolveTarget(ctx, s.store, guid, metaType)
		if err != nil {
			return nil, false, err
		}
		filled = fillSchemaDriftSnapshot(config, resolution.Target.Columns)
	}
	var contractFilter *storepb.QualityFilter
	if contract, err := s.store.GetQualityContract(ctx, guid, metaType); err != nil {
		return nil, filled, err
	} else if contract != nil {
		contractFilter = contract.Settings.GetFilter()
	}
	settings, err := dataquality.LoadSettings(ctx, s.store)
	if err != nil {
		return nil, filled, err
	}
	variables := dataquality.NewTimeVariables(time.Now(), settings.TimeZoneLocation())
	validated, err := dataquality.ValidateRule(ctx, s.store, ruleType, guid, metaType, config, nil, contractFilter, variables)
	if err != nil {
		return nil, filled, err
	}
	// A reconciliation names its reference by identity; the display path is a
	// snapshot of where that reference lived. A caller that left it out (an API
	// client) or sent a stale one gets the resolved path written back, so the editor
	// and the execution detail show the same place. It is display metadata only:
	// validation never reads it back.
	if normalizeReconciliationReferencePath(config, validated) {
		filled = true
	}
	return validated, filled, nil
}

// normalizeReconciliationReferencePath replaces a reconciliation's display path with
// the resolved reference's, and reports whether it changed.
func normalizeReconciliationReferencePath(config *storepb.QualityRuleConfig, validated *dataquality.ValidatedRule) bool {
	cross := config.GetCrossTable()
	if cross == nil || cross.GetReference() == nil || validated == nil || validated.Reference == nil ||
		validated.Reference.Resolution == nil {
		return false
	}
	resolved := validated.Reference.Resolution.Target.Path
	if sameQualityTargetPath(cross.GetReference().GetPath(), resolved) {
		return false
	}
	cross.GetReference().Path = resolved
	return true
}

// sameQualityTargetPath compares two display path snapshots.
func sameQualityTargetPath(a, b *storepb.QualityTargetPath) bool {
	return a.GetInstance() == b.GetInstance() && a.GetDatabase() == b.GetDatabase() &&
		a.GetSchema() == b.GetSchema() && a.GetObject() == b.GetObject() && a.GetColumn() == b.GetColumn()
}

// checkQualityRuleLimits refuses a create that would exceed the workspace's or
// the target table's rule budget, and refuses a query rule whose instance has no
// read-only data source: such a rule could only ever record ERROR at runtime.
func (s *DataQualityService) checkQualityRuleLimits(ctx context.Context, target dataquality.ResolvedTarget) error {
	workspaceRules, err := s.store.CountQualityRules(ctx, &store.FindQualityRuleMessage{})
	if err != nil {
		return err
	}
	if workspaceRules >= qualityRuleWorkspaceLimit {
		return connect.NewError(connect.CodeResourceExhausted,
			errors.Errorf("a workspace allows at most %d quality rules", qualityRuleWorkspaceLimit))
	}
	targetGUID := target.GUID
	tableRules, err := s.store.CountQualityRules(ctx, &store.FindQualityRuleMessage{TargetGUID: &targetGUID})
	if err != nil {
		return err
	}
	if tableRules >= qualityRuleTableLimit {
		return connect.NewError(connect.CodeResourceExhausted,
			errors.Errorf("a table allows at most %d quality rules", qualityRuleTableLimit))
	}
	return nil
}

// requireReadOnlySourceForNewRule rejects a query rule whose instance has no
// READ_ONLY data source, and the same for a reconciliation's reference instance.
// The rule is validated here rather than left to fail at runtime, because the
// failure is a configuration mistake, not a data problem. The reference is checked
// whenever the rule has one, even when it shares the target's connection: a
// reference instance without a read-only source could not serve the rule if the
// registry moved it there.
func requireReadOnlySourceForNewRule(ruleType storepb.QualityRuleType, validated *dataquality.ValidatedRule) error {
	if dataquality.IsMetadataRule(ruleType) {
		return nil
	}
	if validated == nil || validated.Resolution == nil || validated.Resolution.Instance == nil {
		return connectErrorInvalid("the rule target has no instance")
	}
	if err := requireReadOnlySource(validated.Resolution.Instance, "the rule target"); err != nil {
		return err
	}
	reference := validated.Reference
	if reference == nil {
		return nil
	}
	if reference.Resolution == nil || reference.Resolution.Instance == nil {
		return connectErrorInvalid("the reconciliation's reference target has no instance")
	}
	return requireReadOnlySource(reference.Resolution.Instance, "the reconciliation's reference instance")
}

// probeSavedQualityRule proves a rule that is about to be stored can run, on both a
// create and a definition-changing update. It differs from PreviewQualityRule in
// one way: a saturated connection budget skips the probe and logs it, because
// contention on the instance is not a defect in the author's rule. A metadata rule
// compiles to no statement and skips the probe entirely.
func (s *DataQualityService) probeSavedQualityRule(ctx context.Context, ruleType storepb.QualityRuleType, validated *dataquality.ValidatedRule) error {
	if s.dbFactory == nil || !dryRunNeedsProbe(ruleType) || validated == nil {
		return nil
	}
	if err := s.probeQualityRule(ctx, validated); err != nil {
		var connectErr *connect.Error
		if errors.As(err, &connectErr) && connectErr.Code() == connect.CodeResourceExhausted {
			slog.Warn("skipped the save-time dry run: the instance connection budget is saturated",
				slog.String("target", validated.Target.GUID))
			return nil
		}
		return err
	}
	return nil
}

// requireReadOnlySource refuses an instance with no READ_ONLY data source, naming
// the role it plays in the rule so the message points at the right instance
// settings page.
func requireReadOnlySource(instance *store.InstanceMessage, role string) error {
	if utils.DataSourceFromInstanceWithType(instance, storepb.DataSourceType_READ_ONLY) == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.Errorf(
			"%s %q has no READ_ONLY data source; add one before creating a rule that queries it", role, instance.ResourceID))
	}
	return nil
}

// requireReferenceConnectionBudget refuses a reconciliation whose reference needs a
// second connection on the target's own instance when that instance cannot provide
// one. A batch holds one of the instance's connections for its whole query phase, so
// with a ceiling of one the reference side could never open a session and every
// execution would be skipped forever - a rule that can never run must not be saved.
func requireReferenceConnectionBudget(validated *dataquality.ValidatedRule) error {
	if validated == nil || validated.Resolution == nil || validated.Reference == nil {
		return nil
	}
	reference := validated.Reference
	if !reference.Separate || reference.Resolution == nil || reference.Resolution.Instance == nil {
		return nil
	}
	targetInstance := validated.Resolution.Instance
	if targetInstance == nil || targetInstance.ResourceID != reference.Resolution.Instance.ResourceID {
		// Another instance has its own connection budget.
		return nil
	}
	limit := qualityInstanceConnectionLimit(targetInstance)
	if limit >= 2 {
		return nil
	}
	return connect.NewError(connect.CodeFailedPrecondition, errors.Errorf(
		"instance %q allows %d connection(s); this reconciliation reads its reference table over a second connection on the same instance, so it needs at least 2. Raise the instance's maximum connections, or point the reference at a table in the target's own database",
		targetInstance.ResourceID, limit))
}

// qualityInstanceConnectionLimit reads an instance's connection ceiling, with the
// deployment default when it does not set one.
func qualityInstanceConnectionLimit(instance *store.InstanceMessage) int {
	maximumConnections := int(instance.Metadata.GetMaximumConnections())
	if maximumConnections <= 0 {
		maximumConnections = common.DefaultInstanceMaximumConnections
	}
	return maximumConnections
}

// revalidateQualityRuleDefinition runs the save pipeline on the merged definition
// when the mask changes it, returns the validated rule for the save-time probe,
// and refreshes the target snapshot the store keeps beside it.
func (s *DataQualityService) revalidateQualityRuleDefinition(ctx context.Context, workspaceID string, update *qualityRuleUpdate, current *store.QualityRuleMessage) (*dataquality.ValidatedRule, error) {
	if !update.DefinitionChanged {
		return nil, nil
	}
	ruleType, guid, metaType, config := mergedQualityRuleDefinition(current, update.Patch)
	validated, filledSnapshot, err := s.validateRuleInput(ctx, workspaceID, ruleType, guid, metaType, config)
	if err != nil {
		return nil, err
	}
	if err := requireReferenceConnectionBudget(validated); err != nil {
		return nil, err
	}
	if update.TargetMoved {
		if err := requireReadOnlySourceForNewRule(ruleType, validated); err != nil {
			return nil, err
		}
	}
	if filledSnapshot {
		// The snapshot was filled here rather than sent by the caller, so it has
		// to be part of the patch or the store would keep the empty config.
		update.Patch.Config = config
	}
	schemaHash, err := s.targetSchemaHash(ctx, validated.Target)
	if err != nil {
		return nil, err
	}
	targetPath := validated.Target.Path
	update.Patch.TargetGUID = &validated.Target.GUID
	update.Patch.TargetType = &validated.Target.MetaType
	update.Patch.TargetPath = targetPath
	update.Patch.TargetMetaHash = &schemaHash
	return validated, nil
}

// syncQualityTargetScheduleAfterRuleUpdate reconciles the target schedule with a
// rule edit: pausing the target's last enabled check clears its next run, and
// enabling the first check schedules the target one occurrence out — one interval,
// or the next cron occurrence — instead of firing immediately. Moving a rule
// between targets reconciles both the new and the old target, because each now
// owns a different set of checks.
func (s *DataQualityService) syncQualityTargetScheduleAfterRuleUpdate(ctx context.Context, update *qualityRuleUpdate, current, updated *store.QualityRuleMessage) error {
	now := time.Now().UTC()
	if update.TargetMoved {
		settings, err := dataquality.LoadSettings(ctx, s.store)
		if err != nil {
			return errLoadQualitySettings(err)
		}
		// A moved rule seeds the new target's schedule the way a new rule does: with
		// the workspace default. An existing schedule keeps its own cadence.
		targetSchedule := schedule.Spec{Interval: settings.DefaultScheduleInterval}
		if _, err := s.store.EnsureQualityTargetSchedule(ctx, updated.TargetGUID, updated.TargetType, targetSchedule, now); err != nil {
			return err
		}
		if err := s.store.SyncQualityTargetSchedule(ctx, updated.TargetGUID, updated.TargetType, now); err != nil {
			return err
		}
	}
	if update.StateChanged || update.TargetMoved {
		if err := s.store.SyncQualityTargetSchedule(ctx, current.TargetGUID, current.TargetType, now); err != nil {
			return err
		}
	}
	return nil
}

// DeleteQualityRule archives a rule; history behind it stays readable. Archiving
// the target's last enabled check clears the target's next run, so it stops
// being a scheduling unit until a check is enabled again.
func (s *DataQualityService) DeleteQualityRule(ctx context.Context, req *connect.Request[v1pb.DeleteQualityRuleRequest]) (*connect.Response[emptypb.Empty], error) {
	_, resourceID, err := s.ruleResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	current, err := s.fetchQualityRule(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if err := s.requireQualityTargetPermission(ctx, permission.DataQualityRulesDelete, current.TargetGUID); err != nil {
		return nil, err
	}
	archived, err := s.store.ArchiveQualityRule(ctx, resourceID, int32(currentUserID(ctx)))
	if err != nil {
		return nil, errors.Wrap(err, "failed to archive the quality rule")
	}
	if err := s.store.SyncQualityTargetSchedule(ctx, archived.TargetGUID, archived.TargetType, time.Now().UTC()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

// PreviewQualityRule validates, compiles and probes a rule without saving it.
func (s *DataQualityService) PreviewQualityRule(ctx context.Context, req *connect.Request[v1pb.PreviewQualityRuleRequest]) (*connect.Response[v1pb.PreviewQualityRuleResponse], error) {
	workspaceID, err := s.workspaceID(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	rule := req.Msg.GetRule()
	if rule == nil {
		return nil, connectErrorInvalid("the rule is required")
	}
	target := rule.GetTarget()
	if target == nil {
		return nil, connectErrorInvalid("target is required")
	}
	if err := s.requireQualityTargetPermission(ctx, permission.DataQualityRulesRun, strings.TrimSpace(target.GetMetaGuid())); err != nil {
		return nil, err
	}
	config := convertQualityRuleConfigFromV1(rule.GetConfig())
	ruleType := storepb.QualityRuleType(rule.GetRuleType())
	// The dry run compiles and probes a definition the caller supplies, so the
	// scoped-author boundary applies here too: a grant must not preview a custom
	// SQL statement or a reference the authoring path would refuse.
	if err := s.requireQualityRuleDefinitionScope(ctx, permission.DataQualityRulesRun, ruleType, config); err != nil {
		return nil, err
	}
	validated, _, err := s.validateRuleInput(ctx, workspaceID, ruleType,
		strings.TrimSpace(target.GetMetaGuid()), storepb.MetaType(target.GetMetaType()), config)
	if err != nil {
		return nil, err
	}
	// A metadata rule compiles to no SQL and observes the registry, so a dry run
	// must not open the target's data source at all: it only resolves the target
	// and validates the config.
	if dryRunNeedsProbe(ruleType) {
		if err := s.probeQualityRule(ctx, validated); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(previewQualityRuleResponse(config, validated)), nil
}

// previewQualityRuleResponse renders what the editor shows after a successful
// dry run: the SQL, the bound filter values and the target columns it reads. A
// reconciliation whose reference needs its own connection compiles to a second
// statement, which is reported separately; when both sides share the target's
// connection the rule's single statement already reads them.
func previewQualityRuleResponse(config *storepb.QualityRuleConfig, validated *dataquality.ValidatedRule) *v1pb.PreviewQualityRuleResponse {
	response := &v1pb.PreviewQualityRuleResponse{
		CompiledSql:       validated.Compiled.SQL,
		ReferencedColumns: qualityRuleReferencedColumns(config),
		Parameters:        formatQueryParameters(validated.Compiled.Args),
	}
	if reference := validated.Reference; reference != nil && reference.Separate {
		response.ReferenceSql = reference.Compiled.SQL
		response.ReferenceParameters = formatQueryParameters(reference.Compiled.Args)
	}
	return response
}

// dryRunNeedsProbe reports whether PreviewQualityRule must probe the target's
// data source. Metadata rules compile to no SQL, so they skip the probe.
func dryRunNeedsProbe(ruleType storepb.QualityRuleType) bool {
	return !dataquality.IsMetadataRule(ruleType)
}

// qualityRuleProbeQuery returns the statement the target-side dry run should
// execute. A sample rule probes without its locator columns so a column-level grant
// that omits a key column does not block saving or preview.
func qualityRuleProbeQuery(validated *dataquality.ValidatedRule) dataquality.CompiledQuery {
	if validated == nil {
		return dataquality.CompiledQuery{}
	}
	if validated.ProbeCompiled != nil {
		return *validated.ProbeCompiled
	}
	return validated.Compiled
}

// qualityRuleProbeSQL wraps the target-side probe statement in the engine's LIMIT 0.
func qualityRuleProbeSQL(validated *dataquality.ValidatedRule) string {
	if validated == nil {
		return ""
	}
	return dataquality.ProbeStatement(validated.Target.Engine, qualityRuleProbeQuery(validated))
}

// qualityRuleReferenceProbeSQL wraps a reconciliation's reference-side statement
// in the reference engine's LIMIT 0 probe. It is empty when the reference shares
// the target's connection, because then there is no second statement.
func qualityRuleReferenceProbeSQL(validated *dataquality.ValidatedRule) string {
	if validated == nil {
		return ""
	}
	reference := validated.Reference
	if reference == nil || !reference.Separate {
		return ""
	}
	return dataquality.ProbeStatement(reference.Resolution.Target.Engine, reference.Compiled)
}

// probeQualityRule runs the compiled statement wrapped in a LIMIT 0 probe against
// the target's READ_ONLY data source and, when a reconciliation's reference side
// needs its own connection, the reference-side statement against the reference
// instance's. It proves syntax and permission on both engines without scanning
// either table. The probes run one after the other, so the request never holds two
// connection leases at once.
func (s *DataQualityService) probeQualityRule(ctx context.Context, validated *dataquality.ValidatedRule) error {
	if s.dbFactory == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("a database factory is required to probe a rule"))
	}
	if err := s.probeQualityStatement(ctx, validated, false); err != nil {
		return err
	}
	reference := validated.Reference
	if reference == nil || !reference.Separate {
		return nil
	}
	return s.probeQualityStatement(ctx, validated, true)
}

// probeQualityStatement proves one side of a rule is executable over its own
// READ_ONLY data source. reference selects the reconciliation's reference side;
// the target side is the rule's compiled statement.
func (s *DataQualityService) probeQualityStatement(ctx context.Context, validated *dataquality.ValidatedRule, reference bool) error {
	resolution := validated.Resolution
	compiled := qualityRuleProbeQuery(validated)
	probeSQL := qualityRuleProbeSQL(validated)
	side := "target"
	if reference {
		resolution = validated.Reference.Resolution
		compiled = validated.Reference.Compiled
		probeSQL = qualityRuleReferenceProbeSQL(validated)
		side = "reference"
	}
	connection, err := s.acquireQualityConnection(ctx, resolution.Instance, "the dry run", qualityPreviewConnectionWait)
	if err != nil {
		return err
	}
	defer connection()
	driver, err := s.dbFactory.GetReadOnlyDatabaseDriver(ctx, resolution.Instance, resolution.Database)
	if err != nil {
		if errors.Is(err, dbfactory.ErrNoReadOnlyDataSource) {
			return connect.NewError(connect.CodeFailedPrecondition, errors.Wrapf(err,
				"add a READ_ONLY data source to the %s instance before previewing a rule", side))
		}
		return connect.NewError(connect.CodeFailedPrecondition,
			errors.Wrapf(err, "failed to open the %s's read-only data source", side))
	}
	defer func() {
		if closeErr := driver.Close(ctx); closeErr != nil {
			slog.Warn("failed to close the read-only data source", clog.WithError(closeErr))
		}
	}()

	queryer, ok := driver.(db.ReadOnlyQueryer)
	if !ok {
		return connect.NewError(connect.CodeFailedPrecondition,
			errors.Errorf("engine %s does not support read-only queries", resolution.Target.Engine))
	}
	_, probeErr := queryer.QueryReadOnly(ctx, probeSQL, compiled.Args, db.QueryOptions{
		MaxRows: 1,
		Timeout: qualityPreviewProbeTimeout,
		Purpose: metrics.QueryPurposeDryRunProbe,
		Metrics: s.metrics,
	})
	if probeErr != nil {
		if reference {
			return qualityReferenceProbeError(probeErr, compiled)
		}
		return qualityProbeError(probeErr, validated)
	}
	return nil
}

// qualityProbeError maps a failed dry run. A connection, credential or
// permission failure is a misconfigured data source rather than an invalid rule,
// so it becomes FailedPrecondition; anything the query itself caused stays
// InvalidArgument.
//
// The message carries the compiled statement and its bound values: a dry-run
// failure is usually a parameter problem, and the sanitized class alone ("the
// query failed") leaves the author with nothing to fix. The statement is the
// user's own rule, so echoing it leaks nothing they did not write; the values are
// truncated.
func qualityProbeError(err error, validated *dataquality.ValidatedRule) error {
	var compiled dataquality.CompiledQuery
	if validated != nil {
		compiled = qualityRuleProbeQuery(validated)
	}
	return qualityProbeFailure(err, compiled, "target")
}

// qualityReferenceProbeError is qualityProbeError for a reconciliation's
// reference-side statement: the message names the reference's data source and
// quotes the reference statement, not the rule's.
func qualityReferenceProbeError(err error, compiled dataquality.CompiledQuery) error {
	return qualityProbeFailure(err, compiled, "reference")
}

// qualityProbeFailure maps a failed dry run of one statement. side names the data
// source it ran against, so a two-statement reconciliation can report which half
// failed.
func qualityProbeFailure(err error, compiled dataquality.CompiledQuery, side string) error {
	code, message := dataquality.ClassifyError(err)
	detail := qualityProbeErrorDetail(compiled)
	switch code {
	case dataquality.ErrCodeAuth, dataquality.ErrCodePermission, dataquality.ErrCodeConnection,
		dataquality.ErrCodeTimeout, dataquality.ErrCodeLimitExceeded, dataquality.ErrCodeNoReadOnly:
		return connect.NewError(connect.CodeFailedPrecondition,
			errors.Errorf("the dry run could not reach the %s data source: %s%s", side, message, detail))
	default:
		return connect.NewError(connect.CodeInvalidArgument,
			errors.Errorf("the %s's compiled query failed the dry run: %s%s", side, message, detail))
	}
}

// qualityProbeErrorDetail renders the compiled statement and its parameters for a
// dry-run error, bounded so a long custom statement cannot make the message
// unusable.
func qualityProbeErrorDetail(compiled dataquality.CompiledQuery) string {
	statement := truncateForError(strings.TrimSpace(compiled.SQL), 2048)
	parameters := make([]string, 0, len(compiled.Args))
	for _, argument := range compiled.Args {
		parameters = append(parameters, truncateForError(formatQueryParameter(argument), 128))
	}
	if statement == "" {
		return ""
	}
	return fmt.Sprintf(" (compiled SQL: %s; parameters: [%s])", statement, strings.Join(parameters, ", "))
}

// truncateForError bounds a fragment carried by an error message.
func truncateForError(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "…"
}
