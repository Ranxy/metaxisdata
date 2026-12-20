//go:build integration

package runner

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	apiv1 "github.com/Ranxy/metaxisdata/backend/api/v1"
	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/schedule"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

// qualityFixture is one MySQL instance the data-quality scenarios own. Every
// test gets its own instance, source database and table GUIDs, so the rules,
// runs, issues and notifications it creates cannot collide with another test's.
type qualityFixture struct {
	env            *integrationenv.ServiceEnv
	ctx            context.Context
	instanceID     string
	sourceDatabase string
	databaseName   string
	usersGUID      string
	dataQuality    v1connect.DataQualityServiceClient
	notifications  v1connect.NotificationServiceClient
	settings       v1connect.SettingServiceClient
}

// setupQualityMySQLFixture creates and syncs the MySQL fixture. A read-only data
// source is added when the scenario executes query rules; the metadata-rule and
// missing-source scenarios deliberately leave it out.
func setupQualityMySQLFixture(t *testing.T, withReadOnlyDataSource bool) *qualityFixture {
	t.Helper()

	env, ctx, instanceID, sourceDatabase, databaseName := setupMySQLServiceDatabase(t)
	instanceName := common.FormatInstance(instanceID)
	if withReadOnlyDataSource {
		_, err := env.CreateDataSource(ctx, instanceName, &v1pb.DataSource{
			Type:     v1pb.DataSourceType_READ_ONLY,
			Username: "root",
			Password: "root",
			Host:     env.MySQLHost,
			Port:     env.MySQLPort,
		}, "readonly", false)
		require.NoError(t, err)
	}

	httpClient := &http.Client{Timeout: 30 * time.Second}
	guidPrefix := fmt.Sprintf("%s;%s", instanceID, sourceDatabase)
	return &qualityFixture{
		env:            env,
		ctx:            ctx,
		instanceID:     instanceID,
		sourceDatabase: sourceDatabase,
		databaseName:   databaseName,
		usersGUID:      waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_TABLE, "users"),
		dataQuality:    v1connect.NewDataQualityServiceClient(httpClient, env.BaseURL),
		notifications:  v1connect.NewNotificationServiceClient(httpClient, env.BaseURL),
		settings:       v1connect.NewSettingServiceClient(httpClient, env.BaseURL),
	}
}

// createQualityAgentProvider creates one LLM provider profile with the named models
// enabled and returns its resource name. An enabled profile is usable immediately:
// the workspace allowlist restricts Explain SQL only and does not apply to agents.
// The base URL is never dialed by these scenarios: model analysis stays off, so the
// agent runs its deterministic paths.
func (f *qualityFixture) createQualityAgentProvider(t *testing.T, models ...string) string {
	t.Helper()

	llmClient := v1connect.NewLLMServiceClient(&http.Client{Timeout: 30 * time.Second}, f.env.BaseURL)
	enabled := make([]*v1pb.LlmProviderModel, 0, len(models))
	for _, model := range models {
		enabled = append(enabled, &v1pb.LlmProviderModel{Name: model, Enabled: true})
	}
	profile, err := llmClient.CreateLLMProviderProfile(f.ctx,
		withToken(f.env.AdminToken(), &v1pb.CreateLLMProviderProfileRequest{
			Profile: &v1pb.LlmProviderProfile{
				Title:   "agent provider",
				Type:    v1pb.LLMProviderType_LLM_PROVIDER_TYPE_OPENAI,
				BaseUrl: "http://127.0.0.1:1/v1",
				ApiKey:  "integration-key",
				Models:  enabled,
			},
		}))
	require.NoError(t, err, "create the agent's provider profile")
	t.Cleanup(func() {
		_, _ = llmClient.DeleteLLMProviderProfile(context.Background(),
			withToken(f.env.AdminToken(), &v1pb.DeleteLLMProviderProfileRequest{Name: profile.Msg.GetName()}))
	})
	return profile.Msg.GetName()
}

// createRule creates one table-level rule through the public API.
func (f *qualityFixture) createRule(t *testing.T, ruleType v1pb.QualityRuleType, dimension v1pb.QualityDimension, severity v1pb.QualitySeverity, guid string, config *v1pb.QualityRuleConfig) *v1pb.QualityRule {
	t.Helper()

	resp, err := f.dataQuality.CreateQualityRule(f.ctx, withToken(f.env.AdminToken(), &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:       fmt.Sprintf("integration %s rule", ruleType.String()),
			Description: "created by the data quality integration scenarios",
			Dimension:   dimension,
			RuleType:    ruleType,
			Target:      &v1pb.QualityTarget{MetaGuid: guid, MetaType: v1pb.MetaType_TABLE},
			Config:      config,
			Severity:    severity,
			// schedule_interval is omitted on purpose: the workspace default applies,
			// which is what the SPA does when its settings have not been touched.
		},
	}))
	require.NoError(t, err, "create quality rule")
	return resp.Msg
}

// runRules plans and queues one execution per named rule and returns them.
func (f *qualityFixture) runRules(t *testing.T, ruleNames ...string) []*v1pb.QualityExecution {
	t.Helper()

	resp, err := f.dataQuality.RunQualityRules(f.ctx, withToken(f.env.AdminToken(), &v1pb.RunQualityRulesRequest{
		Parent: "workspaces/-",
		Rules:  ruleNames,
	}))
	require.NoError(t, err, "run quality rules")
	require.NotEmpty(t, resp.Msg.GetExecutions(), "a manual run plans at least one execution")
	require.Len(t, resp.Msg.GetExecutions(), len(ruleNames), "one execution per selected rule")
	return resp.Msg.GetExecutions()
}

// waitForCompletedExecution polls one execution until the runner finished it.
func (f *qualityFixture) waitForCompletedExecution(t *testing.T, executionName string) *v1pb.QualityExecution {
	t.Helper()

	var execution *v1pb.QualityExecution
	require.Eventually(t, func() bool {
		resp, err := f.dataQuality.GetQualityExecution(f.ctx, withToken(f.env.AdminToken(), &v1pb.GetQualityExecutionRequest{Name: executionName}))
		if err != nil {
			return false
		}
		execution = resp.Msg
		return execution.GetState() == v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED
	}, 60*time.Second, 250*time.Millisecond, "quality execution %s never completed: %s", executionName, f.env.ServerLogs())
	return execution
}

// runToCompletion starts one manual execution and waits for it.
func (f *qualityFixture) runToCompletion(t *testing.T, ruleName string) *v1pb.QualityExecution {
	t.Helper()

	executions := f.runRules(t, ruleName)
	require.Len(t, executions, 1)
	return f.waitForCompletedExecution(t, executions[0].GetName())
}

// executionsForRule lists a rule's executions, newest first.
func (f *qualityFixture) executionsForRule(t *testing.T, ruleName string) []*v1pb.QualityExecution {
	t.Helper()

	resp, err := f.dataQuality.ListQualityExecutions(f.ctx, withToken(f.env.AdminToken(), &v1pb.ListQualityExecutionsRequest{
		Parent:   "workspaces/-",
		Rule:     ruleName,
		PageSize: 100,
	}))
	require.NoError(t, err, "list the rule's executions")
	return resp.Msg.GetQualityExecutions()
}

// listIssues reads one rule's issues in a given state, retrying store write
// visibility inside caller-side Eventually loops.
func (f *qualityFixture) listIssues(t *testing.T, ruleName string, status v1pb.QualityIssueStatus) ([]*v1pb.QualityIssue, error) {
	t.Helper()

	resp, err := f.dataQuality.ListQualityIssues(f.ctx, withToken(f.env.AdminToken(), &v1pb.ListQualityIssuesRequest{
		Parent:   "workspaces/-",
		Rule:     ruleName,
		Status:   status,
		PageSize: 100,
	}))
	if err != nil {
		return nil, err
	}
	return resp.Msg.GetQualityIssues(), nil
}

// waitForIssue waits for one issue of the rule to reach the given state.
func (f *qualityFixture) waitForIssue(t *testing.T, ruleName string, status v1pb.QualityIssueStatus) *v1pb.QualityIssue {
	t.Helper()

	var issue *v1pb.QualityIssue
	require.Eventually(t, func() bool {
		issues, err := f.listIssues(t, ruleName, status)
		if err != nil || len(issues) == 0 {
			return false
		}
		issue = issues[0]
		return true
	}, 30*time.Second, 200*time.Millisecond, "the rule's %s issue never appeared: %s", status.String(), f.env.ServerLogs())
	return issue
}

// waitForNotification waits for a data-quality notification of one kind about
// this rule. Messages are deduplicated per hour bucket, so a unique rule makes the
// match unambiguous even though the inbox is shared.
func (f *qualityFixture) waitForNotification(t *testing.T, kind v1pb.DataQualityNotificationKind, ruleName string) *v1pb.Notification {
	t.Helper()

	var message *v1pb.Notification
	require.Eventually(t, func() bool {
		resp, err := f.notifications.ListNotifications(f.ctx, withToken(f.env.AdminToken(), &v1pb.ListNotificationsRequest{
			Parent:   "workspaces/-",
			PageSize: 100,
		}))
		if err != nil {
			return false
		}
		for _, candidate := range resp.Msg.GetNotifications() {
			if candidate.GetType() != v1pb.NotificationType_NOTIFICATION_TYPE_DATA_QUALITY {
				continue
			}
			detail := candidate.GetDataQuality()
			if detail.GetKind() == kind && detail.GetRule() == ruleName {
				message = candidate
				return true
			}
		}
		return false
	}, 30*time.Second, 200*time.Millisecond, "the %s notification about %s never arrived: %s", kind.String(), ruleName, f.env.ServerLogs())
	return message
}

// qualityRowCountConfig builds a row-count config with one fail bound.
func qualityRowCountConfig(minRows int64) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_RowCount{RowCount: &v1pb.RowCountConfig{
		MinRows: &minRows,
	}}}
}

// qualityRowCountChangeConfig builds a row-count-change config with one bound. Its
// first execution has no baseline, so the default empty behavior makes it
// NOT_EVALUATED.
func qualityRowCountChangeConfig(maxIncreasePct float64) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_RowCountChange{
		RowCountChange: &v1pb.RowCountChangeConfig{MaxIncreasePct: &maxIncreasePct},
	}}
}

// qualityColumnConfig builds a null-percent check on one column.
func qualityColumnConfig(column string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_NullPercent{
		NullPercent: &v1pb.NullPercentConfig{Column: column, MaxNullCount: qualityPtr(int64(0))},
	}}
}

// seedSuggestion stores one pending suggestion directly: the LLM RPCs are off by
// default, so the review-queue scenarios seed the rows a model would have
// proposed.
func (f *qualityFixture) seedSuggestion(t *testing.T, kind storepb.QualitySuggestionKind, payload *storepb.QualitySuggestionPayload) *store.QualitySuggestionMessage {
	t.Helper()

	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	suggestion, queued, err := f.env.Store.QueueQualitySuggestion(f.ctx, &store.QualitySuggestionMessage{
		ResourceID:    resourceID,
		Kind:          kind,
		Source:        storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
		TargetGUID:    f.usersGUID,
		TargetType:    storepb.MetaType_TABLE,
		Signature:     "seed:" + resourceID,
		Payload:       payload,
		Status:        storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		Provider:      "profiles/integration",
		Model:         "integration-model",
		PromptVersion: "dq.rule_draft.v1",
	})
	require.NoError(t, err)
	require.True(t, queued)
	return suggestion
}

// qualityDraftSuggestionPayload builds a pending rule-draft payload: a row-count
// rule the fixture table satisfies.
func qualityDraftSuggestionPayload(title string) *storepb.QualitySuggestionPayload {
	minRows := int64(1)
	return &storepb.QualitySuggestionPayload{Payload: &storepb.QualitySuggestionPayload_Rule{
		Rule: &storepb.QualityRuleDraftConfig{
			Title:      title,
			Rationale:  "the fixture table always has at least one row",
			Confidence: 0.9,
			Severity:   storepb.QualitySeverity_QUALITY_SEVERITY_WARNING,
			Config: &storepb.QualityRuleConfig{
				Config: &storepb.QualityRuleConfig_RowCount{RowCount: &storepb.RowCountConfig{MinRows: &minRows}},
			},
		},
	}}
}

// qualityLabelSuggestionPayload builds a pending semantic-label proposal.
func qualityLabelSuggestionPayload(column string, label storepb.QualitySemanticType) *storepb.QualitySuggestionPayload {
	return &storepb.QualitySuggestionPayload{Payload: &storepb.QualitySuggestionPayload_Label{
		Label: &storepb.SemanticLabelSuggestion{
			Column:     column,
			Label:      label,
			Confidence: 0.8,
		},
	}}
}

// qualitySuggestionResourceName renders one suggestion's public resource name.
func qualitySuggestionResourceName(workspaceID, resourceID string) string {
	return common.FormatWorkspace(workspaceID) + "/qualitySuggestions/" + resourceID
}

// TestDataQualityRuleLifecycleRealServerIntegration drives one rule from creation
// through preview, execution, result reading, revision bump and archival, which is
// the whole M1.4 surface against the real runner.
func TestDataQualityRuleLifecycleRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)
	token := func() string { return fixture.env.AdminToken() }

	rule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityRowCountConfig(1))
	require.NotEmpty(t, rule.GetName())
	require.Equal(t, int32(1), rule.GetRevision())
	require.Nil(t, rule.GetLastResult(), "a fresh rule has no execution summary")

	// Read it back: the target snapshot is filled from the registry and there is
	// still no execution summary.
	read, err := fixture.dataQuality.GetQualityRule(fixture.ctx, withToken(token(), &v1pb.GetQualityRuleRequest{Name: rule.GetName()}))
	require.NoError(t, err)
	require.Equal(t, rule.GetName(), read.Msg.GetName())
	require.Equal(t, v1pb.MetaType_TABLE, read.Msg.GetTarget().GetMetaType())
	require.Equal(t, fixture.usersGUID, read.Msg.GetTarget().GetMetaGuid())
	require.Nil(t, read.Msg.GetLastResult())
	require.False(t, read.Msg.GetTargetSchemaChanged())

	listed, err := fixture.dataQuality.ListQualityRules(fixture.ctx, withToken(token(), &v1pb.ListQualityRulesRequest{
		Parent:   "workspaces/-",
		PageSize: 100,
	}))
	require.NoError(t, err)
	require.Contains(t, qualityRuleNames(listed.Msg.GetQualityRules()), rule.GetName())

	// Preview compiles and probes the rule without creating an execution.
	preview, err := fixture.dataQuality.PreviewQualityRule(fixture.ctx, withToken(token(), &v1pb.PreviewQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			RuleType: v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
			Target:   &v1pb.QualityTarget{MetaGuid: fixture.usersGUID, MetaType: v1pb.MetaType_TABLE},
			Config:   qualityRowCountConfig(1),
		},
	}))
	require.NoError(t, err)
	require.NotEmpty(t, preview.Msg.GetCompiledSql(), "the preview shows the compiled SQL")
	require.Empty(t, preview.Msg.GetParameters(), "a row count binds no parameters")

	noExecutionsAfterPreview := fixture.executionsForRule(t, rule.GetName())
	require.Empty(t, noExecutionsAfterPreview, "a preview is not an execution")

	// Run it: the API answers with planned PENDING executions, and the runner
	// finishes each one.
	executions := fixture.runRules(t, rule.GetName())
	require.Len(t, executions, 1)
	require.Equal(t, v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_PENDING, executions[0].GetState())
	require.Equal(t, "instances/"+fixture.instanceID, executions[0].GetInstance())
	require.Equal(t, v1pb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_MANUAL, executions[0].GetTrigger())

	finished := fixture.waitForCompletedExecution(t, executions[0].GetName())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, finished.GetOutcome(),
		"the users fixture has one row, which meets min_rows=1")
	require.Equal(t, rule.GetName(), finished.GetRule())
	require.Equal(t, int32(1), finished.GetRuleRevision())
	require.Equal(t, int64(1), finished.GetTotalRows())
	require.Equal(t, int64(0), finished.GetFailedRows())
	require.NotEmpty(t, finished.GetExecutedSql(), "a query rule records the SQL it ran")
	require.NotNil(t, finished.GetFinishTime())
	require.True(t, finished.GetFinishTime().AsTime().After(finished.GetStartTime().AsTime()))

	// The list now carries the latest execution summary.
	afterRun, err := fixture.dataQuality.GetQualityRule(fixture.ctx, withToken(token(), &v1pb.GetQualityRuleRequest{Name: rule.GetName()}))
	require.NoError(t, err)
	require.NotNil(t, afterRun.Msg.GetLastResult())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, afterRun.Msg.GetLastResult().GetStatus())
	require.Equal(t, executions[0].GetName(), afterRun.Msg.GetLastResult().GetExecution())

	// A definition edit bumps the revision; the historical execution keeps the
	// revision it was judged with.
	updated, err := fixture.dataQuality.UpdateQualityRule(fixture.ctx, withToken(token(), &v1pb.UpdateQualityRuleRequest{
		Rule: &v1pb.QualityRule{
			Name:     rule.GetName(),
			Config:   qualityRowCountConfig(1000),
			Revision: rule.GetRevision(),
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"config"}},
	}))
	require.NoError(t, err)
	require.Equal(t, int32(2), updated.Msg.GetRevision(), "a semantic edit appends a revision")
	require.Equal(t, int64(1000), updated.Msg.GetConfig().GetRowCount().GetMinRows())

	oldExecutions := fixture.executionsForRule(t, rule.GetName())
	require.Len(t, oldExecutions, 1, "the edit does not rewrite history")
	require.Equal(t, int32(1), oldExecutions[0].GetRuleRevision())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, oldExecutions[0].GetOutcome())

	// Archiving removes the rule from the default list but keeps it readable and
	// discoverable through the ARCHIVED filter.
	_, err = fixture.dataQuality.DeleteQualityRule(fixture.ctx, withToken(token(), &v1pb.DeleteQualityRuleRequest{Name: rule.GetName()}))
	require.NoError(t, err)

	afterArchive, err := fixture.dataQuality.ListQualityRules(fixture.ctx, withToken(token(), &v1pb.ListQualityRulesRequest{
		Parent:   "workspaces/-",
		PageSize: 100,
	}))
	require.NoError(t, err)
	require.NotContains(t, qualityRuleNames(afterArchive.Msg.GetQualityRules()), rule.GetName())

	archived, err := fixture.dataQuality.ListQualityRules(fixture.ctx, withToken(token(), &v1pb.ListQualityRulesRequest{
		Parent:   "workspaces/-",
		PageSize: 100,
		State:    v1pb.QualityRuleState_QUALITY_RULE_STATE_ARCHIVED,
	}))
	require.NoError(t, err)
	require.Contains(t, qualityRuleNames(archived.Msg.GetQualityRules()), rule.GetName())

	archiveRead, err := fixture.dataQuality.GetQualityRule(fixture.ctx, withToken(token(), &v1pb.GetQualityRuleRequest{Name: rule.GetName()}))
	require.NoError(t, err, "an archived rule stays readable so its history can be inspected")
	require.Equal(t, v1pb.QualityRuleState_QUALITY_RULE_STATE_ARCHIVED, archiveRead.Msg.GetState())
	require.Len(t, fixture.executionsForRule(t, rule.GetName()), 1, "archiving keeps the executions")
}

// TestDataQualityRuleUpdateProbesChangedDefinitionRealServerIntegration pins the
// save-time dry run on update: a statement that parses but fails at execution is
// refused when a definition edit stores it, while an edit that leaves the
// definition alone never runs the statement.
func TestDataQualityRuleUpdateProbesChangedDefinitionRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)
	token := fixture.env.AdminToken()

	customSQL := func(sql string) *v1pb.QualityRuleConfig {
		return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_CustomSql{
			CustomSql: &v1pb.CustomSQLConfig{Sql: sql},
		}}
	}
	validSQL := "SELECT id FROM users WHERE id < 0"
	rule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CUSTOM_SQL,
		v1pb.QualityDimension_QUALITY_DIMENSION_ACCURACY, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, customSQL(validSQL))
	require.Equal(t, validSQL, rule.GetConfig().GetCustomSql().GetSql())

	// SELECT id FROM no_such_table is a valid single read-only SELECT, so only the
	// LIMIT 0 dry run can catch the missing table. The update must be refused and
	// the stored rule must keep the definition that was proven at create time.
	invalidSQL := "SELECT id FROM no_such_table"
	_, err := fixture.dataQuality.UpdateQualityRule(fixture.ctx, withToken(token, &v1pb.UpdateQualityRuleRequest{
		Rule: &v1pb.QualityRule{
			Name:     rule.GetName(),
			Config:   customSQL(invalidSQL),
			Revision: rule.GetRevision(),
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"config"}},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a statement that fails the dry run is an invalid rule")
	require.Contains(t, err.Error(), "failed the dry run")

	stored, err := fixture.dataQuality.GetQualityRule(fixture.ctx, withToken(token, &v1pb.GetQualityRuleRequest{Name: rule.GetName()}))
	require.NoError(t, err)
	require.Equal(t, validSQL, stored.Msg.GetConfig().GetCustomSql().GetSql(), "the rejected update writes nothing")
	require.Equal(t, rule.GetRevision(), stored.Msg.GetRevision(), "the rejected update does not bump the revision")

	// A batch item funnels through the same update pipeline, so it probes too.
	batch, err := fixture.dataQuality.BatchUpdateQualityRules(fixture.ctx, withToken(token, &v1pb.BatchUpdateQualityRulesRequest{
		Parent: "workspaces/-",
		Requests: []*v1pb.UpdateQualityRuleRequest{{
			Rule: &v1pb.QualityRule{
				Name:     rule.GetName(),
				Config:   customSQL(invalidSQL),
				Revision: stored.Msg.GetRevision(),
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"config"}},
		}},
	}))
	require.NoError(t, err)
	require.Len(t, batch.Msg.GetResults(), 1)
	require.Contains(t, batch.Msg.GetResults()[0].GetError(), "invalid_argument:", "a batch item that changes the definition probes too")
	require.Nil(t, batch.Msg.GetResults()[0].GetRule())

	// A title-only edit never probes the stored statement. Removing the instance's
	// READ_ONLY source first would fail any probe with FailedPrecondition, so this
	// edit only succeeds because the definition is left alone.
	require.NoError(t, fixture.env.DeleteDataSource(fixture.ctx, common.FormatDataSource(fixture.instanceID, "readonly")))
	renamed, err := fixture.dataQuality.UpdateQualityRule(fixture.ctx, withToken(token, &v1pb.UpdateQualityRuleRequest{
		Rule: &v1pb.QualityRule{
			Name:     rule.GetName(),
			Title:    "renamed without a dry run",
			Revision: stored.Msg.GetRevision(),
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
	}))
	require.NoError(t, err, "a title edit must not probe the rule's statement")
	require.Equal(t, "renamed without a dry run", renamed.Msg.GetTitle())
	require.Equal(t, validSQL, renamed.Msg.GetConfig().GetCustomSql().GetSql())
	require.Equal(t, rule.GetRevision(), renamed.Msg.GetRevision(), "a title edit is head-only")
}

// TestDataQualityGateRealServerIntegration walks the blocking path against a real
// server: the enforcement edit reaches the column without appending a revision, the
// gate reads only the checks that block, and a paused blocker cannot make the target
// pass. Two checks fail here on purpose — only the blocking one may matter, which is
// the whole difference between severity and enforcement.
func TestDataQualityGateRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)
	token := func() string { return fixture.env.AdminToken() }
	gate := func() *v1pb.QualityGate {
		t.Helper()
		resp, err := fixture.dataQuality.GetQualityGate(fixture.ctx, withToken(token(), &v1pb.GetQualityGateRequest{
			Parent:      "workspaces/-",
			TargetGuids: []string{fixture.usersGUID},
		}))
		require.NoError(t, err, "read the quality gate")
		return resp.Msg
	}

	// min_rows=1000 against the one-row fixture: a failing check, so the only
	// question left for the gate is whether anybody enforces it.
	blocking := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		fixture.usersGUID, qualityRowCountConfig(1000))
	warnOnly := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_CRITICAL,
		fixture.usersGUID, qualityRowCountConfig(1000))
	require.Equal(t, v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_WARN_ONLY, blocking.GetEnforcement(),
		"a new check announces and stops nothing until someone decides otherwise")

	// Flipping it is a head-only edit: the revision must not move, because what a
	// failure does is not part of what is checked.
	updated, err := fixture.dataQuality.UpdateQualityRule(fixture.ctx, withToken(token(), &v1pb.UpdateQualityRuleRequest{
		Rule: &v1pb.QualityRule{
			Name:        blocking.GetName(),
			Revision:    blocking.GetRevision(),
			Enforcement: v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"enforcement"}},
	}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK, updated.Msg.GetEnforcement())
	require.Equal(t, blocking.GetRevision(), updated.Msg.GetRevision(), "enforcement is behavior, not definition")

	// Nothing has run yet, so nothing has decided. A gate that answered PASSED here
	// would be reporting silence as health.
	pendingGate := gate()
	require.Equal(t, v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED, pendingGate.GetVerdict())
	require.Len(t, pendingGate.GetChecks(), 1, "only the blocking check is the gate's business")
	require.Equal(t, v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED, pendingGate.GetChecks()[0].GetOutcome())
	require.Nil(t, pendingGate.GetChecks()[0].GetFinishTime(), "a check that never ran reports no evidence")

	// Run both. Both fail; only one of them may block.
	executions := fixture.runRules(t, blocking.GetName(), warnOnly.GetName())
	for _, execution := range executions {
		finished := fixture.waitForCompletedExecution(t, execution.GetName())
		require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, finished.GetOutcome(),
			"1000 required rows against a one-row fixture")
	}

	blocked := gate()
	require.Equal(t, v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_BLOCKED, blocked.GetVerdict())
	require.Equal(t, int32(1), blocked.GetBlockingCheckCount())
	check := blocked.GetChecks()[0]
	require.Equal(t, blocking.GetName(), check.GetRule())
	require.Equal(t, v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_FAIL, check.GetOutcome())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, check.GetStatus())
	require.False(t, check.GetStale())
	require.NotNil(t, check.GetFinishTime())

	// Pausing the blocker cannot make the target pass: a control switched off for a
	// migration is not a control that passed.
	_, err = fixture.dataQuality.UpdateQualityRule(fixture.ctx, withToken(token(), &v1pb.UpdateQualityRuleRequest{
		Rule: &v1pb.QualityRule{
			Name:     blocking.GetName(),
			Revision: updated.Msg.GetRevision(),
			State:    v1pb.QualityRuleState_QUALITY_RULE_STATE_PAUSED,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"state"}},
	}))
	require.NoError(t, err)

	paused := gate()
	require.Equal(t, v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED, paused.GetVerdict())
	require.True(t, paused.GetChecks()[0].GetPaused())
	require.Equal(t, v1pb.QualityGateOutcome_QUALITY_GATE_OUTCOME_UNDECIDED, paused.GetChecks()[0].GetOutcome())

	// Back to warn-only on both checks: the failures stay on the record, but nothing
	// gates the target any more, and that is an undecided target rather than a pass.
	_, err = fixture.dataQuality.UpdateQualityRule(fixture.ctx, withToken(token(), &v1pb.UpdateQualityRuleRequest{
		Rule: &v1pb.QualityRule{
			Name:        blocking.GetName(),
			Revision:    updated.Msg.GetRevision(),
			State:       v1pb.QualityRuleState_QUALITY_RULE_STATE_ENABLED,
			Enforcement: v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_WARN_ONLY,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"state", "enforcement"}},
	}))
	require.NoError(t, err)

	ungated := gate()
	require.Equal(t, v1pb.QualityGateVerdict_QUALITY_GATE_VERDICT_UNDECIDED, ungated.GetVerdict())
	require.Zero(t, ungated.GetBlockingCheckCount())
	require.Empty(t, ungated.GetChecks())

	// A GUID the registry does not know is an error, not a vacuous pass: a typo in a
	// pipeline definition has to fail loudly.
	_, err = fixture.dataQuality.GetQualityGate(fixture.ctx, withToken(token(), &v1pb.GetQualityGateRequest{
		Parent:      "workspaces/-",
		TargetGuids: []string{"no-such-instance;db;table"},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	_, err = fixture.dataQuality.GetQualityGate(fixture.ctx, withToken(token(), &v1pb.GetQualityGateRequest{
		Parent: "workspaces/-",
	}))
	require.Error(t, err, "a gate over no target asks nothing and must be refused")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestDataQualityBatchUpdateRulesRealServerIntegration applies one edit to many
// rules and proves the per-item contract: the envelope is validated before any
// item is attempted, a stale revision or an unknown rule fails on its own, and a
// semantic edit still appends a revision.
func TestDataQualityBatchUpdateRulesRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)
	token := fixture.env.AdminToken()

	workspaceID, err := fixture.env.Store.GetWorkspaceID(fixture.ctx)
	require.NoError(t, err)

	ruleA := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityRowCountConfig(1))
	ruleB := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityRowCountConfig(1))
	// A column rule, so the batch can also change a typed config field.
	ruleCConfig := qualityColumnConfig("name")
	ruleCConfig.OnEmpty = v1pb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_NOT_EVALUATED
	ruleC := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, ruleCConfig)

	// An empty or oversized batch is a malformed request and writes nothing.
	_, err = fixture.dataQuality.BatchUpdateQualityRules(fixture.ctx, withToken(token, &v1pb.BatchUpdateQualityRulesRequest{
		Parent: "workspaces/-",
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	oversized := make([]*v1pb.UpdateQualityRuleRequest, 201)
	for index := range oversized {
		oversized[index] = &v1pb.UpdateQualityRuleRequest{
			Rule:       &v1pb.QualityRule{Name: ruleA.GetName(), Revision: ruleA.GetRevision()},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"severity"}},
		}
	}
	_, err = fixture.dataQuality.BatchUpdateQualityRules(fixture.ctx, withToken(token, &v1pb.BatchUpdateQualityRulesRequest{
		Parent:   "workspaces/-",
		Requests: oversized,
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// One batch: two valid edits, a stale revision, an unknown rule, a typed
	// config edit and an item with no rule. The failures stay in their own
	// results.
	batch, err := fixture.dataQuality.BatchUpdateQualityRules(fixture.ctx, withToken(token, &v1pb.BatchUpdateQualityRulesRequest{
		Parent: "workspaces/-",
		Requests: []*v1pb.UpdateQualityRuleRequest{
			{
				Rule:       &v1pb.QualityRule{Name: ruleA.GetName(), Revision: ruleA.GetRevision(), Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_CRITICAL},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"severity"}},
			},
			{
				Rule:       &v1pb.QualityRule{Name: ruleB.GetName(), Revision: ruleB.GetRevision(), Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_CRITICAL},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"severity"}},
			},
			{
				Rule:       &v1pb.QualityRule{Name: ruleA.GetName(), Revision: ruleA.GetRevision() + 100, Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"severity"}},
			},
			{
				Rule:       &v1pb.QualityRule{Name: common.FormatWorkspace(workspaceID) + "/qualityRules/doesnotexist", Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_CRITICAL},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"severity"}},
			},
			{
				Rule: &v1pb.QualityRule{
					Name:     ruleC.GetName(),
					Revision: ruleC.GetRevision(),
					Config: &v1pb.QualityRuleConfig{
						Config: &v1pb.QualityRuleConfig_NullPercent{NullPercent: &v1pb.NullPercentConfig{
							Column: "name", MaxNullCount: qualityPtr(int64(0)),
						}},
						OnEmpty: v1pb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_PASS,
					},
				},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"config"}},
			},
			{},
		},
	}))
	require.NoError(t, err, "per-item failures do not fail the batch")
	results := batch.Msg.GetResults()
	require.Len(t, results, 6, "one result per request, in request order")

	require.Equal(t, ruleA.GetName(), results[0].GetName(), "the result echoes the rule it applied")
	require.Empty(t, results[0].GetError())
	require.Equal(t, v1pb.QualitySeverity_QUALITY_SEVERITY_CRITICAL, results[0].GetRule().GetSeverity())
	require.Equal(t, int32(1), results[0].GetRule().GetRevision(), "severity is a head-only edit")
	require.Empty(t, results[1].GetError())
	require.Equal(t, v1pb.QualitySeverity_QUALITY_SEVERITY_CRITICAL, results[1].GetRule().GetSeverity())

	require.NotEmpty(t, results[2].GetError(), "a stale revision fails on its own")
	require.Nil(t, results[2].GetRule(), "a failed item reports no rule")
	require.Contains(t, results[2].GetError(), "revision")
	require.NotEmpty(t, results[3].GetError(), "an unknown rule fails on its own")
	require.Equal(t, common.FormatWorkspace(workspaceID)+"/qualityRules/doesnotexist", results[3].GetName())
	require.Empty(t, results[4].GetError())
	require.Equal(t, v1pb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_PASS, results[4].GetRule().GetConfig().GetOnEmpty())
	require.Equal(t, int32(2), results[4].GetRule().GetRevision(), "a config edit appends a revision")
	require.NotEmpty(t, results[5].GetError(), "an item with no rule fails on its own")

	// The batch is one audited action: one ledger row carries the request and the
	// per-item results, rather than one row per item.
	auditClient := v1connect.NewAuditLogServiceClient(&http.Client{Timeout: 30 * time.Second}, fixture.env.BaseURL)
	var auditLog *v1pb.AuditLog
	require.Eventually(t, func() bool {
		response, err := auditClient.ListAuditLogs(fixture.ctx, withToken(token, &v1pb.ListAuditLogsRequest{
			Parent:   "workspaces/-",
			PageSize: 100,
			Filter:   `method.matches("BatchUpdateQualityRules")`,
		}))
		if err != nil {
			return false
		}
		matched := 0
		for _, entry := range response.Msg.GetAuditLogs() {
			if entry.GetMethod() != v1connect.DataQualityServiceBatchUpdateQualityRulesProcedure {
				continue
			}
			if entry.GetStatus().GetMessage() != "ok" {
				continue
			}
			if len(entry.GetRequest().GetFields()["requests"].GetListValue().GetValues()) != 6 {
				continue
			}
			matched++
			auditLog = entry
		}
		return matched == 1
	}, 30*time.Second, 250*time.Millisecond, "the batch update must write exactly one audit row: %s", fixture.env.ServerLogs())
	require.Equal(t, 6, len(auditLog.GetResponse().GetFields()["results"].GetListValue().GetValues()),
		"the single audit row carries the per-item results")

	// The writes are persisted, and the stale item did not overwrite A's severity.
	readA, err := fixture.dataQuality.GetQualityRule(fixture.ctx, withToken(token, &v1pb.GetQualityRuleRequest{Name: ruleA.GetName()}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualitySeverity_QUALITY_SEVERITY_CRITICAL, readA.Msg.GetSeverity())
	require.Equal(t, int32(1), readA.Msg.GetRevision())
	readB, err := fixture.dataQuality.GetQualityRule(fixture.ctx, withToken(token, &v1pb.GetQualityRuleRequest{Name: ruleB.GetName()}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualitySeverity_QUALITY_SEVERITY_CRITICAL, readB.Msg.GetSeverity())
	readC, err := fixture.dataQuality.GetQualityRule(fixture.ctx, withToken(token, &v1pb.GetQualityRuleRequest{Name: ruleC.GetName()}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityEmptyBehavior_QUALITY_EMPTY_BEHAVIOR_PASS, readC.Msg.GetConfig().GetOnEmpty())
	require.Equal(t, "name", readC.Msg.GetConfig().GetNullPercent().GetColumn(), "the typed config is preserved")

	// Definition and owner edits go through the same per-item pipeline as a single
	// update: the dimension edit is semantic, the pause is not.
	second, err := fixture.dataQuality.BatchUpdateQualityRules(fixture.ctx, withToken(token, &v1pb.BatchUpdateQualityRulesRequest{
		Parent: "workspaces/-",
		Requests: []*v1pb.UpdateQualityRuleRequest{
			{
				Rule: &v1pb.QualityRule{
					Name:      ruleA.GetName(),
					Revision:  readA.Msg.GetRevision(),
					Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS,
					Owner:     "users/1",
				},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"dimension", "owner"}},
			},
			{
				Rule:       &v1pb.QualityRule{Name: ruleB.GetName(), Revision: readB.Msg.GetRevision(), State: v1pb.QualityRuleState_QUALITY_RULE_STATE_PAUSED},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"state"}},
			},
		},
	}))
	require.NoError(t, err)
	require.Len(t, second.Msg.GetResults(), 2)
	require.Empty(t, second.Msg.GetResults()[0].GetError())
	require.Empty(t, second.Msg.GetResults()[1].GetError())
	require.Equal(t, int32(2), second.Msg.GetResults()[0].GetRule().GetRevision(), "a dimension edit appends a revision")
	require.Equal(t, int32(1), second.Msg.GetResults()[1].GetRule().GetRevision(), "a pause is a head-only edit")

	readA, err = fixture.dataQuality.GetQualityRule(fixture.ctx, withToken(token, &v1pb.GetQualityRuleRequest{Name: ruleA.GetName()}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS, readA.Msg.GetDimension())
	require.Equal(t, "users/1", readA.Msg.GetOwner())
	readB, err = fixture.dataQuality.GetQualityRule(fixture.ctx, withToken(token, &v1pb.GetQualityRuleRequest{Name: ruleB.GetName()}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityRuleState_QUALITY_RULE_STATE_PAUSED, readB.Msg.GetState())

	// A rule archived after it was listed cannot be updated: the store refuses a
	// soft-deleted row, so the item fails on its own.
	_, err = fixture.dataQuality.DeleteQualityRule(fixture.ctx, withToken(token, &v1pb.DeleteQualityRuleRequest{Name: ruleC.GetName()}))
	require.NoError(t, err)
	archivedBatch, err := fixture.dataQuality.BatchUpdateQualityRules(fixture.ctx, withToken(token, &v1pb.BatchUpdateQualityRulesRequest{
		Parent: "workspaces/-",
		Requests: []*v1pb.UpdateQualityRuleRequest{
			{
				Rule:       &v1pb.QualityRule{Name: ruleC.GetName(), Revision: readC.Msg.GetRevision(), Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_CRITICAL},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"severity"}},
			},
		},
	}))
	require.NoError(t, err)
	require.Len(t, archivedBatch.Msg.GetResults(), 1)
	require.Contains(t, archivedBatch.Msg.GetResults()[0].GetError(), "not_found:",
		"an archived rule's refusal keeps its Connect code so the client can localize it")
	require.Nil(t, archivedBatch.Msg.GetResults()[0].GetRule())

	// Only rules.update may batch-edit: a workspace member has the read baseline
	// but no rule-update grant, so the whole call is refused before any item.
	userClient := v1connect.NewUserServiceClient(&http.Client{Timeout: 30 * time.Second}, fixture.env.BaseURL)
	memberEmail := fmt.Sprintf("dq-batch-member-%d@example.com", time.Now().UnixNano())
	const memberPassword = "Integration-Password-1!"
	_, err = userClient.CreateUser(fixture.ctx, withToken(token, &v1pb.CreateUserRequest{
		User: &v1pb.User{Email: memberEmail, Title: "DQ batch member", Password: memberPassword, UserType: v1pb.UserType_END_USER},
	}))
	require.NoError(t, err)
	memberToken, err := fixture.env.LoginAs(fixture.ctx, memberEmail, memberPassword)
	require.NoError(t, err)
	_, err = fixture.dataQuality.BatchUpdateQualityRules(fixture.ctx, withToken(memberToken, &v1pb.BatchUpdateQualityRulesRequest{
		Parent: "workspaces/-",
		Requests: []*v1pb.UpdateQualityRuleRequest{
			{
				Rule:       &v1pb.QualityRule{Name: ruleA.GetName(), Revision: readA.Msg.GetRevision(), Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"severity"}},
			},
		},
	}))
	require.Error(t, err, "a member without rules.update must not batch-edit")
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

