package openlineage

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/pkg/errors"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage/model"
	"github.com/Ranxy/metaxisdata/backend/store"
)

type lineageMeta struct {
	GUID string
	Type storepb.MetaType
}

// jobLineageBackfillBatch bounds how many legacy dataset spellings or tasks one
// backfill pass handles, so a large backlog cannot turn startup maintenance into
// one unbounded transaction.
const jobLineageBackfillBatch = 500

// Processor handles incoming OpenLineage events and stores derived lineage.
type Processor struct {
	store    *store.Store
	resolver *Resolver
	// lineage is the process-wide statement analyzer. An event that carries SQL
	// is analyzed with it instead of trusting the producer's run-level
	// columnLineage facet.
	lineage *lineage.Analyzer
	// metrics records ingestion lineage outcomes; a nil value disables
	// instrumentation.
	metrics *metrics.Metrics
	// revalidateSem serializes revalidation passes. The maintenance pass and the
	// post-sync runner share one processor and can fire at once, and both replace
	// an object's edges as a set, so overlapping passes would contend on the same
	// rows to write the same result. It is a channel rather than a sync.Mutex
	// because a pass waiting here must observe its context: shutdown cannot wait
	// for a pass that is only queued, and a pass timeout has to bound the wait, not
	// just the queries it runs after acquiring.
	revalidateSem chan struct{}
}

// NewProcessor creates a new event processor. reporter is told about datasets that
// match no registered instance; it may be nil.
func NewProcessor(s *store.Store, lineageAnalyzer *lineage.Analyzer, reporter UnmatchedNamespaceReporter, m *metrics.Metrics) *Processor {
	return &Processor{
		store:         s,
		resolver:      NewResolver(s, reporter),
		lineage:       lineageAnalyzer,
		revalidateSem: make(chan struct{}, 1),
		metrics:       m,
	}
}

// ResolveRunDatasets fills the resolved dataset identity on every reference of a
// run before it is persisted. Persisting the identity with the reference is what
// lets the store materialize the task's job->dataset lineage in the same
// transaction as the run, without a resolver in the store's transaction.
func (p *Processor) ResolveRunDatasets(ctx context.Context, run *store.OpenLineageRunMessage) error {
	if run == nil {
		return nil
	}
	type datasetKey struct {
		namespace string
		name      string
	}
	resolved := make(map[datasetKey]*ResolvedDataset, len(run.Datasets))
	for _, ref := range run.Datasets {
		key := datasetKey{namespace: ref.Namespace, name: ref.Name}
		value, ok := resolved[key]
		if !ok {
			var err error
			value, err = p.resolver.ResolveDataset(ctx, ref.Namespace, ref.Name)
			if err != nil {
				return errors.Wrapf(err, "failed to resolve OpenLineage dataset %s/%s", ref.Namespace, ref.Name)
			}
			resolved[key] = value
		}
		ref.DatasetGUID = value.GUID
		ref.DatasetType = value.MetaType
	}
	return nil
}

// BackfillOpenLineageJobLineage resolves references written before resolved
// identities were stored and materializes the job->dataset edges of tasks that
// have none. It runs at startup and on the maintenance interval, so an existing
// deployment gets the derived edges without replaying its events. The returned
// counts are the references resolved and the tasks rebuilt; hasMore asks the
// caller to keep draining.
func (p *Processor) BackfillOpenLineageJobLineage(ctx context.Context, limit int) (resolved, rebuilt int, hasMore bool, err error) {
	if limit <= 0 {
		limit = jobLineageBackfillBatch
	}
	pairs, err := p.store.ListOpenLineageRunDatasetUnresolvedNames(ctx, limit)
	if err != nil {
		return 0, 0, false, err
	}
	for _, pair := range pairs {
		value, resolveErr := p.resolver.ResolveDataset(ctx, pair.Namespace, pair.Name)
		if resolveErr != nil {
			return resolved, rebuilt, false, errors.Wrapf(resolveErr, "failed to resolve legacy OpenLineage dataset %s/%s", pair.Namespace, pair.Name)
		}
		if _, updateErr := p.store.UpdateOpenLineageRunDatasetResolution(ctx, pair.Namespace, pair.Name, value.GUID, value.MetaType); updateErr != nil {
			return resolved, rebuilt, false, updateErr
		}
		resolved++
	}
	if len(pairs) >= limit {
		return resolved, rebuilt, true, nil
	}

	tasks, err := p.store.ListOpenLineageTasksNeedingJobLineage(ctx, limit)
	if err != nil {
		return resolved, rebuilt, false, err
	}
	if len(tasks) > 0 {
		if _, rebuildErr := p.store.RebuildOpenLineageTaskLineage(ctx, tasks); rebuildErr != nil {
			return resolved, rebuilt, false, rebuildErr
		}
		rebuilt = len(tasks)
	}
	return resolved, rebuilt, len(tasks) >= limit, nil
}

