package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
)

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
//
// The anti-join is bounded by the rows created before the grace window and by the
// number of live files (it runs once per maintenance pass); it is not paginated.
const deleteOrphanFileBlobsQuery = `DELETE FROM file_blob b
	WHERE b.created_at < $1
		AND NOT EXISTS (
			SELECT 1 FROM quality_agent_file f
			WHERE f.blob_store = $2 AND f.blob_key = b.key)
		AND NOT EXISTS (
			SELECT 1 FROM report r
			WHERE r.blob_store = $2 AND r.blob_key = b.key)`

func deleteOrphanFileBlobsArgs(olderThan time.Time, backend string) []any {
	return []any{olderThan.UTC(), backend}
}

// DeleteOrphanFileBlobs removes the unreferenced blobs of one filestore backend
// older than the cutoff: bytes left behind after their quality_agent_file row was
// deleted. The normal upload path cannot produce one, because the metadata row is
// written first, and the reclaimer deletes the row before the bytes; this sweep is
// what converges a crash between those two steps (and a cascade that removes a row).
// backend is the registry name the rows of that backend carry (filestore.BackendPostgres
// today); the caller passes it so the row value has one source of truth.
func (s *Store) DeleteOrphanFileBlobs(ctx context.Context, olderThan time.Time, backend string) (int64, error) {
	if backend == "" {
		return 0, common.Errorf(common.Invalid, "a blob backend name is required")
	}
	result, err := s.GetDB().ExecContext(ctx, deleteOrphanFileBlobsQuery, deleteOrphanFileBlobsArgs(olderThan, backend)...)
	if err != nil {
		return 0, errors.Wrap(err, "failed to delete the orphan file blobs")
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, errors.Wrap(err, "failed to count the deleted orphan file blobs")
	}
	return deleted, nil
}