// TestDataQualityIssueLifecycleAndNotificationsRealServerIntegration runs a rule
// that must fail, checks the problem ledger and the issue-opened message, then
// repairs the rule and checks the automatic recovery and its message.
func TestDataQualityIssueLifecycleAndNotificationsRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)

	rule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		fixture.usersGUID, qualityRowCountConfig(1000))

	failedExecution := fixture.runToCompletion(t, rule.GetName())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, failedExecution.GetOutcome())
	// A row-count verdict is the observed count, not a number of failed rows: the
	// whole table is one observation, and min_rows=1000 puts it out of range.
	require.Equal(t, float64(1), failedExecution.GetObservedValue())
	require.Equal(t, v1pb.QualityObservedKind_QUALITY_OBSERVED_KIND_COUNT, failedExecution.GetObservedKind())

	// A FAIL opens exactly one unresolved problem, and the problem names the
	// execution that first saw it.
	issue := fixture.waitForIssue(t, rule.GetName(), v1pb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN)
	require.Equal(t, rule.GetName(), issue.GetRule())
	require.Equal(t, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR, issue.GetSeverity())
	require.Equal(t, fixture.usersGUID, issue.GetTarget().GetMetaGuid())
	require.Equal(t, failedExecution.GetName(), issue.GetFirstSeenExecution())
	require.Equal(t, int32(1), issue.GetOccurrenceCount())
	require.Nil(t, issue.GetResolvedTime())

	openedNotice := fixture.waitForNotification(t,
		v1pb.DataQualityNotificationKind_DATA_QUALITY_NOTIFICATION_KIND_ISSUE_OPENED, rule.GetName())
	detail := openedNotice.GetDataQuality()
	require.Equal(t, issue.GetName(), detail.GetIssue())
	require.Equal(t, failedExecution.GetName(), detail.GetExecution())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, detail.GetToStatus())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_UNSPECIFIED, detail.GetFromStatus())

	// Repairing the rule (a passing bound) makes the next run recover the issue.
	_, err := fixture.dataQuality.UpdateQualityRule(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.UpdateQualityRuleRequest{
		Rule: &v1pb.QualityRule{
			Name:     rule.GetName(),
			Config:   qualityRowCountConfig(1),
			Revision: rule.GetRevision(),
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"config"}},
	}))
	require.NoError(t, err)

	recoveredExecution := fixture.runToCompletion(t, rule.GetName())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, recoveredExecution.GetOutcome())

	resolved := fixture.waitForIssue(t, rule.GetName(), v1pb.QualityIssueStatus_QUALITY_ISSUE_STATUS_RESOLVED)
	require.Equal(t, issue.GetName(), resolved.GetName(), "the same issue is resolved, not replaced")
	require.NotNil(t, resolved.GetResolvedTime())
	require.Equal(t, v1pb.QualityResolutionReason_QUALITY_RESOLUTION_REASON_AUTO_RECOVERED, resolved.GetResolutionReason())

	recoveredNotice := fixture.waitForNotification(t,
		v1pb.DataQualityNotificationKind_DATA_QUALITY_NOTIFICATION_KIND_ISSUE_RECOVERED, rule.GetName())
	require.Equal(t, issue.GetName(), recoveredNotice.GetDataQuality().GetIssue())
	require.Equal(t, recoveredExecution.GetName(), recoveredNotice.GetDataQuality().GetExecution())
}

// TestDataQualityMetadataAndReadOnlyRulesRealServerIntegration covers the two
// execution paths that differ from an ordinary query rule: schema drift observes
// the registry and must run without a read-only data source, and a query rule
// without one must record ERROR(NO_READ_ONLY_SOURCE) rather than silently fail.
func TestDataQualityMetadataAndReadOnlyRulesRealServerIntegration(t *testing.T) {
	t.Parallel()

	// No READ_ONLY data source on purpose: this instance only has the admin one.
	fixture := setupQualityMySQLFixture(t, false)

	// The server fills the schema snapshot from the current registry columns.
	driftRule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		fixture.usersGUID, &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_SchemaDrift{SchemaDrift: &v1pb.SchemaDriftConfig{}}})
	expected := driftRule.GetConfig().GetSchemaDrift().GetExpectedColumns()
	require.NotEmpty(t, expected, "the API fills the snapshot when the request leaves it empty")
	expectedNames := make([]string, 0, len(expected))
	for _, column := range expected {
		require.NotEmpty(t, column.GetName())
		require.NotEmpty(t, column.GetType())
		expectedNames = append(expectedNames, column.GetName())
	}
	require.Equal(t, []string{"id", "name", "age"}, expectedNames, "the snapshot keeps the registry's column order")

	// The metadata run needs no connection: it compares the registry snapshot with
	// the registry's current columns and passes.
	driftExecution := fixture.runToCompletion(t, driftRule.GetName())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, driftExecution.GetOutcome())
	require.Empty(t, driftExecution.GetExecutedSql(), "a metadata rule runs no SQL")
	require.Equal(t, int64(len(expected)), driftExecution.GetTotalRows())

	// A column the snapshot does not know is drift the next time the rule runs.
	require.NoError(t, fixture.env.ExecMySQL(fixture.ctx, fmt.Sprintf(
		"ALTER TABLE %s.users ADD COLUMN nickname VARCHAR(32) NULL;", quoteMySQLIdentifier(fixture.sourceDatabase))))
	fixture.env.SyncDatabase(fixture.ctx, t, fixture.databaseName)

	driftedExecution := fixture.runToCompletion(t, driftRule.GetName())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, driftedExecution.GetOutcome())
	require.GreaterOrEqual(t, driftedExecution.GetFailedRows(), int64(1))
	require.NotEmpty(t, driftedExecution.GetSamples(), "the drift items are kept as evidence")
	require.Empty(t, driftedExecution.GetExecutedSql())

	// A query rule on the same instance cannot even be created: the missing
	// READ_ONLY source is a configuration mistake, so the save is refused with an
	// actionable message instead of a rule that can only ever record ERROR.
	_, err := fixture.dataQuality.CreateQualityRule(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:     "query rule without a read-only source",
			Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
			RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
			Target:    &v1pb.QualityTarget{MetaGuid: fixture.usersGUID, MetaType: v1pb.MetaType_TABLE},
			Config:    qualityRowCountConfig(1),
			Severity:  v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Contains(t, err.Error(), "READ_ONLY")
}

// TestDataQualityColumnProfileAndLabelRealServerIntegration covers the
// deterministic profile path and the manual label lifecycle (M3b).
func TestDataQualityColumnProfileAndLabelRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)

	profiled, err := fixture.dataQuality.ProfileColumns(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.ProfileColumnsRequest{
		Parent:    "workspaces/-",
		TableGuid: fixture.usersGUID,
		MetaType:  v1pb.MetaType_TABLE,
	}))
	require.NoError(t, err)
	require.Len(t, profiled.Msg.GetColumnProfiles(), 3, "the fixture table has three columns")
	for _, profile := range profiled.Msg.GetColumnProfiles() {
		require.Equal(t, fixture.usersGUID, profile.GetTableGuid())
		require.NotNil(t, profile.GetProfile())
		require.Equal(t, int64(1), profile.GetProfile().GetTotalRows())
		require.NotEmpty(t, profile.GetSampleMethod())
		require.NotEmpty(t, profile.GetEngineVersion())
		require.NotNil(t, profile.GetProfiledAt())
	}

	listedProfiles, err := fixture.dataQuality.ListColumnProfiles(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.ListColumnProfilesRequest{
		Parent:    "workspaces/-",
		TableGuid: fixture.usersGUID,
		MetaType:  v1pb.MetaType_TABLE,
		Columns:   []string{"name"},
	}))
	require.NoError(t, err)
	require.Len(t, listedProfiles.Msg.GetColumnProfiles(), 1)
	require.Equal(t, "name", listedProfiles.Msg.GetColumnProfiles()[0].GetColumn())

	// There is no label yet, then a manual accept stores one and clear removes it.
	labels, err := fixture.dataQuality.ListColumnLabels(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.ListColumnLabelsRequest{
		Parent:    "workspaces/-",
		TableGuid: fixture.usersGUID,
		MetaType:  v1pb.MetaType_TABLE,
	}))
	require.NoError(t, err)
	require.Empty(t, labels.Msg.GetColumnLabels())

	accepted, err := fixture.dataQuality.UpdateColumnLabel(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.UpdateColumnLabelRequest{
		Parent:    "workspaces/-",
		TableGuid: fixture.usersGUID,
		MetaType:  v1pb.MetaType_TABLE,
		Column:    "name",
		Label:     v1pb.QualitySemanticType_QUALITY_SEMANTIC_TYPE_FREE_TEXT,
		Action:    v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_ACCEPT,
	}))
	require.NoError(t, err)
	require.NotNil(t, accepted.Msg.GetColumnLabel())
	require.Equal(t, v1pb.QualitySemanticType_QUALITY_SEMANTIC_TYPE_FREE_TEXT, accepted.Msg.GetColumnLabel().GetLabel())
	require.Equal(t, v1pb.QualityLabelSource_QUALITY_LABEL_SOURCE_MANUAL, accepted.Msg.GetColumnLabel().GetSource())
	require.Equal(t, v1pb.QualityLabelStatus_QUALITY_LABEL_STATUS_ACCEPTED, accepted.Msg.GetColumnLabel().GetStatus())
	require.NotEmpty(t, accepted.Msg.GetColumnLabel().GetAcceptedBy())

	labels, err = fixture.dataQuality.ListColumnLabels(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.ListColumnLabelsRequest{
		Parent:    "workspaces/-",
		TableGuid: fixture.usersGUID,
		MetaType:  v1pb.MetaType_TABLE,
	}))
	require.NoError(t, err)
	require.Len(t, labels.Msg.GetColumnLabels(), 1)
	require.Equal(t, "name", labels.Msg.GetColumnLabels()[0].GetColumn())

	cleared, err := fixture.dataQuality.UpdateColumnLabel(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.UpdateColumnLabelRequest{
		Parent:    "workspaces/-",
		TableGuid: fixture.usersGUID,
		MetaType:  v1pb.MetaType_TABLE,
		Column:    "name",
		Action:    v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_CLEAR,
	}))
	require.NoError(t, err)
	require.Nil(t, cleared.Msg.GetColumnLabel())

	labels, err = fixture.dataQuality.ListColumnLabels(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.ListColumnLabelsRequest{
		Parent:    "workspaces/-",
		TableGuid: fixture.usersGUID,
		MetaType:  v1pb.MetaType_TABLE,
	}))
	require.NoError(t, err)
	require.Empty(t, labels.Msg.GetColumnLabels())
}

// TestDataQualityLLMAnalysisIsOffByDefaultRealServerIntegration pins the switch:
// with the workspace setting untouched, both model-backed suggestion RPCs refuse
// with FailedPrecondition instead of calling a provider.
func TestDataQualityLLMAnalysisIsOffByDefaultRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)

	settings, err := fixture.settings.GetWorkspaceProfileSetting(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	if settings.Msg.GetDataQuality().GetEnableLlmAnalysis() {
		t.Skip("the workspace has LLM analysis enabled; this scenario pins the disabled default")
	}

	_, err = fixture.dataQuality.SuggestQualityRule(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.SuggestQualityRuleRequest{
		Parent:    "workspaces/-",
		TableGuid: fixture.usersGUID,
		MetaType:  v1pb.MetaType_TABLE,
		Intent:    "the email column must not be empty",
		Language:  "en",
	}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "LLM analysis is disabled by default: %v", err)

	// The target and column errors are the caller's, not the switch's: the sync
	// drafting RPC resolves the target before it checks the provider, so a stale
	// target reports NotFound and an unknown column InvalidArgument even here.
	_, err = fixture.dataQuality.SuggestQualityRule(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.SuggestQualityRuleRequest{
		Parent:    "workspaces/-",
		TableGuid: "doesnotexist;db;public;missing",
		MetaType:  v1pb.MetaType_TABLE,
		Intent:    "the email column must not be empty",
		Language:  "en",
	}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "an unknown target is NotFound even with the LLM off: %v", err)

	_, err = fixture.dataQuality.SuggestQualityRule(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.SuggestQualityRuleRequest{
		Parent:    "workspaces/-",
		TableGuid: fixture.usersGUID,
		MetaType:  v1pb.MetaType_TABLE,
		Columns:   []string{"no_such_column"},
		Intent:    "the email column must not be empty",
		Language:  "en",
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "an unknown column is InvalidArgument even with the LLM off: %v", err)

	_, err = fixture.dataQuality.SuggestColumnLabels(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.SuggestColumnLabelsRequest{
		Parent:    "workspaces/-",
		TableGuid: fixture.usersGUID,
		MetaType:  v1pb.MetaType_TABLE,
		Columns:   []string{"name"},
		Language:  "en",
	}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "LLM analysis is disabled by default: %v", err)
}

// TestDataQualitySuggestionCenterRealServerIntegration covers the suggestion
// center's batch surface: creating rules from drafts (single and batch), reading
// and filtering the queue, and deciding many suggestions in one call.
func TestDataQualitySuggestionCenterRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)
	token := fixture.env.AdminToken()
	client := fixture.dataQuality

	workspaceID, err := fixture.env.Store.GetWorkspaceID(fixture.ctx)
	require.NoError(t, err)
	name := func(suggestion *store.QualitySuggestionMessage) string {
		return qualitySuggestionResourceName(workspaceID, suggestion.ResourceID)
	}

	draftValid := fixture.seedSuggestion(t, storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		qualityDraftSuggestionPayload("users row count"))
	draftInvalid := fixture.seedSuggestion(t, storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		qualityDraftSuggestionPayload("a draft whose rule request is invalid"))
	draftSingle := fixture.seedSuggestion(t, storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		qualityDraftSuggestionPayload("a draft created through CreateQualityRule"))
	labelSuggestion := fixture.seedSuggestion(t, storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_LABEL,
		qualityLabelSuggestionPayload("name", storepb.QualitySemanticType_QUALITY_SEMANTIC_TYPE_FREE_TEXT))

	// An empty batch is a malformed request and fails the whole call.
	_, err = client.BatchCreateQualityRules(fixture.ctx, withToken(token, &v1pb.BatchCreateQualityRulesRequest{
		Parent: "workspaces/-",
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// Batch creation: the valid item creates its rule and accepts its draft; the
	// invalid item fails on its own and leaves its draft pending for a reviewer.
	batch, err := client.BatchCreateQualityRules(fixture.ctx, withToken(token, &v1pb.BatchCreateQualityRulesRequest{
		Parent: "workspaces/-",
		Requests: []*v1pb.CreateQualityRuleRequest{
			{
				Parent: "workspaces/-",
				Rule: &v1pb.QualityRule{
					Title:     "batch row count from a draft",
					Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
					RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
					Target:    &v1pb.QualityTarget{MetaGuid: fixture.usersGUID, MetaType: v1pb.MetaType_TABLE},
					Config:    qualityRowCountConfig(1),
					Severity:  v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
				},
				Suggestion: name(draftValid),
			},
			{
				Parent: "workspaces/-",
				Rule: &v1pb.QualityRule{
					Title:     "batch row count with an invalid config",
					Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
					RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
					Target:    &v1pb.QualityTarget{MetaGuid: fixture.usersGUID, MetaType: v1pb.MetaType_TABLE},
					// No bound at all: the server refuses this item on its own.
					Config:   &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_RowCount{RowCount: &v1pb.RowCountConfig{}}},
					Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
				},
				Suggestion: name(draftInvalid),
			},
		},
	}))
	require.NoError(t, err)
	require.Len(t, batch.Msg.GetResults(), 2, "one result per request, in request order")
	require.Equal(t, name(draftValid), batch.Msg.GetResults()[0].GetSuggestion(), "the result echoes the suggestion it applies")
	require.Equal(t, name(draftInvalid), batch.Msg.GetResults()[1].GetSuggestion())
	created := batch.Msg.GetResults()[0].GetRule()
	require.NotNil(t, created, "the valid item created a rule")
	require.Empty(t, batch.Msg.GetResults()[0].GetError())
	require.Equal(t, fixture.usersGUID, created.GetTarget().GetMetaGuid())
	require.Nil(t, batch.Msg.GetResults()[1].GetRule(), "a failed item reports no rule")
	require.NotEmpty(t, batch.Msg.GetResults()[1].GetError())

	// The created rule exists, it is not just echoed in the response.
	read, err := client.GetQualityRule(fixture.ctx, withToken(token, &v1pb.GetQualityRuleRequest{Name: created.GetName()}))
	require.NoError(t, err)
	require.Equal(t, created.GetName(), read.Msg.GetName())
	require.Equal(t, fixture.usersGUID, read.Msg.GetTarget().GetMetaGuid())

	// The accepted draft is decided as a side effect; the failed item's draft is
	// still waiting for a reviewer.
	acceptedDraft, err := client.GetQualitySuggestion(fixture.ctx, withToken(token, &v1pb.GetQualitySuggestionRequest{Name: name(draftValid)}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED, acceptedDraft.Msg.GetStatus())
	require.Equal(t, fixture.usersGUID, acceptedDraft.Msg.GetTarget().GetMetaGuid())

	pendingDraft, err := client.GetQualitySuggestion(fixture.ctx, withToken(token, &v1pb.GetQualitySuggestionRequest{Name: name(draftInvalid)}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, pendingDraft.Msg.GetStatus())

	// A deep link that names no suggestion is NotFound instead of a list read.
	_, err = client.GetQualitySuggestion(fixture.ctx, withToken(token, &v1pb.GetQualitySuggestionRequest{
		Name: qualitySuggestionResourceName(workspaceID, "doesnotexist"),
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// Creating a rule from a suggestion refuses a request target that names a
	// different table: the draft stays pending and no rule is created.
	_, err = client.CreateQualityRule(fixture.ctx, withToken(token, &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:     "direct create from a draft",
			Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
			RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
			Target:    &v1pb.QualityTarget{MetaGuid: "stale;target", MetaType: v1pb.MetaType_VIEW},
			Config:    qualityRowCountConfig(1),
			Severity:  v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		},
		Suggestion: name(draftSingle),
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	stillPending, err := client.GetQualitySuggestion(fixture.ctx, withToken(token, &v1pb.GetQualitySuggestionRequest{Name: name(draftSingle)}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, stillPending.Msg.GetStatus())

	// A matching target creates the rule and accepts the draft.
	single, err := client.CreateQualityRule(fixture.ctx, withToken(token, &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:     "direct create from a draft",
			Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
			RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
			Target:    &v1pb.QualityTarget{MetaGuid: fixture.usersGUID, MetaType: v1pb.MetaType_TABLE},
			Config:    qualityRowCountConfig(1),
			Severity:  v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		},
		Suggestion: name(draftSingle),
	}))
	require.NoError(t, err)
	require.Equal(t, fixture.usersGUID, single.Msg.GetTarget().GetMetaGuid())
	require.Equal(t, v1pb.MetaType_TABLE, single.Msg.GetTarget().GetMetaType())

	decidedDraft, err := client.GetQualitySuggestion(fixture.ctx, withToken(token, &v1pb.GetQualitySuggestionRequest{Name: name(draftSingle)}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED, decidedDraft.Msg.GetStatus())

	// An already-decided draft cannot create a second rule.
	_, err = client.CreateQualityRule(fixture.ctx, withToken(token, &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:     "a second rule from the same draft",
			Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
			RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
			Config:    qualityRowCountConfig(1),
			Severity:  v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		},
		Suggestion: name(draftSingle),
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	// Two concurrent "create a rule from this draft" requests must not both write a
	// rule: the PENDING→ACCEPTED claim is the idempotency key, so exactly one wins
	// and the other is Aborted.
	raceTitle := "concurrent create from a draft"
	draftRace := fixture.seedSuggestion(t, storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		qualityDraftSuggestionPayload(raceTitle))
	createRaceRule := func() error {
		_, err := client.CreateQualityRule(fixture.ctx, withToken(token, &v1pb.CreateQualityRuleRequest{
			Parent: "workspaces/-",
			Rule: &v1pb.QualityRule{
				Title:     raceTitle,
				Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
				RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
				Target:    &v1pb.QualityTarget{MetaGuid: fixture.usersGUID, MetaType: v1pb.MetaType_TABLE},
				Config:    qualityRowCountConfig(1),
				Severity:  v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
			},
			Suggestion: name(draftRace),
		}))
		return err
	}
	var race sync.WaitGroup
	raceErrs := make([]error, 2)
	for index := range raceErrs {
		race.Add(1)
		go func(index int) {
			defer race.Done()
			raceErrs[index] = createRaceRule()
		}(index)
	}
	race.Wait()
	successes, aborted, unexpected := 0, 0, 0
	for _, raceErr := range raceErrs {
		switch {
		case raceErr == nil:
			successes++
		case connect.CodeOf(raceErr) == connect.CodeAborted:
			aborted++
		default:
			unexpected++
		}
	}
	require.Equal(t, 1, successes, "exactly one concurrent create may succeed")
	require.Equal(t, 1, aborted, "the losing create reports the draft as already claimed")
	require.Zero(t, unexpected, "no other failure is acceptable: %v", raceErrs)

	racedRules, err := client.ListQualityRules(fixture.ctx, withToken(token, &v1pb.ListQualityRulesRequest{
		Parent:   "workspaces/-",
		PageSize: 1000,
		Search:   raceTitle,
	}))
	require.NoError(t, err)
	require.Len(t, racedRules.Msg.GetQualityRules(), 1, "one draft may produce at most one rule")

	// The path filters are GUID prefixes. All seeded suggestions share this
	// fixture's table GUID, so the filters narrow to them and nothing else.
	list := func(t *testing.T, request *v1pb.ListQualitySuggestionsRequest) []*v1pb.QualitySuggestion {
		t.Helper()
		request.Parent = "workspaces/-"
		request.PageSize = 100
		resp, err := client.ListQualitySuggestions(fixture.ctx, withToken(token, request))
		require.NoError(t, err)
		return resp.Msg.GetQualitySuggestions()
	}

	require.Len(t, list(t, &v1pb.ListQualitySuggestionsRequest{TargetGuid: fixture.usersGUID}), 5)
	require.Len(t, list(t, &v1pb.ListQualitySuggestionsRequest{Instance: fixture.instanceID}), 5)
	require.Len(t, list(t, &v1pb.ListQualitySuggestionsRequest{Instance: common.FormatInstance(fixture.instanceID)}), 5,
		"an instance resource name is accepted as its GUID segment")
	require.Len(t, list(t, &v1pb.ListQualitySuggestionsRequest{
		Instance: fixture.instanceID,
		Database: fixture.sourceDatabase,
	}), 5)

	tableRequest := func(table string) *v1pb.ListQualitySuggestionsRequest {
		return &v1pb.ListQualitySuggestionsRequest{
			Instance: fixture.instanceID,
			Database: fixture.sourceDatabase,
			Table:    table,
		}
	}
	require.Len(t, list(t, tableRequest("users")), 5, "a table filter selects that table's suggestions")
	require.Empty(t, list(t, tableRequest("orders")), "the fixture's other table has no suggestions")

	pending := list(t, &v1pb.ListQualitySuggestionsRequest{
		TargetGuid: fixture.usersGUID,
		Status:     v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
	})
	require.Len(t, pending, 2, "the invalid item's draft and the label are still pending")

	// Batch decisions: accepting the label writes the column label; rejecting the
	// remaining draft succeeds in the same call.
	decisions, err := client.BatchUpdateQualitySuggestions(fixture.ctx, withToken(token, &v1pb.BatchUpdateQualitySuggestionsRequest{
		Parent: "workspaces/-",
		Requests: []*v1pb.UpdateQualitySuggestionRequest{
			{Name: name(labelSuggestion), Decision: v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED,
				DecisionNote: "matches the profile"},
			{Name: name(draftInvalid), Decision: v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED},
		},
	}))
	require.NoError(t, err)
	require.Len(t, decisions.Msg.GetResults(), 2)
	require.Equal(t, name(labelSuggestion), decisions.Msg.GetResults()[0].GetName(), "the result echoes the suggestion it decided")
	require.Equal(t, name(draftInvalid), decisions.Msg.GetResults()[1].GetName())
	require.Equal(t, v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED, decisions.Msg.GetResults()[0].GetSuggestion().GetStatus())
	require.Equal(t, v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED, decisions.Msg.GetResults()[1].GetSuggestion().GetStatus())

	labels, err := client.ListColumnLabels(fixture.ctx, withToken(token, &v1pb.ListColumnLabelsRequest{
		Parent:    "workspaces/-",
		TableGuid: fixture.usersGUID,
		MetaType:  v1pb.MetaType_TABLE,
	}))
	require.NoError(t, err)
	require.Len(t, labels.Msg.GetColumnLabels(), 1, "accepting a label suggestion asserts the label")
	require.Equal(t, "name", labels.Msg.GetColumnLabels()[0].GetColumn())
	require.Equal(t, v1pb.QualitySemanticType_QUALITY_SEMANTIC_TYPE_FREE_TEXT, labels.Msg.GetColumnLabels()[0].GetLabel())
	require.Equal(t, v1pb.QualityLabelSource_QUALITY_LABEL_SOURCE_LLM, labels.Msg.GetColumnLabels()[0].GetSource())

	// Re-deciding fails per item (already decided / not found) without failing the
	// batch: the response is a success with one error string per bad item.
	redone, err := client.BatchUpdateQualitySuggestions(fixture.ctx, withToken(token, &v1pb.BatchUpdateQualitySuggestionsRequest{
		Parent: "workspaces/-",
		Requests: []*v1pb.UpdateQualitySuggestionRequest{
			{Name: name(labelSuggestion), Decision: v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED},
			{Name: qualitySuggestionResourceName(workspaceID, "doesnotexist"), Decision: v1pb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_REJECTED},
		},
	}))
	require.NoError(t, err)
	require.Len(t, redone.Msg.GetResults(), 2)
	require.Nil(t, redone.Msg.GetResults()[0].GetSuggestion())
	require.Contains(t, redone.Msg.GetResults()[0].GetError(), "already decided")
	require.Nil(t, redone.Msg.GetResults()[1].GetSuggestion())
	require.Contains(t, redone.Msg.GetResults()[1].GetError(), "not found")
}

func qualityRuleNames(rules []*v1pb.QualityRule) []string {
	names := make([]string, 0, len(rules))
	for _, rule := range rules {
		names = append(names, rule.GetName())
	}
	return names
}

// TestDataQualityParameterizedRuleRealServerIntegration covers the path a
// parameterized rule takes: the compiled SQL carries placeholders, the preview
// sends its bound arguments, and execution sends them again. A rule whose SQL
// and arguments were not sent together used to fail the dry run with
// "expected N arguments, got 0".
func TestDataQualityParameterizedRuleRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)
	minValue := "0"
	maxValue := "200"
	config := &v1pb.QualityRuleConfig{
		Config: &v1pb.QualityRuleConfig_Range{Range: &v1pb.RangeConfig{
			Column: "age",
			Min:    &minValue,
			Max:    &maxValue,
		}},
		Filter: &v1pb.QualityFilter{Clauses: []*v1pb.QualityFilterClause{
			{Column: "id", Op: v1pb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_GT, Values: []string{"0"}},
		}},
	}
	rule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		fixture.usersGUID, config)

	// The dry run is the reported failure path: it must send the arguments.
	preview, err := fixture.dataQuality.PreviewQualityRule(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.PreviewQualityRuleRequest{
		Parent: "workspaces/-",
		Rule:   rule,
	}))
	require.NoError(t, err, "a parameterized rule must preview successfully")
	require.NotEmpty(t, preview.Msg.GetCompiledSql())
	require.NotEmpty(t, preview.Msg.GetParameters(), "the preview names the bound values")

	execution := fixture.runToCompletion(t, rule.GetName())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, execution.GetOutcome(), "the fixture's age is within 0..200")
	require.NotEmpty(t, execution.GetExecutedSql())
	require.Equal(t, int64(1), execution.GetTotalRows())
}

// TestDataQualityColumnProfileJsonRealServerIntegration covers a relation with a
// jsonb column: PostgreSQL has neither MIN(jsonb) nor CHAR_LENGTH(jsonb), so the
// aggregate must profile the column by counts and take its distinct count from the
// sample instead of failing the whole table's request.
func TestDataQualityColumnProfileJsonRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `
CREATE TABLE public.audit_log (
  id BIGSERIAL PRIMARY KEY,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  payload JSONB NOT NULL,
  client_mac MACADDR NOT NULL
);
INSERT INTO public.audit_log (created_at, payload, client_mac) VALUES
  ('2026-01-01 00:00:00+00', '{"kind":"login"}', '08:00:2b:01:02:03'),
  ('2026-01-02 00:00:00+00', '{"kind":"audit"}', '08:00:2b:01:02:04'),
  ('2026-01-03 00:00:00+00', '{"kind":"login"}', '08:00:2b:01:02:03');
CREATE MATERIALIZED VIEW public.audit_log_tags AS
  SELECT payload, ARRAY['x']::varchar[] AS tags FROM public.audit_log;
`))

	_, err := env.CreateDataSource(ctx, common.FormatInstance(instanceID), &v1pb.DataSource{
		Type:     v1pb.DataSourceType_READ_ONLY,
		Username: "postgres",
		Password: "postgres",
		Host:     env.PostgresHost,
		Port:     env.PostgresPort,
	}, "readonly", false)
	require.NoError(t, err)
	env.SyncDatabase(ctx, t, databaseName)

	tableGUID := waitForMetaGUIDByName(ctx, t, env,
		fmt.Sprintf("%s;%s", instanceID, sourceDatabase), storepb.MetaType_TABLE, "audit_log")

	client := v1connect.NewDataQualityServiceClient(&http.Client{Timeout: 30 * time.Second}, env.BaseURL)
	resp, err := client.ProfileColumns(ctx, withToken(env.AdminToken(), &v1pb.ProfileColumnsRequest{
		Parent:    "workspaces/-",
		TableGuid: tableGUID,
		MetaType:  v1pb.MetaType_TABLE,
		Columns:   []string{"id", "created_at", "payload", "client_mac"},
	}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.GetColumnProfiles(), 4)
	profiles := make(map[string]*v1pb.ColumnProfile, 4)
	for _, profile := range resp.Msg.GetColumnProfiles() {
		profiles[profile.GetColumn()] = profile
	}

	payload := profiles["payload"].GetProfile()
	require.Equal(t, int64(3), payload.GetTotalRows())
	require.Equal(t, int64(0), payload.GetNullCount())
	require.Equal(t, int64(2), payload.GetDistinctCount())
	require.False(t, payload.GetDistinctEstimated(), "the sample read every row")
	require.Empty(t, payload.GetMinValue())
	require.Empty(t, payload.GetMaxValue())
	require.Nil(t, payload.MinLength)
	require.Nil(t, payload.MaxLength)
	require.NotEmpty(t, payload.GetTopValues())

	// macaddr has equality but no MIN/MAX; profiling it must not fail the request.
	mac := profiles["client_mac"].GetProfile()
	require.Equal(t, int64(3), mac.GetTotalRows())
	require.Equal(t, int64(2), mac.GetDistinctCount())
	require.Empty(t, mac.GetMinValue())
	require.Empty(t, mac.GetMaxValue())
	require.Nil(t, mac.MinLength)

	// A materialized view stores its varchar array as "character varying[]"; it must
	// be profiled as an array (no CHAR_LENGTH) rather than a text scalar.
	viewGUID := waitForMetaGUIDByName(ctx, t, env,
		fmt.Sprintf("%s;%s", instanceID, sourceDatabase), storepb.MetaType_MATERIALIZED_VIEW, "audit_log_tags")
	viewProfiles, err := client.ProfileColumns(ctx, withToken(env.AdminToken(), &v1pb.ProfileColumnsRequest{
		Parent:    "workspaces/-",
		TableGuid: viewGUID,
		MetaType:  v1pb.MetaType_MATERIALIZED_VIEW,
		Columns:   []string{"payload", "tags"},
	}))
	require.NoError(t, err)
	require.Len(t, viewProfiles.Msg.GetColumnProfiles(), 2)
	viewByColumn := make(map[string]*v1pb.ColumnProfile, 2)
	for _, profile := range viewProfiles.Msg.GetColumnProfiles() {
		viewByColumn[profile.GetColumn()] = profile
		require.Nil(t, profile.GetProfile().MinLength, "an array column has no character length")
	}
	// The varchar[] must keep its array facts: exact distinct and MIN/MAX. A regression
	// to a zero-capability column would still satisfy the MinLength assertion above.
	arrayTags := viewByColumn["tags"].GetProfile()
	require.Equal(t, int64(1), arrayTags.GetDistinctCount())
	require.NotEmpty(t, arrayTags.GetMinValue())
	require.NotEmpty(t, arrayTags.GetMaxValue())

	// The ordinary columns still carry the facts their types support.
	require.Equal(t, "1", profiles["id"].GetProfile().GetMinValue())
	require.Equal(t, "3", profiles["id"].GetProfile().GetMaxValue())
	require.NotEmpty(t, profiles["created_at"].GetProfile().GetMinValue())
}

// qualityPtr is a local pointer helper for the optional proto fields.
func qualityPtr[T any](value T) *T { return &value }

// TestDataQualityRuleRejectsUnrunnableColumnTypesRealServerIntegration covers the
// types ColumnKind calls "string" but the engine cannot run text or equality
// operators on: the rule is refused at save time instead of being stored and
// recording ERROR on every execution. The cases the engines do support (jsonb
// equality, CEL) must still save.
func TestDataQualityRuleRejectsUnrunnableColumnTypesRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `
CREATE TABLE public.opaque_probe (
  id BIGSERIAL PRIMARY KEY,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  payload JSONB NOT NULL,
  payload_json JSON NOT NULL,
  doc XML NOT NULL,
  uid UUID NOT NULL,
  tags TEXT[] NOT NULL
);
INSERT INTO public.opaque_probe (created_at, payload, payload_json, doc, uid, tags)
VALUES (now(), '{"k":1}', '{"k":1}', '<a/>', '11111111-1111-1111-1111-111111111111', '{a,b}');
CREATE TABLE public.code_ref (code TEXT PRIMARY KEY);
INSERT INTO public.code_ref (code) VALUES ('a');
CREATE VIEW public.code_numbers AS SELECT 1::bigint AS n;
`))
	_, err := env.CreateDataSource(ctx, common.FormatInstance(instanceID), &v1pb.DataSource{
		Type:     v1pb.DataSourceType_READ_ONLY,
		Username: "postgres",
		Password: "postgres",
		Host:     env.PostgresHost,
		Port:     env.PostgresPort,
	}, "readonly", false)
	require.NoError(t, err)
	env.SyncDatabase(ctx, t, databaseName)

	guidPrefix := fmt.Sprintf("%s;%s", instanceID, sourceDatabase)
	probeGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_TABLE, "opaque_probe")
	refGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_TABLE, "code_ref")
	// A reconciliation's reference is a registry target, so a view is identified by
	// its own object type; a relation that does not exist is named by a well-formed
	// GUID the registry has no row for.
	viewGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_VIEW, "code_numbers")
	droppedGUID := fmt.Sprintf("%s;public;dropped_relation", guidPrefix)
	reference := func(guid string, metaType v1pb.MetaType) *v1pb.CrossTableReference {
		return &v1pb.CrossTableReference{MetaGuid: guid, MetaType: metaType}
	}
	client := v1connect.NewDataQualityServiceClient(&http.Client{Timeout: 30 * time.Second}, env.BaseURL)
	token := env.AdminToken()

	newRule := func(guid string, ruleType v1pb.QualityRuleType, config *v1pb.QualityRuleConfig) *v1pb.QualityRule {
		return &v1pb.QualityRule{
			Title:       "opaque type probe " + ruleType.String(),
			Dimension:   v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
			RuleType:    ruleType,
			Target:      &v1pb.QualityTarget{MetaGuid: guid, MetaType: v1pb.MetaType_TABLE},
			Config:      config,
			Severity:    v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
			Description: "created by the opaque-type integration scenario",
		}
	}
	filterEq := func(column string) *v1pb.QualityFilter {
		return &v1pb.QualityFilter{Clauses: []*v1pb.QualityFilterClause{{
			Column: column,
			Op:     v1pb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_EQ,
			Values: []string{`{"k":1}`},
		}}}
	}
	rowCountWithFilter := func(column string) *v1pb.QualityRuleConfig {
		return &v1pb.QualityRuleConfig{
			Config: &v1pb.QualityRuleConfig_RowCount{RowCount: &v1pb.RowCountConfig{MinRows: qualityPtr(int64(1))}},
			Filter: filterEq(column),
		}
	}

	rejected := []struct {
		name string
		rule *v1pb.QualityRule
		want string
	}{
		{
			name: "regex on jsonb",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_REGEX, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_Regex{Regex: &v1pb.RegexConfig{Column: "payload", Pattern: "^x"}},
			}),
			want: "needs a text type",
		},
		{
			name: "string_length on uuid",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_STRING_LENGTH, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_StringLength{StringLength: &v1pb.StringLengthConfig{
					Column: "uid", MinLen: qualityPtr(int64(10)),
				}},
			}),
			want: "needs a text type",
		},
		{
			name: "unique on json",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_Unique{Unique: &v1pb.UniqueConfig{Column: "payload_json"}},
			}),
			want: "the engine cannot group values of this type",
		},
		{
			name: "unique_combination all columns",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_UniqueCombination{UniqueCombination: &v1pb.UniqueCombinationConfig{
					AllColumns: true,
				}},
			}),
			want: "the engine cannot group values of this type",
		},
		{
			name: "group_check on xml",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_GROUP_CHECK, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_GroupCheck{GroupCheck: &v1pb.GroupCheckConfig{
					Columns: []string{"doc"}, MinRowsPerGroup: qualityPtr(int64(1)),
				}},
			}),
			want: "the engine cannot group values of this type",
		},
		{
			name: "accepted_values on json",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_AcceptedValues{AcceptedValues: &v1pb.AcceptedValuesConfig{
					Column: "payload_json", Values: []string{`{"k":1}`},
				}},
			}),
			want: "the engine cannot compare it with a scalar value",
		},
		{
			name: "null_percent custom values on json",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_NullPercent{NullPercent: &v1pb.NullPercentConfig{
					Column: "payload_json", MaxNullCount: qualityPtr(int64(0)), NullValues: []string{`{}`},
				}},
			}),
			want: "the engine cannot compare it with a scalar value",
		},
		{
			name: "filter on json",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, rowCountWithFilter("payload_json")),
			want: "the engine cannot compare it with a scalar value",
		},
		{
			name: "aggregate MIN on a temporal column",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_AGGREGATE, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_Aggregate{Aggregate: &v1pb.AggregateConfig{
					Column: "created_at", Function: v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MIN,
				}},
			}),
			want: "needs a numeric column",
		},
		{
			name: "cross_table MAX on a temporal right column",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_CrossTable{CrossTable: &v1pb.CrossTableConfig{
					Reference:     reference(probeGUID, v1pb.MetaType_TABLE),
					LeftFunction:  v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT,
					RightFunction: v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MAX,
					RightColumn:   "created_at",
				}},
			}),
			want: "needs a numeric column",
		},
		{
			name: "cross_table MIN on a temporal left column",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_CrossTable{CrossTable: &v1pb.CrossTableConfig{
					Reference:     reference(refGUID, v1pb.MetaType_TABLE),
					LeftFunction:  v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MIN,
					LeftColumn:    "created_at",
					RightFunction: v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT,
				}},
			}),
			want: "needs a numeric column",
		},
		{
			name: "referential between jsonb and text",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_ReferentialIntegrity{ReferentialIntegrity: &v1pb.ReferentialIntegrityConfig{
					ChildColumn: "payload", ParentTable: "code_ref", ParentColumn: "code",
				}},
			}),
			want: "are not comparable",
		},
		{
			name: "cross_table missing right table",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_CrossTable{CrossTable: &v1pb.CrossTableConfig{
					Reference:     reference(droppedGUID, v1pb.MetaType_TABLE),
					LeftFunction:  v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT,
					RightFunction: v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT,
				}},
			}),
			want: "does not exist or was dropped",
		},
		{
			name: "cross_table MIN on json",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_CrossTable{CrossTable: &v1pb.CrossTableConfig{
					Reference:     reference(probeGUID, v1pb.MetaType_TABLE),
					LeftFunction:  v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT,
					RightFunction: v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_MIN,
					RightColumn:   "payload_json",
				}},
			}),
			want: "needs a numeric column",
		},
	}
	for _, test := range rejected {
		_, err := client.CreateQualityRule(ctx, withToken(token, &v1pb.CreateQualityRuleRequest{
			Parent: "workspaces/-", Rule: test.rule,
		}))
		require.Errorf(t, err, "%s must be refused at save time", test.name)
		require.Equalf(t, connect.CodeInvalidArgument, connect.CodeOf(err), "%s: %v", test.name, err)
		require.Containsf(t, err.Error(), test.want, "%s: %v", test.name, err)
	}

	// The dry run rejects the same definitions the save does, so the editor shows
	// the validation message rather than a raw SQL error.
	_, err = client.PreviewQualityRule(ctx, withToken(token, &v1pb.PreviewQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_REGEX, &v1pb.QualityRuleConfig{
			Config: &v1pb.QualityRuleConfig_Regex{Regex: &v1pb.RegexConfig{Column: "payload", Pattern: "^x"}},
		}),
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.Contains(t, err.Error(), "needs a text type")

	accepted := []struct {
		name string
		rule *v1pb.QualityRule
	}{
		{
			name: "unique on jsonb",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_Unique{Unique: &v1pb.UniqueConfig{Column: "payload"}},
			}),
		},
		{
			name: "accepted_values on jsonb",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_AcceptedValues{AcceptedValues: &v1pb.AcceptedValuesConfig{
					Column: "payload", Values: []string{`{"k":1}`},
				}},
			}),
		},
		{
			name: "filter on jsonb",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
				rowCountWithFilter("payload")),
		},
		{
			name: "unique_combination on a bigint and a uuid",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE_COMBINATION, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_UniqueCombination{UniqueCombination: &v1pb.UniqueCombinationConfig{
					Columns: []string{"id", "uid"},
				}},
			}),
		},
		{
			name: "cel on jsonb",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CEL_EXPRESSION, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_CelExpression{CelExpression: &v1pb.CelExpressionConfig{
					Expression: "size(payload) > 0", Columns: []string{"payload"},
				}},
			}),
		},
		{
			name: "referential between two text columns",
			rule: newRule(refGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_REFERENTIAL_INTEGRITY, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_ReferentialIntegrity{ReferentialIntegrity: &v1pb.ReferentialIntegrityConfig{
					ChildColumn: "code", ParentTable: "code_ref", ParentColumn: "code",
				}},
			}),
		},
		{
			name: "cross_table SUM over a view",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_CrossTable{CrossTable: &v1pb.CrossTableConfig{
					Reference:     reference(viewGUID, v1pb.MetaType_VIEW),
					LeftFunction:  v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT,
					RightFunction: v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM,
					RightColumn:   "n",
				}},
			}),
		},
		{
			name: "cross_table COUNT reconciliation",
			rule: newRule(probeGUID, v1pb.QualityRuleType_QUALITY_RULE_TYPE_CROSS_TABLE, &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_CrossTable{CrossTable: &v1pb.CrossTableConfig{
					Reference:     reference(refGUID, v1pb.MetaType_TABLE),
					LeftFunction:  v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT,
					RightFunction: v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_COUNT,
				}},
			}),
		},
	}
	for _, test := range accepted {
		_, err := client.CreateQualityRule(ctx, withToken(token, &v1pb.CreateQualityRuleRequest{
			Parent: "workspaces/-", Rule: test.rule,
		}))
		require.NoErrorf(t, err, "%s must remain saveable", test.name)
	}
}

