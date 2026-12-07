package store

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClampMaxOpenConns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		maxConns      int
		reservedConns int
		want          int
	}{
		{name: "capped", maxConns: 300, reservedConns: 3, want: maxOpenConnsCap},
		{name: "budget", maxConns: 20, reservedConns: 5, want: 15},
		{name: "fully reserved", maxConns: 5, reservedConns: 5, want: 1},
		{name: "over reserved", maxConns: 3, reservedConns: 10, want: 1},
		{name: "bogus zero", maxConns: 0, reservedConns: 0, want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// 0 would be interpreted by database/sql as "unlimited".
			require.Equal(t, tt.want, clampMaxOpenConns(tt.maxConns, tt.reservedConns))
		})
	}
}

// Every reader that builds a WHERE clause from its filter dereferences it. A
// nil filter used to panic deep inside the builder; one explicit policy keeps
// the failure a caller error instead of a crash.
func TestListReadersRejectANilFilter(t *testing.T) {
	t.Parallel()

	stores := &Store{}
	ctx := context.Background()

	tests := []struct {
		name string
		call func() error
	}{
		{name: "column lineage", call: func() error { _, err := stores.ListColumnLineage(ctx, nil); return err }},
		{name: "OpenLineage run", call: func() error { _, err := stores.ListOpenLineageRun(ctx, nil); return err }},
		{name: "OpenLineage task", call: func() error { _, err := stores.ListOpenLineageTask(ctx, nil); return err }},
		{name: "external dataset", call: func() error { _, err := stores.ListExternalDataset(ctx, nil); return err }},
		{name: "namespace mapping", call: func() error { _, err := stores.ListNamespaceMapping(ctx, nil); return err }},
		{name: "LLM profile", call: func() error { _, err := stores.ListLLMProfiles(ctx, nil); return err }},
		{name: "instance", call: func() error { _, err := stores.GetInstance(ctx, nil); return err }},
		{name: "user", call: func() error { _, err := stores.ListUsers(ctx, nil); return err }},
		{name: "group", call: func() error { _, err := stores.ListGroups(ctx, nil); return err }},
		{name: "policy", call: func() error { _, err := stores.GetPolicy(ctx, nil); return err }},
		{name: "role", call: func() error { _, err := stores.ListRoles(ctx, nil); return err }},
		{name: "database", call: func() error { _, err := stores.GetDatabase(ctx, nil); return err }},
		{name: "sub-level meta registry", call: func() error { _, err := stores.ListSublevelMetaRegistryResource(ctx, nil); return err }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Error(t, tc.call())
		})
	}
}
