package v1

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/qualityreport"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const (
	// qualityReportDefaultTrendDays is the window a report covers when the caller
	// asks for none. It matches the overview's default so the two pages agree.
	qualityReportDefaultTrendDays = 30
	// qualityReportMaxTrendDays is the execution retention: a longer window could
	// only show empty days.
	qualityReportMaxTrendDays = 90
)

// ExportQualityReport renders one target's quality report as a self-contained
// HTML document: the current state, the recent trend, the checks, the unresolved
// problems, a capped sample summary and the monitoring basis. Nothing in the
// document is fetched at display time, so it can be forwarded as a file.
//
// The RPC is gated by metaxisdata.dataQuality.rules.list, the target's read
// permission. The failed-sample section is part of that read: a target's
// evidence belongs to whoever may read the target, so the report deliberately
// does not require the execution-read permission as well.
func (s *DataQualityService) ExportQualityReport(ctx context.Context, req *connect.Request[v1pb.ExportQualityReportRequest]) (*connect.Response[v1pb.ExportQualityReportResponse], error) {
	document, err := s.RenderQualityReportDocument(ctx, req.Msg.GetParent(), req.Msg.GetTargetGuid(), req.Msg.GetMetaType(), req.Msg.GetTrendDays(), req.Msg.GetLanguage())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1pb.ExportQualityReportResponse{
		FileName: qualityReportFileName(time.Now().UTC()),
		// The document is html_content, not content: the audit layer stores
		// response payloads and redacts this field by name, so a report carrying
		// failed-sample-derived data never enters the permanent ledger.
		HtmlContent: string(document),
	}), nil
}

// RenderQualityReportDocument renders one target's self-contained HTML report.
// Export returns it as a download; SaveQualityReport stores the same bytes as a
// durable report, so the two surfaces cannot render different evidence. The
// target's own read permission is enforced by loadQualityTargetWorkspace, and the
// export concurrency slot bounds the render either way.
func (s *DataQualityService) RenderQualityReportDocument(ctx context.Context, parent, targetGUIDValue string, metaType v1pb.MetaType, trendDays int32, language string) ([]byte, error) {
	document, _, err := s.renderQualityReport(ctx, parent, targetGUIDValue, metaType, trendDays, language)
	return document, err
}

// RenderQualityReportForSave renders the document a saved report stores, plus
// the stable fingerprint the save's dedupe key carries. A save renders through
// the export path, so the stored bytes are the downloaded document; the
// fingerprint hashes a normalised render instead, because the document embeds
// its generation second and a retry a moment later must still converge on the
// report the first save wrote.
func (s *DataQualityService) RenderQualityReportForSave(ctx context.Context, parent, targetGUIDValue string, metaType v1pb.MetaType, trendDays int32, language string) ([]byte, string, error) {
	document, report, err := s.renderQualityReport(ctx, parent, targetGUIDValue, metaType, trendDays, language)
	if err != nil {
		return nil, "", err
	}
	fingerprint, err := qualityReportFingerprint(language, report)
	if err != nil {
		return nil, "", err
	}
	return document, fingerprint, nil
}

