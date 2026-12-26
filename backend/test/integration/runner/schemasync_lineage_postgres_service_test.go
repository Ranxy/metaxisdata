//go:build integration

package runner

import (
	"context"
	"database/sql"

	"fmt"
	"hash/fnv"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	_ "github.com/Ranxy/metaxisdata/backend/plugin/db/pg"
	"github.com/Ranxy/metaxisdata/backend/store"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

func TestPostgresSchemaSyncAndLineageRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	database := env.SyncDatabase(ctx, t, databaseName)
	require.NotNil(t, database.GetSuccessfulSyncTime())

	guidPrefix := fmt.Sprintf("%s;%s", instanceID, sourceDatabase)
	usersGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_TABLE, "users")
	viewGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_VIEW, "user_order_view")
	viewType := storepb.MetaType_VIEW
	version := waitForLineageVersion(ctx, t, env, viewGUID, viewType)
	require.Nil(t, version.ErrorMessage, "unexpected lineage analysis error: %v", version.ErrorMessage)

	relations := env.WaitForContextLineage(ctx, t, viewGUID, v1pb.MetaType_VIEW, func(relations []*v1pb.LineageRelation) bool {
		return hasAPILineageEdge(relations, usersGUID, "name", viewGUID, "user_name")
	})
	require.NotEmpty(t, relations)
}

// A materialized view's output columns are absent from INFORMATION_SCHEMA.COLUMNS,
// so the sync reads them from the catalog, and a wildcard over the view expands
// to them during lineage analysis. PostgreSQL re-deparses a view's stored
// definition with any wildcard already expanded, so the wildcard that reaches
// the analyzer is the one a user wrote in manual SQL.
func TestPostgresMaterializedViewColumnsRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `
DROP MATERIALIZED VIEW IF EXISTS public.user_mv;
CREATE MATERIALIZED VIEW public.user_mv AS
SELECT u.id AS user_id, u.name AS user_name
FROM public.users u;
`))
	env.SyncDatabase(ctx, t, databaseName)

	guidPrefix := fmt.Sprintf("%s;%s", instanceID, sourceDatabase)
	mvGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_MATERIALIZED_VIEW, "user_mv")
	mvMeta := waitForMetaRegistry(ctx, t, env, mvGUID, storepb.MetaType_MATERIALIZED_VIEW)
	columns := []string{}
	for _, column := range mvMeta.Metadata.GetMaterializedViewMetadata().GetColumns() {
		columns = append(columns, column.GetName())
	}
	require.Equal(t, []string{"user_id", "user_name"}, columns)

	manual := env.CreateManualSQL(ctx, t, databaseName, "select-user-mv", &v1pb.ManualSQL{
		Title:   "Select User MV",
		SqlText: "SELECT * FROM public.user_mv",
	})
	relations := env.WaitForContextLineage(ctx, t, manual.GetGuid(), v1pb.MetaType_MANUAL_SQL, func(relations []*v1pb.LineageRelation) bool {
		return hasAPILineageEdge(relations, mvGUID, "user_id", manual.GetGuid(), "user_id") &&
			hasAPILineageEdge(relations, mvGUID, "user_name", manual.GetGuid(), "user_name")
	})
	require.NotEmpty(t, relations)
}

// A foreign table's columns are ordinary catalog rows in
// INFORMATION_SCHEMA.COLUMNS (relkind 'f'), so the sync always collected them;
// only the catalog's wildcard expansion did not report them.
func TestPostgresForeignTableWildcardRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	// file_fdw is a contrib module and installing it needs a superuser, so an
	// external-service deployment may not be able to provide this shape.
	if err := env.ExecPostgres(ctx, sourceDatabase, `
CREATE EXTENSION IF NOT EXISTS file_fdw;
CREATE SERVER IF NOT EXISTS integration_file_fdw FOREIGN DATA WRAPPER file_fdw;
CREATE FOREIGN TABLE IF NOT EXISTS public.foreign_users (
  user_id INT,
  user_name TEXT
) SERVER integration_file_fdw OPTIONS (filename '/nonexistent.csv', format 'csv');
`); err != nil {
		t.Skipf("file_fdw foreign table is unavailable: %v", err)
	}
	env.SyncDatabase(ctx, t, databaseName)

	guidPrefix := fmt.Sprintf("%s;%s", instanceID, sourceDatabase)
	foreignGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_EXTERNAL_TABLE, "foreign_users")
	foreignMeta := waitForMetaRegistry(ctx, t, env, foreignGUID, storepb.MetaType_EXTERNAL_TABLE)
	require.Len(t, foreignMeta.Metadata.GetExternalTableMetadata().GetColumns(), 2)

	manual := env.CreateManualSQL(ctx, t, databaseName, "select-foreign-users", &v1pb.ManualSQL{
		Title:   "Select Foreign Users",
		SqlText: "SELECT * FROM public.foreign_users",
	})
	relations := env.WaitForContextLineage(ctx, t, manual.GetGuid(), v1pb.MetaType_MANUAL_SQL, func(relations []*v1pb.LineageRelation) bool {
		return hasAPILineageEdge(relations, foreignGUID, "user_id", manual.GetGuid(), "user_id") &&
			hasAPILineageEdge(relations, foreignGUID, "user_name", manual.GetGuid(), "user_name")
	})
	require.NotEmpty(t, relations)
}

