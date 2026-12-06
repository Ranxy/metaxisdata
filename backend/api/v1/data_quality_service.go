package v1

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	clog "github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/common/permission"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/dbfactory"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	"github.com/Ranxy/metaxisdata/backend/component/iam"
	"github.com/Ranxy/metaxisdata/backend/component/notification"
	"github.com/Ranxy/metaxisdata/backend/component/state"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/metrics"
	"github.com/Ranxy/metaxisdata/backend/plugin/db"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// qualityDefaultPageSize is the page size the data-quality lists document in
	// their proto comments. Their first page must read the same number.
	qualityDefaultPageSize = 50
	// qualityRuleSelectionLimit caps how many rules one manual execution request
	// may select, so a single request cannot queue an unbounded batch.
	qualityRuleSelectionLimit = 200
	// Quality rule counts are bounded so one workspace or one table cannot make the
	// scheduler unmanageable.
	qualityRuleWorkspaceLimit = 1000
	qualityRuleTableLimit     = 100
	// qualityPreviewProbeTimeout bounds the LIMIT 0 dry-run probe. It proves
	// syntax and permission; it must not scan a table.
	qualityPreviewProbeTimeout = 10 * time.Second
	// qualityListMaximum is the page size ceiling every list here shares.
	qualityListMaximum = 1000
	// qualitySuggestionRollbackTimeout bounds the detached write that returns a
	// claimed draft to PENDING after the rule write failed. The request context may
	// already be canceled (client gone), but the rollback must still happen.
	qualitySuggestionRollbackTimeout = 5 * time.Second
	// qualityProfileSampleRows bounds the sample a profile request reads; the
	// aggregate query scans the table, the sample only feeds Top-K and patterns.
	qualityProfileSampleRows = 1000
	// qualityProfileQueryTimeout bounds one profile query.
	qualityProfileQueryTimeout = 120 * time.Second
	// qualityPreviewConnectionWait bounds how long a dry-run probe waits for one of
	// the instance's connection slots. The probe itself is a LIMIT 0 statement, so
	// waiting longer than the probe could take buys nothing.
	qualityPreviewConnectionWait = 3 * time.Second
	// qualityProfileConnectionWait bounds how long a profile waits for one of the
	// instance's connection slots.
	qualityProfileConnectionWait = 10 * time.Second
	// qualityProfileMaxBytes bounds the rows a profile query keeps in memory.
	qualityProfileMaxBytes = 4 << 20
)

// QualityExecutionScheduler queues a freshly planned manual batch for immediate
// execution. The quality runner implements it; the API depends only on this
// narrow interface. A nil scheduler means the executions are planned and left
// PENDING, which is the state before the runner is wired in.
type QualityExecutionScheduler interface {
	// HasQualityExecutionQueueRoom reports whether n more manual batches fit in the
	// queue. RunQualityRules checks its whole multi-target selection with it before
	// planning any batch, so a full queue cannot leave earlier targets queued while
	// the RPC fails.
	HasQualityExecutionQueueRoom(n int) bool

	// EnqueueQualityExecutions queues one internal batch together with the
	// instance the API grouped its rules on and the execution rows it planned. It
	// reports false when its bounded queue is full, in which case the batch is
	// abandoned as a quota failure and the caller gets ResourceExhausted. The
	// runner admits the batch against the instance's connection budget; a batch
	// that has to wait stays PENDING and is not reported as a failure.
	EnqueueQualityExecutions(batchID int64, instanceResourceID string, executionIDs []int64) bool
}

