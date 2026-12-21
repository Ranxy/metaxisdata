package maintenance

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// qualityAgentPendingGrace is how long an upload may sit PENDING before it is
	// reclaimed as aborted. The upload tool marks its row READY before returning, so
	// only a crash or a database failure leaves one behind.
	qualityAgentPendingGrace = time.Hour
	// qualityAgentOrphanGrace is how long a READY file no message delivered and no
	// non-terminal file outbox row referenced is kept. An unreferenced file is
	// invisible to every API read, so past this window it is only taking space.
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
// delivers and no non-terminal file outbox row references: aborted uploads and
// unreferenced files past their grace window. Each candidate is deleted under a row
// lock that re-checks both references, so a delivery racing the pass either keeps its
// file or fails its own append; the bytes go after the row, and bytes a crash strands
// are reclaimed by the orphan sweep.
func (r *Runner) pruneQualityAgentFiles(ctx context.Context, now time.Time) (int64, error) {
	if r.fileStore == nil {
		return 0, nil
	}
	files, err := r.store.ListQualityAgentFilesForPrune(ctx,
		now.Add(-qualityAgentPendingGrace), now.Add(-qualityAgentOrphanGrace), qualityAgentFilePruneBatch)
	if err != nil {
		return 0, err
	}
	reclaimed := int64(0)
	failed := 0
	for _, candidate := range files {
		file, err := r.store.ReclaimUnreferencedQualityAgentFile(ctx, candidate.ID)
		if err != nil {
			failed++
			slog.Error("Failed to reclaim a quality agent file row",
				slog.Int64("fileID", candidate.ID), log.WithError(err))
			continue
		}
		if file == nil {
			// The row was already gone or a message delivered it while the pass ran.
			continue
		}
		if err := r.deleteQualityAgentFileBytes(ctx, file); err != nil {
			failed++
			continue
		}
		reclaimed++
	}
	if failed > 0 {
		// The item's count is dropped when it returns an error, so log what did
		// succeed: an operator needs to tell a backlog from a stuck backend.
		slog.Warn("Reclaimed part of the quality agent file batch",
			slog.Int64("reclaimed", reclaimed), slog.Int("candidates", len(files)), slog.Int("failed", failed))
		return reclaimed, fmt.Errorf("reclaimed %d of %d candidate quality agent files; %d failed and will retry",
			reclaimed, len(files), failed)
	}
	return reclaimed, nil
}

// deleteQualityAgentFileBytes removes one reclaimed row's bytes through the backend
// the row named. A failure is logged and counted; the row is already gone, so the
// orphan-blob sweep retries the bytes on a later pass.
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
	return r.store.DeleteOrphanFileBlobs(ctx, now.Add(-fileBlobSweepGrace), filestore.BackendPostgres)
}
