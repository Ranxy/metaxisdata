package filestore

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// fakeBlobQueries is a hand-written BlobQueries over a map. With no error field
// set it behaves like PostgreSQL: a missing key surfaces as sql.ErrNoRows from
// both GetFileBlob and DeleteFileBlob.
type fakeBlobQueries struct {
	blobs     map[string][]byte
	getErr    error
	deleteErr error
}

func newFakeBlobQueries() *fakeBlobQueries {
	return &fakeBlobQueries{blobs: map[string][]byte{}}
}

func (f *fakeBlobQueries) PutFileBlob(_ context.Context, key string, data []byte) error {
	f.blobs[key] = data
	return nil
}

func (f *fakeBlobQueries) GetFileBlob(_ context.Context, key string) ([]byte, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	data, ok := f.blobs[key]
	if !ok {
		return nil, sql.ErrNoRows
	}
	return data, nil
}

func (f *fakeBlobQueries) DeleteFileBlob(_ context.Context, key string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if _, ok := f.blobs[key]; !ok {
		return sql.ErrNoRows
	}
	delete(f.blobs, key)
	return nil
}

func TestPostgresRoundTripsPutGetDelete(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	backend := NewPostgres(newFakeBlobQueries())

	require.NoError(t, backend.Put(ctx, "blob-1", []byte("hello")))
	data, err := backend.Get(ctx, "blob-1")
	require.NoError(t, err)
	require.Equal(t, []byte("hello"), data)

	require.NoError(t, backend.Delete(ctx, "blob-1"))
	_, err = backend.Get(ctx, "blob-1")
	require.Equal(t, common.NotFound, common.ErrorCode(err))
}

// Put replaces the bytes already stored under the key; a blob is one row, never
// an append log.
func TestPostgresPutReplacesAnyExistingValue(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	backend := NewPostgres(newFakeBlobQueries())

	require.NoError(t, backend.Put(ctx, "blob-1", []byte("old")))
	require.NoError(t, backend.Put(ctx, "blob-1", []byte("new")))

	data, err := backend.Get(ctx, "blob-1")
	require.NoError(t, err)
	require.Equal(t, []byte("new"), data)
}

// A missing blob is NotFound whichever way the store reports absence: a raw
// sql.ErrNoRows or an application NotFound. The download handler distinguishes
// this from a storage failure.
func TestPostgresGetMapsAMissingBlobToNotFound(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		fake *fakeBlobQueries
	}{
		{name: "store returns sql.ErrNoRows", fake: newFakeBlobQueries()},
		{name: "store returns a NotFound error", fake: &fakeBlobQueries{
			blobs:  map[string][]byte{},
			getErr: common.Errorf(common.NotFound, "blob is gone"),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			backend := NewPostgres(tc.fake)
			_, err := backend.Get(context.Background(), "blob-1")
			require.Error(t, err)
			require.Equal(t, common.NotFound, common.ErrorCode(err))
		})
	}
}

// A storage failure is not a missing blob: reporting NotFound would make the API
// claim the file does not exist while the database is down.
func TestPostgresGetKeepsABackendFailure(t *testing.T) {
	t.Parallel()

	fake := &fakeBlobQueries{blobs: map[string][]byte{}, getErr: errors.New("connection reset")}
	backend := NewPostgres(fake)

	_, err := backend.Get(context.Background(), "blob-1")
	require.Error(t, err)
	require.Equal(t, common.Internal, common.ErrorCode(err))
}

// The orphan reclaimer deletes before it drops the metadata row, so a second
// Delete for the same key runs routinely and must not fail the batch.
func TestPostgresDeleteMissingKeyIsNotAnError(t *testing.T) {
	t.Parallel()

	backend := NewPostgres(newFakeBlobQueries())

	require.NoError(t, backend.Delete(context.Background(), "never-stored"))
}

// A real delete failure must reach the reclaimer, which then skips the row
// instead of deleting metadata whose bytes are still there.
func TestPostgresDeleteKeepsABackendFailure(t *testing.T) {
	t.Parallel()

	fake := &fakeBlobQueries{blobs: map[string][]byte{}, deleteErr: errors.New("connection reset")}
	backend := NewPostgres(fake)

	err := backend.Delete(context.Background(), "blob-1")
	require.Error(t, err)
	require.Equal(t, common.Internal, common.ErrorCode(err))
}
