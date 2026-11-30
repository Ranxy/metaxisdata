package v1

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// ResolveQualityReference resolves one public citation number ("#125") into the
// entity it names and the compact facts a hover card shows.
//
// It is a read on the read baseline: the number to entity mapping comes from the
// quality_numbered_entity view, which is derived from the entity rows, so a
// number the caller could not open simply does not resolve. A draft is the one
// kind with a narrower read: it goes through the suggest permission and its
// scoped grant, and a denial is answered NotFound so this call cannot probe for
// drafts the caller may not see.
func (s *DataQualityService) ResolveQualityReference(ctx context.Context, req *connect.Request[v1pb.ResolveQualityReferenceRequest]) (*connect.Response[v1pb.QualityReference], error) {
	workspaceID, err := s.workspaceID(ctx, req.Msg.GetParent())
	if err != nil {
		return nil, err
	}
	number := req.Msg.GetNumber()
	if number <= 0 {
		return nil, connectErrorInvalid("a citation number must be positive")
	}

	numbered, err := s.store.FindQualityNumberedEntities(ctx, []int64{number})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the quality citation number"))
	}
	if len(numbered) == 0 {
		return nil, qualityReferenceNotFound(number)
	}
	if len(numbered) > 1 {
		// One sequence allocates every number, so two entities for one number is a
		// data inconsistency, not a choice this read may make.
		slog.Error("a quality citation number resolved to more than one entity",
			slog.Int64("number", number), slog.Int("entities", len(numbered)))
		return nil, connect.NewError(connect.CodeInternal, errors.New("the quality citation number resolves to more than one entity"))
	}
	entity := numbered[0]
	kind := convertQualityEntityKind(entity.Kind)

	var reference *v1pb.QualityReference
	switch entity.Kind {
	case store.QualityEntityKindIssue:
		reference, err = s.resolveQualityIssueReference(ctx, workspaceID, number)
	case store.QualityEntityKindExecution:
		reference, err = s.resolveQualityExecutionReference(ctx, workspaceID, number, entity.EntityID)
	case store.QualityEntityKindSuggestion:
		reference, err = s.resolveQualitySuggestionReference(ctx, workspaceID, number)
	case store.QualityEntityKindRule:
		reference, err = s.resolveQualityRuleReference(ctx, workspaceID, number)
	default:
		return nil, qualityReferenceNotFound(number)
	}
	if err != nil {
		return nil, err
	}
	if reference.Kind == v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_UNSPECIFIED {
		reference.Kind = kind
	}
	return connect.NewResponse(reference), nil
}

// convertQualityEntityKind maps the view's kind column to the API enum. The
// values are the same by contract, so a mismatch is a data bug; an unknown kind
// answers UNSPECIFIED and the caller treats it as unresolvable.
func convertQualityEntityKind(kind store.QualityEntityKind) v1pb.QualityReferenceKind {
	switch kind {
	case store.QualityEntityKindIssue:
		return v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_ISSUE
	case store.QualityEntityKindExecution:
		return v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_EXECUTION
	case store.QualityEntityKindSuggestion:
		return v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_SUGGESTION
	case store.QualityEntityKindRule:
		return v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_RULE
	default:
		return v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_UNSPECIFIED
	}
}

// resolveQualityIssueReference projects one issue. The readable identity is the
// check title on its target, so the rule head is read once; an issue whose rule
// head is gone still renders the target path its GUID carries.
func (s *DataQualityService) resolveQualityIssueReference(ctx context.Context, workspaceID string, number int64) (*v1pb.QualityReference, error) {
	issue, err := s.store.GetQualityIssue(ctx, &store.FindQualityIssueMessage{Numbers: []int64{number}})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the quality issue"))
	}
	if issue == nil {
		return nil, qualityReferenceNotFound(number)
	}

	title := ""
	path := dataquality.TargetPathFromGUID(issue.TargetGUID)
	if rule, ruleErr := s.store.GetQualityRuleByID(ctx, issue.RuleID); ruleErr != nil {
		slog.Debug("failed to read the rule of a quality reference", slog.Any("error", ruleErr))
	} else if rule != nil {
		title = rule.Title
		if rule.TargetPath != nil && dataquality.TargetDisplayPath(rule.TargetPath) != "" {
			path = rule.TargetPath
		}
	}

	reference, ok := dataquality.IssueReference(workspaceID, issue.ResourceID, title, path)
	if !ok {
		reference = degradedQualityReference(dataquality.ReferenceKindIssue, issue.Number,
			dataquality.IssueReferencePath(workspaceID, issue.ResourceID))
	}
	reference.Number = issue.Number

	return &v1pb.QualityReference{
		Number:  reference.Number,
		Kind:    v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_ISSUE,
		Name:    formatQualityIssueName(workspaceID, issue.ResourceID),
		Route:   reference.Path,
		Display: reference.Label,
		Detail: &v1pb.QualityReference_Issue{Issue: &v1pb.QualityIssueReference{
			Status:          v1pb.QualityIssueStatus(issue.Status),
			Severity:        v1pb.QualitySeverity(issue.Severity),
			OccurrenceCount: issue.OccurrenceCount,
			LastSeenTime:    timestamppb.New(issue.LastSeenAt),
			ResolvedTime:    timestampOrNil(issue.ResolvedAt),
		}},
	}, nil
}

