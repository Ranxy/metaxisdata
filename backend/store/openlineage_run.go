package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// defaultOpenLineageListLimit bounds a list query that does not ask for a size of
// its own. An unbounded list would let one request read the whole table.
const defaultOpenLineageListLimit = 5000

// openLineagePageClause renders the LIMIT/OFFSET clause of an OpenLineage list
// query and returns the arguments to bind after startIndex. A caller that does
// not ask for a size gets the default cap, and a negative value is clamped
// because PostgreSQL rejects a negative LIMIT.
func openLineagePageClause(limit, offset *int, startIndex int) (string, []any) {
	effective := defaultOpenLineageListLimit
	if limit != nil {
		effective = *limit
	}
	pageArgs := []any{max(effective, 0)}
	clause := fmt.Sprintf(" LIMIT $%d", startIndex+1)
	if offset != nil {
		pageArgs = append(pageArgs, max(*offset, 0))
		clause += fmt.Sprintf(" OFFSET $%d", startIndex+len(pageArgs))
	}
	return clause, pageArgs
}

// openLineageRunPayloadColumn is what a run query selects for raw_payload. The
// list projection substitutes a NULL so a page of runs never reads (or holds)
// the payloads it returns; only a caller that asked for the payload gets the
// column. Reading it is what made one list request allocate the whole page's
// payload bytes.
func openLineageRunPayloadColumn(includePayload bool) string {
	if includePayload {
		return "raw_payload"
	}
	return "NULL::jsonb AS raw_payload"
}

// openLineageEventComplete is the OpenLineage run state whose row is terminal. A
// later - or redelivered - START or FAIL must not rewrite that row: the finish
// is the last word on the run's state. Its datasets and lineage flag may still
// come from an earlier START, since a bare terminal event carries neither, and
// the payload column always holds the latest event.
const openLineageEventComplete = "COMPLETE"

// OpenLineageRunMessage is the store representation of a persisted OpenLineage
// run. One row holds one run's latest known state, so it is COMPLETE for a run
// that finished and START or FAIL for one that is still going or never got
// there.
type OpenLineageRunMessage struct {
	ID                 int64
	GUID               string
	TaskGUID           string
	RunID              string
	JobNamespace       string
	JobName            string
	JobType            string
	EventType          string
	EventTime          *time.Time
	Producer           string
	Integration        string
	ProcessingType     string
	ParentJobNamespace string
	ParentJobName      string
	ParentRunID        string
	RootJobNamespace   string
	RootJobName        string
	RootRunID          string
	Source             string
	InputCount         int32
	OutputCount        int32
	HasLineage         bool
	RawPayload         []byte
	// AirflowRunLogURL is the payload's airflow facet link, whitelisted at
	// ingestion. It is a column so a list reads the link without the payload.
	AirflowRunLogURL string
	// Datasets are the references this run's payload carried. They are written
	// with the run, in the same transaction, and replaced as a set when the
	// event names any dataset; an event that names none keeps the set the run
	// already reported.
	Datasets  []*OpenLineageRunDatasetMessage
	CreatedAt time.Time
	UpdatedAt time.Time
}

// FindOpenLineageRunMessage is the query filter for persisted OpenLineage runs.
type FindOpenLineageRunMessage struct {
	GUID         *string
	TaskGUID     *string
	RunID        *string
	JobNamespace *string
	JobName      *string
	JobType      *string
	EventType    *string
	HasLineage   *bool
	// Search matches the lowercased substring anywhere in the fields the run
	// list shows, mirroring the free-text box the page used to filter with in
	// the browser.
	Search *string
	// IncludePayload asks for raw_payload as well. The list projection leaves it
	// out by default: a page of runs would otherwise read every payload it
	// holds, which is the amplification this table's list path must not have.
	IncludePayload bool
	Limit          *int
	Offset         *int
}

// OpenLineageRunUpsert is one delivery's persisted outcome. Run is the stored
// row, or the incoming event when retention pruned the refused row between the
// commit and the read-back. Refused reports that the finished run's COMPLETE
// row won, so the event must not derive lineage even when Run carries a
// dataset-bearing payload.
type OpenLineageRunUpsert struct {
	Run     *OpenLineageRunMessage
	Refused bool
}

// UpsertOpenLineageRun persists one OpenLineage run and mirrors it into
// meta_registry_resource.
func (s *Store) UpsertOpenLineageRun(ctx context.Context, run *OpenLineageRunMessage) (OpenLineageRunUpsert, error) {
	persisted, err := s.UpsertOpenLineageRuns(ctx, []*OpenLineageRunMessage{run})
	if err != nil {
		return OpenLineageRunUpsert{}, err
	}
	return persisted[0], nil
}

