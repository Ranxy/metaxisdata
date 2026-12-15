package openlineage

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// fakeResolutionStore answers the resolver from memory and counts the lookups it
// was asked for. A page resolves thousands of datasets and the lookups behind one
// namespace are queries, so "how many lookups did one resolution pass cost" is the
// invariant these tests pin.
type fakeResolutionStore struct {
	mappings      map[string]*store.NamespaceMappingMessage
	instances     []*store.InstanceMessage
	instancesByID map[string]*store.InstanceMessage

	mappingCalls      int
	instanceCalls     int
	instanceListCalls int
	externalCalls     int
}

func (f *fakeResolutionStore) GetNamespaceMapping(_ context.Context, find *store.FindNamespaceMappingMessage) (*store.NamespaceMappingMessage, error) {
	f.mappingCalls++
	if find.Namespace == nil {
		return nil, nil
	}
	return f.mappings[*find.Namespace], nil
}

func (f *fakeResolutionStore) GetInstance(_ context.Context, find *store.FindInstanceMessage) (*store.InstanceMessage, error) {
	f.instanceCalls++
	if find.ResourceID == nil {
		return nil, nil
	}
	return f.instancesByID[*find.ResourceID], nil
}

func (f *fakeResolutionStore) ListInstances(_ context.Context, _ *store.FindInstanceMessage) ([]*store.InstanceMessage, error) {
	f.instanceListCalls++
	return f.instances, nil
}

func (f *fakeResolutionStore) GetOrCreateExternalDataset(context.Context, string, string, string) (*store.ExternalDatasetMessage, error) {
	f.externalCalls++
	return &store.ExternalDatasetMessage{}, nil
}

func fakeInstance(engine storepb.Engine, resourceID, host, port, database string) *store.InstanceMessage {
	return &store.InstanceMessage{
		ResourceID: resourceID,
		Metadata: &storepb.Instance{
			Engine:      engine,
			DataSources: []*storepb.DataSource{{Host: host, Port: port, Database: database}},
		},
	}
}

// One request resolves every dataset of a page, and the datasets of a page share a
// handful of namespaces: the mapping and the instance list are looked up once per
// namespace, not once per dataset. Without this a page of 5000 rows issued 5000
// queries before it could render.
func TestResolveDatasetPreviewLooksUpOneNamespaceOnce(t *testing.T) {
	t.Parallel()

	instance := fakeInstance(storepb.Engine_POSTGRES, "inst-a", "warehouse", "5432", "app")
	fake := &fakeResolutionStore{
		mappings: map[string]*store.NamespaceMappingMessage{
			"postgres://warehouse:5432/app": {ID: 1, Namespace: "postgres://warehouse:5432/app", InstanceResourceID: "inst-a"},
		},
		instancesByID: map[string]*store.InstanceMessage{"inst-a": instance},
	}
	resolver := NewRequestScopedResolver(fake)

	for index := range 200 {
		datasetName := fmt.Sprintf("public.table_%03d", index)
		resolved, err := resolver.ResolveDatasetPreview(context.Background(), "postgres://warehouse:5432/app", datasetName)
		require.NoError(t, err)
		require.True(t, resolved.Internal)
		require.Equal(t, buildGUID("inst-a", storepb.Engine_POSTGRES, "app", datasetName), resolved.GUID)
	}

	require.Equal(t, 1, fake.mappingCalls, "one namespace costs one mapping lookup")
	require.Equal(t, 1, fake.instanceCalls, "and one instance lookup")
	require.Zero(t, fake.instanceListCalls, "a mapped namespace never lists the instances")

	// A second namespace is a second lookup; the memo is per namespace, not global.
	resolved, err := resolver.ResolveDatasetPreview(context.Background(), "postgres://other:5432/app", "public.table_001")
	require.NoError(t, err)
	require.False(t, resolved.Internal, "a namespace no instance answers stays external")
	require.Equal(t, 2, fake.mappingCalls)
}