// DataQualityService serves the data quality rules, the executions that check
// them and the durable issues those checks open. The quality tables carry no
// workspace column (single-tenant deployment), so every request still proves its
// workspace from the resource name or parent.
type DataQualityService struct {
	store              *store.Store
	dbFactory          *dbfactory.DBFactory
	executionScheduler QualityExecutionScheduler
	// stateCfg is the instance connection governor. The preview probe and the
	// profile open a target driver on a user's behalf, so they lease a slot from
	// the same budget the runners use.
	stateCfg *state.State
	// suggester is the shared L1 drafting pipeline. The synchronous RPC and the
	// background suggestion runner call the same instance.
	suggester *dataquality.Suggester
	// quota is the process-wide daily quota and concurrency limit of the LLM
	// analyses, shared by the API handlers and the suggestion runner.
	quota *dataquality.LLMQuota
	// metrics records execution, query and LLM outcomes; a nil value disables
	// instrumentation.
	metrics *metrics.Metrics
	// iam checks the permission of a caller when a handler must decide between
	// owner/admin access, which a proto annotation cannot express.
	iam PermissionChecker
	// authorizer decides resource-scoped quality actions. The server wires it;
	// nil keeps the legacy workspace check for internal callers and focused tests.
	authorizer iam.Authorizer
	// notifier sends the owner's inbox row when an agent escalates. Nil disables
	// notification while keeping the attention to-do (tests).
	notifier *notification.Service
	// exportSlots bounds how many bulk exports one process streams at once. An
	// export holds a metadata-database connection per page and can stream for
	// minutes, so an unbounded fan-out from one member would starve the rest of
	// the API; a slot refuses with ResourceExhausted instead of queueing. Nil
	// disables the bound (tests that build the service directly).
	exportSlots chan struct{}
	// fileStore resolves the storage backend a quality agent file row names. The
	// download handler reads through it; nil answers Unavailable, which is the
	// state before the server wires it (and of tests that build the service
	// directly).
	fileStore *filestore.Registry
	// runtimeDebug is the process runtime debug switch the lead session's
	// internal transcript is gated on. The server wires it; nil means off, so a
	// test that builds the service directly never exposes the lead transcript.
	runtimeDebug *atomic.Bool
}

// NewDataQualityService creates the service. executionScheduler may be nil.
// suggester and quota are created once by the server and shared with the
// background suggestion runner, so a job spends the same budget a request does.
func NewDataQualityService(s *store.Store, dbFactory *dbfactory.DBFactory, executionScheduler QualityExecutionScheduler, suggester *dataquality.Suggester, quota *dataquality.LLMQuota, stateCfg *state.State, m *metrics.Metrics, iamChecker PermissionChecker, notifier *notification.Service) *DataQualityService {
	service := &DataQualityService{
		store:              s,
		dbFactory:          dbFactory,
		executionScheduler: executionScheduler,
		suggester:          suggester,
		quota:              quota,
		stateCfg:           stateCfg,
		metrics:            m,
		exportSlots:        make(chan struct{}, qualityExportConcurrency),
		iam:                iamChecker,
		notifier:           notifier,
	}
	return service
}

// SetAuthorizer wires the resource-scoped authorizer. The server calls it after
// construction; the ACL interceptor fails closed for scoped methods when it is
// missing, so a nil value only affects internal callers and focused tests.
func (s *DataQualityService) SetAuthorizer(authorizer iam.Authorizer) {
	s.authorizer = authorizer
}

// SetFileStore wires the storage registry the file download reads through. The
// server calls it after construction; nil keeps DownloadQualityAgentFile answering
// Unavailable.
func (s *DataQualityService) SetFileStore(registry *filestore.Registry) {
	s.fileStore = registry
}

// SetRuntimeDebug wires the process runtime debug switch. The lead session's
// internal transcript is a developer read served only while the switch is on;
// nil (tests that build the service directly) keeps it closed.
func (s *DataQualityService) SetRuntimeDebug(flag *atomic.Bool) {
	s.runtimeDebug = flag
}

// debugViewEnabled reports whether the process runtime debug switch is on. It
// stays false until the server wires the switch, so a service built without it
// never serves the developer surfaces.
func (s *DataQualityService) debugViewEnabled() bool {
	return s.runtimeDebug != nil && s.runtimeDebug.Load()
}

// qualityExportConcurrency is how many exports may stream at once per process.
const qualityExportConcurrency = 4

