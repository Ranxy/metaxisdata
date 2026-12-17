package openlineage

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeriveRunMetadata(t *testing.T) {
	event := &RunEvent{
		Run: Run{
			RunID: "task-run-123",
			Facets: map[string]json.RawMessage{
				"parent": json.RawMessage(`{
					"job": {"namespace": "airflow", "name": "example_dag"},
					"run": {"runId": "dag-run-456"},
					"root": {
						"job": {"namespace": "airflow", "name": "root_dag"},
						"run": {"runId": "root-run-789"}
					}
				}`),
			},
		},
		Job: Job{
			Namespace: "airflow",
			Name:      "example_dag.extract_users",
			Facets: map[string]json.RawMessage{
				"jobType": json.RawMessage(`{
					"jobType": "TASK",
					"integration": "AIRFLOW",
					"processingType": "BATCH"
				}`),
			},
		},
		Inputs: []Dataset{{Namespace: "warehouse", Name: "raw.users"}},
	}

	derived := DeriveRunMetadata(event)

	require.Equal(t, "TASK", derived.JobType)
	assert.Equal(t, "AIRFLOW", derived.Integration)
	assert.Equal(t, "BATCH", derived.ProcessingType)
	assert.Equal(t, "airflow", derived.ParentJobNamespace)
	assert.Equal(t, "example_dag", derived.ParentJobName)
	assert.Equal(t, "dag-run-456", derived.ParentRunID)
	assert.Equal(t, "airflow", derived.RootJobNamespace)
	assert.Equal(t, "root_dag", derived.RootJobName)
	assert.Equal(t, "root-run-789", derived.RootRunID)
	assert.True(t, derived.HasLineage)
	assert.Equal(t, BuildOpenLineageTaskGUID("airflow", "example_dag.extract_users", "TASK"), derived.TaskGUID)
	assert.Equal(t, "openlineage:run:TASK:airflow:example_dag.extract_users:task-run-123", BuildOpenLineageRunGUID("airflow", "example_dag.extract_users", derived.JobType, "task-run-123"))
}

func TestDeriveRunMetadataDefaults(t *testing.T) {
	derived := DeriveRunMetadata(&RunEvent{
		Run: Run{RunID: "run-1"},
		Job: Job{Namespace: "ns", Name: "job"},
	})

	assert.Equal(t, "UNSPECIFIED", derived.JobType)
	assert.Equal(t, BuildOpenLineageTaskGUID("ns", "job", "UNSPECIFIED"), derived.TaskGUID)
	assert.False(t, derived.HasLineage)
	assert.Equal(t, "openlineage:task:UNSPECIFIED:ns:job", derived.TaskGUID)
}

