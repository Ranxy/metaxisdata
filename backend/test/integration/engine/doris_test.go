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

func TestDorisConformanceRealServerIntegration(t *testing.T) {
	source := integrationenv.StartEngineSource(t, storepb.Engine_DORIS)
	run := runEngineConformance(t, source, engineFixture{
		Engine: storepb.Engine_DORIS,
		Setup:  setupDorisFixture,
	})

	t.Run("column metadata keeps types and nullability", func(t *testing.T) {
		assertDorisColumnMetadata(t, run)
	})
	t.Run("primary key index reaches the metadata", func(t *testing.T) {
		assertDorisKeyIndexes(t, run)
	})
	t.Run("a view records no key-model index", func(t *testing.T) {
		assertViewRecordsNoKeyIndex(t, run)
	})
	t.Run("materialized view is registered with its columns", func(t *testing.T) {
		assertDorisMaterializedView(t, run)
	})
	t.Run("object definition keeps distribution and partitioning", func(t *testing.T) {
		assertDorisObjectDefinition(t, run)
	})
	t.Run("manual SQL uses the engine grammar", func(t *testing.T) {
		assertMySQLWireManualSQLLineage(t, run)
	})
	t.Run("data quality rules execute against the engine", func(t *testing.T) {
		assertMySQLWireQuality(t, run)
	})
	t.Run("data quality failure sample leads with the primary key columns", func(t *testing.T) {
		assertQualityFailureSampleLeadsWithKeyColumns(t, run)
	})
	t.Run("an unsupported sampling method is rejected at save time", func(t *testing.T) {
		assertMySQLWireRejectsPercentSampling(t, run)
	})
}

func setupDorisFixture(ctx context.Context, t *testing.T, source integrationenv.EngineSource, database string) {
	t.Helper()

	for _, statement := range []string{
		dorisUsersDDL,
		dorisOrdersDDL,
		dorisEventsDDL,
		dorisLogsDDL,
		dorisAggregateTotalsDDL,
		dorisUsersSeed,
		dorisOrdersSeed,
		dorisEventsSeed,
		dorisViewDDL,
		dorisMaterializedViewDDL,
	} {
		require.NoError(t, source.Exec(ctx, database, statement))
	}
}

func assertDorisColumnMetadata(t *testing.T, run *engineRun) {
	t.Helper()

	users := run.env.GetMetadata(run.ctx, t, run.usersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	require.Len(t, users.GetColumns(), 3)
	require.Contains(t, strings.ToLower(users.GetColumns()[0].GetType()), "int")
	require.False(t, users.GetColumns()[0].GetNullable())
	require.Contains(t, strings.ToLower(users.GetColumns()[1].GetType()), "varchar")
	require.False(t, users.GetColumns()[1].GetNullable())

	orders := run.env.GetMetadata(run.ctx, t, run.ordersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	note := noteColumn(orders.GetColumns())
	require.NotNil(t, note)
	require.True(t, note.GetNullable())
	require.Contains(t, strings.ToLower(note.GetType()), "varchar")
}

func assertDorisMaterializedView(t *testing.T, run *engineRun) {
	t.Helper()

	mvGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_MATERIALIZED_VIEW, "mv_user_order")
	require.Equal(t, run.fixture.guid("mv_user_order"), mvGUID)

	mv := run.env.GetMetadata(run.ctx, t, mvGUID, v1pb.MetaType_MATERIALIZED_VIEW).GetMaterializedViewMetadata()
	require.Equal(t, []string{"user_id", "user_name", "order_amount"}, columnNames(mv.GetColumns()))
	require.Empty(t, mv.GetIndexes(), "only base tables record a key-model index")

	ddl := run.env.GetSchemaString(run.ctx, t, mvGUID, v1pb.MetaType_MATERIALIZED_VIEW)
	require.Contains(t, ddl, "MATERIALIZED VIEW")
	require.Contains(t, ddl, "REFRESH")
}

func assertDorisObjectDefinition(t *testing.T, run *engineRun) {
	t.Helper()

	tableDDL := run.env.GetSchemaString(run.ctx, t, run.usersGUID, v1pb.MetaType_TABLE)
	require.Contains(t, tableDDL, "DISTRIBUTED BY")
	require.Contains(t, tableDDL, "PROPERTIES")

	eventsGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "events")
	eventsDDL := run.env.GetSchemaString(run.ctx, t, eventsGUID, v1pb.MetaType_TABLE)
	require.Contains(t, eventsDDL, "PARTITION BY")
}

