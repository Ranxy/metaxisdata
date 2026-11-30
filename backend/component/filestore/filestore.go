// Package filestore moves file bytes between the server and a storage backend.
//
// The interface is deliberately narrow: it only puts, gets and deletes opaque
// byte strings. Everything a person sees or an authorization check reads — the
// file's display name, content type, size, hash, owner, delivery state and
// retention — lives on the metadata row in the store layer, not here. That
// split is what lets a second backend (object storage, for example) be added by
// registering one more Store: the API, proto and data model stay unchanged, and
// each metadata row keeps naming the backend its own bytes live in.
package filestore

import (
	"context"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// BackendPostgres is the registered name of the PostgreSQL backend. A
// quality_agent_file row stores it in blob_store; the uploader, the download
// handler and the reclaimer all spell the name through this constant, so the row
// value and the registry key cannot drift apart.
const BackendPostgres = "pg"

// Store moves bytes; it knows nothing about files, agents or messages.
type Store interface {
	// Put stores data under key, replacing any existing value.
	Put(ctx context.Context, key string, data []byte) error
	// Get returns the bytes under key. A missing key is an error.
	Get(ctx context.Context, key string) ([]byte, error)
	// Delete removes key; deleting a missing key is not an error.
	Delete(ctx context.Context, key string) error
}

// Registry resolves the backend a metadata row names, so a deployment can store
// rows of different vintages on different backends.
type Registry struct {
	backends map[string]Store
}

// NewRegistry returns a Registry over the named backends: the key is the value
// a metadata row stores in its backend column.
func NewRegistry(backends map[string]Store) *Registry {
	return &Registry{backends: backends}
}

// For returns the backend registered under name. An unknown name is an internal
// error rather than a user-facing NotFound: the name is written by this server
// from its own configuration, so it can only be unknown after a wiring bug or a
// bad row, and the API maps it to Internal.
func (r *Registry) For(name string) (Store, error) {
	backend, ok := r.backends[name]
	if !ok {
		return nil, common.Errorf(common.Internal, "no file storage backend registered for %q", name)
	}
	return backend, nil
}
