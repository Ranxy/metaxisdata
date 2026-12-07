package v1

import (
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/schedule"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// Resource-name prefixes of the data quality resources. They are local because
// the quality tables carry no workspace column: the workspace segment is the
// API's scope proof, not a stored key.
const (
	qualityRulePrefix      = "qualityRules/"
	qualityExecutionPrefix = "qualityExecutions/"
	qualityRunPrefix       = "qualityRuns/"
	qualityIssuePrefix     = "qualityIssues/"
)

// parseQualityExecutionName splits
// workspaces/{workspace}/qualityExecutions/{quality_execution}.
func parseQualityExecutionName(name string) (string, string, error) {
	tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, qualityExecutionPrefix)
	if err != nil {
		return "", "", errors.Wrap(err, "invalid quality execution name")
	}
	return tokens[0], tokens[1], nil
}

// parseQualityExecutionID resolves an execution resource name to its workspace
// and the numeric row id the last segment carries.
func parseQualityExecutionID(name string) (string, int64, error) {
	workspace, executionIDText, err := parseQualityExecutionName(name)
	if err != nil {
		return "", 0, connectErrorInvalid("%v", err)
	}
	executionID, err := strconv.ParseInt(strings.TrimSpace(executionIDText), 10, 64)
	if err != nil || executionID <= 0 {
		return "", 0, connectErrorInvalid("the quality execution name does not carry an execution id")
	}
	return workspace, executionID, nil
}

// parseQualityRunName splits workspaces/{workspace}/qualityRuns/{quality_run}.
func parseQualityRunName(name string) (string, string, error) {
	tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, qualityRunPrefix)
	if err != nil {
		return "", "", errors.Wrap(err, "invalid quality run name")
	}
	return tokens[0], tokens[1], nil
}

// parseQualityRunID resolves a run resource name to its workspace and the numeric
// row id the last segment carries.
func parseQualityRunID(name string) (string, int64, error) {
	workspace, runIDText, err := parseQualityRunName(name)
	if err != nil {
		return "", 0, connectErrorInvalid("%v", err)
	}
	runID, err := strconv.ParseInt(strings.TrimSpace(runIDText), 10, 64)
	if err != nil || runID <= 0 {
		return "", 0, connectErrorInvalid("the quality run name does not carry a run id")
	}
	return workspace, runID, nil
}

// parseQualityIssueName splits workspaces/{workspace}/qualityIssues/{quality_issue}.
func parseQualityIssueName(name string) (string, string, error) {
	tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, qualityIssuePrefix)
	if err != nil {
		return "", "", errors.Wrap(err, "invalid quality issue name")
	}
	return tokens[0], tokens[1], nil
}

// formatQualityExecutionName renders an execution resource name. An execution has
// no public resource id column: the last segment is the row's immutable id.
func formatQualityExecutionName(workspace string, executionID int64) string {
	return common.FormatWorkspace(workspace) + "/" + qualityExecutionPrefix + strconv.FormatInt(executionID, 10)
}

// formatQualityRunName renders a run resource name. A run has no public resource
// id column: the last segment is the row's id, like an execution.
func formatQualityRunName(workspace string, runID int64) string {
	return common.FormatWorkspace(workspace) + "/" + qualityRunPrefix + strconv.FormatInt(runID, 10)
}

// formatQualityIssueName renders an issue resource name.
func formatQualityIssueName(workspace, qualityIssue string) string {
	return common.FormatWorkspace(workspace) + "/" + qualityIssuePrefix + qualityIssue
}

// isCurrentWorkspace reports whether a resource name's workspace segment is the
// deployment's workspace. A rule name is scoped to the one workspace, so any
// other segment is a stale or invented name and must not resolve.
func isCurrentWorkspace(workspace, currentWorkspaceID string) bool {
	return workspace == currentWorkspaceID
}

// qualityOwnerID parses users/{user}. It returns nil for an unassigned owner.
func qualityOwnerID(owner string) (*int32, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return nil, nil
	}
	id, err := common.GetUserID(owner)
	if err != nil {
		return nil, errors.Wrap(err, "invalid owner")
	}
	if id <= 0 {
		return nil, errors.Errorf("invalid owner %q", owner)
	}
	principalID := int32(id)
	return &principalID, nil
}