// TestDataQualityNullPercentOnJSONRunsRealServerIntegration proves the failed-row
// sample is never stricter than the aggregate it is evidence for: a plain
// null_percent rule on a json column (no comparison capability, but IS NULL works)
// must finish with a verdict, not record ERROR because the sample query could not be
// compiled.
func TestDataQualityNullPercentOnJSONRunsRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `
CREATE TABLE public.opaque_null (
  id BIGSERIAL PRIMARY KEY,
  payload_json JSON
);
INSERT INTO public.opaque_null (payload_json) VALUES ('{"a":1}'), (NULL);
`))
	_, err := env.CreateDataSource(ctx, common.FormatInstance(instanceID), &v1pb.DataSource{
		Type:     v1pb.DataSourceType_READ_ONLY,
		Username: "postgres",
		Password: "postgres",
		Host:     env.PostgresHost,
		Port:     env.PostgresPort,
	}, "readonly", false)
	require.NoError(t, err)
	env.SyncDatabase(ctx, t, databaseName)
	guid := waitForMetaGUIDByName(ctx, t, env,
		fmt.Sprintf("%s;%s", instanceID, sourceDatabase), storepb.MetaType_TABLE, "opaque_null")

	fixture := &qualityFixture{
		env:         env,
		ctx:         ctx,
		dataQuality: v1connect.NewDataQualityServiceClient(&http.Client{Timeout: 30 * time.Second}, env.BaseURL),
	}
	rule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		guid, &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_NullPercent{
			NullPercent: &v1pb.NullPercentConfig{Column: "payload_json", MaxNullCount: qualityPtr(int64(0))},
		}})
	execution := fixture.runToCompletion(t, rule.GetName())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, execution.GetOutcome(),
		"one NULL exceeds max_null_count 0")
	require.NotEqual(t, v1pb.QualityStatus_QUALITY_STATUS_ERROR, execution.GetOutcome(),
		"a plain null check must never be an execution error: %s", execution.GetErrorMessage())
	require.Empty(t, execution.GetErrorMessage())
	require.Equal(t, int64(1), execution.GetFailedRows())
	require.Equal(t, int64(2), execution.GetTotalRows())
}

// TestDataQualityExecutionStoreLifecycle covers the execution state machine the
// API and runner rely on, against the real store: a stale planned row is swept
// to ABANDONED, a verdict written without a snapshot keeps the planned target
// and revision, and abandoning a batch closes only its unfinished rows.
// TestDataQualityTargetCycleRetryRealServerIntegration pins the scheduled retry
// budget: an abandoned attempt is retried with the next attempt number, and after
// the configured attempts the cycle settles so the target can advance instead of
// retrying forever.
func TestDataQualityTargetCycleRetryRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)
	rule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityRowCountConfig(1))
	resourceID := rule.GetName()[strings.LastIndex(rule.GetName(), "/")+1:]
	stored, err := fixture.env.Store.GetQualityRule(fixture.ctx, &store.FindQualityRuleMessage{ResourceID: &resourceID})
	require.NoError(t, err)
	require.NotNil(t, stored)
	schedule, err := fixture.env.Store.GetQualityTargetSchedule(fixture.ctx, stored.TargetGUID, stored.TargetType)
	require.NoError(t, err)
	require.NotNil(t, schedule)
	require.NotNil(t, schedule.NextRunAt)
	cycleStart := *schedule.NextRunAt
	const maxAttempts = 3

	abandonAttempt := func(attempt int32) {
		t.Helper()
		batchResourceID, err := common.RandomString(12)
		require.NoError(t, err)
		batch, err := fixture.env.Store.CreateQualityRun(fixture.ctx, &store.QualityRunMessage{
			ResourceID:         batchResourceID,
			InstanceResourceID: fixture.instanceID,
			TargetGUID:         stored.TargetGUID,
			TargetType:         stored.TargetType,
			TargetPath:         stored.TargetPath,
			Trigger:            storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_SCHEDULED,
			Status:             storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_PENDING,
		})
		require.NoError(t, err)
		startedAt := cycleStart.Add(time.Duration(attempt) * time.Minute)
		execution := &store.QualityExecutionMessage{
			RunID:              batch.ID,
			RuleID:             stored.ID,
			RuleRevision:       stored.Revision,
			RuleEngineVersion:  "test",
			TargetGUID:         stored.TargetGUID,
			TargetType:         stored.TargetType,
			TargetPath:         stored.TargetPath,
			InstanceResourceID: fixture.instanceID,
			Trigger:            storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_SCHEDULED,
			Attempt:            attempt,
			StartedAt:          startedAt,
		}
		require.NoError(t, fixture.env.Store.PlanQualityExecutions(fixture.ctx, []*store.QualityExecutionMessage{execution}))
		_, err = fixture.env.Store.AbandonQualityExecutions(fixture.ctx, batch.ID, startedAt.Add(time.Second))
		require.NoError(t, err)
	}
	findDue := func() *store.DueQualityTarget {
		t.Helper()
		targets, err := fixture.env.Store.FindDueQualityTargets(fixture.ctx,
			cycleStart.Add(time.Hour), 200, 50, maxAttempts)
		require.NoError(t, err)
		for _, target := range targets {
			if target.TargetGUID == stored.TargetGUID {
				return target
			}
		}
		t.Fatalf("target %s not in the due set", stored.TargetGUID)
		return nil
	}

	abandonAttempt(1)
	due := findDue()
	require.Len(t, due.Rules, 1)
	require.Equal(t, int32(2), due.Rules[0].Attempt, "an abandoned first attempt is retried as attempt 2")

	abandonAttempt(2)
	due = findDue()
	require.Len(t, due.Rules, 1)
	require.Equal(t, int32(3), due.Rules[0].Attempt)

	abandonAttempt(3)
	due = findDue()
	require.Empty(t, due.Rules, "an exhausted target has no pending rule")
	pending, err := fixture.env.Store.CountPendingQualityTargetRules(fixture.ctx,
		stored.TargetGUID, stored.TargetType, maxAttempts)
	require.NoError(t, err)
	require.Zero(t, pending, "the target cycle can settle after the retry budget")
}

func TestDataQualityExecutionStoreLifecycle(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)
	rule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityRowCountConfig(1))
	resourceID := rule.GetName()[strings.LastIndex(rule.GetName(), "/")+1:]
	stored, err := fixture.env.Store.GetQualityRule(fixture.ctx, &store.FindQualityRuleMessage{ResourceID: &resourceID})
	require.NoError(t, err)
	require.NotNil(t, stored)

	newBatch := func(t *testing.T) *store.QualityRunMessage {
		t.Helper()
		batchResourceID, err := common.RandomString(12)
		require.NoError(t, err)
		batch, err := fixture.env.Store.CreateQualityRun(fixture.ctx, &store.QualityRunMessage{
			ResourceID:         batchResourceID,
			InstanceResourceID: fixture.instanceID,
			TargetGUID:         stored.TargetGUID,
			TargetType:         stored.TargetType,
			TargetPath:         stored.TargetPath,
			Trigger:            storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_MANUAL,
			Status:             storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_PENDING,
		})
		require.NoError(t, err)
		return batch
	}
	plan := func(t *testing.T, batch *store.QualityRunMessage, startedAt time.Time) *store.QualityExecutionMessage {
		t.Helper()
		planned := &store.QualityExecutionMessage{
			RunID:              batch.ID,
			RuleID:             stored.ID,
			RuleRevision:       stored.Revision,
			RuleEngineVersion:  "test",
			TargetGUID:         stored.TargetGUID,
			TargetType:         stored.TargetType,
			TargetPath:         stored.TargetPath,
			InstanceResourceID: fixture.instanceID,
			Trigger:            storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_MANUAL,
			StartedAt:          startedAt,
		}
		require.NoError(t, fixture.env.Store.PlanQualityExecutions(fixture.ctx, []*store.QualityExecutionMessage{planned}))
		require.NotZero(t, planned.ID, "planning must fill the row id")
		return planned
	}

	// A planned row older than the cutoff is swept to ABANDONED, without a
	// verdict, and cannot be finished afterwards.
	staleAt := time.Now().UTC().Add(-30 * time.Minute)
	stale := plan(t, newBatch(t), staleAt)
	abandoned, err := fixture.env.Store.AbandonStaleQualityExecutions(fixture.ctx, staleAt.Add(time.Minute))
	require.NoError(t, err)
	require.Equal(t, int64(1), abandoned)
	staleRow, err := fixture.env.Store.GetQualityExecution(fixture.ctx, stale.ID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_ABANDONED, staleRow.State)
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_UNSPECIFIED, staleRow.Status)
	require.False(t, staleRow.FinishedAt.IsZero())
	require.Error(t, fixture.env.Store.FinishQualityExecution(fixture.ctx, &store.QualityExecutionMessage{
		ID: stale.ID, Status: storepb.QualityStatus_QUALITY_STATUS_PASS, FinishedAt: time.Now().UTC(),
	}), "an abandoned execution must not accept a verdict")

	// A verdict that failed before reading a snapshot keeps the planned target
	// and revision; a real status is required.
	running := plan(t, newBatch(t), time.Now().UTC())
	require.NoError(t, fixture.env.Store.MarkQualityExecutionRunning(fixture.ctx, running.ID, time.Now().UTC()))
	require.NoError(t, fixture.env.Store.FinishQualityExecution(fixture.ctx, &store.QualityExecutionMessage{
		ID:         running.ID,
		Status:     storepb.QualityStatus_QUALITY_STATUS_PASS,
		FailedRows: 0,
		TotalRows:  3,
		StartedAt:  time.Now().UTC(),
		FinishedAt: time.Now().UTC(),
	}))
	finishedRow, err := fixture.env.Store.GetQualityExecution(fixture.ctx, running.ID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED, finishedRow.State)
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_PASS, finishedRow.Status)
	require.Equal(t, stored.Revision, finishedRow.RuleRevision, "the planned revision survives a snapshot-less verdict")
	require.Equal(t, stored.TargetGUID, finishedRow.TargetGUID, "the planned target survives a snapshot-less verdict")
	require.Equal(t, fixture.instanceID, finishedRow.InstanceResourceID)

	// Abandoning a batch closes only PENDING/RUNNING rows: a verdict already
	// written stays COMPLETED and is not counted as abandoned.
	batch := newBatch(t)
	first := plan(t, batch, time.Now().UTC())
	second := plan(t, batch, time.Now().UTC())
	settled := plan(t, batch, time.Now().UTC())
	require.NoError(t, fixture.env.Store.MarkQualityExecutionRunning(fixture.ctx, first.ID, time.Now().UTC()))
	require.NoError(t, fixture.env.Store.MarkQualityExecutionRunning(fixture.ctx, settled.ID, time.Now().UTC()))
	require.NoError(t, fixture.env.Store.FinishQualityExecution(fixture.ctx, &store.QualityExecutionMessage{
		ID:         settled.ID,
		Status:     storepb.QualityStatus_QUALITY_STATUS_WARN,
		StartedAt:  time.Now().UTC(),
		FinishedAt: time.Now().UTC(),
	}))
	closed, err := fixture.env.Store.AbandonQualityExecutions(fixture.ctx, batch.ID, time.Now().UTC())
	require.NoError(t, err)
	require.Equal(t, int64(2), closed)
	for _, id := range []int64{first.ID, second.ID} {
		row, err := fixture.env.Store.GetQualityExecution(fixture.ctx, id)
		require.NoError(t, err)
		require.Equal(t, storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_ABANDONED, row.State)
	}
	settledRow, err := fixture.env.Store.GetQualityExecution(fixture.ctx, settled.ID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED, settledRow.State)
	require.Equal(t, storepb.QualityStatus_QUALITY_STATUS_WARN, settledRow.Status)
}

// TestDataQualitySuggestionJobRunnerConfigFailureRealServerIntegration proves the
// missing seam for the async drafting flow: a job created through the public API is
// claimed by the server's registered qualitysuggestionrunner, and the runner closes
// it when the workspace LLM configuration cannot be resolved. It does not run in
// parallel: it flips a workspace-wide LLM switch that other scenarios assert is off,
// and restores it before returning.
//
// The submission fail-fasts when the provider configuration is unusable, so the job
// has to be queued while a provider exists and lose it before the runner claims it.
// The runner ticks every 5s; the profile is removed immediately after the create
// RPC, and a claim that wins the (tiny) race simply runs a target to a per-target
// failure, which is retried with a fresh provider and job.

func TestDataQualityLLMLimitsRealServerIntegration(t *testing.T) {
	fixture := setupQualityMySQLFixture(t, false)
	token := fixture.env.AdminToken()
	ctx := fixture.ctx
	llmClient := v1connect.NewLLMServiceClient(&http.Client{Timeout: 30 * time.Second}, fixture.env.BaseURL)

	// A workspace that never saved LLM limits reports the server defaults.
	defaults, err := fixture.dataQuality.GetQualityLLMUsage(ctx, withToken(token, &v1pb.GetQualityLLMUsageRequest{
		Parent: "workspaces/-",
	}))
	require.NoError(t, err)
	require.Equal(t, int32(dataquality.DefaultDailyLLMAnalysisLimit), defaults.Msg.GetDailyAnalysisLimit())
	require.Equal(t, int32(dataquality.DefaultDailyColumnAnalysisLimit), defaults.Msg.GetDailyColumnAnalysisLimit())
	require.Equal(t, int32(dataquality.DefaultLLMConcurrencyLimit), defaults.Msg.GetConcurrencyLimit())
	require.Zero(t, defaults.Msg.GetInFlight())
	require.NotNil(t, defaults.Msg.GetResetsAt())
	require.Equal(t, 0, defaults.Msg.GetResetsAt().AsTime().UTC().Hour(), "the reset is 00:00 UTC")
	require.True(t, defaults.Msg.GetResetsAt().AsTime().After(time.Now()))

	// Model capacities are per model; zero means the server default.
	created, err := llmClient.CreateLLMProviderProfile(ctx, withToken(token, &v1pb.CreateLLMProviderProfileRequest{
		Profile: &v1pb.LlmProviderProfile{
			Title:   "integration limits provider",
			Type:    v1pb.LLMProviderType_LLM_PROVIDER_TYPE_OPENAI,
			BaseUrl: "http://127.0.0.1:1/v1",
			ApiKey:  "integration-key",
			Models: []*v1pb.LlmProviderModel{
				{Name: "integration-model", Enabled: true, ContextWindow: 131072, MaxOutputTokens: 4096},
				{Name: "integration-small-model", Enabled: false, ContextWindow: 65536, MaxOutputTokens: 2048},
			},
		},
	}))
	require.NoError(t, err)
	require.Len(t, created.Msg.GetModels(), 2)
	require.Equal(t, int32(131072), created.Msg.GetModels()[0].GetContextWindow())
	require.Equal(t, int32(4096), created.Msg.GetModels()[0].GetMaxOutputTokens())
	require.Equal(t, int32(65536), created.Msg.GetModels()[1].GetContextWindow())
	require.Equal(t, int32(2048), created.Msg.GetModels()[1].GetMaxOutputTokens())
	t.Cleanup(func() {
		_, _ = llmClient.DeleteLLMProviderProfile(context.Background(), withToken(token, &v1pb.DeleteLLMProviderProfileRequest{Name: created.Msg.GetName()}))
	})

	updated, err := llmClient.UpdateLLMProviderProfile(ctx, withToken(token, &v1pb.UpdateLLMProviderProfileRequest{
		Profile: &v1pb.LlmProviderProfile{
			Name: created.Msg.GetName(),
			Models: []*v1pb.LlmProviderModel{
				{Name: "integration-model", Enabled: true, ContextWindow: 131072, MaxOutputTokens: 8192},
			},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"models"}},
	}))
	require.NoError(t, err)
	require.Len(t, updated.Msg.GetModels(), 1)
	require.Equal(t, int32(8192), updated.Msg.GetModels()[0].GetMaxOutputTokens())

	cleared, err := llmClient.UpdateLLMProviderProfile(ctx, withToken(token, &v1pb.UpdateLLMProviderProfileRequest{
		Profile: &v1pb.LlmProviderProfile{
			Name:   created.Msg.GetName(),
			Models: []*v1pb.LlmProviderModel{{Name: "integration-model", Enabled: true}},
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"models"}},
	}))
	require.NoError(t, err)
	require.Zero(t, cleared.Msg.GetModels()[0].GetMaxOutputTokens(), "an explicit zero clears the budget to the server default")
	require.Zero(t, cleared.Msg.GetModels()[0].GetContextWindow(), "an explicit zero clears the window to the server default")

	// A budget that consumes the whole window, or a duplicate model name, is refused.
	for _, models := range [][]*v1pb.LlmProviderModel{
		{{Name: "integration-model", ContextWindow: 16384}},
		{{Name: "integration-model"}, {Name: "integration-model"}},
	} {
		_, err = llmClient.UpdateLLMProviderProfile(ctx, withToken(token, &v1pb.UpdateLLMProviderProfileRequest{
			Profile: &v1pb.LlmProviderProfile{
				Name:   created.Msg.GetName(),
				Models: models,
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"models"}},
		}))
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}

	// The daily and concurrency limits are writable and reported back resolved.
	_, err = fixture.settings.UpdateWorkspaceProfileSetting(ctx, withToken(token, &v1pb.UpdateWorkspaceProfileSettingRequest{
		Setting: &v1pb.WorkspaceProfileSetting{DataQuality: &v1pb.DataQualitySetting{
			EnableLlmAnalysis:        false,
			StoreFailureSamples:      true,
			FailureSampleLimit:       20,
			DailyColumnAnalysisLimit: 77,
			DailyLlmAnalysisLimit:    123,
			LlmConcurrencyLimit:      4,
			MaxColumnsPerAnalysis:    50,
		}},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
	}))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = fixture.settings.UpdateWorkspaceProfileSetting(context.Background(), withToken(token, &v1pb.UpdateWorkspaceProfileSettingRequest{
			Setting:    &v1pb.WorkspaceProfileSetting{},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
		}))
	})

	custom, err := fixture.dataQuality.GetQualityLLMUsage(ctx, withToken(token, &v1pb.GetQualityLLMUsageRequest{
		Parent: "workspaces/-",
	}))
	require.NoError(t, err)
	require.Equal(t, int32(123), custom.Msg.GetDailyAnalysisLimit())
	require.Equal(t, int32(4), custom.Msg.GetConcurrencyLimit())
	require.Equal(t, int32(77), custom.Msg.GetDailyColumnAnalysisLimit())
	require.LessOrEqual(t, custom.Msg.GetDailyAnalysisUsed(), custom.Msg.GetDailyAnalysisLimit())
	require.Zero(t, custom.Msg.GetInFlight())
}

