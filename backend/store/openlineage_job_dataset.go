package store

import (
	"context"
	"fmt"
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