// renderQualityReport assembles and renders one target's report, returning the
// document and the model it came from: the save path needs the model to
// fingerprint the content without reading the evidence a second time.
func (s *DataQualityService) renderQualityReport(ctx context.Context, parent, targetGUIDValue string, metaType v1pb.MetaType, trendDays int32, language string) ([]byte, *qualityreport.Report, error) {
	workspaceID, err := s.workspaceID(ctx, parent)
	if err != nil {
		return nil, nil, err
	}
	targetGUID := strings.TrimSpace(targetGUIDValue)
	if targetGUID == "" {
		return nil, nil, connectErrorInvalid("target_guid is required")
	}
	// A report reads the same sample evidence a bulk export does, so it shares
	// the export concurrency bound: an unbounded fan-out of renders would spend
	// the metadata database's connections and the process's memory.
	release, err := s.acquireExportSlot(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer release()
	days := qualityReportTrendDays(trendDays)
	now := time.Now().UTC()
	windowStart := qualityReportWindowStart(now, days)

	// The report reuses the workspace assembly, so it renders exactly the rules,
	// issues and schedule GetQualityTarget returns. History is not needed: the rule
	// list shows each rule's last result, and the trend is a separate query.
	workspace, err := s.loadQualityTargetWorkspace(ctx, targetGUID,
		storepb.MetaType(metaType), 0, qualityTargetOpenIssueLimit)
	if err != nil {
		return nil, nil, err
	}
	trend, err := s.store.QualityTargetExecutionTrend(ctx, targetGUID, windowStart)
	if err != nil {
		return nil, nil, err
	}
	points := fillQualityTrend(windowStart, days, trend)

	// Fetch exactly the checks the report can list. The omitted count comes from
	// the trend tally (or this list, whichever saw more), never from rows read
	// only to be discarded.
	failedLimit := qualityreport.MaxFailedChecks
	failedExecutions, err := s.store.ListQualityExecutions(ctx, &store.FindQualityExecutionMessage{
		TargetGUID: &targetGUID,
		States:     []storepb.QualityExecutionState{storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED},
		Statuses:   []storepb.QualityStatus{storepb.QualityStatus_QUALITY_STATUS_FAIL},
		StartAt:    &windowStart,
		Limit:      &failedLimit,
	})
	if err != nil {
		return nil, nil, errors.Wrap(err, "failed to read the target's failed executions")
	}

	// The impact section is anchored at the newest failure in the window: that is the
	// run whose "why now?" the report answers. With no failure there is nothing to
	// explain, so the root-cause window stays empty and the section says so; the
	// downstream assets are still listed.
	var impactAnchor *time.Time
	if len(failedExecutions) > 0 {
		anchor := failedExecutions[0].StartedAt
		impactAnchor = &anchor
	}
	impact, err := s.qualityReportImpact(ctx, workspaceID,
		store.MetaGUIDKey{GUID: workspace.targetGUID, ObjectType: workspace.metaType}, impactAnchor)
	if err != nil {
		return nil, nil, err
	}

	report := buildQualityReport(workspace, points, failedExecutions, impact, windowStart, now, qualityReportGeneratedBy(ctx))
	document, err := qualityreport.Render(language, report)
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to render the quality report"))
	}
	return []byte(document), report, nil
}

// qualityReportTrendDays clamps the requested window: zero (and a negative value)
// means the default, and the retention caps a longer one.
func qualityReportTrendDays(requested int32) int {
	switch {
	case requested <= 0:
		return qualityReportDefaultTrendDays
	case requested > qualityReportMaxTrendDays:
		return qualityReportMaxTrendDays
	default:
		return int(requested)
	}
}

// qualityReportWindowStart is the UTC midnight that begins a window of days.
func qualityReportWindowStart(now time.Time, days int) time.Time {
	now = now.UTC()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(days - 1))
}

// qualityReportFileName is the download name, a UTC timestamp in the proto's
// documented shape: quality-report-20261031T120000Z.html.
func qualityReportFileName(at time.Time) string {
	return "quality-report-" + at.UTC().Format("20060102T150405Z") + ".html"
}

// qualityReportGeneratedBy names the caller in the document. The report is
// explicitly forwardable, so it carries the display name only: a contact address
// belongs in the audit row, not in a file handed to third parties.
func qualityReportGeneratedBy(ctx context.Context) string {
	user, ok := GetUserFromContext(ctx)
	if !ok || user == nil {
		return ""
	}
	if user.Name != "" {
		return user.Name
	}
	return common.FormatUserUID(user.ID)
}

// qualityReportFingerprint is the stable identity of a rendered report: the same
// target, window, evidence and language produce the same fingerprint on the same
// UTC day. It hashes a render with the attribution and the generation moment
// blanked, because the document itself carries a second-resolution "Generated
// at": a retry that renders one second later must still converge on the report
// the first save wrote.
func qualityReportFingerprint(language string, report *qualityreport.Report) (string, error) {
	normalised := *report
	normalised.GeneratedAt = time.Time{}
	normalised.GeneratedBy = ""
	normalised.WindowStart = report.WindowStart.UTC().Truncate(24 * time.Hour)
	document, err := qualityreport.Render(language, &normalised)
	if err != nil {
		return "", connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to fingerprint the quality report"))
	}
	sum := sha256.Sum256([]byte(document))
	return hex.EncodeToString(sum[:]), nil
}