// Suggestions are keyed by proposal identity, not appended: queueing the same
// label twice refreshes the one pending row, and closing it as SUPERSEDED lets a
// later pass queue a fresh row. This exercises the partial unique index and the
// upsert against the real database.
func TestQualitySuggestionQueueIsIdempotentRealServerIntegration(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// A fresh metadata database, so the shared workspace's other scenarios cannot
	// see this test's rows (and vice versa).
	stores := newIsolatedMetadataStore(ctx, t)
	targetGUID := "instances/it;shop;;users"
	signature := dataquality.LabelSuggestionSignature("email")
	payload := qualityLabelSuggestionPayload("email", storepb.QualitySemanticType_QUALITY_SEMANTIC_TYPE_EMAIL)
	queue := func(resourceID string) (*store.QualitySuggestionMessage, bool) {
		queued, created, err := stores.QueueQualitySuggestion(ctx, &store.QualitySuggestionMessage{
			ResourceID: resourceID,
			Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_LABEL,
			Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_PROFILE,
			TargetGUID: targetGUID,
			TargetType: storepb.MetaType_TABLE,
			Signature:  signature,
			Payload:    payload,
			Status:     storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
			Provider:   "profiles/integration",
			Model:      "integration-model",
		})
		require.NoError(t, err)
		return queued, created
	}

	firstID, err := common.RandomString(12)
	require.NoError(t, err)
	first, created := queue(firstID)
	require.True(t, created)
	require.Nil(t, first.RefreshedAt)

	secondID, err := common.RandomString(12)
	require.NoError(t, err)
	second, created := queue(secondID)
	require.False(t, created, "the same proposal must refresh the pending row, not append")
	require.Equal(t, first.ID, second.ID)
	require.Equal(t, first.ResourceID, second.ResourceID)
	require.NotNil(t, second.RefreshedAt)

	pending, err := stores.ListQualitySuggestions(ctx, &store.FindQualitySuggestionMessage{
		TargetGUID: &targetGUID,
		Statuses:   []storepb.QualitySuggestionStatus{storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING},
		Kinds:      []storepb.QualitySuggestionKind{storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_LABEL},
	})
	require.NoError(t, err)
	require.Len(t, pending, 1)

	states, err := stores.QualitySuggestionSignatureStates(ctx, targetGUID,
		storepb.MetaType_TABLE, []string{signature}, nil)
	require.NoError(t, err)
	require.True(t, states[signature].Pending)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_UNSPECIFIED, states[signature].LastDecision)

	superseded, err := stores.SupersedePendingQualitySuggestions(ctx, targetGUID,
		storepb.MetaType_TABLE, []string{signature}, "the column already has a semantic label", nil, time.Now())
	require.NoError(t, err)
	require.Len(t, superseded, 1, "one row was closed")
	require.Zero(t, superseded[0], "a human label proposal has no proposing agent")

	// Closing a proposal is not a reviewer decision: the signature has no last
	// decision, so a later pass may still propose it.
	states, err = stores.QualitySuggestionSignatureStates(ctx, targetGUID,
		storepb.MetaType_TABLE, []string{signature}, nil)
	require.NoError(t, err)
	require.False(t, states[signature].Pending)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_UNSPECIFIED, states[signature].LastDecision)

	againID, err := common.RandomString(12)
	require.NoError(t, err)
	_, created = queue(againID)
	require.True(t, created, "a superseded proposal may be proposed again")

	// A different identity is a different pending proposal.
	otherID, err := common.RandomString(12)
	require.NoError(t, err)
	other, created, err := stores.QueueQualitySuggestion(ctx, &store.QualitySuggestionMessage{
		ResourceID: otherID,
		Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_LABEL,
		Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_PROFILE,
		TargetGUID: targetGUID,
		TargetType: storepb.MetaType_TABLE,
		Signature:  dataquality.LabelSuggestionSignature("phone"),
		Payload:    qualityLabelSuggestionPayload("phone", storepb.QualitySemanticType_QUALITY_SEMANTIC_TYPE_PHONE),
		Status:     storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
	})
	require.NoError(t, err)
	require.True(t, created)
	require.NotEqual(t, first.ID, other.ID)
}

// An identical drafting request is idempotent while the first job is active: the
// second call returns the existing job instead of inserting a second row. The
// partial unique index is what makes this hold under concurrent submissions.

func TestQualitySuggestionReopenRollsBackTheClaimRealServerIntegration(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	stores := newIsolatedMetadataStore(ctx, t)
	targetGUID := "instances/it;shop;;users"
	signature := dataquality.LabelSuggestionSignature("email")
	payload := qualityLabelSuggestionPayload("email", storepb.QualitySemanticType_QUALITY_SEMANTIC_TYPE_EMAIL)

	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	queued, created, err := stores.QueueQualitySuggestion(ctx, &store.QualitySuggestionMessage{
		ResourceID: resourceID,
		Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_LABEL,
		Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_PROFILE,
		TargetGUID: targetGUID,
		TargetType: storepb.MetaType_TABLE,
		Signature:  signature,
		Payload:    payload,
		Status:     storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
	})
	require.NoError(t, err)
	require.True(t, created)

	decided, err := stores.DecideQualitySuggestion(ctx, queued.ResourceID,
		storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED,
		int32(1), "", time.Now())
	require.NoError(t, err)
	require.Nil(t, decided.RefreshedAt)

	reopened, err := stores.ReopenQualitySuggestion(ctx, queued.ResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, reopened.Status)
	require.Nil(t, reopened.DecidedBy)
	require.Nil(t, reopened.DecidedAt)
	require.Empty(t, reopened.DecisionNote)
	require.Nil(t, reopened.RefreshedAt)

	// Reopening is guarded: a PENDING row is not reopened a second time.
	_, err = stores.ReopenQualitySuggestion(ctx, queued.ResourceID)
	require.Error(t, err)
}

// TestDataQualityTargetDirectoryRealServerIntegration covers the P1 aggregate
// reads: the directory groups rules by target in SQL, and one Get returns the
// target's rules and health without the client paging through every rule.
func TestDataQualityTargetDirectoryRealServerIntegration(t *testing.T) {
	fixture := setupQualityMySQLFixture(t, true)
	ordersGUID := waitForMetaGUIDByName(fixture.ctx, t, fixture.env,
		fmt.Sprintf("%s;%s", fixture.instanceID, fixture.sourceDatabase),
		storepb.MetaType_TABLE, "orders")

	fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityRowCountConfig(1))
	fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		fixture.usersGUID, qualityColumnConfig("name"))
	fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		ordersGUID, qualityColumnConfig("amount"))

	list := func(request *v1pb.ListQualityTargetsRequest) *v1pb.ListQualityTargetsResponse {
		t.Helper()
		response, err := fixture.dataQuality.ListQualityTargets(fixture.ctx,
			withToken(fixture.env.AdminToken(), request))
		require.NoError(t, err, "list the quality targets")
		return response.Msg
	}

	// The package shares one workspace, so every read is scoped to this
	// fixture's instance: an unscoped count also sees the other scenarios'
	// targets, which makes the suite order-dependent.
	response := list(&v1pb.ListQualityTargetsRequest{
		Parent:   "workspaces/-",
		Instance: fixture.instanceID,
		PageSize: 100,
		OrderBy:  v1pb.QualityTargetOrder_QUALITY_TARGET_ORDER_NAME,
	})
	require.Len(t, response.GetQualityTargets(), 2, "one row per target, not per rule")
	byGUID := make(map[string]*v1pb.QualityTargetSummary, len(response.GetQualityTargets()))
	for _, target := range response.GetQualityTargets() {
		byGUID[target.GetTarget().GetMetaGuid()] = target
	}
	users := byGUID[fixture.usersGUID]
	require.NotNil(t, users)
	require.Equal(t, int32(2), users.GetRuleCount())
	require.Equal(t, int32(2), users.GetEnabledRuleCount())
	require.Equal(t, int32(0), users.GetPausedRuleCount())
	require.Equal(t, int32(1), users.GetColumnCount(),
		"the checked column is read from the config, not the path snapshot")
	require.Equal(t, "users", users.GetTarget().GetPath().GetObject())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_UNSPECIFIED, users.GetWorstStatus(),
		"no rule has run yet")
	require.Nil(t, users.GetLastRunTime())
	require.False(t, users.GetSchemaChanged())

	orders := byGUID[ordersGUID]
	require.NotNil(t, orders)
	require.Equal(t, int32(1), orders.GetRuleCount())
	require.Equal(t, int32(1), orders.GetColumnCount())
	require.False(t, users.GetOrphaned(), "a listed target still resolves")
	require.False(t, orders.GetOrphaned())

	// The directory also serves the SPA's unfiltered view. Keep one read without the
	// instance filter, but assert containment only: another scenario's targets may
	// be present, which must not make this test order-dependent.
	all := list(&v1pb.ListQualityTargetsRequest{Parent: "workspaces/-", PageSize: 1000})
	listed := make(map[string]struct{}, len(all.GetQualityTargets()))
	for _, target := range all.GetQualityTargets() {
		listed[target.GetTarget().GetMetaGuid()] = struct{}{}
	}
	require.Contains(t, listed, fixture.usersGUID)
	require.Contains(t, listed, ordersGUID)

	// A worst-status value outside the enum is refused instead of silently matching
	// the "never run" rank.
	_, invalidErr := fixture.dataQuality.ListQualityTargets(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.ListQualityTargetsRequest{
			Parent:      "workspaces/-",
			Instance:    fixture.instanceID,
			PageSize:    100,
			WorstStatus: v1pb.QualityStatus(99),
		}))
	require.Error(t, invalidErr)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(invalidErr))

	// The search and the "worst status" filter both narrow the directory.
	require.Len(t, list(&v1pb.ListQualityTargetsRequest{
		Parent:   "workspaces/-",
		Instance: fixture.instanceID,
		PageSize: 100,
		Search:   "orders",
	}).GetQualityTargets(), 1)
	require.Empty(t, list(&v1pb.ListQualityTargetsRequest{
		Parent:      "workspaces/-",
		Instance:    fixture.instanceID,
		PageSize:    100,
		WorstStatus: v1pb.QualityStatus_QUALITY_STATUS_FAIL,
	}).GetQualityTargets(), "nothing has run, so no target is failing")

	// The page token pages the directory rather than the rules behind it.
	paged := list(&v1pb.ListQualityTargetsRequest{Parent: "workspaces/-", Instance: fixture.instanceID, PageSize: 1})
	require.Len(t, paged.GetQualityTargets(), 1)
	require.NotEmpty(t, paged.GetNextPageToken())
	next := list(&v1pb.ListQualityTargetsRequest{Parent: "workspaces/-", Instance: fixture.instanceID, PageSize: 1, PageToken: paged.GetNextPageToken()})
	require.Len(t, next.GetQualityTargets(), 1)
	require.NotEqual(t, paged.GetQualityTargets()[0].GetTarget().GetMetaGuid(), next.GetQualityTargets()[0].GetTarget().GetMetaGuid())

	// One Get returns the target's rules, its summary and its issues.
	get, err := fixture.dataQuality.GetQualityTarget(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
		}))
	require.NoError(t, err, "get the quality target")
	require.Len(t, get.Msg.GetQualityRules(), 2)
	require.Equal(t, int32(2), get.Msg.GetSummary().GetRuleCount())
	require.Equal(t, int32(1), get.Msg.GetSummary().GetColumnCount(),
		"the workspace summary counts the config's checked column")
	require.Equal(t, "users", get.Msg.GetSummary().GetTarget().GetPath().GetObject())
	require.False(t, get.Msg.GetSummary().GetOrphaned())
	require.Empty(t, get.Msg.GetOrphanedReason())
	require.Empty(t, get.Msg.GetOpenIssues())
	// The resolved metadata supplies the target's columns, even for object types
	// that have no COLUMN registry rows (views, external tables).
	columnNames := make([]string, 0, len(get.Msg.GetTargetColumns()))
	for _, column := range get.Msg.GetTargetColumns() {
		require.NotEmpty(t, column.GetType(), "a resolved column carries its engine type")
		columnNames = append(columnNames, column.GetName())
	}
	require.ElementsMatch(t, []string{"id", "name", "age"}, columnNames)

	// A target whose registry row is gone still has rules, so the directory lists it
	// and marks it orphaned; the workspace stays readable from the path snapshot but
	// has no resolved columns.
	orphanGUID := fmt.Sprintf("%s;missing-db;public;gone", fixture.instanceID)
	orphanResourceID, err := common.RandomString(12)
	require.NoError(t, err)
	minRows := int64(1)
	_, err = fixture.env.Store.CreateQualityRule(fixture.ctx, &store.QualityRuleMessage{
		ResourceID: orphanResourceID,
		Title:      "orphan row count",
		Dimension:  storepb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		RuleType:   storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		TargetGUID: orphanGUID,
		TargetType: storepb.MetaType_TABLE,
		TargetPath: &storepb.QualityTargetPath{
			Instance: fixture.instanceID, Database: "missing-db", Schema: "public", Object: "gone",
		},
		Config: &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{
			RowCount: &storepb.RowCountConfig{MinRows: &minRows},
		}},
		Severity: storepb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		State:    storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED,
	}, schedule.Spec{Interval: time.Hour})
	require.NoError(t, err)
	withOrphan := list(&v1pb.ListQualityTargetsRequest{Parent: "workspaces/-", Instance: fixture.instanceID, PageSize: 100})
	orphanSummary := (*v1pb.QualityTargetSummary)(nil)
	for _, target := range withOrphan.GetQualityTargets() {
		if target.GetTarget().GetMetaGuid() == orphanGUID {
			orphanSummary = target
		}
	}
	require.NotNil(t, orphanSummary, "a target with rules stays in the directory")
	require.True(t, orphanSummary.GetOrphaned(), "the directory marks a target whose registry row is gone")
	orphanTarget, err := fixture.dataQuality.GetQualityTarget(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetRequest{
			Parent:     "workspaces/-",
			TargetGuid: orphanGUID,
			MetaType:   v1pb.MetaType_TABLE,
		}))
	require.NoError(t, err, "an orphaned target with rules stays readable")
	require.True(t, orphanTarget.Msg.GetSummary().GetOrphaned())
	require.NotEmpty(t, orphanTarget.Msg.GetOrphanedReason())
	require.Len(t, orphanTarget.Msg.GetQualityRules(), 1)
	require.Empty(t, orphanTarget.Msg.GetTargetColumns(), "an orphaned target has no resolved columns")

	// NOT_EVALUATED and SKIPPED are distinct worst results: a row-count-change check
	// with no baseline is NOT_EVALUATED, so filtering SKIPPED must not match it.
	fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		ordersGUID, qualityRowCountChangeConfig(100))
	// The last rule of a target with no execution is the one just created; find it
	// by its title prefix instead of guessing the resource id.
	ordersRules, err := fixture.dataQuality.ListQualityRules(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.ListQualityRulesRequest{
			Parent:     "workspaces/-",
			TargetGuid: ordersGUID,
		}))
	require.NoError(t, err)
	var changeRule string
	for _, rule := range ordersRules.Msg.GetQualityRules() {
		if rule.GetRuleType() == v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT_CHANGE {
			changeRule = rule.GetName()
		}
	}
	require.NotEmpty(t, changeRule)
	firstExecution := fixture.runToCompletion(t, changeRule)
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED, firstExecution.GetOutcome())

	notEvaluated := list(&v1pb.ListQualityTargetsRequest{
		Parent:      "workspaces/-",
		Instance:    fixture.instanceID,
		PageSize:    100,
		WorstStatus: v1pb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED,
	})
	require.Len(t, notEvaluated.GetQualityTargets(), 1)
	require.Equal(t, ordersGUID, notEvaluated.GetQualityTargets()[0].GetTarget().GetMetaGuid())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_NOT_EVALUATED,
		notEvaluated.GetQualityTargets()[0].GetWorstStatus())
	require.Empty(t, list(&v1pb.ListQualityTargetsRequest{
		Parent:      "workspaces/-",
		Instance:    fixture.instanceID,
		PageSize:    100,
		WorstStatus: v1pb.QualityStatus_QUALITY_STATUS_SKIPPED,
	}).GetQualityTargets(), "a not-evaluated target is not a skipped one")

	// An archived check keeps its open issue in the ledger, but the target workspace
	// no longer counts or lists it (and every listed issue still resolves its rule
	// name).
	failing := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		fixture.usersGUID, qualityRowCountConfig(1_000_000))
	fixture.runToCompletion(t, failing.GetName())
	fixture.waitForIssue(t, failing.GetName(), v1pb.QualityIssueStatus_QUALITY_ISSUE_STATUS_OPEN)
	withIssue, err := fixture.dataQuality.GetQualityTarget(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
		}))
	require.NoError(t, err)
	require.Equal(t, int32(1), withIssue.Msg.GetSummary().GetOpenIssueCount())
	require.Len(t, withIssue.Msg.GetOpenIssues(), 1)
	require.Equal(t, failing.GetName(), withIssue.Msg.GetOpenIssues()[0].GetRule(),
		"an open issue always resolves its rule name")

	_, err = fixture.dataQuality.DeleteQualityRule(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.DeleteQualityRuleRequest{Name: failing.GetName()}))
	require.NoError(t, err)
	afterArchive, err := fixture.dataQuality.GetQualityTarget(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
		}))
	require.NoError(t, err)
	require.Equal(t, int32(2), afterArchive.Msg.GetSummary().GetRuleCount())
	require.Equal(t, int32(0), afterArchive.Msg.GetSummary().GetOpenIssueCount(),
		"an archived rule's issue is not part of the live workspace")
	require.Empty(t, afterArchive.Msg.GetOpenIssues())
	require.Empty(t, list(&v1pb.ListQualityTargetsRequest{
		Parent:       "workspaces/-",
		Instance:     fixture.instanceID,
		PageSize:     100,
		HasOpenIssue: true,
	}).GetQualityTargets(), "the directory counts only live rules' issues")

	// A target that neither has rules nor exists in the registry is NotFound.
	_, err = fixture.dataQuality.GetQualityTarget(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetRequest{
			Parent:     "workspaces/-",
			TargetGuid: fmt.Sprintf("%s;%s;%s;%s", fixture.instanceID, fixture.sourceDatabase, "public", "missing_table"),
			MetaType:   v1pb.MetaType_TABLE,
		}))
	require.Error(t, err)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

// TestDataQualityContractRealServerIntegration covers the target-level contract:
// settings validation, publish/version/diff, the no-op republish, history and the
// filter the runner ANDs into every rule on the target.
func TestDataQualityContractRealServerIntegration(t *testing.T) {
	fixture := setupQualityMySQLFixture(t, true)
	rule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityRowCountConfig(1))

	getContract := func() *v1pb.QualityContract {
		t.Helper()
		response, err := fixture.dataQuality.GetQualityContract(fixture.ctx,
			withToken(fixture.env.AdminToken(), &v1pb.GetQualityContractRequest{
				Parent:     "workspaces/-",
				TargetGuid: fixture.usersGUID,
				MetaType:   v1pb.MetaType_TABLE,
			}))
		require.NoError(t, err, "get the quality contract")
		return response.Msg
	}
	publish := func(note string) *v1pb.PublishQualityContractResponse {
		t.Helper()
		response, err := fixture.dataQuality.PublishQualityContract(fixture.ctx,
			withToken(fixture.env.AdminToken(), &v1pb.PublishQualityContractRequest{
				Parent:     "workspaces/-",
				TargetGuid: fixture.usersGUID,
				MetaType:   v1pb.MetaType_TABLE,
				Note:       note,
			}))
		require.NoError(t, err, "publish the quality contract")
		return response.Msg
	}

	contract := getContract()
	require.Equal(t, int32(0), contract.GetPublishedVersion())
	require.True(t, contract.GetHasUnpublishedChanges())
	require.Equal(t, int32(1), contract.GetCheckCount())
	require.Equal(t, int32(1), contract.GetChangeSummary().GetAdded())

	// The target filter is validated against the target's columns when saved.
	updateSettings := func(settings *v1pb.QualityContractSettings) *v1pb.QualityContract {
		t.Helper()
		response, err := fixture.dataQuality.UpdateQualityContract(fixture.ctx,
			withToken(fixture.env.AdminToken(), &v1pb.UpdateQualityContractRequest{
				Parent:     "workspaces/-",
				TargetGuid: fixture.usersGUID,
				MetaType:   v1pb.MetaType_TABLE,
				Settings:   settings,
			}))
		require.NoError(t, err, "update the quality contract settings")
		return response.Msg
	}
	settings := &v1pb.QualityContractSettings{
		Filter: &v1pb.QualityFilter{Clauses: []*v1pb.QualityFilterClause{{
			Column: "id",
			Op:     v1pb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_GT,
			Values: []string{"0"},
		}}},
		DefaultSeverity: v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
	}
	updated := updateSettings(settings)
	require.Len(t, updated.GetSettings().GetFilter().GetClauses(), 1)
	require.True(t, updated.GetHasUnpublishedChanges(), "settings changed after the first read")

	_, err := fixture.dataQuality.UpdateQualityContract(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.UpdateQualityContractRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
			Settings: &v1pb.QualityContractSettings{
				Filter: &v1pb.QualityFilter{Clauses: []*v1pb.QualityFilterClause{{
					Column: "no_such_column",
					Op:     v1pb.QualityFilterOperator_QUALITY_FILTER_OPERATOR_EQ,
					Values: []string{"x"},
				}}},
			},
		}))
	require.Error(t, err, "a filter naming a missing column is rejected")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	first := publish("first")
	require.False(t, first.GetNoChanges())
	require.Equal(t, int32(1), first.GetRevision().GetVersion())
	require.Equal(t, int32(1), first.GetRevision().GetCheckCount())
	require.Equal(t, int32(1), first.GetRevision().GetChangeSummary().GetAdded())
	require.Equal(t, int32(1), first.GetContract().GetPublishedVersion())
	require.False(t, first.GetContract().GetHasUnpublishedChanges())
	require.NotEmpty(t, first.GetContract().GetPublishedBy())
	require.Equal(t, "first", first.GetContract().GetPublishNote())

	republished := publish("again")
	require.True(t, republished.GetNoChanges())
	require.Equal(t, int32(1), republished.GetRevision().GetVersion(), "republishing unchanged state keeps the version")

	// A new rule is an unpublished addition until the next publish.
	fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityColumnConfig("name"))
	drifted := getContract()
	require.True(t, drifted.GetHasUnpublishedChanges())
	require.Equal(t, int32(2), drifted.GetCheckCount())
	require.Equal(t, int32(1), drifted.GetChangeSummary().GetAdded())

	second := publish("second")
	require.False(t, second.GetNoChanges())
	require.Equal(t, int32(2), second.GetRevision().GetVersion())
	require.Equal(t, int32(2), second.GetRevision().GetCheckCount())
	// The diff counts are computed inside the publish transaction against the
	// previous version, so this version records exactly one addition.
	require.Equal(t, int32(1), second.GetRevision().GetChangeSummary().GetAdded())
	require.Equal(t, int32(0), second.GetRevision().GetChangeSummary().GetModified())
	require.Equal(t, int32(0), second.GetRevision().GetChangeSummary().GetRemoved())
	require.Equal(t, int32(0), second.GetContract().GetChangeSummary().GetAdded(),
		"the returned view compares the live rules with the version just published")

	// History is newest first and a version can be read with its checks.
	history, err := fixture.dataQuality.ListQualityContractRevisions(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.ListQualityContractRevisionsRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
			PageSize:   10,
		}))
	require.NoError(t, err)
	require.Len(t, history.Msg.GetRevisions(), 2)
	require.Equal(t, int32(2), history.Msg.GetRevisions()[0].GetVersion())
	require.Equal(t, int32(1), history.Msg.GetRevisions()[1].GetVersion())

	version2, err := fixture.dataQuality.GetQualityContractRevision(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityContractRevisionRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
			Version:    2,
		}))
	require.NoError(t, err)
	require.Len(t, version2.Msg.GetChecks(), 2)
	require.Equal(t, v1pb.QualityContractChangeKind_QUALITY_CONTRACT_CHANGE_KIND_CHECKS,
		version2.Msg.GetRevision().GetChangeKind(), "the second version changed only its checks")
	require.NotEmpty(t, version2.Msg.GetRevision().GetPlan().GetCoverage(),
		"a published version records the plan it promised")
	require.Contains(t, []string{version2.Msg.GetChecks()[0].GetColumn(), version2.Msg.GetChecks()[1].GetColumn()}, "name",
		"a published check records the config's checked column")
	version1, err := fixture.dataQuality.GetQualityContractRevision(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityContractRevisionRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
			Version:    1,
		}))
	require.NoError(t, err)
	require.Len(t, version1.Msg.GetChecks(), 1)
	require.Equal(t, v1pb.QualityContractChangeKind_QUALITY_CONTRACT_CHANGE_KIND_BOTH,
		version1.Msg.GetRevision().GetChangeKind(), "the first version records everything it added")

	// A plan declaration is staged, diffed, published, and then remains the active
	// plan: the next publish is a no-op until someone edits it again.
	drafted, err := fixture.dataQuality.UpdateQualityContract(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.UpdateQualityContractRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
			Settings:   getContract().GetSettings(),
			Draft: &v1pb.QualityPlan{Coverage: []*v1pb.QualityPlanCoverage{
				{Property: v1pb.QualityCoverageProperty_QUALITY_COVERAGE_PROPERTY_VOLUME, MinChecks: 1},
				{Property: v1pb.QualityCoverageProperty_QUALITY_COVERAGE_PROPERTY_FRESHNESS, MinChecks: 1},
			}},
			StagedBaseVersion: 2,
		}))
	require.NoError(t, err, "stage a plan declaration")
	require.NotNil(t, drafted.Msg.GetStagedPlan())
	require.True(t, drafted.Msg.GetHasUnpublishedChanges())
	require.Len(t, drafted.Msg.GetDiff().GetPlanChanges(), 2, "freshness is added and schema stability removed")
	require.Equal(t, v1pb.QualityPlanChange_KIND_ADDED, drafted.Msg.GetDiff().GetPlanChanges()[0].GetKind())
	require.Equal(t, v1pb.QualityPlanChange_KIND_REMOVED, drafted.Msg.GetDiff().GetPlanChanges()[1].GetKind())

	// A draft written against an older published version is refused, not rebased.
	_, err = fixture.dataQuality.UpdateQualityContract(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.UpdateQualityContractRequest{
			Parent:            "workspaces/-",
			TargetGuid:        fixture.usersGUID,
			MetaType:          v1pb.MetaType_TABLE,
			Settings:          getContract().GetSettings(),
			Draft:             &v1pb.QualityPlan{},
			StagedBaseVersion: 1,
		}))
	require.Error(t, err)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	third := publish("declared plan")
	require.False(t, third.GetNoChanges())
	require.Equal(t, int32(3), third.GetRevision().GetVersion())
	require.Len(t, third.GetRevision().GetPlan().GetCoverage(), 2, "the version records the declared plan")
	require.Equal(t, v1pb.QualityContractChangeKind_QUALITY_CONTRACT_CHANGE_KIND_PLAN, third.GetRevision().GetChangeKind())
	require.NotNil(t, third.GetContract().GetStagedPlan(), "the declaration stays the active plan")
	require.Equal(t, int32(3), third.GetContract().GetStagedBaseVersion())
	require.False(t, third.GetContract().GetHasUnpublishedChanges())

	unchangedPlan := publish("still the declared plan")
	require.True(t, unchangedPlan.GetNoChanges(), "an unchanged declaration republishes as a no-op")

	// The target filter reaches the runner's compiled statement: a row-count rule
	// reads COUNT(*) over the filtered rows.
	execution := fixture.runToCompletion(t, rule.GetName())
	require.Contains(t, execution.GetExecutedSql(), "`id` > ?", "the contract filter is ANDed into the rule's SQL")

	// The workspace gets each rule's recent executions in the same read.
	detail, err := fixture.dataQuality.GetQualityTarget(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
		}))
	require.NoError(t, err)
	historyByRule := make(map[string]*v1pb.QualityRuleHistory, len(detail.Msg.GetRuleHistory()))
	for _, history := range detail.Msg.GetRuleHistory() {
		historyByRule[history.GetRule()] = history
	}
	require.Contains(t, historyByRule, rule.GetName())
	require.Len(t, historyByRule[rule.GetName()].GetExecutions(), 1)
}

