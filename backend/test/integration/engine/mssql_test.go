//go:build integration

package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

func TestMSSQLConformanceRealServerIntegration(t *testing.T) {
	source := integrationenv.StartEngineSource(t, storepb.Engine_MSSQL)
	run := runEngineConformance(t, source, engineFixture{
		Engine: storepb.Engine_MSSQL,
		Schema: "dbo",
		Setup:  setupMSSQLFixture,
	})

	t.Run("column metadata keeps types and nullability", func(t *testing.T) {
		assertMSSQLColumnMetadata(t, run)
	})
	t.Run("manual SQL uses the engine grammar", func(t *testing.T) {
		assertMSSQLManualSQLLineage(t, run)
	})
	t.Run("partial analysis keeps its edges and reports the gap", func(t *testing.T) {
		assertMSSQLDiagnosticKeepsEdges(t, run)
	})
	t.Run("data quality rules execute against the engine", func(t *testing.T) {
		assertMSSQLQuality(t, run)
	})
	t.Run("an unsupported rule is rejected at save time", func(t *testing.T) {
		assertMSSQLRejectsRegex(t, run)
	})
	t.Run("dropping a view removes its lineage", func(t *testing.T) {
		assertMSSQLDroppedViewRemovesLineage(t, run)
	})
	t.Run("dropping a database hides it", func(t *testing.T) {
		assertMSSQLDroppedDatabaseIsHidden(t, run)
	})
}

func setupMSSQLFixture(ctx context.Context, t *testing.T, source integrationenv.EngineSource, database string) {
	t.Helper()

	require.NoError(t, source.Exec(ctx, database, mssqlUsersDDL))
	require.NoError(t, source.Exec(ctx, database, mssqlOrdersDDL))
	require.NoError(t, source.Exec(ctx, database, mssqlUsersSeed))
	require.NoError(t, source.Exec(ctx, database, mssqlOrdersSeed))
	// SQL Server stores the QUOTED_IDENTIFIER setting with the view, and CREATE
	// VIEW has to see it on the same session that creates the object.
	require.NoError(t, source.ExecStatements(ctx, database,
		"SET QUOTED_IDENTIFIER ON",
		"SET ANSI_NULLS ON",
		mssqlViewDDL,
		mssqlPivotViewDDL,
	))
}

