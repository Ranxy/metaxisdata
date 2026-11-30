package filestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// BlobQueries is the slice of the PostgreSQL store the backend needs. Keeping it
// an interface here means this package never imports backend/store: the store
// implements it, and tests implement it without PostgreSQL. GetFileBlob must
// report a missing key as an error, not as a nil value.
type BlobQueries interface {
	PutFileBlob(ctx context.Context, key string, data []byte) error
	GetFileBlob(ctx context.Context, key string) ([]byte, error)
	DeleteFileBlob(ctx context.Context, key string) error
}

// postgres keeps every blob in one file_blob row, keyed by the opaque string the
// metadata row owns.
type postgres struct {
	blobs BlobQueries
}

// NewPostgres returns the PostgreSQL backend: one file_blob row per key.
func NewPostgres(blobs BlobQueries) Store {
	return &postgres{blobs: blobs}
}

func (p *postgres) Put(ctx context.Context, key string, data []byte) error {
	if err := p.blobs.PutFileBlob(ctx, key, data); err != nil {
		return fmt.Errorf("put file blob %q: %w", key, err)
	}
	return nil
}

func (p *postgres) Get(ctx context.Context, key string) ([]byte, error) {
	data, err := p.blobs.GetFileBlob(ctx, key)
	if err != nil {
		if isMissingBlob(err) {
			return nil, common.Errorf(common.NotFound, "file blob %q is not stored", key)
		}
		return nil, fmt.Errorf("get file blob %q: %w", key, err)
	}
	return data, nil
}

// Delete converges when the key is already gone. The orphan reclaimer deletes the
// blob before the metadata row and retries whole batches, so a missing blob must
// not pin the row forever.
func (p *postgres) Delete(ctx context.Context, key string) error {
	if err := p.blobs.DeleteFileBlob(ctx, key); err != nil && !isMissingBlob(err) {
		return fmt.Errorf("delete file blob %q: %w", key, err)
	}
	return nil
}

// isMissingBlob reports whether err is the store's "no such row" signal. The
// store layer may hand back either a raw sql.ErrNoRows or an application
// NotFound error, and both mean the same thing to this adapter.
func isMissingBlob(err error) bool {
	return errors.Is(err, sql.ErrNoRows) || common.ErrorCode(err) == common.NotFound
}
