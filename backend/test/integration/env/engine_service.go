package env

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/Ranxy/metaxisdata/backend/common"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
)

// CreateEngineInstance creates one instance for the engine an engine
// conformance scenario is about. The caller owns its data sources, because the
// data-quality scenarios need a READ_ONLY source beside the ADMIN one.
func (e *ServiceEnv) CreateEngineInstance(
	ctx context.Context,
	instanceID string,
	engine v1pb.Engine,
	dataSources ...*v1pb.DataSource,
) (*v1pb.Instance, error) {
	resp, err := e.instanceClient.CreateInstance(ctx, authorizedRequest(e.token, &v1pb.CreateInstanceRequest{
		InstanceId: instanceID,
		Instance: &v1pb.Instance{
			Title:        instanceID,
			Engine:       engine,
			Environment:  common.FormatEnvironment("test"),
			Activation:   true,
			SyncInterval: durationpb.New(time.Minute),
			DataSources:  dataSources,
		},
	}))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

// GetMetadata reads one object through the public metadata API.
func (e *ServiceEnv) GetMetadata(ctx context.Context, t *testing.T, guid string, metaType v1pb.MetaType) *v1pb.StoredMetadata {
	t.Helper()

	resp, err := e.databaseClient.GetMetadata(ctx, authorizedRequest(e.token, &v1pb.GetMetadataRequest{
		Guid:     guid,
		MetaType: metaType,
	}))
	require.NoError(t, err)
	return resp.Msg.GetMetadata()
}

// GetSchemaString returns the DDL the server reports for one object.
func (e *ServiceEnv) GetSchemaString(ctx context.Context, t *testing.T, guid string, metaType v1pb.MetaType) string {
	t.Helper()

	resp, err := e.databaseClient.GetSchemaString(ctx, authorizedRequest(e.token, &v1pb.GetSchemaStringRequest{
		Guid:     guid,
		MetaType: metaType,
	}))
	require.NoError(t, err)
	return resp.Msg.GetSchema()
}

// GetLineageGraph returns the multi-hop lineage around one object through the
// public API. A depth of 0 uses the server's default.
func (e *ServiceEnv) GetLineageGraph(
	ctx context.Context,
	t *testing.T,
	guid string,
	metaType v1pb.MetaType,
	lineageType v1pb.LineageType,
	depth int32,
) *v1pb.GetLineageGraphResponse {
	t.Helper()

	resp, err := e.lineageClient.GetLineageGraph(ctx, authorizedRequest(e.token, &v1pb.GetLineageGraphRequest{
		Guid:        guid,
		MetaType:    metaType,
		LineageType: lineageType,
		Depth:       depth,
	}))
	require.NoError(t, err)
	return resp.Msg
}

// GetLineage returns the one-hop relations of one object through the public API.
func (e *ServiceEnv) GetLineage(
	ctx context.Context,
	t *testing.T,
	guid string,
	metaType v1pb.MetaType,
	lineageType v1pb.LineageType,
) *v1pb.GetLineageResponse {
	t.Helper()

	resp, err := e.lineageClient.GetLineage(ctx, authorizedRequest(e.token, &v1pb.GetLineageRequest{
		Guid:        guid,
		MetaType:    metaType,
		LineageType: lineageType,
	}))
	require.NoError(t, err)
	return resp.Msg
}

// GetLineageCounts returns the graph-degree aggregate for guids through the
// public API.
func (e *ServiceEnv) GetLineageCounts(
	ctx context.Context,
	t *testing.T,
	guids []string,
) []*v1pb.LineageCount {
	t.Helper()

	resp, err := e.lineageClient.GetLineageCounts(ctx, authorizedRequest(e.token, &v1pb.GetLineageCountsRequest{
		Guids: guids,
	}))
	require.NoError(t, err)
	return resp.Msg.GetCounts()
}