func TestPostgresLineageUpdatesAfterViewChangeRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)

	guidPrefix := fmt.Sprintf("%s;%s", instanceID, sourceDatabase)
	usersGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_TABLE, "users")
	viewGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_VIEW, "user_order_view")
	env.WaitForContextLineage(ctx, t, viewGUID, v1pb.MetaType_VIEW, func(relations []*v1pb.LineageRelation) bool {
		return hasAPILineageEdge(relations, usersGUID, "name", viewGUID, "user_name")
	})

	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `
CREATE OR REPLACE VIEW public.user_order_view AS
SELECT u.id AS user_id, u.age::text AS user_name
FROM public.users u;
`))

	env.SyncDatabase(ctx, t, databaseName)
	relations := env.WaitForContextLineage(ctx, t, viewGUID, v1pb.MetaType_VIEW, func(relations []*v1pb.LineageRelation) bool {
		if !hasAPILineageEdge(relations, usersGUID, "age", viewGUID, "user_name") {
			return false
		}
		return !hasAPILineageEdge(relations, usersGUID, "name", viewGUID, "user_name")
	})
	require.NotEmpty(t, relations)
}

func TestPostgresLineageDeletedWhenViewDroppedRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)

	viewGUID := waitForMetaGUIDByName(ctx, t, env, fmt.Sprintf("%s;%s", instanceID, sourceDatabase), storepb.MetaType_VIEW, "user_order_view")
	env.WaitForContextLineage(ctx, t, viewGUID, v1pb.MetaType_VIEW, func(relations []*v1pb.LineageRelation) bool {
		return len(relations) > 0
	})
	asOfBeforeDrop := time.Now().UTC()

	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `DROP VIEW IF EXISTS public.user_order_view;`))
	env.SyncDatabase(ctx, t, databaseName)

	viewType := storepb.MetaType_VIEW
	var (
		metaLeft    bool
		lineageLeft int
	)
	dropped := assert.Eventually(t, func() bool {
		meta, err := env.Store.GetMetaRegistry(ctx, &store.FindMetaRegistryResourceMessage{GUID: &viewGUID, ObjectType: &viewType})
		if err != nil {
			return false
		}
		metaLeft = meta != nil

		lineages, err := env.Store.ListColumnLineage(ctx, &store.FindColumnLineageMessage{MetaGUID: &viewGUID, MetaType: &viewType})
		if err != nil {
			return false
		}
		lineageLeft = len(lineages)

		return !metaLeft && lineageLeft == 0
	}, 20*time.Second, 500*time.Millisecond)
	require.Truef(t, dropped, "the dropped view still has a meta row=%t and %d lineage rows", metaLeft, lineageLeft)

	historical, err := env.Store.GetMetaRegistryAsOf(ctx, &store.FindMetaRegistryResourceMessage{GUID: &viewGUID, ObjectType: &viewType}, asOfBeforeDrop)
	require.NoError(t, err)
	require.NotNil(t, historical)
	require.Equal(t, "user_order_view", historical.Metadata.GetViewMetadata().GetName())

	history := queryMetaHistorySummary(ctx, t, env, viewGUID, viewType)
	require.Equal(t, 1, history.Total)
	require.Equal(t, 0, history.Open)
}