// UpsertOpenLineageRuns persists several runs in a single transaction, so
// ingesting a batch costs one transaction instead of one per event. A delivery
// that a finished run refuses is reported as that finished run with Refused
// set.
func (s *Store) UpsertOpenLineageRuns(ctx context.Context, runs []*OpenLineageRunMessage) ([]OpenLineageRunUpsert, error) {
	if len(runs) == 0 {
		return nil, nil
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin transaction")
	}
	defer tx.Rollback()

	// Locking the task of every run in the same order keeps two concurrent
	// batches from deadlocking on each other's task rows. The returned slice
	// stays in the caller's order, which callers rely on to match a persisted run
	// with its event.
	upserts := make([]OpenLineageRunUpsert, len(runs))
	// Runs a finished row refused. Their stored row is left untouched, so it is
	// read back once the transaction is committed.
	var refused []int
	// The references each run held before this batch replaced them. The dataset
	// aggregate is folded in after the loop, so every task lock is held before
	// the first dataset lock and the batch's lock order stays global.
	replacements := make([]openLineageRunDatasetReplacement, 0, len(runs))
	// A task's job->dataset edges are the union of its runs' resolved references;
	// rebuild them once after every run of the batch has replaced its references.
	tasksToRebuild := make(map[string]struct{}, len(runs))
	for _, index := range taskLockOrder(runs) {
		run := runs[index]
		// The task lock has to be taken before the previous run is read, so the
		// counters below stay exact under concurrent deliveries.
		task, err := lockOpenLineageTask(ctx, tx, run)
		if err != nil {
			return nil, err
		}
		previous, err := previousRunState(ctx, tx, run)
		if err != nil {
			return nil, err
		}
		if previous.finished() && run.EventType != openLineageEventComplete {
			refused = append(refused, index)
			continue
		}

		var previousRefs []*OpenLineageRunDatasetMessage
		if previous.Existed {
			previousRefs, err = listOpenLineageRunDatasets(ctx, tx, previous.ID)
			if err != nil {
				return nil, err
			}
		}

		// An event that names no dataset at all states nothing about what the run
		// read or wrote: Flink reports its datasets on START and sends every later
		// state without them, so letting a bare RUNNING, COMPLETE or ABORT replace
		// the references would erase the only lineage the run reported. Keep the
		// stored references, counts and lineage flag in that case. An event that
		// names any dataset still replaces the set, so a redelivery that drops a
		// dataset keeps dropping it.
		keepDatasets := len(run.Datasets) == 0 && previous.Existed
		if keepDatasets {
			run.InputCount = previous.InputCount
			run.OutputCount = previous.OutputCount
			run.HasLineage = previous.HasLineage
		}
		if previous.Existed {
			// A later state may omit the job facets that named the integration
			// and processing mode (Flink states them on START only); the run
			// keeps what it already stated instead of blanking them. The job
			// type is inferred before the run is keyed, so this is about the
			// descriptive columns only. Run-scoped facets (parent, root, payload)
			// still follow the latest event: only the job-scoped statement is
			// something a later event cannot restate.
			if run.Integration == "" {
				run.Integration = previous.Integration
			}
			if run.ProcessingType == "" {
				run.ProcessingType = previous.ProcessingType
			}
		}

		runPersisted, err := upsertOpenLineageRunImpl(ctx, tx, run)
		if err != nil {
			return nil, err
		}
		if keepDatasets {
			replacements = append(replacements, openLineageRunDatasetReplacement{Old: previousRefs, New: previousRefs})
		} else {
			if err := replaceOpenLineageRunDatasets(ctx, tx, runPersisted.ID, run.Datasets); err != nil {
				return nil, err
			}
			replacements = append(replacements, openLineageRunDatasetReplacement{Old: previousRefs, New: run.Datasets})
		}

		updatedTask, err := s.applyOpenLineageRun(ctx, tx, task, runPersisted, previous.Existed, previous.HasLineage)
		if err != nil {
			return nil, err
		}

		if err := s.upsertOpenLineageRunMetaRegistry(ctx, tx, runPersisted); err != nil {
			return nil, err
		}
		if err := s.upsertOpenLineageTaskMetaRegistry(ctx, tx, updatedTask); err != nil {
			return nil, err
		}
		upserts[index] = OpenLineageRunUpsert{Run: runPersisted}
		tasksToRebuild[run.TaskGUID] = struct{}{}
	}

	if len(tasksToRebuild) > 0 {
		taskGUIDs := make([]string, 0, len(tasksToRebuild))
		for taskGUID := range tasksToRebuild {
			taskGUIDs = append(taskGUIDs, taskGUID)
		}
		slices.Sort(taskGUIDs)
		if _, err := rebuildOpenLineageTaskLineageAt(ctx, tx, taskGUIDs); err != nil {
			return nil, err
		}
	}

	if err := applyOpenLineageDatasetDeltas(ctx, tx, replacements); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit transaction")
	}

	for _, index := range refused {
		run := runs[index]
		stored, err := s.GetOpenLineageRun(ctx, &FindOpenLineageRunMessage{
			JobNamespace: &run.JobNamespace,
			JobName:      &run.JobName,
			JobType:      &run.JobType,
			RunID:        &run.RunID,
		})
		if err != nil {
			return nil, errors.Wrap(err, "failed to read the run a finished run refused")
		}
		if stored == nil {
			// Retention pruned the row between the commit and this read, so the
			// delivery that lost is reported as Run with Refused set, so it
			// still cannot derive lineage for a run that no longer exists.
			stored = run
		}
		upserts[index] = OpenLineageRunUpsert{Run: stored, Refused: true}
	}

	return upserts, nil
}

