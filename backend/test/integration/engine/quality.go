//go:build integration

package engine

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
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

// These builders are shared by the engine scenarios that exercise the full rule
// matrix; the fixed column names ("amount", "id") describe that shared fixture
// shape, not any one engine.
func qualityAcceptedValuesFieldConfig(column, field string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_AcceptedValues{
		AcceptedValues: &v1pb.AcceptedValuesConfig{Column: column, Field: field},
	}}
}

func qualityAcceptedValuesQueryConfig(column, sql, valueColumn string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_AcceptedValues{
		AcceptedValues: &v1pb.AcceptedValuesConfig{
			Column: column,
			Query:  &v1pb.AcceptedValuesQuery{Sql: sql, ValueColumn: valueColumn},
		},
	}}
}

func qualityRangeConfig(column, minValue, maxValue string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_Range{
		Range: &v1pb.RangeConfig{Column: column, Min: qualityPtr(minValue), Max: qualityPtr(maxValue)},
	}}
}

func qualityStringLengthConfig(column string, minLen, maxLen int64) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_StringLength{
		StringLength: &v1pb.StringLengthConfig{Column: column, MinLen: qualityPtr(minLen), MaxLen: qualityPtr(maxLen)},
	}}
}

func qualityReferentialConfig(child, parent, parentColumn string, allowNull bool) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_ReferentialIntegrity{
		ReferentialIntegrity: &v1pb.ReferentialIntegrityConfig{
			ChildColumn: child, ParentTable: parent, ParentColumn: parentColumn, AllowNull: allowNull,
		},
	}}
}

func qualityCrossColumnConfig(left, right string, op v1pb.QualityComparisonOperator) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_CrossColumn{
		CrossColumn: &v1pb.CrossColumnConfig{LeftColumn: left, RightColumn: right, Op: op},
	}}
}

func qualityFreshnessConfig(column string, maxLag int32) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_Freshness{
		Freshness: &v1pb.FreshnessConfig{TimestampColumn: column, MaxLagSeconds: maxLag},
	}}
}

func qualityCustomSQLConfig(sql string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_CustomSql{
		CustomSql: &v1pb.CustomSQLConfig{Sql: sql},
	}}
}

func qualityAggregateConfig(function v1pb.QualityAggregateFunction, percentile *float64) *v1pb.QualityRuleConfig {
	aggregate := &v1pb.AggregateConfig{
		Column: "amount", Function: function,
		Min: qualityPtr(0.0), Max: qualityPtr(1000.0),
	}
	if percentile != nil {
		aggregate.Percentile = percentile
	}
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_Aggregate{Aggregate: aggregate}}
}

func qualityStandardCodeConfig(column string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_StandardCode{
		StandardCode: &v1pb.StandardCodeConfig{
			Column:   column,
			Standard: v1pb.QualityStandardCode_QUALITY_STANDARD_CODE_RESIDENT_ID_CARD,
		},
	}}
}

func qualitySchemaDriftConfig(expectedType string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_SchemaDrift{
		SchemaDrift: &v1pb.SchemaDriftConfig{
			ExpectedColumns:   []*v1pb.SchemaDriftColumn{{Name: "id", Type: expectedType}},
			CheckTypes:        qualityPtr(true),
			AllowExtraColumns: true,
		},
	}}
}

func qualitySegmentCheckConfig(columns []string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_SegmentCheck{
		SegmentCheck: &v1pb.SegmentCheckConfig{
			Columns: columns, BaselineRuns: 3, MinOccurrences: 1,
		},
	}}
}

func qualityCrossTableConfig(referenceGUID string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_CrossTable{
		CrossTable: &v1pb.CrossTableConfig{
			Reference: &v1pb.CrossTableReference{
				MetaGuid: referenceGUID, MetaType: v1pb.MetaType_TABLE,
			},
			LeftFunction:  v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM,
			LeftColumn:    "amount",
			RightFunction: v1pb.QualityAggregateFunction_QUALITY_AGGREGATE_FUNCTION_SUM,
			RightColumn:   "amount",
			Tolerance:     qualityPtr(0.0),
			FailThreshold: qualityPtr(0.0),
		},
	}}
}

func qualityRowCountChangeConfig(maxIncreasePct, maxDecreasePct float64) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_RowCountChange{
		RowCountChange: &v1pb.RowCountChangeConfig{
			MaxIncreasePct: qualityPtr(maxIncreasePct),
			MaxDecreasePct: qualityPtr(maxDecreasePct),
		},
	}}
}

func qualityUniqueCombinationConfig(columns []string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_UniqueCombination{
		UniqueCombination: &v1pb.UniqueCombinationConfig{Columns: columns},
	}}
}

func qualityCELExpressionConfig(expression string, columns []string) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_CelExpression{
		CelExpression: &v1pb.CelExpressionConfig{Expression: expression, Columns: columns},
	}}
}

func qualityGroupCheckConfig(columns []string, maxRowsPerGroup int64) *v1pb.QualityRuleConfig {
	return &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_GroupCheck{
		GroupCheck: &v1pb.GroupCheckConfig{
			Columns:         columns,
			MaxRowsPerGroup: qualityPtr(maxRowsPerGroup),
		},
	}}
}

func failureSampleColumns(sample *v1pb.FailureSample) []string {
	names := make([]string, 0, len(sample.GetColumns()))
	for _, cell := range sample.GetColumns() {
		names = append(names, cell.GetColumn())
	}
	return names
}

// qualityExecutionID resolves a quality execution resource name to the numeric
// row id its last segment carries.
func qualityExecutionID(t *testing.T, name string) int64 {
	t.Helper()
	id, err := strconv.ParseInt(name[strings.LastIndex(name, "/")+1:], 10, 64)
	require.NoErrorf(t, err, "parse the execution id from %q", name)
	return id
}

func qualityPtr[T any](value T) *T {
	return &value
}

func engineAuthorizedRequest[T any](token string, msg *T) *connect.Request[T] {
	req := connect.NewRequest(msg)
	req.Header().Set("Authorization", "Bearer "+token)
	return req
}
