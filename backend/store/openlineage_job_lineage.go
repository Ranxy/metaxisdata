package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/lib/pq"
	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
)

// openLineageTaskLineageInsertQuery materializes the job->dataset edges of the
// tasks in $3 from their resolved run references. The task endpoint is the job
// (OPENLINEAGE); the dataset endpoint keeps the registry's type when the object
// exists and the resolver's type while it is still unknown.
//
// A task's job lineage is the union of its runs' dataset references: an input
// becomes dataset -> task, an output becomes task -> dataset. The SELECT DISTINCT
// collapses runs that named the same resolved dataset under different spellings.
const openLineageTaskLineageInsertQuery = `
	INSERT INTO column_lineage (
		meta_guid, meta_type, source_guid, source_column, source_type,
		target_guid, target_column, target_type, relation_type, transformation
	)
	SELECT DISTINCT
		d.task_guid,
		$1::INT2,
		CASE WHEN d.direction = 'input' THEN d.dataset_guid ELSE d.task_guid END,
		'',
		CASE WHEN d.direction = 'input'
			THEN COALESCE((SELECT m.object_type FROM meta_registry_resource m WHERE m.guid = d.dataset_guid), d.dataset_type)
			ELSE $1::INT2 END,
		CASE WHEN d.direction = 'output' THEN d.dataset_guid ELSE d.task_guid END,
		'',
		CASE WHEN d.direction = 'output'
			THEN COALESCE((SELECT m.object_type FROM meta_registry_resource m WHERE m.guid = d.dataset_guid), d.dataset_type)
			ELSE $1::INT2 END,
		$2::INT2,
		'[]'::jsonb
	FROM openlineage_run_dataset d
	WHERE d.task_guid = ANY($3)
		AND d.dataset_guid <> ''
		AND d.direction IN ('input', 'output')
	ON CONFLICT DO NOTHING`

const openLineageTaskLineageDeleteQuery = `
	DELETE FROM column_lineage
	WHERE meta_type = $1::INT2 AND meta_guid = ANY($2)`

const openLineageTaskLineageReadyQuery = `
	UPDATE openlineage_task t
	SET job_lineage_ready = NOT EXISTS (
		SELECT 1 FROM openlineage_run_dataset d
		WHERE d.task_guid = t.guid AND d.dataset_guid = ''
	)
	WHERE t.guid = ANY($1)`

// openLineageTaskLineageSignatureQuery summarizes a task's stored job edges so a
// refresh can report whether anything changed. The task edges carry no columns or
// transformation, but both are included so a future change is not invisible.
const openLineageTaskLineageSignatureQuery = `
	SELECT COUNT(*), COALESCE(md5(string_agg(
		concat_ws('|', source_guid, source_type::text, source_column,
			target_guid, target_type::text, target_column, relation_type::text,
			transformation::text),
		E'\n' ORDER BY source_guid, source_column, target_guid, target_column, relation_type
	)), '')
	FROM column_lineage
	WHERE meta_guid = $1 AND meta_type = $2::INT2`

const openLineageRunDatasetUnresolvedNamesQuery = `
	SELECT DISTINCT namespace, name
	FROM openlineage_run_dataset
	WHERE dataset_guid = ''
	ORDER BY namespace, name
	LIMIT $1`

const openLineageRunDatasetResolutionUpdateQuery = `
	UPDATE openlineage_run_dataset
	SET dataset_guid = $1, dataset_type = $2::INT2, updated_at = NOW()
	WHERE namespace = $3 AND name = $4 AND dataset_guid = ''`

const openLineageTasksNeedingJobLineageQuery = `
	SELECT t.guid
	FROM openlineage_task t
	WHERE NOT t.job_lineage_ready
		OR EXISTS (
			SELECT 1 FROM openlineage_run_dataset d
			WHERE d.task_guid = t.guid AND d.dataset_guid = ''
		)
	ORDER BY t.guid
	LIMIT $1`