// TestDataQualityRunsRealServerIntegration covers the Phase A run read model: a
// manual run plans one batch, the batch carries one slice per target with
// per-target counts, the target summary exposes the latest slice, and executions
// can be read back by run.
func TestDataQualityRunsRealServerIntegration(t *testing.T) {
	fixture := setupQualityMySQLFixture(t, true)
	ordersGUID := waitForMetaGUIDByName(fixture.ctx, t, fixture.env,
		fmt.Sprintf("%s;%s", fixture.instanceID, fixture.sourceDatabase),
		storepb.MetaType_TABLE, "orders")

	usersRule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityRowCountConfig(1))
	// A second rule on the same target: Phase B keeps the target's rules together
	// in one batch (and the batch executes them back to back).
	usersNullRule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityColumnConfig("name"))
	ordersRule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		ordersGUID, qualityRowCountConfig(1))

	executions := fixture.runRules(t, usersRule.GetName(), usersNullRule.GetName(), ordersRule.GetName())
	require.Len(t, executions, 3)
	usersRunName := ""
	ordersRunName := ""
	for _, execution := range executions {
		require.NotEmpty(t, execution.GetRun(), "an execution names the batch that planned it")
		switch execution.GetRule() {
		case usersRule.GetName(), usersNullRule.GetName():
			if usersRunName == "" {
				usersRunName = execution.GetRun()
			}
			require.Equal(t, usersRunName, execution.GetRun(),
				"both checks of one target share its manual batch")
		case ordersRule.GetName():
			ordersRunName = execution.GetRun()
		default:
			t.Fatalf("unexpected rule in the manual run: %q", execution.GetRule())
		}
		fixture.waitForCompletedExecution(t, execution.GetName())
	}
	require.NotEmpty(t, usersRunName)
	require.NotEmpty(t, ordersRunName)
	require.NotEqual(t, usersRunName, ordersRunName,
		"a manual selection spanning two targets becomes one batch per target")

	usersRun, err := fixture.dataQuality.GetQualityRun(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityRunRequest{Name: usersRunName}))
	require.NoError(t, err, "read the users target's batch")
	require.Equal(t, usersRunName, usersRun.Msg.GetName())
	require.Equal(t, v1pb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_MANUAL, usersRun.Msg.GetTrigger())
	require.Equal(t, v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED, usersRun.Msg.GetState())
	require.Equal(t, int32(2), usersRun.Msg.GetCounts().GetTotal(),
		"both checks of the target stay in its batch")
	require.Equal(t, fixture.usersGUID, usersRun.Msg.GetTarget().GetMetaGuid())
	require.Equal(t, v1pb.MetaType_TABLE, usersRun.Msg.GetTarget().GetMetaType())
	require.Equal(t, int32(1), usersRun.Msg.GetRuleRevisionMin())

	ordersRun, err := fixture.dataQuality.GetQualityRun(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityRunRequest{Name: ordersRunName}))
	require.NoError(t, err, "read the orders target's batch")
	require.Equal(t, ordersGUID, ordersRun.Msg.GetTarget().GetMetaGuid())
	require.Equal(t, int32(1), ordersRun.Msg.GetCounts().GetTotal())

	// The run directory filters by target identity and pages like the other lists.
	runs, err := fixture.dataQuality.ListQualityRuns(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.ListQualityRunsRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
			PageSize:   10,
		}))
	require.NoError(t, err)
	require.Len(t, runs.Msg.GetQualityRuns(), 1)
	require.Equal(t, usersRunName, runs.Msg.GetQualityRuns()[0].GetName())
	require.Equal(t, fixture.usersGUID, runs.Msg.GetQualityRuns()[0].GetTarget().GetMetaGuid())

	// Executions can be read back by run, so the flat list can drill into a batch.
	byRun, err := fixture.dataQuality.ListQualityExecutions(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.ListQualityExecutionsRequest{
			Parent:   "workspaces/-",
			Run:      usersRunName,
			PageSize: 10,
		}))
	require.NoError(t, err)
	require.Len(t, byRun.Msg.GetQualityExecutions(), 2)
	for _, execution := range byRun.Msg.GetQualityExecutions() {
		require.Equal(t, usersRunName, execution.GetRun())
	}

	// The target summary carries the latest batch and how many batches touched it.
	detail, err := fixture.dataQuality.GetQualityTarget(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
		}))
	require.NoError(t, err)
	latest := detail.Msg.GetSummary().GetLatestRun()
	require.NotNil(t, latest)
	require.Equal(t, usersRunName, latest.GetName())
	require.Equal(t, fixture.usersGUID, latest.GetTarget().GetMetaGuid())
	require.Equal(t, int32(2), latest.GetCounts().GetTotal(),
		"the latest scan carries both checks of the target")
	require.GreaterOrEqual(t, detail.Msg.GetSummary().GetRunCount(), int32(1))

	// Target-level scheduling: making one target due plans every enabled check of
	// that target into one scheduled batch, and the other target (not due) stays
	// out of it. The target's next slot moves past the run.
	require.NotNil(t, detail.Msg.GetSummary().GetSchedule())
	require.Greater(t, detail.Msg.GetSummary().GetSchedule().GetScheduleInterval().AsDuration(), time.Duration(0))
	madeDueAt := time.Now().UTC()
	require.NoError(t, fixture.env.Store.AdvanceQualityTargetNextRun(fixture.ctx,
		fixture.usersGUID, storepb.MetaType_TABLE, madeDueAt.Add(-time.Minute)))
	var scheduledRun *v1pb.QualityRun
	require.Eventually(t, func() bool {
		executions, err := fixture.dataQuality.ListQualityExecutions(fixture.ctx,
			withToken(fixture.env.AdminToken(), &v1pb.ListQualityExecutionsRequest{
				Parent:     "workspaces/-",
				TargetGuid: fixture.usersGUID,
				Trigger:    v1pb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_SCHEDULED,
				StartTime:  timestamppb.New(madeDueAt),
				PageSize:   10,
			}))
		if err != nil || len(executions.Msg.GetQualityExecutions()) < 2 {
			return false
		}
		first := executions.Msg.GetQualityExecutions()[0]
		if first.GetRun() == "" {
			return false
		}
		for _, execution := range executions.Msg.GetQualityExecutions()[1:] {
			if execution.GetRun() != first.GetRun() {
				return false
			}
		}
		run, err := fixture.dataQuality.GetQualityRun(fixture.ctx,
			withToken(fixture.env.AdminToken(), &v1pb.GetQualityRunRequest{Name: first.GetRun()}))
		if err != nil || run.Msg.GetState() != v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED {
			return false
		}
		scheduledRun = run.Msg
		return true
	}, 60*time.Second, 250*time.Millisecond, "the scheduler never planned the due target: %s", fixture.env.ServerLogs())
	require.Equal(t, v1pb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_SCHEDULED, scheduledRun.GetTrigger())
	require.Equal(t, int32(2), scheduledRun.GetCounts().GetTotal(),
		"one due target plans all of its enabled checks")
	require.Equal(t, fixture.usersGUID, scheduledRun.GetTarget().GetMetaGuid())
	require.Eventually(t, func() bool {
		scheduled, err := fixture.dataQuality.GetQualityTarget(fixture.ctx,
			withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetRequest{
				Parent:     "workspaces/-",
				TargetGuid: fixture.usersGUID,
				MetaType:   v1pb.MetaType_TABLE,
			}))
		if err != nil {
			return false
		}
		nextRun := scheduled.Msg.GetSummary().GetSchedule().GetNextRunTime()
		return nextRun != nil && nextRun.AsTime().After(time.Now())
	}, 10*time.Second, 200*time.Millisecond,
		"the scheduled pass never advanced the target's next slot")

	// A customized target cadence survives the target being reactivated: pause
	// every enabled check, then create a new one. The new schedule must use the
	// target's stored interval, not the workspace default.
	updatedSchedule, err := fixture.dataQuality.UpdateQualityTargetSchedule(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.UpdateQualityTargetScheduleRequest{
			Parent:           "workspaces/-",
			TargetGuid:       fixture.usersGUID,
			MetaType:         v1pb.MetaType_TABLE,
			ScheduleInterval: durationpb.New(6 * time.Hour),
		}))
	require.NoError(t, err, "update the target schedule")
	require.Equal(t, 6*time.Hour, updatedSchedule.Msg.GetScheduleInterval().AsDuration())
	pauseRule := func(name string) {
		t.Helper()
		_, err := fixture.dataQuality.UpdateQualityRule(fixture.ctx,
			withToken(fixture.env.AdminToken(), &v1pb.UpdateQualityRuleRequest{
				Rule: &v1pb.QualityRule{
					Name:  name,
					State: v1pb.QualityRuleState_QUALITY_RULE_STATE_PAUSED,
				},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"state"}},
			}))
		require.NoError(t, err, "pause %s", name)
	}
	pauseRule(usersRule.GetName())
	pauseRule(usersNullRule.GetName())
	pausedDetail, err := fixture.dataQuality.GetQualityTarget(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
		}))
	require.NoError(t, err)
	require.Equal(t, 6*time.Hour, pausedDetail.Msg.GetSummary().GetSchedule().GetScheduleInterval().AsDuration())
	require.Nil(t, pausedDetail.Msg.GetSummary().GetSchedule().GetNextRunTime(),
		"pausing the last enabled check clears the target's next run")
	// Creating a check while every check is paused initializes the target's next
	// run from the row's own 6h interval.
	fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityRowCountConfig(1))
	reactivated, err := fixture.dataQuality.GetQualityTarget(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
		}))
	require.NoError(t, err)
	require.Equal(t, 6*time.Hour, reactivated.Msg.GetSummary().GetSchedule().GetScheduleInterval().AsDuration())
	require.WithinDuration(t, time.Now().Add(6*time.Hour),
		reactivated.Msg.GetSummary().GetSchedule().GetNextRunTime().AsTime(), 2*time.Minute,
		"a reactivated target keeps its stored cadence for the first slot")

	// A run name from another resource shape is rejected.
	_, err = fixture.dataQuality.GetQualityRun(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityRunRequest{
			Name: "workspaces/-/qualityExecutions/1",
		}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// createQualityRuleWithTier creates one row-count check through the public API and
// asks for the given run cadence inside the target's schedule.
func (f *qualityFixture) createQualityRuleWithTier(t *testing.T, guid string, tier v1pb.QualityFrequencyTier) *v1pb.QualityRule {
	t.Helper()

	minRows := int64(0)
	resp, err := f.dataQuality.CreateQualityRule(f.ctx, withToken(f.env.AdminToken(), &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:       fmt.Sprintf("integration %s cadence rule", tier.String()),
			Description: "created by the P1-4 schedule integration scenario",
			Dimension:   v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
			RuleType:    v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
			Target:      &v1pb.QualityTarget{MetaGuid: guid, MetaType: v1pb.MetaType_TABLE},
			Config: &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_RowCount{
				RowCount: &v1pb.RowCountConfig{MinRows: &minRows},
			}},
			Severity:      v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
			FrequencyTier: tier,
		},
	}))
	require.NoError(t, err, "create a quality rule with the %s tier", tier.String())
	return resp.Msg
}

// scheduledQualityExecutions lists one rule's scheduled executions, newest first.
func (f *qualityFixture) scheduledQualityExecutions(t *testing.T, ruleName string) []*v1pb.QualityExecution {
	t.Helper()

	resp, err := f.dataQuality.ListQualityExecutions(f.ctx, withToken(f.env.AdminToken(), &v1pb.ListQualityExecutionsRequest{
		Parent:   "workspaces/-",
		PageSize: 20,
		Rule:     ruleName,
		Trigger:  v1pb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_SCHEDULED,
	}))
	require.NoError(t, err, "list the scheduled executions of %s", ruleName)
	return resp.Msg.GetQualityExecutions()
}

// waitForScheduledQualityExecutions waits until one rule has completed want
// scheduled executions. A manual run never satisfies it, because the scheduler's
// frequency gate only looks at scheduled attempts.
func waitForScheduledQualityExecutions(t *testing.T, fixture *qualityFixture, ruleName string, want int) []*v1pb.QualityExecution {
	t.Helper()

	var executions []*v1pb.QualityExecution
	require.Eventually(t, func() bool {
		executions = fixture.scheduledQualityExecutions(t, ruleName)
		completed := 0
		for _, execution := range executions {
			if execution.GetState() == v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED {
				completed++
			}
		}
		return completed >= want
	}, 90*time.Second, 250*time.Millisecond,
		"the scheduler never completed %d scheduled execution(s) of %s: %s", want, ruleName, fixture.env.ServerLogs())
	return executions
}

// waitForQualityTargetSettled waits until the target's next slot is in the future,
// which is how the runner reports that a due cycle is settled instead of staying
// due on every tick.
func waitForQualityTargetSettled(t *testing.T, fixture *qualityFixture, guid string, metaType storepb.MetaType) time.Time {
	t.Helper()

	var nextRun time.Time
	require.Eventually(t, func() bool {
		schedule, err := fixture.env.Store.GetQualityTargetSchedule(fixture.ctx, guid, metaType)
		if err != nil || schedule == nil || schedule.NextRunAt == nil {
			return false
		}
		nextRun = *schedule.NextRunAt
		return nextRun.After(time.Now())
	}, 30*time.Second, 200*time.Millisecond,
		"the target's next slot never moved into the future: %s", fixture.env.ServerLogs())
	return nextRun
}

// A target can run on a five-field cron expression in an IANA time zone instead of
// an interval, a check can ask for a coarser cadence than its target, and the
// cadence is head-only metadata: editing it appends no revision. The scenario also
// proves the frequency gate lets only the default-tier check run in a second forced
// target cycle and that the target settles afterwards.
func TestDataQualityScheduleTiersRealServerIntegration(t *testing.T) {
	fixture := setupQualityMySQLFixture(t, true)

	defaultRule := fixture.createQualityRuleWithTier(t, fixture.usersGUID,
		v1pb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_UNSPECIFIED)
	weeklyRule := fixture.createQualityRuleWithTier(t, fixture.usersGUID,
		v1pb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_DAILY)
	t.Cleanup(func() {
		for _, name := range []string{defaultRule.GetName(), weeklyRule.GetName()} {
			_, err := fixture.dataQuality.DeleteQualityRule(fixture.ctx,
				withToken(fixture.env.AdminToken(), &v1pb.DeleteQualityRuleRequest{Name: name}))
			require.NoError(t, err, "delete the scenario's rule %s", name)
		}
	})

	// A new check carries the tier it was created with, and the tier is not part of
	// the definition: editing it leaves both the revision and the revision history
	// alone.
	require.Equal(t, v1pb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_DAILY, weeklyRule.GetFrequencyTier())
	resourceID := weeklyRule.GetName()[strings.LastIndex(weeklyRule.GetName(), "/")+1:]
	stored, err := fixture.env.Store.GetQualityRule(fixture.ctx, &store.FindQualityRuleMessage{ResourceID: &resourceID})
	require.NoError(t, err)
	require.NotNil(t, stored)
	revisionsBefore, err := fixture.env.Store.ListQualityRuleRevisions(fixture.ctx, stored.ID, nil, nil)
	require.NoError(t, err)
	require.NotEmpty(t, revisionsBefore, "a new rule records its first revision")

	updated, err := fixture.dataQuality.UpdateQualityRule(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.UpdateQualityRuleRequest{
		Rule: &v1pb.QualityRule{
			Name:          weeklyRule.GetName(),
			FrequencyTier: v1pb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_WEEKLY,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"frequency_tier"}},
	}))
	require.NoError(t, err, "update the run cadence")
	require.Equal(t, v1pb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_WEEKLY, updated.Msg.GetFrequencyTier())
	require.Equal(t, weeklyRule.GetRevision(), updated.Msg.GetRevision(),
		"the run cadence is scheduling metadata, not part of the definition")
	revisionsAfter, err := fixture.env.Store.ListQualityRuleRevisions(fixture.ctx, stored.ID, nil, nil)
	require.NoError(t, err)
	require.Len(t, revisionsAfter, len(revisionsBefore), "editing the cadence appends no revision")

	// Cron round-trip: the expression and its resolved zone come back on the
	// schedule RPC, the target summary and the monitoring basis, and the next run
	// is a future occurrence aligned to the expression's 15-minute boundary.
	cronSchedule, err := fixture.dataQuality.UpdateQualityTargetSchedule(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.UpdateQualityTargetScheduleRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
			Cron:       "*/15 * * * *",
			Timezone:   "Asia/Shanghai",
		}))
	require.NoError(t, err, "schedule the target on cron")
	require.Equal(t, "*/15 * * * *", cronSchedule.Msg.GetCron())
	require.Equal(t, "Asia/Shanghai", cronSchedule.Msg.GetTimezone())
	require.Equal(t, 15*time.Minute, cronSchedule.Msg.GetScheduleInterval().AsDuration(),
		"a cron target stores the expression's nominal gap as the interval")
	nextRun := cronSchedule.Msg.GetNextRunTime().AsTime()
	require.True(t, nextRun.After(time.Now()), "the next cron occurrence is in the future")
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	local := nextRun.In(shanghai)
	require.Zero(t, local.Minute()%15, "the next run sits on a 15-minute boundary in the stored zone")
	require.Zero(t, local.Second())
	require.Zero(t, local.Nanosecond())

	fetched, err := fixture.dataQuality.GetQualityTargetSchedule(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetScheduleRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
		}))
	require.NoError(t, err)
	require.Equal(t, "*/15 * * * *", fetched.Msg.GetCron())
	require.Equal(t, "Asia/Shanghai", fetched.Msg.GetTimezone())

	detail, err := fixture.dataQuality.GetQualityTarget(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
		}))
	require.NoError(t, err)
	require.Equal(t, "*/15 * * * *", detail.Msg.GetSummary().GetSchedule().GetCron())
	require.Equal(t, "Asia/Shanghai", detail.Msg.GetSummary().GetSchedule().GetTimezone())

	// The report's monitoring basis names the expression and its zone.
	report, err := fixture.dataQuality.ExportQualityReport(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.ExportQualityReportRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
			TrendDays:  7,
			Language:   "en-US",
		}))
	require.NoError(t, err, "export the cron target's report")
	require.Contains(t, report.Msg.GetHtmlContent(), "cron */15 * * * * (Asia/Shanghai)")

	// The targets CSV carries the schedule's cron expression and zone next to the
	// interval the directory already exported.
	targetsStream, err := fixture.dataQuality.ExportQualityTargets(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.ExportQualityTargetsRequest{
			Parent:   "workspaces/-",
			Instance: common.FormatInstance(fixture.instanceID),
		}))
	require.NoError(t, err, "open the targets export")
	targetRecords := readQualityExportDocument(t, collectQualityExportChunks(t, targetsStream))
	require.Equal(t, []string{"schedule_cron", "schedule_timezone"}, targetRecords[0][15:17],
		"the new columns are appended after the existing ones")
	var cronRow []string
	for _, record := range targetRecords[1:] {
		if record[0] == fixture.usersGUID {
			cronRow = record
		}
	}
	require.NotNil(t, cronRow, "the cron target is in the targets export")
	require.Equal(t, "*/15 * * * *", cronRow[15])
	require.Equal(t, "Asia/Shanghai", cronRow[16])

	// The API refuses a schedule it cannot resolve: exactly one mode, a five-field
	// expression whose occurrences are at least 15 minutes apart, a known IANA zone.
	invalidSchedules := map[string]*v1pb.UpdateQualityTargetScheduleRequest{
		"both modes": {
			Parent: "workspaces/-", TargetGuid: fixture.usersGUID, MetaType: v1pb.MetaType_TABLE,
			ScheduleInterval: durationpb.New(2 * time.Hour), Cron: "0 2 * * *",
		},
		"neither mode": {
			Parent: "workspaces/-", TargetGuid: fixture.usersGUID, MetaType: v1pb.MetaType_TABLE,
		},
		"cron too frequent": {
			Parent: "workspaces/-", TargetGuid: fixture.usersGUID, MetaType: v1pb.MetaType_TABLE,
			Cron: "* * * * *", Timezone: "UTC",
		},
		"unknown IANA zone": {
			Parent: "workspaces/-", TargetGuid: fixture.usersGUID, MetaType: v1pb.MetaType_TABLE,
			Cron: "0 2 * * *", Timezone: "Not/AZone",
		},
	}
	for name, request := range invalidSchedules {
		_, err := fixture.dataQuality.UpdateQualityTargetSchedule(fixture.ctx,
			withToken(fixture.env.AdminToken(), request))
		require.Error(t, err, name)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), name)
	}

	// The scheduler stamps every scheduled execution with the target due slot the
	// cycle belongs to, and the cadence gate compares slots instead of start times,
	// so a tier equal to the target's own cadence stays exact.
	firstSlot := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
	require.NoError(t, fixture.env.Store.AdvanceQualityTargetNextRun(fixture.ctx,
		fixture.usersGUID, storepb.MetaType_TABLE, firstSlot),
		"make the target due for its first cycle")
	forcedSlot := qualityTargetNextRunSlot(t, fixture, fixture.usersGUID)
	require.WithinDuration(t, firstSlot, forcedSlot, time.Microsecond,
		"the forced due slot is the one the scheduler reads")

	// The frequency gate: one forced target cycle runs both checks, and a second
	// forced cycle right after the first settled plans only the default-tier check.
	// The weekly check already completed inside its window, and the target settles
	// instead of staying due, so the scheduler cannot loop on it.
	require.Len(t, waitForScheduledQualityExecutions(t, fixture, defaultRule.GetName(), 1), 1,
		"the first target cycle runs the default-tier check")
	require.Len(t, waitForScheduledQualityExecutions(t, fixture, weeklyRule.GetName(), 1), 1,
		"the first target cycle also runs the weekly-tier check: nothing completed inside its window yet")
	firstCycleExecutions := qualityScheduledExecutionsForTarget(t, fixture, fixture.usersGUID)
	require.Len(t, firstCycleExecutions, 2, "the first cycle plans one execution per check")
	for _, execution := range firstCycleExecutions {
		require.NotNil(t, execution.ScheduledAt, "a scheduled execution carries the slot it belongs to")
		require.True(t, execution.ScheduledAt.Equal(forcedSlot),
			"execution %d belongs to slot %s, want %s", execution.ID, execution.ScheduledAt, forcedSlot)
	}
	waitForQualityTargetSettled(t, fixture, fixture.usersGUID, storepb.MetaType_TABLE)

	// A manual run carries no due slot, which is what keeps it outside the cadence
	// gate in both directions: it neither blocks a later scheduled cycle nor is
	// blocked by a previous one.
	manualPlanned := fixture.runRules(t, defaultRule.GetName())[0]
	manualExecution := fixture.waitForCompletedExecution(t, manualPlanned.GetName())
	manualRow, err := fixture.env.Store.GetQualityExecution(fixture.ctx,
		qualityExecutionRowID(t, manualExecution.GetName()))
	require.NoError(t, err)
	require.NotNil(t, manualRow)
	require.Nil(t, manualRow.ScheduledAt, "a manual execution has no due slot")

	require.NoError(t, fixture.env.Store.AdvanceQualityTargetNextRun(fixture.ctx,
		fixture.usersGUID, storepb.MetaType_TABLE, time.Now()),
		"make the target due for its second cycle")
	require.Len(t, waitForScheduledQualityExecutions(t, fixture, defaultRule.GetName(), 2), 2,
		"the second target cycle runs the default-tier check again")
	settledAt := waitForQualityTargetSettled(t, fixture, fixture.usersGUID, storepb.MetaType_TABLE)
	require.True(t, settledAt.After(time.Now()),
		"the second cycle settles the target instead of leaving it due")
	require.Len(t, fixture.scheduledQualityExecutions(t, weeklyRule.GetName()), 1,
		"a weekly-tier check does not run again in a second target cycle")

	// Switching back to interval mode clears the cron mode and reschedules from now.
	intervalSchedule, err := fixture.dataQuality.UpdateQualityTargetSchedule(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.UpdateQualityTargetScheduleRequest{
			Parent:           "workspaces/-",
			TargetGuid:       fixture.usersGUID,
			MetaType:         v1pb.MetaType_TABLE,
			ScheduleInterval: durationpb.New(2 * time.Hour),
		}))
	require.NoError(t, err, "schedule the target on an interval again")
	require.Empty(t, intervalSchedule.Msg.GetCron(), "interval mode has no cron expression")
	require.Empty(t, intervalSchedule.Msg.GetTimezone(), "interval mode has no cron zone")
	require.Equal(t, 2*time.Hour, intervalSchedule.Msg.GetScheduleInterval().AsDuration())
	require.WithinDuration(t, time.Now().Add(2*time.Hour),
		intervalSchedule.Msg.GetNextRunTime().AsTime(), 2*time.Minute,
		"a schedule edit reschedules from now")
}

// qualityTargetNextRunSlot reads the due slot the scheduler will use for the
// target. The API does not expose it, so the scenario reads the store directly.
func qualityTargetNextRunSlot(t *testing.T, fixture *qualityFixture, guid string) time.Time {
	t.Helper()

	schedule, err := fixture.env.Store.GetQualityTargetSchedule(fixture.ctx, guid, storepb.MetaType_TABLE)
	require.NoError(t, err)
	require.NotNil(t, schedule)
	require.NotNil(t, schedule.NextRunAt, "the target must be due")
	return *schedule.NextRunAt
}

// qualityScheduledExecutionsForTarget lists the target's completed scheduled
// executions through the store, the only place the due slot is readable.
func qualityScheduledExecutionsForTarget(t *testing.T, fixture *qualityFixture, guid string) []*store.QualityExecutionMessage {
	t.Helper()

	trigger := storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_SCHEDULED
	limit := 50
	executions, err := fixture.env.Store.ListQualityExecutions(fixture.ctx, &store.FindQualityExecutionMessage{
		TargetGUID: &guid,
		Trigger:    &trigger,
		States:     []storepb.QualityExecutionState{storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED},
		Limit:      &limit,
	})
	require.NoError(t, err, "list the target's scheduled executions")
	return executions
}

// qualityExecutionRowID parses the numeric row id off an execution resource name.
func qualityExecutionRowID(t *testing.T, name string) int64 {
	t.Helper()

	id, err := strconv.ParseInt(name[strings.LastIndex(name, "/")+1:], 10, 64)
	require.NoError(t, err, "the execution name %q carries a row id", name)
	return id
}

// qualityCycleStartDrift is how long after its due slot a simulated run starts.
// The real scheduler plans a due target on the next tick, so a run never starts
// exactly at its slot; the tests keep that gap so the slot arithmetic matches
// production.
const qualityCycleStartDrift = 2 * time.Second

// qualityCycle is one simulated target cycle: the due slot the scheduler used and
// the rule ids its due scan returned for that slot.
type qualityCycle struct {
	slot  time.Time
	rules []int64
}

// qualityCycleTargetGUID builds a target GUID this scenario owns, so its rules and
// executions cannot collide with another scenario's.
func qualityCycleTargetGUID(t *testing.T, name string) string {
	t.Helper()

	suffix, err := common.RandomString(8)
	require.NoError(t, err)
	return fmt.Sprintf("cycle-%s-%s;cycle-db;;probe", name, suffix)
}

// createQualityCycleRule creates one enabled row-count check directly through the
// store, so the cadence scenario needs no API validation or target resolution.
func createQualityCycleRule(t *testing.T, fixture *qualityFixture, guid string, tier storepb.QualityFrequencyTier, spec schedule.Spec) *store.QualityRuleMessage {
	t.Helper()

	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	rule, err := fixture.env.Store.CreateQualityRule(fixture.ctx, &store.QualityRuleMessage{
		ResourceID: resourceID,
		Title:      fmt.Sprintf("cycle probe %s", tier.String()),
		Dimension:  storepb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
		RuleType:   storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		TargetGUID: guid,
		TargetType: storepb.MetaType_TABLE,
		TargetPath: &storepb.QualityTargetPath{Instance: "cycle-instance", Database: "cycle-db", Object: "probe"},
		Config: &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{
			RowCount: &storepb.RowCountConfig{},
		}},
		Severity:      storepb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		State:         storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED,
		FrequencyTier: tier,
	}, spec)
	require.NoError(t, err, "create a cycle probe rule with the %s tier", tier.String())
	return rule
}

// archiveQualityCycleRules removes the scenario's rules when it finishes. The
// history stays readable; only the live rules are archived.
func archiveQualityCycleRules(t *testing.T, fixture *qualityFixture, rules ...*store.QualityRuleMessage) {
	t.Cleanup(func() {
		for _, rule := range rules {
			_, err := fixture.env.Store.ArchiveQualityRule(fixture.ctx, rule.ResourceID, 0)
			require.NoError(t, err, "archive the scenario's rule %s", rule.ResourceID)
		}
	})
}

// insertCompletedScheduledExecution writes the completed scheduled execution the
// runner would have produced for one rule in one cycle: it belongs to the due
// slot, starts a couple of seconds later, and carries the revision that ran.
func insertCompletedScheduledExecution(t *testing.T, fixture *qualityFixture, rule *store.QualityRuleMessage, slot time.Time) {
	t.Helper()

	startedAt := slot.Add(qualityCycleStartDrift)
	runResourceID, err := common.RandomString(12)
	require.NoError(t, err)
	var runID int64
	require.NoError(t, fixture.env.Store.GetDB().QueryRowContext(fixture.ctx, `
		INSERT INTO quality_run (resource_id, target_guid, target_type, trigger, status, outcome, started_at, finished_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
		RETURNING id`,
		runResourceID,
		rule.TargetGUID,
		int16(rule.TargetType),
		int16(storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_SCHEDULED),
		int16(storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED),
		int16(storepb.QualityStatus_QUALITY_STATUS_PASS),
		startedAt,
	).Scan(&runID))

	_, err = fixture.env.Store.GetDB().ExecContext(fixture.ctx, `
		INSERT INTO quality_execution
			(run_id, rule_id, rule_revision, target_guid, target_type, trigger, attempt,
			 state, status, started_at, finished_at, scheduled_at)
		VALUES ($1, $2, $3, $4, $5, $6, 1, $7, $8, $9, $9, $10)`,
		runID,
		rule.ID,
		rule.Revision,
		rule.TargetGUID,
		int16(rule.TargetType),
		int16(storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_SCHEDULED),
		int16(storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED),
		int16(storepb.QualityStatus_QUALITY_STATUS_PASS),
		startedAt,
		slot,
	)
	require.NoError(t, err, "write the completed scheduled execution for rule %d", rule.ID)
}

// simulateQualityCycles drives one target through cycles without waiting for the
// scheduler: for each cycle it reads the due scan, writes the completed scheduled
// executions the runner would have produced, asserts the cycle settled, and
// advances the slot the way the runner does (completion + the target's interval).
func simulateQualityCycles(t *testing.T, fixture *qualityFixture, guid string, metaType storepb.MetaType, cycles int) []qualityCycle {
	t.Helper()

	result := make([]qualityCycle, 0, cycles)
	for index := range cycles {
		scheduleRow, err := fixture.env.Store.GetQualityTargetSchedule(fixture.ctx, guid, metaType)
		require.NoError(t, err)
		require.NotNil(t, scheduleRow)
		require.NotNil(t, scheduleRow.NextRunAt)

		// The scheduler tick runs a couple of seconds after the slot.
		now := scheduleRow.NextRunAt.Add(qualityCycleStartDrift)
		dueTargets, err := fixture.env.Store.FindDueQualityTargets(fixture.ctx, now, 1000, 1000, 3)
		require.NoError(t, err)

		var dueTarget *store.DueQualityTarget
		for _, candidate := range dueTargets {
			if candidate.TargetGUID == guid && candidate.TargetType == metaType {
				dueTarget = candidate
				break
			}
		}
		require.NotNilf(t, dueTarget, "the target is not due in cycle %d at slot %s", index+1, *scheduleRow.NextRunAt)

		cycle := qualityCycle{slot: dueTarget.NextRunAt}
		for _, dueRule := range dueTarget.Rules {
			insertCompletedScheduledExecution(t, fixture, dueRule.Rule, cycle.slot)
			cycle.rules = append(cycle.rules, dueRule.Rule.ID)
		}

		// A cycle whose checks either completed or were gated must settle: nothing
		// may stay pending, or the scheduler would retry the same slot forever.
		pending, err := fixture.env.Store.CountPendingQualityTargetRules(fixture.ctx, guid, metaType, 3)
		require.NoError(t, err)
		require.Zero(t, pending, "cycle %d at slot %s still has pending rules", index+1, cycle.slot)

		nextSlot := now.Add(dueTarget.Schedule.NominalInterval(now))
		require.NoError(t, fixture.env.Store.AdvanceQualityTargetNextRun(fixture.ctx, guid, metaType, nextSlot))
		result = append(result, cycle)
	}
	return result
}

// cycleHasRule reports whether the due scan returned one rule in one cycle.
func cycleHasRule(cycle qualityCycle, ruleID int64) bool {
	for _, id := range cycle.rules {
		if id == ruleID {
			return true
		}
	}
	return false
}

// ruleCycleNumbers returns the 1-based cycle numbers in which one rule ran.
func ruleCycleNumbers(cycles []qualityCycle, ruleID int64) []int {
	numbers := make([]int, 0, len(cycles))
	for index, cycle := range cycles {
		if cycleHasRule(cycle, ruleID) {
			numbers = append(numbers, index+1)
		}
	}
	return numbers
}

// ruleRunSlots returns the due slots at which one rule ran.
func ruleRunSlots(cycles []qualityCycle, ruleID int64) []time.Time {
	slots := make([]time.Time, 0, len(cycles))
	for _, cycle := range cycles {
		if cycleHasRule(cycle, ruleID) {
			slots = append(slots, cycle.slot)
		}
	}
	return slots
}

// requireCadenceGap asserts consecutive runs of one rule are never closer than the
// cadence it asked for.
func requireCadenceGap(t *testing.T, slots []time.Time, minimum time.Duration, label string) {
	t.Helper()

	require.NotEmpty(t, slots, "%s runs at least once", label)
	for index := 1; index < len(slots); index++ {
		gap := slots[index].Sub(slots[index-1])
		require.GreaterOrEqual(t, gap, minimum,
			"%s ran at %s and then %s: %s apart, want >= %s", label,
			slots[index-1], slots[index], gap, minimum)
	}
}

// The cadence gate compares due slots, so a check whose tier is coarser than its
// target's interval skips cycles while the default-tier check runs every cycle.
// The cycles are simulated: the scenario writes the completed execution each cycle
// would produce and advances the slot exactly like the runner, which pins the slot
// arithmetic without waiting for the scheduler.
func TestDataQualityIntervalCadenceSlotsRealServerIntegration(t *testing.T) {
	fixture := setupQualityMySQLFixture(t, false)

	// A 15-minute target with a default check and an hourly check. Because a run
	// starts 2s after its slot, the slots drift: the hourly check is eligible in
	// cycle 1, then again once the 15-minute slots have moved a full hour on
	// (cycles 5 and 9).
	fastGUID := qualityCycleTargetGUID(t, "fast")
	fastInterval := schedule.Spec{Interval: 15 * time.Minute}
	fastDefault := createQualityCycleRule(t, fixture, fastGUID,
		storepb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_UNSPECIFIED, fastInterval)
	fastHourly := createQualityCycleRule(t, fixture, fastGUID,
		storepb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_HOURLY, fastInterval)
	archiveQualityCycleRules(t, fixture, fastDefault, fastHourly)

	fastCycles := simulateQualityCycles(t, fixture, fastGUID, storepb.MetaType_TABLE, 9)
	require.Equal(t, []int{1, 5, 9}, ruleCycleNumbers(fastCycles, fastHourly.ID),
		"an hourly check on a 15m target runs once the slot is a full hour past its previous run")
	for index, cycle := range fastCycles {
		require.True(t, cycleHasRule(cycle, fastDefault.ID),
			"the default-tier check runs in every cycle, including cycle %d", index+1)
	}
	requireCadenceGap(t, ruleRunSlots(fastCycles, fastHourly.ID), time.Hour, "hourly check on a 15m target")

	// A 35-minute target cannot fit an hourly check into every cycle: the second
	// cycle is still inside the hour, so the check runs every second cycle and the
	// gaps stay at least an hour.
	oddGUID := qualityCycleTargetGUID(t, "odd")
	oddInterval := schedule.Spec{Interval: 35 * time.Minute}
	oddHourly := createQualityCycleRule(t, fixture, oddGUID,
		storepb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_HOURLY, oddInterval)
	archiveQualityCycleRules(t, fixture, oddHourly)

	oddCycles := simulateQualityCycles(t, fixture, oddGUID, storepb.MetaType_TABLE, 7)
	require.Equal(t, []int{1, 3, 5, 7}, ruleCycleNumbers(oddCycles, oddHourly.ID),
		"an hourly check on a 35m target runs every second cycle, not every cycle")
	requireCadenceGap(t, ruleRunSlots(oddCycles, oddHourly.ID), time.Hour, "hourly check on a 35m target")

	// A 6-hour target proves the daily and weekly tiers too: their gaps follow the
	// tier periods, not the target's cadence.
	slowGUID := qualityCycleTargetGUID(t, "slow")
	slowInterval := schedule.Spec{Interval: 6 * time.Hour}
	slowDaily := createQualityCycleRule(t, fixture, slowGUID,
		storepb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_DAILY, slowInterval)
	slowWeekly := createQualityCycleRule(t, fixture, slowGUID,
		storepb.QualityFrequencyTier_QUALITY_FREQUENCY_TIER_WEEKLY, slowInterval)
	archiveQualityCycleRules(t, fixture, slowDaily, slowWeekly)

	slowCycles := simulateQualityCycles(t, fixture, slowGUID, storepb.MetaType_TABLE, 29)
	dailySlots := ruleRunSlots(slowCycles, slowDaily.ID)
	weeklySlots := ruleRunSlots(slowCycles, slowWeekly.ID)
	require.Len(t, dailySlots, 8, "a daily check on a 6h target runs every fourth cycle")
	require.Len(t, weeklySlots, 2, "a weekly check on a 6h target runs once a week")
	requireCadenceGap(t, dailySlots, 24*time.Hour, "daily check")
	requireCadenceGap(t, weeklySlots, 7*24*time.Hour, "weekly check")
}

