package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/lib/pq"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// QualityAgentReportPeriod is the report's period shape. Reports are always
// generated synchronously by the scheduled DAILY/WEEKLY runner.
type QualityAgentReportPeriod int16

const (
	QualityAgentReportPeriodDaily  QualityAgentReportPeriod = 1
	QualityAgentReportPeriodWeekly QualityAgentReportPeriod = 2
)

// QualityAgentReportMessage is one per-agent patrol report.
type QualityAgentReportMessage struct {
	ID                   int64
	ResourceID           string
	WorkspaceID          string
	AgentID              int64
	PeriodKind           QualityAgentReportPeriod
	PeriodKey            string
	PeriodStart          time.Time
	PeriodEnd            time.Time
	Scope                []string
	TargetCount          int32
	CoveredTargetCount   int32
	RuleCount            int32
	ExecutionCount       int32
	PassedCount          int32
	WarnedCount          int32
	FailedCount          int32
	ErroredCount         int32
	NewIssueCount        int32
	OpenIssueCount       int32
	PendingProposalCount int32
	// RepairedCount, EscalatedCount and OpenCaseCount are the agent's work items: what it settled by
	// itself in the period, what it handed to a person, and what is still in progress now.
	RepairedCount  int32
	EscalatedCount int32
	OpenCaseCount  int32
	BodyMarkdown   string
	// ReportID points at the durable report artifact; 0 for a legacy row.
	ReportID    int64
	CreatedAt   time.Time
	GeneratedAt *time.Time
}

const qualityAgentReportColumns = `id, resource_id, workspace_id, agent_id,
	period_kind, period_key, period_start, period_end, scope, target_count,
	covered_target_count, rule_count, execution_count, passed_count, warned_count,
	failed_count, errored_count, new_issue_count, open_issue_count,
	pending_proposal_count, repaired_count, escalated_count, open_case_count,
	body_markdown, COALESCE(report_id, 0), created_at, generated_at`

// CreateQualityAgentReport inserts one report row. The unique (agent, period) index
// makes a retried tick converge on one report; an existing row is returned with
// created=false.
func (s *Store) CreateQualityAgentReport(ctx context.Context, message *QualityAgentReportMessage) (*QualityAgentReportMessage, bool, error) {
	if message == nil || message.AgentID <= 0 || message.WorkspaceID == "" {
		return nil, false, common.Errorf(common.Invalid, "a report needs an agent and a workspace")
	}
	resourceID := message.ResourceID
	var err error
	if resourceID == "" {
		resourceID, err = common.RandomString(12)
		if err != nil {
			return nil, false, errors.Wrap(err, "failed to generate the report id")
		}
	}
	row := s.GetDB().QueryRowContext(ctx, `
		INSERT INTO quality_agent_report
			(resource_id, workspace_id, agent_id, period_kind, period_key,
			 period_start, period_end, scope, target_count, covered_target_count,
			 rule_count, execution_count, passed_count, warned_count, failed_count,
			 errored_count, new_issue_count, open_issue_count, pending_proposal_count,
			 repaired_count, escalated_count, open_case_count, body_markdown, generated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15,
			$16, $17, $18, $19, $20, $21, $22, $23, $24)
		ON CONFLICT (agent_id, period_key) DO NOTHING
		RETURNING `+qualityAgentReportColumns,
		resourceID, message.WorkspaceID, message.AgentID,
		int16(message.PeriodKind), message.PeriodKey, message.PeriodStart, message.PeriodEnd,
		pq.Array(message.Scope), message.TargetCount, message.CoveredTargetCount,
		message.RuleCount, message.ExecutionCount, message.PassedCount, message.WarnedCount,
		message.FailedCount, message.ErroredCount, message.NewIssueCount,
		message.OpenIssueCount, message.PendingProposalCount, message.RepairedCount,
		message.EscalatedCount, message.OpenCaseCount, message.BodyMarkdown,
		message.GeneratedAt)
	created, err := scanQualityAgentReport(row)
	if errors.Is(err, sql.ErrNoRows) {
		existing, readErr := s.GetQualityAgentReportByPeriod(ctx, message.AgentID, message.PeriodKey)
		if readErr != nil {
			return nil, false, readErr
		}
		if existing == nil {
			return nil, false, errors.New("the report period conflicted but no row was found")
		}
		return existing, false, nil
	}
	if err != nil {
		return nil, false, errors.Wrap(err, "failed to create the quality agent report")
	}
	return created, true, nil
}

