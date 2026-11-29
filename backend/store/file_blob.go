package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// fileBlobStorePostgres is the filestore backend name whose bytes live in
// file_blob. It is also the name quality_agent_file.blob_store carries for such a
// row, which is what ties the two together for the orphan sweep.
const fileBlobStorePostgres = "pg"

const fileBlobPutQuery = `INSERT INTO file_blob (key, data) VALUES ($1, $2)
	ON CONFLICT (key) DO UPDATE SET data = EXCLUDED.data`

// PutFileBlob stores one byte object, replacing any bytes already under key. The
// row's created_at is left alone: it records when the key first appeared, which is
// what the orphan sweep ages against.
func (s *Store) PutFileBlob(ctx context.Context, key string, data []byte) error {
	if key == "" {
		return common.Errorf(common.Invalid, "a blob key is required")
	}
	if data == nil {
		// The column is NOT NULL; an empty file stores an empty bytea.
		data = []byte{}
	}
	if _, err := s.GetDB().ExecContext(ctx, fileBlobPutQuery, key, data); err != nil {
		return errors.Wrap(err, "failed to store the file blob")
	}
	return nil
}

const fileBlobGetQuery = `SELECT data FROM file_blob WHERE key = $1`

// GetFileBlob returns the bytes under key. A missing key is NotFound: the metadata
// row normally outlives the bytes only on a broken deployment, and the download
// handler answers the caller without revealing which half is missing.
func (s *Store) GetFileBlob(ctx context.Context, key string) ([]byte, error) {
	if key == "" {
		return nil, common.Errorf(common.Invalid, "a blob key is required")
	}
	var data []byte
	if err := s.GetDB().QueryRowContext(ctx, fileBlobGetQuery, key).Scan(&data); err != nil {
		return nil, fileBlobReadError(err)
	}
	return data, nil
}

func fileBlobReadError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return common.Errorf(common.NotFound, "the file blob does not exist")
	}
	return errors.Wrap(err, "failed to read the file blob")
}

// DeleteFileBlob removes the bytes under key. A missing key converges: the
// reclaimer deletes the blob before the metadata row and retries whole batches, so
// an already-gone blob must not pin its row forever.
func (s *Store) DeleteFileBlob(ctx context.Context, key string) error {
	if key == "" {
		return common.Errorf(common.Invalid, "a blob key is required")
	}
	if _, err := s.GetDB().ExecContext(ctx, `DELETE FROM file_blob WHERE key = $1`, key); err != nil {
		return errors.Wrap(err, "failed to delete the file blob")
	}
	return nil
}

// deleteOrphanFileBlobsQuery reclaims bytes whose metadata row is gone. The sweep is
// the PostgreSQL backend's own safety net: deleting an agent or session cascades the
// metadata row but not file_blob, which deliberately knows nothing about domain
// tables. A blob a live quality_agent_file row still names is never selected.
const deleteOrphanFileBlobsQuery = `DELETE FROM file_blob b
	WHERE b.created_at < $1
		AND NOT EXISTS (
			SELECT 1 FROM quality_agent_file f
			WHERE f.blob_store = $2 AND f.blob_key = b.key)`

func deleteOrphanFileBlobsArgs(olderThan time.Time) []any {
	return []any{olderThan.UTC(), fileBlobStorePostgres}
}

// DeleteOrphanFileBlobs removes the unreferenced blobs older than the cutoff: bytes
// left behind after their quality_agent_file row was deleted by a cascade or a
// direct DELETE. The normal upload path cannot produce one, because the metadata row
// is written first.
func (s *Store) DeleteOrphanFileBlobs(ctx context.Context, olderThan time.Time) (int64, error) {
	result, err := s.GetDB().ExecContext(ctx, deleteOrphanFileBlobsQuery, deleteOrphanFileBlobsArgs(olderThan)...)
	if err != nil {
		return 0, errors.Wrap(err, "failed to delete the orphan file blobs")
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, errors.Wrap(err, "failed to count the deleted orphan file blobs")
	}
	return deleted, nil
}