// buildQualityReport maps the assembled store data onto the renderer's report.
// It is a pure function of its inputs, so the mapping (orphan state, rule list,
// failed-sample caps, basis) is unit-testable without a store.
func buildQualityReport(workspace *qualityTargetWorkspace, points []*v1pb.QualityTrendPoint, failedExecutions []*store.QualityExecutionMessage, impact *qualityreport.Impact, windowStart, generatedAt time.Time, generatedBy string) *qualityreport.Report {
	rules := make(map[int64]*store.QualityRuleMessage, len(workspace.rules))
	for _, rule := range workspace.rules {
		rules[rule.ID] = rule
	}
	report := &qualityreport.Report{
		Target:         qualityReportTarget(workspace),
		WindowDays:     len(points),
		WindowStart:    windowStart,
		GeneratedAt:    generatedAt,
		GeneratedBy:    generatedBy,
		Orphaned:       workspace.orphanedReason != "",
		OrphanedReason: workspace.orphanedReason,
		RuleCount:      int32(len(workspace.rules)),
		FailedChecks:   qualityReportFailedChecks(failedExecutions, rules),
		Impact:         impact,
	}
	for _, rule := range workspace.rules {
		if rule.State == storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED {
			report.EnabledRuleCount++
		}
	}
	// The report carries the same quality score as the target summary, computed by
	// the same helper so the file and the workspace header can never disagree.
	scores := qualityTargetScores(workspace.rules, workspace.latest)
	runKey := store.MetaGUIDKey{GUID: workspace.targetGUID, ObjectType: workspace.metaType}
	report.QualityScore = scores[runKey].score
	report.ScoredRuleCount = scores[runKey].scored
	report.UnscoredRuleCount = report.EnabledRuleCount - report.ScoredRuleCount
	worstRank := int32(0)
	for _, rule := range workspace.rules {
		entry := qualityreport.Rule{
			Title:        rule.Title,
			TypeKey:      qualityReportEnumKey(rule.RuleType),
			DimensionKey: qualityReportEnumKey(rule.Dimension),
			SeverityKey:  qualityReportEnumKey(rule.Severity),
			StateKey:     qualityReportEnumKey(rule.State),
			Column:       qualityReportRuleColumn(rule),
			Owner:        formatQualityOwner(rule.OwnerID),
			Revision:     rule.Revision,
		}
		if execution := workspace.latest[rule.ID]; execution != nil {
			entry.LastStatusKey = qualityReportEnumKey(execution.Status)
			entry.ObservedValue = execution.ObservedValue
			entry.ObservedKindKey = qualityReportEnumKey(execution.ObservedKind)
			entry.Thresholds = execution.Thresholds
			entry.LastRunTime = execution.FinishedAt
			if rank := store.QualityTargetStatusRank(execution.Status); rank > worstRank {
				worstRank = rank
			}
		}
		report.Rules = append(report.Rules, entry)
	}
	if worstRank > 0 {
		report.WorstStatusKey = qualityReportEnumKey(store.QualityTargetStatusFromRank(worstRank))
	}
	for _, point := range points {
		report.Counts.Total += point.GetTotal()
		report.Counts.Pass += point.GetPass()
		report.Counts.Warn += point.GetWarn()
		report.Counts.Fail += point.GetFail()
		report.Counts.Error += point.GetError()
		report.Counts.Skipped += point.GetSkipped()
		report.Counts.NotEvaluated += point.GetNotEvaluated()
		report.Trend = append(report.Trend, qualityreport.TrendDay{
			Date: point.GetDate(),
			Counts: qualityreport.Counts{
				Total:        point.GetTotal(),
				Pass:         point.GetPass(),
				Warn:         point.GetWarn(),
				Fail:         point.GetFail(),
				Error:        point.GetError(),
				Skipped:      point.GetSkipped(),
				NotEvaluated: point.GetNotEvaluated(),
			},
		})
	}
	// Every FAIL execution in the window is a failed check. The trend tally and
	// the sample query are two observations, and an execution may complete
	// between them, so the larger one is the omitted-count denominator: the list
	// must never claim to be longer than the total it is shown against.
	report.FailedCheckTotal = report.Counts.Fail
	if fetched := int32(len(failedExecutions)); fetched > report.FailedCheckTotal {
		report.FailedCheckTotal = fetched
	}
	for _, issue := range workspace.openIssues {
		title := ""
		if rule := rules[issue.RuleID]; rule != nil {
			title = rule.Title
		}
		report.OpenIssues = append(report.OpenIssues, qualityreport.Issue{
			RuleTitle:   title,
			SeverityKey: qualityReportEnumKey(issue.Severity),
			StatusKey:   qualityReportEnumKey(issue.Status),
			FirstSeen:   issue.FirstSeenAt,
			LastSeen:    issue.LastSeenAt,
			Occurrences: issue.OccurrenceCount,
		})
	}
	report.Basis = qualityReportBasis(workspace)
	return report
}

