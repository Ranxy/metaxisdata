package store

import (
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/common"
)

// A missing blob is NotFound at the store boundary: the download handler answers the
// caller from that code instead of leaking that an id exists without bytes.
func TestGetFileBlobMapsAMissingKeyToNotFound(t *testing.T) {
	t.Parallel()

	err := fileBlobReadError(sql.ErrNoRows)
	require.Equal(t, common.NotFound, common.ErrorCode(err))

	err = fileBlobReadError(sql.ErrConnDone)
	require.Equal(t, common.Internal, common.ErrorCode(err))
}

// Putting the same key again replaces the bytes (a retried upload rewrites the same
// object); it must not trip the primary key.
func TestPutFileBlobReplacesTheExistingBytes(t *testing.T) {
	t.Parallel()

	require.Contains(t, fileBlobPutQuery, "ON CONFLICT (key) DO UPDATE SET data = EXCLUDED.data")
}

// The orphan sweep is the only pass that deletes bytes behind the metadata's back:
// it must age the row and must never select a key a live file row still names,
// including the blob_store half of the pair.
func TestDeleteOrphanFileBlobsExcludesReferencedKeys(t *testing.T) {
	t.Parallel()

	require.Contains(t, deleteOrphanFileBlobsQuery, "b.created_at < $1")
	require.Contains(t, deleteOrphanFileBlobsQuery, "NOT EXISTS")
	require.Contains(t, deleteOrphanFileBlobsQuery, "f.blob_store = $2 AND f.blob_key = b.key")
	require.Contains(t, deleteOrphanFileBlobsQuery, "r.blob_store = $2 AND r.blob_key = b.key")

	cutoff := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	args := deleteOrphanFileBlobsArgs(cutoff, "pg")
	require.Len(t, args, 2)
	require.Equal(t, cutoff, args[0])
	require.Equal(t, "pg", args[1], "the sweep only reclaims the PostgreSQL backend's own keys")
}