// A sync observes the target at one instant. Holding a catalog relation the
// sync reads after the view's columns and before the view's definition stalls
// it between those two reads; redefining the view while it is stalled used to
// record a torn version — the old columns with the new definition — and with
// it a spurious history row. The read has to be discarded and repeated from a
// new snapshot instead.
//
// The test is not parallel: it stalls every sync of its database on a catalog
// lock, and a concurrent test's instance would enumerate the database and join
// that stall.
func TestPostgresRedefinedViewIsNotRecordedTornRealServerIntegration(t *testing.T) {
	env, _, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)

	viewGUID := waitForMetaGUIDByName(ctx, t, env, fmt.Sprintf("%s;%s", instanceID, sourceDatabase), storepb.MetaType_VIEW, "user_order_view")
	viewType := storepb.MetaType_VIEW

	// pg_inherits is read by the index-inheritance query, which runs after the
	// column query that supplies the view's columns and before the query that
	// lists the views. Replacing a view does not read pg_inherits, so the
	// redefinition below proceeds while the sync waits for the lock.
	lockDB, lockTx := lockPostgresCatalog(ctx, t, env, sourceDatabase, "pg_inherits")
	syncDone := startPostgresSchemaSync(ctx, env, databaseName)
	waitForStalledPostgresSchemaSync(ctx, t, lockDB, sourceDatabase, "pg_inherits")

	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `
CREATE OR REPLACE VIEW public.user_order_view AS
SELECT u.id AS user_id, u.name AS user_name, u.age AS user_age
FROM public.users u;
`))
	require.NoError(t, lockTx.Rollback())
	awaitPostgresSchemaSync(ctx, t, syncDone)

	// One ordinary sync records the redefined view as the next version.
	env.SyncDatabase(ctx, t, databaseName)

	history := queryMetaHistorySummary(ctx, t, env, viewGUID, viewType)
	require.Equal(t, 2, history.Total, "the redefinition is one new version, not an older torn one")
	require.Equal(t, 1, history.Open)
	require.Equal(t, 1, history.Closed)

	var torn int
	require.NoError(t, env.Store.GetDB().QueryRowContext(ctx, `
		SELECT count(*) FROM meta_registry_resource_history
		WHERE guid = $1 AND object_type = $2
			AND metadata->'viewMetadata'->>'definition' LIKE '%user_age%'
			AND jsonb_array_length(COALESCE(metadata->'viewMetadata'->'columns', '[]'::jsonb)) <> 3
	`, viewGUID, viewType).Scan(&torn))
	require.Zero(t, torn, "history recorded a torn view: old columns with the new definition")
}

// Renaming an index or a function while the schema is being read changes what
// the live catalog resolves, while the snapshot rows still carry the old names.
// The definition helpers read the live catalog, so the observation has to be
// rejected and read again instead of recording an index under its old name with
// its renamed definition (or a function under its old signature).
//
// The test is not parallel for the same reason as the redefinition case.
func TestPostgresRenamedObjectsDuringSyncAreNotRecordedTornRealServerIntegration(t *testing.T) {
	env, _, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)

	guidPrefix := fmt.Sprintf("%s;%s", instanceID, sourceDatabase)
	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `CREATE FUNCTION public.sync_probe_fn() RETURNS int LANGUAGE sql AS 'SELECT 1';`))
	env.SyncDatabase(ctx, t, databaseName)
	tableGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_TABLE, "users")
	functionGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_FUNCTION, "sync_probe_fn")

	lockDB, lockTx := lockPostgresCatalog(ctx, t, env, sourceDatabase, "pg_inherits")
	syncDone := startPostgresSchemaSync(ctx, env, databaseName)
	waitForStalledPostgresSchemaSync(ctx, t, lockDB, sourceDatabase, "pg_inherits")

	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `ALTER INDEX public.users_pkey RENAME TO users_pk_idx;`))
	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `ALTER FUNCTION public.sync_probe_fn() RENAME TO sync_probe_fn_renamed;`))
	require.NoError(t, lockTx.Rollback())
	awaitPostgresSchemaSync(ctx, t, syncDone)

	env.SyncDatabase(ctx, t, databaseName)

	tableHistory := queryMetaHistorySummary(ctx, t, env, tableGUID, storepb.MetaType_TABLE)
	require.Equal(t, 2, tableHistory.Total, "the index rename is one new table version, not an old name with the new definition")
	require.Equal(t, 1, tableHistory.Open)
	require.Equal(t, 1, tableHistory.Closed)
	var tornIndexes int
	require.NoError(t, env.Store.GetDB().QueryRowContext(ctx, `
		SELECT count(*) FROM meta_registry_resource_history
		WHERE guid = $1 AND object_type = $2
			AND EXISTS (
				SELECT 1 FROM jsonb_array_elements(COALESCE(metadata->'tableMetadata'->'indexes', '[]'::jsonb)) AS idx
				WHERE idx->>'definition' NOT LIKE '%' || (idx->>'name') || '%'
			)
	`, tableGUID, storepb.MetaType_TABLE).Scan(&tornIndexes))
	require.Zero(t, tornIndexes, "history recorded an index under its old name with the renamed definition")

	// A function is addressed by its name, so the rename ends the old GUID's one
	// version and creates the new GUID's one version.
	oldFunctionHistory := queryMetaHistorySummary(ctx, t, env, functionGUID, storepb.MetaType_FUNCTION)
	require.Equal(t, 1, oldFunctionHistory.Total, "the renamed function's old GUID keeps only the version it had")
	require.Equal(t, 1, oldFunctionHistory.Closed)
	require.Equal(t, 0, oldFunctionHistory.Open)
	var tornFunctions int
	require.NoError(t, env.Store.GetDB().QueryRowContext(ctx, `
		SELECT count(*) FROM meta_registry_resource_history
		WHERE guid = $1 AND object_type = $2
			AND metadata->'functionMetadata'->>'signature' LIKE 'sync_probe_fn(%'
			AND metadata->'functionMetadata'->>'definition' LIKE '%sync_probe_fn_renamed%'
	`, functionGUID, storepb.MetaType_FUNCTION).Scan(&tornFunctions))
	require.Zero(t, tornFunctions, "history recorded a function under its old signature with the renamed definition")
	renamedGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_FUNCTION, "sync_probe_fn_renamed")
	renamedHistory := queryMetaHistorySummary(ctx, t, env, renamedGUID, storepb.MetaType_FUNCTION)
	require.Equal(t, 1, renamedHistory.Total)
	require.Equal(t, 1, renamedHistory.Open)
}