// acquireExportSlot takes one of the process's export slots. The returned release
// must be called when the stream ends; a missing slot is a ResourceExhausted
// refusal, never a wait, because an export is a bulk read the caller can retry.
func (s *DataQualityService) acquireExportSlot(ctx context.Context) (func(), error) {
	if s.exportSlots == nil {
		return func() {}, nil
	}
	select {
	case s.exportSlots <- struct{}{}:
		return func() { <-s.exportSlots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("too many concurrent exports; retry shortly"))
	}
}

// connectErrorInvalid builds the InvalidArgument error shared by the handlers
// and the pure mask/name parsers.
func connectErrorInvalid(format string, args ...any) error {
	return connect.NewError(connect.CodeInvalidArgument, errors.Errorf(format, args...))
}

// workspaceID resolves the workspace a request names. "workspaces/-" is the
// current workspace shorthand the SPA sends; anything else is a stale or
// invented name and is refused instead of silently answered with the current
// workspace's data under a name that is not its own.
func (s *DataQualityService) workspaceID(ctx context.Context, parent string) (string, error) {
	parent = strings.TrimSpace(parent)
	if parent == "" {
		return "", connectErrorInvalid("parent is required")
	}

	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return "", connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	current := common.FormatWorkspace(workspaceID)
	if parent != "workspaces/-" && parent != current {
		return "", connect.NewError(connect.CodeNotFound, errors.Errorf("workspace %q not found", parent))
	}
	return workspaceID, nil
}

// validateResourceWorkspace checks the workspace segment of a resource name. A
// resource name always names the deployment's one workspace; only that segment
// resolves.
func (s *DataQualityService) validateResourceWorkspace(ctx context.Context, workspace string) error {
	workspaceID, err := s.store.GetWorkspaceID(ctx)
	if err != nil {
		return connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to resolve the workspace"))
	}
	if !isCurrentWorkspace(workspace, workspaceID) {
		return connect.NewError(connect.CodeNotFound, errors.Errorf("workspace %q not found", common.FormatWorkspace(workspace)))
	}
	return nil
}

// ruleResourceID parses a rule name and proves its workspace.
func (s *DataQualityService) ruleResourceID(ctx context.Context, name string) (string, string, error) {
	workspace, resourceID, err := parseQualityRuleName(name)
	if err != nil {
		return "", "", connectErrorInvalid("%v", err)
	}
	if err := s.validateResourceWorkspace(ctx, workspace); err != nil {
		return "", "", err
	}
	return workspace, resourceID, nil
}

// executionResourceID parses an execution name, proving its workspace, and
// returns the numeric row id.
func (s *DataQualityService) executionResourceID(ctx context.Context, name string) (string, int64, error) {
	workspace, executionID, err := parseQualityExecutionID(name)
	if err != nil {
		return "", 0, err
	}
	if err := s.validateResourceWorkspace(ctx, workspace); err != nil {
		return "", 0, err
	}
	return workspace, executionID, nil
}

func (s *DataQualityService) fetchQualityRule(ctx context.Context, resourceID string) (*store.QualityRuleMessage, error) {
	// Archiving is a soft delete, and an archived rule stays readable so its
	// history can be inspected; the store's write paths still refuse to update a
	// deleted row.
	rule, err := s.store.GetQualityRule(ctx, &store.FindQualityRuleMessage{
		ResourceID:      &resourceID,
		IncludeDeleted:  true,
		IncludeArchived: true,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the quality rule")
	}
	if rule == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("quality rule %q not found", resourceID))
	}
	return rule, nil
}

func (s *DataQualityService) fetchQualityExecution(ctx context.Context, executionID int64) (*store.QualityExecutionMessage, error) {
	execution, err := s.store.GetQualityExecution(ctx, executionID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the quality execution")
	}
	if execution == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("quality execution %d not found", executionID))
	}
	return execution, nil
}