// assertDorisKeyIndexes checks the key-model indexes Doris syncs for the shared
// fixture: its UNIQUE KEY tables record the UNIQUE model, a duplicate-key table
// records no index, and an aggregate-key table records no index either.
func assertDorisKeyIndexes(t *testing.T, run *engineRun) {
	t.Helper()

	users := run.env.GetMetadata(run.ctx, t, run.usersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	assertKeyIndex(t, users, "UNIQUE", "UNIQUE KEY", "id")

	eventsGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "events")
	events := run.env.GetMetadata(run.ctx, t, eventsGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	assertKeyIndex(t, events, "UNIQUE", "UNIQUE KEY", "id", "event_date")

	logsGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "logs")
	logs := run.env.GetMetadata(run.ctx, t, logsGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	require.Equal(t, []string{"id", "message"}, columnNames(logs.GetColumns()))
	require.Empty(t, logs.GetIndexes(), "a duplicate-key table enforces no uniqueness and must not record a key index")

	// Doris AGGREGATE KEY columns report AGG: the table aggregates rows by key and
	// enforces no row uniqueness, so it records no key index.
	aggregateGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "aggregate_totals")
	aggregate := run.env.GetMetadata(run.ctx, t, aggregateGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	require.Equal(t, []string{"id", "total"}, columnNames(aggregate.GetColumns()))
	require.Empty(t, aggregate.GetIndexes(), "an aggregate-key table enforces no uniqueness and must not record a key index")
}

const dorisUsersDDL = `
CREATE TABLE users (
  id INT NOT NULL,
  name VARCHAR(64) NOT NULL,
  age INT NOT NULL
) UNIQUE KEY(id)
DISTRIBUTED BY HASH(id) BUCKETS 1
PROPERTIES ('replication_num' = '1');`

const dorisOrdersDDL = `
CREATE TABLE orders (
  id INT NOT NULL,
  user_id INT NOT NULL,
  amount DECIMAL(10,2) NOT NULL,
  note VARCHAR(100) NULL
) UNIQUE KEY(id)
DISTRIBUTED BY HASH(id) BUCKETS 1
PROPERTIES ('replication_num' = '1');`

const dorisEventsDDL = `
CREATE TABLE events (
  id INT NOT NULL,
  event_date DATE NOT NULL
) UNIQUE KEY(id, event_date)
PARTITION BY RANGE(event_date) (
  PARTITION p2026 VALUES [('2026-01-01'), ('2027-01-01'))
)
DISTRIBUTED BY HASH(id) BUCKETS 1
PROPERTIES ('replication_num' = '1');`

const dorisLogsDDL = `
CREATE TABLE logs (
  id INT NOT NULL,
  message VARCHAR(64) NULL
) DUPLICATE KEY (id)
DISTRIBUTED BY HASH(id) BUCKETS 1
PROPERTIES ('replication_num' = '1');`

const dorisAggregateTotalsDDL = `
CREATE TABLE aggregate_totals (
  id INT NOT NULL,
  total INT SUM
) AGGREGATE KEY(id)
DISTRIBUTED BY HASH(id) BUCKETS 1
PROPERTIES ('replication_num' = '1');`

const dorisUsersSeed = `
INSERT INTO users (id, name, age) VALUES (1, 'alice', 31), (2, 'bob', 25);`

const dorisOrdersSeed = `
INSERT INTO orders (id, user_id, amount, note) VALUES (1, 1, 9.99, NULL), (2, 2, 19.99, 'second');`

const dorisEventsSeed = `
INSERT INTO events (id, event_date) VALUES (1, '2026-06-01'), (2, '2026-06-02');`

const dorisViewDDL = `
CREATE VIEW user_order_view AS
SELECT u.id AS user_id, u.name AS user_name, o.amount AS order_amount
FROM users u
JOIN orders o ON u.id = o.user_id;`

const dorisMaterializedViewDDL = `
CREATE MATERIALIZED VIEW mv_user_order
BUILD IMMEDIATE REFRESH AUTO ON MANUAL
DISTRIBUTED BY HASH(user_id) BUCKETS 1
PROPERTIES ('replication_num' = '1')
AS SELECT u.id AS user_id, u.name AS user_name, o.amount AS order_amount
FROM users u
JOIN orders o ON u.id = o.user_id;`
