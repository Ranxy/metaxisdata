package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	clog "github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/audit"
	"github.com/Ranxy/metaxisdata/backend/component/notification"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/plugin/lineage"
	"github.com/Ranxy/metaxisdata/backend/plugin/openlineage"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	maxOpenLineageBodySize = 8 << 20 // 8MiB
	// maxOpenLineageBatchEvents bounds the work one request may ask for. The
	// body limit alone is not enough: a minimal event is well under 100 bytes,
	// so a single 8MiB body can still carry tens of thousands of them.
	maxOpenLineageBatchEvents = 1000
	// maxOpenLineageSchemaFacetBytes bounds the schema facet stored with one
	// dataset reference, and maxOpenLineageColumnLineageFieldsBytes bounds the
	// column names stored with it. The dataset detail reads (and detoasts) the
	// facets of the references it considers, so one facet must not be able to
	// make that read unbounded. A facet past its cap keeps the entries that fit.
	maxOpenLineageSchemaFacetBytes         = 64 << 10
	maxOpenLineageColumnLineageFieldsBytes = 32 << 10
)

// OpenLineageNotifier is what an ingestion failure is reported through: the
// requests this handler refuses, and the datasets the resolver could not match to
// an instance. *notification.Service is the production implementation; the
// interface keeps the handler testable without a database.
type OpenLineageNotifier interface {
	SendToWorkspaceAdmins(ctx context.Context, message *storepb.Notification) error
	ReportUnmatchedNamespace(ctx context.Context, namespace, dataset string)
}

// OpenLineageHandler handles OpenLineage event ingestion via HTTP.
type OpenLineageHandler struct {
	store          *store.Store
	processor      *openlineage.Processor
	trustedProxies []string
	// notifier reports refused and failed requests to the workspace
	// administrators. Ingestion is a machine credential's traffic, so there is no
	// user to tell; a nil notifier leaves the log as the only record.
	notifier OpenLineageNotifier
	// metrics records ingestion outcomes; a nil value disables instrumentation.
	metrics *metrics.Metrics
}

// NewOpenLineageHandler creates a new OpenLineageHandler. trustedProxies is the
// list of peers whose forwarding headers the audit record may believe.
func NewOpenLineageHandler(s *store.Store, trustedProxies []string, lineageAnalyzer *lineage.Analyzer, notifier OpenLineageNotifier, m *metrics.Metrics) *OpenLineageHandler {
	return &OpenLineageHandler{
		store:          s,
		processor:      openlineage.NewProcessor(s, lineageAnalyzer, notifier, m),
		trustedProxies: trustedProxies,
		notifier:       notifier,
		metrics:        m,
	}
}

// ingestionFailure is one request that ended without producing lineage: a refused
// event, an over-limit body, or a server-side failure. Every such branch of this
// handler goes through reportIngestionFailure, so a producer whose events are
// being dropped is visible to whoever operates the deployment instead of only in
// the log.
type ingestionFailure struct {
	key    *store.OpenLineageAPIKeyMessage
	kind   storepb.OpenLineageFailureKind
	status int
	body   any
	cause  error
	// The identifiers the request carried, when it parsed far enough to have them.
	namespace string
	job       string
	runID     string
	received  int
	failed    int
}

// Ingestion failure kinds that have no storepb equivalent. A request without a
// usable key is refused before any event is parsed, so it never carries a stored
// kind; the rate limiter refuses the rest before this handler sees them.
const (
	openLineageFailureKindAuth = "auth"
)

// OpenLineageIngestRouteLabel renders an ingestion route as a bounded label value.
// A batch and a single event share one handler, so the path suffix is what tells
// them apart.
func OpenLineageIngestRouteLabel(route string) string {
	if strings.HasSuffix(route, "/batch") {
		return metrics.IngestRouteBatch
	}
	return metrics.IngestRouteEvent
}