// A view dropped while the schema is being read used to leave a torn version
// (the view without its dependency columns), and a repeatable-read snapshot
// alone made the definition query fail on the dropped relation. The sync has to
// read the catalog again and record the deletion of the version it had.
//
// The test is not parallel for the same reason as the redefinition case.
func TestPostgresViewDropDuringSyncIsRetriedRealServerIntegration(t *testing.T) {
	env, _, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)

	viewGUID := waitForMetaGUIDByName(ctx, t, env, fmt.Sprintf("%s;%s", instanceID, sourceDatabase), storepb.MetaType_VIEW, "user_order_view")
	viewType := storepb.MetaType_VIEW

	// The sync reads pg_trigger after the view's columns and before the view
	// definition; dropping the view does not need a pg_trigger lock, so it lands
	// inside that window.
	lockDB, lockTx := lockPostgresCatalog(ctx, t, env, sourceDatabase, "pg_trigger")
	syncDone := startPostgresSchemaSync(ctx, env, databaseName)
	waitForStalledPostgresSchemaSync(ctx, t, lockDB, sourceDatabase, "pg_trigger")

	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `DROP VIEW public.user_order_view;`))
	require.NoError(t, lockTx.Rollback())
	awaitPostgresSchemaSync(ctx, t, syncDone)

	// The retry, or this ordinary sync when the first read finished before the
	// drop, records the deletion.
	env.SyncDatabase(ctx, t, databaseName)
	waitForMetaRegistryDeleted(ctx, t, env, viewGUID, viewType)

	history := queryMetaHistorySummary(ctx, t, env, viewGUID, viewType)
	require.Equal(t, 1, history.Total, "the dropped view keeps the one version it had")
	require.Equal(t, 1, history.Closed)
	require.Equal(t, 0, history.Open)
	var withoutDependencies int
	require.NoError(t, env.Store.GetDB().QueryRowContext(ctx, `
		SELECT count(*) FROM meta_registry_resource_history
		WHERE guid = $1 AND object_type = $2
			AND jsonb_array_length(COALESCE(metadata->'viewMetadata'->'dependencyColumns', '[]'::jsonb)) = 0
	`, viewGUID, viewType).Scan(&withoutDependencies))
	require.Zero(t, withoutDependencies, "history recorded the view without its dependency columns")
}

func TestPostgresManualSQLLineageRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)

	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `
CREATE TABLE IF NOT EXISTS public.manual_sql_summary (
  user_id INT PRIMARY KEY,
  user_name TEXT NOT NULL
);
`))
	env.SyncDatabase(ctx, t, databaseName)
	guidPrefix := fmt.Sprintf("%s;%s", instanceID, sourceDatabase)
	usersGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_TABLE, "users")
	summaryGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_TABLE, "manual_sql_summary")

	// Deliberately mixed-case and unquoted: PostgreSQL folds these to
	// public.manual_sql_summary / public.users, and the analyzer must emit the
	// folded names so the source GUID resolves to the registry.
	manual := env.CreateManualSQL(ctx, t, databaseName, "sync-active-users", &v1pb.ManualSQL{
		Title:   "Sync Active Users",
		SqlText: "INSERT INTO Public.Manual_SQL_Summary (User_ID, User_Name) SELECT ID, Name FROM Public.Users",
		Tags:    []string{"integration", "manual-sql"},
		Attributes: map[string]string{
			"owner": "integration-test",
		},
	})

	relations := env.WaitForContextLineage(ctx, t, manual.GetGuid(), v1pb.MetaType_MANUAL_SQL, func(relations []*v1pb.LineageRelation) bool {
		return hasAPILineageEdge(relations, usersGUID, "id", manual.GetGuid(), "user_id") &&
			hasAPILineageEdge(relations, usersGUID, "name", manual.GetGuid(), "user_name") &&
			hasAPILineageEdge(relations, manual.GetGuid(), "user_id", summaryGUID, "user_id") &&
			hasAPILineageEdge(relations, manual.GetGuid(), "user_name", summaryGUID, "user_name")
	})
	require.NotEmpty(t, relations)
}

func TestPostgresColumnMetadataHistoryRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	env.SyncDatabase(ctx, t, databaseName)

	guidPrefix := fmt.Sprintf("%s;%s", instanceID, sourceDatabase)
	usersGUID := waitForMetaGUIDByName(ctx, t, env, guidPrefix, storepb.MetaType_TABLE, "users")
	ageGUID := waitForMetaGUIDByName(ctx, t, env, usersGUID, storepb.MetaType_COLUMN, "age")
	columnType := storepb.MetaType_COLUMN

	original := waitForMetaRegistry(ctx, t, env, ageGUID, columnType)
	require.Empty(t, original.Metadata.GetColumnMetadata().GetComment())
	asOfBeforeCommentChange := time.Now().UTC()

	require.NoError(t, env.ExecPostgres(ctx, sourceDatabase, `COMMENT ON COLUMN public.users.age IS 'age in years';`))
	env.SyncDatabase(ctx, t, databaseName)

	updated := waitForMetaRegistry(ctx, t, env, ageGUID, columnType)
	require.Equal(t, "age in years", updated.Metadata.GetColumnMetadata().GetComment())

	historical, err := env.Store.GetMetaRegistryAsOf(ctx, &store.FindMetaRegistryResourceMessage{GUID: &ageGUID, ObjectType: &columnType}, asOfBeforeCommentChange)
	require.NoError(t, err)
	require.NotNil(t, historical)
	require.Empty(t, historical.Metadata.GetColumnMetadata().GetComment())

	history := queryMetaHistorySummary(ctx, t, env, ageGUID, columnType)
	require.Equal(t, 2, history.Total)
	require.Equal(t, 1, history.Open)
	require.Equal(t, 1, history.Closed)
}

func TestPostgresManualSQLMetadataHistoryRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, _, _, databaseName := setupPostgresServiceDatabase(t)
	env.SyncDatabase(ctx, t, databaseName)
	asOfBeforeCreate := time.Now().UTC()

	manual := env.CreateManualSQL(ctx, t, databaseName, "history-active-users", &v1pb.ManualSQL{
		Title:   "History Active Users",
		SqlText: "SELECT id, name FROM public.users",
		Tags:    []string{"integration", "history"},
	})
	manualType := storepb.MetaType_MANUAL_SQL
	current := waitForMetaRegistry(ctx, t, env, manual.GetGuid(), manualType)
	require.Equal(t, "History Active Users", current.Metadata.GetManualSqlMetadata().GetTitle())

	manualGUID := manual.GetGuid()
	beforeCreate, err := env.Store.GetMetaRegistryAsOf(ctx, &store.FindMetaRegistryResourceMessage{GUID: &manualGUID, ObjectType: &manualType}, asOfBeforeCreate)
	require.NoError(t, err)
	require.Nil(t, beforeCreate)

	asOfBeforeDelete := time.Now().UTC()
	env.DeleteManualSQL(ctx, t, manual.GetName())
	waitForMetaRegistryDeleted(ctx, t, env, manual.GetGuid(), manualType)

	historical, err := env.Store.GetMetaRegistryAsOf(ctx, &store.FindMetaRegistryResourceMessage{GUID: &manualGUID, ObjectType: &manualType}, asOfBeforeDelete)
	require.NoError(t, err)
	require.NotNil(t, historical)
	require.Equal(t, manual.GetTitle(), historical.Metadata.GetManualSqlMetadata().GetTitle())

	history := queryMetaHistorySummary(ctx, t, env, manualGUID, manualType)
	require.Equal(t, 1, history.Total)
	require.Equal(t, 0, history.Open)
	require.Equal(t, 1, history.Closed)
}

func TestPostgresSyncInstanceMarksDroppedDatabaseDeletedRealServerIntegration(t *testing.T) {
	t.Parallel()

	env := sharedPostgresServiceEnvNoReset(t)
	ctx := context.Background()

	instanceID := postgresServiceInstanceID(t)
	droppedDatabaseName := postgresServiceDropDatabaseName(t)
	instance, err := env.CreatePostgresInstance(ctx, instanceID)
	require.NoError(t, err)

	require.NoError(t, env.DropPostgresSourceDatabase(ctx, droppedDatabaseName))
	require.NoError(t, env.ExecPostgres(ctx, "postgres", fmt.Sprintf("CREATE DATABASE %s;", quotePostgresIdentifier(droppedDatabaseName))))
	require.NoError(t, env.ExecPostgres(ctx, droppedDatabaseName, `CREATE TABLE IF NOT EXISTS public.t1 (id INT PRIMARY KEY);`))

	resp := env.SyncInstance(ctx, t, instance.GetName(), false)
	require.Contains(t, resp.GetDatabases(), droppedDatabaseName)

	require.NoError(t, env.DropPostgresSourceDatabase(ctx, droppedDatabaseName))
	env.SyncInstance(ctx, t, instance.GetName(), false)

	require.Eventually(t, func() bool {
		databaseName := droppedDatabaseName
		dropped, err := env.Store.GetDatabase(ctx, &store.FindDatabaseMessage{InstanceID: &instanceID, DatabaseName: &databaseName, ShowDeleted: true})
		if err != nil || dropped == nil {
			return false
		}
		return dropped.Deleted
	}, 15*time.Second, 500*time.Millisecond)
}