// A target whose rule predates the target-level schedule has no
// quality_target_schedule row. The target directory and the workspace must still
// read it: the aggregate's LEFT JOIN yields NULL schedule columns, which the row
// reports as "no cadence" instead of failing the whole page.
func TestDataQualityTargetWithoutScheduleRowRealServerIntegration(t *testing.T) {
	fixture := setupQualityMySQLFixture(t, true)
	rule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityRowCountConfig(1))
	t.Cleanup(func() {
		_, err := fixture.dataQuality.DeleteQualityRule(fixture.ctx,
			withToken(fixture.env.AdminToken(), &v1pb.DeleteQualityRuleRequest{Name: rule.GetName()}))
		require.NoError(t, err, "delete the scenario's rule")
	})

	// Simulate a rule created before the target-level schedule existed: its target
	// has no schedule row.
	_, err := fixture.env.Store.GetDB().ExecContext(fixture.ctx, `
		DELETE FROM quality_target_schedule WHERE target_guid = $1 AND target_type = $2`,
		fixture.usersGUID, int16(storepb.MetaType_TABLE))
	require.NoError(t, err, "drop the target's schedule row")

	// The directory reads the row with empty schedule columns instead of failing.
	listed, err := fixture.dataQuality.ListQualityTargets(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.ListQualityTargetsRequest{
			Parent:   "workspaces/-",
			Instance: common.FormatInstance(fixture.instanceID),
			PageSize: 100,
		}))
	require.NoError(t, err, "a target without a schedule row must not break the directory")
	var listedTarget *v1pb.QualityTargetSummary
	for _, summary := range listed.Msg.GetQualityTargets() {
		if summary.GetTarget().GetMetaGuid() == fixture.usersGUID {
			listedTarget = summary
		}
	}
	require.NotNil(t, listedTarget, "the target is still listed")
	require.Equal(t, int32(1), listedTarget.GetRuleCount())
	require.Nil(t, listedTarget.GetSchedule(), "a target without a schedule row reports no cadence")

	// The store aggregate itself reads the NULL columns as empty values.
	stored, err := fixture.env.Store.ListQualityTargets(fixture.ctx, &store.FindQualityTargetMessage{
		TargetKeys: []store.MetaGUIDKey{{GUID: fixture.usersGUID, ObjectType: storepb.MetaType_TABLE}},
	})
	require.NoError(t, err)
	require.Len(t, stored, 1)
	require.Empty(t, stored[0].ScheduleCron)
	require.Empty(t, stored[0].ScheduleTimeZone)
	require.Zero(t, stored[0].ScheduleInterval)
	require.Nil(t, stored[0].NextRunAt)

	// The workspace still reads too: the rules are there and the schedule is simply
	// absent.
	detail, err := fixture.dataQuality.GetQualityTarget(fixture.ctx,
		withToken(fixture.env.AdminToken(), &v1pb.GetQualityTargetRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
		}))
	require.NoError(t, err, "the workspace must still read without a schedule row")
	require.Len(t, detail.Msg.GetQualityRules(), 1)
	require.Nil(t, detail.Msg.GetSummary().GetSchedule())
}

// TestDataQualityAgentRealServerIntegration covers the built-in agent's identity and
// lifecycle now that the external-agent surface is gone. An administrator creates the
// agent with no bearer credential, the store binds its service-account principal to
// the internal qualityAgent role and the user directory hides that principal, a
// non-administrator owner can list and read exactly the agent they own, the state
// machine is the only lifecycle truth with DISABLED terminal, and the workspace runner
// switch round-trips. The reflection block pins the final client surface: the 18
// surviving agent RPCs are callable and the deleted token, enrollment, memory and
// action-policy RPCs cannot be called again without failing here.
func TestDataQualityAgentRealServerIntegration(t *testing.T) {
	fixture := setupQualityMySQLFixture(t, false)
	adminToken := fixture.env.AdminToken()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	userClient := v1connect.NewUserServiceClient(httpClient, fixture.env.BaseURL)
	iamClient := v1connect.NewIamServiceClient(httpClient, fixture.env.BaseURL)

	ownerName, ownerToken := createQualityAgentTestMember(t, fixture, "owner")
	_, strangerToken := createQualityAgentTestMember(t, fixture, "stranger")

	scope := []string{common.FormatDatabase(fixture.instanceID, fixture.sourceDatabase)}
	providerProfile := fixture.createQualityAgentProvider(t, "fast", "reasoner")
	created, err := fixture.dataQuality.CreateQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.CreateQualityAgentRequest{
			Parent:          "workspaces/-",
			DisplayName:     "quality agent",
			Description:     "surveys the fixture database",
			Owner:           ownerName,
			Language:        "zh-CN",
			ProviderProfile: providerProfile,
			ProviderModel:   "fast",
			Databases:       scope,
			Capabilities:    []string{"suggest", "patrol"},
		}))
	require.NoError(t, err, "an administrator creates the built-in agent")
	agent := created.Msg.GetAgent()
	require.NotNil(t, agent)
	require.Equal(t, providerProfile, agent.GetProviderProfile())
	require.Equal(t, "fast", agent.GetProviderModel())
	require.Equal(t, v1pb.QualityAgentState_QUALITY_AGENT_STATE_DRAFT, agent.GetState(),
		"creation without start leaves a draft")
	require.Equal(t, "quality agent", agent.GetDisplayName())
	require.Equal(t, "surveys the fixture database", agent.GetDescription())
	require.Equal(t, ownerName, agent.GetOwner())
	require.Equal(t, "zh-CN", agent.GetLanguage())
	require.Equal(t, scope, agent.GetDatabases())
	require.ElementsMatch(t, []string{"suggest", "patrol"}, agent.GetCapabilities())
	require.NotEmpty(t, agent.GetConversation(), "the agent's conversation is created with it")

	// The model is part of the selection: two agents on one profile can pin different
	// models, and a model the profile does not enable is refused before the row exists.
	second, err := fixture.dataQuality.CreateQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.CreateQualityAgentRequest{
			Parent:          "workspaces/-",
			DisplayName:     "reasoning agent",
			Owner:           ownerName,
			ProviderProfile: providerProfile,
			ProviderModel:   "reasoner",
			Databases:       scope,
			Capabilities:    []string{"suggest"},
		}))
	require.NoError(t, err)
	require.Equal(t, providerProfile, second.Msg.GetAgent().GetProviderProfile())
	require.Equal(t, "reasoner", second.Msg.GetAgent().GetProviderModel())
	require.NotEqual(t, agent.GetName(), second.Msg.GetAgent().GetName())
	require.Equal(t, "fast", agent.GetProviderModel(), "an independent agent does not move the first one")

	beforeCreate, err := fixture.dataQuality.ListQualityAgents(fixture.ctx,
		withToken(adminToken, &v1pb.ListQualityAgentsRequest{Parent: "workspaces/-", PageSize: 100}))
	require.NoError(t, err)
	_, err = fixture.dataQuality.CreateQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.CreateQualityAgentRequest{
			Parent:          "workspaces/-",
			DisplayName:     "unrunnable agent",
			Owner:           ownerName,
			ProviderProfile: providerProfile,
			ProviderModel:   "ghost",
			Databases:       scope,
			Capabilities:    []string{"suggest"},
		}))
	require.Error(t, err, "a model the profile does not enable is refused")
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	afterCreate, err := fixture.dataQuality.ListQualityAgents(fixture.ctx,
		withToken(adminToken, &v1pb.ListQualityAgentsRequest{Parent: "workspaces/-", PageSize: 100}))
	require.NoError(t, err)
	require.Len(t, afterCreate.Msg.GetQualityAgents(), len(beforeCreate.Msg.GetQualityAgents()),
		"a refused creation leaves no agent row or principal")

	// The adopt capability is a prerequisite: an armed mode is refused instead of being
	// stored and then read back converged to off.
	_, err = fixture.dataQuality.SetQualityAgentAdoption(fixture.ctx,
		withToken(adminToken, &v1pb.SetQualityAgentAdoptionRequest{
			Name: agent.GetName(),
			Adoption: &v1pb.QualityAgentAdoptionSetting{
				Mode: v1pb.QualityAgentAdoptionMode_QUALITY_AGENT_ADOPTION_MODE_PAUSED,
			},
		}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// The response view reads the pair back, and a masked update that does not name it
	// keeps it.
	providerReadBack, err := fixture.dataQuality.GetQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.GetQualityAgentRequest{Name: second.Msg.GetAgent().GetName()}))
	require.NoError(t, err)
	require.Equal(t, "reasoner", providerReadBack.Msg.GetProviderModel())
	updatedSecond, err := fixture.dataQuality.UpdateQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.UpdateQualityAgentRequest{
			QualityAgent: &v1pb.QualityAgent{Name: second.Msg.GetAgent().GetName(), Description: "renamed"},
			UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"description"}},
		}))
	require.NoError(t, err)
	require.Equal(t, "reasoner", updatedSecond.Msg.GetProviderModel(),
		"an update that does not name the model keeps it")

	// Disabling the pinned model changes nothing about the configuration: the read keeps
	// the pair and an edit that leaves it alone is still accepted. The wake is what loses
	// the model (deterministic conversation, triage parks needs-human).
	llmClient := v1connect.NewLLMServiceClient(httpClient, fixture.env.BaseURL)
	_, err = llmClient.UpdateLLMProviderProfile(fixture.ctx,
		withToken(adminToken, &v1pb.UpdateLLMProviderProfileRequest{
			Profile: &v1pb.LlmProviderProfile{
				Name: providerProfile,
				Models: []*v1pb.LlmProviderModel{
					{Name: "fast", Enabled: true},
					{Name: "reasoner", Enabled: false},
				},
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"models"}},
		}))
	require.NoError(t, err, "disable the model the second agent pins")
	staleView, err := fixture.dataQuality.GetQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.GetQualityAgentRequest{Name: second.Msg.GetAgent().GetName()}))
	require.NoError(t, err)
	require.Equal(t, "reasoner", staleView.Msg.GetProviderModel(),
		"the stored pair is configuration, not availability")
	require.Equal(t, providerProfile, staleView.Msg.GetProviderProfile())
	unrelated, err := fixture.dataQuality.UpdateQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.UpdateQualityAgentRequest{
			QualityAgent: &v1pb.QualityAgent{Name: second.Msg.GetAgent().GetName(), Language: "en-US"},
			UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"language"}},
		}))
	require.NoError(t, err, "an edit that leaves the stale pair alone is accepted")
	require.Equal(t, "reasoner", unrelated.Msg.GetProviderModel())
	require.Equal(t, "en-US", unrelated.Msg.GetLanguage())

	// CreateQualityAgentResponse carries no token field any more and
	// RotateQualityAgentToken does not exist, so there is no credential to assert: the
	// compile-time surface below is the assertion.

	// The agent is an internal principal: it holds no workspace-wide binding (the
	// scoped authorizer derives the qualityAgent role on the agent's databases), and
	// the user directory hides it while an audit reference still resolves.
	resourceID := resourceIDFromName(agent.GetName())
	stored, err := fixture.env.Store.GetQualityAgentByResourceID(fixture.ctx, resourceID)
	require.NoError(t, err)
	require.NotNil(t, stored)
	principalName := common.FormatUserUID(stored.PrincipalID)

	policy, err := iamClient.GetWorkspaceIamPolicy(fixture.ctx,
		withToken(adminToken, &v1pb.GetWorkspaceIamPolicyRequest{}))
	require.NoError(t, err)
	require.False(t, iamPolicyBindsMember(policy.Msg.GetPolicy(), "roles/qualityAgent", principalName),
		"the agent principal holds its role through the derived agent scope, not a workspace binding")

	principal, err := userClient.GetUser(fixture.ctx,
		withToken(adminToken, &v1pb.GetUserRequest{Name: principalName}))
	require.NoError(t, err)
	require.Equal(t, v1pb.UserType_SERVICE_ACCOUNT, principal.Msg.GetUserType(),
		"the agent principal is an internal service account, not a person")
	users, err := userClient.ListUsers(fixture.ctx,
		withToken(adminToken, &v1pb.ListUsersRequest{PageSize: 1000}))
	require.NoError(t, err)
	for _, user := range users.Msg.GetUsers() {
		require.NotEqual(t, principalName, user.GetName(),
			"the user directory (and the owner picker behind it) hides internal agent principals")
	}

	// Visibility follows ownership for members; an administrator sees every agent.
	ownerList, err := fixture.dataQuality.ListQualityAgents(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentsRequest{Parent: "workspaces/-", PageSize: 100}))
	require.NoError(t, err)
	require.Contains(t, qualityAgentNames(ownerList.Msg.GetQualityAgents()), agent.GetName(),
		"the owner lists the agent they own")
	ownerRead, err := fixture.dataQuality.GetQualityAgent(fixture.ctx,
		withToken(ownerToken, &v1pb.GetQualityAgentRequest{Name: agent.GetName()}))
	require.NoError(t, err)
	require.Equal(t, ownerName, ownerRead.Msg.GetOwner())
	require.Equal(t, "zh-CN", ownerRead.Msg.GetLanguage())

	adminList, err := fixture.dataQuality.ListQualityAgents(fixture.ctx,
		withToken(adminToken, &v1pb.ListQualityAgentsRequest{Parent: "workspaces/-", PageSize: 100}))
	require.NoError(t, err)
	require.Contains(t, qualityAgentNames(adminList.Msg.GetQualityAgents()), agent.GetName(),
		"an administrator lists every agent")
	_, err = fixture.dataQuality.GetQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.GetQualityAgentRequest{Name: agent.GetName()}))
	require.NoError(t, err)

	strangerList, err := fixture.dataQuality.ListQualityAgents(fixture.ctx,
		withToken(strangerToken, &v1pb.ListQualityAgentsRequest{Parent: "workspaces/-", PageSize: 100}))
	require.NoError(t, err)
	require.NotContains(t, qualityAgentNames(strangerList.Msg.GetQualityAgents()), agent.GetName(),
		"another member does not see an agent they do not own")
	_, err = fixture.dataQuality.GetQualityAgent(fixture.ctx,
		withToken(strangerToken, &v1pb.GetQualityAgentRequest{Name: agent.GetName()}))
	require.Error(t, err, "a non-owner member cannot read the agent")
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err),
		"a non-owner sees nothing of the agent, not even its existence")

	start := func(token string) (*v1pb.QualityAgent, error) {
		response, err := fixture.dataQuality.StartQualityAgent(fixture.ctx,
			withToken(token, &v1pb.StartQualityAgentRequest{Name: agent.GetName()}))
		if err != nil {
			return nil, err
		}
		return response.Msg, nil
	}
	pause := func(token string) (*v1pb.QualityAgent, error) {
		response, err := fixture.dataQuality.PauseQualityAgent(fixture.ctx,
			withToken(token, &v1pb.PauseQualityAgentRequest{Name: agent.GetName()}))
		if err != nil {
			return nil, err
		}
		return response.Msg, nil
	}
	disable := func() (*v1pb.QualityAgent, error) {
		response, err := fixture.dataQuality.DisableQualityAgent(fixture.ctx,
			withToken(adminToken, &v1pb.DisableQualityAgentRequest{Name: agent.GetName()}))
		if err != nil {
			return nil, err
		}
		return response.Msg, nil
	}

	// State transitions are the lifecycle: a draft has nothing to pause, start is
	// idempotent, the owner may pause, and DISABLED is terminal.
	_, err = pause(adminToken)
	require.Error(t, err, "a draft agent is not running; nothing to pause")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	active, err := start(adminToken)
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentState_QUALITY_AGENT_STATE_ACTIVE, active.GetState())
	activeAgain, err := start(adminToken)
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentState_QUALITY_AGENT_STATE_ACTIVE, activeAgain.GetState(),
		"starting an active agent is a no-op")
	paused, err := pause(ownerToken)
	require.NoError(t, err, "the owner may pause the agent they own")
	require.Equal(t, v1pb.QualityAgentState_QUALITY_AGENT_STATE_PAUSED, paused.GetState())
	pausedAgain, err := pause(ownerToken)
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentState_QUALITY_AGENT_STATE_PAUSED, pausedAgain.GetState(),
		"pausing a paused agent is a no-op")
	resumed, err := start(adminToken)
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentState_QUALITY_AGENT_STATE_ACTIVE, resumed.GetState())
	_, err = pause(adminToken)
	require.NoError(t, err)
	disabled, err := disable()
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentState_QUALITY_AGENT_STATE_DISABLED, disabled.GetState())
	_, err = start(adminToken)
	require.Error(t, err, "a disabled agent can never be started again")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = pause(adminToken)
	require.Error(t, err, "a disabled agent cannot be paused either")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	disabledAgain, err := disable()
	require.NoError(t, err, "disabling a disabled agent converges on the same terminal row")
	require.Equal(t, v1pb.QualityAgentState_QUALITY_AGENT_STATE_DISABLED, disabledAgain.GetState())
	readBack, err := fixture.dataQuality.GetQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.GetQualityAgentRequest{Name: agent.GetName()}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentState_QUALITY_AGENT_STATE_DISABLED, readBack.Msg.GetState())

	// The final client surface: the 19 agent RPCs survived, the 19 external-agent RPCs
	// did not. Reflection makes the deletion an assertion instead of a compile-only
	// promise.
	clientSurface := reflect.TypeOf((*v1connect.DataQualityServiceClient)(nil)).Elem()
	for _, removed := range []string{
		"RotateQualityAgentToken",
		"GetQualityAgentReport",
		"GetQualityAgentRunnerStatus", "GetQualityAgentMetrics",
		"ListQualityAgentEnrollments", "GetQualityAgentEnrollmentSummary",
		"GetQualityActionPolicy", "StageQualityPlan",
		"CreateQualityChangeRequest", "GetQualityChangeRequest",
		"ListQualityChangeRequests", "DecideQualityChangeRequest",
		"CreateQualityInvestigation", "GetQualityInvestigation", "ListQualityInvestigations",
		"CreateQualityMemory", "ListQualityMemories", "ConfirmQualityMemory", "DeleteQualityMemory",
	} {
		_, present := clientSurface.MethodByName(removed)
		require.Falsef(t, present, "the removed RPC %s is back on the client surface", removed)
	}
	for _, kept := range []string{
		"CreateQualityAgent", "GetQualityAgent", "ListQualityAgents", "UpdateQualityAgent",
		"StartQualityAgent", "PauseQualityAgent", "DisableQualityAgent",
		"SetQualityAgentAdoption", "AdoptQualityAgentPendingSuggestions", "SendQualityAgentMessage",
		"ListQualityAgentConversationMessages", "ListQualityAgentReports",
		"ListQualityAgentRequests", "GetQualityAgentDecisionRequest", "ListQualityAgentAsks", "GetQualityAgentAsk",
		"GetQualityAgentSession", "ListQualityAgentSessions", "ListQualityAgentSessionMessages",
		"ResumeQualityAgentSession",
	} {
		_, present := clientSurface.MethodByName(kept)
		require.Truef(t, present, "the surviving agent RPC %s is missing from the client surface", kept)
	}

	// The workspace switch is a setting: off by default, writable by an administrator.
	settings, err := fixture.settings.GetWorkspaceProfileSetting(fixture.ctx,
		withToken(adminToken, &v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	require.False(t, settings.Msg.GetDataQuality().GetAgentRunnerEnabled(),
		"the built-in agent runner is off by default")
	enableQualityAgentRunner(t, fixture)
	settings, err = fixture.settings.GetWorkspaceProfileSetting(fixture.ctx,
		withToken(adminToken, &v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	require.True(t, settings.Msg.GetDataQuality().GetAgentRunnerEnabled())
	setQualityAgentRunner(t, fixture, false)
	settings, err = fixture.settings.GetWorkspaceProfileSetting(fixture.ctx,
		withToken(adminToken, &v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	require.False(t, settings.Msg.GetDataQuality().GetAgentRunnerEnabled(),
		"the switch round-trips back off")
}

// TestDataQualityAgentWritesRealServerIntegration covers the writes the in-process
// agent owns now that no HTTP caller can act as the agent. The owner's conversation
// gets a deterministic reply with no model configured, adoption round-trips under the
// owner/administrator split, the enrollment runner admits the covered fixture table as
// a MONITOR session whose deterministic wake records an asset fact through the tool
// pipeline, the work-session reads expose the transcript and an administrator recovers
// a parked session, a blocked escalation is answered by resuming its session, and the patrol
// report runner generates a daily report over a failing period and escalates its
// anomaly for the owner to dismiss. None of the deleted change-request, investigation,
// memory-admin, token, action-policy or enrollment RPCs is called.
func TestDataQualityAgentWritesRealServerIntegration(t *testing.T) {
	fixture := setupQualityMySQLFixture(t, false)
	adminToken := fixture.env.AdminToken()
	ownerName, ownerToken := createQualityAgentTestMember(t, fixture, "writer-owner")
	_, strangerToken := createQualityAgentTestMember(t, fixture, "writer-stranger")

	// Coverage makes the enrollment runner admit the fixture table as a MONITOR session
	// (a TRIAGE admission would need a model); the published contract gives the
	// deterministic wake a plan to survey, so it records one uncovered property as an
	// agent asset fact.
	rule := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_SCHEMA_DRIFT,
		v1pb.QualityDimension_QUALITY_DIMENSION_CONSISTENCY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		fixture.usersGUID, &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_SchemaDrift{
			SchemaDrift: &v1pb.SchemaDriftConfig{},
		}})
	storedRule, err := fixture.env.Store.GetQualityRule(fixture.ctx, &store.FindQualityRuleMessage{
		ResourceID: ptrString(resourceIDFromName(rule.GetName())),
	})
	require.NoError(t, err)
	require.NotNil(t, storedRule)
	_, err = fixture.dataQuality.PublishQualityContract(fixture.ctx,
		withToken(adminToken, &v1pb.PublishQualityContractRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			MetaType:   v1pb.MetaType_TABLE,
		}))
	require.NoError(t, err, "publish the fixture table's quality contract")

	scope := []string{common.FormatDatabase(fixture.instanceID, fixture.sourceDatabase)}
	// The agent still pins a provider and a model, as the dialog requires; the
	// workspace analysis switch stays off, so every wake below is the deterministic one.
	providerProfile := fixture.createQualityAgentProvider(t, "deterministic")
	created, err := fixture.dataQuality.CreateQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.CreateQualityAgentRequest{
			Parent:          "workspaces/-",
			DisplayName:     "writing agent",
			Owner:           ownerName,
			ProviderProfile: providerProfile,
			ProviderModel:   "deterministic",
			Databases:       scope,
			Capabilities:    []string{"suggest", "adopt", "patrol"},
			// Reporting starts off; the scenario turns it on once the queue row exists so
			// the first report already covers an enrolled target.
			ReportSchedule: &v1pb.QualityAgentReportSchedule{
				Frequency: v1pb.QualityAgentReportFrequency_QUALITY_AGENT_REPORT_FREQUENCY_OFF,
			},
			Start: true,
		}))
	require.NoError(t, err)
	agent := created.Msg.GetAgent()
	require.Equal(t, v1pb.QualityAgentState_QUALITY_AGENT_STATE_ACTIVE, agent.GetState())
	agentResourceID := resourceIDFromName(agent.GetName())
	storedAgent, err := fixture.env.Store.GetQualityAgentByResourceID(fixture.ctx, agentResourceID)
	require.NoError(t, err)
	require.NotNil(t, storedAgent)

	// The runner switch is the workspace's gate for every built-in agent loop.
	enableQualityAgentRunner(t, fixture)

	// The owner's question is answered without a model: the conversation wake records a
	// deterministic scope summary, and the front office never exposes raw tool calls.
	sent, err := fixture.dataQuality.SendQualityAgentMessage(fixture.ctx,
		withToken(ownerToken, &v1pb.SendQualityAgentMessageRequest{
			Name:        agent.GetName(),
			MessageBody: "Which tables are in scope?",
			RequestId:   "dq-agent-integration-1",
		}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER, sent.Msg.GetRole())
	require.Equal(t, "Which tables are in scope?", sent.Msg.GetContent())
	_, err = fixture.dataQuality.SendQualityAgentMessage(fixture.ctx,
		withToken(adminToken, &v1pb.SendQualityAgentMessageRequest{
			Name:        agent.GetName(),
			MessageBody: "an administrator cannot speak as the owner",
		}))
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	var reply *v1pb.QualityAgentSessionMessage
	require.Eventually(t, func() bool {
		response, err := fixture.dataQuality.ListQualityAgentConversationMessages(fixture.ctx,
			withToken(ownerToken, &v1pb.ListQualityAgentConversationMessagesRequest{
				Parent:   agent.GetName(),
				PageSize: 100,
			}))
		if err != nil {
			return false
		}
		for _, message := range response.Msg.GetQualityAgentConversationMessages() {
			if message.GetRole() == v1pb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT &&
				strings.Contains(message.GetContent(), "Scope:") {
				reply = message
				return true
			}
		}
		return false
	}, 30*time.Second, 250*time.Millisecond,
		"the deterministic conversation wake never answered: %s", fixture.env.ServerLogs())
	require.Empty(t, reply.GetToolCalls(),
		"the owner's conversation stays product content, not the model's raw tool calls")
	conversation, err := fixture.dataQuality.ListQualityAgentConversationMessages(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentConversationMessagesRequest{
			Parent:   agent.GetName(),
			PageSize: 100,
		}))
	require.NoError(t, err)
	for _, message := range conversation.Msg.GetQualityAgentConversationMessages() {
		if message.GetRole() == v1pb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER {
			require.Equal(t, v1pb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK, message.GetOrigin(),
				"the owner conversation hides internal wake/event inputs")
		}
	}
	adminConversation, err := fixture.dataQuality.ListQualityAgentConversationMessages(fixture.ctx,
		withToken(adminToken, &v1pb.ListQualityAgentConversationMessagesRequest{
			Parent:   agent.GetName(),
			PageSize: 100,
		}))
	require.NoError(t, err, "an administrator may read the agent conversation")
	require.NotEmpty(t, adminConversation.Msg.GetQualityAgentConversationMessages())

	// Older history is anchored on a seq, not on the offset token: the newest page
	// carries the token while more remains, the client polls with after_seq, and it
	// scrolls back with before_seq=<oldest loaded seq> so an append cannot shift the
	// page it is walking. Both follow-up questions make the conversation several
	// rows deep.
	for _, body := range []string{"Which tables are stale?", "Which tables are healthy?"} {
		_, err = fixture.dataQuality.SendQualityAgentMessage(fixture.ctx,
			withToken(ownerToken, &v1pb.SendQualityAgentMessageRequest{
				Name:        agent.GetName(),
				MessageBody: body,
			}))
		require.NoError(t, err)
	}
	var loadedConversation []*v1pb.QualityAgentSessionMessage
	require.Eventually(t, func() bool {
		loaded, err := fixture.dataQuality.ListQualityAgentConversationMessages(fixture.ctx,
			withToken(ownerToken, &v1pb.ListQualityAgentConversationMessagesRequest{
				Parent:   agent.GetName(),
				PageSize: 100,
			}))
		if err != nil || len(loaded.Msg.GetQualityAgentConversationMessages()) < 4 {
			return false
		}
		loadedConversation = loaded.Msg.GetQualityAgentConversationMessages()
		return loadedConversation[len(loadedConversation)-1].GetRole() ==
			v1pb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT
	}, 30*time.Second, 250*time.Millisecond,
		"the conversation never recorded the follow-up questions: %s", fixture.env.ServerLogs())
	for index := 1; index < len(loadedConversation); index++ {
		require.Less(t, loadedConversation[index-1].GetSeq(), loadedConversation[index].GetSeq(),
			"the newest page is chronological")
	}

	newestPage, err := fixture.dataQuality.ListQualityAgentConversationMessages(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentConversationMessagesRequest{
			Parent:   agent.GetName(),
			PageSize: 2,
		}))
	require.NoError(t, err)
	require.Len(t, newestPage.Msg.GetQualityAgentConversationMessages(), 2)
	require.NotEmpty(t, newestPage.Msg.GetNextPageToken(), "the newest page advertises more history")
	anchor := newestPage.Msg.GetQualityAgentConversationMessages()[0].GetSeq()
	olderConversation, err := fixture.dataQuality.ListQualityAgentConversationMessages(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentConversationMessagesRequest{
			Parent:    agent.GetName(),
			BeforeSeq: anchor,
			PageSize:  100,
		}))
	require.NoError(t, err)
	require.Empty(t, olderConversation.Msg.GetNextPageToken(),
		"an older-history page is anchored and carries no offset token")
	olderMessages := olderConversation.Msg.GetQualityAgentConversationMessages()
	require.NotEmpty(t, olderMessages, "older history exists below the newest page")
	for index, message := range olderMessages {
		require.Less(t, message.GetSeq(), anchor)
		if index > 0 {
			require.Less(t, olderMessages[index-1].GetSeq(), message.GetSeq(),
				"older history is chronological")
		}
	}

	// Walking the same history two rows at a time must find exactly the rows the
	// single large page returned: the anchor is the oldest loaded seq, so no row is
	// skipped or repeated at a page boundary.
	var walkedHistory []*v1pb.QualityAgentSessionMessage
	walkAnchor := anchor
	for page := 0; page < 20; page++ {
		olderPage, err := fixture.dataQuality.ListQualityAgentConversationMessages(fixture.ctx,
			withToken(ownerToken, &v1pb.ListQualityAgentConversationMessagesRequest{
				Parent:    agent.GetName(),
				BeforeSeq: walkAnchor,
				PageSize:  2,
			}))
		require.NoError(t, err)
		require.Empty(t, olderPage.Msg.GetNextPageToken(),
			"an anchored page never carries an offset token")
		pageMessages := olderPage.Msg.GetQualityAgentConversationMessages()
		if len(pageMessages) == 0 {
			break
		}
		// Each page is chronological and pages walk towards the start, so prepending
		// reconstructs the transcript.
		walkedHistory = slices.Concat(pageMessages, walkedHistory)
		walkAnchor = pageMessages[0].GetSeq()
		if len(pageMessages) < 2 {
			break
		}
	}
	require.Len(t, walkedHistory, len(olderMessages),
		"paging by small steps finds the same history as one large page")
	for index := range walkedHistory {
		require.Equal(t, olderMessages[index].GetSeq(), walkedHistory[index].GetSeq(),
			"the walked page boundary neither skips nor repeats a row")
	}

	// A live append above the anchor must not move the page a client is walking: the
	// same anchor returns the same rows before and after a new owner message lands.
	readAnchoredRows := func() []int64 {
		page, err := fixture.dataQuality.ListQualityAgentConversationMessages(fixture.ctx,
			withToken(ownerToken, &v1pb.ListQualityAgentConversationMessagesRequest{
				Parent:    agent.GetName(),
				BeforeSeq: anchor,
				PageSize:  2,
			}))
		require.NoError(t, err)
		seqs := []int64{}
		for _, message := range page.Msg.GetQualityAgentConversationMessages() {
			seqs = append(seqs, message.GetSeq())
		}
		return seqs
	}
	rowsBeforeAppend := readAnchoredRows()
	_, err = fixture.dataQuality.SendQualityAgentMessage(fixture.ctx,
		withToken(ownerToken, &v1pb.SendQualityAgentMessageRequest{
			Name:        agent.GetName(),
			MessageBody: "Does the anchored page move when I send this?",
		}))
	require.NoError(t, err)
	require.Equal(t, rowsBeforeAppend, readAnchoredRows(),
		"an append above the anchor does not shift the older page")

	// after_seq returns only what is newer than the caller's watermark, and never a
	// page token: the poll is its own loop.
	pollAnchor := loadedConversation[1].GetSeq()
	polled, err := fixture.dataQuality.ListQualityAgentConversationMessages(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentConversationMessagesRequest{
			Parent:   agent.GetName(),
			AfterSeq: pollAnchor,
			PageSize: 100,
		}))
	require.NoError(t, err)
	require.Empty(t, polled.Msg.GetNextPageToken())
	polledMessages := polled.Msg.GetQualityAgentConversationMessages()
	require.NotEmpty(t, polledMessages, "after_seq returns the rows newer than the watermark")
	for index, message := range polledMessages {
		require.Greater(t, message.GetSeq(), pollAnchor)
		if index > 0 {
			require.Less(t, polledMessages[index-1].GetSeq(), message.GetSeq())
		}
	}

	// A page is walked by exactly one cursor: the offset token, after_seq or
	// before_seq.
	_, err = fixture.dataQuality.ListQualityAgentConversationMessages(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentConversationMessagesRequest{
			Parent:    agent.GetName(),
			BeforeSeq: anchor,
			PageToken: newestPage.Msg.GetNextPageToken(),
		}))
	require.Error(t, err, "before_seq and page_token cannot be combined")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = fixture.dataQuality.ListQualityAgentConversationMessages(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentConversationMessagesRequest{
			Parent:    agent.GetName(),
			AfterSeq:  anchor,
			BeforeSeq: anchor,
		}))
	require.Error(t, err, "after_seq and before_seq cannot be combined")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = fixture.dataQuality.ListQualityAgentConversationMessages(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentConversationMessagesRequest{
			Parent:    agent.GetName(),
			BeforeSeq: -1,
		}))
	require.Error(t, err, "before_seq cannot be negative")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// Adoption is the owner's guardrail: they may turn it off or back to PAUSED, while
	// ACTIVE stays an administrator decision.
	adoptionPaused, err := fixture.dataQuality.SetQualityAgentAdoption(fixture.ctx,
		withToken(ownerToken, &v1pb.SetQualityAgentAdoptionRequest{
			Name:     agent.GetName(),
			Adoption: &v1pb.QualityAgentAdoptionSetting{Mode: v1pb.QualityAgentAdoptionMode_QUALITY_AGENT_ADOPTION_MODE_PAUSED},
		}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentAdoptionMode_QUALITY_AGENT_ADOPTION_MODE_PAUSED,
		adoptionPaused.Msg.GetAdoption().GetMode())
	_, err = fixture.dataQuality.SetQualityAgentAdoption(fixture.ctx,
		withToken(ownerToken, &v1pb.SetQualityAgentAdoptionRequest{
			Name:     agent.GetName(),
			Adoption: &v1pb.QualityAgentAdoptionSetting{Mode: v1pb.QualityAgentAdoptionMode_QUALITY_AGENT_ADOPTION_MODE_ACTIVE},
		}))
	require.Error(t, err, "only an administrator may enable automatic adoption")
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	adoptionActive, err := fixture.dataQuality.SetQualityAgentAdoption(fixture.ctx,
		withToken(adminToken, &v1pb.SetQualityAgentAdoptionRequest{
			Name:     agent.GetName(),
			Adoption: &v1pb.QualityAgentAdoptionSetting{Mode: v1pb.QualityAgentAdoptionMode_QUALITY_AGENT_ADOPTION_MODE_ACTIVE},
		}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentAdoptionMode_QUALITY_AGENT_ADOPTION_MODE_ACTIVE,
		adoptionActive.Msg.GetAdoption().GetMode())
	adoptionOff, err := fixture.dataQuality.SetQualityAgentAdoption(fixture.ctx,
		withToken(ownerToken, &v1pb.SetQualityAgentAdoptionRequest{
			Name:     agent.GetName(),
			Adoption: &v1pb.QualityAgentAdoptionSetting{Mode: v1pb.QualityAgentAdoptionMode_QUALITY_AGENT_ADOPTION_MODE_OFF},
		}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentAdoptionMode_QUALITY_AGENT_ADOPTION_MODE_OFF,
		adoptionOff.Msg.GetAdoption().GetMode())

	// The enrollment runner admits the covered table on its next tick and the session
	// runner wakes it; both are real runner loops, so the wait is bounded by their
	// 60-second and 3-second ticks.
	session := waitForQualityAgentTargetSession(t, fixture, agent.GetName(), fixture.usersGUID)
	require.Equal(t, v1pb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_MONITOR, session.GetMode())
	require.Equal(t, v1pb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED, session.GetState())

	// Work sessions are product reads: the owner and administrators may read,
	// while a stranger must not learn that the session exists.
	ownerSession, err := fixture.dataQuality.GetQualityAgentSession(fixture.ctx,
		withToken(ownerToken, &v1pb.GetQualityAgentSessionRequest{Name: session.GetName()}))
	require.NoError(t, err, "the owner reads their own work session")
	require.Equal(t, session.GetName(), ownerSession.Msg.GetName())
	// The front-office conversation is a kind=2 session and is not part of the
	// target work-session surface; its raw system/tool rows are not exposed by
	// the product conversation read either.
	require.NotEmpty(t, agent.GetConversation())
	_, err = fixture.dataQuality.GetQualityAgentSession(fixture.ctx,
		withToken(ownerToken, &v1pb.GetQualityAgentSessionRequest{Name: agent.GetConversation()}))
	require.Error(t, err, "the conversation session is not a work session")
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	ownerSessions, err := fixture.dataQuality.ListQualityAgentSessions(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentSessionsRequest{
			Parent: "workspaces/-",
			Agent:  agent.GetName(),
		}))
	require.NoError(t, err, "the owner lists their own agent's sessions")
	require.Contains(t,
		qualityAgentSessionNames(ownerSessions.Msg.GetQualityAgentSessions()), session.GetName())
	_, err = fixture.dataQuality.ListQualityAgentSessions(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentSessionsRequest{Parent: "workspaces/-"}))
	require.Error(t, err, "an owner must name an agent")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = fixture.dataQuality.ListQualityAgentSessionMessages(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentSessionMessagesRequest{Parent: session.GetName()}))
	require.NoError(t, err, "the owner reads the transcript")

	_, err = fixture.dataQuality.GetQualityAgentSession(fixture.ctx,
		withToken(strangerToken, &v1pb.GetQualityAgentSessionRequest{Name: session.GetName()}))
	require.Error(t, err, "a stranger cannot read the session")
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = fixture.dataQuality.ListQualityAgentSessions(fixture.ctx,
		withToken(strangerToken, &v1pb.ListQualityAgentSessionsRequest{
			Parent: "workspaces/-",
			Agent:  agent.GetName(),
		}))
	require.Error(t, err, "a stranger cannot list another agent's sessions")
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = fixture.dataQuality.ListQualityAgentSessionMessages(fixture.ctx,
		withToken(strangerToken, &v1pb.ListQualityAgentSessionMessagesRequest{Parent: session.GetName()}))
	require.Error(t, err, "a stranger cannot read another agent's transcript")
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	adminSessions, err := fixture.dataQuality.ListQualityAgentSessions(fixture.ctx,
		withToken(adminToken, &v1pb.ListQualityAgentSessionsRequest{Parent: "workspaces/-"}))
	require.NoError(t, err, "an administrator lists every session")
	require.Contains(t,
		qualityAgentSessionNames(adminSessions.Msg.GetQualityAgentSessions()), session.GetName())

	// The deterministic monitor wake surveys the published plan and records the gap as an
	// asset fact through the agent's tool path, attributed to its internal principal.
	survey := waitForQualityAgentSessionMessage(t, fixture, session.GetName(), func(message *v1pb.QualityAgentSessionMessage) bool {
		return message.GetRole() == v1pb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ENGINE &&
			strings.Contains(message.GetContent(), "deterministic survey")
	})
	require.NotEmpty(t, survey.GetContent())
	ownerMessages, err := fixture.dataQuality.ListQualityAgentSessionMessages(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentSessionMessagesRequest{Parent: session.GetName()}))
	require.NoError(t, err, "the owner reads the populated transcript")
	require.NotEmpty(t, ownerMessages.Msg.GetQualityAgentSessionMessages())
	ownerContents := make([]string, 0, len(ownerMessages.Msg.GetQualityAgentSessionMessages()))
	for _, message := range ownerMessages.Msg.GetQualityAgentSessionMessages() {
		ownerContents = append(ownerContents, message.GetContent())
	}
	require.Contains(t, strings.Join(ownerContents, "\n"), "deterministic survey",
		"the owner sees the runner's wake conclusion")
	if len(ownerMessages.Msg.GetQualityAgentSessionMessages()) > 1 {
		anchor := ownerMessages.Msg.GetQualityAgentSessionMessages()[1].GetSeq()
		older, err := fixture.dataQuality.ListQualityAgentSessionMessages(fixture.ctx,
			withToken(ownerToken, &v1pb.ListQualityAgentSessionMessagesRequest{
				Parent:    session.GetName(),
				BeforeSeq: anchor,
				PageSize:  100,
			}))
		require.NoError(t, err, "the owner walks older history by seq anchor")
		for _, message := range older.Msg.GetQualityAgentSessionMessages() {
			require.Less(t, message.GetSeq(), anchor)
		}
	}

	adminSession, err := fixture.dataQuality.GetQualityAgentSession(fixture.ctx,
		withToken(adminToken, &v1pb.GetQualityAgentSessionRequest{Name: session.GetName()}))
	require.NoError(t, err, "an administrator reads the same work session")
	require.Equal(t, session.GetName(), adminSession.Msg.GetName())

	// A reasoning value survives the store -> API path the owner reads. The
	// deterministic wake has no model, so append a row through the store; the
	// owner's read is still the assertion that matters.
	reasoningWorkspaceID, err := fixture.env.Store.GetWorkspaceID(fixture.ctx)
	require.NoError(t, err)
	storedSession, err := fixture.env.Store.GetQualityAgentSession(fixture.ctx, resourceIDFromName(session.GetName()))
	require.NoError(t, err)
	require.NotNil(t, storedSession)
	appended, err := fixture.env.Store.AppendQualityAgentTranscriptMessage(fixture.ctx, &store.QualityAgentTranscriptMessage{
		SessionID:      storedSession.ID,
		WorkspaceID:    reasoningWorkspaceID,
		Wake:           survey.GetWake(),
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Content:        "reasoning probe",
		Reasoning:      "the model's private thought",
		IdempotencyKey: "integration:reasoning-probe",
	})
	require.NoError(t, err)
	reasoned, err := fixture.dataQuality.ListQualityAgentSessionMessages(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentSessionMessagesRequest{
			Parent:   session.GetName(),
			AfterSeq: appended.Seq - 1,
			PageSize: 10,
		}))
	require.NoError(t, err)
	require.Len(t, reasoned.Msg.GetQualityAgentSessionMessages(), 1)
	require.Equal(t, "the model's private thought", reasoned.Msg.GetQualityAgentSessionMessages()[0].GetReasoning())
	var fact *store.QualityMemoryMessage
	require.Eventually(t, func() bool {
		facts, err := fixture.env.Store.ListQualityMemories(fixture.ctx,
			&store.FindQualityMemoryMessage{Subject: &fixture.usersGUID})
		if err != nil {
			return false
		}
		for _, candidate := range facts {
			if candidate.Kind == storepb.QualityMemoryKind_QUALITY_MEMORY_KIND_ASSET_FACT &&
				candidate.Source == storepb.QualityMemorySource_QUALITY_MEMORY_SOURCE_AGENT &&
				candidate.Status == storepb.QualityMemoryStatus_QUALITY_MEMORY_STATUS_CONFIRMED {
				fact = candidate
				return true
			}
		}
		return false
	}, 30*time.Second, 250*time.Millisecond,
		"the deterministic monitor wake recorded no asset fact: %s", fixture.env.ServerLogs())
	require.Contains(t, fact.Statement, "uncovered propert")
	require.NotNil(t, fact.CreatedBy)
	require.Equal(t, int32(storedAgent.PrincipalID), *fact.CreatedBy,
		"the asset fact is attributed to the agent's internal principal")

	// Build the report period the runner reads: a daily 00:00 UTC report covers
	// yesterday, so a completed failing execution there makes the period unhealthy.
	insertFailedQualityExecution(t, fixture, storedRule,
		time.Now().UTC().Truncate(24*time.Hour).Add(-12*time.Hour))
	updated, err := fixture.dataQuality.UpdateQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.UpdateQualityAgentRequest{
			QualityAgent: &v1pb.QualityAgent{
				Name: agent.GetName(),
				ReportSchedule: &v1pb.QualityAgentReportSchedule{
					Frequency: v1pb.QualityAgentReportFrequency_QUALITY_AGENT_REPORT_FREQUENCY_DAILY,
					Time:      "00:00",
					Timezone:  "UTC",
				},
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"report_schedule"}},
		}))
	require.NoError(t, err, "turn the daily patrol report on")
	require.Equal(t, v1pb.QualityAgentReportFrequency_QUALITY_AGENT_REPORT_FREQUENCY_DAILY,
		updated.Msg.GetReportSchedule().GetFrequency())

	// Administrator recovery: a stuck session is resumed through the audited RPC.
	sessionResourceID := resourceIDFromName(session.GetName())
	parkSession := func() *store.QualityAgentSessionMessage {
		var parked *store.QualityAgentSessionMessage
		require.Eventually(t, func() bool {
			fresh, err := fixture.env.Store.GetQualityAgentSession(fixture.ctx, sessionResourceID)
			if err != nil || fresh == nil ||
				fresh.State != storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED ||
				fresh.LeaseUntil != nil {
				return false
			}
			blocked, applied, err := fixture.env.Store.UpdateQualityAgentSessionState(fixture.ctx,
				fresh.ResourceID, fresh.Revision,
				storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_BLOCKED,
				"needs-human", "a person must decide", nil)
			if err != nil || !applied {
				return false
			}
			parked = blocked
			return true
		}, 30*time.Second, 100*time.Millisecond,
			"the fixture could not park the session: %s", fixture.env.ServerLogs())
		return parked
	}
	parked := parkSession()
	_, err = fixture.dataQuality.ResumeQualityAgentSession(fixture.ctx,
		withToken(ownerToken, &v1pb.ResumeQualityAgentSessionRequest{
			Name:             session.GetName(),
			ExpectedRevision: parked.Revision,
		}))
	require.Error(t, err, "resuming a session is administrator recovery, not an owner action")
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	resumed, err := fixture.dataQuality.ResumeQualityAgentSession(fixture.ctx,
		withToken(adminToken, &v1pb.ResumeQualityAgentSessionRequest{
			Name:             session.GetName(),
			ExpectedRevision: parked.Revision,
		}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED, resumed.Msg.GetState())
	require.Empty(t, resumed.Msg.GetBlockedCode())

	// The resumed session wakes once more (the resume advanced its wake); let that wake
	// settle so the second park is not racing it.
	require.Eventually(t, func() bool {
		fresh, err := fixture.env.Store.GetQualityAgentSession(fixture.ctx, sessionResourceID)
		if err != nil || fresh == nil {
			return false
		}
		// A deterministic daily review does not increment WakeCount; either a real wake or
		// a completed review settles the row after the resume.
		return fresh.State == storepb.QualityAgentSessionState_QUALITY_AGENT_SESSION_STATE_ENABLED &&
			fresh.LeaseUntil == nil &&
			(fresh.WakeCount > parked.WakeCount || fresh.UpdatedAt.After(parked.UpdatedAt))
	}, 30*time.Second, 100*time.Millisecond,
		"the resumed session never finished its wake: %s", fixture.env.ServerLogs())

	workspaceID, err := fixture.env.Store.GetWorkspaceID(fixture.ctx)
	require.NoError(t, err)

	// The patrol report runner generates the daily report on its own tick; the owner may
	// read it and its anomaly escalation, which they dismiss.
	var report *v1pb.QualityAgentReport
	require.Eventually(t, func() bool {
		response, err := fixture.dataQuality.ListQualityAgentReports(fixture.ctx,
			withToken(adminToken, &v1pb.ListQualityAgentReportsRequest{
				Parent:   agent.GetName(),
				PageSize: 10,
			}))
		if err != nil || len(response.Msg.GetQualityAgentReports()) == 0 {
			return false
		}
		report = response.Msg.GetQualityAgentReports()[0]
		return true
	}, 150*time.Second, 500*time.Millisecond,
		"the agent report runner never generated the daily patrol report: %s", fixture.env.ServerLogs())
	require.Equal(t, v1pb.QualityAgentReportPeriod_QUALITY_AGENT_REPORT_PERIOD_DAILY, report.GetPeriodKind())
	require.NotEmpty(t, report.GetPeriodKey())
	require.GreaterOrEqual(t, report.GetTargetCount(), int32(1))
	require.Equal(t, int32(1), report.GetCoveredTargetCount())
	require.Equal(t, int32(1), report.GetExecutionCount())
	require.Equal(t, int32(1), report.GetFailedCount())
	require.NotEmpty(t, report.GetBodyMarkdown())
	ownerReports, err := fixture.dataQuality.ListQualityAgentReports(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentReportsRequest{
			Parent:   agent.GetName(),
			PageSize: 10,
		}))
	require.NoError(t, err, "the owner may read the patrol reports")
	require.NotEmpty(t, ownerReports.Msg.GetQualityAgentReports())

	// A report anomaly is an agent-level ask, not an attention row and not a request:
	// it belongs to the agent, so the lead is not woken to coordinate it.
	var anomalyAsk *store.QualityAgentAskMessage
	require.Eventually(t, func() bool {
		asks, err := fixture.env.Store.ListQualityAgentAsks(fixture.ctx, storedAgent.ID,
			[]store.QualityAgentAskStatus{store.QualityAgentAskStatusOpen}, 20)
		if err != nil {
			return false
		}
		for _, ask := range asks {
			if ask.Kind == store.QualityAgentAskKindAnomaly {
				anomalyAsk = ask
				return true
			}
		}
		return false
	}, 30*time.Second, 250*time.Millisecond,
		"the report runner never recorded the failing period's anomaly: %s", fixture.env.ServerLogs())
	require.NotEmpty(t, anomalyAsk.Question)
	// An ask with no request is not "drained" by an unrelated case ending: the sweep
	// only closes request-backed asks.
	closed, err := fixture.env.Store.ResolveDrainedQualityAgentAsks(fixture.ctx, storedAgent.ID, time.Now().UTC())
	require.NoError(t, err)
	require.Zero(t, closed)
	stillOpen, err := fixture.env.Store.GetQualityAgentAskByResourceID(fixture.ctx, anomalyAsk.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentAskStatusOpen, stillOpen.Status)
	// The new coordination reads expose the ask and its request set to the owner.
	askName := common.FormatWorkspace(workspaceID) + "/qualityAgentAsks/" + anomalyAsk.ResourceID
	openAsks, err := fixture.dataQuality.ListQualityAgentAsks(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentAsksRequest{
			Parent: agent.GetName(),
			Status: v1pb.QualityAgentAskStatus_QUALITY_AGENT_ASK_STATUS_OPEN,
		}))
	require.NoError(t, err)
	require.Contains(t, qualityAgentAskNames(openAsks.Msg.GetQualityAgentAsks()), askName)
	readAsk, err := fixture.dataQuality.GetQualityAgentAsk(fixture.ctx,
		withToken(ownerToken, &v1pb.GetQualityAgentAskRequest{Name: askName}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentAskKind_QUALITY_AGENT_ASK_KIND_ANOMALY, readAsk.Msg.GetKind())
	require.Equal(t, askName, readAsk.Msg.GetName())
	_, err = fixture.dataQuality.ListQualityAgentRequests(fixture.ctx,
		withToken(ownerToken, &v1pb.ListQualityAgentRequestsRequest{Parent: agent.GetName()}))
	require.NoError(t, err, "the owner reads the agent's request list")

	// An explicit reply_to is what answers the ask. An anomaly ask has no request
	// behind it, so there is nothing to deliver and the ask resolves immediately.
	_, err = fixture.dataQuality.SendQualityAgentMessage(fixture.ctx,
		withToken(ownerToken, &v1pb.SendQualityAgentMessageRequest{
			Name:        agent.GetName(),
			MessageBody: "The failing period is expected; leave it alone.",
			ReplyTo:     askName,
		}))
	require.NoError(t, err)
	answeredAsk, err := fixture.env.Store.GetQualityAgentAskByResourceID(fixture.ctx, anomalyAsk.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentAskStatusResolved, answeredAsk.Status)

	// A dismissal carries intent=DISMISS and is only valid while the ask is open; it
	// closes the ask without writing an answer.
	_, err = fixture.dataQuality.SendQualityAgentMessage(fixture.ctx,
		withToken(ownerToken, &v1pb.SendQualityAgentMessageRequest{
			Name:        agent.GetName(),
			MessageBody: "Dismiss this request.",
			ReplyTo:     askName,
			Intent:      v1pb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_DISMISS,
		}))
	require.Error(t, err, "a settled ask cannot be dismissed")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	lead, err := fixture.env.Store.EnsureQualityAgentConversation(fixture.ctx, workspaceID, storedAgent.ID)
	require.NoError(t, err)
	dismissable, _, err := fixture.env.Store.CreateQualityAgentAskDeduped(fixture.ctx, &store.QualityAgentAskMessage{
		WorkspaceID: workspaceID,
		AgentID:     storedAgent.ID,
		Kind:        store.QualityAgentAskKindAnomaly,
		Title:       "Dismiss me",
		Question:    "Dismiss this request.",
		DedupeKey:   "it-runner-dismiss-ask",
	}, lead, &store.QualityAgentTranscriptMessage{
		Wake:           lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "Dismiss this request.",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "it-runner-dismiss-ask-message",
	}, nil, time.Now().UTC())
	require.NoError(t, err)
	dismissName := common.FormatWorkspace(workspaceID) + "/qualityAgentAsks/" + dismissable.ResourceID
	_, err = fixture.dataQuality.SendQualityAgentMessage(fixture.ctx,
		withToken(ownerToken, &v1pb.SendQualityAgentMessageRequest{
			Name:        agent.GetName(),
			MessageBody: "Dismiss this request.",
			ReplyTo:     dismissName,
			Intent:      v1pb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_DISMISS,
		}))
	require.NoError(t, err)
	dismissedAsk, err := fixture.env.Store.GetQualityAgentAskByResourceID(fixture.ctx, dismissable.ResourceID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentAskStatusDismissed, dismissedAsk.Status)
}

