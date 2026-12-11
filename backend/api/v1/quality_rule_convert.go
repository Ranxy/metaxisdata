package v1

import (
	"fmt"
	"strings"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// parseQualityRuleName splits workspaces/{workspace}/qualityRules/{quality_rule}.
func parseQualityRuleName(name string) (string, string, error) {
	tokens, err := common.GetNameParentTokens(name, common.WorkspacePrefix, qualityRulePrefix)
	if err != nil {
		return "", "", errors.Wrap(err, "invalid quality rule name")
	}
	return tokens[0], tokens[1], nil
}

// formatQualityRuleName renders a rule resource name.
func formatQualityRuleName(workspace, qualityRule string) string {
	return common.FormatWorkspace(workspace) + "/" + qualityRulePrefix + qualityRule
}

// qualityFrequencyTierFromV1 validates the run-cadence tier a request names. The
// zero value is a real choice — follow the target's own schedule — so only a value
// outside the enum is refused.
func qualityFrequencyTierFromV1(tier v1pb.QualityFrequencyTier) (storepb.QualityFrequencyTier, error) {
	switch tier {
	case v1pb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_UNSPECIFIED,
		v1pb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_HOURLY,
		v1pb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_DAILY,
		v1pb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_WEEKLY:
		return storepb.QualityFrequencyTier(tier), nil
	default:
		return storepb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_UNSPECIFIED,
			connectErrorInvalid("unknown quality frequency tier %d", tier)
	}
}

// qualityEnforcementFromV1 validates a requested enforcement. UNSPECIFIED reads as
// WARN_ONLY: a rule nobody has thought about must not be able to block anything,
// which is also what keeps every rule written before enforcement existed harmless.
func qualityEnforcementFromV1(enforcement v1pb.QualityRuleEnforcement) (storepb.QualityRuleEnforcement, error) {
	switch enforcement {
	case v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_UNSPECIFIED,
		v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_WARN_ONLY:
		return storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_WARN_ONLY, nil
	case v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK:
		return storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK, nil
	default:
		return storepb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_WARN_ONLY,
			connectErrorInvalid("unknown quality rule enforcement %d", enforcement)
	}
}

// convertQualityFilterToV1 converts the store filter into its public shape.
func convertQualityFilterToV1(filter *storepb.QualityFilter) *v1pb.QualityFilter {
	if filter == nil {
		return nil
	}
	converted := &v1pb.QualityFilter{}
	for _, clause := range filter.GetClauses() {
		if clause == nil {
			continue
		}
		converted.Clauses = append(converted.Clauses, &v1pb.QualityFilterClause{
			Column: clause.GetColumn(),
			Op:     v1pb.QualityFilterOperator(clause.GetOp()),
			Values: append([]string(nil), clause.GetValues()...),
		})
	}
	return converted
}

// convertCrossTableReferenceToV1 converts a reconciliation's reference relation.
func convertCrossTableReferenceToV1(reference *storepb.CrossTableReference) *v1pb.CrossTableReference {
	if reference == nil {
		return nil
	}
	return &v1pb.CrossTableReference{
		MetaGuid: reference.GetMetaGuid(),
		MetaType: v1pb.MetaType(reference.GetMetaType()),
		Path:     convertQualityTargetPathToV1(reference.GetPath()),
	}
}

// convertCrossTableReferenceFromV1 converts the public reference relation into the
// stored shape. The display path is whatever the caller saved; the GUID and type
// are the identity validation resolves.
func convertCrossTableReferenceFromV1(reference *v1pb.CrossTableReference) *storepb.CrossTableReference {
	if reference == nil {
		return nil
	}
	return &storepb.CrossTableReference{
		MetaGuid: strings.TrimSpace(reference.GetMetaGuid()),
		MetaType: storepb.MetaType(reference.GetMetaType()),
		Path:     convertQualityTargetPathFromV1(reference.GetPath()),
	}
}

// convertQualityTargetPathFromV1 converts a caller-supplied display path snapshot.
func convertQualityTargetPathFromV1(path *v1pb.QualityTargetPath) *storepb.QualityTargetPath {
	if path == nil {
		return nil
	}
	return &storepb.QualityTargetPath{
		Instance: path.GetInstance(),
		Database: path.GetDatabase(),
		Schema:   path.GetSchema(),
		Object:   path.GetObject(),
		Column:   path.GetColumn(),
	}
}

// convertQualityFilterFromV1 converts the public filter into the stored shape.
func convertQualityFilterFromV1(filter *v1pb.QualityFilter) *storepb.QualityFilter {
	if filter == nil {
		return nil
	}
	converted := &storepb.QualityFilter{}
	for _, clause := range filter.GetClauses() {
		if clause == nil {
			continue
		}
		converted.Clauses = append(converted.Clauses, &storepb.QualityFilterClause{
			Column: clause.GetColumn(),
			Op:     storepb.QualityFilterOperator(clause.GetOp()),
			Values: append([]string(nil), clause.GetValues()...),
		})
	}
	return converted
}

// convertQualityThresholdsToV1 converts the threshold snapshot a result records.
func convertQualityThresholdsToV1(thresholds *storepb.QualityThresholds) *v1pb.QualityThresholds {
	if thresholds == nil {
		return nil
	}
	return &v1pb.QualityThresholds{
		WarnValue:      copyPtr(thresholds.WarnValue),
		FailValue:      copyPtr(thresholds.FailValue),
		WarnValueUpper: copyPtr(thresholds.WarnValueUpper),
		FailValueUpper: copyPtr(thresholds.FailValueUpper),
		Comparison:     v1pb.QualityComparison(thresholds.GetComparison()),
		OnEmpty:        v1pb.QualityEmptyBehavior(thresholds.GetOnEmpty()),
		Baseline:       convertQualityThresholdBaselineToV1(thresholds.GetBaseline()),
	}
}

// convertQualityThresholdBaselineToV1 converts the learned bound a result was
// judged with. The bounds themselves are already on the parent snapshot; this
// message is the evidence behind them.
func convertQualityThresholdBaselineToV1(baseline *storepb.QualityThresholdBaseline) *v1pb.QualityThresholdBaseline {
	if baseline == nil {
		return nil
	}
	return &v1pb.QualityThresholdBaseline{
		Median:            baseline.GetMedian(),
		Mad:               baseline.GetMad(),
		SampleSize:        baseline.GetSampleSize(),
		WindowStartUnixMs: baseline.GetWindowStartUnixMs(),
		WindowEndUnixMs:   baseline.GetWindowEndUnixMs(),
		Sensitivity:       v1pb.QualityBaselineSensitivity(baseline.GetSensitivity()),
		Direction:         v1pb.QualityBaselineDirection(baseline.GetDirection()),
		FailLower:         copyPtr(baseline.FailLower),
		FailUpper:         copyPtr(baseline.FailUpper),
		WarnLower:         copyPtr(baseline.WarnLower),
		WarnUpper:         copyPtr(baseline.WarnUpper),
	}
}

// convertQualityBaselineToV1 converts a check's learned-bound settings.
func convertQualityBaselineToV1(baseline *storepb.QualityBaseline) *v1pb.QualityBaseline {
	if baseline == nil {
		return nil
	}
	return &v1pb.QualityBaseline{
		Sensitivity:      v1pb.QualityBaselineSensitivity(baseline.GetSensitivity()),
		Direction:        v1pb.QualityBaselineDirection(baseline.GetDirection()),
		WindowDays:       baseline.GetWindowDays(),
		MinSamples:       baseline.GetMinSamples(),
		ResetAfterUnixMs: baseline.GetResetAfterUnixMs(),
	}
}

// convertQualityBaselineFromV1 converts a check's learned-bound settings into the
// stored shape.
func convertQualityBaselineFromV1(baseline *v1pb.QualityBaseline) *storepb.QualityBaseline {
	if baseline == nil {
		return nil
	}
	return &storepb.QualityBaseline{
		Sensitivity:      storepb.QualityBaselineSensitivity(baseline.GetSensitivity()),
		Direction:        storepb.QualityBaselineDirection(baseline.GetDirection()),
		WindowDays:       baseline.GetWindowDays(),
		MinSamples:       baseline.GetMinSamples(),
		ResetAfterUnixMs: baseline.GetResetAfterUnixMs(),
	}
}

// convertQualityStatusCountsToV1 converts the six-state tally.
func convertQualityStatusCountsToV1(counts *storepb.QualityStatusCounts) *v1pb.QualityStatusCounts {
	if counts == nil {
		return nil
	}
	return &v1pb.QualityStatusCounts{
		Total:        counts.GetTotal(),
		Pass:         counts.GetPass(),
		Warn:         counts.GetWarn(),
		Fail:         counts.GetFail(),
		Error:        counts.GetError(),
		Skipped:      counts.GetSkipped(),
		NotEvaluated: counts.GetNotEvaluated(),
	}
}

// convertQualitySamplesToV1 flattens the stored sample rows into the API's
// repeated FailureSample.
func convertQualitySamplesToV1(samples []*storepb.FailureSample) []*v1pb.FailureSample {
	if len(samples) == 0 {
		return nil
	}
	converted := make([]*v1pb.FailureSample, 0, len(samples))
	for _, sample := range samples {
		if sample == nil {
			continue
		}
		row := &v1pb.FailureSample{}
		for _, value := range sample.GetColumns() {
			if value == nil {
				continue
			}
			cell := &v1pb.ColumnValue{
				Column: value.GetColumn(),
				Value:  value.GetValue(),
			}
			// Preserve the absence of the marker: a sample recorded before it
			// existed must not claim the value was not NULL.
			if value.IsNull != nil {
				cell.IsNull = proto.Bool(*value.IsNull)
			}
			// A redacted value says so; an older sample without the marker is not
			// retroactively marked as masked.
			if value.Masked != nil {
				cell.Masked = proto.Bool(*value.Masked)
			}
			row.Columns = append(row.Columns, cell)
		}
		converted = append(converted, row)
	}
	return converted
}

// convertQualityTargetPathToV1 converts a display path snapshot.
func convertQualityTargetPathToV1(path *storepb.QualityTargetPath) *v1pb.QualityTargetPath {
	if path == nil {
		return nil
	}
	return &v1pb.QualityTargetPath{
		Instance: path.GetInstance(),
		Database: path.GetDatabase(),
		Schema:   path.GetSchema(),
		Object:   path.GetObject(),
		Column:   path.GetColumn(),
	}
}

// convertQualityTargetFromRule builds the target a rule message exposes: the
// identity from the rule head and the columns its config reads.
func convertQualityTargetFromRule(rule *store.QualityRuleMessage) *v1pb.QualityTarget {
	if rule == nil {
		return nil
	}
	return &v1pb.QualityTarget{
		MetaGuid: rule.TargetGUID,
		MetaType: v1pb.MetaType(rule.TargetType),
		Path:     convertQualityTargetPathToV1(rule.TargetPath),
		Columns:  qualityRuleReferencedColumns(rule.Config),
	}
}

// convertQualityRule converts one rule head into its public shape. The dynamic
// fields (target_schema_changed, last_result, orphaned_reason) are filled by the
// read paths that can batch them.
func convertQualityRule(workspaceID string, rule *store.QualityRuleMessage) *v1pb.QualityRule {
	if rule == nil {
		return nil
	}
	return &v1pb.QualityRule{
		Name:          formatQualityRuleName(workspaceID, rule.ResourceID),
		Number:        rule.Number,
		Title:         rule.Title,
		Description:   rule.Description,
		Dimension:     v1pb.QualityDimension(rule.Dimension),
		RuleType:      v1pb.QualityRuleType(rule.RuleType),
		Target:        convertQualityTargetFromRule(rule),
		Config:        convertQualityRuleConfigToV1(rule.Config),
		Severity:      v1pb.QualitySeverity(rule.Severity),
		Enforcement:   v1pb.QualityRuleEnforcement(rule.Enforcement),
		State:         v1pb.QualityRuleState(rule.State),
		FrequencyTier: v1pb.QualityFrequencyTier(rule.FrequencyTier),
		Owner:         formatQualityOwner(rule.OwnerID),
		Revision:      rule.Revision,
		CreateTime:    timestamppb.New(rule.CreatedAt),
		UpdateTime:    timestamppb.New(rule.UpdatedAt),
		MuteUntil:     timestampOrNil(rule.MuteUntil),
		Tags:          append([]string(nil), rule.Tags...),
		ManualLock:    rule.ManualLock,
		PinnedFields:  append([]string(nil), rule.PinnedFields...),
	}
}

// qualityRuleUpdate is one parsed UpdateQualityRule mask: the store patch plus the
// facts the handler needs to revalidate and reschedule.
type qualityRuleUpdate struct {
	Patch *store.UpdateQualityRuleMessage
	// DefinitionChanged is set when the mask names dimension, rule_type, target
	// or config: the merged definition must be revalidated and its path/hash
	// refreshed.
	DefinitionChanged bool
	// StateChanged decides whether the target's schedule must be reconciled after
	// the update: pausing the last enabled rule clears its next run, and enabling
	// the first one schedules it one interval out.
	StateChanged bool
	// TargetMoved is set when the mask changes target.meta_guid, so the schedule of
	// both the old and the new target must be reconciled.
	TargetMoved bool
	// PinChanged is set when the mask writes a pin, which is metadata rather than a
	// definition: it needs no revalidation and no revision, only the audit row the
	// update path already writes.
	PinChanged bool
}

// parseQualityRuleUpdate turns the update mask into a store patch. It is pure so
// the mask vocabulary and the "unknown path is invalid" rule are testable
// without a store.
func parseQualityRuleUpdate(rule *v1pb.QualityRule, paths []string) (*qualityRuleUpdate, error) {
	if rule == nil {
		return nil, connectErrorInvalid("the rule is required")
	}
	update := &qualityRuleUpdate{Patch: &store.UpdateQualityRuleMessage{}}
	for _, path := range paths {
		switch path {
		case "title":
			title := rule.GetTitle()
			update.Patch.Title = &title
		case "description":
			description := rule.GetDescription()
			update.Patch.Description = &description
		case "dimension":
			dimension := storepb.QualityDimension(rule.GetDimension())
			if dimension == storepb.QualityDimension_QUALITY_DIMENSION_UNSPECIFIED {
				return nil, connectErrorInvalid("dimension is required")
			}
			update.Patch.Dimension = &dimension
			update.DefinitionChanged = true
		case "rule_type":
			ruleType := storepb.QualityRuleType(rule.GetRuleType())
			if ruleType == storepb.QualityRuleType_QUALITY_RULE_TYPE_UNSPECIFIED {
				return nil, connectErrorInvalid("rule_type is required")
			}
			update.Patch.RuleType = &ruleType
			update.DefinitionChanged = true
		case "target":
			target := rule.GetTarget()
			if target == nil || strings.TrimSpace(target.GetMetaGuid()) == "" {
				return nil, connectErrorInvalid("target.meta_guid is required")
			}
			metaType := storepb.MetaType(target.GetMetaType())
			if metaType == storepb.MetaType_UNSPECIFIED {
				return nil, connectErrorInvalid("target.meta_type is required")
			}
			guid := strings.TrimSpace(target.GetMetaGuid())
			update.Patch.TargetGUID = &guid
			update.Patch.TargetType = &metaType
			update.DefinitionChanged = true
			update.TargetMoved = true
		case "config":
			config := convertQualityRuleConfigFromV1(rule.GetConfig())
			if config == nil {
				return nil, connectErrorInvalid("config is required")
			}
			update.Patch.Config = config
			update.DefinitionChanged = true
		case "severity":
			severity := storepb.QualitySeverity(rule.GetSeverity())
			if severity == storepb.QualitySeverity_QUALITY_SEVERITY_UNSPECIFIED {
				return nil, connectErrorInvalid("severity is required")
			}
			update.Patch.Severity = &severity
		case "enforcement":
			// Unlike create, an explicit mask path cannot mean "leave it alone", so
			// UNSPECIFIED is refused rather than read as WARN_ONLY.
			if rule.GetEnforcement() == v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_UNSPECIFIED {
				return nil, connectErrorInvalid("enforcement is required")
			}
			enforcement, err := qualityEnforcementFromV1(rule.GetEnforcement())
			if err != nil {
				return nil, err
			}
			update.Patch.Enforcement = &enforcement
		case "frequency_tier":
			tier, err := qualityFrequencyTierFromV1(rule.GetFrequencyTier())
			if err != nil {
				return nil, err
			}
			update.Patch.FrequencyTier = &tier
		case "state":
			state := storepb.QualityRuleState(rule.GetState())
			if state != storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED &&
				state != storepb.QualityRuleState_QUALITY_RULE_STATE_PAUSED {
				return nil, connectErrorInvalid("state must be ENABLED or PAUSED; use DeleteQualityRule to archive a rule")
			}
			update.Patch.State = &state
			update.StateChanged = true
		case "owner":
			ownerID, err := qualityOwnerID(rule.GetOwner())
			if err != nil {
				return nil, connectErrorInvalid("%v", err)
			}
			if ownerID == nil {
				// An empty owner in the mask clears the assignment.
				cleared := int32(0)
				ownerID = &cleared
			}
			update.Patch.OwnerID = ownerID
		case "tags":
			tags := append([]string(nil), rule.GetTags()...)
			update.Patch.Tags = &tags
		case "mute_until":
			mutedUntil := time.Time{}
			if rule.GetMuteUntil() != nil {
				mutedUntil = rule.GetMuteUntil().AsTime()
			}
			update.Patch.MuteUntil = &mutedUntil
		case "manual_lock":
			// A pin is the one thing that takes a check out of the agent's reach, so it is written
			// through the ordinary rule update and audited there: a separate verb would be a second
			// authorization surface for the same column.
			locked := rule.GetManualLock()
			update.Patch.ManualLock = &locked
			update.PinChanged = true
		case "pinned_fields":
			pins := strings.TrimSpace(strings.Join(rule.GetPinnedFields(), ""))
			if pins == "" {
				update.Patch.PinnedFields = &[]string{}
				update.PinChanged = true
				break
			}
			fields := make([]string, 0, len(rule.GetPinnedFields()))
			for _, field := range rule.GetPinnedFields() {
				trimmed := strings.TrimSpace(field)
				if trimmed != "" {
					fields = append(fields, trimmed)
				}
			}
			update.Patch.PinnedFields = &fields
			update.PinChanged = true
		default:
			return nil, connectErrorInvalid("unsupported update path %q", path)
		}
	}
	return update, nil
}

// mergedQualityRuleDefinition applies a patch to the current definition, which is
// what validation and target resolution run against.
func mergedQualityRuleDefinition(current *store.QualityRuleMessage, patch *store.UpdateQualityRuleMessage) (
	storepb.QualityRuleType, string, storepb.MetaType, *storepb.QualityRuleConfig,
) {
	ruleType := current.RuleType
	if patch.RuleType != nil {
		ruleType = *patch.RuleType
	}
	guid := current.TargetGUID
	if patch.TargetGUID != nil {
		guid = *patch.TargetGUID
	}
	metaType := current.TargetType
	if patch.TargetType != nil {
		metaType = *patch.TargetType
	}
	config := current.Config
	if patch.Config != nil {
		config = patch.Config
	}
	return ruleType, guid, metaType, config
}

// qualityRuleReferencedColumns returns the target columns a rule's config and
// filter read, in a stable order. It backs the target snapshot and the preview's
// referenced columns; a rule that reads no named column (count, custom SQL)
// returns nil.
func qualityRuleReferencedColumns(config *storepb.QualityRuleConfig) []string {
	if config == nil {
		return nil
	}
	var columns []string
	switch arm := config.GetConfig().(type) {
	case *storepb.QualityRuleConfig_RowCount:
	case *storepb.QualityRuleConfig_RowCountChange:
	case *storepb.QualityRuleConfig_NullPercent:
		columns = appendColumn(columns, arm.NullPercent.GetColumn())
	case *storepb.QualityRuleConfig_Unique:
		columns = appendColumn(columns, arm.Unique.GetColumn())
	case *storepb.QualityRuleConfig_UniqueCombination:
		for _, column := range arm.UniqueCombination.GetColumns() {
			columns = appendColumn(columns, column)
		}
	case *storepb.QualityRuleConfig_AcceptedValues:
		columns = appendColumn(columns, arm.AcceptedValues.GetColumn())
		// A reference-column source also reads that column; a query source's
		// columns are not knowable from the config.
		columns = appendColumn(columns, arm.AcceptedValues.GetField())
	case *storepb.QualityRuleConfig_Range:
		columns = appendColumn(columns, arm.Range.GetColumn())
	case *storepb.QualityRuleConfig_Regex:
		columns = appendColumn(columns, arm.Regex.GetColumn())
	case *storepb.QualityRuleConfig_StringLength:
		columns = appendColumn(columns, arm.StringLength.GetColumn())
	case *storepb.QualityRuleConfig_ReferentialIntegrity:
		columns = appendColumn(columns, arm.ReferentialIntegrity.GetChildColumn())
	case *storepb.QualityRuleConfig_CrossColumn:
		columns = appendColumn(columns, arm.CrossColumn.GetLeftColumn())
		columns = appendColumn(columns, arm.CrossColumn.GetRightColumn())
	case *storepb.QualityRuleConfig_Freshness:
		columns = appendColumn(columns, arm.Freshness.GetTimestampColumn())
	case *storepb.QualityRuleConfig_SchemaDrift:
		for _, column := range arm.SchemaDrift.GetExpectedColumns() {
			columns = appendColumn(columns, column.GetName())
		}
	case *storepb.QualityRuleConfig_GroupCheck:
		for _, column := range arm.GroupCheck.GetColumns() {
			columns = appendColumn(columns, column)
		}
	case *storepb.QualityRuleConfig_SegmentCheck:
		for _, column := range arm.SegmentCheck.GetColumns() {
			columns = appendColumn(columns, column)
		}
	case *storepb.QualityRuleConfig_Aggregate:
		columns = appendColumn(columns, arm.Aggregate.GetColumn())
	case *storepb.QualityRuleConfig_CrossTable:
		columns = appendColumn(columns, arm.CrossTable.GetLeftColumn())
	case *storepb.QualityRuleConfig_CustomSql:
	case *storepb.QualityRuleConfig_CelExpression:
		for _, column := range arm.CelExpression.GetColumns() {
			columns = appendColumn(columns, column)
		}
	case *storepb.QualityRuleConfig_StandardCode:
		columns = appendColumn(columns, arm.StandardCode.GetColumn())
	default:
	}
	for _, clause := range config.GetFilter().GetClauses() {
		columns = appendColumn(columns, clause.GetColumn())
	}
	return columns
}

// appendColumn appends a non-empty column name unless it is already listed.
func appendColumn(columns []string, column string) []string {
	column = strings.TrimSpace(column)
	if column == "" {
		return columns
	}
	for _, existing := range columns {
		if existing == column {
			return columns
		}
	}
	return append(columns, column)
}

// formatQueryParameters renders a compiled statement's bound arguments for
// display, in placeholder order.
func formatQueryParameters(args []any) []string {
	parameters := make([]string, 0, len(args))
	for _, argument := range args {
		parameters = append(parameters, formatQueryParameter(argument))
	}
	return parameters
}

// formatQueryParameter renders one bound argument for the preview response.
func formatQueryParameter(value any) string {
	switch typed := value.(type) {
	case nil:
		return "NULL"
	case time.Time:
		return typed.UTC().Format(time.RFC3339Nano)
	case []byte:
		return string(typed)
	default:
		return fmt.Sprint(typed)
	}
}

// convertQualityRuleSamplingToV1 copies the sampling intent into its public
// shape. A nil (or unrecognized) method means the check reads every filtered row.
func convertQualityRuleSamplingToV1(sampling *storepb.QualityRuleSampling) *v1pb.QualityRuleSampling {
	if sampling == nil {
		return nil
	}
	switch method := sampling.GetMethod().(type) {
	case *storepb.QualityRuleSampling_MaxRows:
		return &v1pb.QualityRuleSampling{Method: &v1pb.QualityRuleSampling_MaxRows{MaxRows: method.MaxRows}}
	case *storepb.QualityRuleSampling_Percent:
		return &v1pb.QualityRuleSampling{Method: &v1pb.QualityRuleSampling_Percent{Percent: method.Percent}}
	case nil:
		return nil
	default:
		return nil
	}
}

// convertQualityRuleConfigToV1 converts the typed rule parameters into their
// public shape. Exactly one oneof arm is set on either side.
func convertQualityRuleConfigToV1(config *storepb.QualityRuleConfig) *v1pb.QualityRuleConfig {
	if config == nil {
		return nil
	}
	converted := &v1pb.QualityRuleConfig{
		ThresholdMetric: v1pb.QualityThresholdMetric(config.GetThresholdMetric()),
		Filter:          convertQualityFilterToV1(config.GetFilter()),
		OnEmpty:         v1pb.QualityEmptyBehavior(config.GetOnEmpty()),
		TimeoutSeconds:  config.GetTimeoutSeconds(),
		Sampling:        convertQualityRuleSamplingToV1(config.GetSampling()),
		ThresholdMode:   v1pb.QualityThresholdMode(config.GetThresholdMode()),
		Baseline:        convertQualityBaselineToV1(config.GetBaseline()),
	}
	switch arm := config.GetConfig().(type) {
	case *storepb.QualityRuleConfig_RowCount:
		converted.Config = &v1pb.QualityRuleConfig_RowCount{RowCount: &v1pb.RowCountConfig{
			MinRows:     copyPtr(arm.RowCount.MinRows),
			MaxRows:     copyPtr(arm.RowCount.MaxRows),
			ExactRows:   copyPtr(arm.RowCount.ExactRows),
			WarnMinRows: copyPtr(arm.RowCount.WarnMinRows),
			WarnMaxRows: copyPtr(arm.RowCount.WarnMaxRows),
		}}
	case *storepb.QualityRuleConfig_RowCountChange:
		converted.Config = &v1pb.QualityRuleConfig_RowCountChange{RowCountChange: &v1pb.RowCountChangeConfig{
			MaxIncreasePct:  copyPtr(arm.RowCountChange.MaxIncreasePct),
			MaxDecreasePct:  copyPtr(arm.RowCountChange.MaxDecreasePct),
			WarnIncreasePct: copyPtr(arm.RowCountChange.WarnIncreasePct),
			WarnDecreasePct: copyPtr(arm.RowCountChange.WarnDecreasePct),
		}}
	case *storepb.QualityRuleConfig_NullPercent:
		converted.Config = &v1pb.QualityRuleConfig_NullPercent{NullPercent: &v1pb.NullPercentConfig{
			Column:        arm.NullPercent.GetColumn(),
			MaxNullCount:  copyPtr(arm.NullPercent.MaxNullCount),
			WarnNullCount: copyPtr(arm.NullPercent.WarnNullCount),
			MaxNullPct:    copyPtr(arm.NullPercent.MaxNullPct),
			WarnNullPct:   copyPtr(arm.NullPercent.WarnNullPct),
			NullValues:    append([]string(nil), arm.NullPercent.GetNullValues()...),
		}}
	case *storepb.QualityRuleConfig_Unique:
		converted.Config = &v1pb.QualityRuleConfig_Unique{Unique: &v1pb.UniqueConfig{
			Column:        arm.Unique.GetColumn(),
			CountNulls:    arm.Unique.GetCountNulls(),
			FailThreshold: copyPtr(arm.Unique.FailThreshold),
			WarnThreshold: copyPtr(arm.Unique.WarnThreshold),
		}}
	case *storepb.QualityRuleConfig_UniqueCombination:
		converted.Config = &v1pb.QualityRuleConfig_UniqueCombination{UniqueCombination: &v1pb.UniqueCombinationConfig{
			Columns:       append([]string(nil), arm.UniqueCombination.GetColumns()...),
			AllColumns:    arm.UniqueCombination.GetAllColumns(),
			CountNulls:    arm.UniqueCombination.GetCountNulls(),
			FailThreshold: copyPtr(arm.UniqueCombination.FailThreshold),
			WarnThreshold: copyPtr(arm.UniqueCombination.WarnThreshold),
		}}
	case *storepb.QualityRuleConfig_AcceptedValues:
		converted.Config = &v1pb.QualityRuleConfig_AcceptedValues{AcceptedValues: &v1pb.AcceptedValuesConfig{
			Column:        arm.AcceptedValues.GetColumn(),
			Values:        append([]string(nil), arm.AcceptedValues.GetValues()...),
			AllowNull:     arm.AcceptedValues.GetAllowNull(),
			FailThreshold: copyPtr(arm.AcceptedValues.FailThreshold),
			WarnThreshold: copyPtr(arm.AcceptedValues.WarnThreshold),
			Field:         arm.AcceptedValues.GetField(),
			Query:         convertAcceptedValuesQueryToV1(arm.AcceptedValues.GetQuery()),
		}}
	case *storepb.QualityRuleConfig_Range:
		converted.Config = &v1pb.QualityRuleConfig_Range{Range: &v1pb.RangeConfig{
			Column:        arm.Range.GetColumn(),
			Min:           copyPtr(arm.Range.Min),
			Max:           copyPtr(arm.Range.Max),
			Inclusive:     arm.Range.GetInclusive(),
			FailThreshold: copyPtr(arm.Range.FailThreshold),
			WarnThreshold: copyPtr(arm.Range.WarnThreshold),
		}}
	case *storepb.QualityRuleConfig_Regex:
		converted.Config = &v1pb.QualityRuleConfig_Regex{Regex: &v1pb.RegexConfig{
			Column:        arm.Regex.GetColumn(),
			Pattern:       arm.Regex.GetPattern(),
			FailThreshold: copyPtr(arm.Regex.FailThreshold),
			WarnThreshold: copyPtr(arm.Regex.WarnThreshold),
		}}
	case *storepb.QualityRuleConfig_StringLength:
		converted.Config = &v1pb.QualityRuleConfig_StringLength{StringLength: &v1pb.StringLengthConfig{
			Column:        arm.StringLength.GetColumn(),
			MinLen:        copyPtr(arm.StringLength.MinLen),
			MaxLen:        copyPtr(arm.StringLength.MaxLen),
			FailThreshold: copyPtr(arm.StringLength.FailThreshold),
			WarnThreshold: copyPtr(arm.StringLength.WarnThreshold),
		}}
	case *storepb.QualityRuleConfig_ReferentialIntegrity:
		converted.Config = &v1pb.QualityRuleConfig_ReferentialIntegrity{ReferentialIntegrity: &v1pb.ReferentialIntegrityConfig{
			ChildColumn:   arm.ReferentialIntegrity.GetChildColumn(),
			ParentTable:   arm.ReferentialIntegrity.GetParentTable(),
			ParentColumn:  arm.ReferentialIntegrity.GetParentColumn(),
			AllowNull:     arm.ReferentialIntegrity.GetAllowNull(),
			FailThreshold: copyPtr(arm.ReferentialIntegrity.FailThreshold),
			WarnThreshold: copyPtr(arm.ReferentialIntegrity.WarnThreshold),
		}}
	case *storepb.QualityRuleConfig_CrossColumn:
		converted.Config = &v1pb.QualityRuleConfig_CrossColumn{CrossColumn: &v1pb.CrossColumnConfig{
			LeftColumn:    arm.CrossColumn.GetLeftColumn(),
			RightColumn:   arm.CrossColumn.GetRightColumn(),
			Op:            v1pb.QualityComparisonOperator(arm.CrossColumn.GetOp()),
			Tolerance:     copyPtr(arm.CrossColumn.Tolerance),
			FailThreshold: copyPtr(arm.CrossColumn.FailThreshold),
			WarnThreshold: copyPtr(arm.CrossColumn.WarnThreshold),
		}}
	case *storepb.QualityRuleConfig_Freshness:
		converted.Config = &v1pb.QualityRuleConfig_Freshness{Freshness: &v1pb.FreshnessConfig{
			TimestampColumn: arm.Freshness.GetTimestampColumn(),
			MaxLagSeconds:   arm.Freshness.GetMaxLagSeconds(),
			WarnLagSeconds:  copyPtr(arm.Freshness.WarnLagSeconds),
		}}
	case *storepb.QualityRuleConfig_CustomSql:
		converted.Config = &v1pb.QualityRuleConfig_CustomSql{CustomSql: &v1pb.CustomSQLConfig{
			Sql:           arm.CustomSql.GetSql(),
			FailThreshold: copyPtr(arm.CustomSql.FailThreshold),
			WarnThreshold: copyPtr(arm.CustomSql.WarnThreshold),
		}}
	case *storepb.QualityRuleConfig_CelExpression:
		converted.Config = &v1pb.QualityRuleConfig_CelExpression{CelExpression: &v1pb.CelExpressionConfig{
			Expression:    arm.CelExpression.GetExpression(),
			Columns:       append([]string(nil), arm.CelExpression.GetColumns()...),
			SampleRows:    arm.CelExpression.GetSampleRows(),
			FailThreshold: copyPtr(arm.CelExpression.FailThreshold),
			WarnThreshold: copyPtr(arm.CelExpression.WarnThreshold),
		}}
	case *storepb.QualityRuleConfig_SchemaDrift:
		converted.Config = &v1pb.QualityRuleConfig_SchemaDrift{SchemaDrift: &v1pb.SchemaDriftConfig{
			ExpectedColumns:   convertSchemaDriftColumnsToV1(arm.SchemaDrift.GetExpectedColumns()),
			CheckTypes:        copyPtr(arm.SchemaDrift.CheckTypes),
			CheckOrder:        arm.SchemaDrift.GetCheckOrder(),
			AllowExtraColumns: arm.SchemaDrift.GetAllowExtraColumns(),
			FailThreshold:     copyPtr(arm.SchemaDrift.FailThreshold),
			WarnThreshold:     copyPtr(arm.SchemaDrift.WarnThreshold),
		}}
	case *storepb.QualityRuleConfig_GroupCheck:
		converted.Config = &v1pb.QualityRuleConfig_GroupCheck{GroupCheck: &v1pb.GroupCheckConfig{
			Columns:         append([]string(nil), arm.GroupCheck.GetColumns()...),
			MinRowsPerGroup: copyPtr(arm.GroupCheck.MinRowsPerGroup),
			MaxRowsPerGroup: copyPtr(arm.GroupCheck.MaxRowsPerGroup),
			FailThreshold:   copyPtr(arm.GroupCheck.FailThreshold),
			WarnThreshold:   copyPtr(arm.GroupCheck.WarnThreshold),
		}}
	case *storepb.QualityRuleConfig_Aggregate:
		converted.Config = &v1pb.QualityRuleConfig_Aggregate{Aggregate: &v1pb.AggregateConfig{
			Column:     arm.Aggregate.GetColumn(),
			Function:   v1pb.QualityAggregateFunction(arm.Aggregate.GetFunction()),
			Percentile: copyPtr(arm.Aggregate.Percentile),
			Min:        copyPtr(arm.Aggregate.Min),
			Max:        copyPtr(arm.Aggregate.Max),
			WarnMin:    copyPtr(arm.Aggregate.WarnMin),
			WarnMax:    copyPtr(arm.Aggregate.WarnMax),
			Inclusive:  arm.Aggregate.GetInclusive(),
		}}
	case *storepb.QualityRuleConfig_CrossTable:
		converted.Config = &v1pb.QualityRuleConfig_CrossTable{CrossTable: &v1pb.CrossTableConfig{
			Reference:     convertCrossTableReferenceToV1(arm.CrossTable.GetReference()),
			LeftFunction:  v1pb.QualityAggregateFunction(arm.CrossTable.GetLeftFunction()),
			LeftColumn:    arm.CrossTable.GetLeftColumn(),
			RightFunction: v1pb.QualityAggregateFunction(arm.CrossTable.GetRightFunction()),
			RightColumn:   arm.CrossTable.GetRightColumn(),
			Tolerance:     copyPtr(arm.CrossTable.Tolerance),
			FailThreshold: copyPtr(arm.CrossTable.FailThreshold),
			WarnThreshold: copyPtr(arm.CrossTable.WarnThreshold),
			RightFilter:   convertQualityFilterToV1(arm.CrossTable.GetRightFilter()),
		}}
	case *storepb.QualityRuleConfig_StandardCode:
		converted.Config = &v1pb.QualityRuleConfig_StandardCode{StandardCode: &v1pb.StandardCodeConfig{
			Column:        arm.StandardCode.GetColumn(),
			Standard:      v1pb.QualityStandardCode(arm.StandardCode.GetStandard()),
			AllowNull:     arm.StandardCode.GetAllowNull(),
			SampleRows:    arm.StandardCode.GetSampleRows(),
			CodeTable:     arm.StandardCode.GetCodeTable(),
			FailThreshold: copyPtr(arm.StandardCode.FailThreshold),
			WarnThreshold: copyPtr(arm.StandardCode.WarnThreshold),
		}}
	case *storepb.QualityRuleConfig_SegmentCheck:
		converted.Config = &v1pb.QualityRuleConfig_SegmentCheck{SegmentCheck: &v1pb.SegmentCheckConfig{
			Columns:        append([]string(nil), arm.SegmentCheck.GetColumns()...),
			BaselineRuns:   arm.SegmentCheck.GetBaselineRuns(),
			MinOccurrences: arm.SegmentCheck.GetMinOccurrences(),
			FailThreshold:  copyPtr(arm.SegmentCheck.FailThreshold),
			WarnThreshold:  copyPtr(arm.SegmentCheck.WarnThreshold),
		}}
	case nil:
	default:
	}
	return converted
}

// convertQualityRuleSamplingFromV1 copies the sampling intent into the stored
// shape. A nil (or unrecognized) method means the check reads every filtered row.
func convertQualityRuleSamplingFromV1(sampling *v1pb.QualityRuleSampling) *storepb.QualityRuleSampling {
	if sampling == nil {
		return nil
	}
	switch method := sampling.GetMethod().(type) {
	case *v1pb.QualityRuleSampling_MaxRows:
		return &storepb.QualityRuleSampling{Method: &storepb.QualityRuleSampling_MaxRows{MaxRows: method.MaxRows}}
	case *v1pb.QualityRuleSampling_Percent:
		return &storepb.QualityRuleSampling{Method: &storepb.QualityRuleSampling_Percent{Percent: method.Percent}}
	case nil:
		return nil
	default:
		return nil
	}
}

// convertQualityRuleConfigFromV1 converts the public rule parameters into the
// stored shape.
func convertQualityRuleConfigFromV1(config *v1pb.QualityRuleConfig) *storepb.QualityRuleConfig {
	if config == nil {
		return nil
	}
	converted := &storepb.QualityRuleConfig{
		ThresholdMetric: storepb.QualityThresholdMetric(config.GetThresholdMetric()),
		Filter:          convertQualityFilterFromV1(config.GetFilter()),
		OnEmpty:         storepb.QualityEmptyBehavior(config.GetOnEmpty()),
		TimeoutSeconds:  config.GetTimeoutSeconds(),
		Sampling:        convertQualityRuleSamplingFromV1(config.GetSampling()),
		ThresholdMode:   storepb.QualityThresholdMode(config.GetThresholdMode()),
		Baseline:        convertQualityBaselineFromV1(config.GetBaseline()),
	}
	switch arm := config.GetConfig().(type) {
	case *v1pb.QualityRuleConfig_RowCount:
		converted.Config = &storepb.QualityRuleConfig_RowCount{RowCount: &storepb.RowCountConfig{
			MinRows:     copyPtr(arm.RowCount.MinRows),
			MaxRows:     copyPtr(arm.RowCount.MaxRows),
			ExactRows:   copyPtr(arm.RowCount.ExactRows),
			WarnMinRows: copyPtr(arm.RowCount.WarnMinRows),
			WarnMaxRows: copyPtr(arm.RowCount.WarnMaxRows),
		}}
	case *v1pb.QualityRuleConfig_RowCountChange:
		converted.Config = &storepb.QualityRuleConfig_RowCountChange{RowCountChange: &storepb.RowCountChangeConfig{
			MaxIncreasePct:  copyPtr(arm.RowCountChange.MaxIncreasePct),
			MaxDecreasePct:  copyPtr(arm.RowCountChange.MaxDecreasePct),
			WarnIncreasePct: copyPtr(arm.RowCountChange.WarnIncreasePct),
			WarnDecreasePct: copyPtr(arm.RowCountChange.WarnDecreasePct),
		}}
	case *v1pb.QualityRuleConfig_NullPercent:
		converted.Config = &storepb.QualityRuleConfig_NullPercent{NullPercent: &storepb.NullPercentConfig{
			Column:        arm.NullPercent.GetColumn(),
			MaxNullCount:  copyPtr(arm.NullPercent.MaxNullCount),
			WarnNullCount: copyPtr(arm.NullPercent.WarnNullCount),
			MaxNullPct:    copyPtr(arm.NullPercent.MaxNullPct),
			WarnNullPct:   copyPtr(arm.NullPercent.WarnNullPct),
			NullValues:    append([]string(nil), arm.NullPercent.GetNullValues()...),
		}}
	case *v1pb.QualityRuleConfig_Unique:
		converted.Config = &storepb.QualityRuleConfig_Unique{Unique: &storepb.UniqueConfig{
			Column:        arm.Unique.GetColumn(),
			CountNulls:    arm.Unique.GetCountNulls(),
			FailThreshold: copyPtr(arm.Unique.FailThreshold),
			WarnThreshold: copyPtr(arm.Unique.WarnThreshold),
		}}
	case *v1pb.QualityRuleConfig_UniqueCombination:
		converted.Config = &storepb.QualityRuleConfig_UniqueCombination{UniqueCombination: &storepb.UniqueCombinationConfig{
			Columns:       append([]string(nil), arm.UniqueCombination.GetColumns()...),
			AllColumns:    arm.UniqueCombination.GetAllColumns(),
			CountNulls:    arm.UniqueCombination.GetCountNulls(),
			FailThreshold: copyPtr(arm.UniqueCombination.FailThreshold),
			WarnThreshold: copyPtr(arm.UniqueCombination.WarnThreshold),
		}}
	case *v1pb.QualityRuleConfig_AcceptedValues:
		converted.Config = &storepb.QualityRuleConfig_AcceptedValues{AcceptedValues: &storepb.AcceptedValuesConfig{
			Column:        arm.AcceptedValues.GetColumn(),
			Values:        append([]string(nil), arm.AcceptedValues.GetValues()...),
			AllowNull:     arm.AcceptedValues.GetAllowNull(),
			FailThreshold: copyPtr(arm.AcceptedValues.FailThreshold),
			WarnThreshold: copyPtr(arm.AcceptedValues.WarnThreshold),
			Field:         arm.AcceptedValues.GetField(),
			Query:         convertAcceptedValuesQueryFromV1(arm.AcceptedValues.GetQuery()),
		}}
	case *v1pb.QualityRuleConfig_Range:
		converted.Config = &storepb.QualityRuleConfig_Range{Range: &storepb.RangeConfig{
			Column:        arm.Range.GetColumn(),
			Min:           copyPtr(arm.Range.Min),
			Max:           copyPtr(arm.Range.Max),
			Inclusive:     arm.Range.GetInclusive(),
			FailThreshold: copyPtr(arm.Range.FailThreshold),
			WarnThreshold: copyPtr(arm.Range.WarnThreshold),
		}}
	case *v1pb.QualityRuleConfig_Regex:
		converted.Config = &storepb.QualityRuleConfig_Regex{Regex: &storepb.RegexConfig{
			Column:        arm.Regex.GetColumn(),
			Pattern:       arm.Regex.GetPattern(),
			FailThreshold: copyPtr(arm.Regex.FailThreshold),
			WarnThreshold: copyPtr(arm.Regex.WarnThreshold),
		}}
	case *v1pb.QualityRuleConfig_StringLength:
		converted.Config = &storepb.QualityRuleConfig_StringLength{StringLength: &storepb.StringLengthConfig{
			Column:        arm.StringLength.GetColumn(),
			MinLen:        copyPtr(arm.StringLength.MinLen),
			MaxLen:        copyPtr(arm.StringLength.MaxLen),
			FailThreshold: copyPtr(arm.StringLength.FailThreshold),
			WarnThreshold: copyPtr(arm.StringLength.WarnThreshold),
		}}
	case *v1pb.QualityRuleConfig_ReferentialIntegrity:
		converted.Config = &storepb.QualityRuleConfig_ReferentialIntegrity{ReferentialIntegrity: &storepb.ReferentialIntegrityConfig{
			ChildColumn:   arm.ReferentialIntegrity.GetChildColumn(),
			ParentTable:   arm.ReferentialIntegrity.GetParentTable(),
			ParentColumn:  arm.ReferentialIntegrity.GetParentColumn(),
			AllowNull:     arm.ReferentialIntegrity.GetAllowNull(),
			FailThreshold: copyPtr(arm.ReferentialIntegrity.FailThreshold),
			WarnThreshold: copyPtr(arm.ReferentialIntegrity.WarnThreshold),
		}}
	case *v1pb.QualityRuleConfig_CrossColumn:
		converted.Config = &storepb.QualityRuleConfig_CrossColumn{CrossColumn: &storepb.CrossColumnConfig{
			LeftColumn:    arm.CrossColumn.GetLeftColumn(),
			RightColumn:   arm.CrossColumn.GetRightColumn(),
			Op:            storepb.QualityComparisonOperator(arm.CrossColumn.GetOp()),
			Tolerance:     copyPtr(arm.CrossColumn.Tolerance),
			FailThreshold: copyPtr(arm.CrossColumn.FailThreshold),
			WarnThreshold: copyPtr(arm.CrossColumn.WarnThreshold),
		}}
	case *v1pb.QualityRuleConfig_Freshness:
		converted.Config = &storepb.QualityRuleConfig_Freshness{Freshness: &storepb.FreshnessConfig{
			TimestampColumn: arm.Freshness.GetTimestampColumn(),
			MaxLagSeconds:   arm.Freshness.GetMaxLagSeconds(),
			WarnLagSeconds:  copyPtr(arm.Freshness.WarnLagSeconds),
		}}
	case *v1pb.QualityRuleConfig_CustomSql:
		converted.Config = &storepb.QualityRuleConfig_CustomSql{CustomSql: &storepb.CustomSQLConfig{
			Sql:           arm.CustomSql.GetSql(),
			FailThreshold: copyPtr(arm.CustomSql.FailThreshold),
			WarnThreshold: copyPtr(arm.CustomSql.WarnThreshold),
		}}
	case *v1pb.QualityRuleConfig_CelExpression:
		converted.Config = &storepb.QualityRuleConfig_CelExpression{CelExpression: &storepb.CelExpressionConfig{
			Expression:    arm.CelExpression.GetExpression(),
			Columns:       append([]string(nil), arm.CelExpression.GetColumns()...),
			SampleRows:    arm.CelExpression.GetSampleRows(),
			FailThreshold: copyPtr(arm.CelExpression.FailThreshold),
			WarnThreshold: copyPtr(arm.CelExpression.WarnThreshold),
		}}
	case *v1pb.QualityRuleConfig_SchemaDrift:
		converted.Config = &storepb.QualityRuleConfig_SchemaDrift{SchemaDrift: &storepb.SchemaDriftConfig{
			ExpectedColumns:   convertSchemaDriftColumnsFromV1(arm.SchemaDrift.GetExpectedColumns()),
			CheckTypes:        copyPtr(arm.SchemaDrift.CheckTypes),
			CheckOrder:        arm.SchemaDrift.GetCheckOrder(),
			AllowExtraColumns: arm.SchemaDrift.GetAllowExtraColumns(),
			FailThreshold:     copyPtr(arm.SchemaDrift.FailThreshold),
			WarnThreshold:     copyPtr(arm.SchemaDrift.WarnThreshold),
		}}
	case *v1pb.QualityRuleConfig_GroupCheck:
		converted.Config = &storepb.QualityRuleConfig_GroupCheck{GroupCheck: &storepb.GroupCheckConfig{
			Columns:         append([]string(nil), arm.GroupCheck.GetColumns()...),
			MinRowsPerGroup: copyPtr(arm.GroupCheck.MinRowsPerGroup),
			MaxRowsPerGroup: copyPtr(arm.GroupCheck.MaxRowsPerGroup),
			FailThreshold:   copyPtr(arm.GroupCheck.FailThreshold),
			WarnThreshold:   copyPtr(arm.GroupCheck.WarnThreshold),
		}}
	case *v1pb.QualityRuleConfig_Aggregate:
		converted.Config = &storepb.QualityRuleConfig_Aggregate{Aggregate: &storepb.AggregateConfig{
			Column:     arm.Aggregate.GetColumn(),
			Function:   storepb.QualityAggregateFunction(arm.Aggregate.GetFunction()),
			Percentile: copyPtr(arm.Aggregate.Percentile),
			Min:        copyPtr(arm.Aggregate.Min),
			Max:        copyPtr(arm.Aggregate.Max),
			WarnMin:    copyPtr(arm.Aggregate.WarnMin),
			WarnMax:    copyPtr(arm.Aggregate.WarnMax),
			Inclusive:  arm.Aggregate.GetInclusive(),
		}}
	case *v1pb.QualityRuleConfig_CrossTable:
		converted.Config = &storepb.QualityRuleConfig_CrossTable{CrossTable: &storepb.CrossTableConfig{
			Reference:     convertCrossTableReferenceFromV1(arm.CrossTable.GetReference()),
			LeftFunction:  storepb.QualityAggregateFunction(arm.CrossTable.GetLeftFunction()),
			LeftColumn:    arm.CrossTable.GetLeftColumn(),
			RightFunction: storepb.QualityAggregateFunction(arm.CrossTable.GetRightFunction()),
			RightColumn:   arm.CrossTable.GetRightColumn(),
			Tolerance:     copyPtr(arm.CrossTable.Tolerance),
			FailThreshold: copyPtr(arm.CrossTable.FailThreshold),
			WarnThreshold: copyPtr(arm.CrossTable.WarnThreshold),
			RightFilter:   convertQualityFilterFromV1(arm.CrossTable.GetRightFilter()),
		}}
	case *v1pb.QualityRuleConfig_StandardCode:
		converted.Config = &storepb.QualityRuleConfig_StandardCode{StandardCode: &storepb.StandardCodeConfig{
			Column:        arm.StandardCode.GetColumn(),
			Standard:      storepb.QualityStandardCode(arm.StandardCode.GetStandard()),
			AllowNull:     arm.StandardCode.GetAllowNull(),
			SampleRows:    arm.StandardCode.GetSampleRows(),
			CodeTable:     arm.StandardCode.GetCodeTable(),
			FailThreshold: copyPtr(arm.StandardCode.FailThreshold),
			WarnThreshold: copyPtr(arm.StandardCode.WarnThreshold),
		}}
	case *v1pb.QualityRuleConfig_SegmentCheck:
		converted.Config = &storepb.QualityRuleConfig_SegmentCheck{SegmentCheck: &storepb.SegmentCheckConfig{
			Columns:        append([]string(nil), arm.SegmentCheck.GetColumns()...),
			BaselineRuns:   arm.SegmentCheck.GetBaselineRuns(),
			MinOccurrences: arm.SegmentCheck.GetMinOccurrences(),
			FailThreshold:  copyPtr(arm.SegmentCheck.FailThreshold),
			WarnThreshold:  copyPtr(arm.SegmentCheck.WarnThreshold),
		}}
	case nil:
	default:
	}
	return converted
}

// convertAcceptedValuesQueryToV1 copies the accepted values query source; nil
// stays nil so a fixed-list rule carries no source object.
func convertAcceptedValuesQueryToV1(query *storepb.AcceptedValuesQuery) *v1pb.AcceptedValuesQuery {
	if query == nil {
		return nil
	}
	return &v1pb.AcceptedValuesQuery{
		Sql:         query.GetSql(),
		ValueColumn: query.GetValueColumn(),
	}
}

// convertAcceptedValuesQueryFromV1 copies the public accepted values query
// source into the stored shape; nil stays nil.
func convertAcceptedValuesQueryFromV1(query *v1pb.AcceptedValuesQuery) *storepb.AcceptedValuesQuery {
	if query == nil {
		return nil
	}
	return &storepb.AcceptedValuesQuery{
		Sql:         query.GetSql(),
		ValueColumn: query.GetValueColumn(),
	}
}