// qualityInstanceSegment accepts either a raw instance id or an
// "instances/{instance}" resource name for a GUID-prefix filter.
func qualityInstanceSegment(instance string) string {
	if strings.HasPrefix(instance, common.InstanceNamePrefix) {
		if id, err := common.GetInstanceID(instance); err == nil {
			return id
		}
	}
	return instance
}

// qualityRuleNames resolves numeric rule ids to resource names in one query.
func (s *DataQualityService) qualityRuleNames(ctx context.Context, workspaceID string, ruleIDs []int64) (map[int64]string, error) {
	names := make(map[int64]string, len(ruleIDs))
	if len(ruleIDs) == 0 {
		return names, nil
	}
	rules, err := s.store.ListQualityRulesByIDs(ctx, dedupeInt64(ruleIDs))
	if err != nil {
		return nil, errors.Wrap(err, "failed to resolve the quality rules of the executions")
	}
	for _, rule := range rules {
		names[rule.ID] = formatQualityRuleName(workspaceID, rule.ResourceID)
	}
	return names, nil
}

// dedupeInt64 removes duplicate ids while preserving their first-seen order.
func dedupeInt64(ids []int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	deduped := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		deduped = append(deduped, id)
	}
	return deduped
}

// protoTimeOrNil converts an optional protobuf timestamp to the store's optional
// time. An unset timestamp stays nil instead of becoming the epoch.
func protoTimeOrNil(timestamp *timestamppb.Timestamp) *time.Time {
	if timestamp == nil {
		return nil
	}
	value := timestamp.AsTime()
	return &value
}

// ListColumnProfiles lists the cached deterministic profiles of columns.
func (s *DataQualityService) ListColumnProfiles(ctx context.Context, req *connect.Request[v1pb.ListColumnProfilesRequest]) (*connect.Response[v1pb.ListColumnProfilesResponse], error) {
	if _, err := s.workspaceID(ctx, req.Msg.GetParent()); err != nil {
		return nil, err
	}
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), qualityListMaximum, qualityDefaultPageSize)
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	find := &store.FindColumnProfileMessage{Limit: &limitPlusOne, Offset: &offset.offset}
	applyColumnProfileListFilters(find, req.Msg)
	profiles, err := s.store.ListColumnProfiles(ctx, find)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the column profiles")
	}
	profiles, nextPageToken, err := paginate(profiles, offset)
	if err != nil {
		return nil, err
	}

	response := &v1pb.ListColumnProfilesResponse{NextPageToken: nextPageToken}
	for _, profile := range profiles {
		response.ColumnProfiles = append(response.ColumnProfiles, convertColumnProfileToV1(profile))
	}
	return connect.NewResponse(response), nil
}

// applyColumnProfileListFilters maps the request filters onto the store filter.
func applyColumnProfileListFilters(find *store.FindColumnProfileMessage, request *v1pb.ListColumnProfilesRequest) {
	if guid := strings.TrimSpace(request.GetTableGuid()); guid != "" {
		find.TableGUID = &guid
	}
	if metaType := storepb.MetaType(request.GetMetaType()); metaType != storepb.MetaType_UNSPECIFIED {
		find.TableType = &metaType
	}
	find.ColumnNames = trimmedColumnNames(request.GetColumns())
}

// ListColumnLabels lists the semantic labels asserted on columns.
func (s *DataQualityService) ListColumnLabels(ctx context.Context, req *connect.Request[v1pb.ListColumnLabelsRequest]) (*connect.Response[v1pb.ListColumnLabelsResponse], error) {
	if _, err := s.workspaceID(ctx, req.Msg.GetParent()); err != nil {
		return nil, err
	}
	offset, err := parsePage(req.Msg.GetPageToken(), req.Msg.GetPageSize(), qualityListMaximum, qualityDefaultPageSize)
	if err != nil {
		return nil, err
	}
	limitPlusOne := offset.limit + 1

	find := &store.FindColumnSemanticLabelMessage{Limit: &limitPlusOne, Offset: &offset.offset}
	applyColumnLabelListFilters(find, req.Msg)
	labels, err := s.store.ListColumnSemanticLabels(ctx, find)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the column labels")
	}
	labels, nextPageToken, err := paginate(labels, offset)
	if err != nil {
		return nil, err
	}

	response := &v1pb.ListColumnLabelsResponse{NextPageToken: nextPageToken}
	for _, label := range labels {
		response.ColumnLabels = append(response.ColumnLabels, convertColumnSemanticLabelToV1(label))
	}
	return connect.NewResponse(response), nil
}

