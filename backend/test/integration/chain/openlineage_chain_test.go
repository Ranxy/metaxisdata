//go:build integration

package chain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/plugin/openlineage"
	"github.com/Ranxy/metaxisdata/backend/store"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

// chainColumns is the column set every hop of the chain carries. Using the same
// names on both sides means a lost or renamed column shows up as a missing edge
// rather than as a mapping difference the producers are allowed to state.
var chainColumns = []string{"id", "amount", "customer_name"}

// TestCrossEngineOpenLineageChainRealServerIntegration drives one lineage chain
// that crosses three engines: a producer-reported edge from MySQL into
// PostgreSQL, an analyzer edge from the PostgreSQL table into a view on the same
// engine, and a second producer-reported edge from the view into SQL Server.
//
// It is the scenario that checks the whole ingestion path across an engine
// boundary. Each dataset namespace has to resolve to the instance whose data
// source answers that host and port, the resolved GUID has to equal the GUID the
// schema sync wrote, and the stored edges have to close into one graph. A
// mismatch on any of them shows up as an external dataset, as a second node with
// the same object name, or as a GUID with an empty database segment - which is
// what the exact node and edge sets below fail on.
func TestCrossEngineOpenLineageChainRealServerIntegration(t *testing.T) {
	const (
		jobNamespace       = "integration-chain"
		jobMySQLToPostgres = "chain-mysql-to-postgres"
		jobPostgresToMSSQL = "chain-postgres-to-mssql"
		jobArchiveCheck    = "chain-archive-check"
	)

	ctx := context.Background()
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("chain integration server logs:\n%s", metadataEnv.ServerLogs())
		}
	})

	mysqlSource := integrationenv.StartEngineSource(t, storepb.Engine_MYSQL)
	postgresSource := integrationenv.StartEngineSource(t, storepb.Engine_POSTGRES)
	mssqlSource := integrationenv.StartEngineSource(t, storepb.Engine_MSSQL)
	logLoopbackCoverage(t, mysqlSource, postgresSource, mssqlSource)

	mysqlInstanceID := chainInstanceID(t, "mysql")
	postgresInstanceID := chainInstanceID(t, "postgres")
	mssqlInstanceID := chainInstanceID(t, "mssql")
	mysqlDatabase := chainDatabaseName(t, "mysql")
	postgresDatabase := chainDatabaseName(t, "postgres")
	mssqlDatabase := chainDatabaseName(t, "mssql")

	prepareChainSource(ctx, t, mysqlSource, mysqlDatabase,
		"CREATE TABLE orders (id INT PRIMARY KEY, amount DECIMAL(10,2) NOT NULL, customer_name VARCHAR(64) NOT NULL)",
	)
	prepareChainSource(ctx, t, postgresSource, postgresDatabase,
		"CREATE TABLE public.orders_archive (id INT PRIMARY KEY, amount NUMERIC(10,2) NOT NULL, customer_name TEXT NOT NULL)",
		"CREATE VIEW public.orders_archive_view AS SELECT id, amount, customer_name FROM public.orders_archive",
	)
	prepareChainSource(ctx, t, mssqlSource, mssqlDatabase,
		"CREATE TABLE dbo.orders_ledger (id INT PRIMARY KEY, amount DECIMAL(10,2) NOT NULL, customer_name NVARCHAR(64) NOT NULL)",
	)

	mysqlInstance := createChainInstance(ctx, t, mysqlInstanceID, storepb.Engine_MYSQL, mysqlSource, mysqlDatabase)
	postgresInstance := createChainInstance(ctx, t, postgresInstanceID, storepb.Engine_POSTGRES, postgresSource, postgresDatabase)
	mssqlInstance := createChainInstance(ctx, t, mssqlInstanceID, storepb.Engine_MSSQL, mssqlSource, mssqlDatabase)

	syncChainDatabase(ctx, t, mysqlInstance, mysqlInstanceID, mysqlDatabase)
	syncChainDatabase(ctx, t, postgresInstance, postgresInstanceID, postgresDatabase)
	syncChainDatabase(ctx, t, mssqlInstance, mssqlInstanceID, mssqlDatabase)

	mysqlOrdersGUID := common.BuildMetaGUID(mysqlInstanceID, mysqlDatabase, "", "orders")
	postgresArchiveGUID := common.BuildMetaGUID(postgresInstanceID, postgresDatabase, "public", "orders_archive")
	postgresViewGUID := common.BuildMetaGUID(postgresInstanceID, postgresDatabase, "public", "orders_archive_view")
	mssqlLedgerGUID := common.BuildMetaGUID(mssqlInstanceID, mssqlDatabase, "dbo", "orders_ledger")
	jobMySQLToPostgresGUID := openlineage.BuildOpenLineageTaskGUID(jobNamespace, jobMySQLToPostgres, "UNSPECIFIED")
	jobPostgresToMSSQLGUID := openlineage.BuildOpenLineageTaskGUID(jobNamespace, jobPostgresToMSSQL, "UNSPECIFIED")
	jobArchiveCheckGUID := openlineage.BuildOpenLineageTaskGUID(jobNamespace, jobArchiveCheck, "UNSPECIFIED")

	waitForRegistryEntry(ctx, t, mysqlOrdersGUID, storepb.MetaType_TABLE)
	waitForRegistryEntry(ctx, t, postgresArchiveGUID, storepb.MetaType_TABLE)
	waitForRegistryEntry(ctx, t, postgresViewGUID, storepb.MetaType_VIEW)
	waitForRegistryEntry(ctx, t, mssqlLedgerGUID, storepb.MetaType_TABLE)

	// The PostgreSQL hop is the analyzer's: syncing the view has to resolve its
	// column names before the graph can close through it.
	metadataEnv.WaitForContextLineage(ctx, t, postgresViewGUID, v1pb.MetaType_VIEW, func(relations []*v1pb.LineageRelation) bool {
		for _, relation := range relations {
			if relation.GetSourceGuid() == postgresArchiveGUID && relation.GetTargetGuid() == postgresViewGUID {
				return true
			}
		}
		return false
	})

	key, _, err := metadataEnv.Store.CreateOpenLineageAPIKey(ctx, "integration-chain", "integration-test", "")
	require.NoError(t, err)

	mysqlOrders := chainDataset{namespace: mysqlNamespace(mysqlSource, mysqlDatabase), name: mysqlDatabase + ".orders"}
	postgresArchive := chainDataset{namespace: postgresNamespace(postgresSource, postgresDatabase), name: postgresDatabase + ".public.orders_archive"}
	postgresView := chainDataset{namespace: postgresNamespace(postgresSource, postgresDatabase), name: postgresDatabase + ".public.orders_archive_view"}
	mssqlLedger := chainDataset{namespace: mssqlNamespace(mssqlSource), name: mssqlDatabase + ".dbo.orders_ledger"}

	eventTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	postOpenLineageBatch(ctx, t, key,
		buildRunEvent(jobNamespace, jobMySQLToPostgres, "run-mysql-to-postgres", eventTime,
			[]chainDataset{mysqlOrders}, postgresArchive, chainColumns),
		buildRunEvent(jobNamespace, jobPostgresToMSSQL, "run-postgres-to-mssql", eventTime.Add(time.Minute),
			[]chainDataset{postgresView}, mssqlLedger, chainColumns),
		// A check reads two datasets without producing one. Its job edges are
		// job lineage, not data lineage, so it must not enter the graph, counts
		// or relation lists below; reading orders as well as the archive also
		// proves it cannot bridge the graph through its second input.
		buildCheckRunEvent(jobNamespace, jobArchiveCheck, "run-archive-check", eventTime.Add(2*time.Minute),
			[]chainDataset{postgresArchive, mysqlOrders}),
	)

	waitForIngestedEdges(ctx, t, postgresArchiveGUID, len(chainColumns))
	waitForIngestedEdges(ctx, t, mssqlLedgerGUID, len(chainColumns))
	checkEdges := waitForTaskLineageEdges(ctx, t, jobArchiveCheckGUID, 2)
	checkInputs := make(map[string]struct{}, len(checkEdges))
	for _, checkEdge := range checkEdges {
		require.Equal(t, jobArchiveCheckGUID, checkEdge.TargetGUID)
		checkInputs[checkEdge.SourceGUID] = struct{}{}
	}
	require.Contains(t, checkInputs, postgresArchiveGUID)
	require.Contains(t, checkInputs, mysqlOrdersGUID)
	requireTaskJobEdges(ctx, t, jobMySQLToPostgresGUID, mysqlOrdersGUID, storepb.MetaType_TABLE, postgresArchiveGUID, storepb.MetaType_TABLE)
	requireTaskJobEdges(ctx, t, jobPostgresToMSSQLGUID, postgresViewGUID, storepb.MetaType_VIEW, mssqlLedgerGUID, storepb.MetaType_TABLE)

	graph := metadataEnv.GetLineageGraph(ctx, t, mysqlOrdersGUID, v1pb.MetaType_TABLE, v1pb.LineageType_TARGET, 3)
	require.False(t, graph.GetTruncated(), "the chain is six objects, far below the graph ceilings")

	type expectedNode struct {
		metaType v1pb.MetaType
		distance int32
	}
	expectedNodes := map[string]expectedNode{
		mysqlOrdersGUID:        {metaType: v1pb.MetaType_TABLE, distance: 0},
		postgresArchiveGUID:    {metaType: v1pb.MetaType_TABLE, distance: 1},
		jobMySQLToPostgresGUID: {metaType: v1pb.MetaType_OPENLINEAGE, distance: 1},
		postgresViewGUID:       {metaType: v1pb.MetaType_VIEW, distance: 2},
		mssqlLedgerGUID:        {metaType: v1pb.MetaType_TABLE, distance: 3},
		jobPostgresToMSSQLGUID: {metaType: v1pb.MetaType_OPENLINEAGE, distance: 3},
	}
	require.Len(t, graph.GetNodes(), len(expectedNodes), "the graph must be exactly the chain")
	for _, node := range graph.GetNodes() {
		expected, ok := expectedNodes[node.GetGuid()]
		require.Truef(t, ok, "unexpected node %q: a dataset resolved to a different object than the synced one", node.GetGuid())
		require.Equalf(t, expected.metaType, node.GetMetaType(), "node %q has the wrong object type", node.GetGuid())
		require.Equalf(t, expected.distance, node.GetDistance(), "node %q is at the wrong distance", node.GetGuid())
	}

	type edgeKey struct {
		sourceGUID   string
		sourceColumn string
		targetGUID   string
		targetColumn string
	}
	expectedEdges := make(map[edgeKey]struct{}, len(chainColumns)*3)
	for _, column := range chainColumns {
		expectedEdges[edgeKey{mysqlOrdersGUID, column, postgresArchiveGUID, column}] = struct{}{}
		expectedEdges[edgeKey{postgresArchiveGUID, column, postgresViewGUID, column}] = struct{}{}
		expectedEdges[edgeKey{postgresViewGUID, column, mssqlLedgerGUID, column}] = struct{}{}
	}
	// Jobs are transparent for depth: a job shows its inputs and outputs even at
	// the depth frontier, so the second job reaches its ledger at its own level
	// instead of looking like a terminal node.
	expectedEdges[edgeKey{mysqlOrdersGUID, "", jobMySQLToPostgresGUID, ""}] = struct{}{}
	expectedEdges[edgeKey{jobMySQLToPostgresGUID, "", postgresArchiveGUID, ""}] = struct{}{}
	expectedEdges[edgeKey{postgresViewGUID, "", jobPostgresToMSSQLGUID, ""}] = struct{}{}
	expectedEdges[edgeKey{jobPostgresToMSSQLGUID, "", mssqlLedgerGUID, ""}] = struct{}{}
	actualEdges := make(map[edgeKey]struct{}, len(graph.GetEdges()))
	for _, edge := range graph.GetEdges() {
		key := edgeKey{edge.GetSourceGuid(), edge.GetSourceColumn(), edge.GetTargetGuid(), edge.GetTargetColumn()}
		_, expected := expectedEdges[key]
		require.Truef(t, expected, "unexpected edge %s.%s -> %s.%s",
			edge.GetSourceGuid(), edge.GetSourceColumn(), edge.GetTargetGuid(), edge.GetTargetColumn())
		actualEdges[key] = struct{}{}
	}
	require.Len(t, actualEdges, len(expectedEdges), "every hop must carry every column")

	require.Empty(t, graph.GetExternalDatasets(), "every dataset of the chain must resolve to a registered object")

	archiveLineage := metadataEnv.GetLineage(ctx, t, postgresArchiveGUID, v1pb.MetaType_TABLE, v1pb.LineageType_LINEAGE_TYPE_UNSPECIFIED)
	for _, relation := range archiveLineage.GetRelationsTarget() {
		require.NotEqual(t, jobArchiveCheckGUID, relation.GetTargetGuid(), "a read-only check must not be a data-lineage relation")
	}
	counts := metadataEnv.GetLineageCounts(ctx, t, []string{postgresArchiveGUID, jobArchiveCheckGUID})
	require.Equal(t, int32(1), counts[0].GetDownstreamCount(), "the archive's only data-lineage downstream is the view; the check is hidden")
	require.Equal(t, int32(2), counts[1].GetUpstreamCount(), "a check's own graph still counts the datasets it reads")

	version, err := metadataEnv.Store.GetColumnLineageVersion(ctx, postgresViewGUID, storepb.MetaType_VIEW)
	require.NoError(t, err)
	require.NotNil(t, version)
	require.Nil(t, version.ErrorMessage, "the analyzer must not fail on the chain's view")

	// Both runs were ingested, and both carried the lineage the graph is built
	// from; a task counter of zero would mean the graph came from somewhere else.
	for _, jobName := range []string{jobMySQLToPostgres, jobPostgresToMSSQL} {
		namespace, name, jobType := jobNamespace, jobName, "UNSPECIFIED"
		task, err := metadataEnv.Store.GetOpenLineageTask(ctx, &store.FindOpenLineageTaskMessage{
			JobNamespace: &namespace,
			JobName:      &name,
			JobType:      &jobType,
		})
		require.NoError(t, err)
		require.NotNil(t, task)
		require.Equal(t, int32(1), task.RunCount, "job %q run count", jobName)
		require.Equal(t, int32(1), task.LineageRunCount, "job %q lineage run count", jobName)
	}
}