// openLineageFailureKindLabel renders a stored failure kind as a lowercase label
// value. The values are bounded by the storepb enum, and an unknown one collapses
// to "unspecified" so the label set cannot grow with stored data.
func openLineageFailureKindLabel(kind storepb.OpenLineageFailureKind) string {
	switch kind {
	case storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_INVALID_EVENT:
		return "invalid_event"
	case storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_LIMIT_EXCEEDED:
		return "limit_exceeded"
	case storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_SCOPE_MISMATCH:
		return "scope_mismatch"
	case storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_PERSIST_FAILED:
		return "persist_failed"
	case storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_PROCESS_FAILED:
		return "process_failed"
	case storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_NAMESPACE_UNMAPPED:
		return "namespace_unmapped"
	case storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_UNSPECIFIED:
		return "unspecified"
	default:
		return "unspecified"
	}
}

// reportIngestionFailure notifies the workspace administrators, then writes the
// HTTP response. One call site per branch keeps "every refused request reaches an
// inbox" a property of the code rather than of a reviewer's checklist. It is also
// the one place every refused request is counted, except the two authentication
// branches and the rate-limited requests, which are counted at their own sites.
func (h *OpenLineageHandler) reportIngestionFailure(c echo.Context, failure ingestionFailure) error {
	h.metrics.CountOpenLineageIngestFailure(openLineageFailureKindLabel(failure.kind), OpenLineageIngestRouteLabel(c.Path()))
	h.notifyIngestionFailure(c.Request().Context(), failure)
	return c.JSON(failure.status, failure.body)
}

// notifyIngestionFailure reports one failure. The message is deduplicated by the
// hour, and its subject is the event's namespace when the request named one and the
// ingestion key otherwise, so one misbehaving producer cannot fill the inbox.
func (h *OpenLineageHandler) notifyIngestionFailure(ctx context.Context, failure ingestionFailure) {
	if h.notifier == nil {
		return
	}

	detail := &storepb.OpenLineageDetail{
		Kind:          failure.kind,
		Namespace:     failure.namespace,
		Job:           failure.job,
		RunId:         failure.runID,
		ReceivedCount: int32(failure.received),
		FailedCount:   int32(failure.failed),
	}
	if failure.cause != nil {
		detail.Error = failure.cause.Error()
	}
	if failure.key != nil {
		detail.ApiKey = failure.key.MaskedKey
	}

	// A request this server could not handle is an outage; a request it refused is
	// a producer or key problem the administrator still has to fix.
	severity := storepb.NotificationSeverity_NOTIFICATION_SEVERITY_WARNING
	if failure.status >= http.StatusInternalServerError {
		severity = storepb.NotificationSeverity_NOTIFICATION_SEVERITY_ERROR
	}
	message := notification.OpenLineageMessage(severity, detail)

	subject := failure.namespace
	if subject == "" {
		subject = fmt.Sprintf("key/%d", failure.key.ID)
	}
	message.DedupeKey = notification.DedupeKey(
		"openlineage",
		subject+":"+failure.kind.String(),
		time.Now(),
		notification.BackgroundFailureWindow,
	)

	if err := h.notifier.SendToWorkspaceAdmins(ctx, message); err != nil {
		notification.LogFailure(err, slog.String("kind", failure.kind.String()))
	}
}

// RegisterRoutes registers the OpenLineage HTTP routes on the echo instance.
func (h *OpenLineageHandler) RegisterRoutes(g *echo.Group) {
	g.POST("", h.receiveEvent)
	g.POST("/batch", h.receiveEvent)
}

func (h *OpenLineageHandler) receiveEvent(c echo.Context) error {
	started := time.Now()

	// Validate API key. These two refusals happen before an event exists, so they
	// have no reportIngestionFailure branch and are counted here.
	apiKey := ExtractIngestionKey(c.Request())
	if apiKey == "" {
		h.metrics.CountOpenLineageIngestFailure(openLineageFailureKindAuth, OpenLineageIngestRouteLabel(c.Path()))
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "missing or invalid Authorization header"})
	}

	keyMessage, err := h.store.ValidateOpenLineageAPIKey(c.Request().Context(), apiKey)
	if err != nil {
		h.metrics.CountOpenLineageIngestFailure(openLineageFailureKindAuth, OpenLineageIngestRouteLabel(c.Path()))
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "invalid API key"})
	}

	// Ingestion is a plain Echo route and never reaches the Connect audit
	// interceptor, so the handler records the request itself.
	err = h.handleIngestion(c, keyMessage)
	h.auditIngestion(c.Request().Context(), c, keyMessage, started, c.Response().Status)
	return err
}