// applyColumnLabelListFilters maps the request filters onto the store filter.
func applyColumnLabelListFilters(find *store.FindColumnSemanticLabelMessage, request *v1pb.ListColumnLabelsRequest) {
	if guid := strings.TrimSpace(request.GetTableGuid()); guid != "" {
		find.TableGUID = &guid
	}
	if metaType := storepb.MetaType(request.GetMetaType()); metaType != storepb.MetaType_UNSPECIFIED {
		find.TableType = &metaType
	}
	find.ColumnNames = trimmedColumnNames(request.GetColumns())
}

// trimmedColumnNames drops blank entries from a column filter list.
func trimmedColumnNames(columns []string) []string {
	names := make([]string, 0, len(columns))
	for _, column := range columns {
		if column = strings.TrimSpace(column); column != "" {
			names = append(names, column)
		}
	}
	return names
}

// columnLabelUpdate is one validated UpdateColumnLabel request.
type columnLabelUpdate struct {
	tableGUID string
	metaType  storepb.MetaType
	column    string
	label     storepb.QualitySemanticType
	action    v1pb.ColumnLabelAction
}

// parseUpdateColumnLabel validates the identity and the action of an
// UpdateColumnLabel request.
func parseUpdateColumnLabel(request *v1pb.UpdateColumnLabelRequest) (*columnLabelUpdate, error) {
	update := &columnLabelUpdate{
		tableGUID: strings.TrimSpace(request.GetTableGuid()),
		metaType:  storepb.MetaType(request.GetMetaType()),
		column:    strings.TrimSpace(request.GetColumn()),
		label:     storepb.QualitySemanticType(request.GetLabel()),
		action:    request.GetAction(),
	}
	if update.tableGUID == "" {
		return nil, connectErrorInvalid("table_guid is required")
	}
	if update.metaType == storepb.MetaType_UNSPECIFIED {
		return nil, connectErrorInvalid("meta_type is required")
	}
	if update.column == "" {
		return nil, connectErrorInvalid("column is required")
	}
	switch update.action {
	case v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_ACCEPT:
		if update.label == storepb.QualitySemanticType_QUALITY_SEMANTIC_TYPE_UNSPECIFIED {
			return nil, connectErrorInvalid("label is required to accept a semantic label")
		}
	case v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_CLEAR:
		// The label is ignored when clearing.
	case v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_UNSPECIFIED:
		return nil, connectErrorInvalid("action must be ACCEPT or CLEAR")
	default:
		return nil, connectErrorInvalid("unknown column label action %d", update.action)
	}
	return update, nil
}