// A per-database sync is an observation that the database is gone: the target
// answers "database does not exist", so the row must be hidden right away rather
// than staying visible (with a failing sync) until the next instance enumeration.
func TestPostgresPerDatabaseSyncHidesDroppedDatabaseRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, databaseName := setupPostgresServiceDatabase(t)
	env.SyncDatabase(ctx, t, databaseName)

	require.NoError(t, env.DropPostgresSourceDatabase(ctx, sourceDatabase))

	requireDroppedDatabaseHidden(ctx, t, env, instanceID, sourceDatabase, databaseName)
}

// requireDroppedDatabaseHidden drives the per-database sync of a database the target has
// dropped, and asserts the row ends up hidden without waiting for an instance
// enumeration.
//
// A queued instance-wide sync can make that observation first: the fixture's
// EnsureDatabaseVisible goes through SyncInstance, which enqueues the discovered
// database into the checker's ten-second queue, and that entry outlives the fixture's
// own direct sync. The server refuses to sync an already-hidden database rather than
// hiding it again, so NotFound from this call is the same observation arriving first —
// what the test pins is the end state.
func requireDroppedDatabaseHidden(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, instanceID, sourceDatabase, databaseName string) {
	t.Helper()

	// The shared instance's background sync can hold the connection slot this
	// request needs. That refusal says nothing about the database's visibility, so
	// wait for a slot before reading the answer.
	var syncErr error
	require.Eventually(t, func() bool {
		syncErr = env.SyncDatabaseRaw(ctx, databaseName)
		return syncErr == nil || !integrationenv.IsInstanceConnectionLimitError(syncErr)
	}, 30*time.Second, 500*time.Millisecond)
	if syncErr != nil {
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(syncErr),
			"only a database that is already hidden explains a refused sync: %v", syncErr)
	}

	row, err := env.Store.GetDatabase(ctx, &store.FindDatabaseMessage{InstanceID: &instanceID, DatabaseName: &sourceDatabase, ShowDeleted: true})
	require.NoError(t, err)
	require.NotNil(t, row)
	require.True(t, row.Deleted, "a database the target no longer has must not stay visible")
}

// A queued entry that outlives the instance sync which hid its database must not
// show the row again: only an instance enumeration decides visibility, and no
// enumeration runs inside this window.
func TestPostgresDeletedDatabaseIsNotShownByASyncRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, sourceDatabase, _ := setupPostgresServiceDatabase(t)
	instance, err := env.GetInstance(ctx, common.FormatInstance(instanceID))
	require.NoError(t, err)

	// Queue every database of the instance, then hide the row immediately: the
	// queued entry still carries Deleted=false, so the checker picks it up on its
	// next tick and syncs a database the registry says is gone.
	env.SyncInstance(ctx, t, instance.GetName(), true)
	deleted := true
	_, err = env.Store.UpdateDatabase(ctx, &store.UpdateDatabaseMessage{
		InstanceID:   instanceID,
		DatabaseName: sourceDatabase,
		Deleted:      &deleted,
	})
	require.NoError(t, err)

	require.Never(t, func() bool {
		row, err := env.Store.GetDatabase(context.Background(), &store.FindDatabaseMessage{InstanceID: &instanceID, DatabaseName: &sourceDatabase, ShowDeleted: true})
		return err == nil && row != nil && !row.Deleted
	}, 15*time.Second, 500*time.Millisecond)
}

// Two syncs of one database must not run at once: with a single outstanding
// connection allowed, both requests can only succeed if one waits for the other
// instead of opening its own.
func TestPostgresConcurrentDatabaseSyncCoalescesRealServerIntegration(t *testing.T) {
	t.Parallel()

	env, ctx, instanceID, _, databaseName := setupPostgresServiceDatabase(t)
	require.NoError(t, env.SetInstanceMaximumConnections(ctx, common.FormatInstance(instanceID), 1))

	// The periodic checker can take the instance's only connection slot for any
	// other database of it at any moment, and CreateInstance queued every
	// database the shared source server has. A burst that lands in such a window
	// fails with a capacity error from a database this test never asked about,
	// which says nothing about the gate, so retry until a burst lands on an idle
	// instance. The retry does not weaken the assertion: four callers that did
	// not coalesce would need four connections and fail every attempt.
	const (
		callers        = 4
		burstAttempts  = 20
		burstRetryWait = 500 * time.Millisecond
	)
	var errs []error
	for attempt := 1; ; attempt++ {
		start := make(chan struct{})
		errs = make([]error, callers)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() {
				<-start
				errs[i] = env.SyncDatabaseRaw(ctx, databaseName)
			})
		}
		close(start)
		wg.Wait()

		allSucceeded := true
		for _, err := range errs {
			if err != nil {
				allSucceeded = false
				break
			}
		}
		if allSucceeded || attempt >= burstAttempts {
			// On failure the count separates a contended instance - the burst
			// spent its whole budget losing the slot - from a gate that never
			// coalesced.
			t.Logf("a coalescing burst finished after %d attempt(s)", attempt)
			break
		}
		time.Sleep(burstRetryWait)
	}

	for i, err := range errs {
		require.NoErrorf(t, err, "concurrent sync %d must reuse the running sync's result", i)
	}
}

