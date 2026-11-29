//go:build integration

package engine

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

func TestMariaDBConformanceRealServerIntegration(t *testing.T) {
	source := integrationenv.StartEngineSource(t, storepb.Engine_MARIADB)
	runMySQLWireConformance(t, source)
}

func TestTiDBConformanceRealServerIntegration(t *testing.T) {
	source := integrationenv.StartEngineSource(t, storepb.Engine_TIDB)
	runMySQLWireConformance(t, source)
}

// runMySQLWireConformance is the shared half of the two MySQL-wire engines:
// MariaDB and TiDB have their own parsers but the same catalog shape, fixture,
// and object address.
func runMySQLWireConformance(t *testing.T, source integrationenv.EngineSource) {
	run := runEngineConformance(t, source, engineFixture{
		Engine: source.Engine,
		Setup:  setupMySQLWireFixture,
	})

	t.Run("column metadata keeps types and nullability", func(t *testing.T) {
		assertMySQLWireColumnMetadata(t, run)
	})
	t.Run("manual SQL uses the engine grammar", func(t *testing.T) {
		assertMySQLWireManualSQLLineage(t, run)
	})
	t.Run("data quality rules execute against the engine", func(t *testing.T) {
		assertMySQLWireQuality(t, run)
	})
	t.Run("an unsupported sampling method is rejected at save time", func(t *testing.T) {
		assertMySQLWireRejectsPercentSampling(t, run)
	})
}

func setupMySQLWireFixture(ctx context.Context, t *testing.T, source integrationenv.EngineSource, database string) {
	t.Helper()

	require.NoError(t, source.Exec(ctx, database, mysqlWireDropViewDDL))
	require.NoError(t, source.Exec(ctx, database, mysqlWireUsersDDL))
	require.NoError(t, source.Exec(ctx, database, mysqlWireOrdersDDL))
	require.NoError(t, source.Exec(ctx, database, mysqlWireUsersSeed))
	require.NoError(t, source.Exec(ctx, database, mysqlWireOrdersSeed))
	require.NoError(t, source.Exec(ctx, database, mysqlWireViewDDL))
}

func assertMySQLWireColumnMetadata(t *testing.T, run *engineRun) {
	t.Helper()

	users := run.env.GetMetadata(run.ctx, t, run.usersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	require.Len(t, users.GetColumns(), 3)
	require.Contains(t, strings.ToLower(users.GetColumns()[0].GetType()), "int")
	require.False(t, users.GetColumns()[0].GetNullable())
	require.Contains(t, strings.ToLower(users.GetColumns()[1].GetType()), "varchar")
	require.False(t, users.GetColumns()[1].GetNullable())

	orders := run.env.GetMetadata(run.ctx, t, run.ordersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	note := columnByName(orders.GetColumns(), "note")
	require.NotNil(t, note)
	require.True(t, note.GetNullable())
	require.Contains(t, strings.ToLower(note.GetType()), "varchar")

	require.NotEmpty(t, users.GetIndexes())
	primary := false
	for _, index := range users.GetIndexes() {
		if !index.GetPrimary() {
			continue
		}
		primary = true
		require.Contains(t, strings.ToLower(strings.Join(index.GetExpressions(), ",")), "id")
	}
	require.True(t, primary, "the primary key must reach the metadata")
}

func assertMySQLWireManualSQLLineage(t *testing.T, run *engineRun) {
	t.Helper()

	manual := run.env.CreateManualSQL(run.ctx, t, run.fullDatabaseName(), "mysql-wire-cte", &v1pb.ManualSQL{
		Title:   "MySQL-wire CTE lineage",
		SqlText: mysqlWireManualSQL,
	})
	t.Cleanup(func() {
		run.env.DeleteManualSQL(context.Background(), t, manual.GetName())
	})

	relations := run.env.WaitForContextLineage(run.ctx, t, manual.GetGuid(), v1pb.MetaType_MANUAL_SQL, func(relations []*v1pb.LineageRelation) bool {
		return hasAPILineageEdge(relations, run.usersGUID, "id", manual.GetGuid(), "user_id") &&
			hasAPILineageEdge(relations, run.usersGUID, "name", manual.GetGuid(), "user_name") &&
			hasAPILineageEdge(relations, run.ordersGUID, "amount", manual.GetGuid(), "order_amount")
	})
	require.NotEmpty(t, relations)
}

func assertMySQLWireQuality(t *testing.T, run *engineRun) {
	t.Helper()

	rowCount := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ROW_COUNT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		run.usersGUID, qualityRowCountConfig(1))
	nullPercent := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
		v1pb.QualityDimension_QUALITY_DIMENSION_COMPLETENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		run.usersGUID, qualityNullPercentConfig("name"))
	unique := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_UNIQUE,
		v1pb.QualityDimension_QUALITY_DIMENSION_UNIQUENESS, v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		run.usersGUID, qualityUniqueConfig("id"))
	accepted := run.createQualityRule(t, v1pb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY, v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		run.usersGUID, qualityAcceptedValuesConfig("name", "alice"))

	executions := run.runQualityRules(t, rowCount, nullPercent, unique, accepted)
	byRule := make(map[string]*v1pb.QualityExecution, len(executions))
	for _, execution := range executions {
		byRule[execution.GetRule()] = run.waitForQualityExecution(t, execution.GetName())
	}

	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, byRule[rowCount.GetName()].GetOutcome())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, byRule[nullPercent.GetName()].GetOutcome())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_PASS, byRule[unique.GetName()].GetOutcome())

	failed := byRule[accepted.GetName()]
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, failed.GetOutcome())
	require.Equal(t, int64(1), failed.GetFailedRows())
	require.Equal(t, int64(2), failed.GetTotalRows())
}