// chainDataset is one OpenLineage dataset address on either side of a hop.
type chainDataset struct {
	namespace string
	name      string
}

// prepareChainSource creates the scenario's database on one source and applies
// its fixture. A rerun against a shared external service must not inherit the
// previous process's database, so it is dropped first.
func prepareChainSource(
	ctx context.Context,
	t *testing.T,
	source integrationenv.EngineSource,
	database string,
	statements ...string,
) {
	t.Helper()

	require.NoError(t, source.DropDatabase(ctx, database))
	require.NoError(t, source.CreateDatabase(ctx, database))
	t.Cleanup(func() {
		_ = source.DropDatabase(context.Background(), database)
	})
	require.NoError(t, source.ExecStatements(ctx, database, statements...))
}

// createChainInstance registers one instance whose ADMIN data source points at
// the scenario's database on the source it was given.
func createChainInstance(
	ctx context.Context,
	t *testing.T,
	instanceID string,
	engine storepb.Engine,
	source integrationenv.EngineSource,
	database string,
) *v1pb.Instance {
	t.Helper()

	source.Database = database
	instance, err := metadataEnv.CreateEngineInstance(
		ctx,
		instanceID,
		v1pb.Engine(engine),
		integrationenv.EngineDataSource(instanceID, source, v1pb.DataSourceType_ADMIN),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = metadataEnv.DeleteInstance(context.Background(), instance.GetName())
	})
	return instance
}