// resolveQualityExecutionReference projects one execution. The execution row is
// read by its row id (the view's entity id), and the label carries the verdict and
// time so two runs of one check stay distinguishable.
func (s *DataQualityService) resolveQualityExecutionReference(ctx context.Context, workspaceID string, number, executionID int64) (*v1pb.QualityReference, error) {
	execution, err := s.store.GetQualityExecution(ctx, executionID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the quality execution"))
	}
	if execution == nil {
		return nil, qualityReferenceNotFound(number)
	}

	path := execution.TargetPath
	if path == nil || dataquality.TargetDisplayPath(path) == "" {
		path = dataquality.TargetPathFromGUID(execution.TargetGUID)
	}
	title := ""
	if rule, ruleErr := s.store.GetQualityRuleByID(ctx, execution.RuleID); ruleErr != nil {
		slog.Debug("failed to read the rule of a quality reference", slog.Any("error", ruleErr))
	} else if rule != nil {
		title = rule.Title
	}
	resourceID := strconv.FormatInt(execution.ID, 10)
	at := execution.FinishedAt
	if at.IsZero() {
		at = execution.StartedAt
	}
	reference, ok := dataquality.ExecutionReference(workspaceID, resourceID, title, path,
		qualityReferenceEnumName(execution.Status.String(), "QUALITY_STATUS_"),
		qualityReferenceEnumName(execution.State.String(), "QUALITY_EXECUTION_STATE_"), at)
	if !ok {
		reference = degradedQualityReference(dataquality.ReferenceKindExecution, execution.Number,
			dataquality.ExecutionReferencePath(workspaceID, resourceID))
	}
	reference.Number = execution.Number

	var finishTime *timestamppb.Timestamp
	if !execution.FinishedAt.IsZero() {
		finishTime = timestamppb.New(execution.FinishedAt)
	}
	return &v1pb.QualityReference{
		Number:  reference.Number,
		Kind:    v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_EXECUTION,
		Name:    formatQualityExecutionName(workspaceID, execution.ID),
		Route:   reference.Path,
		Display: reference.Label,
		Detail: &v1pb.QualityReference_Execution{Execution: &v1pb.QualityExecutionReference{
			Outcome:    v1pb.QualityStatus(execution.Status),
			State:      v1pb.QualityExecutionState(execution.State),
			FinishTime: finishTime,
			DurationMs: execution.DurationMS,
		}},
	}, nil
}