// handleIngestion reads, validates and persists one ingestion request.
func (h *OpenLineageHandler) handleIngestion(c echo.Context, keyMessage *store.OpenLineageAPIKeyMessage) error {
	route := OpenLineageIngestRouteLabel(c.Path())
	// Read body with size limit.
	body, tooLarge, err := readBodyLimited(c.Request().Body)
	if err != nil {
		return h.reportIngestionFailure(c, ingestionFailure{
			key:    keyMessage,
			kind:   storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_INVALID_EVENT,
			status: http.StatusBadRequest,
			body:   map[string]string{"error": "failed to read request body"},
			cause:  err,
		})
	}
	if tooLarge {
		limitErr := fmt.Errorf("request body exceeds %d bytes", maxOpenLineageBodySize)
		return h.reportIngestionFailure(c, ingestionFailure{
			key:    keyMessage,
			kind:   storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_LIMIT_EXCEEDED,
			status: http.StatusRequestEntityTooLarge,
			body: map[string]any{
				"error": limitErr.Error(),
				"limit": maxOpenLineageBodySize,
			},
			cause: limitErr,
		})
	}

	// Detect whether the payload is a single event or a batch (JSON array).
	trimmed := bytes.TrimLeft(body, " \t\n\r")
	if len(trimmed) > 0 && trimmed[0] == '[' {
		return h.processBatchEvents(c, body, keyMessage)
	}

	event, err := openlineage.ParseRunEvent(body)
	if err != nil {
		slog.Warn("invalid OpenLineage event", "error", err)
		h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultRejected, metrics.IngestReasonParse, 1)
		return h.reportIngestionFailure(c, ingestionFailure{
			key:    keyMessage,
			kind:   storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_INVALID_EVENT,
			status: http.StatusBadRequest,
			body:   map[string]string{"error": err.Error()},
			cause:  err,
		})
	}
	if err := openlineage.ValidateEventLimits(event); err != nil {
		slog.Warn("OpenLineage event exceeds the ingestion limits", "error", err)
		h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultRejected, metrics.IngestReasonLimits, 1)
		failure := ingestionFailure{
			key:       keyMessage,
			kind:      storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_INVALID_EVENT,
			status:    http.StatusBadRequest,
			body:      map[string]string{"error": err.Error()},
			cause:     err,
			namespace: event.Job.Namespace,
			job:       event.Job.Name,
			runID:     event.Run.RunID,
			received:  1,
			failed:    1,
		}
		if errors.Is(err, openlineage.ErrEventTooLarge) {
			failure.kind = storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_LIMIT_EXCEEDED
			failure.status = http.StatusRequestEntityTooLarge
			failure.body = map[string]any{
				"error": err.Error(),
				"limit": openlineage.MaxEventSize,
			}
		}
		return h.reportIngestionFailure(c, failure)
	}
	if !eventWithinScope(event, keyMessage.ScopeNamespace) {
		scopeErr := errors.New("API key is not scoped to this OpenLineage namespace")
		h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultRejected, metrics.IngestReasonScope, 1)
		return h.reportIngestionFailure(c, ingestionFailure{
			key:       keyMessage,
			kind:      storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_SCOPE_MISMATCH,
			status:    http.StatusForbidden,
			body:      map[string]string{"error": scopeErr.Error()},
			cause:     scopeErr,
			namespace: event.Job.Namespace,
			job:       event.Job.Name,
			runID:     event.Run.RunID,
			received:  1,
			failed:    1,
		})
	}

	failed := ingestionFailure{
		key:       keyMessage,
		status:    http.StatusInternalServerError,
		namespace: event.Job.Namespace,
		job:       event.Job.Name,
		runID:     event.Run.RunID,
		received:  1,
		failed:    1,
	}

	run := h.runMessageForEvent(event)
	if err := h.processor.ResolveRunDatasets(c.Request().Context(), run); err != nil {
		slog.Error("failed to resolve OpenLineage event datasets", "runId", event.Run.RunID, "error", err)
		h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultRejected, metrics.IngestReasonPersist, 1)
		failed.kind = storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_PERSIST_FAILED
		failed.body = map[string]string{"error": "failed to persist event"}
		failed.cause = err
		return h.reportIngestionFailure(c, failed)
	}
	persistedRun, err := h.store.UpsertOpenLineageRun(c.Request().Context(), run)
	if err != nil {
		slog.Error("failed to persist OpenLineage event", "runId", event.Run.RunID, "error", err)
		h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultRejected, metrics.IngestReasonPersist, 1)
		failed.kind = storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_PERSIST_FAILED
		failed.body = map[string]string{"error": "failed to persist event"}
		failed.cause = err
		return h.reportIngestionFailure(c, failed)
	}

	processStarted := time.Now()
	processErr := h.processor.ProcessRunEvent(c.Request().Context(), event, persistedRun.Run, persistedRun.Refused)
	h.metrics.ObserveOpenLineageProcessDuration(route, time.Since(processStarted))
	if processErr != nil {
		slog.Error("failed to process OpenLineage event", "runId", event.Run.RunID, "error", processErr)
		h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultRejected, metrics.IngestReasonProcess, 1)
		failed.kind = storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_PROCESS_FAILED
		failed.body = map[string]string{"error": "failed to process event"}
		failed.cause = processErr
		return h.reportIngestionFailure(c, failed)
	}
	h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultAccepted, metrics.IngestReasonNone, 1)

	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}

