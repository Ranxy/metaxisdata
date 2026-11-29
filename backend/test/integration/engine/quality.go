//go:build integration

package engine

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
)

// qualityClient binds a client to the shared server. It is cheap; keeping it a
// method avoids putting the data-quality surface on the shared environment every
// other engine scenario uses.
func (r *engineRun) qualityClient() v1connect.DataQualityServiceClient {
	return v1connect.NewDataQualityServiceClient(&http.Client{Timeout: 30 * time.Second}, r.env.BaseURL)
}

func (r *engineRun) createQualityRule(
	t *testing.T,
	ruleType v1pb.QualityRuleType,
	dimension v1pb.QualityDimension,
	severity v1pb.QualitySeverity,
	guid string,
	config *v1pb.QualityRuleConfig,
) *v1pb.QualityRule {
	t.Helper()

	resp, err := r.qualityClient().CreateQualityRule(r.ctx, engineAuthorizedRequest(r.env.AdminToken(), &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:       fmt.Sprintf("engine conformance %s", ruleType.String()),
			Description: "created by the engine conformance scenario",
			Dimension:   dimension,
			RuleType:    ruleType,
			Target:      &v1pb.QualityTarget{MetaGuid: guid, MetaType: v1pb.MetaType_TABLE},
			Config:      config,
			Severity:    severity,
		},
	}))
	require.NoError(t, err, "create quality rule")
	return resp.Msg
}

func (r *engineRun) runQualityRules(t *testing.T, rules ...*v1pb.QualityRule) []*v1pb.QualityExecution {
	t.Helper()

	names := make([]string, 0, len(rules))
	for _, rule := range rules {
		names = append(names, rule.GetName())
	}
	resp, err := r.qualityClient().RunQualityRules(r.ctx, engineAuthorizedRequest(r.env.AdminToken(), &v1pb.RunQualityRulesRequest{
		Parent: "workspaces/-",
		Rules:  names,
	}))
	require.NoError(t, err, "run quality rules")
	require.Len(t, resp.Msg.GetExecutions(), len(names), "one execution per selected rule")
	return resp.Msg.GetExecutions()
}

func (r *engineRun) waitForQualityExecution(t *testing.T, executionName string) *v1pb.QualityExecution {
	t.Helper()

	var execution *v1pb.QualityExecution
	completed := assert.Eventually(t, func() bool {
		resp, err := r.qualityClient().GetQualityExecution(r.ctx, engineAuthorizedRequest(r.env.AdminToken(), &v1pb.GetQualityExecutionRequest{
			Name: executionName,
		}))
		if err != nil {
			return false
		}
		execution = resp.Msg
		return execution.GetState() == v1pb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED
	}, 60*time.Second, 250*time.Millisecond)
	require.Truef(t, completed, "quality execution %s never completed; server logs:\n%s", executionName, r.env.ServerLogs())
	return execution
}

func qualityRowCountConfig(minRows int64) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_RowCount{RowCount: &v1pb.RowCountConfig{
		MinRows: &minRows,
	}}}
}

func qualityNullPercentConfig(column string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_NullPercent{NullPercent: &v1pb.NullPercentConfig{
		Column: column, MaxNullCount: qualityPtr(int64(0)),
	}}}
}

func qualityUniqueConfig(column string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_Unique{Unique: &v1pb.UniqueConfig{
		Column: column,
	}}}
}

func qualityAcceptedValuesConfig(column string, values ...string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_AcceptedValues{AcceptedValues: &v1pb.AcceptedValuesConfig{
		Column: column, Values: values,
	}}}
}

func qualityRegexConfig(column, pattern string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_Regex{Regex: &v1pb.RegexConfig{
		Column: column, Pattern: pattern,
	}}}
}

func qualityPtr[T any](value T) *T {
	return &value
}

func engineAuthorizedRequest[T any](token string, msg *T) *connect.Request[T] {
	req := connect.NewRequest(msg)
	req.Header().Set("Authorization", "Bearer "+token)
	return req
}