// GetQualityAgentReportByPeriod reads one period's report; nil means absent.
func (s *Store) GetQualityAgentReportByPeriod(ctx context.Context, agentID int64, periodKey string) (*QualityAgentReportMessage, error) {
	message, err := scanQualityAgentReport(s.GetDB().QueryRowContext(ctx,
		`SELECT `+qualityAgentReportColumns+` FROM quality_agent_report
		 WHERE agent_id = $1 AND period_key = $2`, agentID, periodKey))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to read the quality agent report")
	}
	return message, nil
}

// ListQualityAgentReports lists an agent's reports, newest first.
func (s *Store) ListQualityAgentReports(ctx context.Context, agentID int64, limit int) ([]*QualityAgentReportMessage, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.GetDB().QueryContext(ctx,
		`SELECT `+qualityAgentReportColumns+` FROM quality_agent_report
		 WHERE agent_id = $1 ORDER BY period_end DESC, id DESC LIMIT $2`, agentID, limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the quality agent reports")
	}
	defer rows.Close()
	var reports []*QualityAgentReportMessage
	for rows.Next() {
		report, err := scanQualityAgentReport(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan a quality agent report")
		}
		reports = append(reports, report)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the quality agent reports")
	}
	return reports, nil
}

// QualityAgentReportSnapshot is the deterministic aggregate over one agent's scope.
type QualityAgentReportSnapshot struct {
	Scope                []string
	TargetCount          int32
	CoveredTargetCount   int32
	RuleCount            int32
	ExecutionCount       int32
	PassedCount          int32
	WarnedCount          int32
	FailedCount          int32
	ErroredCount         int32
	NewIssueCount        int32
	OpenIssueCount       int32
	PendingProposalCount int32
	// RepairedCount is how many work items the agent closed by itself in the period, and
	// RepairedByClass says in what way; OpenCaseCount is the work still in progress now.
	RepairedCount   int32
	EscalatedCount  int32
	OpenCaseCount   int32
	RepairedByClass []QualityAgentCaseClassCount
	// EmptyTargets names the targets where a check could not judge because the target held no rows,
	// with how many checks each one silenced. That is a fact about the data, so the report states it
	// where a person will read it; it is never escalated, because there is nothing to decide.
	EmptyTargets []QualityAgentTargetCaseCount
}

// QualityAgentFailureClassNoVerdictEmpty is the failure class of a work item whose target held no
// rows. The class itself belongs to dataquality (ClassNoVerdictEmpty); it is spelled here because the
// store cannot import that package — it imports the store — and a test keeps the two equal.
const QualityAgentFailureClassNoVerdictEmpty = "NO_VERDICT_EMPTY"

// maxReportEmptyTargets bounds how many empty targets the report body names. A report is prose: the
// count is exact and the list is the ones worth opening.
const maxReportEmptyTargets = 8

// QualityAgentTargetCaseCount is one target and how many of its work items share a fate.
type QualityAgentTargetCaseCount struct {
	TargetGUID string
	Cases      int32
}

// QualityAgentCaseClassCount is one failure class and how many work items of it the agent settled.
type QualityAgentCaseClassCount struct {
	Class string
	Count int32
}