// A namespace that names no instance is matched by the host and port it carries,
// and the instance list behind that match is looked up once for the whole page.
func TestResolveDatasetPreviewMatchesInstancesOncePerRequest(t *testing.T) {
	t.Parallel()

	fake := &fakeResolutionStore{
		instances: []*store.InstanceMessage{
			fakeInstance(storepb.Engine_POSTGRES, "inst-b", "warehouse", "5432", "app"),
		},
	}
	resolver := NewRequestScopedResolver(fake)

	for index := range 50 {
		resolved, err := resolver.ResolveDatasetPreview(context.Background(), "postgres://warehouse:5432/app", fmt.Sprintf("public.table_%02d", index))
		require.NoError(t, err)
		require.True(t, resolved.Internal)
	}

	require.Equal(t, 1, fake.mappingCalls)
	require.Equal(t, 1, fake.instanceListCalls)
}

// Ingestion resolves datasets over hours with one resolver, so its answers must
// not be memoized: a namespace mapping or an instance registered in between has to
// take effect on the next event.
func TestResolverOutsideARequestMemoizesNothing(t *testing.T) {
	t.Parallel()

	instance := fakeInstance(storepb.Engine_POSTGRES, "inst-a", "warehouse", "5432", "app")
	fake := &fakeResolutionStore{
		mappings:      map[string]*store.NamespaceMappingMessage{},
		instancesByID: map[string]*store.InstanceMessage{"inst-a": instance},
		instances:     []*store.InstanceMessage{instance},
	}
	resolver := NewResolver(fake, nil)

	for range 3 {
		_, err := resolver.ResolveDatasetPreview(context.Background(), "postgres://warehouse:5432/app", "public.orders")
		require.NoError(t, err)
	}

	// A memoized lookup would have answered the three resolutions with one query;
	// the lookup is repeated so a mapping or instance registered in between is
	// visible to the next event.
	require.Greater(t, fake.mappingCalls, 3, "ingestion must re-read the namespace per resolution")
	require.GreaterOrEqual(t, fake.instanceListCalls, 3)
}