func (h *OpenLineageHandler) processBatchEvents(c echo.Context, body []byte, keyMessage *store.OpenLineageAPIKeyMessage) error {
	route := OpenLineageIngestRouteLabel(c.Path())
	var rawEvents []json.RawMessage
	if err := json.Unmarshal(body, &rawEvents); err != nil {
		return h.reportIngestionFailure(c, ingestionFailure{
			key:    keyMessage,
			kind:   storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_INVALID_EVENT,
			status: http.StatusBadRequest,
			body:   map[string]string{"error": "failed to parse event array"},
			cause:  err,
		})
	}
	if len(rawEvents) == 0 {
		emptyErr := errors.New("empty event array")
		return h.reportIngestionFailure(c, ingestionFailure{
			key:    keyMessage,
			kind:   storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_INVALID_EVENT,
			status: http.StatusBadRequest,
			body:   map[string]string{"error": emptyErr.Error()},
			cause:  emptyErr,
		})
	}
	if len(rawEvents) > maxOpenLineageBatchEvents {
		limitErr := fmt.Errorf("batch exceeds %d events", maxOpenLineageBatchEvents)
		return h.reportIngestionFailure(c, ingestionFailure{
			key:      keyMessage,
			kind:     storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_LIMIT_EXCEEDED,
			status:   http.StatusRequestEntityTooLarge,
			body:     map[string]any{"error": limitErr.Error(), "limit": maxOpenLineageBatchEvents},
			cause:    limitErr,
			received: len(rawEvents),
			failed:   len(rawEvents),
		})
	}
	// An event over the per-event size limit refuses the whole batch, the same
	// way an over-limit body does: the size is a property of the transport, not
	// of the event's validity.
	for i, raw := range rawEvents {
		if len(raw) > openlineage.MaxEventSize {
			sizeErr := fmt.Errorf("event %d exceeds %d bytes", i, openlineage.MaxEventSize)
			return h.reportIngestionFailure(c, ingestionFailure{
				key:      keyMessage,
				kind:     storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_LIMIT_EXCEEDED,
				status:   http.StatusRequestEntityTooLarge,
				body:     map[string]any{"error": sizeErr.Error(), "index": i, "limit": openlineage.MaxEventSize},
				cause:    sizeErr,
				received: len(rawEvents),
				failed:   len(rawEvents),
			})
		}
	}

	// Parse everything before writing anything, so a scoped key is rejected as a
	// whole request rather than half-applied.
	var events []*openlineage.RunEvent
	invalid := 0
	var firstErr error
	for i, raw := range rawEvents {
		event, err := openlineage.ParseRunEvent(raw)
		if err != nil {
			slog.Warn("skipping invalid event in batch", "index", i, "error", err)
			h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultRejected, metrics.IngestReasonParse, 1)
			invalid++
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := openlineage.ValidateEventLimits(event); err != nil {
			slog.Warn("skipping oversized event in batch", "index", i, "error", err)
			h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultRejected, metrics.IngestReasonLimits, 1)
			invalid++
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if !eventWithinScope(event, keyMessage.ScopeNamespace) {
			scopeErr := errors.New("API key is not scoped to this OpenLineage namespace")
			h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultRejected, metrics.IngestReasonScope, 1)
			return h.reportIngestionFailure(c, ingestionFailure{
				key:       keyMessage,
				kind:      storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_SCOPE_MISMATCH,
				status:    http.StatusForbidden,
				body:      map[string]any{"error": scopeErr.Error(), "index": i},
				cause:     scopeErr,
				namespace: event.Job.Namespace,
				job:       event.Job.Name,
				runID:     event.Run.RunID,
				received:  len(rawEvents),
				failed:    len(rawEvents),
			})
		}
		events = append(events, event)
	}

	ctx := c.Request().Context()
	runs := make([]*store.OpenLineageRunMessage, len(events))
	for i, event := range events {
		runs[i] = h.runMessageForEvent(event)
	}
	for i, event := range events {
		if err := h.processor.ResolveRunDatasets(ctx, runs[i]); err != nil {
			slog.Error("failed to resolve batch OpenLineage event datasets", "index", i, "runId", event.Run.RunID, "error", err)
			h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultRejected, metrics.IngestReasonPersist, len(events))
			return h.reportIngestionFailure(c, ingestionFailure{
				key:      keyMessage,
				kind:     storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_PERSIST_FAILED,
				status:   http.StatusInternalServerError,
				body:     map[string]any{"status": "error", "error": "failed to persist event", "processed": 0, "failed": invalid + len(events)},
				cause:    err,
				received: len(rawEvents),
				failed:   invalid + len(events),
			})
		}
	}

	// One transaction for the whole batch: a per-event transaction was the
	// dominant cost of ingesting a batch.
	upserts, err := h.store.UpsertOpenLineageRuns(ctx, runs)
	if err != nil {
		slog.Error("failed to persist batch events", "events", len(runs), "error", err)
		h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultRejected, metrics.IngestReasonPersist, len(events))
		return h.reportIngestionFailure(c, ingestionFailure{
			key:      keyMessage,
			kind:     storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_PERSIST_FAILED,
			status:   http.StatusInternalServerError,
			body:     map[string]any{"status": "error", "error": err.Error(), "processed": 0, "failed": invalid + len(events)},
			cause:    err,
			received: len(rawEvents),
			failed:   invalid + len(events),
		})
	}
	processed, failed := 0, 0
	for i, event := range events {
		processStarted := time.Now()
		processErr := h.processor.ProcessRunEvent(ctx, event, upserts[i].Run, upserts[i].Refused)
		h.metrics.ObserveOpenLineageProcessDuration(route, time.Since(processStarted))
		if processErr != nil {
			slog.Error("failed to process batch event", "index", i, "runId", event.Run.RunID, "error", processErr)
			h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultRejected, metrics.IngestReasonProcess, 1)
			failed++
			if firstErr == nil {
				firstErr = processErr
			}
			continue
		}
		h.metrics.AddOpenLineageIngestEvents(route, metrics.IngestResultAccepted, metrics.IngestReasonNone, 1)
		processed++
	}

	// The old handler answered 200 as long as one event succeeded, so dropped
	// events were invisible and the producer never retried them.
	if invalid+failed == 0 {
		return c.JSON(http.StatusOK, map[string]any{"status": "ok", "processed": processed, "failed": 0})
	}
	if processed == 0 && failed == 0 {
		// Every event was unparseable: resending the same body cannot help.
		return h.reportIngestionFailure(c, ingestionFailure{
			key:      keyMessage,
			kind:     storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_INVALID_EVENT,
			status:   http.StatusBadRequest,
			body:     map[string]any{"error": "no event in the batch could be parsed", "processed": 0, "failed": invalid},
			cause:    firstErr,
			received: len(rawEvents),
			failed:   invalid,
		})
	}
	// Some events made it and some did not: the ones that did are the reason this
	// is a server-side failure rather than a refusal.
	return h.reportIngestionFailure(c, ingestionFailure{
		key:      keyMessage,
		kind:     storepb.OpenLineageFailureKind_OPENLINEAGE_FAILURE_KIND_PROCESS_FAILED,
		status:   http.StatusInternalServerError,
		body:     map[string]any{"status": "error", "error": firstErr.Error(), "processed": processed, "failed": invalid + failed},
		cause:    firstErr,
		received: len(rawEvents),
		failed:   invalid + failed,
	})
}