// ProcessRunEvent derives lineage from a single OpenLineage RunEvent. The run is
// already persisted whatever its state. An event that carries datasets yields
// lineage: producers such as Flink report inputs/outputs on START and send every
// later state without them, so waiting for COMPLETE would lose what such a run
// reported. A COMPLETE event with no datasets still passes through so a SQL facet
// without datasets is warned about, and stores nothing. A delivery a finished
// COMPLETE row refused never derives: persistedRun keeps the stored event type,
// so a mismatch means the stored finish is the last word on what the run did.
func (p *Processor) ProcessRunEvent(ctx context.Context, event *RunEvent, persistedRun *store.OpenLineageRunMessage) error {
	if !derivesLineage(event, persistedRun) {
		slog.Debug("skipping lineage derivation for an OpenLineage event that carries no lineage",
			"eventType", event.EventType, "runId", event.Run.RunID)
		return nil
	}

	meta := buildLineageMeta(persistedRun)

	var (
		lineages []*store.ColumnLineage
		err      error
	)
	switch {
	case p.lineage != nil && hasSQLFacet(event):
		if lineages, err = p.sqlFacetLineage(ctx, event, meta); err != nil {
			return err
		}
	default:
		if lineages, err = p.facetLineage(ctx, event, meta); err != nil {
			return err
		}
	}

	if len(lineages) == 0 {
		warnMissingSQLLineage(event)
		return nil
	}

	kept, report, err := p.validateIngestedLineage(ctx, lineages)
	if err != nil {
		slog.Error("failed to validate ingested OpenLineage lineage",
			"jobNamespace", event.Job.Namespace,
			"jobName", event.Job.Name,
			"runId", event.Run.RunID,
			"error", err,
		)
		return errors.Wrap(err, "failed to validate ingested lineage")
	}
	report.log(event)

	slog.Info("storing OpenLineage lineage",
		"metaGUID", meta.GUID,
		"metaType", meta.Type,
		"jobNamespace", event.Job.Namespace,
		"jobName", event.Job.Name,
		"edges", len(kept),
		"degradedEdges", report.degradedEdges,
	)

	if err := p.store.BatchReplaceColumnLineage(ctx, meta.GUID, meta.Type, kept); err != nil {
		return err
	}
	p.recordLineageEdges(kept)
	return nil
}

// recordLineageEdges records the edges a run committed, split into column- and
// table-level. It runs only after the replace succeeded, so the counts describe
// committed edges rather than edges that were merely derived.
func (p *Processor) recordLineageEdges(lineages []*store.ColumnLineage) {
	table := openLineageTableEdgeCount(lineages)
	p.metrics.AddOpenLineageEdges(metrics.EdgeKindTable, table)
	p.metrics.AddOpenLineageEdges(metrics.EdgeKindColumn, len(lineages)-table)
}

// derivesLineage reports whether an ingested event contributes lineage: any
// event carrying datasets, or a COMPLETE event (which may still carry a SQL
// facet to report), unless a finished run refused the delivery. A dataset-less
// RUNNING, ABORT or FAIL has nothing to derive.
func derivesLineage(event *RunEvent, persistedRun *store.OpenLineageRunMessage) bool {
	if persistedRun != nil && persistedRun.EventType != event.EventType {
		return false
	}
	return event.EventType == "COMPLETE" || len(event.Inputs) > 0 || len(event.Outputs) > 0
}