// formatQualityOwner renders an owner id as users/{user}; empty when unassigned.
func formatQualityOwner(ownerID *int32) string {
	if ownerID == nil || *ownerID <= 0 {
		return ""
	}
	return common.FormatUserUID(int(*ownerID))
}

// principalIDPointer converts the authenticated caller id into the store's
// optional principal id. Zero (no authenticated caller) becomes nil.
func principalIDPointer(id int) *int32 {
	if id <= 0 {
		return nil
	}
	principalID := int32(id)
	return &principalID
}

// copyPtr duplicates an optional scalar so the converted message never aliases
// the store message's field.
func copyPtr[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

// durationFromMilliseconds converts the stored millisecond duration into the
// protobuf duration the API exposes.
func durationFromMilliseconds(milliseconds int32) *durationpb.Duration {
	return durationpb.New(time.Duration(milliseconds) * time.Millisecond)
}

// errLoadQualitySettings maps a settings read failure onto the RPC's error space.
func errLoadQualitySettings(err error) error {
	if common.ErrorCode(err) != common.Internal {
		return err
	}
	return connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to load the data quality settings"))
}

// qualityScheduleSpecFromV1 validates and resolves the schedule an update request
// names. Exactly one of schedule_interval and cron is accepted; an empty time zone
// resolves to the workspace's check time zone, and the resolved name is what the
// target stores, so a later read is self-contained.
func qualityScheduleSpecFromV1(request *v1pb.UpdateQualityTargetScheduleRequest, defaultTimeZone string) (schedule.Spec, error) {
	spec, err := schedule.Parse(request.GetScheduleInterval().AsDuration(), request.GetCron(), request.GetTimezone(), defaultTimeZone)
	if err != nil {
		return schedule.Spec{}, connectErrorInvalid("%v", err)
	}
	return spec, nil
}

// convertQualityTargetSchedule converts one target's schedule row. The interval is
// always set: for a cron target it is the nominal cadence the store derived from
// the expression, which is also the value the editor falls back to in interval
// mode. The next run is read-only and stays unset while the target has no enabled
// rule.
func convertQualityTargetSchedule(targetSchedule *store.QualityTargetScheduleMessage) *v1pb.QualityTargetSchedule {
	if targetSchedule == nil {
		return nil
	}
	return &v1pb.QualityTargetSchedule{
		ScheduleInterval: durationpb.New(targetSchedule.ScheduleInterval),
		NextRunTime:      timeToProtoTimestampPtr(targetSchedule.NextRunAt),
		Cron:             targetSchedule.Cron,
		Timezone:         targetSchedule.TimeZone,
	}
}

// convertQualityExecution converts one stored execution. ruleName is resolved by
// the caller because an execution row stores the rule's numeric id only.
func convertQualityExecution(workspaceID string, execution *store.QualityExecutionMessage, ruleName string) *v1pb.QualityExecution {
	if execution == nil {
		return nil
	}
	instance := ""
	if execution.InstanceResourceID != "" {
		instance = common.FormatInstance(execution.InstanceResourceID)
	}
	converted := &v1pb.QualityExecution{
		Name:              formatQualityExecutionName(workspaceID, execution.ID),
		Number:            execution.Number,
		Rule:              ruleName,
		RuleRevision:      execution.RuleRevision,
		RuleEngineVersion: execution.RuleEngineVersion,
		Target: &v1pb.QualityTarget{
			MetaGuid: execution.TargetGUID,
			MetaType: v1pb.MetaType(execution.TargetType),
			Path:     convertQualityTargetPathToV1(execution.TargetPath),
		},
		State:           v1pb.QualityExecutionState(execution.State),
		Outcome:         v1pb.QualityStatus(execution.Status),
		Trigger:         v1pb.QualityExecutionTrigger(execution.Trigger),
		Attempt:         execution.Attempt,
		Initiator:       formatQualityOwner(execution.InitiatorID),
		Instance:        instance,
		ObservedValue:   observedValue(execution.ObservedValue),
		ObservedKind:    v1pb.QualityObservedKind(execution.ObservedKind),
		Thresholds:      convertQualityThresholdsToV1(execution.Thresholds),
		FailedRows:      execution.FailedRows,
		TotalRows:       execution.TotalRows,
		Sampled:         execution.Sampled,
		SampleRows:      execution.SampleRows,
		Truncated:       execution.Truncated,
		Samples:         convertQualitySamplesToV1(execution.Sample.GetSamples()),
		PassingSamples:  convertQualitySamplesToV1(execution.Sample.GetPassingSamples()),
		SegmentEvidence: convertSegmentObservationToV1(execution.Sample.GetSegments()),
		ExecutedSql:     execution.ExecutedSQL,
		ErrorCode:       execution.ErrorCode,
		ErrorMessage:    execution.ErrorMessage,
		Duration:        durationFromMilliseconds(execution.DurationMS),
		StartTime:       timestamppb.New(execution.StartedAt),
		Run:             formatQualityRunName(workspaceID, execution.RunID),
		// A reconciliation that needed a second session ran a second statement;
		// it is the evidence for the reference side and stays empty otherwise.
		ReferenceExecutedSql: execution.ReferenceExecutedSQL,
		// The row_count_change evidence is optional on purpose: an absent baseline
		// is a first observation, not a zero it compared against.
		BaselineValue: copyPtr(execution.BaselineValue),
		BaselineTime:  timeToProtoTimestampPtr(execution.BaselineTime),
	}
	// An execution that has not reached a terminal state has no finish time; the
	// proto field stays unset rather than showing the epoch.
	if !execution.FinishedAt.IsZero() {
		converted.FinishTime = timestamppb.New(execution.FinishedAt)
	}
	return converted
}

// convertQualityExecutionSummary projects the newest execution onto the compact
// shape a rule list shows.
func convertQualityExecutionSummary(workspaceID string, execution *store.QualityExecutionMessage) *v1pb.QualityExecutionSummary {
	if execution == nil {
		return nil
	}
	return &v1pb.QualityExecutionSummary{
		Status:          v1pb.QualityStatus(execution.Status),
		ExecutionNumber: execution.Number,
		ObservedValue:   observedValue(execution.ObservedValue),
		ObservedKind:    v1pb.QualityObservedKind(execution.ObservedKind),
		FailedRows:      execution.FailedRows,
		TotalRows:       execution.TotalRows,
		Execution:       formatQualityExecutionName(workspaceID, execution.ID),
		FinishTime:      timestamppb.New(execution.FinishedAt),
	}
}

// convertQualityRun converts one dispatch batch. A run is the batch-level read
// model: it belongs to exactly one target and its counts are that target's counts,
// while the executions remain the evidence.
func convertQualityRun(workspaceID string, run *store.QualityRunMessage) *v1pb.QualityRun {
	if run == nil {
		return nil
	}
	instance := ""
	if run.InstanceResourceID != "" {
		instance = common.FormatInstance(run.InstanceResourceID)
	}
	return &v1pb.QualityRun{
		Name:     formatQualityRunName(workspaceID, run.ID),
		Instance: instance,
		Target: &v1pb.QualityTarget{
			MetaGuid: run.TargetGUID,
			MetaType: v1pb.MetaType(run.TargetType),
			Path:     convertQualityTargetPathToV1(run.TargetPath),
		},
		Trigger:         v1pb.QualityExecutionTrigger(run.Trigger),
		State:           v1pb.QualityExecutionState(run.Status),
		Outcome:         v1pb.QualityStatus(run.Outcome),
		Counts:          convertQualityStatusCountsToV1(run.Counts),
		Initiator:       formatQualityOwner(run.InitiatorID),
		StartTime:       timestamppb.New(run.StartedAt),
		FinishTime:      timeToProtoTimestampPtr(run.FinishedAt),
		RuleRevisionMin: run.RuleRevisionMin,
		RuleRevisionMax: run.RuleRevisionMax,
		RetryCount:      run.RetryCount,
	}
}

// convertQualityIssue converts one issue row. The rule name is resolved by the
// caller because an issue stores a numeric foreign key only; the first/last seen
// execution names are built from their row ids.
func convertQualityIssue(workspaceID string, issue *store.QualityIssueMessage, ruleName string) *v1pb.QualityIssue {
	if issue == nil {
		return nil
	}
	return &v1pb.QualityIssue{
		Name:               formatQualityIssueName(workspaceID, issue.ResourceID),
		Number:             issue.Number,
		Rule:               ruleName,
		Target:             &v1pb.QualityTarget{MetaGuid: issue.TargetGUID, MetaType: v1pb.MetaType(issue.TargetType)},
		Status:             v1pb.QualityIssueStatus(issue.Status),
		Severity:           v1pb.QualitySeverity(issue.Severity),
		FirstSeenExecution: formatQualityExecutionID(workspaceID, issue.FirstSeenExecutionID),
		LastSeenExecution:  formatQualityExecutionID(workspaceID, issue.LastSeenExecutionID),
		FirstSeenTime:      timestamppb.New(issue.FirstSeenAt),
		LastSeenTime:       timestamppb.New(issue.LastSeenAt),
		ResolvedTime:       timestampOrNil(issue.ResolvedAt),
		ResolutionReason:   v1pb.QualityResolutionReason(issue.ResolutionReason),
		ResolutionNote:     issue.ResolutionNote,
		AcknowledgedBy:     formatQualityOwner(issue.AcknowledgedBy),
		AcknowledgedTime:   timestampOrNil(issue.AcknowledgedAt),
		MutedUntil:         timestampOrNil(issue.MutedUntil),
		OccurrenceCount:    issue.OccurrenceCount,
	}
}

// formatQualityExecutionID renders a nullable execution row id as a resource
// name; an unset id renders empty.
func formatQualityExecutionID(workspaceID string, executionID *int64) string {
	if executionID == nil {
		return ""
	}
	return formatQualityExecutionName(workspaceID, *executionID)
}

// observedValue keeps a legitimate zero distinct from an absent observation.
// The API field is not optional, so an absent value reads as zero; callers that
// need to tell them apart use the status (ERROR / NOT_EVALUATED).
func observedValue(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}

// qualitySuggestionPrefix is the resource-name prefix of the review queue.
const qualitySuggestionPrefix = "qualitySuggestions/"

// parseQualitySuggestionName splits
// workspaces/{workspace}/qualitySuggestions/{quality_suggestion}.
func parseQualitySuggestionName(name string) (string, string, error) {
	tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, qualitySuggestionPrefix)
	if err != nil {
		return "", "", errors.Wrap(err, "invalid quality suggestion name")
	}
	return tokens[0], tokens[1], nil
}