// BuildQualityAgentReportSnapshot aggregates one period over the agent's enrolled
// targets. The enrollment set, not the database prefix, is the scope: a target the
// agent lost is not counted, and two agents covering the same database do not
// double-count each other's targets.
func (s *Store) BuildQualityAgentReportSnapshot(ctx context.Context, agentID int64, databases []string, since, until time.Time) (*QualityAgentReportSnapshot, error) {
	snapshot := &QualityAgentReportSnapshot{Scope: append([]string(nil), databases...)}
	states := []int16{
		int16(storepb.QualityAgentEnrollmentState_QUALITY_AGENT_ENROLLMENT_STATE_PENDING),
		int16(storepb.QualityAgentEnrollmentState_QUALITY_AGENT_ENROLLMENT_STATE_ACTIVE),
		int16(storepb.QualityAgentEnrollmentState_QUALITY_AGENT_ENROLLMENT_STATE_DORMANT),
	}
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*),
			COUNT(*) FILTER (WHERE EXISTS (
				SELECT 1 FROM quality_rule r
				WHERE r.target_guid = e.target_guid AND r.state = $3
			))
		FROM quality_agent_enrollment e
		WHERE e.agent_id = $1 AND e.state = ANY($2)`,
		agentID, pq.Array(states),
		int16(storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED),
	).Scan(&snapshot.TargetCount, &snapshot.CoveredTargetCount); err != nil {
		return nil, errors.Wrap(err, "failed to count the report targets")
	}
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quality_rule
		WHERE state = $2 AND EXISTS (
			SELECT 1 FROM quality_agent_enrollment e
			WHERE e.agent_id = $1 AND e.target_guid = quality_rule.target_guid AND e.state = ANY($3)
		)`, agentID, int16(storepb.QualityRuleState_QUALITY_RULE_STATE_ENABLED), pq.Array(states),
	).Scan(&snapshot.RuleCount); err != nil {
		return nil, errors.Wrap(err, "failed to count the report rules")
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT status, COUNT(*) FROM quality_execution
		WHERE state = $2 AND finished_at >= $3 AND finished_at < $4 AND EXISTS (
			SELECT 1 FROM quality_agent_enrollment e
			WHERE e.agent_id = $1 AND e.target_guid = quality_execution.target_guid AND e.state = ANY($5)
		) GROUP BY status`,
		agentID, int16(storepb.QualityExecutionState_QUALITY_EXECUTION_STATE_COMPLETED),
		since, until, pq.Array(states))
	if err != nil {
		return nil, errors.Wrap(err, "failed to count the report executions")
	}
	defer rows.Close()
	for rows.Next() {
		var status int16
		var count int32
		if err := rows.Scan(&status, &count); err != nil {
			return nil, errors.Wrap(err, "failed to scan the report executions")
		}
		switch storepb.QualityStatus(status) {
		case storepb.QualityStatus_QUALITY_STATUS_PASS:
			snapshot.PassedCount += count
			snapshot.ExecutionCount += count
		case storepb.QualityStatus_QUALITY_STATUS_WARN:
			snapshot.WarnedCount += count
			snapshot.ExecutionCount += count
		case storepb.QualityStatus_QUALITY_STATUS_FAIL:
			snapshot.FailedCount += count
			snapshot.ExecutionCount += count
		case storepb.QualityStatus_QUALITY_STATUS_ERROR:
			snapshot.ErroredCount += count
			snapshot.ExecutionCount += count
		default:
		}
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the report executions")
	}
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE first_seen_at >= $2 AND first_seen_at < $3),
			COUNT(*) FILTER (WHERE status <> 3)
		FROM quality_issue
		WHERE EXISTS (
			SELECT 1 FROM quality_agent_enrollment e
			WHERE e.agent_id = $1 AND e.target_guid = quality_issue.target_guid AND e.state = ANY($4)
		)`, agentID, since, until, pq.Array(states),
	).Scan(&snapshot.NewIssueCount, &snapshot.OpenIssueCount); err != nil {
		return nil, errors.Wrap(err, "failed to count the report issues")
	}
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM quality_suggestion
		WHERE agent_id = $1 AND status = $2`,
		agentID, int16(storepb.QualitySuggestionStatus_QUALITY_SUGGESTION_STATUS_PENDING),
	).Scan(&snapshot.PendingProposalCount); err != nil {
		return nil, errors.Wrap(err, "failed to count the report pending proposals")
	}
	// The agent's own work items: what it settled and what it handed over inside the period, plus
	// what it is still carrying. A case is the agent's, not the target's, so this reads by agent id.
	caseRows, err := s.GetDB().QueryContext(ctx, `
		SELECT failure_class, COUNT(*) FROM quality_agent_case
		WHERE agent_id = $1 AND state = $2 AND updated_at >= $3 AND updated_at < $4
		GROUP BY failure_class ORDER BY failure_class`,
		agentID, int16(QualityAgentCaseStateResolved), since, until)
	if err != nil {
		return nil, errors.Wrap(err, "failed to count the report repaired work items")
	}
	defer caseRows.Close()
	for caseRows.Next() {
		var class string
		var count int32
		if err := caseRows.Scan(&class, &count); err != nil {
			return nil, errors.Wrap(err, "failed to scan the report repaired work items")
		}
		snapshot.RepairedCount += count
		snapshot.RepairedByClass = append(snapshot.RepairedByClass,
			QualityAgentCaseClassCount{Class: class, Count: count})
	}
	if err := caseRows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the report repaired work items")
	}
	if err := s.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE updated_at >= $2 AND updated_at < $3),
			COUNT(*) FILTER (WHERE state BETWEEN 1 AND 4)
		FROM quality_agent_case
		WHERE agent_id = $1 AND (state IN ($4, $5) OR state BETWEEN 1 AND 4)`,
		agentID, since, until,
		int16(QualityAgentCaseStateEscalated), int16(QualityAgentCaseStateFrozen),
	).Scan(&snapshot.EscalatedCount, &snapshot.OpenCaseCount); err != nil {
		return nil, errors.Wrap(err, "failed to count the report escalated work items")
	}
	// A target that held no rows is not a decision anyone owes; it is a fact about the data, and the
	// report is where a fact belongs. The list is bounded because it is prose, not a table.
	emptyRows, err := s.GetDB().QueryContext(ctx, `
		SELECT target_guid, COUNT(*) FROM quality_agent_case
		WHERE agent_id = $1 AND state = $2 AND failure_class = $3
			AND updated_at >= $4 AND updated_at < $5
		GROUP BY target_guid ORDER BY COUNT(*) DESC, target_guid LIMIT $6`,
		agentID, int16(QualityAgentCaseStateResolved), QualityAgentFailureClassNoVerdictEmpty,
		since, until, maxReportEmptyTargets)
	if err != nil {
		return nil, errors.Wrap(err, "failed to count the report empty targets")
	}
	defer emptyRows.Close()
	for emptyRows.Next() {
		var targetGUID string
		var count int32
		if err := emptyRows.Scan(&targetGUID, &count); err != nil {
			return nil, errors.Wrap(err, "failed to scan a report empty target")
		}
		snapshot.EmptyTargets = append(snapshot.EmptyTargets,
			QualityAgentTargetCaseCount{TargetGUID: targetGUID, Cases: count})
	}
	if err := emptyRows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate the report empty targets")
	}
	return snapshot, nil
}