// readBodyLimited reads at most maxOpenLineageBodySize bytes and reports whether
// the body was larger, so an oversized request is refused instead of being
// silently truncated into a parse error.
func readBodyLimited(r io.Reader) ([]byte, bool, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxOpenLineageBodySize+1))
	if err != nil {
		return nil, false, err
	}
	if len(body) > maxOpenLineageBodySize {
		return nil, true, nil
	}
	return body, false, nil
}

// eventWithinScope reports whether a scoped key may submit this event. A key is
// scoped to one OpenLineage namespace, and every namespace in the event -- the
// job plus each input and output dataset -- must match it.
func eventWithinScope(event *openlineage.RunEvent, scope string) bool {
	if scope == "" {
		return true
	}
	if event.Job.Namespace != scope {
		return false
	}
	for _, dataset := range event.Inputs {
		if dataset.Namespace != scope {
			return false
		}
	}
	for _, dataset := range event.Outputs {
		if dataset.Namespace != scope {
			return false
		}
	}
	return true
}

// parseEventTime parses an OpenLineage eventTime. The spec requires an RFC3339
// offset, but producers sometimes omit it; assuming UTC keeps the event's
// ordering instead of failing on a value that is otherwise complete.
func parseEventTime(raw string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		parsed, err = time.Parse(time.RFC3339Nano, raw+"Z")
		if err != nil {
			return time.Time{}, err
		}
	}
	return parsed.UTC(), nil
}

