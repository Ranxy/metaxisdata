//go:build integration

package runner

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
)

// The data-quality journey is MySQL-only. This scenario proves the same
// execution path on PostgreSQL: the dialect compiles, the read-only source
// answers, and a failing rule reports the failed and total rows rather than an
// engine error.
func TestPostgresQualityRulesExecuteRealServerIntegration(t *testing.T) {
	t.Parallel()

	fixture := setupQualityPostgresFixture(t)

	rowCount := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityRowCountConfig(1))
	nullPercent := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, qualityColumnConfig("name"))
	unique := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		v1pb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		fixture.usersGUID, &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_Unique{Unique: &v1pb.UniqueConfig{
			Column: "id",
		}}})
	accepted := fixture.createRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		fixture.usersGUID, &v1pb.QualityRuleConfig{Config: &v1pb.QualityRuleConfig_AcceptedValues{AcceptedValues: &v1pb.AcceptedValuesConfig{
			Column: "name", Values: []string{"alice"},
		}}})

	executions := fixture.runRules(t, rowCount.GetName(), nullPercent.GetName(), unique.GetName(), accepted.GetName())
	byRule := make(map[string]*v1pb.QualityExecution, len(executions))
	for _, execution := range executions {
		byRule[execution.GetRule()] = fixture.waitForCompletedExecution(t, execution.GetName())
	}

	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, byRule[rowCount.GetName()].GetOutcome())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, byRule[nullPercent.GetName()].GetOutcome())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, byRule[unique.GetName()].GetOutcome())

	failed := byRule[accepted.GetName()]
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, failed.GetOutcome())
	require.Equal(t, int64(1), failed.GetFailedRows())
	require.Equal(t, int64(2), failed.GetTotalRows())
}

// setupQualityPostgresFixture creates a per-test PostgreSQL database with two
// users and a READ_ONLY data source, then syncs it. The users table comes from
// the shared PG fixture; the second row makes the accepted-values failure count
// exact.
func setupQualityPostgresFixture(t *testing.T) *qualityFixture {
	t.Helper()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `
INSERT INTO public.users (id, name, age) VALUES (2, 'bob', 25)
ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, age = EXCLUDED.age;
`))

	instanceName := common.FormatInstance(instanceID)
	_, err := env.CreateDataSource(ctx, instanceName, &v1pb.DataSource{
		Type:     v1pb.DataSourceType_READ_ONLY,
		Username: "postgres",
		Password: "postgres",
		Host:     env.PostgresHost,
		Port:     env.PostgresPort,
		Database: "postgres",
	}, "readonly", false)
	require.NoError(t, err)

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