// rebuildOpenLineageTaskLineageAt replaces the job edges of the given tasks from
// their resolved run references inside the caller's transaction. It also records
// whether each task's references are all resolved, so the backfill needs no
// separate marker to know when a legacy task is complete.
func rebuildOpenLineageTaskLineageAt(ctx context.Context, tx *sql.Tx, taskGUIDs []string) (int, error) {
	if len(taskGUIDs) == 0 {
		return 0, nil
	}
	if _, err := tx.ExecContext(ctx, openLineageTaskLineageDeleteQuery,
		storepb.MetaType_OPENLINEAGE, pq.Array(taskGUIDs)); err != nil {
		return 0, errors.Wrap(err, "failed to clear OpenLineage job lineage")
	}
	result, err := tx.ExecContext(ctx, openLineageTaskLineageInsertQuery,
		storepb.MetaType_OPENLINEAGE,
		model.RelationTypeDirect,
		pq.Array(taskGUIDs))
	if err != nil {
		return 0, errors.Wrap(err, "failed to insert OpenLineage job lineage")
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return 0, errors.Wrap(err, "failed to count OpenLineage job lineage")
	}
	if _, err := tx.ExecContext(ctx, openLineageTaskLineageReadyQuery, pq.Array(taskGUIDs)); err != nil {
		return 0, errors.Wrap(err, "failed to record OpenLineage job lineage readiness")
	}
	return int(inserted), nil
}

// RebuildOpenLineageTaskLineage rebuilds the job->dataset edges of the given
// tasks in one transaction. Task rows are locked in GUID order so a concurrent
// ingestion cannot add a run reference between the read and the replace; that is
// the same lock the ingest path takes before it rewrites a task's references.
// The returned count is the number of edges inserted.
func (s *Store) RebuildOpenLineageTaskLineage(ctx context.Context, taskGUIDs []string) (int, error) {
	if len(taskGUIDs) == 0 {
		return 0, nil
	}
	guids := slices.Clone(taskGUIDs)
	slices.Sort(guids)

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return 0, errors.Wrap(err, "failed to begin transaction")
	}
	defer tx.Rollback()

	locked, err := lockOpenLineageTasks(ctx, tx, guids)
	if err != nil {
		return 0, err
	}

	inserted, err := rebuildOpenLineageTaskLineageAt(ctx, tx, locked)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, errors.Wrap(err, "failed to commit OpenLineage job lineage")
	}
	return inserted, nil
}

