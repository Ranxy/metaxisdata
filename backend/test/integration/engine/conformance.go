//go:build integration

package engine

import (
	"context"
	"fmt"
	"hash/fnv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

// engineFixture is the per-dialect half of the conformance scenario: the DDL
// that creates the shared users/orders/user_order_view contract, and the schema
// segment the engine addresses objects with.
type engineFixture struct {
	Engine storepb.Engine
	Schema string
	Setup  func(context.Context, *testing.T, integrationenv.EngineSource, string)
	// NoLineageAnalyzer says the engine ships without a lineage analyzer. The
	// scenario then asserts the skip the runner records — a version row carrying
	// the reason and no edges — instead of the view's column edges. A future
	// analyzer deletes the flag and the scenario asserts the edges like every
	// other engine.
	NoLineageAnalyzer bool

	instanceID string
	database   string
}

func (f *engineFixture) guidPrefix() string {
	return f.instanceID + ";" + f.database
}

func (f *engineFixture) guid(name string) string {
	return fmt.Sprintf("%s;%s;%s;%s", f.instanceID, f.database, f.Schema, name)
}

// engineRun is what one conformance scenario leaves behind for the
// engine-specific assertions: the instance, the source, and the registry GUIDs
// the common fixture registered.
type engineRun struct {
	ctx        context.Context
	env        *integrationenv.ServiceEnv
	source     integrationenv.EngineSource
	fixture    engineFixture
	usersGUID  string
	ordersGUID string
	viewGUID   string
}

func (r *engineRun) fullDatabaseName() string {
	return common.FormatDatabase(r.fixture.instanceID, r.fixture.database)
}

// runEngineConformance drives the one scenario every engine must pass: the
// fixture is created on the real source, synced through the real server, and
// its view must carry the same three column edges regardless of dialect.
func runEngineConformance(t *testing.T, source integrationenv.EngineSource, fixture engineFixture) *engineRun {
	t.Helper()
	require.NotNil(t, fixture.Setup, "an engine fixture needs a setup function")
	require.Equal(t, source.Engine, fixture.Engine, "the fixture and the source must name the same engine")

	ctx := context.Background()
	fixture.instanceID = engineInstanceID(t, source.Engine)
	fixture.database = engineDatabaseName(t)

	// External-service mode shares one long-lived engine, so a run killed before
	// its cleanup can leave this derived database behind. Dropping it first keeps
	// a rerun independent of the previous process.
	_ = source.DropDatabase(ctx, fixture.database)
	require.NoError(t, source.CreateDatabase(ctx, fixture.database))
	t.Cleanup(func() {
		_ = source.DropDatabase(context.Background(), fixture.database)
	})
	fixture.Setup(ctx, t, source, fixture.database)

	instance, err := metadataEnv.CreateEngineInstance(
		ctx,
		fixture.instanceID,
		v1pb.Engine(fixture.Engine),
		integrationenv.EngineDataSource(fixture.instanceID, source, v1pb.DataSourceType_ADMIN),
		integrationenv.EngineDataSource(fixture.instanceID, source, v1pb.DataSourceType_READ_ONLY),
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

	metadataEnv.EnsureDatabaseVisible(ctx, t, instance.GetName(), fixture.database)
	metadataEnv.SyncDatabase(ctx, t, common.FormatDatabase(fixture.instanceID, fixture.database))

	usersGUID := waitForMetaGUID(ctx, t, fixture.guidPrefix(), storepb.MetaType_TABLE, "users")
	ordersGUID := waitForMetaGUID(ctx, t, fixture.guidPrefix(), storepb.MetaType_TABLE, "orders")
	viewGUID := waitForMetaGUID(ctx, t, fixture.guidPrefix(), storepb.MetaType_VIEW, "user_order_view")
	require.Equal(t, fixture.guid("users"), usersGUID)
	require.Equal(t, fixture.guid("orders"), ordersGUID)
	require.Equal(t, fixture.guid("user_order_view"), viewGUID)

	users := metadataEnv.GetMetadata(ctx, t, usersGUID, v1pb.MetaType_TABLE).GetTableMetadata()
	require.Equal(t, []string{"id", "name", "age"}, columnNames(users.GetColumns()))

	view := metadataEnv.GetMetadata(ctx, t, viewGUID, v1pb.MetaType_VIEW).GetViewMetadata()
	require.Equal(t, []string{"user_id", "user_name", "order_amount"}, columnNames(view.GetColumns()))

	ddl := metadataEnv.GetSchemaString(ctx, t, usersGUID, v1pb.MetaType_TABLE)
	require.Contains(t, ddl, "CREATE TABLE")
	require.Contains(t, ddl, "users")

	viewDDL := metadataEnv.GetSchemaString(ctx, t, viewGUID, v1pb.MetaType_VIEW)
	require.Contains(t, viewDDL, "VIEW")
	require.Contains(t, viewDDL, "user_order_view")

	version := waitForLineageVersion(ctx, t, viewGUID)
	if fixture.NoLineageAnalyzer {
		require.NotNil(t, version.ErrorMessage, "an engine without an analyzer must record why analysis was skipped")
		require.Contains(t, *version.ErrorMessage, "no lineage analyzer")
		viewType := storepb.MetaType_VIEW
		edges, err := metadataEnv.Store.ListColumnLineage(ctx, &store.FindColumnLineageMessage{
			MetaGUID: &viewGUID,
			MetaType: &viewType,
		})
		require.NoError(t, err)
		require.Empty(t, edges, "an engine without an analyzer must not produce guessed edges")
	} else {
		require.Nil(t, version.ErrorMessage, "unexpected lineage analysis error: %v", version.ErrorMessage)

		relations := metadataEnv.WaitForContextLineage(ctx, t, viewGUID, v1pb.MetaType_VIEW, func(relations []*v1pb.LineageRelation) bool {
			return hasAPILineageEdge(relations, usersGUID, "id", viewGUID, "user_id") &&
				hasAPILineageEdge(relations, usersGUID, "name", viewGUID, "user_name") &&
				hasAPILineageEdge(relations, ordersGUID, "amount", viewGUID, "order_amount")
		})
		require.NotEmpty(t, relations)
	}

	return &engineRun{
		ctx:        ctx,
		env:        metadataEnv,
		source:     source,
		fixture:    fixture,
		usersGUID:  usersGUID,
		ordersGUID: ordersGUID,
		viewGUID:   viewGUID,
	}
}

func engineInstanceID(t *testing.T, engine storepb.Engine) string {
	t.Helper()

	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(t.Name()))
	return fmt.Sprintf("it-engine-%s-%08x", strings.ToLower(engine.String()), hasher.Sum32())
}

func engineDatabaseName(t *testing.T) string {
	t.Helper()

	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(t.Name()))
	return fmt.Sprintf("it_app_%08x", hasher.Sum32())
}

