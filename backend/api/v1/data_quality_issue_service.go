package v1

import (
	"context"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// issueResourceID parses an issue name and proves its workspace.
func (s *DataQualityService) issueResourceID(ctx context.Context, name string) (string, string, error) {
	workspace, resourceID, err := parseQualityIssueName(name)
	if err != nil {
		return "", "", connectErrorInvalid("%v", err)
	}
	if err := s.validateResourceWorkspace(ctx, workspace); err != nil {
		return "", "", err
	}
	return workspace, resourceID, nil
}

// fetchQualityIssue reads one issue by its public resource id.
func (s *DataQualityService) fetchQualityIssue(ctx context.Context, resourceID string) (*store.QualityIssueMessage, error) {
	issue, err := s.store.GetQualityIssue(ctx, &store.FindQualityIssueMessage{ResourceID: &resourceID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the quality issue")
	}
	if issue == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("quality issue %q not found", resourceID))
	}
	return issue, nil
}

// ListQualityIssues lists the durable problems behind rule failures, newest first.
func (s *DataQualityService) ListQualityIssues(ctx context.Context, req *connect.Request[v1pb.ListQualityIssuesRequest]) (*connect.Response[v1pb.ListQualityIssuesResponse], error) {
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

	find := &store.FindQualityIssueMessage{Limit: &limitPlusOne, Offset: &offset.offset}
	if err := applyQualityIssueListFilters(find, req.Msg); err != nil {
		return nil, err
	}
	if ruleName := strings.TrimSpace(req.Msg.GetRule()); ruleName != "" {
		_, ruleResourceID, err := s.ruleResourceID(ctx, ruleName)
		if err != nil {
			return nil, err
		}
		rule, err := s.fetchQualityRule(ctx, ruleResourceID)
		if err != nil {
			return nil, err
		}
		find.RuleID = &rule.ID
	}
	if owner := strings.TrimSpace(req.Msg.GetOwner()); owner != "" {
		ruleIDs, err := s.qualityRuleIDsOfOwner(ctx, owner)
		if err != nil {
			return nil, err
		}
		if len(ruleIDs) == 0 {
			// The owner has no rules, so the owner filter cannot match an issue.
			// Setting an empty RuleIDs would drop the predicate and widen the list.
			return connect.NewResponse(&v1pb.ListQualityIssuesResponse{}), nil
		}
		find.RuleIDs = ruleIDs
	}

	scopeFilter, err := s.qualityListScopeFilter(ctx, permission.DataQualityIssuesList)
	if err != nil {
		return nil, err
	}
	if scopeFilter != nil {
		if len(scopeFilter) == 0 {
			return connect.NewResponse(&v1pb.ListQualityIssuesResponse{}), nil
		}
		find.Scopes = scopeFilter
	}
	issues, err := s.store.ListQualityIssues(ctx, find)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality issues")
	}
	issues, nextPageToken, err := paginate(issues, offset)
	if err != nil {
		return nil, err
	}
	ruleNames, err := s.qualityRuleNames(ctx, workspaceID, qualityIssueRuleIDs(issues))
	if err != nil {
		return nil, err
	}

	response := &v1pb.ListQualityIssuesResponse{NextPageToken: nextPageToken}
	for _, issue := range issues {
		response.QualityIssues = append(response.QualityIssues,
			convertQualityIssue(workspaceID, issue, ruleNames[issue.RuleID]))
	}
	return connect.NewResponse(response), nil
}