// qualityReportTarget describes the reported object. A target that no longer
// resolves keeps the path snapshot saved with its rules, which is the only
// description left.
func qualityReportTarget(workspace *qualityTargetWorkspace) qualityreport.Target {
	target := qualityreport.Target{
		GUID:    workspace.targetGUID,
		TypeKey: qualityReportEnumKey(workspace.metaType),
		Path:    qualityReportDisplayPath(workspace.path),
	}
	if workspace.resolution != nil {
		target.Instance = workspace.resolution.Target.InstanceResourceID
		target.Engine = workspace.resolution.Target.Engine.String()
		return target
	}
	if segments := common.SplitMetaGUID(workspace.targetGUID); len(segments) > 0 {
		target.Instance = segments[0]
	}
	return target
}

// qualityReportBasis records the monitoring basis: the schedule, the current rule
// revisions and the engine versions that produced the results.
func qualityReportBasis(workspace *qualityTargetWorkspace) qualityreport.Basis {
	basis := qualityreport.Basis{}
	if workspace.schedule != nil {
		basis.ScheduleInterval = workspace.schedule.ScheduleInterval
		basis.Cron = workspace.schedule.Cron
		basis.TimeZone = workspace.schedule.TimeZone
		basis.NextRunTime = workspace.schedule.NextRunAt
	}
	if len(workspace.rules) > 0 {
		basis.HasRevisionRange = true
		for index, rule := range workspace.rules {
			if index == 0 || rule.Revision < basis.RuleRevisionMin {
				basis.RuleRevisionMin = rule.Revision
			}
			if index == 0 || rule.Revision > basis.RuleRevisionMax {
				basis.RuleRevisionMax = rule.Revision
			}
		}
	}
	seen := map[string]struct{}{}
	for _, execution := range workspace.latest {
		if execution.RuleEngineVersion == "" {
			continue
		}
		if _, ok := seen[execution.RuleEngineVersion]; ok {
			continue
		}
		seen[execution.RuleEngineVersion] = struct{}{}
		basis.EngineVersions = append(basis.EngineVersions, execution.RuleEngineVersion)
	}
	slices.Sort(basis.EngineVersions)
	if workspace.resolution != nil {
		basis.TargetColumnCount = int32(len(workspace.resolution.Target.Columns))
	}
	return basis
}