// formatQualitySuggestionName renders a suggestion resource name.
func formatQualitySuggestionName(workspace, qualitySuggestion string) string {
	return common.FormatWorkspace(workspace) + "/" + qualitySuggestionPrefix + qualitySuggestion
}

// convertQualitySuggestion converts one review-queue row into its public shape.
func convertQualitySuggestion(workspaceID string, suggestion *store.QualitySuggestionMessage) *v1pb.QualitySuggestion {
	if suggestion == nil {
		return nil
	}
	return &v1pb.QualitySuggestion{
		Name:          formatQualitySuggestionName(workspaceID, suggestion.ResourceID),
		Number:        suggestion.Number,
		Kind:          v1pb.QualitySuggestionKind(suggestion.Kind),
		Source:        v1pb.QualitySuggestionSource(suggestion.Source),
		Target:        &v1pb.QualityTarget{MetaGuid: suggestion.TargetGUID, MetaType: v1pb.MetaType(suggestion.TargetType)},
		Payload:       convertQualitySuggestionPayloadToV1(suggestion.Payload),
		Status:        v1pb.QualitySuggestionStatus(suggestion.Status),
		Provider:      suggestion.Provider,
		Model:         suggestion.Model,
		PromptVersion: suggestion.PromptVersion,
		CreateTime:    timestamppb.New(suggestion.CreatedAt),
		RefreshTime:   timestampOrNil(suggestion.RefreshedAt),
		DecidedBy:     formatQualityOwner(suggestion.DecidedBy),
		DecideTime:    timestampOrNil(suggestion.DecidedAt),
		DecisionNote:  suggestion.DecisionNote,
		Concern:       suggestion.Concern,
	}
}