// eventTimeForEvent is the time an event's run row carries. It is never zero: a
// producer may omit eventTime entirely, or send one that does not parse, and a
// NULL in that column is skipped by the retention prune (`event_time IS NOT NULL
// AND event_time < $1`), so leaving it empty would let any producer make its
// events immortal and quietly break the deployment's retention setting. The
// receipt time keeps the ordering sane and the promise true; the event itself is
// still accepted, because losing lineage over a missing timestamp is worse than
// ageing it from when it arrived.
func eventTimeForEvent(raw string) time.Time {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		parsed, err := parseEventTime(trimmed)
		if err == nil {
			return parsed
		}
		slog.Warn("failed to parse OpenLineage event time, using the receipt time", "eventTime", raw, "error", err)
	}
	return time.Now().UTC()
}

// runMessageForEvent derives the row an event writes. Every run state is stored,
// because a row is the run's latest known state: a job that is still running or
// that failed stays visible instead of leaving no trace at all, and the
// event-type filter has more than one answer to offer. Lineage is derived from
// any event that carries datasets, or a COMPLETE event: Flink reports its
// inputs/outputs on START and sends every later state without them.
func (*OpenLineageHandler) runMessageForEvent(event *openlineage.RunEvent) *store.OpenLineageRunMessage {
	derived := openlineage.DeriveRunMetadata(event)

	eventTime := eventTimeForEvent(event.EventTime)

	// Every event this endpoint accepts came from OpenLineage, so the run's
	// source is a constant; the payload's producer is a separate field.
	const source = "openlineage"

	// The link is derived from the event with url.String(), which
	// percent-encodes, so it can be longer than the facet it came from. An
	// over-long one is dropped rather than stored: the run and task lists read
	// this column for every row of a page.
	airflowRunLogURL := openlineage.DeriveAirflowLinks(event.RawJSON).RunLogURL
	if len(airflowRunLogURL) > openlineage.MaxAirflowRunLogURLLength {
		slog.Debug("dropping an over-long Airflow run log URL",
			"runId", event.Run.RunID, "length", len(airflowRunLogURL), "limit", openlineage.MaxAirflowRunLogURLLength)
		airflowRunLogURL = ""
	}

	return &store.OpenLineageRunMessage{
		GUID:               openlineage.BuildOpenLineageRunGUID(event.Job.Namespace, event.Job.Name, derived.JobType, event.Run.RunID),
		TaskGUID:           derived.TaskGUID,
		RunID:              event.Run.RunID,
		JobNamespace:       event.Job.Namespace,
		JobName:            event.Job.Name,
		JobType:            derived.JobType,
		EventType:          event.EventType,
		EventTime:          &eventTime,
		Producer:           event.Producer,
		Integration:        derived.Integration,
		ProcessingType:     derived.ProcessingType,
		ParentJobNamespace: derived.ParentJobNamespace,
		ParentJobName:      derived.ParentJobName,
		ParentRunID:        derived.ParentRunID,
		RootJobNamespace:   derived.RootJobNamespace,
		RootJobName:        derived.RootJobName,
		RootRunID:          derived.RootRunID,
		Source:             source,
		InputCount:         int32(len(event.Inputs)),
		OutputCount:        int32(len(event.Outputs)),
		HasLineage:         derived.HasLineage,
		RawPayload:         event.RawJSON,
		AirflowRunLogURL:   airflowRunLogURL,
		Datasets:           openLineageDatasetRefs(event, derived.TaskGUID, source, derived.Integration, &eventTime),
	}
}

