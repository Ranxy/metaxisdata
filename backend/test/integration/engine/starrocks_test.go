//go:build integration

package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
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
	t.Run("key-model index reaches the metadata", func(t *testing.T) {
		assertStarRocksKeyIndexes(t, run)
	})
	t.Run("a view records no key-model index", func(t *testing.T) {
		assertViewRecordsNoKeyIndex(t, run)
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
	t.Run("data quality failure sample leads with the enforced key columns", func(t *testing.T) {
		assertQualityFailureSampleLeadsWithKeyColumns(t, run)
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
		starrocksLogsDDL,
		starrocksUniqueAccountsDDL,
		starrocksUniqueMembershipsDDL,
		starrocksUsersSeed,
		starrocksOrdersSeed,
		starrocksEventsSeed,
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
	note := noteColumn(orders.GetColumns())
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
	require.Empty(t, mv.GetIndexes(), "only base tables record a key-model index")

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

// assertStarRocksKeyIndexes checks the key-model indexes StarRocks syncs for the
// shared fixture: PRIMARY KEY tables record the PRIMARY model, UNIQUE KEY tables
// the UNIQUE model, and a duplicate-key table records no index.
func assertStarRocksKeyIndexes(t *testing.T, run *engineRun) {
	t.Helper()

	users := run.env.GetMetadata(run.ctx, t, run.usersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	assertKeyIndex(t, users, "PRIMARY", "PRIMARY KEY", "id")

	eventsGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "events")
	events := run.env.GetMetadata(run.ctx, t, eventsGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	assertKeyIndex(t, events, "PRIMARY", "PRIMARY KEY", "id", "event_date")

	logsGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "logs")
	logs := run.env.GetMetadata(run.ctx, t, logsGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	require.Equal(t, []string{"id", "message"}, columnNames(logs.GetColumns()))
	require.Empty(t, logs.GetIndexes(), "a duplicate-key table enforces no uniqueness and must not record a key index")

	// StarRocks UNIQUE KEY tables report UNI, so they record the UNIQUE model
	// instead of the PRIMARY model.
	accountsGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "unique_accounts")
	accounts := run.env.GetMetadata(run.ctx, t, accountsGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	assertKeyIndex(t, accounts, "UNIQUE", "UNIQUE KEY", "id")

	membershipsGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "unique_memberships")
	memberships := run.env.GetMetadata(run.ctx, t, membershipsGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	assertKeyIndex(t, memberships, "UNIQUE", "UNIQUE KEY", "tenant_id", "member_id")
}

// assertKeyIndex checks that a table records exactly one key-model index, unique,
// named and typed after the key model with the key columns in key order. Only a
// PRIMARY KEY model sets Primary; a UNIQUE KEY is the enforced row key without
// claiming to be a SQL primary key. It lives here beside the StarRocks scenario and
// is shared with the Doris one: both engines report key columns through COLUMN_KEY.
func assertKeyIndex(t *testing.T, table *v1pb.TableMetadata, name, indexType string, keyColumns ...string) {
	t.Helper()

	var found []*v1pb.IndexMetadata
	for _, index := range table.GetIndexes() {
		if index.GetName() == name {
			found = append(found, index)
		}
	}
	require.Len(t, found, 1, "table %s must record exactly one %s key index", table.GetName(), name)
	require.Equal(t, name, found[0].GetName())
	require.Equal(t, indexType, found[0].GetType())
	require.Equal(t, name == "PRIMARY", found[0].GetPrimary())
	require.True(t, found[0].GetUnique())
	require.Equal(t, keyColumns, found[0].GetExpressions())
}

// assertViewRecordsNoKeyIndex checks that a regular view is registered only as a
// view. Neither engine reports a COLUMN_KEY for a view's columns and the driver
// records a key-model index only on base tables, so the view must not appear in
// the table registry, the only place an index could land.
func assertViewRecordsNoKeyIndex(t *testing.T, run *engineRun) {
	t.Helper()

	view := run.env.GetMetadata(run.ctx, t, run.viewGUID, v1pb.MetaType_VIEW).GetViewMetadata()
	require.Equal(t, []string{"user_id", "user_name", "order_amount"}, columnNames(view.GetColumns()))

	tableType := storepb.MetaType_TABLE
	prefix := run.fixture.guidPrefix()
	resources, err := run.env.Store.ListMetaRegistry(run.ctx, &store.FindMetaRegistryResourceMessage{
		GUIDPrefix: &prefix,
		ObjectType: &tableType,
	})
	require.NoError(t, err)
	for _, resource := range resources {
		require.Falsef(t, strings.HasSuffix(resource.GUID, ";user_order_view"), "a view must not be synced as a base table: %s", resource.GUID)
	}
}

// assertQualityFailureSampleLeadsWithKeyColumns runs an accepted-values rule that
// fails on the shared events table and checks the failed-row sample selects the
// table's enforced key columns. The key is the composite (id, event_date), so the
// sample must lead with both key columns in key order and then the checked
// column, which already is the second key column.
func assertQualityFailureSampleLeadsWithKeyColumns(t *testing.T, run *engineRun) {
	t.Helper()

	eventsGUID := waitForMetaGUID(run.ctx, t, run.fixture.guidPrefix(), storepb.MetaType_TABLE, "events")
	accepted := run.createQualityRule(t,
		v1pb.QualityRuleType_QUALITY_RULE_TYPE_ACCEPTED_VALUES,
		v1pb.QualityDimension_QUALITY_DIMENSION_VALIDITY,
		v1pb.QualitySeverity_QUALITY_SEVERITY_ERROR,
		eventsGUID, qualityAcceptedValuesConfig("event_date", "2026-06-01"))

	executions := run.runQualityRules(t, accepted)
	require.Len(t, executions, 1)
	execution := run.waitForQualityExecution(t, executions[0].GetName())
	require.Equal(t, v1pb.QualityStatus_QUALITY_STATUS_FAIL, execution.GetOutcome())
	require.Equal(t, int64(1), execution.GetFailedRows())
	require.Equal(t, int64(2), execution.GetTotalRows())

	samples := execution.GetSamples()
	require.Len(t, samples, 1)
	cells := samples[0].GetColumns()
	require.Len(t, cells, 2)
	require.Equal(t, "id", cells[0].GetColumn())
	require.Equal(t, "2", cells[0].GetValue())
	require.Equal(t, "event_date", cells[1].GetColumn())
	// Temporal sample values render as RFC3339; assert the date without pinning
	// the engine's date/time spelling.
	require.True(t, strings.HasPrefix(cells[1].GetValue(), "2026-06-02"), "event_date sample value %q", cells[1].GetValue())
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

const starrocksLogsDDL = `
CREATE TABLE logs (
  id INT NOT NULL,
  message VARCHAR(64) NULL
) DUPLICATE KEY (id)
DISTRIBUTED BY HASH(id) BUCKETS 1
PROPERTIES ('replication_num' = '1');`

const starrocksUniqueAccountsDDL = `
CREATE TABLE unique_accounts (
  id INT NOT NULL,
  label VARCHAR(64) NULL
) UNIQUE KEY(id)
DISTRIBUTED BY HASH(id) BUCKETS 1
PROPERTIES ('replication_num' = '1');`

const starrocksUniqueMembershipsDDL = `
CREATE TABLE unique_memberships (
  tenant_id INT NOT NULL,
  member_id INT NOT NULL,
  role VARCHAR(32) NULL
) UNIQUE KEY(tenant_id, member_id)
DISTRIBUTED BY HASH(tenant_id) BUCKETS 1
PROPERTIES ('replication_num' = '1');`

const starrocksUsersSeed = `
INSERT INTO users (id, name, age) VALUES (1, 'alice', 31), (2, 'bob', 25);`

const starrocksOrdersSeed = `
INSERT INTO orders (id, user_id, amount, note) VALUES (1, 1, 9.99, NULL), (2, 2, 19.99, 'second');`

const starrocksEventsSeed = `
INSERT INTO events (id, event_date) VALUES (1, '2026-06-01'), (2, '2026-06-02');`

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