// ClickHouse runs the native protocol on 9000 and HTTP on 8123 (TLS native 9440,
// HTTPS 8443). A producer may report the port the instance was not registered with —
// DataX's ClickHouse reader and writer only speak HTTP — and that namespace still names
// the same ClickHouse instance. The equivalence applies only to a ClickHouse instance
// named by a ClickHouse namespace, so another engine's port or another engine's
// namespace is not reinterpreted through ClickHouse's pairs, and two instances stay
// distinct when their host or their non-paired port differs.
func TestClickHousePortEquivalenceResolvesTheSameInstance(t *testing.T) {
	t.Parallel()

	clickhouse := func(instanceID, host, port string) *store.InstanceMessage {
		return fakeInstance(storepb.Engine_CLICKHOUSE, instanceID, host, port, "")
	}

	tests := []struct {
		name         string
		instances    []*store.InstanceMessage
		namespace    string
		dataset      string
		wantGUID     string
		wantInternal bool
	}{
		{
			name:         "instance on native 9000 matches an HTTP 8123 namespace",
			instances:    []*store.InstanceMessage{clickhouse("clickhouse-dev-1", "127.0.0.1", "9000")},
			namespace:    "clickhouse://127.0.0.1:8123/e2e_ods",
			dataset:      "e2e_ods.dwd_order_fact",
			wantGUID:     "clickhouse-dev-1;e2e_ods;;dwd_order_fact",
			wantInternal: true,
		},
		{
			name:         "instance on HTTP 8123 matches a native 9000 namespace",
			instances:    []*store.InstanceMessage{clickhouse("clickhouse-dev-1", "127.0.0.1", "8123")},
			namespace:    "clickhouse://127.0.0.1:9000/e2e_ods",
			dataset:      "e2e_ods.dwd_order_fact",
			wantGUID:     "clickhouse-dev-1;e2e_ods;;dwd_order_fact",
			wantInternal: true,
		},
		{
			name:         "TLS native 9440 matches HTTPS 8443",
			instances:    []*store.InstanceMessage{clickhouse("clickhouse-tls", "ch.internal", "9440")},
			namespace:    "clickhouse://ch.internal:8443/e2e_ods",
			dataset:      "e2e_ods.dwd_order_fact",
			wantGUID:     "clickhouse-tls;e2e_ods;;dwd_order_fact",
			wantInternal: true,
		},
		{
			name:         "HTTPS 8443 matches TLS native 9440",
			instances:    []*store.InstanceMessage{clickhouse("clickhouse-tls", "ch.internal", "8443")},
			namespace:    "clickhouse://ch.internal:9440/e2e_ods",
			dataset:      "e2e_ods.dwd_order_fact",
			wantGUID:     "clickhouse-tls;e2e_ods;;dwd_order_fact",
			wantInternal: true,
		},
		{
			name:         "a loopback alias still folds with the port equivalence",
			instances:    []*store.InstanceMessage{clickhouse("clickhouse-dev-1", "localhost", "9000")},
			namespace:    "clickhouse://127.0.0.1:8123/e2e_ods",
			dataset:      "e2e_ods.dwd_order_fact",
			wantGUID:     "clickhouse-dev-1;e2e_ods;;dwd_order_fact",
			wantInternal: true,
		},
		{
			name:         "a postgres instance on 8123 is not matched through 9000",
			instances:    []*store.InstanceMessage{fakeInstance(storepb.Engine_POSTGRES, "pg-on-8123", "127.0.0.1", "8123", "app")},
			namespace:    "clickhouse://127.0.0.1:9000/e2e_ods",
			dataset:      "e2e_ods.public.orders",
			wantGUID:     FormatExternalGUID("clickhouse://127.0.0.1:9000/e2e_ods", "e2e_ods.public.orders"),
			wantInternal: false,
		},
		{
			name:         "a postgres instance on 9000 is not matched through 8123",
			instances:    []*store.InstanceMessage{fakeInstance(storepb.Engine_POSTGRES, "pg-on-9000", "127.0.0.1", "9000", "app")},
			namespace:    "clickhouse://127.0.0.1:8123/e2e_ods",
			dataset:      "e2e_ods.public.orders",
			wantGUID:     FormatExternalGUID("clickhouse://127.0.0.1:8123/e2e_ods", "e2e_ods.public.orders"),
			wantInternal: false,
		},
		{
			name:         "a non-clickhouse namespace does not match through the pairs",
			instances:    []*store.InstanceMessage{clickhouse("clickhouse-dev-1", "127.0.0.1", "9000")},
			namespace:    "mysql://127.0.0.1:8123/e2e_ods",
			dataset:      "e2e_ods.dwd_order_fact",
			wantGUID:     FormatExternalGUID("mysql://127.0.0.1:8123/e2e_ods", "e2e_ods.dwd_order_fact"),
			wantInternal: false,
		},
		{
			name: "two clickhouse instances on different hosts are not conflated",
			instances: []*store.InstanceMessage{
				clickhouse("ch-a", "10.0.0.1", "9000"),
				clickhouse("ch-b", "10.0.0.2", "9000"),
			},
			namespace:    "clickhouse://10.0.0.2:8123/e2e_ods",
			dataset:      "e2e_ods.dwd_order_fact",
			wantGUID:     "ch-b;e2e_ods;;dwd_order_fact",
			wantInternal: true,
		},
		{
			name: "two clickhouse instances on non-paired ports are not conflated",
			instances: []*store.InstanceMessage{
				clickhouse("ch-a", "127.0.0.1", "9000"),
				clickhouse("ch-b", "127.0.0.1", "9001"),
			},
			namespace:    "clickhouse://127.0.0.1:8123/e2e_ods",
			dataset:      "e2e_ods.dwd_order_fact",
			wantGUID:     "ch-a;e2e_ods;;dwd_order_fact",
			wantInternal: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resolver := NewResolver(&fakeResolutionStore{instances: tc.instances}, nil)
			resolved, err := resolver.ResolveDatasetPreview(context.Background(), tc.namespace, tc.dataset)
			require.NoError(t, err)
			require.Equal(t, tc.wantInternal, resolved.Internal)
			require.Equal(t, tc.wantGUID, resolved.GUID)
		})
	}
}