// resolveQualitySuggestionReference projects one draft. An agent draft opens the
// agent's draft queue on that draft; a draft proposed by a person or an analysis
// has no agent queue, so it opens the review queue instead.
func (s *DataQualityService) resolveQualitySuggestionReference(ctx context.Context, workspaceID string, number int64) (*v1pb.QualityReference, error) {
	suggestion, err := s.store.GetQualitySuggestion(ctx, &store.FindQualitySuggestionMessage{Numbers: []int64{number}})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the quality suggestion"))
	}
	if suggestion == nil {
		return nil, qualityReferenceNotFound(number)
	}
	// The one kind with a narrower read: a draft a scoped grant cannot reach is
	// answered NotFound, exactly like a missing one.
	if err := s.requireQualitySuggestionRead(ctx, suggestion); err != nil {
		return nil, err
	}

	title := suggestion.Payload.GetRule().GetTitle()
	path := dataquality.TargetPathFromGUID(suggestion.TargetGUID)
	var reference dataquality.Reference
	found := false
	if suggestion.AgentID != nil {
		agent, agentErr := s.store.GetQualityAgentByID(ctx, *suggestion.AgentID)
		if agentErr != nil {
			slog.Debug("failed to read the proposing agent of a quality reference", slog.Any("error", agentErr))
		} else if agent != nil && agent.ResourceID != "" {
			reference, found = dataquality.SuggestionReference(workspaceID, agent.ResourceID,
				suggestion.ResourceID, title, path)
		}
	}
	if !found {
		reference, found = dataquality.SuggestionQueueReference(workspaceID, suggestion.ResourceID, title, path)
	}
	if !found {
		reference = degradedQualityReference(dataquality.ReferenceKindSuggestion, suggestion.Number,
			dataquality.SuggestionQueueReferencePath())
	}
	reference.Number = suggestion.Number

	return &v1pb.QualityReference{
		Number:  reference.Number,
		Kind:    v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_SUGGESTION,
		Name:    formatQualitySuggestionName(workspaceID, suggestion.ResourceID),
		Route:   reference.Path,
		Display: reference.Label,
		Detail: &v1pb.QualityReference_Suggestion{Suggestion: &v1pb.QualitySuggestionReference{
			Kind:   v1pb.QualitySuggestionKind(suggestion.Kind),
			Status: v1pb.QualitySuggestionStatus(suggestion.Status),
		}},
	}, nil
}

// resolveQualityRuleReference projects one check. A rule is archived, never hard
// deleted, so its number keeps resolving; the route opens the target workspace
// with the check's drawer.
func (s *DataQualityService) resolveQualityRuleReference(ctx context.Context, workspaceID string, number int64) (*v1pb.QualityReference, error) {
	rule, err := s.store.GetQualityRule(ctx, &store.FindQualityRuleMessage{
		Numbers:         []int64{number},
		IncludeArchived: true,
		IncludeDeleted:  true,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the quality rule"))
	}
	if rule == nil {
		return nil, qualityReferenceNotFound(number)
	}

	reference, ok := dataquality.RuleReference(workspaceID, rule.ResourceID, rule.Title, rule.TargetPath)
	if !ok {
		reference = degradedQualityReference(dataquality.ReferenceKindRule, rule.Number,
			dataquality.RuleReferencePath(workspaceID, rule.ResourceID))
	}
	reference.Number = rule.Number

	orphaned := ""
	if reasons, reasonErr := s.targetOrphanReasons(ctx, []*store.QualityRuleMessage{rule}); reasonErr != nil {
		// The card is a preview, not a health read: a registry blip degrades it
		// instead of failing the whole reference.
		slog.Debug("failed to read the target health of a quality reference", slog.Any("error", reasonErr))
	} else {
		orphaned = reasons[rule.ID]
	}

	return &v1pb.QualityReference{
		Number:  reference.Number,
		Kind:    v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_RULE,
		Name:    formatQualityRuleName(workspaceID, rule.ResourceID),
		Route:   reference.Path,
		Display: reference.Label,
		Detail: &v1pb.QualityReference_Check{Check: &v1pb.QualityRuleReference{
			State:          v1pb.QualityRuleState(rule.State),
			Severity:       v1pb.QualitySeverity(rule.Severity),
			OrphanedReason: orphaned,
		}},
	}, nil
}

// degradedQualityReference keeps an existing entity openable when its readable
// label cannot be rendered (no title and no target path): the number is still the
// citation identity, so the route is kept and the display falls back to the
// number itself.
func degradedQualityReference(kind dataquality.ReferenceKind, number int64, route string) dataquality.Reference {
	return dataquality.Reference{
		Kind:   kind,
		Number: number,
		Label:  fmt.Sprintf("#%d", number),
		Path:   route,
	}
}

// qualityReferenceEnumName trims a proto enum name to its short form and drops
// UNSPECIFIED, so a label says "FAIL" rather than "QUALITY_STATUS_FAIL".
func qualityReferenceEnumName(name, prefix string) string {
	name = strings.TrimPrefix(name, prefix)
	if name == "UNSPECIFIED" {
		return ""
	}
	return name
}

// qualityReferenceNotFound answers an unknown and an unreadable number the same
// way, so the call cannot be used to learn which drafts exist.
func qualityReferenceNotFound(number int64) error {
	return connect.NewError(connect.CodeNotFound, errors.Errorf("quality reference #%d not found", number))
}