// qualityReportFailedChecks turns the recent failed executions into the report's
// sample section. The renderer applies the hard caps (20 checks, 5 rows each, 2
// MiB); the mapping only carries the evidence over.
func qualityReportFailedChecks(executions []*store.QualityExecutionMessage, rules map[int64]*store.QualityRuleMessage) []qualityreport.FailedCheck {
	checks := make([]qualityreport.FailedCheck, 0, len(executions))
	for _, execution := range executions {
		check := qualityreport.FailedCheck{
			RuleTitle:       qualityReportFailedCheckTitle(execution, rules),
			Column:          qualityReportFailedCheckColumn(execution, rules),
			FinishedAt:      execution.FinishedAt,
			FailedRows:      execution.FailedRows,
			TotalRows:       execution.TotalRows,
			Sampled:         execution.Sampled,
			SampleTruncated: execution.Truncated,
			ErrorCode:       execution.ErrorCode,
			ErrorMessage:    execution.ErrorMessage,
		}
		if check.FinishedAt.IsZero() {
			check.FinishedAt = execution.StartedAt
		}
		samples := execution.Sample.GetSamples()
		// Keep one row past the render cap so the document can say the sample
		// list was cut; copying the execution's remaining rows would only waste
		// memory, since the renderer cannot show them.
		if len(samples) > qualityreport.MaxSampleRows+1 {
			samples = samples[:qualityreport.MaxSampleRows+1]
		}
		for _, sample := range samples {
			converted := qualityreport.FailureSample{Cells: make([]qualityreport.SampleCell, 0, len(sample.GetColumns()))}
			for _, cell := range sample.GetColumns() {
				converted.Cells = append(converted.Cells, qualityreport.SampleCell{
					Column: cell.GetColumn(),
					Value:  cell.GetValue(),
					IsNull: cell.GetIsNull(),
					Masked: cell.GetMasked(),
				})
			}
			check.Samples = append(check.Samples, converted)
		}
		checks = append(checks, check)
	}
	return checks
}

// qualityReportFailedCheckTitle names the rule that failed. A rule archived
// since the execution stays identified by its row id, so the evidence is never
// anonymous. The fallback deliberately avoids "#N": that notation is the public
// citation number an owner cites, and this branch has no number to offer.
func qualityReportFailedCheckTitle(execution *store.QualityExecutionMessage, rules map[int64]*store.QualityRuleMessage) string {
	if rule := rules[execution.RuleID]; rule != nil {
		return rule.Title
	}
	return fmt.Sprintf("check %d", execution.RuleID)
}

// qualityReportFailedCheckColumn names the checked column, from the execution's
// own snapshot first: it is the column the failed row shows.
func qualityReportFailedCheckColumn(execution *store.QualityExecutionMessage, rules map[int64]*store.QualityRuleMessage) string {
	if column := execution.TargetPath.GetColumn(); column != "" {
		return column
	}
	if rule := rules[execution.RuleID]; rule != nil {
		return dataquality.ConfigColumn(rule.Config)
	}
	return ""
}

// qualityReportRuleColumn is the column a rule checks: the rule config names it,
// the path snapshot is the fallback for rules written before that was populated.
func qualityReportRuleColumn(rule *store.QualityRuleMessage) string {
	if column := dataquality.ConfigColumn(rule.Config); column != "" {
		return column
	}
	return rule.TargetPath.GetColumn()
}

// qualityReportDisplayPath renders a path snapshot as
// instance/database/schema/object[.column], skipping the containers an engine
// does not have. It is display text, not an identity.
func qualityReportDisplayPath(path *storepb.QualityTargetPath) string {
	segments := make([]string, 0, 4)
	for _, segment := range []string{path.GetInstance(), path.GetDatabase(), path.GetSchema(), path.GetObject()} {
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	display := strings.Join(segments, "/")
	if path.GetColumn() != "" {
		display += "." + path.GetColumn()
	}
	return display
}

// qualityReportEnumPrefixes are stripped from an enum's String so the report
// carries the bare value: QUALITY_STATUS_NOT_EVALUATED becomes NOT_EVALUATED.
var qualityReportEnumPrefixes = []string{
	"QUALITY_STATUS_",
	"QUALITY_SEVERITY_",
	"QUALITY_RULE_TYPE_",
	"QUALITY_RULE_STATE_",
	"QUALITY_DIMENSION_",
	"QUALITY_ISSUE_STATUS_",
	"QUALITY_OBSERVED_KIND_",
	"QUALITY_EXECUTION_STATE_",
	"QUALITY_COMPARISON_",
}

// qualityReportEnumKey is the renderer's catalog key for one enum value. The
// renderer owns the translated text, so the handler passes the bare enum value.
func qualityReportEnumKey(value fmt.Stringer) string {
	name := value.String()
	for _, prefix := range qualityReportEnumPrefixes {
		if strings.HasPrefix(name, prefix) {
			return strings.TrimPrefix(name, prefix)
		}
	}
	return name
}

// qualityReportImpact reads the target's lineage impact for the report. The
// exported document and the execution page's panel call the same assembler, so a
// forwarded file cannot disagree with what the product shows.
//
// anchor is the start of the newest failure the report covers; nil means the target
// has not failed in the window, so the root-cause window — and the candidates it
// would explain — is left out while the downstream assets are still listed.
func (s *DataQualityService) qualityReportImpact(ctx context.Context, workspaceID string, key store.MetaGUIDKey, anchor *time.Time) (*qualityreport.Impact, error) {
	asOf := time.Now().UTC()
	if anchor != nil {
		asOf = anchor.UTC()
	}
	response, err := s.buildQualityTargetImpact(ctx, workspaceID, key, qualityImpactDefaultDepth, asOf,
		time.Duration(qualityImpactDefaultWindowHours)*time.Hour)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the target's lineage impact")
	}
	return qualityReportImpactOf(response, anchor), nil
}