// lockOpenLineageTasks locks the task rows in GUID order. The rows are read in
// this helper so the deferred close completes before the caller writes on the
// transaction, which a database/sql connection requires.
func lockOpenLineageTasks(ctx context.Context, tx *sql.Tx, taskGUIDs []string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT guid
		FROM openlineage_task
		WHERE guid = ANY($1)
		ORDER BY guid
		FOR UPDATE`, pq.Array(taskGUIDs))
	if err != nil {
		return nil, errors.Wrap(err, "failed to lock OpenLineage tasks")
	}
	defer rows.Close()

	locked := make([]string, 0, len(taskGUIDs))
	for rows.Next() {
		var guid string
		if err := rows.Scan(&guid); err != nil {
			return nil, errors.Wrap(err, "failed to scan an OpenLineage task lock")
		}
		locked = append(locked, guid)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to read OpenLineage task locks")
	}
	return locked, nil
}

// RefreshOpenLineageTaskLineage rebuilds one task's job edges from its resolved
// run references and reports whether the stored edge set changed. Revalidation
// uses it for task meta GUIDs instead of replacing a stale snapshot, so a run
// ingested while the revalidation was reading cannot lose its job edge.
func (s *Store) RefreshOpenLineageTaskLineage(ctx context.Context, taskGUID string) (edges int, changed bool, err error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return 0, false, errors.Wrap(err, "failed to begin transaction")
	}
	defer tx.Rollback()

	var exists bool
	err = tx.QueryRowContext(ctx, `
		SELECT TRUE FROM openlineage_task WHERE guid = $1 FOR UPDATE`, taskGUID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		result, deleteErr := tx.ExecContext(ctx, openLineageTaskLineageDeleteQuery,
			storepb.MetaType_OPENLINEAGE, pq.Array([]string{taskGUID}))
		if deleteErr != nil {
			return 0, false, errors.Wrap(deleteErr, "failed to clear orphaned OpenLineage job lineage")
		}
		deleted, rowsErr := result.RowsAffected()
		if rowsErr != nil {
			return 0, false, errors.Wrap(rowsErr, "failed to count orphaned OpenLineage job lineage")
		}
		if commitErr := tx.Commit(); commitErr != nil {
			return 0, false, errors.Wrap(commitErr, "failed to commit orphaned OpenLineage job lineage cleanup")
		}
		return 0, deleted > 0, nil
	}
	if err != nil {
		return 0, false, errors.Wrap(err, "failed to lock OpenLineage task")
	}

	beforeCount, beforeSignature, err := openLineageTaskLineageSignature(ctx, tx, taskGUID)
	if err != nil {
		return 0, false, err
	}
	inserted, err := rebuildOpenLineageTaskLineageAt(ctx, tx, []string{taskGUID})
	if err != nil {
		return 0, false, err
	}
	afterCount, afterSignature, err := openLineageTaskLineageSignature(ctx, tx, taskGUID)
	if err != nil {
		return 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return 0, false, errors.Wrap(err, "failed to commit OpenLineage job lineage refresh")
	}
	return inserted, beforeCount != afterCount || beforeSignature != afterSignature, nil
}

func openLineageTaskLineageSignature(ctx context.Context, tx *sql.Tx, taskGUID string) (int, string, error) {
	var count int
	var signature string
	if err := tx.QueryRowContext(ctx, openLineageTaskLineageSignatureQuery,
		taskGUID, storepb.MetaType_OPENLINEAGE).Scan(&count, &signature); err != nil {
		return 0, "", errors.Wrap(err, "failed to read OpenLineage job lineage signature")
	}
	return count, signature, nil
}

// ListOpenLineageRunDatasetUnresolvedNames returns the dataset spellings whose
// run references still lack the resolved identity the backfill would store.
func (s *Store) ListOpenLineageRunDatasetUnresolvedNames(ctx context.Context, limit int) ([]*OpenLineageDatasetPair, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, openLineageRunDatasetUnresolvedNamesQuery, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list unresolved OpenLineage dataset references: %w", err)
	}
	defer rows.Close()

	var pairs []*OpenLineageDatasetPair
	for rows.Next() {
		pair := &OpenLineageDatasetPair{}
		if err := rows.Scan(&pair.Namespace, &pair.Name); err != nil {
			return nil, fmt.Errorf("failed to scan an unresolved OpenLineage dataset reference: %w", err)
		}
		pairs = append(pairs, pair)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read unresolved OpenLineage dataset references: %w", err)
	}
	return pairs, nil
}

// UpdateOpenLineageRunDatasetResolution stores the resolved identity on every
// reference that reported the given spelling. It returns the number of rows
// updated.
func (s *Store) UpdateOpenLineageRunDatasetResolution(ctx context.Context, namespace, name, datasetGUID string, datasetType storepb.MetaType) (int64, error) {
	result, err := s.GetDB().ExecContext(ctx, openLineageRunDatasetResolutionUpdateQuery,
		datasetGUID, datasetType, namespace, name)
	if err != nil {
		return 0, fmt.Errorf("failed to store the resolved OpenLineage dataset identity: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("failed to count resolved OpenLineage dataset references: %w", err)
	}
	return updated, nil
}

// ListOpenLineageTasksNeedingJobLineage returns the tasks whose job edges have not
// been materialized yet, or whose run references still lack a resolved identity.
func (s *Store) ListOpenLineageTasksNeedingJobLineage(ctx context.Context, limit int) ([]string, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.GetDB().QueryContext(ctx, openLineageTasksNeedingJobLineageQuery, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to list OpenLineage tasks needing job lineage: %w", err)
	}
	defer rows.Close()

	var guids []string
	for rows.Next() {
		var guid string
		if err := rows.Scan(&guid); err != nil {
			return nil, fmt.Errorf("failed to scan an OpenLineage task needing job lineage: %w", err)
		}
		guids = append(guids, guid)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read OpenLineage tasks needing job lineage: %w", err)
	}
	return guids, nil
}