// openLineageTableEdgeCount returns how many of lineages are table-level edges. A
// table-level edge names neither a source nor a target column; an edge that names
// a source column but no target column is a dataset-level column reference and
// stays column-level.
func openLineageTableEdgeCount(lineages []*store.ColumnLineage) int {
	table := 0
	for _, lineage := range lineages {
		if lineage.SourceColumn == "" && lineage.TargetColumn == "" {
			table++
		}
	}
	return table
}

// sqlFacetLineage derives lineage from the SQL an event carries, through the
// statement-scoped analyzers. When that SQL names no stored relation - a compiled
// query such as a dbt model body has no target table - the output's own
// columnLineage facet is used before the run's input/output datasets are kept as
// table-level edges. The facet is a fallback only after the analyzer could not
// anchor the statement, not a substitute for SQL the analyzer can resolve.
//
// When neither the SQL nor a column facet yields an edge, the run-level
// dependency is still real, so it is kept as table-level edges.
func (p *Processor) sqlFacetLineage(ctx context.Context, event *RunEvent, meta lineageMeta) ([]*store.ColumnLineage, error) {
	if lineages, ok := p.analyzeEventSQL(ctx, event, meta); ok {
		return lineages, nil
	}

	lineages, usedFacet, err := p.columnFacetThenTableLineage(ctx, event, meta)
	if err != nil {
		return nil, err
	}
	if !usedFacet {
		slog.Warn("stored table-level lineage because the event's SQL could not be analyzed",
			"jobNamespace", event.Job.Namespace,
			"jobName", event.Job.Name,
			"runId", event.Run.RunID,
			"edges", len(lineages),
		)
	}
	return lineages, nil
}

// columnFacetThenTableLineage keeps the output column mapping a producer
// attached for a statement whose SQL named no stored target: dbt, for example,
// compiles a model to its SELECT and states the output mapping on the output
// dataset. An output without a usable column facet falls back to the table-level
// edge between its inputs and the output. usedFacet reports whether any output
// contributed column edges, so the caller warns only when the whole event
// degraded to table-level.
func (p *Processor) columnFacetThenTableLineage(ctx context.Context, event *RunEvent, meta lineageMeta) ([]*store.ColumnLineage, bool, error) {
	lineages := make([]*store.ColumnLineage, 0)
	usedFacet := false
	for i := range event.Outputs {
		output := &event.Outputs[i]
		if hasColumnLineageFacet(output) {
			outputLineages, err := p.processOutputDataset(ctx, output, meta)
			if err != nil {
				return nil, false, errors.Wrapf(err, "failed to process output column lineage facet for %s/%s", output.Namespace, output.Name)
			}
			if len(outputLineages) > 0 {
				lineages = append(lineages, outputLineages...)
				usedFacet = true
				continue
			}
		}

		outputLineages, err := p.processTableLevelLineage(ctx, event.Inputs, output, meta)
		if err != nil {
			return nil, false, errors.Wrapf(err, "failed to process table-level lineage for %s/%s", output.Namespace, output.Name)
		}
		lineages = append(lineages, outputLineages...)
	}
	return lineages, usedFacet, nil
}

// hasColumnLineageFacet reports whether an output dataset carries a usable
// column mapping: either field-level or dataset-level references.
func hasColumnLineageFacet(output *Dataset) bool {
	return output.Facets.ColumnLineage != nil &&
		(len(output.Facets.ColumnLineage.Fields) > 0 || len(output.Facets.ColumnLineage.Dataset) > 0)
}

