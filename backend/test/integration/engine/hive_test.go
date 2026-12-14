//go:build integration

package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

// The fixture is HiveQL: STRING instead of VARCHAR, STORED AS PARQUET, and a
// partition column declared outside the column list. Hive 4 creates external
// tables by default, so every table below lands in the registry as a table with
// the EXTERNAL property, not as an ExternalTableMetadata.
const (
	hiveUsersDDL  = `CREATE TABLE users (id INT, name STRING, age INT) STORED AS PARQUET`
	hiveOrdersDDL = `CREATE TABLE orders (id INT, user_id INT, amount DECIMAL(10,2), note STRING) STORED AS PARQUET`
	hiveEventsDDL = `CREATE TABLE events (id INT, payload STRING) PARTITIONED BY (dt STRING) STORED AS PARQUET`
	hiveViewDDL   = `CREATE VIEW user_order_view AS SELECT o.user_id AS user_id, u.name AS user_name, o.amount AS order_amount FROM orders o JOIN users u ON o.user_id = u.id`
)

// TestHiveConformanceRealServerIntegration drives the metadata and lineage path for
// Hive against a real HiveServer2. It does not call runEngineConformance: that
// harness asserts the shared users/orders/user_order_view fixture, and this one
// keeps its own DDL so a Hive-specific shape (partitioned external tables) is
// exercised alongside it.
func TestHiveConformanceRealServerIntegration(t *testing.T) {
	source := integrationenv.StartEngineSource(t, storepb.Engine_HIVE)

	ctx := context.Background()
	instanceID := engineInstanceID(t, storepb.Engine_HIVE)
	database := engineDatabaseName(t)

	// External-service mode shares one long-lived server, so a run killed before its
	// cleanup can leave this derived database behind; dropping it first keeps a
	// rerun independent of the previous process.
	_ = source.DropDatabase(ctx, database)
	require.NoError(t, source.CreateDatabase(ctx, database))
	t.Cleanup(func() {
		_ = source.DropDatabase(context.Background(), database)
	})
	require.NoError(t, source.ExecStatements(ctx, database, hiveUsersDDL, hiveOrdersDDL, hiveEventsDDL, hiveViewDDL))

	instance, err := metadataEnv.CreateEngineInstance(
		ctx,
		instanceID,
		v1pb.Engine_HIVE,
		integrationenv.EngineDataSource(instanceID, source, v1pb.DataSourceType_ADMIN),
		integrationenv.EngineDataSource(instanceID, source, v1pb.DataSourceType_READ_ONLY),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = metadataEnv.DeleteInstance(context.Background(), instance.GetName())
	})
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("engine integration server logs:\n%s", metadataEnv.ServerLogs())
		}
	})

	metadataEnv.EnsureDatabaseVisible(ctx, t, instance.GetName(), database)
	metadataEnv.SyncDatabase(ctx, t, common.FormatDatabase(instanceID, database))

	guidPrefix := instanceID + ";" + database
	usersGUID := waitForMetaGUID(ctx, t, guidPrefix, storepb.MetaType_TABLE, "users")
	ordersGUID := waitForMetaGUID(ctx, t, guidPrefix, storepb.MetaType_TABLE, "orders")
	eventsGUID := waitForMetaGUID(ctx, t, guidPrefix, storepb.MetaType_TABLE, "events")
	viewGUID := waitForMetaGUID(ctx, t, guidPrefix, storepb.MetaType_VIEW, "user_order_view")

	// Hive has no schema level, so an object is addressed with an empty third
	// segment, exactly as on the MySQL family. A three-segment GUID here would mean
	// the sync built a schema level Hive does not have.
	require.Equal(t, guidPrefix+";;users", usersGUID)
	require.Equal(t, guidPrefix+";;orders", ordersGUID)
	require.Equal(t, guidPrefix+";;events", eventsGUID)
	require.Equal(t, guidPrefix+";;user_order_view", viewGUID)

	t.Run("column metadata keeps the Hive type names", func(t *testing.T) {
		users := metadataEnv.GetMetadata(ctx, t, usersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
		require.Equal(t, []string{"id", "name", "age"}, columnNames(users.GetColumns()))
		require.Equal(t, "int", strings.ToLower(users.GetColumns()[0].GetType()))
		require.Equal(t, "string", strings.ToLower(users.GetColumns()[1].GetType()))

		orders := metadataEnv.GetMetadata(ctx, t, ordersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
		amount := columnByName(orders.GetColumns(), "amount")
		require.NotNil(t, amount)
		require.Equal(t, "decimal(10,2)", strings.ToLower(amount.GetType()))
	})

	t.Run("a partition column is a column of the table", func(t *testing.T) {
		events := metadataEnv.GetMetadata(ctx, t, eventsGUID, v1pb.MetaType_TABLE).GetTableMetadata()
		require.Equal(t, []string{"id", "payload", "dt"}, columnNames(events.GetColumns()))
		require.Equal(t, "string", strings.ToLower(events.GetColumns()[2].GetType()))
	})

	t.Run("a Hive 4 table records the external property and its storage format", func(t *testing.T) {
		users := metadataEnv.GetMetadata(ctx, t, usersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
		// Hive 4 creates external tables by default, and Hive has no managed/external
		// object split in this product, so the flag has to survive in the options.
		require.Contains(t, users.GetCreateOptions(), "EXTERNAL=TRUE")
		require.Equal(t, "PARQUET", users.GetEngine())
		require.Equal(t, []string{"user_id", "user_name", "order_amount"}, columnNames(
			metadataEnv.GetMetadata(ctx, t, viewGUID, v1pb.MetaType_VIEW).GetViewMetadata().GetColumns(),
		))
	})

	t.Run("the object definition is the server's own DDL", func(t *testing.T) {
		// SHOW CREATE TABLE answers the statement split across rows; a definition that
		// was not joined back would not read as HiveQL.
		ddl := metadataEnv.GetSchemaString(ctx, t, usersGUID, v1pb.MetaType_TABLE)
		require.Contains(t, ddl, "CREATE EXTERNAL TABLE")
		require.Contains(t, ddl, "users")
		require.Contains(t, ddl, "STORED AS")
		// The newlines between the DDL's lines survive the join.
		require.Contains(t, ddl, "\n")

		viewDDL := metadataEnv.GetSchemaString(ctx, t, viewGUID, v1pb.MetaType_VIEW)
		require.Contains(t, viewDDL, "VIEW")
		require.Contains(t, viewDDL, "user_order_view")
	})

	t.Run("the view's definition is the qualified query the server states", func(t *testing.T) {
		view := metadataEnv.GetMetadata(ctx, t, viewGUID, v1pb.MetaType_VIEW).GetViewMetadata()
		// The expanded query qualifies every identifier with the database the view was
		// read from, which is what a lineage analyzer resolves without guessing.
		require.Contains(t, view.GetDefinition(), database)
		require.Contains(t, strings.ToLower(view.GetDefinition()), "select")
	})

	t.Run("the view's columns are analyzed into column-level lineage", func(t *testing.T) {
		version := waitForLineageVersion(ctx, t, viewGUID)
		require.Nil(t, version.ErrorMessage, "unexpected lineage analysis error: %v", version.ErrorMessage)

		relations := metadataEnv.WaitForContextLineage(ctx, t, viewGUID, v1pb.MetaType_VIEW, func(relations []*v1pb.LineageRelation) bool {
			return hasAPILineageEdge(relations, ordersGUID, "user_id", viewGUID, "user_id") &&
				hasAPILineageEdge(relations, usersGUID, "name", viewGUID, "user_name") &&
				hasAPILineageEdge(relations, ordersGUID, "amount", viewGUID, "order_amount")
		})
		require.NotEmpty(t, relations)

		metaType := storepb.MetaType_VIEW
		lineages, err := metadataEnv.Store.ListColumnLineage(ctx, &store.FindColumnLineageMessage{
			MetaGUID: &viewGUID,
			MetaType: &metaType,
		})
		require.NoError(t, err)
		require.NotEmpty(t, lineages, "the view must carry edges once an analyzer exists")
	})
}

// columnByName finds a column by name, reporting nil when the table does not have
// it.
func columnByName(columns []*v1pb.ColumnMetadata, name string) *v1pb.ColumnMetadata {
	for _, column := range columns {
		if column.GetName() == name {
			return column
		}
	}
	return nil
}
