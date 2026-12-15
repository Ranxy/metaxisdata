package store

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A job's lineage starts at the datasets its runs referenced. Both reads are
// keyed by a public GUID: the task GUID for a job and the run GUID for one run.
func TestBuildOpenLineageJobDatasetQuery(t *testing.T) {
	t.Parallel()

	taskQuery := buildOpenLineageTaskDatasetQuery()
	require.Contains(t, taskQuery, "FROM openlineage_run_dataset")
	require.Contains(t, taskQuery, "WHERE task_guid = $1")
	require.Contains(t, taskQuery, "SELECT namespace, name, direction, COUNT(DISTINCT run_pk)")
	require.Contains(t, taskQuery, "GROUP BY namespace, name, direction")
	require.Contains(t, taskQuery, "ORDER BY direction, namespace, name")
	require.NotContains(t, taskQuery, "openlineage_run r")

	runQuery := buildOpenLineageRunDatasetQuery()
	require.Contains(t, runQuery, "JOIN openlineage_run r ON r.id = d.run_pk")
	require.Contains(t, runQuery, "WHERE r.guid = $1")
	require.Contains(t, runQuery, "SELECT d.namespace, d.name, d.direction, COUNT(DISTINCT d.run_pk)")
	require.Contains(t, runQuery, "GROUP BY d.namespace, d.name, d.direction")
	require.Contains(t, runQuery, "ORDER BY d.direction, d.namespace, d.name")
}

// A dataset-rooted graph finds the jobs that touched the dataset by the names
// the runs recorded; the caller resolves the candidates to the requested GUID.
func TestBuildOpenLineageDatasetJobReferenceQuery(t *testing.T) {
	t.Parallel()

	byName := buildOpenLineageDatasetJobReferencesByNameQuery()
	require.Contains(t, byName, "SELECT DISTINCT task_guid, namespace, name, direction")
	require.Contains(t, byName, "WHERE name = ANY($1)")
	require.Contains(t, byName, "ORDER BY task_guid, direction, namespace, name")

	external := buildOpenLineageDatasetJobReferencesByExternalGUIDQuery()
	require.Contains(t, external, "WHERE 'external:' || namespace || ':' || name = $1")
	require.Contains(t, external, "SELECT DISTINCT task_guid, namespace, name, direction")
}