// openLineageDatasetRefs extracts the datasets an event read or wrote, so the
// stored run carries them without a reader parsing the payload again. A dataset
// named twice in one event is one reference per direction; the schema of the
// last occurrence and the union of the column-lineage flag and fields stand for
// the run, which is what the dataset pages used to compute from the payload.
func openLineageDatasetRefs(event *openlineage.RunEvent, taskGUID, source, integration string, eventTime *time.Time) []*store.OpenLineageRunDatasetMessage {
	refs := make(map[string]*store.OpenLineageRunDatasetMessage, len(event.Inputs)+len(event.Outputs))
	order := make([]string, 0, len(event.Inputs)+len(event.Outputs))

	add := func(dataset openlineage.Dataset, direction string) {
		key := direction + "\x00" + dataset.Namespace + "\x00" + dataset.Name
		ref := refs[key]
		if ref == nil {
			ref = &store.OpenLineageRunDatasetMessage{
				TaskGUID:    taskGUID,
				Namespace:   dataset.Namespace,
				Name:        dataset.Name,
				Direction:   direction,
				EventTime:   eventTime,
				Integration: integration,
				Source:      source,
			}
			refs[key] = ref
			order = append(order, key)
		}

		if schema := dataset.Facets.Schema; schema != nil && len(schema.Fields) > 0 {
			ref.SchemaFields = encodeJSONArrayLimited(schema.Fields, maxOpenLineageSchemaFacetBytes)
		}

		if direction != store.OpenLineageDatasetDirectionOutput {
			return
		}
		ref.HasColumnLineage = ref.HasColumnLineage || hasColumnLineageFacet(dataset.Facets.ColumnLineage)
		if fields := columnLineageFieldNames(dataset.Facets.ColumnLineage); len(fields) > 0 {
			ref.ColumnLineageFields = fields
		}
	}

	for _, dataset := range event.Inputs {
		add(dataset, store.OpenLineageDatasetDirectionInput)
	}
	for _, dataset := range event.Outputs {
		add(dataset, store.OpenLineageDatasetDirectionOutput)
	}

	result := make([]*store.OpenLineageRunDatasetMessage, 0, len(order))
	for _, key := range order {
		result = append(result, refs[key])
	}
	return result
}