func setupPostgresServiceDatabase(t *testing.T) (*integrationenv.ServiceEnv, context.Context, string, string, string) {
	t.Helper()

	env := sharedPostgresServiceEnvNoReset(t)
	ctx := context.Background()
	instanceID := postgresServiceInstanceID(t)
	sourceDatabase := postgresServiceSourceDatabaseName(t)
	instance, err := env.CreatePostgresInstance(ctx, instanceID)
	require.NoError(t, err)
	require.NoError(t, preparePostgresSourceDatabase(ctx, env, sourceDatabase))
	t.Cleanup(func() {
		_ = env.DropPostgresSourceDatabase(context.Background(), sourceDatabase)
	})

	databaseName := common.FormatDatabase(instanceID, sourceDatabase)
	_ = env.EnsureDatabaseVisible(ctx, t, instance.GetName(), sourceDatabase)
	// Sync the fixture through the per-database call instead of leaving it to the
	// instance-wide pass. That pass is a 10 second ticker that discovers every
	// database on the shared server, and the per-instance limit of 10 connections
	// makes it drop some of them until its next tick, so waiting for this
	// database's objects races the rest of the suite.
	env.SyncDatabase(ctx, t, databaseName)
	return env, ctx, instanceID, sourceDatabase, databaseName
}

func preparePostgresSourceDatabase(ctx context.Context, env *integrationenv.ServiceEnv, sourceDatabase string) error {
	if err := env.DropPostgresSourceDatabase(ctx, sourceDatabase); err != nil {
		return err
	}
	if err := env.ExecPostgres(ctx, "postgres", fmt.Sprintf("CREATE DATABASE %s;", quotePostgresIdentifier(sourceDatabase))); err != nil {
		return err
	}

	return env.ExecPostgres(ctx, sourceDatabase, integrationenv.PostgresFixtureResetDDL)
}

func postgresServiceInstanceID(t *testing.T) string {
	t.Helper()

	const prefix = "it-pg-svc-"
	const hashWidth = 8

	base := strings.ToLower(strings.ReplaceAll(t.Name(), "/", "-"))
	maxBaseLen := 63 - len(prefix) - 1 - hashWidth
	if len(base) <= maxBaseLen {
		return prefix + base
	}

	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(base))
	trimmed := strings.TrimRight(base[:maxBaseLen], "-")
	if trimmed == "" {
		trimmed = "case"
	}

	return fmt.Sprintf("%s%s-%08x", prefix, trimmed, hasher.Sum32())
}

func postgresServiceSourceDatabaseName(t *testing.T) string {
	t.Helper()

	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(t.Name()))
	return fmt.Sprintf("it_app_%08x", hasher.Sum32())
}

func postgresServiceDropDatabaseName(t *testing.T) string {
	t.Helper()

	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(t.Name()))
	return fmt.Sprintf("it_drop_%08x", hasher.Sum32())
}