// syncChainDatabase makes the scenario's database visible on its instance and
// syncs it, so the registry holds the GUIDs the ingested events resolve to.
func syncChainDatabase(ctx context.Context, t *testing.T, instance *v1pb.Instance, instanceID, database string) {
	t.Helper()

	metadataEnv.EnsureDatabaseVisible(ctx, t, instance.GetName(), database)
	metadataEnv.SyncDatabase(ctx, t, common.FormatDatabase(instanceID, database))
}

func waitForRegistryEntry(ctx context.Context, t *testing.T, guid string, metaType storepb.MetaType) {
	t.Helper()

	var entry *store.MetaRegistryResource
	require.Eventually(t, func() bool {
		var err error
		entry, err = metadataEnv.Store.GetMetaRegistry(ctx, &store.FindMetaRegistryResourceMessage{GUID: &guid, ObjectType: &metaType})
		return err == nil && entry != nil
	}, 20*time.Second, 500*time.Millisecond, "registry entry not found for guid=%s metaType=%s", guid, metaType.String())
}

// waitForIngestedEdges waits until an ingested run has contributed its edges to
// the graph. Ingested edges carry the run's meta GUID, so the target object's
// context read cannot see them; the read is by target GUID so a facet that was
// silently ignored fails with the count instead of a graph-shaped mystery. Job
// edges also target the dataset, so only the column edges are counted here; the
// graph assertions below cover the job nodes those edges add.
func waitForIngestedEdges(ctx context.Context, t *testing.T, targetGUID string, want int) {
	t.Helper()

	var edges []*store.ColumnLineage
	require.Eventually(t, func() bool {
		all, err := metadataEnv.Store.ListColumnLineage(ctx, &store.FindColumnLineageMessage{TargetGUID: &targetGUID})
		if err != nil {
			return false
		}
		edges = edges[:0]
		for _, edge := range all {
			if edge.SourceColumn != "" || edge.TargetColumn != "" {
				edges = append(edges, edge)
			}
		}
		return len(edges) >= want
	}, 30*time.Second, 500*time.Millisecond, "ingested edges did not reach %d for target=%s", want, targetGUID)
	require.Len(t, edges, want, "target %s has unexpected ingested edges", targetGUID)
}