// columnLineageFieldNames returns the output columns a columnLineage facet
// describes, sorted so the stored JSON is the same across redeliveries.
func columnLineageFieldNames(facet *openlineage.ColumnLineageFacet) []byte {
	if facet == nil || len(facet.Fields) == 0 {
		return nil
	}
	names := make([]string, 0, len(facet.Fields))
	for name := range facet.Fields {
		names = append(names, name)
	}
	slices.Sort(names)
	return encodeJSONArrayLimited(names, maxOpenLineageColumnLineageFieldsBytes)
}

// hasColumnLineageFacet reports whether a columnLineage facet says anything. A
// facet with neither fields nor dataset references is present but empty, and
// the badge it would raise is not true.
func hasColumnLineageFacet(facet *openlineage.ColumnLineageFacet) bool {
	return facet != nil && (len(facet.Fields) > 0 || len(facet.Dataset) > 0)
}

// encodeJSONArrayLimited marshals values into a JSON array, stopping before the
// array would exceed limit bytes. Dropping the tail keeps a stored facet bounded
// without refusing the event that carried it; the detail reads these facets, so
// an unbounded one would make that read unbounded too.
func encodeJSONArrayLimited[T any](values []T, limit int) []byte {
	encoded := make([]byte, 0, min(len(values)*16, limit))
	encoded = append(encoded, '[')
	kept := 0
	for _, value := range values {
		element, err := json.Marshal(value)
		if err != nil {
			break
		}
		// The comma that would precede this element and the closing bracket.
		if len(encoded)+len(element)+2 > limit {
			break
		}
		if kept > 0 {
			encoded = append(encoded, ',')
		}
		encoded = append(encoded, element...)
		kept++
	}
	if kept == 0 {
		return nil
	}
	return append(encoded, ']')
}

// ExtractIngestionKey returns the Bearer token of an ingestion request. The
// server rate limiter uses the same parsing, so the limit key matches the key
// the handler authenticates.
func ExtractIngestionKey(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if auth == "" {
		return ""
	}
	const prefix = "Bearer "
	if len(auth) < len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
		return ""
	}
	return auth[len(prefix):]
}

// auditIngestion records one ingestion request. A failure to write the audit row
// must not fail the ingestion itself, so it is only logged.
func (h *OpenLineageHandler) auditIngestion(ctx context.Context, c echo.Context, key *store.OpenLineageAPIKeyMessage, started time.Time, status int) {
	auditCtx, cancel := audit.Context(ctx)
	defer cancel()

	workspaceID, err := h.store.GetWorkspaceID(auditCtx)
	if err != nil {
		slog.Error("failed to resolve the workspace for the ingestion audit log", clog.WithError(err))
		return
	}

	actor := key.CreatedBy
	if actor == "" {
		actor = common.FormatAPIKey(key.ID)
	}

	auditErr := audit.ErrorForHTTPStatus(status)
	auditLog := &storepb.AuditLog{
		Parent:          common.FormatWorkspace(workspaceID),
		Method:          c.Request().URL.Path,
		Resource:        common.FormatAPIKey(key.ID),
		User:            actor,
		Severity:        audit.MapSeverity(auditErr),
		Status:          audit.BuildAuditStatus(auditErr),
		LatencyMs:       time.Since(started).Milliseconds(),
		RequestMetadata: audit.BuildRequestMetadata(c.Request().Header, c.Request().RemoteAddr, h.trustedProxies),
	}
	if _, createErr := h.store.CreateAuditLog(auditCtx, auditLog); createErr != nil {
		slog.Error("failed to persist the ingestion audit log", clog.WithError(createErr))
	}
}