// facetLineage derives lineage from the datasets and facets the producer
// attached, which is the path for every event that carries no SQL of its own.
func (p *Processor) facetLineage(ctx context.Context, event *RunEvent, meta lineageMeta) ([]*store.ColumnLineage, error) {
	var lineages []*store.ColumnLineage

	for _, output := range event.Outputs {
		hasInputs := len(event.Inputs) > 0

		if hasColumnLineageFacet(&output) {
			outputLineages, err := p.processOutputDataset(ctx, &output, meta)
			if err != nil {
				slog.Error("failed to process OpenLineage output dataset",
					"namespace", output.Namespace,
					"name", output.Name,
					"error", err,
				)
				return nil, errors.Wrapf(err, "failed to process output dataset %s/%s", output.Namespace, output.Name)
			}
			lineages = append(lineages, outputLineages...)
			continue
		}

		if !hasInputs {
			continue
		}

		outputLineages, inferred, err := p.processSchemaInferredLineage(ctx, event.Inputs, &output, meta)
		if err != nil {
			slog.Error("failed to process schema-inferred lineage",
				"namespace", output.Namespace,
				"name", output.Name,
				"error", err,
			)
			return nil, errors.Wrapf(err, "failed to process schema-inferred lineage for %s/%s", output.Namespace, output.Name)
		}
		if inferred {
			lineages = append(lineages, outputLineages...)
			continue
		}

		// Table-level lineage: Airflow and other integrations may emit events
		// with input/output datasets but without column-level detail.
		outputLineages, err = p.processTableLevelLineage(ctx, event.Inputs, &output, meta)
		if err != nil {
			slog.Error("failed to process table-level lineage",
				"namespace", output.Namespace,
				"name", output.Name,
				"error", err,
			)
			return nil, errors.Wrapf(err, "failed to process table-level lineage for %s/%s", output.Namespace, output.Name)
		}
		lineages = append(lineages, outputLineages...)
	}

	return lineages, nil
}

// warnMissingSQLLineage reports an event whose producer attached an SQL facet
// but no datasets at all. That is what a SQL extractor leaves behind when it
// cannot resolve a statement - unqualified table names resolved against the
// wrong default schema is the common cause - and the run record shows only
// "no lineage" without saying why.
func warnMissingSQLLineage(event *RunEvent) {
	if !missingSQLLineage(event) {
		return
	}
	slog.Warn("OpenLineage event carries a SQL facet but no datasets, so no lineage could be extracted",
		"jobNamespace", event.Job.Namespace,
		"jobName", event.Job.Name,
		"runId", event.Run.RunID,
		"hint", "check whether the extracted statement qualifies its tables, since the extractor resolves unqualified names against one default schema",
	)
}

// hasSQLFacet reports whether the event's producer attached SQL of its own.
func hasSQLFacet(event *RunEvent) bool {
	_, ok := event.Job.Facets["sql"]
	return ok
}

// missingSQLLineage reports an event that asked for SQL lineage and produced no
// dataset to derive any from.
func missingSQLLineage(event *RunEvent) bool {
	if len(event.Inputs) > 0 || len(event.Outputs) > 0 {
		return false
	}
	_, ok := event.Job.Facets["sql"]
	return ok
}

func (p *Processor) processOutputDataset(ctx context.Context, output *Dataset, meta lineageMeta) ([]*store.ColumnLineage, error) {
	// Resolve the output dataset
	targetResolved, err := p.resolver.ResolveDataset(ctx, output.Namespace, output.Name)
	if err != nil {
		return nil, errors.Wrap(err, "failed to resolve output dataset")
	}

	var lineages []*store.ColumnLineage

	// Process column-level lineage fields.
	for outputColumn, field := range output.Facets.ColumnLineage.Fields {
		for _, input := range field.InputFields {
			sourceResolved, err := p.resolver.ResolveDataset(ctx, input.Namespace, input.Name)
			if err != nil {
				slog.Warn("failed to resolve input dataset, skipping",
					"namespace", input.Namespace,
					"name", input.Name,
					"error", err,
				)
				continue
			}

			transformation := mapTransformations(input.Transformations)

			lineages = append(lineages, buildColumnLineage(meta, sourceResolved, targetResolved, input.Field, outputColumn, transformation))
		}
	}

	// Process dataset-level lineage references: a field that influences the whole
	// output (a filter, join, grouping or sort) rather than one column. The field
	// is the real source column, and the target column stays empty, because the
	// influence is on the rows the dataset produces, not on any single column.
	for _, dsRef := range output.Facets.ColumnLineage.Dataset {
		sourceResolved, err := p.resolver.ResolveDataset(ctx, dsRef.Namespace, dsRef.Name)
		if err != nil {
			slog.Warn("failed to resolve dataset-level reference, skipping",
				"namespace", dsRef.Namespace,
				"name", dsRef.Name,
				"error", err,
			)
			continue
		}

		lineages = append(lineages, datasetReferenceLineage(meta, sourceResolved, targetResolved, dsRef))
	}

	return lineages, nil
}