// createQualityAgentTestMember creates an ordinary workspace member and returns its
// resource name and login token. The member is the agent owner in these scenarios:
// the owner-only conversation and escalation RPCs need a non-administrator.
func createQualityAgentTestMember(t *testing.T, fixture *qualityFixture, label string) (string, string) {
	t.Helper()

	client := v1connect.NewUserServiceClient(&http.Client{Timeout: 30 * time.Second}, fixture.env.BaseURL)
	email := fmt.Sprintf("dq-agent-%s-%d@example.com", label, time.Now().UnixNano())
	const password = "Integration-Password-1!"
	created, err := client.CreateUser(fixture.ctx, withToken(fixture.env.AdminToken(), &v1pb.CreateUserRequest{
		User: &v1pb.User{
			Email:    email,
			Title:    "DQ agent " + label,
			Password: password,
			UserType: v1pb.UserType_END_USER,
		},
	}))
	require.NoError(t, err, "create the %s member", label)
	token, err := fixture.env.LoginAs(fixture.ctx, email, password)
	require.NoError(t, err, "log in the %s member", label)
	return created.Msg.GetName(), token
}

// setQualityAgentRunner flips the workspace's agent runner switch, preserving the
// rest of the data-quality setting: the setting update replaces the whole message,
// and a bare message would silently clear store_failure_samples and the limits for
// every test sharing the server.
func setQualityAgentRunner(t *testing.T, fixture *qualityFixture, enabled bool) {
	t.Helper()

	current, err := fixture.settings.GetWorkspaceProfileSetting(context.Background(),
		withToken(fixture.env.AdminToken(), &v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	setting := &v1pb.DataQualitySetting{}
	if original := current.Msg.GetDataQuality(); original != nil {
		if cloned, ok := proto.Clone(original).(*v1pb.DataQualitySetting); ok {
			setting = cloned
		}
	}
	setting.AgentRunnerEnabled = enabled
	_, err = fixture.settings.UpdateWorkspaceProfileSetting(context.Background(),
		withToken(fixture.env.AdminToken(), &v1pb.UpdateWorkspaceProfileSettingRequest{
			Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: setting},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
		}))
	require.NoError(t, err)
}

// enableQualityAgentRunner turns the workspace's agent runner switch on and restores
// it after the test.
func enableQualityAgentRunner(t *testing.T, fixture *qualityFixture) {
	t.Helper()
	t.Cleanup(func() { setQualityAgentRunner(t, fixture, false) })
	setQualityAgentRunner(t, fixture, true)
}

// resourceIDFromName returns the last segment of a resource name.
func resourceIDFromName(name string) string {
	return name[strings.LastIndex(name, "/")+1:]
}

// ptrString returns a pointer to value.
func ptrString(value string) *string { return &value }

// iamPolicyBindsMember reports whether the policy grants role to member.
func iamPolicyBindsMember(policy *v1pb.IamPolicy, role, member string) bool {
	for _, binding := range policy.GetBindings() {
		if binding.GetRole() != role {
			continue
		}
		for _, candidate := range binding.GetMembers() {
			if candidate == member {
				return true
			}
		}
	}
	return false
}

// qualityAgentNames returns the resource names of the given agents.
func qualityAgentNames(agents []*v1pb.QualityAgent) []string {
	names := make([]string, 0, len(agents))
	for _, agent := range agents {
		names = append(names, agent.GetName())
	}
	return names
}

// qualityAgentAskNames returns the resource names of the given asks.
func qualityAgentAskNames(asks []*v1pb.QualityAgentAsk) []string {
	names := make([]string, 0, len(asks))
	for _, ask := range asks {
		names = append(names, ask.GetName())
	}
	return names
}

// waitForQualityAgentTargetSession waits until the enrollment runner has materialized
// the target session and returns it.
func waitForQualityAgentTargetSession(t *testing.T, fixture *qualityFixture, agentName, targetGUID string) *v1pb.QualityAgentSession {
	t.Helper()

	var session *v1pb.QualityAgentSession
	require.Eventually(t, func() bool {
		response, err := fixture.dataQuality.ListQualityAgentSessions(fixture.ctx,
			withToken(fixture.env.AdminToken(), &v1pb.ListQualityAgentSessionsRequest{
				Parent:   "workspaces/-",
				Agent:    agentName,
				PageSize: 100,
			}))
		if err != nil {
			return false
		}
		for _, candidate := range response.Msg.GetQualityAgentSessions() {
			if candidate.GetTarget().GetMetaGuid() == targetGUID {
				session = candidate
				return true
			}
		}
		return false
	}, 150*time.Second, 500*time.Millisecond,
		"the enrollment runner never admitted the covered target: %s", fixture.env.ServerLogs())
	return session
}

func qualityAgentSessionNames(sessions []*v1pb.QualityAgentSession) []string {
	names := make([]string, 0, len(sessions))
	for _, session := range sessions {
		names = append(names, session.GetName())
	}
	return names
}

// seedProposalAsk creates the approval ask the adoption pass would leave for one target.
func seedProposalAsk(t *testing.T, fixture *qualityFixture, agent *store.QualityAgentMessage, workspaceID, targetGUID, dedupeKey string) *store.QualityAgentAskMessage {
	t.Helper()

	lead, err := fixture.env.Store.EnsureQualityAgentConversation(fixture.ctx, workspaceID, agent.ID)
	require.NoError(t, err)
	created, _, err := fixture.env.Store.CreateQualityAgentAskDeduped(fixture.ctx, &store.QualityAgentAskMessage{
		WorkspaceID: workspaceID,
		AgentID:     agent.ID,
		Kind:        store.QualityAgentAskKindApproval,
		Title:       "check drafts",
		Question:    "one draft needs a decision",
		TargetGUID:  targetGUID,
		TargetType:  storepb.MetaType_TABLE,
		DedupeKey:   dedupeKey,
	}, lead, &store.QualityAgentTranscriptMessage{
		Wake:           lead.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_USER,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_ASK,
		Content:        "one draft needs a decision",
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		IdempotencyKey: "proposal-ask-seed:" + targetGUID,
	}, nil, time.Now().UTC())
	require.NoError(t, err)
	return created
}

func findOpenProposalAsk(t *testing.T, fixture *qualityFixture, agent *store.QualityAgentMessage, dedupeKey string) *store.QualityAgentAskMessage {
	t.Helper()

	asks, err := fixture.env.Store.ListQualityAgentAsks(fixture.ctx, agent.ID,
		[]store.QualityAgentAskStatus{store.QualityAgentAskStatusOpen}, 50)
	require.NoError(t, err)
	for _, ask := range asks {
		if ask.DedupeKey == dedupeKey {
			return ask
		}
	}
	return nil
}

// waitForQualityAgentSessionMessage waits until one session transcript entry matches
// match and returns it. The transcript is read through the work-session transcript RPC.
func waitForQualityAgentSessionMessage(t *testing.T, fixture *qualityFixture, sessionName string, match func(*v1pb.QualityAgentSessionMessage) bool) *v1pb.QualityAgentSessionMessage {
	t.Helper()

	var found *v1pb.QualityAgentSessionMessage
	require.Eventually(t, func() bool {
		response, err := fixture.dataQuality.ListQualityAgentSessionMessages(fixture.ctx,
			withToken(fixture.env.AdminToken(), &v1pb.ListQualityAgentSessionMessagesRequest{
				Parent:   sessionName,
				PageSize: 200,
			}))
		if err != nil {
			return false
		}
		for _, message := range response.Msg.GetQualityAgentSessionMessages() {
			if match(message) {
				found = message
				return true
			}
		}
		return false
	}, 30*time.Second, 250*time.Millisecond,
		"the session transcript never contained the expected entry: %s", fixture.env.ServerLogs())
	return found
}

// insertFailedQualityExecution writes the completed failing execution the quality
// runner would have recorded for one rule at one instant. The report runner reads only
// the ledger, so the row is what makes a report period visibly unhealthy.
func insertFailedQualityExecution(t *testing.T, fixture *qualityFixture, rule *store.QualityRuleMessage, finishedAt time.Time) {
	t.Helper()

	runResourceID, err := common.RandomString(12)
	require.NoError(t, err)
	var runID int64
	require.NoError(t, fixture.env.Store.GetDB().QueryRowContext(fixture.ctx, `
		INSERT INTO quality_run (resource_id, target_guid, target_type, trigger, status, outcome, started_at, finished_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
		RETURNING id`,
		runResourceID,
		rule.TargetGUID,
		int16(rule.TargetType),
		int16(storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_SCHEDULED),
		int16(storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED),
		int16(storepb.QualityStatus_QUALITY_STATUS_FAIL),
		finishedAt,
	).Scan(&runID))

	_, err = fixture.env.Store.GetDB().ExecContext(fixture.ctx, `
		INSERT INTO quality_execution
			(run_id, rule_id, rule_revision, target_guid, target_type, trigger, attempt,
			 state, status, started_at, finished_at, scheduled_at)
		VALUES ($1, $2, $3, $4, $5, $6, 1, $7, $8, $9, $9, $9)`,
		runID,
		rule.ID,
		rule.Revision,
		rule.TargetGUID,
		int16(rule.TargetType),
		int16(storepb.QualityExecutionTrigger_QUALITY_EXECUTION_TRIGGER_SCHEDULED),
		int16(storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED),
		int16(storepb.QualityStatus_QUALITY_STATUS_FAIL),
		finishedAt,
	)
	require.NoError(t, err, "write the failed execution of rule %d", rule.ID)
}

// TestQualityAgentAdoptionRealServerIntegration is the regression guard for the
// automatic adoption write: a draft carries no dimension, the create path derives
// it from the rule type, and a write failure must be recorded with its real cause.
// It drives the internal wake hook, so no model is needed.
func TestQualityAgentAdoptionRealServerIntegration(t *testing.T) {
	fixture := setupQualityMySQLFixture(t, true)
	adminToken := fixture.env.AdminToken()
	ownerName, ownerToken := createQualityAgentTestMember(t, fixture, "adoption-owner")

	scope := []string{common.FormatDatabase(fixture.instanceID, fixture.sourceDatabase)}
	providerProfile := fixture.createQualityAgentProvider(t, "adoption")
	created, err := fixture.dataQuality.CreateQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.CreateQualityAgentRequest{
			Parent:          "workspaces/-",
			DisplayName:     "adopting agent",
			Owner:           ownerName,
			ProviderProfile: providerProfile,
			ProviderModel:   "adoption",
			Databases:       scope,
			Capabilities:    []string{"suggest", "adopt"},
			Adoption: &v1pb.QualityAgentAdoptionSetting{
				Mode:                v1pb.QualityAgentAdoptionMode_QUALITY_AGENT_ADOPTION_MODE_ACTIVE,
				RuleTypes:           []v1pb.QualityRuleType{v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, v1pb.QualityRuleType_QUALITY_RULE_TYPE_RANGE},
				ConfidenceThreshold: 0.7,
				MaxPerDay:           10,
			},
			Start: true,
		}))
	require.NoError(t, err)
	agent := created.Msg.GetAgent()
	agentResourceID := resourceIDFromName(agent.GetName())
	storedAgent, err := fixture.env.Store.GetQualityAgentByResourceID(fixture.ctx, agentResourceID)
	require.NoError(t, err)
	require.NotNil(t, storedAgent)

	seedDraftOn := func(targetGUID string, ruleType storepb.QualityRuleType, config *storepb.QualityRuleConfig, title string, confidence float64) *v1pb.QualitySuggestion {
		t.Helper()
		resourceID, err := common.RandomString(12)
		require.NoError(t, err)
		stored, _, err := fixture.env.Store.QueueQualitySuggestion(fixture.ctx, &store.QualitySuggestionMessage{
			ResourceID: resourceID,
			Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
			Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
			AgentID:    &storedAgent.ID,
			TargetGUID: targetGUID,
			TargetType: storepb.MetaType_TABLE,
			Signature:  dataquality.RuleSignature(ruleType, config),
			Payload: &storepb.QualitySuggestionPayload{
				Payload: &storepb.QualitySuggestionPayload_Rule{
					Rule: &storepb.QualityRuleDraftConfig{
						Config:     config,
						Severity:   storepb.QualitySeverity_QUALITY_SEVERITY_ERROR,
						Title:      title,
						Rationale:  "integration fixture draft",
						Confidence: confidence,
					},
				},
			},
			Status:     storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
			Confidence: confidence,
		})
		require.NoError(t, err)
		return &v1pb.QualitySuggestion{Name: "workspaces/-/qualitySuggestions/" + stored.ResourceID}
	}
	seedDraft := func(ruleType storepb.QualityRuleType, config *storepb.QualityRuleConfig, title string, confidence float64) *v1pb.QualitySuggestion {
		t.Helper()
		return seedDraftOn(fixture.usersGUID, ruleType, config, title, confidence)
	}

	minRows := int64(1)
	rowCountConfig := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{
		RowCount: &storepb.RowCountConfig{MinRows: &minRows},
	}}
	seedDraft(storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, rowCountConfig, "users has rows", 0.95)

	// The adoption pass is internal: the agent never calls an RPC, and the SPA has no
	// explicit-retry endpoint. Driving the exported wake hook against the same
	// database the server process uses is the only way to exercise the policy write
	// without a model; it bypasses the server's IAM, audit and notifier wiring, which
	// is the right boundary for an internal hook. The pass needs a real target session
	// row so the approval ask it raises carries the session the owner's read
	// resolves the target through.
	workspaceID, err := fixture.env.Store.GetWorkspaceID(fixture.ctx)
	require.NoError(t, err)
	adoptionService := apiv1.NewDataQualityService(fixture.env.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	session, err := fixture.env.Store.GetQualityAgentSessionByTarget(fixture.ctx, workspaceID, storedAgent.ID, fixture.usersGUID)
	require.NoError(t, err)
	if session == nil {
		session, err = fixture.env.Store.CreateQualityAgentSession(fixture.ctx, &store.CreateQualityAgentSessionInput{
			WorkspaceID: workspaceID,
			TargetGUID:  fixture.usersGUID,
			TargetType:  storepb.MetaType_TABLE,
			AgentID:     storedAgent.ID,
			Mode:        storepb.QualityAgentSessionMode_QUALITY_AGENT_SESSION_MODE_TRIAGE,
			Kind:        1,
		})
		require.NoError(t, err)
	}
	adoptionService.AdoptQualitySuggestions(fixture.ctx, session, time.Time{})

	rules, err := fixture.dataQuality.ListQualityRules(fixture.ctx,
		withToken(adminToken, &v1pb.ListQualityRulesRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			PageSize:   100,
		}))
	require.NoError(t, err)
	var adoptedRule *v1pb.QualityRule
	for _, rule := range rules.Msg.GetQualityRules() {
		if rule.GetTitle() == "users has rows" {
			adoptedRule = rule
			break
		}
	}
	require.NotNil(t, adoptedRule, "the adopted rule exists")
	require.Equal(t, v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, adoptedRule.GetDimension(),
		"the create path derives the dimension from the rule type")
	require.Equal(t, v1pb.QualityRuleState_QUALITY_RULE_STATE_ENABLED, adoptedRule.GetState())

	read, err := fixture.dataQuality.GetQualityAgent(fixture.ctx,
		withToken(ownerToken, &v1pb.GetQualityAgentRequest{Name: agent.GetName()}))
	require.NoError(t, err)
	require.EqualValues(t, 1, read.Msg.GetAdoptionStatus().GetAdoptedLast_24H())
	require.EqualValues(t, 0, read.Msg.GetAdoptionStatus().GetPendingDraftCount())

	// A draft the create path cannot write stays pending and records the real cause,
	// not the old generic "rule creation failed".
	lowerBound := "0"
	badConfig := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Range{
		Range: &storepb.RangeConfig{Column: "no_such_column", Min: &lowerBound, Inclusive: true},
	}}
	bad := seedDraft(storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE, badConfig, "missing column", 0.95)
	adoptionService.AdoptQualitySuggestions(fixture.ctx, session, time.Time{})

	read, err = fixture.dataQuality.GetQualityAgent(fixture.ctx,
		withToken(ownerToken, &v1pb.GetQualityAgentRequest{Name: agent.GetName()}))
	require.NoError(t, err)
	require.Contains(t, read.Msg.GetAdoptionStatus().GetLastFailureReason(), "rule creation failed")
	require.NotEqual(t, "rule creation failed", read.Msg.GetAdoptionStatus().GetLastFailureReason(),
		"the durable reason carries the real error")
	require.NotNil(t, read.Msg.GetAdoptionStatus().GetLastFailureTime())

	storedBad, err := fixture.env.Store.GetQualitySuggestion(fixture.ctx, &store.FindQualitySuggestionMessage{
		ResourceID: ptrString(resourceIDFromName(bad.GetName())),
	})
	require.NoError(t, err)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, storedBad.Status,
		"a failed write returns the draft to the queue")

	// The pending drafts are one approval ask for the target. The dedupe key is what
	// keeps a second pass from asking the same question, and the lead conversation is
	// where the owner reads it.
	asks, err := fixture.env.Store.ListQualityAgentAsks(fixture.ctx, storedAgent.ID,
		[]store.QualityAgentAskStatus{store.QualityAgentAskStatusOpen}, 20)
	require.NoError(t, err)
	var proposalAsk *store.QualityAgentAskMessage
	for _, ask := range asks {
		if ask.Kind == store.QualityAgentAskKindApproval && ask.DedupeKey == "proposal:"+fixture.usersGUID {
			proposalAsk = ask
			break
		}
	}
	require.NotNil(t, proposalAsk, "the failed draft leaves an open approval ask")
	require.Contains(t, proposalAsk.Question, "missing column")
	require.NotNil(t, proposalAsk.ConversationSessionID, "the ask is written into the lead conversation")
	// A decision on one draft must not close an approval ask that still has drafts.
	closedWhilePending, err := fixture.env.Store.ResolveProposalAskIfDrained(fixture.ctx, storedAgent.ID,
		fixture.usersGUID, store.ProposalAskDedupeKey(fixture.usersGUID), time.Now().UTC())
	require.NoError(t, err)
	require.False(t, closedWhilePending, "the approval ask stays open while a draft is pending")

	// The owner-requested tool is the one adoption path that checks the agent's
	// current database scope; a draft outside it is skipped and stays pending.
	outOfScopeTarget := "another-instance;another_db;;users"
	seedDraftOn(outOfScopeTarget, storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, rowCountConfig,
		"outside the agent scope", 0.95)
	report, err := adoptionService.AdoptQualitySuggestionsForOwner(fixture.ctx, dataquality.AgentAdoptionRequest{
		Session: &store.QualityAgentSessionMessage{
			WorkspaceID: workspaceID,
			AgentID:     storedAgent.ID,
			TargetGUID:  outOfScopeTarget,
			TargetType:  storepb.MetaType_TABLE,
			Kind:        1,
		},
		Wake: 1,
	})
	require.NoError(t, err)
	require.Zero(t, report.Adopted, "an out-of-scope target is not adopted")
	require.EqualValues(t, 1, report.Skipped, "the out-of-scope draft is counted as skipped")
	outOfScopeRules, err := fixture.dataQuality.ListQualityRules(fixture.ctx,
		withToken(adminToken, &v1pb.ListQualityRulesRequest{
			Parent:     "workspaces/-",
			TargetGuid: outOfScopeTarget,
			PageSize:   100,
		}))
	require.NoError(t, err)
	require.Empty(t, outOfScopeRules.Msg.GetQualityRules(), "no rule is written outside the agent scope")

	// A draft refreshed in place keeps its original created_at; eligibility must use
	// the later of created_at and refreshed_at or the refreshed draft is never adopted.
	scratchConfig := &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_RowCount{
		RowCount: &storepb.RowCountConfig{},
	}}
	scratchSignature := dataquality.RuleSignature(storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, scratchConfig) + "|scratch"
	scratchID, err := common.RandomString(12)
	require.NoError(t, err)
	_, _, err = fixture.env.Store.QueueQualitySuggestion(fixture.ctx, &store.QualitySuggestionMessage{
		ResourceID: scratchID,
		Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
		TargetGUID: "instances/scratch;db;;users",
		TargetType: storepb.MetaType_TABLE,
		Signature:  scratchSignature,
		Payload: &storepb.QualitySuggestionPayload{Payload: &storepb.QualitySuggestionPayload_Rule{
			Rule: &storepb.QualityRuleDraftConfig{
				Config: rowCountConfig, Severity: storepb.QualitySeverity_QUALITY_SEVERITY_ERROR, Title: "scratch", Confidence: 0.9,
			},
		}},
		Status:     storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		Confidence: 0.9,
		CreatedAt:  time.Now().UTC().Add(-2 * time.Hour),
	})
	require.NoError(t, err)
	refreshed, wasCreated, err := fixture.env.Store.QueueQualitySuggestion(fixture.ctx, &store.QualitySuggestionMessage{
		ResourceID: scratchID + "b",
		Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
		TargetGUID: "instances/scratch;db;;users",
		TargetType: storepb.MetaType_TABLE,
		Signature:  scratchSignature,
		Payload: &storepb.QualitySuggestionPayload{Payload: &storepb.QualitySuggestionPayload_Rule{
			Rule: &storepb.QualityRuleDraftConfig{
				Config: rowCountConfig, Severity: storepb.QualitySeverity_QUALITY_SEVERITY_ERROR, Title: "scratch", Confidence: 0.9,
			},
		}},
		Status:     storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		Confidence: 0.9,
		CreatedAt:  time.Now().UTC(),
	})
	require.NoError(t, err)
	require.False(t, wasCreated, "the same identity refreshes the existing row")
	require.NotNil(t, refreshed.RefreshedAt)
	cutoff := time.Now().UTC().Add(-30 * time.Minute)
	limit := 100
	queued, err := fixture.env.Store.ListQualitySuggestions(fixture.ctx, &store.FindQualitySuggestionMessage{
		QueuedAfter: &cutoff,
		Limit:       &limit,
	})
	require.NoError(t, err)
	found := false
	for _, suggestion := range queued {
		if suggestion.ResourceID == scratchID {
			found = true
		}
	}
	require.True(t, found, "a draft refreshed after the cutoff is eligible even with an old created_at")
}