// convertQualitySuggestionQueueSummary maps what one generation pass did to the
// queue. It is optional: a pass that failed before touching the queue returns none.
func convertQualitySuggestionQueueSummary(summary *storepb.QualitySuggestionQueueSummary) *v1pb.QualitySuggestionQueueSummary {
	if summary == nil {
		return nil
	}
	return &v1pb.QualitySuggestionQueueSummary{
		Created:             summary.GetCreated(),
		Refreshed:           summary.GetRefreshed(),
		Superseded:          summary.GetSuperseded(),
		SkippedExistingFact: summary.GetSkippedExistingFact(),
		SkippedPending:      summary.GetSkippedPending(),
		SkippedDecided:      summary.GetSkippedDecided(),
		SkippedColumns:      append([]string(nil), summary.GetSkippedColumns()...),
	}
}

// convertDraftRejectionsToV1 converts the drafts one generation pass refused.
// They are the reason a model answer produced fewer proposals than it contained,
// so the client can explain the result instead of showing a silently smaller
// queue.
func convertDraftRejectionsToV1(rejections []dataquality.DraftRejection) []*v1pb.QualitySuggestionRejection {
	if len(rejections) == 0 {
		return nil
	}
	converted := make([]*v1pb.QualitySuggestionRejection, 0, len(rejections))
	for _, rejection := range rejections {
		converted = append(converted, &v1pb.QualitySuggestionRejection{
			Title:  rejection.Title,
			Reason: rejection.Reason,
		})
	}
	return converted
}