// taskLockOrder returns the indexes of runs ordered by task GUID. Every writer
// locks its tasks in this order, so two batches cannot deadlock on each other's
// task rows. The stable sort keeps runs of one task in their original order.
func taskLockOrder(runs []*OpenLineageRunMessage) []int {
	order := make([]int, len(runs))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return strings.Compare(runs[a].TaskGUID, runs[b].TaskGUID)
	})
	return order
}

// previousRun is the stored state of the run a delivery replaces.
type previousRun struct {
	ID             int64
	Existed        bool
	HasLineage     bool
	EventType      string
	InputCount     int32
	OutputCount    int32
	Integration    string
	ProcessingType string
}

// finished reports whether the stored run already reached its final state. A
// finished run is terminal: no later delivery may rewrite its row, because the
// row holds the payload its lineage came from.
func (p previousRun) finished() bool {
	return p.Existed && p.EventType == openLineageEventComplete
}

// previousRunState reports the state, lineage flag, counts and job-scoped
// metadata of the run this one replaces, and whether such a run already
// existed. It must be called while the task row is locked.
func previousRunState(ctx context.Context, tx *sql.Tx, run *OpenLineageRunMessage) (previousRun, error) {
	var previous previousRun
	if err := tx.QueryRowContext(ctx, `
		SELECT id, has_lineage, event_type, input_count, output_count, integration, processing_type
		FROM openlineage_run
		WHERE job_namespace = $1 AND job_name = $2 AND job_type = $3 AND run_id = $4
	`, run.JobNamespace, run.JobName, run.JobType, run.RunID).Scan(
		&previous.ID, &previous.HasLineage, &previous.EventType, &previous.InputCount, &previous.OutputCount,
		&previous.Integration, &previous.ProcessingType,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return previousRun{}, nil
		}
		return previousRun{}, errors.Wrap(err, "failed to read the previous openlineage run")
	}
	previous.Existed = true
	return previous, nil
}