// applyQualityIssueListFilters maps the filters that need no store read. The rule
// and owner filters are resolved by the caller because they name other resources.
func applyQualityIssueListFilters(find *store.FindQualityIssueMessage, request *v1pb.ListQualityIssuesRequest) error {
	status := storepb.QualityIssueStatus(request.GetStatus())
	switch status {
	case storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_UNSPECIFIED:
	case storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN,
		storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_ACKNOWLEDGED,
		storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_RESOLVED:
		find.Statuses = []storepb.QualityIssueStatus{status}
	default:
		return connectErrorInvalid("unknown quality issue status %d", status)
	}

	severity := storepb.QualitySeverity(request.GetSeverity())
	switch severity {
	case storepb.QualitySeverity_QUALITY_SEVERITY_UNSPECIFIED:
	case storepb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		storepb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		storepb.QualitySeverity_QUALITY_SEVERITY_CRITICAL:
		find.Severities = []storepb.QualitySeverity{severity}
	default:
		return connectErrorInvalid("unknown quality severity %d", severity)
	}

	if guid := strings.TrimSpace(request.GetTargetGuid()); guid != "" {
		find.TargetGUID = &guid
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

// qualityRuleIDsOfOwner resolves the rules owned by a principal; ownership is not
// stored on the issue, so the owner filter is an issue filter by rule ids.
func (s *DataQualityService) qualityRuleIDsOfOwner(ctx context.Context, owner string) ([]int64, error) {
	id, err := common.GetUserID(owner)
	if err != nil {
		return nil, connectErrorInvalid("invalid owner %q", owner)
	}
	principalID := int32(id)
	rules, err := s.store.ListQualityRules(ctx, &store.FindQualityRuleMessage{OwnerID: &principalID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the owner's quality rules")
	}
	ruleIDs := make([]int64, 0, len(rules))
	for _, rule := range rules {
		ruleIDs = append(ruleIDs, rule.ID)
	}
	return ruleIDs, nil
}

// qualityIssueRuleIDs collects the distinct rule ids of the given issues.
func qualityIssueRuleIDs(issues []*store.QualityIssueMessage) []int64 {
	ruleIDs := make([]int64, 0, len(issues))
	for _, issue := range issues {
		ruleIDs = append(ruleIDs, issue.RuleID)
	}
	return dedupeInt64(ruleIDs)
}

// GetQualityIssue reads one issue.
func (s *DataQualityService) GetQualityIssue(ctx context.Context, req *connect.Request[v1pb.GetQualityIssueRequest]) (*connect.Response[v1pb.QualityIssue], error) {
	workspaceID, resourceID, err := s.issueResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	issue, err := s.fetchQualityIssue(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	converted, err := s.convertIssueWithNames(ctx, workspaceID, issue)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(converted), nil
}

// convertIssueWithNames resolves one issue's rule name and converts it.
func (s *DataQualityService) convertIssueWithNames(ctx context.Context, workspaceID string, issue *store.QualityIssueMessage) (*v1pb.QualityIssue, error) {
	ruleNames, err := s.qualityRuleNames(ctx, workspaceID, qualityIssueRuleIDs([]*store.QualityIssueMessage{issue}))
	if err != nil {
		return nil, err
	}
	return convertQualityIssue(workspaceID, issue, ruleNames[issue.RuleID]), nil
}

// qualityIssueUpdate is one parsed UpdateQualityIssue mask: what the request asks
// the issue to become. A nil mutedUntil leaves the mute column untouched; a zero
// time clears it.
type qualityIssueUpdate struct {
	resolve     bool
	reason      storepb.QualityResolutionReason
	note        string
	acknowledge bool
	mutedUntil  *time.Time
}

// parseQualityIssueUpdate turns the update mask into the actions to apply. It is
// pure so the mask vocabulary and the illegal combinations are testable without a
// store.
func parseQualityIssueUpdate(issue *v1pb.QualityIssue, acknowledged bool, paths []string) (*qualityIssueUpdate, error) {
	if issue == nil {
		return nil, connectErrorInvalid("the issue is required")
	}
	update := &qualityIssueUpdate{}
	noteGiven := false
	for _, path := range paths {
		switch path {
		case "status":
			if storepb.QualityIssueStatus(issue.GetStatus()) != storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_RESOLVED {
				return nil, connectErrorInvalid("status can only be set to RESOLVED; use acknowledged to acknowledge an issue")
			}
			update.resolve = true
		case "resolution_reason":
			reason := storepb.QualityResolutionReason(issue.GetResolutionReason())
			switch reason {
			case storepb.QualityResolutionReason_QUALITY_RESOLUTION_REASON_UNSPECIFIED,
				storepb.QualityResolutionReason_QUALITY_RESOLUTION_REASON_FIXED,
				storepb.QualityResolutionReason_QUALITY_RESOLUTION_REASON_EXPECTED,
				storepb.QualityResolutionReason_QUALITY_RESOLUTION_REASON_NO_ACTION_NEEDED,
				storepb.QualityResolutionReason_QUALITY_RESOLUTION_REASON_DUPLICATE,
				storepb.QualityResolutionReason_QUALITY_RESOLUTION_REASON_AUTO_RECOVERED:
			default:
				return nil, connectErrorInvalid("unknown quality resolution reason %d", reason)
			}
			update.reason = reason
			update.resolve = true
		case "resolution_note":
			update.note = issue.GetResolutionNote()
			noteGiven = true
		case "acknowledged":
			if !acknowledged {
				return nil, connectErrorInvalid("acknowledged=false is not supported; an acknowledgement cannot be cleared")
			}
			update.acknowledge = true
		case "muted_until":
			mutedUntil := time.Time{}
			if issue.GetMutedUntil() != nil {
				mutedUntil = issue.GetMutedUntil().AsTime()
			}
			update.mutedUntil = &mutedUntil
		default:
			return nil, connectErrorInvalid("unsupported update path %q", path)
		}
	}
	if noteGiven && !update.resolve {
		return nil, connectErrorInvalid("resolution_note requires resolving the issue")
	}
	if update.resolve && update.acknowledge {
		return nil, connectErrorInvalid("resolving and acknowledging cannot be combined")
	}
	return update, nil
}

// UpdateQualityIssue acknowledges, resolves or mutes one issue.
func (s *DataQualityService) UpdateQualityIssue(ctx context.Context, req *connect.Request[v1pb.UpdateQualityIssueRequest]) (*connect.Response[v1pb.QualityIssue], error) {
	workspaceID, resourceID, err := s.issueResourceID(ctx, req.Msg.GetIssue().GetName())
	if err != nil {
		return nil, err
	}
	issue, err := s.fetchQualityIssue(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if err := s.requireQualityTargetPermission(ctx, permission.DataQualityIssuesUpdate, issue.TargetGUID); err != nil {
		return nil, err
	}
	update, err := parseQualityIssueUpdate(req.Msg.GetIssue(), req.Msg.GetAcknowledged(), req.Msg.GetUpdateMask().GetPaths())
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if update.mutedUntil != nil {
		if _, err := s.store.UpdateQualityIssue(ctx, resourceID, &store.UpdateQualityIssueMessage{MutedUntil: update.mutedUntil}); err != nil {
			return nil, qualityIssueWriteError(err, "failed to update the quality issue")
		}
	}
	if update.resolve {
		if err := s.store.ResolveQualityIssue(ctx, issue.ID, update.reason, update.note, now); err != nil {
			return nil, qualityIssueWriteError(err, "failed to resolve the quality issue")
		}
	}
	if update.acknowledge {
		if err := checkQualityIssueAcknowledgeable(issue.Status); err != nil {
			return nil, err
		}
		if err := s.store.AcknowledgeQualityIssue(ctx, issue.ID, int32(currentUserID(ctx)), now); err != nil {
			return nil, qualityIssueWriteError(err, "failed to acknowledge the quality issue")
		}
	}
	updated, err := s.fetchQualityIssue(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	converted, err := s.convertIssueWithNames(ctx, workspaceID, updated)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(converted), nil
}

// checkQualityIssueAcknowledgeable enforces the state machine's terminal state at
// the API boundary: RESOLVED is terminal, and acknowledging a resolved issue must
// not bring it back to ACKNOWLEDGED.
func checkQualityIssueAcknowledgeable(current storepb.QualityIssueStatus) error {
	if current == storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_RESOLVED {
		return connect.NewError(connect.CodeFailedPrecondition,
			errors.New("a resolved quality issue cannot be acknowledged"))
	}
	return nil
}

// qualityIssueWriteError maps a failed issue transition. A terminal-state conflict
// is Aborted for the client rather than the AlreadyExists the shared code mapping
// would produce.
func qualityIssueWriteError(err error, message string) error {
	if common.ErrorCode(err) == common.Conflict {
		return connect.NewError(connect.CodeAborted, err)
	}
	return errors.Wrap(err, message)
}

// qualitySuggestionResourceID parses a suggestion name and proves its workspace.
func (s *DataQualityService) qualitySuggestionResourceID(ctx context.Context, name string) (string, string, error) {
	workspace, resourceID, err := parseQualitySuggestionName(name)
	if err != nil {
		return "", "", connectErrorInvalid("%v", err)
	}
	if err := s.validateResourceWorkspace(ctx, workspace); err != nil {
		return "", "", err
	}
	return workspace, resourceID, nil
}

// fetchQualitySuggestion reads one suggestion by resource id, reporting a
// missing row as NotFound.
func (s *DataQualityService) fetchQualitySuggestion(ctx context.Context, resourceID string) (*store.QualitySuggestionMessage, error) {
	suggestion, err := s.store.GetQualitySuggestion(ctx, &store.FindQualitySuggestionMessage{ResourceID: &resourceID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the quality suggestion")
	}
	if suggestion == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("quality suggestion %q not found", resourceID))
	}
	return suggestion, nil
}

// GetQualitySuggestion reads one queued suggestion.
func (s *DataQualityService) GetQualitySuggestion(ctx context.Context, req *connect.Request[v1pb.GetQualitySuggestionRequest]) (*connect.Response[v1pb.QualitySuggestion], error) {
	workspaceID, resourceID, err := s.qualitySuggestionResourceID(ctx, req.Msg.GetName())
	if err != nil {
		return nil, err
	}
	suggestion, err := s.fetchQualitySuggestion(ctx, resourceID)
	if err != nil {
		return nil, err
	}
	if err := s.requireQualitySuggestionRead(ctx, suggestion); err != nil {
		return nil, err
	}
	viewer, err := s.qualitySuggestionViewerPermissions(ctx, []*store.QualitySuggestionMessage{suggestion})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to check the suggestion permissions"))
	}
	converted := convertQualitySuggestion(workspaceID, suggestion)
	converted.ViewerPermissions = viewer[suggestion.ID]
	return connect.NewResponse(converted), nil
}

// ListQualitySuggestions lists the review queue, newest first.
func (s *DataQualityService) ListQualitySuggestions(ctx context.Context, req *connect.Request[v1pb.ListQualitySuggestionsRequest]) (*connect.Response[v1pb.ListQualitySuggestionsResponse], error) {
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

	find := &store.FindQualitySuggestionMessage{Limit: &limitPlusOne, Offset: &offset.offset}
	if err := applyQualitySuggestionListFilters(find, req.Msg); err != nil {
		return nil, err
	}
	scopeFilter, err := s.qualityListScopeFilter(ctx, permission.DataQualitySuggest)
	if err != nil {
		return nil, err
	}
	if scopeFilter != nil {
		if len(scopeFilter) == 0 {
			return connect.NewResponse(&v1pb.ListQualitySuggestionsResponse{}), nil
		}
		find.Scopes = scopeFilter
	}
	suggestions, err := s.store.ListQualitySuggestions(ctx, find)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality suggestions")
	}
	suggestions, nextPageToken, err := paginate(suggestions, offset)
	if err != nil {
		return nil, err
	}

	viewer, err := s.qualitySuggestionViewerPermissions(ctx, suggestions)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to check the suggestion permissions"))
	}
	response := &v1pb.ListQualitySuggestionsResponse{NextPageToken: nextPageToken}
	for _, suggestion := range suggestions {
		converted := convertQualitySuggestion(workspaceID, suggestion)
		converted.ViewerPermissions = viewer[suggestion.ID]
		response.QualitySuggestions = append(response.QualitySuggestions, converted)
	}
	return connect.NewResponse(response), nil
}

// applyQualitySuggestionListFilters maps the review-queue filters onto the store
// filter.
func applyQualitySuggestionListFilters(find *store.FindQualitySuggestionMessage, request *v1pb.ListQualitySuggestionsRequest) error {
	// The four path filters are GUID prefixes, the same shape as the rule list:
	// the instance is a GUID segment, so an "instances/{instance}" name is accepted
	// too.
	if instance := strings.TrimSpace(request.GetInstance()); instance != "" {
		find.Instance = qualityInstanceSegment(instance)
	}
	find.Database = strings.TrimSpace(request.GetDatabase())
	find.Schema = strings.TrimSpace(request.GetSchema())
	find.TablePrefix = strings.TrimSpace(request.GetTable())

	switch status := storepb.QualitySuggestionStatus(request.GetStatus()); status {
	case storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_UNSPECIFIED:
	case storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED,
		storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED,
		storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_SUPERSEDED,
		storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_WITHDRAWN:
		find.Statuses = []storepb.QualitySuggestionStatus{status}
	default:
		return connectErrorInvalid("unknown quality suggestion status %d", status)
	}

	switch kind := storepb.QualitySuggestionKind(request.GetKind()); kind {
	case storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_UNSPECIFIED:
	case storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_LABEL:
		find.Kinds = []storepb.QualitySuggestionKind{kind}
	default:
		return connectErrorInvalid("unknown quality suggestion kind %d", kind)
	}

	switch source := storepb.QualitySuggestionSource(request.GetSource()); source {
	case storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_UNSPECIFIED:
	case storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
		storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_PROFILE,
		storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_RECOMMENDATION:
		find.Sources = []storepb.QualitySuggestionSource{source}
	default:
		return connectErrorInvalid("unknown quality suggestion source %d", source)
	}

	if guid := strings.TrimSpace(request.GetTargetGuid()); guid != "" {
		find.TargetGUID = &guid
	}
	return nil
}

// UpdateQualitySuggestion accepts or rejects one queued suggestion.
func (s *DataQualityService) UpdateQualitySuggestion(ctx context.Context, req *connect.Request[v1pb.UpdateQualitySuggestionRequest]) (*connect.Response[v1pb.QualitySuggestion], error) {
	updated, decided, err := s.decideQualitySuggestion(ctx, req.Msg.GetName(), req.Msg.GetDecision(), req.Msg.GetDecisionNote())
	if err != nil {
		return nil, err
	}
	s.resolveProposalAskForSuggestion(ctx, decided)
	return connect.NewResponse(updated), nil
}

// decideQualitySuggestion records one decision and performs its side effects, so
// the single and batch RPCs share the label-upsert and conflict behavior.
func (s *DataQualityService) decideQualitySuggestion(ctx context.Context, name string, decision v1pb.QualitySuggestionStatus, note string) (*v1pb.QualitySuggestion, *store.QualitySuggestionMessage, error) {
	workspaceID, resourceID, err := s.qualitySuggestionResourceID(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	status, err := qualitySuggestionDecision(decision)
	if err != nil {
		return nil, nil, err
	}
	suggestion, err := s.fetchQualitySuggestion(ctx, resourceID)
	if err != nil {
		return nil, nil, err
	}
	if suggestion != nil {
		if err := s.requireQualityTargetPermission(ctx, permission.DataQualitySuggest, suggestion.TargetGUID); err != nil {
			return nil, nil, err
		}
	}
	updated, err := s.store.DecideQualitySuggestion(ctx, resourceID, status, int32(currentUserID(ctx)),
		note, time.Now())
	if err != nil {
		// A suggestion another reviewer already decided is Aborted for the
		// client, not the AlreadyExists the shared code mapping would produce.
		if common.ErrorCode(err) == common.Conflict {
			return nil, nil, connect.NewError(connect.CodeAborted, err)
		}
		return nil, nil, errors.Wrap(err, "failed to decide the quality suggestion")
	}
	// Accepting a label proposal also asserts it: column_semantic_label is the row
	// the rest of the product reads. The decision is already durable at this point,
	// so a failed label write cannot be rolled back; it is surfaced as Internal with
	// a retry path (UpdateColumnLabel) instead of silently dropping the label.
	if status == storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED &&
		updated.Kind == storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_LABEL {
		now := time.Now().UTC()
		label, err := labelSuggestionToLabelMessage(updated, principalIDPointer(currentUserID(ctx)), now)
		if err != nil {
			return nil, nil, connect.NewError(connect.CodeInternal,
				errors.Wrap(err, "the suggestion was accepted but its label payload is not usable"))
		}
		if _, err := s.store.UpsertColumnSemanticLabel(ctx, label); err != nil {
			return nil, nil, connect.NewError(connect.CodeInternal, errors.Wrap(err,
				"the suggestion was accepted but its label could not be stored; retry the column label with UpdateColumnLabel"))
		}
		if err := s.redactProfileForLabel(ctx, label.TableGUID, label.TableType, label.ColumnName, label.Label); err != nil {
			return nil, nil, err
		}
	}
	// Accepting a rule draft only records the decision: the reviewer creates the
	// rule through the normal rule path (optionally in the same request, see
	// CreateQualityRuleRequest.suggestion).
	converted := convertQualitySuggestion(workspaceID, updated)
	if viewer, err := s.qualitySuggestionViewerPermissions(ctx, []*store.QualitySuggestionMessage{updated}); err == nil {
		converted.ViewerPermissions = viewer[updated.ID]
	}
	return converted, updated, nil
}

// qualitySuggestionDecision validates the decision enum: a suggestion is only
// ever accepted or rejected, never left pending or set to an unknown number.
func qualitySuggestionDecision(decision v1pb.QualitySuggestionStatus) (storepb.QualitySuggestionStatus, error) {
	switch decision {
	case v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED:
		return storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED, nil
	case v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED:
		return storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED, nil
	case v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_UNSPECIFIED,
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_SUPERSEDED,
		v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_WITHDRAWN:
		return 0, connectErrorInvalid("decision must be ACCEPTED or REJECTED")
	default:
		return 0, connectErrorInvalid("unknown quality suggestion decision %d", decision)
	}
}