// convertQualitySuggestionPayloadToV1 converts the review-queue payload.
func convertQualitySuggestionPayloadToV1(payload *storepb.QualitySuggestionPayload) *v1pb.QualitySuggestionPayload {
	if payload == nil {
		return nil
	}
	converted := &v1pb.QualitySuggestionPayload{}
	switch arm := payload.GetPayload().(type) {
	case *storepb.QualitySuggestionPayload_Rule:
		converted.Payload = &v1pb.QualitySuggestionPayload_Rule{Rule: convertQualityRuleDraftConfigToV1(arm.Rule)}
	case *storepb.QualitySuggestionPayload_Label:
		converted.Payload = &v1pb.QualitySuggestionPayload_Label{Label: convertSemanticLabelSuggestionToV1(arm.Label)}
	case nil:
	default:
	}
	return converted
}

// convertQualitySuggestionPayloadFromV1 converts the review-queue payload back
// into the stored shape.
func convertQualitySuggestionPayloadFromV1(payload *v1pb.QualitySuggestionPayload) *storepb.QualitySuggestionPayload {
	if payload == nil {
		return nil
	}
	converted := &storepb.QualitySuggestionPayload{}
	switch arm := payload.GetPayload().(type) {
	case *v1pb.QualitySuggestionPayload_Rule:
		converted.Payload = &storepb.QualitySuggestionPayload_Rule{Rule: convertQualityRuleDraftConfigFromV1(arm.Rule)}
	case *v1pb.QualitySuggestionPayload_Label:
		converted.Payload = &storepb.QualitySuggestionPayload_Label{Label: convertSemanticLabelSuggestionFromV1(arm.Label)}
	case nil:
	default:
	}
	return converted
}

// convertQualityRuleDraftConfigToV1 converts one model-proposed rule draft.
func convertQualityRuleDraftConfigToV1(draft *storepb.QualityRuleDraftConfig) *v1pb.QualityRuleDraftConfig {
	if draft == nil {
		return nil
	}
	return &v1pb.QualityRuleDraftConfig{
		Config:     convertQualityRuleConfigToV1(draft.GetConfig()),
		Severity:   v1pb.QualitySeverity(draft.GetSeverity()),
		Title:      draft.GetTitle(),
		Rationale:  draft.GetRationale(),
		Confidence: draft.GetConfidence(),
	}
}

// convertQualityRuleDraftConfigFromV1 converts one model-proposed rule draft back
// into the stored shape.
func convertQualityRuleDraftConfigFromV1(draft *v1pb.QualityRuleDraftConfig) *storepb.QualityRuleDraftConfig {
	if draft == nil {
		return nil
	}
	return &storepb.QualityRuleDraftConfig{
		Config:     convertQualityRuleConfigFromV1(draft.GetConfig()),
		Severity:   storepb.QualitySeverity(draft.GetSeverity()),
		Title:      draft.GetTitle(),
		Rationale:  draft.GetRationale(),
		Confidence: draft.GetConfidence(),
	}
}
