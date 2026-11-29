//go:build integration

package engine

import (
	"context"
	"fmt"
	"hash/fnv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

// OceanBase has a driver but deliberately no analyzer. The skip is a stored
// result, not a missing row and not an analysis with another engine's grammar:
// the version carries the reason and no edge is written. No OceanBase container
// is involved because an analysis reads the object's text and the registry, not
// the instance's connection.
func TestOceanBaseLineageIsSkippedRealServerIntegration(t *testing.T) {
	ctx := context.Background()
	instanceID := boundaryInstanceID(t)
	database := boundaryDatabaseName(t)

	instance, err := metadataEnv.CreateEngineInstance(
		ctx,
		instanceID,
		v1pb.Engine_OCEANBASE,
		integrationenv.EngineDataSource(instanceID, integrationenv.EngineSource{
			Engine: storepb.Engine_OCEANBASE,
			Host:   "127.0.0.1",
			Port:   "1",
			User:   "root",
		}, v1pb.DataSourceType_ADMIN),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = metadataEnv.DeleteInstance(context.Background(), instance.GetName())
	})

	_, err = metadataEnv.Store.CreateDatabaseDefault(ctx, &store.DatabaseMessage{
		InstanceID:   instanceID,
		DatabaseName: database,
	})
	require.NoError(t, err)

	manual := metadataEnv.CreateManualSQL(ctx, t, common.FormatDatabase(instanceID, database), "oceanbase-skip", &v1pb.ManualSQL{
		Title:   "OceanBase has no analyzer",
		SqlText: "SELECT id FROM users",
	})
	t.Cleanup(func() {
		metadataEnv.DeleteManualSQL(context.Background(), t, manual.GetName())
	})

	metaType := storepb.MetaType_MANUAL_SQL
	manualGUID := manual.GetGuid()
	var version *store.ColumnLineageVersion
	require.Eventually(t, func() bool {
		var err error
		version, err = metadataEnv.Store.GetColumnLineageVersion(ctx, manualGUID, metaType)
		return err == nil && version != nil && version.ErrorMessage != nil && *version.ErrorMessage != ""
	}, 30*time.Second, time.Second, "the OceanBase skip must be recorded on the version")

	require.Contains(t, *version.ErrorMessage, "no lineage analyzer")
	lineages, err := metadataEnv.Store.ListColumnLineage(ctx, &store.FindColumnLineageMessage{
		MetaGUID: &manualGUID,
		MetaType: &metaType,
	})
	require.NoError(t, err)
	require.Empty(t, lineages, "an engine without an analyzer must not produce guessed edges")
}

func boundaryInstanceID(t *testing.T) string {
	t.Helper()

	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(t.Name()))
	return fmt.Sprintf("it-engine-oceanbase-%08x", hasher.Sum32())
}

func boundaryDatabaseName(t *testing.T) string {
	t.Helper()

	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(t.Name()))
	return fmt.Sprintf("it_app_%08x", hasher.Sum32())
}
