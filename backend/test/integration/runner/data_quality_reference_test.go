//go:build integration

package runner

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// TestResolveQualityReferenceRealServerIntegration covers the one read that turns
// a public citation number into the entity a hover card opens, for all four kinds.
// The number's kind is never written by the caller: the quality_numbered_entity
// view answers it, and the route comes from the server.
func TestResolveQualityReferenceRealServerIntegration(t *testing.T) {
	fixture := setupQualityMySQLFixture(t, false)
	ctx := fixture.ctx
	admin := fixture.env.AdminToken()

	resolve := func(number int64) (*v1pb.QualityReference, error) {
		resp, err := fixture.dataQuality.ResolveQualityReference(ctx,
			withToken(admin, &v1pb.ResolveQualityReferenceRequest{Parent: "workspaces/-", Number: number}))
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	}

	// A check: created through the public API, so its number comes from the row
	// default like every other write path.
	rule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		fixture.usersGUID, &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_SchemaDrift{
			SchemaDrift: &v1pb.SchemaDriftConfig{},
		}})
	require.Greater(t, rule.GetNumber(), int64(0), "a created check carries its citation number")

	reference, err := resolve(rule.GetNumber())
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_RULE, reference.GetKind())
	require.Equal(t, rule.GetName(), reference.GetName())
	require.Equal(t, "/data-quality/rules/"+rule.GetName(), reference.GetRoute())
	require.Contains(t, reference.GetDisplay(), rule.GetTitle())
	require.NotNil(t, reference.GetCheck(), "a check reference carries its own detail")

	// A run: planned by the public run path, so the number is what a report cites.
	execution := fixture.runToCompletion(t, rule.GetName())
	require.Greater(t, execution.GetNumber(), int64(0), "a planned run carries its citation number")
	reference, err = resolve(execution.GetNumber())
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_EXECUTION, reference.GetKind())
	require.Equal(t, execution.GetName(), reference.GetName())
	require.Equal(t, "/data-quality/executions/"+execution.GetName(), reference.GetRoute())
	require.NotNil(t, reference.GetExecution())
	require.Contains(t, reference.GetDisplay(), "PASS", "the run's label states its verdict")

	// An issue: the schema-drift check never fails, so the row is opened directly.
	// An issue is born with its number like every other numbered row.
	ruleRow, err := fixture.env.Store.GetQualityRule(ctx, &store.FindQualityRuleMessage{
		ResourceID: ptrString(resourceIDFromName(rule.GetName())),
	})
	require.NoError(t, err)
	require.NotNil(t, ruleRow)
	now := time.Now().UTC()
	issue, err := fixture.env.Store.OpenQualityIssue(ctx, &store.QualityIssueMessage{
		RuleID:      ruleRow.ID,
		TargetGUID:  fixture.usersGUID,
		TargetType:  storepb.MetaType_TABLE,
		Status:      storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN,
		Severity:    storepb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		FirstSeenAt: now,
		LastSeenAt:  now,
	})
	require.NoError(t, err)
	require.NotNil(t, issue)
	require.Greater(t, issue.Number, int64(0), "an opened issue carries its citation number")
	reference, err = resolve(issue.Number)
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_ISSUE, reference.GetKind())
	require.True(t, strings.HasSuffix(reference.GetName(), "/qualityIssues/"+issue.ResourceID))
	require.NotNil(t, reference.GetIssue())
	require.Equal(t, v1pb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN, reference.GetIssue().GetStatus())

	// A draft: queued directly, with no proposing agent, so it opens the review
	// queue rather than an agent's own draft page.
	suggestion := fixture.seedSuggestion(t, storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		qualityDraftSuggestionPayload("row count draft"))
	require.Greater(t, suggestion.Number, int64(0), "a queued draft carries its citation number")
	reference, err = resolve(suggestion.Number)
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_SUGGESTION, reference.GetKind())
	require.Equal(t, "/data-quality/suggestions", reference.GetRoute())
	require.Contains(t, reference.GetDisplay(), "row count draft")
	require.NotNil(t, reference.GetSuggestion())

	// An unknown number is NotFound, like an unreadable one: the call cannot be used
	// to probe for entities.
	_, err = resolve(987654321)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	// A number must be positive, and the parent must be this workspace.
	_, err = resolve(0)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = fixture.dataQuality.ResolveQualityReference(ctx,
		withToken(admin, &v1pb.ResolveQualityReferenceRequest{Parent: "workspaces/other", Number: rule.GetNumber()}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// The permission matrix: a plain member keeps the read baseline, so an issue, a
	// run and a check resolve, while a draft needs the suggest permission and its
	// scoped grant — a member without it gets NotFound, not PermissionDenied, so the
	// call cannot be used to probe for drafts.
	_, memberToken := createQualityAgentTestMember(t, fixture, "reference-member")
	memberResolve := func(number int64) (*v1pb.QualityReference, error) {
		resp, err := fixture.dataQuality.ResolveQualityReference(ctx,
			withToken(memberToken, &v1pb.ResolveQualityReferenceRequest{Parent: "workspaces/-", Number: number}))
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	}
	memberReference, err := memberResolve(issue.Number)
	require.NoError(t, err, "an issue is part of the member read baseline")
	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_ISSUE, memberReference.GetKind())
	memberReference, err = memberResolve(execution.GetNumber())
	require.NoError(t, err, "a run is part of the member read baseline")
	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_EXECUTION, memberReference.GetKind())
	_, err = memberResolve(suggestion.Number)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "a draft outside the member's suggest scope is NotFound")

	// An archived check keeps its number: archiving retires the check, not its
	// history or the references a report already made to it.
	archived := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_SchemaDrift{
			SchemaDrift: &v1pb.SchemaDriftConfig{},
		}})
	_, err = fixture.dataQuality.DeleteQualityRule(ctx,
		withToken(admin, &v1pb.DeleteQualityRuleRequest{Name: archived.GetName()}))
	require.NoError(t, err, "archive the check")
	reference, err = resolve(archived.GetNumber())
	require.NoError(t, err, "an archived check still resolves")
	require.Equal(t, v1pb.QualityReferenceKind_QUALITY_REFERENCE_KIND_RULE, reference.GetKind())
	require.Equal(t, v1pb.QualityRuleState_QUALITY_RULE_STATE_ARCHIVED, reference.GetCheck().GetState())
}