// UpdateColumnLabel accepts a proposed semantic label or clears one column's
// label.
func (s *DataQualityService) UpdateColumnLabel(ctx context.Context, req *connect.Request[v1pb.UpdateColumnLabelRequest]) (*connect.Response[v1pb.UpdateColumnLabelResponse], error) {
	if _, err := s.workspaceID(ctx, req.Msg.GetParent()); err != nil {
		return nil, err
	}
	update, err := parseUpdateColumnLabel(req.Msg)
	if err != nil {
		return nil, err
	}
	if err := s.requireQualityTargetPermission(ctx, permission.DataQualityLabelsUpdate, update.tableGUID); err != nil {
		return nil, err
	}
	switch update.action {
	case v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_ACCEPT:
		now := time.Now()
		stored, err := s.store.UpsertColumnSemanticLabel(ctx, &store.ColumnSemanticLabelMessage{
			TableGUID:  update.tableGUID,
			TableType:  update.metaType,
			ColumnName: update.column,
			Label:      update.label,
			Source:     storepb.QualityLabelSource_QUALITY_LABEL_SOURCE_MANUAL,
			Status:     storepb.QualityLabelStatus_QUALITY_LABEL_STATUS_ACCEPTED,
			Confidence: 1,
			AcceptedBy: principalIDPointer(currentUserID(ctx)),
			AcceptedAt: &now,
		})
		if err != nil {
			return nil, errors.Wrap(err, "failed to store the column label")
		}
		if err := s.redactProfileForLabel(ctx, update.tableGUID, update.metaType, update.column, update.label); err != nil {
			return nil, err
		}
		// The label is now a fact, so a pending proposal for this column is stale.
		// This also covers a proposal the reviewer never opened, which would otherwise
		// keep asking to assert a label that is already there.
		_, supersedeErr := s.store.SupersedePendingQualitySuggestions(ctx, update.tableGUID, update.metaType,
			[]string{dataquality.LabelSuggestionSignature(update.column)},
			"the column label was set manually", nil, time.Now())

		if supersedeErr != nil {
			slog.Warn("failed to close a pending label suggestion after a manual label write",
				slog.String("table_guid", update.tableGUID),
				slog.String("column", update.column),
				slog.Any("error", supersedeErr))
		}
		return connect.NewResponse(&v1pb.UpdateColumnLabelResponse{
			ColumnLabel: convertColumnSemanticLabelToV1(stored),
		}), nil
	case v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_CLEAR:
		if _, err := s.store.DeleteColumnSemanticLabel(ctx, update.tableGUID, update.metaType, update.column); err != nil {
			return nil, errors.Wrap(err, "failed to clear the column label")
		}
		return connect.NewResponse(&v1pb.UpdateColumnLabelResponse{}), nil
	case v1pb.ColumnLabelAction_COLUMN_LABEL_ACTION_UNSPECIFIED:
		return nil, connectErrorInvalid("action must be ACCEPT or CLEAR")
	default:
		return nil, connectErrorInvalid("unknown column label action %d", update.action)
	}
}