// qualityReportImpactOf maps one impact answer onto the renderer's model. It is a
// pure function so the mapping (anchor handling, monitoring three-state, omission
// notes) is testable without a store.
func qualityReportImpactOf(response *v1pb.GetQualityTargetImpactResponse, anchor *time.Time) *qualityreport.Impact {
	impact := &qualityreport.Impact{
		DownstreamOmitted:   response.GetOmittedDownstreamCount(),
		DownstreamTruncated: response.GetDownstreamTruncated(),
		RootCausesOmitted:   response.GetOmittedRootCauseCount(),
		UpstreamTruncated:   response.GetUpstreamTruncated(),
	}
	for _, asset := range response.GetDownstreamAssets() {
		entry := qualityreport.ImpactAsset{
			Path:     qualityReportImpactPath(asset.GetTarget().GetPath()),
			TypeKey:  qualityReportEnumKey(asset.GetTarget().GetMetaType()),
			Distance: asset.GetDistance(),
		}
		if summary := asset.GetSummary(); summary != nil {
			entry.Monitored = true
			entry.AllPaused = summary.GetEnabledRuleCount() == 0
			// A monitored asset that has never produced a verdict is "never run",
			// which the renderer expresses as an empty key. The raw enum would leak
			// UNSPECIFIED into a forwarded document and disagree with the SPA.
			if summary.GetWorstStatus() != v1pb.QualityStatus_QUALITY_STATUS_UNSPECIFIED {
				entry.WorstStatusKey = qualityReportEnumKey(summary.GetWorstStatus())
			}
			entry.OpenIssueCount = summary.GetOpenIssueCount()
			if lastRun := summary.GetLastRunTime(); lastRun != nil {
				value := lastRun.AsTime()
				entry.LastRunTime = &value
			}
		}
		impact.Downstream = append(impact.Downstream, entry)
	}
	if anchor == nil {
		return impact
	}
	if windowStart := response.GetWindowStart(); windowStart != nil {
		impact.WindowStart = windowStart.AsTime()
	}
	if windowEnd := response.GetWindowEnd(); windowEnd != nil {
		impact.WindowEnd = windowEnd.AsTime()
	}
	for _, cause := range response.GetRootCauses() {
		entry := qualityreport.ImpactCause{
			Path:                  qualityReportImpactPath(cause.GetTarget().GetPath()),
			Distance:              cause.GetDistance(),
			FailingRuleCount:      cause.GetFailingRuleCount(),
			FailingExecutionCount: cause.GetFailingExecutionCount(),
		}
		if latest := cause.GetLatestFailureTime(); latest != nil {
			value := latest.AsTime()
			entry.LatestFailureTime = &value
		}
		if changed := cause.GetStructureChangedTime(); changed != nil {
			value := changed.AsTime()
			entry.StructureChangedTime = &value
		}
		impact.RootCauses = append(impact.RootCauses, entry)
	}
	return impact
}

// qualityReportImpactPath renders an impact asset's path as the report's dotted
// path, matching the target path in the scope section.
func qualityReportImpactPath(path *v1pb.QualityTargetPath) string {
	segments := make([]string, 0, 4)
	for _, segment := range []string{path.GetInstance(), path.GetDatabase(), path.GetSchema(), path.GetObject()} {
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	return strings.Join(segments, "/")
}