// datasetReferenceLineage builds the edge for a dataset-level column lineage
// reference. Such a reference names a field that influences the whole output — a
// filter, join, grouping or sort — so the field is the source column and the
// target column stays empty, because no single output column is derived from it.
func datasetReferenceLineage(meta lineageMeta, sourceResolved, targetResolved *ResolvedDataset, ref ColumnLineageDatasetReference) *store.ColumnLineage {
	return buildColumnLineage(
		meta, sourceResolved, targetResolved,
		ref.Field, "",
		mapTransformations(ref.Transformations),
	)
}

func (p *Processor) processSchemaInferredLineage(ctx context.Context, inputs []Dataset, output *Dataset, meta lineageMeta) ([]*store.ColumnLineage, bool, error) {
	columnPairs, input, inferred := inferSchemaColumnPairs(inputs, output)
	if !inferred {
		return nil, false, nil
	}

	targetResolved, err := p.resolver.ResolveDataset(ctx, output.Namespace, output.Name)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to resolve output dataset")
	}
	sourceResolved, err := p.resolver.ResolveDataset(ctx, input.Namespace, input.Name)
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to resolve input dataset")
	}

	lineages := make([]*store.ColumnLineage, 0, len(columnPairs))
	for _, name := range columnPairs {
		lineages = append(lineages, buildColumnLineage(
			meta,
			sourceResolved,
			targetResolved,
			name,
			name,
			[]model.Transformation{},
		))
	}

	if len(lineages) == 0 {
		return nil, false, nil
	}

	return lineages, true, nil
}

func inferSchemaColumnPairs(inputs []Dataset, output *Dataset) ([]string, Dataset, bool) {
	if len(inputs) != 1 {
		return nil, Dataset{}, false
	}
	if output.Facets.Schema == nil || len(output.Facets.Schema.Fields) == 0 {
		return nil, Dataset{}, false
	}

	input := inputs[0]
	if input.Facets.Schema == nil || len(input.Facets.Schema.Fields) == 0 {
		return nil, Dataset{}, false
	}

	targetColumns := make(map[string]struct{}, len(output.Facets.Schema.Fields))
	for _, field := range output.Facets.Schema.Fields {
		name := strings.TrimSpace(field.Name)
		if name == "" {
			continue
		}
		targetColumns[name] = struct{}{}
	}

	columnPairs := make([]string, 0, len(input.Facets.Schema.Fields))
	for _, field := range input.Facets.Schema.Fields {
		name := strings.TrimSpace(field.Name)
		if name == "" {
			continue
		}
		if _, ok := targetColumns[name]; !ok {
			continue
		}
		columnPairs = append(columnPairs, name)
	}
	if len(columnPairs) == 0 {
		return nil, Dataset{}, false
	}

	return columnPairs, input, true
}