// The MySQL-wire engines have no table-sampling clause, so a percentage sample
// is refused before it can silently degrade into a full scan or a row limit.
func assertMySQLWireRejectsPercentSampling(t *testing.T, run *engineRun) {
	t.Helper()

	_, err := run.qualityClient().CreateQualityRule(run.ctx, engineAuthorizedRequest(run.env.AdminToken(), &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:     "percentage sampling is unsupported",
			Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
			RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_NULL_PERCENT,
			Target:    &v1pb.QualityTarget{MetaGuid: run.usersGUID, MetaType: v1pb.MetaType_TABLE},
			Config: &v1pb.QualityRuleConfig{
				Config: &v1pb.QualityRuleConfig_NullPercent{NullPercent: &v1pb.NullPercentConfig{
					Column: "name", MaxNullCount: qualityPtr(int64(0)),
				}},
				Sampling: &v1pb.QualityRuleSampling{
					Method: &v1pb.QualityRuleSampling_Percent{Percent: 10},
				},
			},
			Severity: v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a sampling method the engine cannot run is refused at save time")
	require.Contains(t, err.Error(), "cannot sample by percentage")
}

const mysqlWireUsersDDL = `
CREATE TABLE users (
  id INT NOT NULL PRIMARY KEY,
  name VARCHAR(64) NOT NULL,
  age INT NOT NULL
);`

const mysqlWireOrdersDDL = `
CREATE TABLE orders (
  id INT NOT NULL PRIMARY KEY,
  user_id INT NOT NULL,
  amount DECIMAL(10,2) NOT NULL,
  note VARCHAR(100) NULL
);`

const mysqlWireUsersSeed = `
INSERT INTO users (id, name, age) VALUES (1, 'alice', 31), (2, 'bob', 25);`

const mysqlWireOrdersSeed = `
INSERT INTO orders (id, user_id, amount, note) VALUES (1, 1, 9.99, NULL), (2, 2, 19.99, 'second');`

const mysqlWireDropViewDDL = `
DROP VIEW IF EXISTS user_order_view;`

const mysqlWireViewDDL = `
CREATE VIEW user_order_view AS
SELECT u.id AS user_id, u.name AS user_name, o.amount AS order_amount
FROM users u
JOIN orders o ON u.id = o.user_id;`

const mysqlWireManualSQL = `
WITH recent AS (
  SELECT o.user_id, o.amount
  FROM orders AS o
)
SELECT u.id AS user_id, u.name AS user_name, r.amount AS order_amount
FROM users AS u
JOIN recent AS r ON r.user_id = u.id;`
