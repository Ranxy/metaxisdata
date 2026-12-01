package server

import (
	"context"
	"fmt"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentrunner"
	"github.com/Ranxy/metaxisdata/backend/component/llm"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// qualityTriageContext reads the bounded table context a triage wake needs. It is
// wired into the agent engine so the engine package does not depend on the whole store.
type qualityTriageContext struct {
	store        *store.Store
	now          func() time.Time
	loadSettings func(ctx context.Context) (dataquality.Settings, error)
}

// ReadTableContext loads the registry schema, stored profiles, accepted semantic
// labels and lineage degree of one target. It never reads sample rows.
func (c *qualityTriageContext) ReadTableContext(ctx context.Context, targetGUID string, targetType storepb.MetaType) (*agentrunner.TableContext, error) {
	resolution, err := dataquality.ResolveTarget(ctx, c.store, targetGUID, targetType)
	if err != nil {
		return nil, err
	}
	settings, err := c.loadSettings(ctx)
	if err != nil {
		return nil, err
	}
	target := resolution.Target
	context := &agentrunner.TableContext{
		TargetGUID:       targetGUID,
		TargetType:       targetType.String(),
		Engine:           target.Engine.String(),
		Instance:         target.InstanceResourceID,
		Database:         target.Database,
		Schema:           target.Schema,
		Object:           target.Table,
		AllowedRuleTypes: triageAllowedRuleTypes(targetType, target.Engine),
	}
	keyColumns := make(map[string]bool, len(target.KeyColumns))
	for _, column := range target.KeyColumns {
		keyColumns[column] = true
	}
	for _, column := range target.Columns {
		if len(context.Columns) >= maxTriageContextColumns {
			break
		}
		enumValues, enumValuesTruncated := triageEnumValues(column.EnumValues)
		context.Columns = append(context.Columns, agentrunner.TableContextColumn{
			Name:                column.Name,
			Type:                column.Type,
			Nullable:            column.Nullable,
			Key:                 keyColumns[column.Name],
			EnumValues:          enumValues,
			EnumValuesTruncated: enumValuesTruncated,
		})
	}
	profiles, err := c.store.ListColumnProfiles(ctx, &store.FindColumnProfileMessage{
		TableGUID: &targetGUID,
		TableType: &targetType,
	})
	if err != nil {
		return nil, err
	}
	for _, profile := range profiles {
		if len(context.Profiles) >= maxTriageContextProfiles {
			break
		}
		summary := agentrunner.TableContextProfile{
			Column:        profile.ColumnName,
			DistinctCount: profile.Profile.GetDistinctCount(),
			ProfiledAt:    profile.ProfiledAt.UTC().Format(time.RFC3339),
		}
		if total := profile.Profile.GetTotalRows(); total > 0 {
			summary.NullFraction = float32(float64(profile.Profile.GetNullCount()) / float64(total))
		}
		// Raw extremes and frequent values can be personal data. Only the statistics are
		// sent by default; the workspace's existing opt-in gates the values, exactly as the
		// other LLM analysis paths do.
		if settings.SendSampleValuesToLLM {
			summary.Min = profile.Profile.GetMinValue()
			summary.Max = profile.Profile.GetMaxValue()
			if values := profile.Profile.GetTopValues(); len(values) > 0 {
				top := ""
				for index, value := range values {
					if index >= 5 {
						break
					}
					if index > 0 {
						top += ", "
					}
					top += value.GetValue()
				}
				summary.TopValues = top
			}
		}
		context.Profiles = append(context.Profiles, summary)
	}
	labels, err := c.store.ListColumnSemanticLabels(ctx, &store.FindColumnSemanticLabelMessage{
		TableGUID: &targetGUID,
		TableType: &targetType,
	})
	if err != nil {
		return nil, err
	}
	for _, label := range labels {
		if label.Status != storepb.QualityLabelStatus_QUALITY_LABEL_STATUS_ACCEPTED {
			continue
		}
		if context.Labels == nil {
			context.Labels = map[string]string{}
		}
		context.Labels[label.ColumnName] = label.Label.String()
	}
	counts, err := c.store.CountColumnLineageByGUID(ctx, []string{targetGUID})
	if err != nil {
		return nil, err
	}
	if count := counts[targetGUID]; count != nil {
		context.Upstream = count.Upstream
		context.Downstream = count.Downstream
	}
	now := c.now()
	changes, err := c.store.ListMetaRegistrySchemaChangeTimes(ctx,
		[]store.MetaGUIDKey{{GUID: targetGUID, ObjectType: targetType}},
		now.Add(-7*24*time.Hour), now)
	if err != nil {
		return nil, err
	}
	for _, changedAt := range changes {
		context.SchemaStale = !changedAt.IsZero()
	}
	return context, nil
}

// Bounds of the triage context: enough to reason about a table, small enough not to
// flood the model context or the tool result.
const (
	maxTriageContextColumns  = 100
	maxTriageContextProfiles = 100
	// maxTriageContextEnumValues bounds one column's labels in the triage context,
	// and maxTriageContextEnumLabelBytes one label; a large enum must not bloat the
	// tool result the model reads.
	maxTriageContextEnumValues     = 32
	maxTriageContextEnumLabelBytes = 128
)

// triageEnumValues bounds the labels one column contributes to the triage
// context and reports whether anything was left out.
func triageEnumValues(values []string) ([]string, bool) {
	if len(values) == 0 {
		return nil, false
	}
	limit := min(len(values), maxTriageContextEnumValues)
	trimmed := make([]string, 0, limit)
	for _, value := range values[:limit] {
		if len(value) > maxTriageContextEnumLabelBytes {
			continue
		}
		trimmed = append(trimmed, value)
	}
	truncated := len(values) > limit || len(trimmed) < limit
	if len(trimmed) == 0 {
		return nil, truncated
	}
	return trimmed, truncated
}

// qualityDraftChecks drafts checks through the shared Suggester, so the drafts land in
// the suggestion review queue exactly like a person's request would.
type qualityDraftChecks struct {
	suggester *dataquality.Suggester
	store     *store.Store
}

// DraftChecks drafts checks for one target from a natural-language intent. The write
// is attributed to the agent's principal, which is also how the agent's own provider
// and model are resolved: a triage wake drafts on the model the agent was configured
// with, not on a workspace default. The drafting call's model usage is returned with
// the result so the wake records it on the tool's transcript row; a call that
// reported no usage returns nil.
func (d *qualityDraftChecks) DraftChecks(ctx context.Context, targetGUID string, targetType storepb.MetaType, columns []string, intent string, createdBy int32) ([]agentrunner.DraftedCheck, []dataquality.DraftRejection, *storepb.QualitySuggestionQueueSummary, *llm.Usage, error) {
	agent, err := d.store.GetQualityAgentByPrincipalID(ctx, int(createdBy))
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if agent == nil {
		return nil, nil, nil, nil, common.Errorf(common.NotFound, "principal %d is not a quality agent", createdBy)
	}
	config, settings, err := d.suggester.ResolveAgentConfig(ctx, agent)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	createdByPointer := createdBy
	queued, summary, rejections, diagnostic, err := d.suggester.Draft(ctx, config, dataquality.LimitsFromSettings(settings),
		targetGUID, targetType, columns, intent, "", false, &createdByPointer)
	usage := diagnosticUsage(diagnostic)
	if err != nil {
		if diagnostic != nil && diagnostic.GetErrorCode() != "" {
			return nil, nil, nil, usage, fmt.Errorf("%w (%s)", err, diagnostic.GetErrorCode())
		}
		return nil, nil, nil, usage, err
	}
	return draftedChecks(queued), rejections, summary, usage, nil
}

// diagnosticUsage turns the usage a drafting call reported into the value the tool
// records. The completion diagnostic is filled on success as well as failure, so a
// call whose answer was rejected still counts its spend.
func diagnosticUsage(diagnostic *storepb.QualityLLMDiagnostic) *llm.Usage {
	if diagnostic == nil ||
		(diagnostic.GetPromptTokens() == 0 && diagnostic.GetCompletionTokens() == 0 && diagnostic.GetTotalTokens() == 0) {
		return nil
	}
	return &llm.Usage{
		PromptTokens:     diagnostic.GetPromptTokens(),
		CompletionTokens: diagnostic.GetCompletionTokens(),
		TotalTokens:      diagnostic.GetTotalTokens(),
	}
}

// draftedChecks names each draft a drafting call queued, not only its title: the model
// must be able to flag or withdraw a proposal it just created without a second read of
// the queue. A config this build cannot map keeps an empty ruleType instead of failing
// the whole result.
func draftedChecks(queued []*store.QualitySuggestionMessage) []agentrunner.DraftedCheck {
	drafts := make([]agentrunner.DraftedCheck, 0, len(queued))
	for _, suggestion := range queued {
		draft := agentrunner.DraftedCheck{
			ID:         "qualitySuggestions/" + suggestion.ResourceID,
			Number:     suggestion.Number,
			Title:      suggestion.Payload.GetRule().GetTitle(),
			Confidence: suggestion.Confidence,
		}
		if ruleType, ok := dataquality.RuleTypeForDraftConfig(suggestion.Payload.GetRule().GetConfig()); ok {
			draft.RuleType = dataquality.RuleTypeShortName(ruleType)
		}
		drafts = append(drafts, draft)
	}
	return drafts
}

// triageAllowedRuleTypes renders the check types draft_checks can propose on a
// target: the vocabulary the drafting prompt offers, short-named as the rest of the
// model-facing surface spells it. It is deliberately narrower than the rule types
// that can run there — a view runs custom SQL and schema drift but neither is ever
// drafted — so the field cannot contradict the drafting tool's own contract.
func triageAllowedRuleTypes(metaType storepb.MetaType, engine storepb.Engine) []string {
	types := dataquality.DraftableRuleTypes(metaType, engine)
	if len(types) == 0 {
		return nil
	}
	names := make([]string, 0, len(types))
	for _, ruleType := range types {
		names = append(names, dataquality.RuleTypeShortName(ruleType))
	}
	return names
}