func assertMSSQLColumnMetadata(t *testing.T, run *engineRun) {
	t.Helper()

	users := run.env.GetMetadata(run.ctx, t, run.usersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	require.Len(t, users.GetColumns(), 3)
	require.Equal(t, "int", users.GetColumns()[0].GetType())
	require.False(t, users.GetColumns()[0].GetNullable())
	require.Equal(t, "nvarchar(64)", users.GetColumns()[1].GetType())
	require.False(t, users.GetColumns()[1].GetNullable())
	require.Equal(t, "int", users.GetColumns()[2].GetType())
	require.False(t, users.GetColumns()[2].GetNullable())

	orders := run.env.GetMetadata(run.ctx, t, run.ordersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	note := columnByName(orders.GetColumns(), "note")
	require.NotNil(t, note)
	require.True(t, note.GetNullable())
	require.Equal(t, "nvarchar(100)", note.GetType())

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

func assertMSSQLManualSQLLineage(t *testing.T, run *engineRun) {
	t.Helper()

	manual := run.env.CreateManualSQL(run.ctx, t, run.fullDatabaseName(), "mssql-cte", &v1pb.ManualSQL{
		Title:   "MSSQL CTE lineage",
		SqlText: mssqlManualSQL,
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

func assertMSSQLDiagnosticKeepsEdges(t *testing.T, run *engineRun) {
	t.Helper()

	pivotGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_VIEW, "user_pivot")
	version := waitForLineageVersion(run.ctx, t, pivotGUID)
	require.NotNil(t, version.ErrorMessage, "a PIVOT over a derived table is a reported gap")
	relations := run.env.WaitForContextLineage(run.ctx, t, pivotGUID, v1pb.MetaType_VIEW, func(relations []*v1pb.LineageRelation) bool {
		return len(relations) > 0
	})
	require.NotEmpty(t, relations, "a reported gap must keep the edges the analysis did find")
}

func assertMSSQLQuality(t *testing.T, run *engineRun) {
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

func assertMSSQLRejectsRegex(t *testing.T, run *engineRun) {
	t.Helper()

	_, err := run.qualityClient().CreateQualityRule(run.ctx, engineAuthorizedRequest(run.env.AdminToken(), &v1pb.CreateQualityRuleRequest{
		Parent: "workspaces/-",
		Rule: &v1pb.QualityRule{
			Title:     "SQL Server regex is unsupported",
			Dimension: v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
			RuleType:  v1pb.QualityRuleType_QUALITY_RULE_TYPE_REGEX,
			Target:    &v1pb.QualityTarget{MetaGuid: run.usersGUID, MetaType: v1pb.MetaType_TABLE},
			Config:    qualityRegexConfig("name", "^a"),
			Severity:  v1pb.QualitySeverity_QUALITY_SEVERITY_WARNING,
		},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a rule the engine cannot run is refused at save time")
	require.Contains(t, err.Error(), "regular-expression")
}

func assertMSSQLDroppedViewRemovesLineage(t *testing.T, run *engineRun) {
	t.Helper()

	require.NoError(t, run.source.Exec(run.ctx, run.fixture.database, "DROP VIEW dbo.user_order_view"))
	run.env.SyncDatabase(run.ctx, t, run.fullDatabaseName())

	viewType := storepb.MetaType_VIEW
	var (
		metaLeft    bool
		lineageLeft int
		versionLeft bool
	)
	dropped := assert.Eventually(t, func() bool {
		meta, err := run.env.Store.GetMetaRegistry(run.ctx, &store.FindMetaRegistryResourceMessage{GUID: &run.viewGUID, ObjectType: &viewType})
		if err != nil {
			return false
		}
		metaLeft = meta != nil

		lineages, err := run.env.Store.ListColumnLineage(run.ctx, &store.FindColumnLineageMessage{MetaGUID: &run.viewGUID, MetaType: &viewType})
		if err != nil {
			return false
		}
		lineageLeft = len(lineages)

		version, err := run.env.Store.GetColumnLineageVersion(run.ctx, run.viewGUID, viewType)
		if err != nil {
			return false
		}
		versionLeft = version != nil

		return !metaLeft && lineageLeft == 0 && !versionLeft
	}, 20*time.Second, 500*time.Millisecond)
	require.Truef(t, dropped,
		"the dropped view still has a meta row=%t, %d lineage rows and an analysis version=%t",
		metaLeft, lineageLeft, versionLeft)
}

func assertMSSQLDroppedDatabaseIsHidden(t *testing.T, run *engineRun) {
	t.Helper()

	require.NoError(t, run.source.DropDatabase(run.ctx, run.fixture.database))
	if err := run.env.SyncDatabaseRaw(run.ctx, run.fullDatabaseName()); err != nil {
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err),
			"only a database that is already hidden explains a refused sync: %v", err)
	}

	row, err := run.env.Store.GetDatabase(run.ctx, &store.FindDatabaseMessage{
		InstanceID:   &run.fixture.instanceID,
		DatabaseName: &run.fixture.database,
		ShowDeleted:  true,
	})
	require.NoError(t, err)
	require.NotNil(t, row)
	require.True(t, row.Deleted, "a database the target no longer has must not stay visible")
}

func columnByName(columns []*v1pb.ColumnMetadata, name string) *v1pb.ColumnMetadata {
	for _, column := range columns {
		if column.GetName() == name {
			return column
		}
	}
	return nil
}

const mssqlUsersDDL = `
CREATE TABLE dbo.users (
  id INT NOT NULL PRIMARY KEY,
  name NVARCHAR(64) NOT NULL,
  age INT NOT NULL
);`

const mssqlOrdersDDL = `
CREATE TABLE dbo.orders (
  id INT NOT NULL PRIMARY KEY,
  user_id INT NOT NULL,
  amount DECIMAL(10,2) NOT NULL,
  note NVARCHAR(100) NULL
);`

const mssqlUsersSeed = `
INSERT INTO dbo.users (id, name, age) VALUES (1, N'alice', 31), (2, N'bob', 25);`

const mssqlOrdersSeed = `
INSERT INTO dbo.orders (id, user_id, amount, note) VALUES (1, 1, 9.99, NULL), (2, 2, 19.99, N'second');`

const mssqlViewDDL = `
CREATE VIEW dbo.user_order_view AS
SELECT u.id AS user_id, u.name AS user_name, o.amount AS order_amount
FROM dbo.users u
JOIN dbo.orders o ON u.id = o.user_id;`

// A PIVOT over a derived table cannot enumerate the grouping column it carries
// through, so the analyzer reports it unresolved while keeping the pivot
// columns' edges.
const mssqlPivotViewDDL = `
CREATE VIEW dbo.user_pivot AS
SELECT name, [31] AS age_31, [25] AS age_25
FROM (SELECT id, name, age FROM dbo.users) AS src
PIVOT (COUNT(id) FOR age IN ([31], [25])) AS p;`

const mssqlManualSQL = `
WITH recent AS (
  SELECT o.user_id, o.amount
  FROM dbo.orders AS o
)
SELECT u.id AS user_id, u.name AS user_name, r.amount AS order_amount
FROM dbo.users AS u
JOIN recent AS r ON r.user_id = u.id;`
