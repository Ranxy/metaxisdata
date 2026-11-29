//go:build integration

package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

func TestStarRocksConformanceRealServerIntegration(t *testing.T) {
	source := integrationenv.StartEngineSource(t, storepb.Engine_STARROCKS)
	run := runEngineConformance(t, source, engineFixture{
		Engine: storepb.Engine_STARROCKS,
		Setup:  setupStarRocksFixture,
	})

	t.Run("column metadata keeps types and nullability", func(t *testing.T) {
		assertStarRocksColumnMetadata(t, run)
	})
	t.Run("materialized view is registered with its columns", func(t *testing.T) {
		assertStarRocksMaterializedView(t, run)
	})
	t.Run("object definition keeps distribution and partitioning", func(t *testing.T) {
		assertStarRocksObjectDefinition(t, run)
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

func setupStarRocksFixture(ctx context.Context, t *testing.T, source integrationenv.EngineSource, database string) {
	t.Helper()

	for _, statement := range []string{
		starrocksUsersDDL,
		starrocksOrdersDDL,
		starrocksEventsDDL,
		starrocksUsersSeed,
		starrocksOrdersSeed,
		starrocksViewDDL,
		starrocksMaterializedViewDDL,
	} {
		require.NoError(t, source.Exec(ctx, database, statement))
	}
}

func assertStarRocksColumnMetadata(t *testing.T, run *engineRun) {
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
}

func assertStarRocksMaterializedView(t *testing.T, run *engineRun) {
	t.Helper()

	mvGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_MATERIALIZED_VIEW, "mv_user_order")
	require.Equal(t, run.fixture.guid("mv_user_order"), mvGUID)

	mv := run.env.GetMetadata(run.ctx, t, mvGUID, v1pb.MetaType_MATERIALIZED_VIEW).GetMaterializedViewMetadata()
	require.Equal(t, []string{"user_id", "user_name", "order_amount"}, columnNames(mv.GetColumns()))

	ddl := run.env.GetSchemaString(run.ctx, t, mvGUID, v1pb.MetaType_MATERIALIZED_VIEW)
	require.Contains(t, ddl, "MATERIALIZED VIEW")
	require.Contains(t, ddl, "REFRESH ASYNC")
}

func assertStarRocksObjectDefinition(t *testing.T, run *engineRun) {
	t.Helper()

	tableDDL := run.env.GetSchemaString(run.ctx, t, run.usersGUID, v1pb.MetaType_TABLE)
	require.Contains(t, tableDDL, "DISTRIBUTED BY")
	require.Contains(t, tableDDL, "PROPERTIES")

	eventsGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "events")
	eventsDDL := run.env.GetSchemaString(run.ctx, t, eventsGUID, v1pb.MetaType_TABLE)
	require.Contains(t, eventsDDL, "PARTITION BY")
}

const starrocksUsersDDL = `
CREATE TABLE users (
  id INT NOT NULL,
  name VARCHAR(64) NOT NULL,
  age INT NOT NULL
) PRIMARY KEY (id)
DISTRIBUTED BY HASH(id) BUCKETS 1
PROPERTIES ('replication_num' = '1');`

const starrocksOrdersDDL = `
CREATE TABLE orders (
  id INT NOT NULL,
  user_id INT NOT NULL,
  amount DECIMAL(10,2) NOT NULL,
  note VARCHAR(100) NULL
) PRIMARY KEY (id)
DISTRIBUTED BY HASH(id) BUCKETS 1
PROPERTIES ('replication_num' = '1');`

const starrocksEventsDDL = `
CREATE TABLE events (
  id INT NOT NULL,
  event_date DATE NOT NULL
) PRIMARY KEY (id, event_date)
PARTITION BY RANGE(event_date) (
  PARTITION p2026 VALUES LESS THAN ('2027-01-01')
)
DISTRIBUTED BY HASH(id) BUCKETS 1
PROPERTIES ('replication_num' = '1');`

const starrocksUsersSeed = `
INSERT INTO users (id, name, age) VALUES (1, 'alice', 31), (2, 'bob', 25);`

const starrocksOrdersSeed = `
INSERT INTO orders (id, user_id, amount, note) VALUES (1, 1, 9.99, NULL), (2, 2, 19.99, 'second');`

const starrocksViewDDL = `
CREATE VIEW user_order_view AS
SELECT u.id AS user_id, u.name AS user_name, o.amount AS order_amount
FROM users u
JOIN orders o ON u.id = o.user_id;`

const starrocksMaterializedViewDDL = `
CREATE MATERIALIZED VIEW mv_user_order
DISTRIBUTED BY HASH(user_id) BUCKETS 1
REFRESH ASYNC
AS SELECT u.id AS user_id, u.name AS user_name, o.amount AS order_amount
FROM users u
JOIN orders o ON u.id = o.user_id;`