func waitForMetaGUID(ctx context.Context, t *testing.T, guidPrefix string, metaType storepb.MetaType, name string) string {
	t.Helper()

	var (
		guid           string
		availableGUIDs []string
	)
	found := assert.Eventually(t, func() bool {
		availableGUIDs = availableGUIDs[:0]
		resources, err := metadataEnv.Store.ListMetaRegistry(ctx, &store.FindMetaRegistryResourceMessage{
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
	}, 20*time.Second, 500*time.Millisecond)
	require.Truef(t, found, "meta not found for prefix=%s type=%s name=%s available=%v", guidPrefix, metaType.String(), name, availableGUIDs)
	return guid
}

func waitForLineageVersion(ctx context.Context, t *testing.T, guid string) *store.ColumnLineageVersion {
	t.Helper()

	var version *store.ColumnLineageVersion
	require.Eventually(t, func() bool {
		var err error
		version, err = metadataEnv.Store.GetColumnLineageVersion(ctx, guid, storepb.MetaType_VIEW)
		if err != nil {
			return false
		}
		return version != nil
	}, 20*time.Second, 500*time.Millisecond, "lineage version not found for guid=%s", guid)
	return version
}

func hasAPILineageEdge(relations []*v1pb.LineageRelation, sourceGUID, sourceColumn, targetGUID, targetColumn string) bool {
	for _, relation := range relations {
		if relation.GetSourceGuid() == sourceGUID && relation.GetSourceColumn() == sourceColumn &&
			relation.GetTargetGuid() == targetGUID && relation.GetTargetColumn() == targetColumn {
			return true
		}
	}
	return false
}

func columnNames(columns []*v1pb.ColumnMetadata) []string {
	names := make([]string, 0, len(columns))
	for _, column := range columns {
		names = append(names, column.GetName())
	}
	return names
}
