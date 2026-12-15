package store

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The job edges are derived from the resolved references, not from a resolver
// running at read time: an input becomes dataset -> task and an output becomes
// task -> dataset, with the task typed as the OpenLineage job.
func TestOpenLineageTaskLineageInsertMapsDirections(t *testing.T) {
	t.Parallel()

	query := openLineageTaskLineageInsertQuery
	require.Contains(t, query, "INSERT INTO column_lineage")
	require.Contains(t, query, "SELECT DISTINCT")
	require.Contains(t, query, "CASE WHEN d.direction = 'input' THEN d.dataset_guid ELSE d.task_guid END")
	require.Contains(t, query, "CASE WHEN d.direction = 'output' THEN d.dataset_guid ELSE d.task_guid END")
	require.Contains(t, query, "COALESCE((SELECT m.object_type FROM meta_registry_resource m WHERE m.guid = d.dataset_guid), d.dataset_type)")
	require.Contains(t, query, "$1::INT2")
	require.Contains(t, query, "ON CONFLICT DO NOTHING")
	require.Contains(t, query, "d.task_guid = ANY($3)")
	require.Contains(t, query, "d.dataset_guid <> ''")
}

// A task is only marked ready once none of its references is still unresolved;
// otherwise the backfill would skip the task whose edges are still incomplete.
func TestOpenLineageTaskLineageReadyRequiresEveryReferenceResolved(t *testing.T) {
	t.Parallel()

	require.Contains(t, openLineageTaskLineageReadyQuery, "job_lineage_ready = NOT EXISTS")
	require.Contains(t, openLineageTaskLineageReadyQuery, "WHERE d.task_guid = t.guid AND d.dataset_guid = ''")
}

// The unresolved-name query must order by columns it selects; Postgres rejects a
// DISTINCT whose ORDER BY uses a different expression.
func TestOpenLineageUnresolvedNamesQuerySelectsItsOrderColumns(t *testing.T) {
	t.Parallel()

	query := openLineageRunDatasetUnresolvedNamesQuery
	require.Contains(t, query, "SELECT DISTINCT namespace, name")
	require.Contains(t, query, "WHERE dataset_guid = ''")
	require.Contains(t, query, "ORDER BY namespace, name")
	require.NotContains(t, query, "ORDER BY namespace COLLATE")
}
