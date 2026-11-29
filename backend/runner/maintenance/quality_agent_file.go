package maintenance

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// qualityAgentPendingGrace is how long an upload may sit PENDING before it is
	// reclaimed as aborted. The upload tool marks its row READY before returning, so
	// only a crash or a database failure leaves one behind.
	qualityAgentPendingGrace = time.Hour
	// qualityAgentOrphanGrace is how long a READY file nobody delivered is kept. An
	// undelivered file is invisible to every API read, so past this window it is only
	// taking space.
	qualityAgentOrphanGrace = 24 * time.Hour
	// qualityAgentFilePruneBatch bounds one pass' reclamation to one page of rows, so
	// a backlog cannot hold the pass past its deadline.
	qualityAgentFilePruneBatch = 500
	// fileBlobSweepGrace is how long unreferenced bytes are left alone before the
	// sweep may decide nothing references them. A file row is written before its
	// bytes, so inside the grace a row may still be about to name the blob.
	fileBlobSweepGrace = time.Hour
)

// pruneQualityAgentFiles reclaims one bounded batch of files no owner-visible message
// delivers: aborted uploads and never-delivered files past their grace window. The
// bytes go first and then the row, so a failure between the two leaves an
// unreferenced row the next pass deletes, never bytes no row can ever name again.
//
// A row whose bytes cannot be deleted keeps its row and fails the item: the next pass
// retries it, which converges, while deleting the row first would strand the bytes.
func (r *Runner) pruneQualityAgentFiles(ctx context.Context, now time.Time) (int64, error) {
	if r.fileStore == nil {
		return 0, nil
	}
	files, err := r.store.ListQualityAgentFilesForPrune(ctx,
		now.Add(-qualityAgentPendingGrace), now.Add(-qualityAgentOrphanGrace), qualityAgentFilePruneBatch)
	if err != nil {
		return 0, err
	}
	ids := make([]int64, 0, len(files))
	failed := 0
	for _, file := range files {
		if err := r.deleteQualityAgentFileBytes(ctx, file); err != nil {
			failed++
			continue
		}
		ids = append(ids, file.ID)
	}
	deleted, err := r.store.DeleteQualityAgentFiles(ctx, ids)
	if err != nil {
		return 0, err
	}
	if failed > 0 {
		return deleted, fmt.Errorf("failed to delete the bytes of %d of %d quality agent files; reclaimed %d rows",
			failed, len(files), deleted)
	}
	return deleted, nil
}

// deleteQualityAgentFileBytes removes one row's bytes through the backend the row
// names. A failure is logged here; the caller keeps the metadata row so the bytes
// stay addressable for the next pass.
func (r *Runner) deleteQualityAgentFileBytes(ctx context.Context, file *store.QualityAgentFile) error {
	backend, err := r.fileStore.For(file.BlobStore)
	if err != nil {
		slog.Error("Failed to resolve a quality agent file's storage backend",
			slog.Int64("fileID", file.ID), log.WithError(err))
		return err
	}
	if err := backend.Delete(ctx, file.BlobKey); err != nil {
		slog.Error("Failed to delete a quality agent file's bytes",
			slog.Int64("fileID", file.ID), slog.String("blobStore", file.BlobStore), log.WithError(err))
		return err
	}
	return nil
}

// sweepOrphanFileBlobs reclaims the PostgreSQL backend's bytes whose metadata row is
// gone: deleting an agent or session cascades the row but not file_blob, because the
// blob table deliberately knows nothing about domain tables.
func (r *Runner) sweepOrphanFileBlobs(ctx context.Context, now time.Time) (int64, error) {
	if r.fileStore == nil {
		return 0, nil
	}
	return r.store.DeleteOrphanFileBlobs(ctx, now.Add(-fileBlobSweepGrace))
}