// processTableLevelLineage handles the case where Airflow and similar integrations
// emit COMPLETE events with input/output datasets but without column-level lineage.
func (p *Processor) processTableLevelLineage(ctx context.Context, inputs []Dataset, output *Dataset, meta lineageMeta) ([]*store.ColumnLineage, error) {
	targetResolved, err := p.resolver.ResolveDataset(ctx, output.Namespace, output.Name)
	if err != nil {
		return nil, errors.Wrap(err, "failed to resolve output dataset")
	}

	var lineages []*store.ColumnLineage
	for _, input := range inputs {
		sourceResolved, err := p.resolver.ResolveDataset(ctx, input.Namespace, input.Name)
		if err != nil {
			slog.Warn("failed to resolve input dataset for table-level lineage, skipping",
				"namespace", input.Namespace,
				"name", input.Name,
				"error", err,
			)
			continue
		}

		lineages = append(lineages, buildColumnLineage(meta, sourceResolved, targetResolved, "", "", []model.Transformation{}))
	}

	return lineages, nil
}

func buildLineageMeta(persistedRun *store.OpenLineageRunMessage) lineageMeta {
	return lineageMeta{
		GUID: persistedRun.GUID,
		Type: storepb.MetaType_OPENLINEAGE,
	}
}

// buildColumnLineage builds a stored column-lineage row. The relation type is
// derived from the transformations by the rule every producer shares, so an
// ingested join or aggregation is stored as a join or an aggregation rather than
// as an undifferentiated indirect edge.
func buildColumnLineage(
	meta lineageMeta,
	sourceResolved *ResolvedDataset,
	targetResolved *ResolvedDataset,
	sourceColumn string,
	targetColumn string,
	transformation []model.Transformation,
) *store.ColumnLineage {
	return &store.ColumnLineage{
		MetaGUID:       meta.GUID,
		MetaType:       meta.Type,
		SourceGUID:     sourceResolved.GUID,
		SourceColumn:   sourceColumn,
		SourceType:     sourceResolved.MetaType,
		TargetGUID:     targetResolved.GUID,
		TargetColumn:   targetColumn,
		TargetType:     targetResolved.MetaType,
		RelationType:   model.RelationTypeOf(transformation),
		Transformation: transformation,
	}
}

// mapTransformations converts OpenLineage transforms to our internal Transformation model.
func mapTransformations(transforms []OLTransform) []model.Transformation {
	if len(transforms) == 0 {
		return []model.Transformation{}
	}

	result := make([]model.Transformation, 0, len(transforms))
	for _, t := range transforms {
		if t.Type == "DIRECT" && t.Subtype == "IDENTITY" {
			// An identity facet says the value is the source value, which is what
			// a direct edge without a transformation already means. Keeping a
			// PROJECT here would store a direct relation that carries a
			// transformation, which no other producer does.
			continue
		}
		op := mapOperationType(t.Type, t.Subtype)

		desc := t.Description
		if desc == "" {
			desc = t.Type + "/" + t.Subtype
		}

		result = append(result, model.Transformation{
			Operation:  op,
			Expression: desc,
		})
	}
	return result
}

func mapOperationType(olType, olSubtype string) model.OperationType {
	switch olType {
	case "DIRECT":
		switch olSubtype {
		case "IDENTITY":
			return model.OperationProject
		case "AGGREGATION":
			return model.OperationAggregate
		default:
			return model.OperationFunction
		}
	case "INDIRECT":
		// An indirect field influences the output without its value reaching it,
		// and the subtype names how. Keeping it means an ingested filter, join,
		// grouping or sort edge carries the same operation a SQL analyzer records.
		switch olSubtype {
		case "JOIN":
			return model.OperationJoin
		case "GROUP_BY":
			return model.OperationGroupBy
		case "FILTER":
			return model.OperationFilter
		case "SORT":
			return model.OperationSort
		default:
			return model.OperationProject
		}
	default:
		return model.OperationProject
	}
}

// ParseRunEvent parses a raw JSON payload into a RunEvent.
func ParseRunEvent(data []byte) (*RunEvent, error) {
	var event RunEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return nil, errors.Wrap(err, "failed to parse OpenLineage RunEvent")
	}
	if event.Run.RunID == "" {
		return nil, errors.New("missing run.runId in OpenLineage event")
	}
	if event.EventType == "" {
		return nil, errors.New("missing eventType in OpenLineage event")
	}
	event.RawJSON = data
	return &event, nil
}