func waitForTaskLineageEdges(ctx context.Context, t *testing.T, taskGUID string, want int) []*store.ColumnLineage {
	t.Helper()

	metaType := storepb.MetaType_OPENLINEAGE
	var edges []*store.ColumnLineage
	require.Eventually(t, func() bool {
		all, err := metadataEnv.Store.ListColumnLineage(ctx, &store.FindColumnLineageMessage{
			MetaGUID: &taskGUID,
			MetaType: &metaType,
		})
		if err != nil {
			return false
		}
		edges = all
		return len(all) >= want
	}, 30*time.Second, 500*time.Millisecond, "task %s did not materialize %d job edges", taskGUID, want)
	require.Len(t, edges, want, "task %s has unexpected job edges", taskGUID)
	return edges
}

// requireTaskJobEdges asserts that an ingested run materialized its job's
// dataset edges at ingestion, under the task GUID the graph reads. The graph
// assertions cover the resulting nodes; this checks the stored rows themselves.
func requireTaskJobEdges(
	ctx context.Context,
	t *testing.T,
	taskGUID, inputGUID string,
	inputType storepb.MetaType,
	outputGUID string,
	outputType storepb.MetaType,
) {
	t.Helper()

	metaType := storepb.MetaType_OPENLINEAGE
	edges, err := metadataEnv.Store.ListColumnLineage(ctx, &store.FindColumnLineageMessage{
		MetaGUID: &taskGUID,
		MetaType: &metaType,
	})
	require.NoError(t, err)
	require.Len(t, edges, 2, "task %s should store its input and output job edges", taskGUID)

	for _, edge := range edges {
		require.Empty(t, edge.SourceColumn)
		require.Empty(t, edge.TargetColumn)
		if edge.TargetGUID == taskGUID {
			require.Equal(t, inputGUID, edge.SourceGUID)
			require.Equal(t, inputType, edge.SourceType)
			require.Equal(t, storepb.MetaType_OPENLINEAGE, edge.TargetType)
			continue
		}
		require.Equal(t, taskGUID, edge.SourceGUID, "an edge that does not end at the task must start at it")
		require.Equal(t, storepb.MetaType_OPENLINEAGE, edge.SourceType)
		require.Equal(t, outputGUID, edge.TargetGUID)
		require.Equal(t, outputType, edge.TargetType)
	}
}