// ProfileColumns measures the deterministic statistics of the requested columns
// (or every column), stores them as the cached profile and returns them. It runs
// one aggregate query and one bounded sample query against the table's read-only
// data source; no model is involved.
func (s *DataQualityService) ProfileColumns(ctx context.Context, req *connect.Request[v1pb.ProfileColumnsRequest]) (*connect.Response[v1pb.ProfileColumnsResponse], error) {
	if _, err := s.workspaceID(ctx, req.Msg.GetParent()); err != nil {
		return nil, err
	}
	guid := strings.TrimSpace(req.Msg.GetTableGuid())
	if guid == "" {
		return nil, connectErrorInvalid("table_guid is required")
	}
	metaType := storepb.MetaType(req.Msg.GetMetaType())
	if metaType == storepb.MetaType_UNSPECIFIED {
		return nil, connectErrorInvalid("meta_type is required")
	}
	if err := s.requireQualityTargetPermission(ctx, permission.DataQualityProfileRun, guid); err != nil {
		return nil, err
	}
	settings, err := dataquality.LoadSettings(ctx, s.store)
	if err != nil {
		return nil, errLoadQualitySettings(err)
	}
	resolution, err := dataquality.ResolveTarget(ctx, s.store, guid, metaType)
	if err != nil {
		return nil, err
	}
	columns := trimmedQualityColumns(req.Msg.GetColumns())
	if len(columns) == 0 {
		columns = resolution.Target.ColumnNames()
	}
	if len(columns) > settings.MaxColumnsPerAnalysis {
		return nil, connectErrorInvalid("at most %d columns may be profiled at once", settings.MaxColumnsPerAnalysis)
	}

	// Profiling stores observed values. Refuse to profile when the personal-data
	// labels cannot be read, rather than risk storing raw values as "not labeled".
	personal, err := s.personalColumnsForTarget(ctx, resolution.Target.GUID, resolution.Target.MetaType)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal,
			errors.Wrap(err, "failed to read the column labels before profiling"))
	}

	queryer, release, err := s.qualityReadOnlyQueryer(ctx, resolution, "profiling columns")
	if err != nil {
		return nil, err
	}
	defer release()

	profiler := dataquality.NewProfiler()
	profiler.Metrics = s.metrics
	table, err := profiler.Profile(ctx, queryer, resolution.Target, columns, dataquality.ProfileOptions{
		MaxColumns:   settings.MaxColumnsPerAnalysis,
		SampleRows:   qualityProfileSampleRows,
		QueryTimeout: qualityProfileQueryTimeout,
		MaxBytes:     qualityProfileMaxBytes,
	})
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	response := &v1pb.ProfileColumnsResponse{ColumnProfiles: make([]*v1pb.ColumnProfile, 0, len(columns))}
	for _, column := range columns {
		stats, ok := table.Columns[column]
		if !ok {
			continue
		}
		if _, isPersonal := personal[column]; isPersonal {
			dataquality.RedactPersonalProfile(stats)
		}
		stored, err := s.store.UpsertColumnProfile(ctx, &store.ColumnProfileMessage{
			TableGUID:     resolution.Target.GUID,
			TableType:     resolution.Target.MetaType,
			ColumnName:    column,
			Profile:       stats,
			SampleMethod:  table.SampleMethod,
			SampleRows:    table.SampleRows,
			Truncated:     table.Truncated,
			EngineVersion: dataquality.EngineVersion,
			ProfiledAt:    now,
		})
		if err != nil {
			return nil, err
		}
		response.ColumnProfiles = append(response.ColumnProfiles, convertColumnProfileToV1(stored))
	}
	return connect.NewResponse(response), nil
}

// qualityReadOnlyQueryer opens the target's read-only data source and returns it
// with a release function. The caller must call release when done; a missing
// READ_ONLY source is a configuration error, never a reason to fall back.
func (s *DataQualityService) qualityReadOnlyQueryer(ctx context.Context, resolution *dataquality.Resolution, action string) (db.ReadOnlyQueryer, func(), error) {
	if s.dbFactory == nil {
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.Errorf("a database factory is required to %s", action))
	}
	connection, err := s.acquireQualityConnection(ctx, resolution.Instance, action, qualityProfileConnectionWait)
	if err != nil {
		return nil, nil, err
	}
	driver, err := s.dbFactory.GetReadOnlyDatabaseDriver(ctx, resolution.Instance, resolution.Database)
	if err != nil {
		connection()
		if errors.Is(err, dbfactory.ErrNoReadOnlyDataSource) {
			return nil, nil, connect.NewError(connect.CodeFailedPrecondition, errors.Wrapf(err,
				"add a READ_ONLY data source to the instance before %s", action))
		}
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.Wrapf(err, "failed to open the target's read-only data source"))
	}
	queryer, ok := driver.(db.ReadOnlyQueryer)
	if !ok {
		_ = driver.Close(ctx)
		connection()
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.Errorf("engine %s does not support read-only queries", resolution.Target.Engine))
	}
	release := func() {
		if closeErr := driver.Close(ctx); closeErr != nil {
			slog.Warn("failed to close the read-only data source", clog.WithError(closeErr))
		}
		connection()
	}
	return queryer, release, nil
}