func scanQualityAgentReport(scanner interface{ Scan(dest ...any) error }) (*QualityAgentReportMessage, error) {
	var (
		message     QualityAgentReportMessage
		periodKind  int16
		generatedAt sql.NullTime
	)
	if err := scanner.Scan(
		&message.ID, &message.ResourceID, &message.WorkspaceID, &message.AgentID,
		&periodKind, &message.PeriodKey, &message.PeriodStart, &message.PeriodEnd,
		pq.Array(&message.Scope), &message.TargetCount, &message.CoveredTargetCount,
		&message.RuleCount, &message.ExecutionCount, &message.PassedCount,
		&message.WarnedCount, &message.FailedCount, &message.ErroredCount,
		&message.NewIssueCount, &message.OpenIssueCount, &message.PendingProposalCount,
		&message.RepairedCount, &message.EscalatedCount, &message.OpenCaseCount,
		&message.BodyMarkdown, &message.ReportID, &message.CreatedAt, &generatedAt,
	); err != nil {
		return nil, err
	}
	message.PeriodKind = QualityAgentReportPeriod(periodKind)
	if generatedAt.Valid {
		value := generatedAt.Time
		message.GeneratedAt = &value
	}
	return &message, nil
}

// ListLegacyQualityAgentReports reads patrol reports that predate the report
// artifact. The maintenance pass backfills them a bounded batch at a time; a row
// whose backfill fails stays here and keeps rendering as legacy markdown.
func (s *Store) ListLegacyQualityAgentReports(ctx context.Context, limit int) ([]*QualityAgentReportMessage, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT `+qualityAgentReportColumns+` FROM quality_agent_report
		WHERE report_id IS NULL AND body_markdown <> ''
		ORDER BY id LIMIT $1`, limit)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the legacy patrol reports")
	}
	defer rows.Close()
	var reports []*QualityAgentReportMessage
	for rows.Next() {
		message, err := scanQualityAgentReport(rows)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scan the legacy patrol report")
		}
		reports = append(reports, message)
	}
	return reports, rows.Err()
}