// TestQualityAgentOwnerApprovalRealServerIntegration guards the owner's approval
// path: a member who owns the agent can approve its drafts without holding the
// rule-write permission the review queue needs, the check is attributed to the
// person, the autonomous daily ceiling is never charged, and the drained proposal
// ask closes. It replaces the removed explicit policy pass.
func TestQualityAgentOwnerApprovalRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)
	adminToken := fixture.env.AdminToken()
	ownerName, ownerToken := createQualityAgentTestMember(t, fixture, "approval-owner")
	_, strangerToken := createQualityAgentTestMember(t, fixture, "approval-stranger")
	providerProfile := fixture.createQualityAgentProvider(t, "approval")

	created, err := fixture.dataQuality.CreateQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.CreateQualityAgentRequest{
			Parent:          "workspaces/-",
			DisplayName:     "approval agent",
			Owner:           ownerName,
			ProviderProfile: providerProfile,
			ProviderModel:   "approval",
			Databases:       []string{common.FormatDatabase(fixture.instanceID, fixture.sourceDatabase)},
			Capabilities:    []string{"suggest"},
			Start:           true,
		}))
	require.NoError(t, err)
	agent := created.Msg.GetAgent()
	storedAgent, err := fixture.env.Store.GetQualityAgentByResourceID(fixture.ctx, resourceIDFromName(agent.GetName()))
	require.NoError(t, err)
	require.NotNil(t, storedAgent)
	workspaceID, err := fixture.env.Store.GetWorkspaceID(fixture.ctx)
	require.NoError(t, err)
	ownerID, err := common.GetUserID(ownerName)
	require.NoError(t, err)

	// The draft is below the default confidence threshold. The approval must not apply
	// that guardrail: the person decided, so the low confidence is irrelevant.
	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	payload := qualityDraftSuggestionPayload("approved row count")
	payload.GetRule().Confidence = 0.1
	_, createdDraft, err := fixture.env.Store.QueueQualitySuggestion(fixture.ctx, &store.QualitySuggestionMessage{
		ResourceID: resourceID,
		Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
		AgentID:    &storedAgent.ID,
		TargetGUID: fixture.usersGUID,
		TargetType: storepb.MetaType_TABLE,
		Signature:  dataquality.RuleSignature(storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, payload.GetRule().GetConfig()),
		Payload:    payload,
		Status:     storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		Confidence: 0.1,
	})
	require.NoError(t, err)
	require.True(t, createdDraft)

	// The adoption pass left the owner an open approval ask for the target.
	dedupeKey := store.ProposalAskDedupeKey(fixture.usersGUID)
	seedProposalAsk(t, fixture, storedAgent, workspaceID, fixture.usersGUID, dedupeKey)

	// A member who is neither the owner nor an administrator cannot approve.
	_, err = fixture.dataQuality.AdoptQualityAgentPendingSuggestions(fixture.ctx,
		withToken(strangerToken, &v1pb.AdoptQualityAgentPendingSuggestionsRequest{Name: agent.GetName()}))
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// The owner is a plain member: no rule-write permission and no adopt capability,
	// but the approval is the person's decision and the check is created for them.
	pass, err := fixture.dataQuality.AdoptQualityAgentPendingSuggestions(fixture.ctx,
		withToken(ownerToken, &v1pb.AdoptQualityAgentPendingSuggestionsRequest{
			Name:       agent.GetName(),
			TargetGuid: fixture.usersGUID,
		}))
	require.NoError(t, err)
	require.EqualValues(t, 1, pass.Msg.GetAdopted(), "a below-threshold draft is still approved")
	require.Zero(t, pass.Msg.GetFailed())
	require.Zero(t, pass.Msg.GetRemainingPending())

	// The draft is decided by the owner, not by the agent.
	stored, err := fixture.env.Store.GetQualitySuggestion(fixture.ctx, &store.FindQualitySuggestionMessage{
		ResourceID: ptrString(resourceID),
	})
	require.NoError(t, err)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED, stored.Status)
	require.NotNil(t, stored.DecidedBy)
	require.Equal(t, int32(ownerID), *stored.DecidedBy)

	// The check exists on the target with the person as author and the agent's owner
	// as owner.
	rules, err := fixture.dataQuality.ListQualityRules(fixture.ctx,
		withToken(adminToken, &v1pb.ListQualityRulesRequest{
			Parent:     "workspaces/-",
			TargetGuid: fixture.usersGUID,
			PageSize:   100,
		}))
	require.NoError(t, err)
	approvedRuleName := ""
	for _, rule := range rules.Msg.GetQualityRules() {
		if rule.GetTitle() == "approved row count" {
			approvedRuleName = rule.GetName()
			require.Equal(t, v1pb.QualityRuleState_QUALITY_RULE_STATE_ENABLED, rule.GetState(),
				"a person's approval creates an enabled check")
			require.Equal(t, ownerName, rule.GetOwner())
		}
	}
	require.NotEmpty(t, approvedRuleName, "the approved draft became a rule")
	storedRule, err := fixture.env.Store.GetQualityRule(fixture.ctx, &store.FindQualityRuleMessage{
		ResourceID: ptrString(resourceIDFromName(approvedRuleName)),
	})
	require.NoError(t, err)
	require.NotNil(t, storedRule)
	require.NotNil(t, storedRule.CreatedBy)
	require.Equal(t, int32(ownerID), *storedRule.CreatedBy,
		"the check is attributed to the person who approved it, not to the agent principal")

	// The approval is recorded for accounting but never spends the autonomous
	// ceiling: the agent's own adopted count stays zero, the approved count is one,
	// and the cap query itself agrees.
	read, err := fixture.dataQuality.GetQualityAgent(fixture.ctx,
		withToken(ownerToken, &v1pb.GetQualityAgentRequest{Name: agent.GetName()}))
	require.NoError(t, err)
	require.Zero(t, read.Msg.GetAdoptionStatus().GetAdoptedLast_24H())
	require.EqualValues(t, 1, read.Msg.GetAdoptionStatus().GetApprovedLast_24H())
	require.Zero(t, read.Msg.GetAdoptionStatus().GetPendingDraftCount())
	capCount, err := fixture.env.Store.CountQualityAgentAdoptionsSince(fixture.ctx, storedAgent.ID,
		time.Now().UTC().Add(-24*time.Hour))
	require.NoError(t, err)
	require.Zero(t, capCount, "a person's approval never spends the autonomous daily ceiling")

	// The drained approval ask leaves the owner's to-do list.
	require.Nil(t, findOpenProposalAsk(t, fixture, storedAgent, dedupeKey),
		"approving the last draft resolves the proposal ask")

	// A second target's draft is not touched when the approval names the first
	// target: the target GUID narrows the pass, and its own proposal item stays open.
	guidPrefix := fmt.Sprintf("%s;%s", fixture.instanceID, fixture.sourceDatabase)
	ordersGUID := waitForMetaGUIDByName(fixture.ctx, t, fixture.env, guidPrefix, storepb.MetaType_TABLE, "orders")
	ordersPayload := qualityDraftSuggestionPayload("approved orders row count")
	ordersID, err := common.RandomString(12)
	require.NoError(t, err)
	_, ordersCreated, err := fixture.env.Store.QueueQualitySuggestion(fixture.ctx, &store.QualitySuggestionMessage{
		ResourceID: ordersID,
		Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
		AgentID:    &storedAgent.ID,
		TargetGUID: ordersGUID,
		TargetType: storepb.MetaType_TABLE,
		Signature:  dataquality.RuleSignature(storepb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT, ordersPayload.GetRule().GetConfig()),
		Payload:    ordersPayload,
		Status:     storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		Confidence: 0.9,
	})
	require.NoError(t, err)
	require.True(t, ordersCreated)
	ordersDedupe := store.ProposalAskDedupeKey(ordersGUID)
	seedProposalAsk(t, fixture, storedAgent, workspaceID, ordersGUID, ordersDedupe)

	pass, err = fixture.dataQuality.AdoptQualityAgentPendingSuggestions(fixture.ctx,
		withToken(ownerToken, &v1pb.AdoptQualityAgentPendingSuggestionsRequest{
			Name:       agent.GetName(),
			TargetGuid: fixture.usersGUID,
		}))
	require.NoError(t, err)
	require.Zero(t, pass.Msg.GetAdopted(), "the first target has nothing left")
	storedOrders, err := fixture.env.Store.GetQualitySuggestion(fixture.ctx, &store.FindQualitySuggestionMessage{
		ResourceID: ptrString(ordersID),
	})
	require.NoError(t, err)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, storedOrders.Status,
		"the other target's draft is not approved")
	require.NotNil(t, findOpenProposalAsk(t, fixture, storedAgent, ordersDedupe),
		"the other target's proposal ask stays open")

	// Without a target, the approval covers the agent's whole queue.
	pass, err = fixture.dataQuality.AdoptQualityAgentPendingSuggestions(fixture.ctx,
		withToken(ownerToken, &v1pb.AdoptQualityAgentPendingSuggestionsRequest{Name: agent.GetName()}))
	require.NoError(t, err)
	require.EqualValues(t, 1, pass.Msg.GetAdopted())
	storedOrders, err = fixture.env.Store.GetQualitySuggestion(fixture.ctx, &store.FindQualitySuggestionMessage{
		ResourceID: ptrString(ordersID),
	})
	require.NoError(t, err)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_ACCEPTED, storedOrders.Status)
	require.Nil(t, findOpenProposalAsk(t, fixture, storedAgent, ordersDedupe),
		"the second target's proposal ask closes too")

	// A draft the check path cannot write is ledgered as a failure, so the home's
	// failed count and last failure cover a person's approval too. The draft stays
	// pending for a retry.
	lowerBound := "0"
	badPayload := &storepb.QualitySuggestionPayload{Payload: &storepb.QualitySuggestionPayload_Rule{
		Rule: &storepb.QualityRuleDraftConfig{
			Title:      "unapprovable draft",
			Rationale:  "integration fixture draft",
			Confidence: 0.9,
			Severity:   storepb.QualitySeverity_QUALITY_SEVERITY_WARNING,
			Config: &storepb.QualityRuleConfig{Config: &storepb.QualityRuleConfig_Range{
				Range: &storepb.RangeConfig{Column: "no_such_column", Min: &lowerBound, Inclusive: true},
			}},
		},
	}}
	badID, err := common.RandomString(12)
	require.NoError(t, err)
	_, badCreated, err := fixture.env.Store.QueueQualitySuggestion(fixture.ctx, &store.QualitySuggestionMessage{
		ResourceID: badID,
		Kind:       storepb.QualitySuggestionKind_QUALITY_SUGGESTION_KIND_RULE_DRAFT,
		Source:     storepb.QualitySuggestionSource_QUALITY_SUGGESTION_SOURCE_NATURAL_LANGUAGE,
		AgentID:    &storedAgent.ID,
		TargetGUID: fixture.usersGUID,
		TargetType: storepb.MetaType_TABLE,
		Signature:  dataquality.RuleSignature(storepb.QualityRuleType_QUALITY_RULE_TYPE_RANGE, badPayload.GetRule().GetConfig()),
		Payload:    badPayload,
		Status:     storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING,
		Confidence: 0.9,
	})
	require.NoError(t, err)
	require.True(t, badCreated)

	pass, err = fixture.dataQuality.AdoptQualityAgentPendingSuggestions(fixture.ctx,
		withToken(ownerToken, &v1pb.AdoptQualityAgentPendingSuggestionsRequest{Name: agent.GetName()}))
	require.NoError(t, err)
	require.Zero(t, pass.Msg.GetAdopted())
	require.EqualValues(t, 1, pass.Msg.GetFailed())
	require.EqualValues(t, 1, pass.Msg.GetRemainingPending())

	read, err = fixture.dataQuality.GetQualityAgent(fixture.ctx,
		withToken(ownerToken, &v1pb.GetQualityAgentRequest{Name: agent.GetName()}))
	require.NoError(t, err)
	require.EqualValues(t, 1, read.Msg.GetAdoptionStatus().GetFailedLast_24H())
	require.Contains(t, read.Msg.GetAdoptionStatus().GetLastFailureReason(), "rule creation failed")
	require.NotEqual(t, "rule creation failed", read.Msg.GetAdoptionStatus().GetLastFailureReason(),
		"the durable reason carries the real error")
	storedBad, err := fixture.env.Store.GetQualitySuggestion(fixture.ctx, &store.FindQualitySuggestionMessage{
		ResourceID: ptrString(badID),
	})
	require.NoError(t, err)
	require.Equal(t, storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING, storedBad.Status,
		"a failed approval returns the draft to the queue")
}

func TestQualityAgentOwnerDerivedGrantRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)
	adminToken := fixture.env.AdminToken()
	ownerName, ownerToken := createQualityAgentTestMember(t, fixture, "derived-owner")

	scope := []string{common.FormatDatabase(fixture.instanceID, fixture.sourceDatabase)}
	providerProfile := fixture.createQualityAgentProvider(t, "fast", "reasoner")
	createdAgent, err := fixture.dataQuality.CreateQualityAgent(fixture.ctx, withToken(adminToken, &v1pb.CreateQualityAgentRequest{
		Parent:          "workspaces/-",
		DisplayName:     "owner derived agent",
		Owner:           ownerName,
		ProviderProfile: providerProfile,
		ProviderModel:   "fast",
		Databases:       scope,
		Capabilities:    []string{"suggest"},
	}))
	require.NoError(t, err)
	require.NotNil(t, createdAgent.Msg.GetAgent())

	ruleRequest := func(targetGUID string) *v1pb.CreateQualityRuleRequest {
		return &v1pb.CreateQualityRuleRequest{
			Parent: "workspaces/-",
			Rule: &v1pb.QualityRule{
				Title:     "owner derived row count",
				Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
				RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
				Target:    &v1pb.QualityTarget{MetaGuid: targetGUID, MetaType: v1pb.MetaType_TABLE},
				Config:    qualityRowCountConfig(1),
				Severity:  v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
			},
		}
	}

	created, err := fixture.dataQuality.CreateQualityRule(fixture.ctx,
		withToken(ownerToken, ruleRequest(fixture.usersGUID)))
	require.NoError(t, err, "the agent owner holds qualityOwner on the agent's database")
	require.NotEmpty(t, created.Msg.GetName())

	_, err = fixture.dataQuality.CreateQualityRule(fixture.ctx,
		withToken(ownerToken, ruleRequest("another-instance;another_db;;users")))
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// Disabling the agent revokes the derived grant immediately: the store bumps
	// the authorization generation, so the owner's cached snapshot is rebuilt.
	_, err = fixture.dataQuality.DisableQualityAgent(fixture.ctx,
		withToken(adminToken, &v1pb.DisableQualityAgentRequest{Name: createdAgent.Msg.GetAgent().GetName()}))
	require.NoError(t, err)
	_, err = fixture.dataQuality.CreateQualityRule(fixture.ctx,
		withToken(ownerToken, ruleRequest(fixture.usersGUID)))
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

// TestQualityOwnerScopedContractRealServerIntegration covers the contract write
// surface under a scoped grant: the owner may update and publish the contract on
// the granted database, and is refused on another database; a stranger is refused
// at the interceptor. The owner's first attempt caches an empty snapshot, so the
// grant created through the API must invalidate it.
func TestQualityOwnerScopedContractRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)
	adminToken := fixture.env.AdminToken()
	ownerName, ownerToken := createQualityAgentTestMember(t, fixture, "contract-owner")
	_, strangerToken := createQualityAgentTestMember(t, fixture, "contract-stranger")

	// The target needs one live rule so the contract has a check to publish.
	_, err := fixture.dataQuality.CreateQualityRule(fixture.ctx, withToken(adminToken, &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:     "contract row count",
			Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS,
			RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
			Target:    &v1pb.QualityTarget{MetaGuid: fixture.usersGUID, MetaType: v1pb.MetaType_TABLE},
			Config:    qualityRowCountConfig(1),
			Severity:  v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		},
	}))
	require.NoError(t, err)

	httpClient := &http.Client{Timeout: 5 * time.Second}
	iamClient := v1connect.NewIamServiceClient(httpClient, fixture.env.BaseURL)
	resource := common.FormatDatabase(fixture.instanceID, fixture.sourceDatabase)

	updateContract := func(token string, targetGUID string) error {
		_, err := fixture.dataQuality.UpdateQualityContract(fixture.ctx, withToken(token, &v1pb.UpdateQualityContractRequest{
			Parent:     "workspaces/-",
			TargetGuid: targetGUID,
			MetaType:   v1pb.MetaType_TABLE,
			Settings:   &v1pb.QualityContractSettings{},
		}))
		return err
	}
	publishContract := func(token string, targetGUID string) error {
		_, err := fixture.dataQuality.PublishQualityContract(fixture.ctx, withToken(token, &v1pb.PublishQualityContractRequest{
			Parent:     "workspaces/-",
			TargetGuid: targetGUID,
			MetaType:   v1pb.MetaType_TABLE,
		}))
		return err
	}

	// Before the grant the owner has no rules.update anywhere; the interceptor
	// denies and caches an empty snapshot.
	err = updateContract(ownerToken, fixture.usersGUID)
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// The administrator grants qualityOwner on the fixture database through the
	// API; the write bumps the authorization generation.
	_, err = iamClient.CreateIamGrant(fixture.ctx, withToken(adminToken, &v1pb.CreateIamGrantRequest{
		Grant: &v1pb.IamGrant{Resource: resource, Role: "roles/qualityOwner", Member: ownerName},
	}))
	require.NoError(t, err)

	require.NoError(t, updateContract(ownerToken, fixture.usersGUID))
	require.NoError(t, publishContract(ownerToken, fixture.usersGUID))

	// The grant does not reach another database.
	otherTarget := "another-instance;another_db;;users"
	err = updateContract(ownerToken, otherTarget)
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	err = publishContract(ownerToken, otherTarget)
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// A member without a grant is refused at the interceptor.
	err = publishContract(strangerToken, fixture.usersGUID)
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// The label write is scoped on the same target: the owner may label a column
	// in scope and is refused outside it.
	labelUpdate := func(token, targetGUID string) error {
		_, err := fixture.dataQuality.UpdateColumnLabel(fixture.ctx, withToken(token, &v1pb.UpdateColumnLabelRequest{
			Parent:    "workspaces/-",
			TableGuid: targetGUID,
			MetaType:  v1pb.MetaType_TABLE,
			Column:    "id",
			Label:     v1pb.QualitySemanticType_QUALITY_SEMANTIC_TYPE_ID,
			Action:    v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_ACCEPT,
		}))
		return err
	}
	require.NoError(t, labelUpdate(ownerToken, fixture.usersGUID))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(labelUpdate(ownerToken, otherTarget)))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(labelUpdate(strangerToken, fixture.usersGUID)))
}

// TestQualityGateIsReadableByAMemberRealServerIntegration pins who may read a gate.
//
// Reading quality evidence is part of the roles/workspaceMember baseline — that role's
// comment says evidence is discoverable for members the way lineage is — and a gate
// reads exactly that evidence, so it is not an administrator-only screen. The handler
// still asks the permission per target, as every scoped quality method does, but with
// the baseline in place that check admits members for any target; a test asserting a
// narrower boundary would be asserting a product decision nobody made.
func TestQualityGateIsReadableByAMemberRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityMySQLFixture(t, true)
	adminToken := fixture.env.AdminToken()
	_, memberToken := createQualityAgentTestMember(t, fixture, "gate-member")

	blocking := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		fixture.usersGUID, qualityRowCountConfig(1000))
	_, err := fixture.dataQuality.UpdateQualityRule(fixture.ctx, withToken(adminToken, &v1pb.UpdateQualityRuleRequest{
		Rule: &v1pb.QualityRule{
			Name:        blocking.GetName(),
			Revision:    blocking.GetRevision(),
			Enforcement: v1pb.QualityRuleEnforcement_QUALITY_RULE_ENFORCEMENT_BLOCK,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"enforcement"}},
	}))
	require.NoError(t, err)

	gate := func(token string, targetGUIDs ...string) (*v1pb.QualityGate, error) {
		resp, err := fixture.dataQuality.GetQualityGate(fixture.ctx, withToken(token, &v1pb.GetQualityGateRequest{
			Parent:      "workspaces/-",
			TargetGuids: targetGUIDs,
		}))
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	}

	// A member reads the evidence a member can already list, whoever created the
	// check: the gate is not narrowed by ownership.
	memberView, err := gate(memberToken, fixture.usersGUID)
	require.NoError(t, err, "quality evidence is part of the member read baseline")
	require.Len(t, memberView.GetChecks(), 1)
	require.Equal(t, blocking.GetName(), memberView.GetChecks()[0].GetRule())

	// A target the registry does not know is NOT_FOUND rather than a vacuous pass: a
	// typo in a pipeline definition has to fail loudly.
	missing := fixture.usersGUID[:strings.LastIndex(fixture.usersGUID, ";")+1] + "no_such_table"
	_, err = gate(memberToken, missing)
	require.Error(t, err)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// A gate over no target is the caller's mistake, not "everything passed".
	_, err = gate(memberToken)
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// TestDataQualityRuleRejectsAnExpressionRangeBoundRealServerIntegration covers the
// rule that motivated the BAD_VALUE class: a range bound of "now - 1 day" saved, was
// adopted automatically, and then failed every scheduled run with SQLSTATE 22007.
// The create path must refuse the expression and name the supported shapes, while
// the same rule with an ISO-8601 bound must still save and probe cleanly. A rolling
// window belongs to a freshness check or a filter time variable, never to a bound.
func TestDataQualityRuleRejectsAnExpressionRangeBoundRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `
CREATE TABLE public.event_log (
  id BIGSERIAL PRIMARY KEY,
  performed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO public.event_log (performed_at) VALUES ('2026-01-02 00:00:00+00');
`))
	_, err := env.CreateDataSource(ctx, common.FormatInstance(instanceID), &v1pb.DataSource{
		Type:     v1pb.DataSourceType_READ_ONLY,
		Username: "postgres",
		Password: "postgres",
		Host:     env.PostgresHost,
		Port:     env.PostgresPort,
	}, "readonly", false)
	require.NoError(t, err)
	env.SyncDatabase(ctx, t, databaseName)

	tableGUID := waitForMetaGUIDByName(ctx, t, env,
		fmt.Sprintf("%s;%s", instanceID, sourceDatabase), storepb.MetaType_TABLE, "event_log")
	client := v1connect.NewDataQualityServiceClient(&http.Client{Timeout: 30 * time.Second}, env.BaseURL)
	newRule := func(bound string) *v1pb.QualityRule {
		return &v1pb.QualityRule{
			Title:     "performed_at must be recent",
			Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
			RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_RANGE,
			Target:    &v1pb.QualityTarget{MetaGuid: tableGUID, MetaType: v1pb.MetaType_TABLE},
			Config: &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_Range{
				Range: &v1pb.RangeConfig{Column: "performed_at", Min: qualityPtr(bound)},
			}},
			Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		}
	}

	_, err = client.CreateQualityRule(ctx, withToken(env.AdminToken(), &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule:   newRule("now - 1 day"),
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.Contains(t, err.Error(), "not a date or timestamp")
	require.Contains(t, err.Error(), "freshness", "the message names the supported way to express a rolling window")

	created, err := client.CreateQualityRule(ctx, withToken(env.AdminToken(), &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule:   newRule("2026-01-01T00:00:00Z"),
	}))
	require.NoError(t, err, "an ISO-8601 bound must save and pass the create-time dry run")
	require.NotEmpty(t, created.Msg.GetName())
}