func postOpenLineageBatch(ctx context.Context, t *testing.T, key string, events ...map[string]any) {
	t.Helper()

	body, err := json.Marshal(events)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, metadataEnv.BaseURL+"/api/v1/lineage/batch", bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() {
		_ = resp.Body.Close()
	}()
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

// buildRunEvent builds one COMPLETE run that states an identity column mapping
// from every input to every output column, the shape a batch ETL producer
// reports when it copies a table.
func buildRunEvent(
	jobNamespace, jobName, runID string,
	at time.Time,
	inputs []chainDataset,
	output chainDataset,
	columns []string,
) map[string]any {
	fields := make(map[string]any, len(columns))
	for _, column := range columns {
		inputFields := make([]map[string]any, 0, len(inputs))
		for _, input := range inputs {
			inputFields = append(inputFields, map[string]any{
				"namespace": input.namespace,
				"name":      input.name,
				"field":     column,
			})
		}
		fields[column] = map[string]any{"inputFields": inputFields}
	}

	inputDatasets := make([]map[string]any, 0, len(inputs))
	for _, input := range inputs {
		inputDatasets = append(inputDatasets, map[string]any{
			"namespace": input.namespace,
			"name":      input.name,
		})
	}

	return map[string]any{
		"eventType": "COMPLETE",
		"eventTime": at.Format(time.RFC3339Nano),
		"run":       map[string]any{"runId": runID},
		"job":       map[string]any{"namespace": jobNamespace, "name": jobName},
		"producer":  "integration-chain",
		"inputs":    inputDatasets,
		"outputs": []map[string]any{{
			"namespace": output.namespace,
			"name":      output.name,
			"facets": map[string]any{
				"columnLineage": map[string]any{"fields": fields},
			},
		}},
	}
}

// buildCheckRunEvent is a COMPLETE run with inputs but no outputs, the shape a
// dbt test or any read-only check reports.
func buildCheckRunEvent(
	jobNamespace, jobName, runID string,
	at time.Time,
	inputs []chainDataset,
) map[string]any {
	inputDatasets := make([]map[string]any, 0, len(inputs))
	for _, input := range inputs {
		inputDatasets = append(inputDatasets, map[string]any{
			"namespace": input.namespace,
			"name":      input.name,
		})
	}

	return map[string]any{
		"eventType": "COMPLETE",
		"eventTime": at.Format(time.RFC3339Nano),
		"run":       map[string]any{"runId": runID},
		"job":       map[string]any{"namespace": jobNamespace, "name": jobName},
		"producer":  "integration-chain",
		"inputs":    inputDatasets,
	}
}

func mysqlNamespace(source integrationenv.EngineSource, database string) string {
	return fmt.Sprintf("mysql://%s:%s/%s", namespaceHost(source.Host), source.Port, database)
}

func postgresNamespace(source integrationenv.EngineSource, database string) string {
	return fmt.Sprintf("postgres://%s:%s/%s", namespaceHost(source.Host), source.Port, database)
}

func mssqlNamespace(source integrationenv.EngineSource) string {
	return fmt.Sprintf("mssql://%s:%s", namespaceHost(source.Host), source.Port)
}

// logLoopbackCoverage records whether this run exercised the resolver's loopback
// folding. A remote Docker host or a non-loopback external service leaves the
// namespace and the data source with the same spelling, so the chain still passes
// without proving that normalization.
func logLoopbackCoverage(t *testing.T, sources ...integrationenv.EngineSource) {
	t.Helper()

	for _, source := range sources {
		switch source.Host {
		case "127.0.0.1", "localhost", "::1":
			return
		}
	}
	t.Log("source hosts are not loopback: the resolver's host folding was not exercised")
}

// namespaceHost spells a loopback source with the other loopback name, the way
// producer JDBC URLs and manually registered data sources routinely disagree.
// The resolver has to fold localhost and 127.0.0.1 onto one server, or every
// dataset of the chain falls through to an external dataset.
func namespaceHost(host string) string {
	switch host {
	case "127.0.0.1":
		return "localhost"
	case "localhost":
		return "127.0.0.1"
	default:
		return host
	}
}

func chainInstanceID(t *testing.T, engine string) string {
	t.Helper()

	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(t.Name() + ":" + engine))
	return fmt.Sprintf("it-chain-%s-%08x", engine, hasher.Sum32())
}

func chainDatabaseName(t *testing.T, engine string) string {
	t.Helper()

	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(t.Name() + ":" + engine))
	return fmt.Sprintf("it_chain_%s_%08x", engine, hasher.Sum32())
}
