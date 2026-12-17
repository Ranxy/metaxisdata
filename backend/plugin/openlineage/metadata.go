package openlineage

import (
	"encoding/json"
	"net/url"
	"strings"
)

const (
	openLineageRunGUIDPrefix  = "openlineage:run:"
	openLineageTaskGUIDPrefix = "openlineage:task:"
	emptyGUIDPart             = "_"
)

// DerivedRunMetadata is the normalized OpenLineage metadata extracted from raw facets.
type DerivedRunMetadata struct {
	TaskGUID           string
	JobType            string
	Integration        string
	ProcessingType     string
	ParentJobNamespace string
	ParentJobName      string
	ParentRunID        string
	RootJobNamespace   string
	RootJobName        string
	RootRunID          string
	HasLineage         bool
}

type jobTypeFacet struct {
	JobType        string `json:"jobType"`
	Integration    string `json:"integration"`
	ProcessingType string `json:"processingType"`
}

type parentRunFacet struct {
	Job  parentFacetJob `json:"job"`
	Run  parentFacetRun `json:"run"`
	Root struct {
		Job parentFacetJob `json:"job"`
		Run parentFacetRun `json:"run"`
	} `json:"root"`
}

type parentFacetJob struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type parentFacetRun struct {
	RunID string `json:"runId"`
}

// DeriveRunMetadata extracts normalized task/job information from an OpenLineage event.
func DeriveRunMetadata(event *RunEvent) DerivedRunMetadata {
	jobType := "UNSPECIFIED"
	integration := ""
	processingType := ""
	if raw, ok := event.Job.Facets["jobType"]; ok {
		var facet jobTypeFacet
		if err := json.Unmarshal(raw, &facet); err == nil {
			jobType = strings.TrimSpace(facet.JobType)
			if jobType == "" {
				jobType = "UNSPECIFIED"
			}
			integration = strings.TrimSpace(facet.Integration)
			processingType = strings.TrimSpace(facet.ProcessingType)
		}
	}
	if jobType == "UNSPECIFIED" && processingEngineName(event) == "flink" {
		// Flink states its jobType facet on START only; its later states
		// (RUNNING/COMPLETE/ABORT/FAIL) carry the processing_engine run facet
		// instead. A facet that is present but names no job type falls through
		// here too. Without this a run's terminal event would land under a
		// second job type (UNSPECIFIED) and a second task, split from the START
		// that owns its lineage.
		jobType = "JOB"
		if integration == "" {
			integration = "FLINK"
		}
	}

	derived := DerivedRunMetadata{
		TaskGUID:       BuildOpenLineageTaskGUID(event.Job.Namespace, event.Job.Name, jobType),
		JobType:        jobType,
		Integration:    integration,
		ProcessingType: processingType,
		HasLineage:     hasLineageSignal(event),
	}

	if raw, ok := event.Run.Facets["parent"]; ok {
		var facet parentRunFacet
		if err := json.Unmarshal(raw, &facet); err == nil {
			derived.ParentJobNamespace = strings.TrimSpace(facet.Job.Namespace)
			derived.ParentJobName = strings.TrimSpace(facet.Job.Name)
			derived.ParentRunID = strings.TrimSpace(facet.Run.RunID)
			derived.RootJobNamespace = strings.TrimSpace(facet.Root.Job.Namespace)
			derived.RootJobName = strings.TrimSpace(facet.Root.Job.Name)
			derived.RootRunID = strings.TrimSpace(facet.Root.Run.RunID)
		}
	}

	return derived
}

// processingEngineName reads the name of the processing_engine run facet, the
// facet an integration attaches to identify the engine that ran the job. It is
// empty when the event carries no such facet or it does not decode.
func processingEngineName(event *RunEvent) string {
	raw, ok := event.Run.Facets["processing_engine"]
	if !ok {
		return ""
	}
	var facet struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &facet); err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(facet.Name))
}

// hasLineageSignal reports whether an event carries dataset lineage. A column
// lineage facet lives on an output dataset, so a non-empty input or output list
// is the whole signal; the facet loop that used to follow was unreachable.
func hasLineageSignal(event *RunEvent) bool {
	return len(event.Inputs) > 0 || len(event.Outputs) > 0
}

func buildOpenLineageScopedGUID(prefix string, parts ...string) string {
	escaped := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			trimmed = emptyGUIDPart
		}
		// PathEscape leaves ':' unescaped (it is a valid path character), but ':'
		// is the delimiter below, so encode it explicitly. Otherwise
		// ("a", "b:c") and ("a:b", "c") would build the same GUID.
		escaped = append(escaped, strings.ReplaceAll(url.PathEscape(trimmed), ":", "%3A"))
	}
	return prefix + strings.Join(escaped, ":")
}

// BuildOpenLineageTaskGUID returns the stable GUID for an aggregated OpenLineage task/job.
func BuildOpenLineageTaskGUID(namespace, name, jobType string) string {
	return buildOpenLineageScopedGUID(openLineageTaskGUIDPrefix, jobType, namespace, name)
}

// BuildOpenLineageRunGUID returns the stable GUID for a persisted OpenLineage run.
func BuildOpenLineageRunGUID(namespace, name, jobType, runID string) string {
	return buildOpenLineageScopedGUID(openLineageRunGUIDPrefix, jobType, namespace, name, runID)
}

// IsTaskGUID reports whether a GUID names an aggregated OpenLineage job.
func IsTaskGUID(guid string) bool {
	return strings.HasPrefix(guid, openLineageTaskGUIDPrefix)
}

// IsRunGUID reports whether a GUID names a persisted OpenLineage run.
func IsRunGUID(guid string) bool {
	return strings.HasPrefix(guid, openLineageRunGUIDPrefix)
}

// IsJobGUID reports whether a GUID names an OpenLineage job or run: an object
// whose lineage is its input and output datasets rather than stored column edges.
func IsJobGUID(guid string) bool {
	return IsTaskGUID(guid) || IsRunGUID(guid)
}