// startPostgresSchemaSync starts a schema sync of the database in the
// background. A caller that holds a catalog lock on the database first stalls
// it, so the request gets a client timeout long enough to cover the stall; a
// connection-limit refusal is contention and is retried while the database
// stays locked.
func startPostgresSchemaSync(ctx context.Context, env *integrationenv.ServiceEnv, databaseName string) <-chan error {
	done := make(chan error, 1)
	go func() {
		var err error
		for range 10 {
			err = env.SyncDatabaseRawWithTimeout(ctx, databaseName, time.Minute)
			// The instance's background pass can hold every connection slot;
			// that refusal is contention, not the sync's outcome.
			if err == nil || !integrationenv.IsInstanceConnectionLimitError(err) {
				done <- err
				return
			}
			select {
			case <-ctx.Done():
				done <- err
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
		done <- err
	}()
	return done
}

// awaitPostgresSchemaSync waits for a background sync bound to ctx.
func awaitPostgresSchemaSync(ctx context.Context, t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-ctx.Done():
		require.FailNowf(t, "schema sync did not finish", "waiting for the schema sync: %v", ctx.Err())
	}
}

// lockPostgresCatalog opens a session on the shared source database and takes
// an ACCESS EXCLUSIVE lock on one system catalog. A schema sync that reaches the
// query reading that catalog blocks until the returned transaction is rolled
// back.
func lockPostgresCatalog(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, databaseName, catalog string) (*sql.DB, *sql.Tx) {
	t.Helper()
	db, err := sql.Open("pgx", env.PostgresSourceDSN(databaseName))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	_, err = tx.ExecContext(ctx, "LOCK TABLE pg_catalog."+catalog+" IN ACCESS EXCLUSIVE MODE")
	require.NoError(t, err)
	return db, tx
}

// waitForStalledPostgresSchemaSync waits until a schema sync of the database is
// blocked behind the caller's catalog lock. queryFragment names the locked
// catalog so an unrelated wait is not mistaken for the stall.
func waitForStalledPostgresSchemaSync(ctx context.Context, t *testing.T, db *sql.DB, databaseName, queryFragment string) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int
		err := db.QueryRowContext(ctx, `
			SELECT count(*) FROM pg_stat_activity
			WHERE datname = $1 AND pid <> pg_backend_pid()
				AND wait_event_type = 'Lock'
				AND query LIKE '%' || $2 || '%'
		`, databaseName, queryFragment).Scan(&waiting)
		return err == nil && waiting > 0
	}, 30*time.Second, 10*time.Millisecond, "the schema sync never blocked on the locked catalog %q", queryFragment)
}

func quotePostgresIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func waitForMetaGUIDByName(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, guidPrefix string, metaType storepb.MetaType, name string) string {
	t.Helper()

	var (
		guid           string
		availableGUIDs []string
	)
	found := assert.Eventually(t, func() bool {
		availableGUIDs = availableGUIDs[:0]
		resources, err := env.Store.ListMetaRegistry(ctx, &store.FindMetaRegistryResourceMessage{
			GUIDPrefix: &guidPrefix,
			ObjectType: &metaType,
		})
		if err != nil {
			return false
		}
		for _, resource := range resources {
			availableGUIDs = append(availableGUIDs, resource.GUID)
			if strings.HasSuffix(resource.GUID, ";"+name) {
				guid = resource.GUID
				return true
			}
		}
		return false
	}, 15*time.Second, 500*time.Millisecond)
	require.Truef(t, found, "meta not found for prefix=%s type=%s name=%s available=%v", guidPrefix, metaType.String(), name, availableGUIDs)
	return guid
}

func waitForLineageVersion(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, guid string, metaType storepb.MetaType) *store.ColumnLineageVersion {
	t.Helper()

	var version *store.ColumnLineageVersion
	require.Eventually(t, func() bool {
		var err error
		version, err = env.Store.GetColumnLineageVersion(ctx, guid, metaType)
		if err != nil {
			return false
		}
		return version != nil
	}, 20*time.Second, 500*time.Millisecond, "lineage version not found for guid=%s metaType=%s", guid, metaType.String())
	return version
}

func waitForMetaRegistry(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, guid string, metaType storepb.MetaType) *store.MetaRegistryResource {
	t.Helper()

	var meta *store.MetaRegistryResource
	require.Eventually(t, func() bool {
		var err error
		meta, err = env.Store.GetMetaRegistry(ctx, &store.FindMetaRegistryResourceMessage{GUID: &guid, ObjectType: &metaType})
		if err != nil {
			return false
		}
		return meta != nil
	}, 20*time.Second, 500*time.Millisecond, "meta registry not found for guid=%s metaType=%s", guid, metaType.String())
	return meta
}

func waitForMetaRegistryDeleted(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, guid string, metaType storepb.MetaType) {
	t.Helper()

	require.Eventually(t, func() bool {
		meta, err := env.Store.GetMetaRegistry(ctx, &store.FindMetaRegistryResourceMessage{GUID: &guid, ObjectType: &metaType})
		if err != nil {
			return false
		}
		return meta == nil
	}, 20*time.Second, 500*time.Millisecond, "meta registry still exists for guid=%s metaType=%s", guid, metaType.String())
}

type metaHistorySummary struct {
	Total  int
	Open   int
	Closed int
}

func queryMetaHistorySummary(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, guid string, metaType storepb.MetaType) metaHistorySummary {
	t.Helper()

	var summary metaHistorySummary
	err := env.Store.GetDB().QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COUNT(*) FILTER (WHERE valid_to IS NULL),
			COUNT(*) FILTER (WHERE valid_to IS NOT NULL)
		FROM meta_registry_resource_history
		WHERE guid = $1 AND object_type = $2
	`, guid, metaType).Scan(&summary.Total, &summary.Open, &summary.Closed)
	require.NoError(t, err)
	return summary
}
