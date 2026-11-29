//go:build integration

package engine

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

func TestMSSQLConformanceRealServerIntegration(t *testing.T) {
	source := integrationenv.StartEngineSource(t, storepb.Engine_MSSQL)
	runEngineConformance(t, source, engineFixture{
		Engine: storepb.Engine_MSSQL,
		Schema: "dbo",
		Setup:  setupMSSQLFixture,
	})
}

func setupMSSQLFixture(ctx context.Context, t *testing.T, source integrationenv.EngineSource, database string) {
	t.Helper()

	require.NoError(t, source.Exec(ctx, database, mssqlUsersDDL))
	require.NoError(t, source.Exec(ctx, database, mssqlOrdersDDL))
	// SQL Server stores the QUOTED_IDENTIFIER setting with the view, and CREATE
	// VIEW has to see it on the same session that creates the object.
	require.NoError(t, source.ExecStatements(ctx, database,
		"SET QUOTED_IDENTIFIER ON",
		"SET ANSI_NULLS ON",
		mssqlViewDDL,
	))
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
  amount DECIMAL(10,2) NOT NULL
);`

const mssqlViewDDL = `
CREATE VIEW dbo.user_order_view AS
SELECT u.id AS user_id, u.name AS user_name, o.amount AS order_amount
FROM dbo.users u
JOIN dbo.orders o ON u.id = o.user_id;`