// Flink's OpenLineage listener states its jobType facet only on START; RUNNING,
// COMPLETE, ABORT and FAIL carry the processing_engine run facet instead. The
// terminal event must still name the same JOB task as the START, or a finished
// Flink run would split into a second task with no lineage.
func TestDeriveRunMetadataInfersFlinkJobTypeFromProcessingEngine(t *testing.T) {
	t.Parallel()

	terminal := &RunEvent{
		Run: Run{
			RunID: "run-1",
			Facets: map[string]json.RawMessage{
				"processing_engine": json.RawMessage(`{"name": "flink", "version": "2.2.0"}`),
			},
		},
		Job: Job{Namespace: "e2e-flink", Name: "e2e_flink_cdc_mysql_to_starrocks"},
	}
	derived := DeriveRunMetadata(terminal)
	assert.Equal(t, "JOB", derived.JobType)
	assert.Equal(t, "FLINK", derived.Integration)
	assert.Empty(t, derived.ProcessingType, "processingType is stated on START only")
	assert.Equal(t, BuildOpenLineageTaskGUID("e2e-flink", "e2e_flink_cdc_mysql_to_starrocks", "JOB"), derived.TaskGUID)

	// An integration without the inference still falls back to UNSPECIFIED.
	other := &RunEvent{
		Run: Run{
			RunID: "run-2",
			Facets: map[string]json.RawMessage{
				"processing_engine": json.RawMessage(`{"name": "spark"}`),
			},
		},
		Job: Job{Namespace: "ns", Name: "spark_job"},
	}
	assert.Equal(t, "UNSPECIFIED", DeriveRunMetadata(other).JobType)

	// An explicit jobType facet always wins over the inference.
	explicit := &RunEvent{
		Run: Run{
			RunID: "run-3",
			Facets: map[string]json.RawMessage{
				"processing_engine": json.RawMessage(`{"name": "flink"}`),
			},
		},
		Job: Job{
			Namespace: "ns",
			Name:      "job",
			Facets: map[string]json.RawMessage{
				"jobType": json.RawMessage(`{"jobType": "TASK", "integration": "FLINK", "processingType": "BATCH"}`),
			},
		},
	}
	explicitDerived := DeriveRunMetadata(explicit)
	assert.Equal(t, "TASK", explicitDerived.JobType)
	assert.Equal(t, "FLINK", explicitDerived.Integration)
	assert.Equal(t, "BATCH", explicitDerived.ProcessingType)

	// A facet that is present but names no job type, and a differently cased
	// engine name, still infer the same JOB task as the facet-less terminal event.
	unnamedFacet := map[string]json.RawMessage{"jobType": json.RawMessage(`{"jobType": ""}`)}
	for _, tt := range []struct {
		name      string
		engine    string
		jobFacets map[string]json.RawMessage
	}{
		{name: "empty jobType object", engine: "flink"},
		{name: "null jobType facet", engine: "flink", jobFacets: map[string]json.RawMessage{"jobType": json.RawMessage(`null`)}},
		{name: "explicit empty jobType", engine: "flink", jobFacets: unnamedFacet},
		{name: "explicit UNSPECIFIED jobType", engine: "flink", jobFacets: map[string]json.RawMessage{"jobType": json.RawMessage(`{"jobType": "UNSPECIFIED"}`)}},
		{name: "capitalized engine name", engine: "Flink"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			derived := DeriveRunMetadata(&RunEvent{
				Run: Run{
					RunID: "run-inferred",
					Facets: map[string]json.RawMessage{
						"processing_engine": json.RawMessage(`{"name": "` + tt.engine + `"}`),
					},
				},
				Job: Job{Namespace: "e2e-flink", Name: "job", Facets: tt.jobFacets},
			})
			assert.Equal(t, "JOB", derived.JobType)
			assert.Equal(t, "FLINK", derived.Integration)
		})
	}
}

// ':' is the GUID delimiter and url.PathEscape leaves it unescaped, so it has to
// be encoded explicitly or two different tuples build the same GUID.
func TestBuildOpenLineageGUIDEncodesTheDelimiter(t *testing.T) {
	require.Equal(t, "openlineage:task:type:ns:job", BuildOpenLineageTaskGUID("ns", "job", "type"))

	withColonInNamespace := BuildOpenLineageTaskGUID("b:c", "job", "type")
	withColonInName := BuildOpenLineageTaskGUID("b", "c:job", "type")
	require.NotEqual(t, withColonInNamespace, withColonInName)
}

func TestIsJobGUID(t *testing.T) {
	t.Parallel()

	require.True(t, IsJobGUID(BuildOpenLineageTaskGUID("ns", "job", "MODEL")))
	require.True(t, IsJobGUID(BuildOpenLineageRunGUID("ns", "job", "MODEL", "run-1")))
	require.True(t, IsTaskGUID("openlineage:task:TEST:ns:job"))
	require.True(t, IsRunGUID("openlineage:run:TEST:ns:job:run-1"))
	require.False(t, IsTaskGUID("openlineage:run:TEST:ns:job:run-1"))
	require.False(t, IsRunGUID("openlineage:task:TEST:ns:job"))
	require.False(t, IsJobGUID("inst;db;schema;table"))
	require.False(t, IsJobGUID("external:namespace:name"))
}