// acquireQualityConnection reserves one of the instance's connection slots for a
// read-only query an API request runs. A dry run and a profile open a driver on a
// user's behalf, so they lease from the same budget as the runners instead of
// pushing the target past its ceiling. A busy instance is reported as
// ResourceExhausted: the action is retryable and nothing was recorded.
func (s *DataQualityService) acquireQualityConnection(ctx context.Context, instance *store.InstanceMessage, action string, wait time.Duration) (func(), error) {
	if s.stateCfg == nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("the instance connection governor is not configured"))
	}
	if instance == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("cannot run %s without an instance", action))
	}
	maximumConnections := int(instance.Metadata.GetMaximumConnections())
	if maximumConnections <= 0 {
		maximumConnections = common.DefaultInstanceMaximumConnections
	}
	waitCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	release, err := s.stateCfg.AcquireInstanceConnection(waitCtx, state.InstanceConnectionRequest{
		InstanceID:         instance.ResourceID,
		MaximumConnections: maximumConnections,
		// The caller is an API request whose user is waiting, so it takes the
		// interactive class ahead of the runners' background work.
		Priority: state.ConnectionPriorityInteractive,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeResourceExhausted,
			errors.Errorf("the instance is using all of its connections right now; retry %s shortly", action))
	}
	return release, nil
}

// trimmedQualityColumns trims and de-duplicates a column list, preserving order.
// qualityAnalysisTarget is the validated input both LLM analysis passes start
// from: the workspace, the resolved target metadata, the settings and the
// columns to analyze.
type qualityAnalysisTarget struct {
	WorkspaceID string
	GUID        string
	MetaType    storepb.MetaType
	Settings    dataquality.Settings
	Resolution  *dataquality.Resolution
	Columns     []string
}

// resolveQualityAnalysisTarget runs the prologue the label and recommendation
// passes share: parse the parent and target, authorize the pass, load the
// settings, resolve the metadata and validate the requested columns. pass names
// the analysis in the error text and verb is its past participle.
func (s *DataQualityService) resolveQualityAnalysisTarget(ctx context.Context, parent, tableGUID string, metaType storepb.MetaType, requested []string, pass, verb string) (*qualityAnalysisTarget, error) {
	workspaceID, err := s.workspaceID(ctx, parent)
	if err != nil {
		return nil, err
	}
	guid := strings.TrimSpace(tableGUID)
	if guid == "" {
		return nil, connectErrorInvalid("table_guid is required")
	}
	if metaType == storepb.MetaType_UNSPECIFIED {
		return nil, connectErrorInvalid("meta_type is required")
	}
	if err := s.requireQualityTargetPermission(ctx, permission.DataQualitySuggest, guid); err != nil {
		return nil, err
	}
	settings, err := dataquality.LoadSettings(ctx, s.store)
	if err != nil {
		return nil, errLoadQualitySettings(err)
	}
	resolution, err := dataquality.ResolveTarget(ctx, s.store, guid, metaType)
	if err != nil {
		return nil, err
	}
	columns := trimmedQualityColumns(requested)
	if len(columns) == 0 {
		columns = resolution.Target.ColumnNames()
	}
	if len(columns) == 0 {
		return nil, connectErrorInvalid("the target has no columns to %s", pass)
	}
	if len(columns) > settings.MaxColumnsPerAnalysis {
		return nil, connectErrorInvalid("at most %d columns may be %s at once", settings.MaxColumnsPerAnalysis, verb)
	}
	for _, column := range columns {
		if _, ok := resolution.Target.Column(column); !ok {
			return nil, connectErrorInvalid("column %q does not exist on the target", column)
		}
	}
	return &qualityAnalysisTarget{
		WorkspaceID: workspaceID,
		GUID:        guid,
		MetaType:    metaType,
		Settings:    settings,
		Resolution:  resolution,
		Columns:     columns,
	}, nil
}

func trimmedQualityColumns(columns []string) []string {
	seen := make(map[string]struct{}, len(columns))
	trimmed := make([]string, 0, len(columns))
	for _, column := range columns {
		name := strings.TrimSpace(column)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		trimmed = append(trimmed, name)
	}
	return trimmed
}

// SuggestColumnLabels lives in data_quality_label_analysis.go: it profiles the
// columns, lets the model name their semantic types and queues the deterministic
// label and rule-draft suggestions.