func upsertOpenLineageRunImpl(ctx context.Context, tx *sql.Tx, run *OpenLineageRunMessage) (*OpenLineageRunMessage, error) {
	var eventTime any
	if run.EventTime != nil {
		eventTime = *run.EventTime
	}

	var persisted OpenLineageRunMessage
	var rawPayload []byte
	var persistedEventTime sql.NullTime
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO openlineage_run (
			guid,
			task_guid,
			run_id,
			job_namespace,
			job_name,
			job_type,
			event_type,
			event_time,
			producer,
			integration,
			processing_type,
			parent_job_namespace,
			parent_job_name,
			parent_run_id,
			root_job_namespace,
			root_job_name,
			root_run_id,
			source,
			input_count,
			output_count,
			has_lineage,
			raw_payload,
			airflow_run_log_url
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23)
		ON CONFLICT (job_namespace, job_name, job_type, run_id) DO UPDATE SET
			guid = EXCLUDED.guid,
			task_guid = EXCLUDED.task_guid,
			event_type = EXCLUDED.event_type,
			event_time = EXCLUDED.event_time,
			producer = EXCLUDED.producer,
			integration = EXCLUDED.integration,
			processing_type = EXCLUDED.processing_type,
			parent_job_namespace = EXCLUDED.parent_job_namespace,
			parent_job_name = EXCLUDED.parent_job_name,
			parent_run_id = EXCLUDED.parent_run_id,
			root_job_namespace = EXCLUDED.root_job_namespace,
			root_job_name = EXCLUDED.root_job_name,
			root_run_id = EXCLUDED.root_run_id,
			source = EXCLUDED.source,
			input_count = EXCLUDED.input_count,
			output_count = EXCLUDED.output_count,
			has_lineage = EXCLUDED.has_lineage,
			raw_payload = EXCLUDED.raw_payload,
			airflow_run_log_url = EXCLUDED.airflow_run_log_url,
			updated_at = NOW()
		RETURNING
			id,
			guid,
			task_guid,
			run_id,
			job_namespace,
			job_name,
			job_type,
			event_type,
			event_time,
			producer,
			integration,
			processing_type,
			parent_job_namespace,
			parent_job_name,
			parent_run_id,
			root_job_namespace,
			root_job_name,
			root_run_id,
			source,
			input_count,
			output_count,
			has_lineage,
			raw_payload,
			airflow_run_log_url,
			created_at,
			updated_at
	`, run.GUID, run.TaskGUID, run.RunID, run.JobNamespace, run.JobName, run.JobType, run.EventType, eventTime, run.Producer, run.Integration, run.ProcessingType, run.ParentJobNamespace, run.ParentJobName, run.ParentRunID, run.RootJobNamespace, run.RootJobName, run.RootRunID, run.Source, run.InputCount, run.OutputCount, run.HasLineage, run.RawPayload, run.AirflowRunLogURL).Scan(
		&persisted.ID,
		&persisted.GUID,
		&persisted.TaskGUID,
		&persisted.RunID,
		&persisted.JobNamespace,
		&persisted.JobName,
		&persisted.JobType,
		&persisted.EventType,
		&persistedEventTime,
		&persisted.Producer,
		&persisted.Integration,
		&persisted.ProcessingType,
		&persisted.ParentJobNamespace,
		&persisted.ParentJobName,
		&persisted.ParentRunID,
		&persisted.RootJobNamespace,
		&persisted.RootJobName,
		&persisted.RootRunID,
		&persisted.Source,
		&persisted.InputCount,
		&persisted.OutputCount,
		&persisted.HasLineage,
		&rawPayload,
		&persisted.AirflowRunLogURL,
		&persisted.CreatedAt,
		&persisted.UpdatedAt,
	); err != nil {
		return nil, errors.Wrap(err, "failed to upsert openlineage run")
	}
	if persistedEventTime.Valid {
		t := persistedEventTime.Time
		persisted.EventTime = &t
	}
	persisted.RawPayload = rawPayload
	return &persisted, nil
}

func (s *Store) upsertOpenLineageRunMetaRegistry(ctx context.Context, tx *sql.Tx, run *OpenLineageRunMessage) error {
	key := MetaGUIDKey{GUID: run.GUID, ObjectType: storepb.MetaType_OPENLINEAGE}
	if err := s.mirrorMetaRegistryAt(ctx, tx, key, buildOpenLineageRunStoredMetadata(run), time.Now().UTC()); err != nil {
		return errors.Wrap(err, "failed to mirror openlineage run into meta registry")
	}
	return nil
}

// GetOpenLineageRun returns one persisted run or nil if none exists.
func (s *Store) GetOpenLineageRun(ctx context.Context, find *FindOpenLineageRunMessage) (*OpenLineageRunMessage, error) {
	list, err := s.ListOpenLineageRun(ctx, find)
	if err != nil {
		return nil, err
	}
	return oneOrNone(list, find, "OpenLineage runs")
}

// ListOpenLineageRun lists persisted OpenLineage runs matching the filter.
func (s *Store) ListOpenLineageRun(ctx context.Context, find *FindOpenLineageRunMessage) ([]*OpenLineageRunMessage, error) {
	if err := requireFind(find, "OpenLineage run"); err != nil {
		return nil, err
	}
	where, args := []string{"TRUE"}, []any{}
	if v := find.GUID; v != nil {
		where, args = append(where, fmt.Sprintf("guid = $%d", len(args)+1)), append(args, *v)
	}
	if v := find.TaskGUID; v != nil {
		where, args = append(where, fmt.Sprintf("task_guid = $%d", len(args)+1)), append(args, *v)
	}
	if v := find.RunID; v != nil {
		where, args = append(where, fmt.Sprintf("run_id = $%d", len(args)+1)), append(args, *v)
	}
	if v := find.JobNamespace; v != nil {
		where, args = append(where, fmt.Sprintf("job_namespace = $%d", len(args)+1)), append(args, *v)
	}
	if v := find.JobName; v != nil {
		where, args = append(where, fmt.Sprintf("job_name = $%d", len(args)+1)), append(args, *v)
	}
	if v := find.JobType; v != nil {
		where, args = append(where, fmt.Sprintf("job_type = $%d", len(args)+1)), append(args, *v)
	}
	if v := find.EventType; v != nil {
		where, args = append(where, fmt.Sprintf("event_type = $%d", len(args)+1)), append(args, *v)
	}
	if v := find.HasLineage; v != nil {
		if *v {
			where = append(where, "has_lineage = TRUE")
		} else {
			where = append(where, "has_lineage = FALSE")
		}
	}
	// POSITION rather than ILIKE so a search string is a literal substring: the
	// browser filter this replaces treated % and _ as ordinary characters.
	if v := find.Search; v != nil {
		where = append(where, fmt.Sprintf(
			`POSITION(lower($%d) IN lower(concat_ws(' ', job_name, job_namespace, run_id, event_type, producer, source))) > 0`,
			len(args)+1,
		))
		args = append(args, *v)
	}

	// The list projection omits raw_payload unless the caller asked for it.
	payloadColumn := openLineageRunPayloadColumn(find.IncludePayload)

	query := `
		SELECT
			id,
			guid,
			task_guid,
			run_id,
			job_namespace,
			job_name,
			job_type,
			event_type,
			event_time,
			producer,
			integration,
			processing_type,
			parent_job_namespace,
			parent_job_name,
			parent_run_id,
			root_job_namespace,
			root_job_name,
			root_run_id,
			source,
			input_count,
			output_count,
			has_lineage,
			` + payloadColumn + `,
			airflow_run_log_url,
			created_at,
			updated_at
		FROM openlineage_run
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY event_time DESC NULLS LAST, id DESC`
	pageClause, pageArgs := openLineagePageClause(find.Limit, find.Offset, len(args))
	query += pageClause
	args = append(args, pageArgs...)

	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to query openlineage runs")
	}
	defer rows.Close()

	var result []*OpenLineageRunMessage
	for rows.Next() {
		var msg OpenLineageRunMessage
		var eventTime sql.NullTime
		var rawPayload []byte
		if err := rows.Scan(
			&msg.ID,
			&msg.GUID,
			&msg.TaskGUID,
			&msg.RunID,
			&msg.JobNamespace,
			&msg.JobName,
			&msg.JobType,
			&msg.EventType,
			&eventTime,
			&msg.Producer,
			&msg.Integration,
			&msg.ProcessingType,
			&msg.ParentJobNamespace,
			&msg.ParentJobName,
			&msg.ParentRunID,
			&msg.RootJobNamespace,
			&msg.RootJobName,
			&msg.RootRunID,
			&msg.Source,
			&msg.InputCount,
			&msg.OutputCount,
			&msg.HasLineage,
			&rawPayload,
			&msg.AirflowRunLogURL,
			&msg.CreatedAt,
			&msg.UpdatedAt,
		); err != nil {
			return nil, errors.Wrap(err, "failed to scan openlineage run")
		}
		if eventTime.Valid {
			t := eventTime.Time
			msg.EventTime = &t
		}
		msg.RawPayload = rawPayload
		result = append(result, &msg)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "rows iteration error")
	}
	return result, nil
}

// buildOpenLineageRunStoredMetadata builds the run's registry snapshot: what the
// run is, not what its payload yielded. The counts and the row's timestamps stay
// in the run table, so a redelivery of the same state fingerprints the same
// instead of adding a registry version for a run that did not change.
func buildOpenLineageRunStoredMetadata(run *OpenLineageRunMessage) *storepb.StoredMetadata {
	summary := &storepb.OpenLineageRunSummary{
		Guid:               run.GUID,
		TaskGuid:           run.TaskGUID,
		RunId:              run.RunID,
		JobNamespace:       run.JobNamespace,
		JobName:            run.JobName,
		JobType:            run.JobType,
		EventType:          run.EventType,
		Producer:           run.Producer,
		Source:             run.Source,
		Integration:        run.Integration,
		ProcessingType:     run.ProcessingType,
		ParentJobNamespace: run.ParentJobNamespace,
		ParentJobName:      run.ParentJobName,
		ParentRunId:        run.ParentRunID,
		RootJobNamespace:   run.RootJobNamespace,
		RootJobName:        run.RootJobName,
		RootRunId:          run.RootRunID,
	}
	if run.EventTime != nil {
		summary.EventTime = timestamppb.New(*run.EventTime)
	}

	return &storepb.StoredMetadata{
		Type: &storepb.StoredMetadata_OpenlineageRunSummary{
			OpenlineageRunSummary: summary,
		},
	}
}
