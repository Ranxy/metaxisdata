package filestore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// memoryStore is the in-memory Store the Registry tests register.
type memoryStore struct {
	data map[string][]byte
}

func newMemoryStore() *memoryStore {
	return &memoryStore{data: map[string][]byte{}}
}

func (m *memoryStore) Put(_ context.Context, key string, data []byte) error {
	m.data[key] = data
	return nil
}

func (m *memoryStore) Get(_ context.Context, key string) ([]byte, error) {
	data, ok := m.data[key]
	if !ok {
		return nil, common.Errorf(common.NotFound, "key %q not found", key)
	}
	return data, nil
}

func (m *memoryStore) Delete(_ context.Context, key string) error {
	delete(m.data, key)
	return nil
}

// For resolves each name to the exact backend registered under it, so a metadata
// row's backend column routes to the right bytes.
func TestRegistryForReturnsTheNamedBackend(t *testing.T) {
	t.Parallel()

	pg, s3 := newMemoryStore(), newMemoryStore()
	registry := NewRegistry(map[string]Store{"pg": pg, "s3": s3})

	for _, tc := range []struct {
		name   string
		before *memoryStore
	}{
		{name: "pg", before: pg},
		{name: "s3", before: s3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			backend, err := registry.For(tc.name)
			require.NoError(t, err)
			require.Same(t, tc.before, backend)
		})
	}
}

// An unregistered name is a wiring bug, not a user error: the registry reports
// Internal so the API does not answer NotFound.
func TestRegistryForRejectsAnUnknownBackend(t *testing.T) {
	t.Parallel()

	registry := NewRegistry(map[string]Store{"pg": newMemoryStore()})

	backend, err := registry.For("s3")
	require.Nil(t, backend)
	require.Error(t, err)
	require.Equal(t, common.Internal, common.ErrorCode(err))
}
