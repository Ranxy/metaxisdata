package store

import (
	"context"
	"fmt"

	"github.com/lib/pq"
)

// OpenLineageJobDataset is one dataset a job or run reads or writes. The
// direction uses OpenLineageDatasetDirectionInput/Output.
type OpenLineageJobDataset struct {
	Namespace string
	Name      string
	Direction string
	// RunCount is how many of the job's runs referenced this dataset spelling.
	// It is the badge the task detail shows; a run always has one.
	RunCount int32
}

// OpenLineageDatasetJobReference is one job that referenced a dataset. It is the
// reverse of OpenLineageJobDataset: the dataset is known, and the tasks whose
// runs touched it are what a dataset-rooted lineage graph needs.
type OpenLineageDatasetJobReference struct {
	TaskGUID  string
	Namespace string
	Name      string
	Direction string
}

// buildOpenLineageTaskDatasetQuery reads every dataset spelling a task's runs
// referenced. A task aggregates runs, so the same dataset may be seen by many
// runs; distinct keeps the graph's job edges one per dataset and direction.
func buildOpenLineageTaskDatasetQuery() string {
	return `SELECT namespace, name, direction, COUNT(DISTINCT run_pk)
		FROM openlineage_run_dataset
		WHERE task_guid = $1
		GROUP BY namespace, name, direction
		ORDER BY direction, namespace, name`
}

// buildOpenLineageRunDatasetQuery reads the datasets one run referenced. The
// run GUID is the public identity; the run's primary key is not.
func buildOpenLineageRunDatasetQuery() string {
	return `SELECT d.namespace, d.name, d.direction, COUNT(DISTINCT d.run_pk)
		FROM openlineage_run_dataset d
		JOIN openlineage_run r ON r.id = d.run_pk
		WHERE r.guid = $1
		GROUP BY d.namespace, d.name, d.direction
		ORDER BY d.direction, d.namespace, d.name`
}

// ListOpenLineageTaskDatasets returns the datasets the task's runs referenced.
func (s *Store) ListOpenLineageTaskDatasets(ctx context.Context, taskGUID string) ([]*OpenLineageJobDataset, error) {
	return s.listOpenLineageJobDatasets(ctx, buildOpenLineageTaskDatasetQuery(), taskGUID)
}

// ListOpenLineageRunDatasets returns the datasets one run referenced.
func (s *Store) ListOpenLineageRunDatasets(ctx context.Context, runGUID string) ([]*OpenLineageJobDataset, error) {
	return s.listOpenLineageJobDatasets(ctx, buildOpenLineageRunDatasetQuery(), runGUID)
}

func (s *Store) listOpenLineageJobDatasets(ctx context.Context, query, guid string) ([]*OpenLineageJobDataset, error) {
	rows, err := s.GetDB().QueryContext(ctx, query, guid)
	if err != nil {
		return nil, fmt.Errorf("failed to list datasets of OpenLineage job %q: %w", guid, err)
	}
	defer rows.Close()

	var datasets []*OpenLineageJobDataset
	for rows.Next() {
		dataset := &OpenLineageJobDataset{}
		if err := rows.Scan(&dataset.Namespace, &dataset.Name, &dataset.Direction, &dataset.RunCount); err != nil {
			return nil, fmt.Errorf("failed to scan dataset of OpenLineage job %q: %w", guid, err)
		}
		datasets = append(datasets, dataset)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read datasets of OpenLineage job %q: %w", guid, err)
	}
	return datasets, nil
}

// buildOpenLineageDatasetJobReferencesByNameQuery finds the runs that named a
// dataset. A dataset's GUID does not name its producer namespace or spelling,
// so the caller passes every spelling the object can be reported under and
// resolves the returned candidates to the requested GUID.
func buildOpenLineageDatasetJobReferencesByNameQuery() string {
	return `SELECT DISTINCT task_guid, namespace, name, direction
		FROM openlineage_run_dataset
		WHERE name = ANY($1)
		ORDER BY task_guid, direction, namespace, name`
}

// buildOpenLineageDatasetJobReferencesByExternalGUIDQuery matches an external
// dataset by the identity its GUID already carries; no resolver is needed.
func buildOpenLineageDatasetJobReferencesByExternalGUIDQuery() string {
	return `SELECT DISTINCT task_guid, namespace, name, direction
		FROM openlineage_run_dataset
		WHERE 'external:' || namespace || ':' || name = $1
		ORDER BY task_guid, direction, namespace, name`
}

// ListOpenLineageDatasetJobReferencesByNames returns the jobs whose runs named
// any of the candidate dataset spellings.
func (s *Store) ListOpenLineageDatasetJobReferencesByNames(ctx context.Context, names []string) ([]*OpenLineageDatasetJobReference, error) {
	if len(names) == 0 {
		return nil, nil
	}
	return s.listOpenLineageDatasetJobReferences(ctx, buildOpenLineageDatasetJobReferencesByNameQuery(), pq.Array(names))
}

// ListOpenLineageDatasetJobReferencesByExternalGUID returns the jobs whose runs
// named the external dataset with this GUID.
func (s *Store) ListOpenLineageDatasetJobReferencesByExternalGUID(ctx context.Context, datasetGUID string) ([]*OpenLineageDatasetJobReference, error) {
	return s.listOpenLineageDatasetJobReferences(ctx, buildOpenLineageDatasetJobReferencesByExternalGUIDQuery(), datasetGUID)
}

func (s *Store) listOpenLineageDatasetJobReferences(ctx context.Context, query string, arg any) ([]*OpenLineageDatasetJobReference, error) {
	rows, err := s.GetDB().QueryContext(ctx, query, arg)
	if err != nil {
		return nil, fmt.Errorf("failed to list OpenLineage jobs for a dataset: %w", err)
	}
	defer rows.Close()

	var refs []*OpenLineageDatasetJobReference
	for rows.Next() {
		ref := &OpenLineageDatasetJobReference{}
		if err := rows.Scan(&ref.TaskGUID, &ref.Namespace, &ref.Name, &ref.Direction); err != nil {
			return nil, fmt.Errorf("failed to scan an OpenLineage dataset job reference: %w", err)
		}
		refs = append(refs, ref)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read OpenLineage dataset job references: %w", err)
	}
	return refs, nil
}
