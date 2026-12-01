package agentrunner

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/tools/quality"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// maxAgentIssues bounds one issue-ledger read. A target with more rows than this needs a
// person, not a longer tool result; RESOLVED and ALL are explicit filters over the same
// bounded page.
const maxAgentIssues = 20

// maxIssuesResultBytes bounds the encoded tool result below the pipeline's 8 KiB
// budget. The pipeline truncates silently, which would leave the model an invalid
// JSON document; dropping whole trailing rows keeps the result parseable instead.
const maxIssuesResultBytes = 7 << 10

// agentIssueRow is one problem-ledger row as a wake reads it. It carries the issue id
// the model must report, the readable display the owner should read, and the rule it
// belongs to; the detail stays behind inspect_check.
type agentIssueRow struct {
	Issue           string `json:"issue"`
	Number          int64  `json:"number"`
	Display         string `json:"display,omitempty"`
	Target          string `json:"target,omitempty"`
	Rule            string `json:"rule,omitempty"`
	RuleNumber      int64  `json:"ruleNumber,omitempty"`
	Status          string `json:"status"`
	Severity        string `json:"severity"`
	OccurrenceCount int32  `json:"occurrenceCount"`
	FirstSeenTime   string `json:"firstSeenTime,omitempty"`
	LastSeenTime    string `json:"lastSeenTime,omitempty"`
	// LastSeenExecutionNumber is the run that last observed the problem, as the
	// number an owner cites; the row id is not shown because it is not the citation.
	LastSeenExecutionNumber int64  `json:"lastSeenExecutionNumber,omitempty"`
	MutedUntil              string `json:"mutedUntil,omitempty"`
}

// listIssues is the problem-ledger read shared by a target session and the lead. A
// FAIL is a finding, not a work item; this is the surface that proves it and gives the
// model the issue id to report instead of asking for a case.
func (e *Engine) listIssues(ctx context.Context, target quality.AgentSession, arguments string) (string, error) {
	if strings.TrimSpace(target.TargetGUID) == "" {
		return "", errors.New("a target is required")
	}
	var input struct {
		Status string `json:"status"`
		Limit  int    `json:"limit"`
	}
	if strings.TrimSpace(arguments) != "" {
		if err := json.Unmarshal([]byte(arguments), &input); err != nil {
			return "", errors.Wrap(err, "invalid list_issues arguments")
		}
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 10
	} else if limit > maxAgentIssues {
		limit = maxAgentIssues
	}
	find := &store.FindQualityIssueMessage{TargetGUID: &target.TargetGUID, Limit: &limit}
	if err := applyIssueStatus(find, input.Status); err != nil {
		return "", err
	}
	issues, err := e.store.ListQualityIssues(ctx, find)
	if err != nil {
		return "", errors.Wrap(err, "failed to read the target's issues")
	}
	// Read the rules by id, not by target: an archived rule keeps its issues, and a
	// target-filtered list drops it, so the row would lose the check it is about.
	ruleIDs := make([]int64, 0, len(issues))
	seen := make(map[int64]bool, len(issues))
	for _, issue := range issues {
		if issue != nil && !seen[issue.RuleID] {
			seen[issue.RuleID] = true
			ruleIDs = append(ruleIDs, issue.RuleID)
		}
	}
	var rules []*store.QualityRuleMessage
	if len(ruleIDs) > 0 {
		rules, err = e.store.ListQualityRulesByIDs(ctx, ruleIDs)
		if err != nil {
			return "", errors.Wrap(err, "failed to read the issues' rules")
		}
	}
	rows := agentIssueRows(issues, rules, e.issueLastSeenExecutionNumbers(ctx, issues))
	payload := map[string]any{"target": target.TargetGUID}
	for {
		payload["issues"] = rows
		encoded, err := marshalJSON(payload)
		if err != nil {
			return "", err
		}
		if len(encoded) <= maxIssuesResultBytes || len(rows) == 0 {
			return encoded, nil
		}
		rows = rows[:len(rows)-1]
		payload["truncated"] = true
	}
}

// applyIssueStatus maps the model's status word onto the ledger's own definition of
// open: an acknowledged issue is still an unresolved problem, so OPEN is the
// "not RESOLVED" predicate rather than a single enum value.
func applyIssueStatus(find *store.FindQualityIssueMessage, value string) error {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "", "OPEN":
		find.OpenOnly = true
	case "ACKNOWLEDGED":
		find.Statuses = []storepb.QualityIssueStatus{storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_ACKNOWLEDGED}
	case "RESOLVED":
		find.Statuses = []storepb.QualityIssueStatus{storepb.QualityIssueStatus_QUALITY_ISSUE_STATUS_RESOLVED}
	case "ALL":
		// No status predicate: the caller asked for the whole ledger.
	default:
		return errors.Errorf("unknown issue status %q: use OPEN, ACKNOWLEDGED, RESOLVED or ALL", value)
	}
	return nil
}

// issueLastSeenExecutionNumbers resolves the row ids of the executions an issue page
// names to their citation numbers. One batch read, best effort: the number is how a
// report cites the run, so a failed read leaves it zero instead of failing the page.
func (e *Engine) issueLastSeenExecutionNumbers(ctx context.Context, issues []*store.QualityIssueMessage) map[int64]int64 {
	ids := make([]int64, 0, len(issues))
	seen := make(map[int64]bool, len(issues))
	for _, issue := range issues {
		if issue == nil || issue.LastSeenExecutionID == nil {
			continue
		}
		id := *issue.LastSeenExecutionID
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	executions, err := e.store.ListQualityExecutions(ctx, &store.FindQualityExecutionMessage{IDs: ids})
	if err != nil {
		slog.Debug("failed to read the executions of owner-facing issue references", slog.Any("error", err))
		return nil
	}
	numbers := make(map[int64]int64, len(executions))
	for _, execution := range executions {
		if execution != nil {
			numbers[execution.ID] = execution.Number
		}
	}
	return numbers
}

// agentIssueRows projects a bounded page. The rule map is built once so a page of
// issues does not query the registry per row.
func agentIssueRows(issues []*store.QualityIssueMessage, rules []*store.QualityRuleMessage, lastSeenNumbers map[int64]int64) []agentIssueRow {
	byID := make(map[int64]*store.QualityRuleMessage, len(rules))
	for _, rule := range rules {
		if rule != nil {
			byID[rule.ID] = rule
		}
	}
	rows := make([]agentIssueRow, 0, len(issues))
	for _, issue := range issues {
		if issue == nil {
			continue
		}
		row := agentIssueRow{
			Issue:           "qualityIssues/" + issue.ResourceID,
			Number:          issue.Number,
			Target:          issue.TargetGUID,
			Status:          strings.TrimPrefix(issue.Status.String(), "QUALITY_ISSUE_STATUS_"),
			Severity:        strings.TrimPrefix(issue.Severity.String(), "QUALITY_SEVERITY_"),
			OccurrenceCount: issue.OccurrenceCount,
			FirstSeenTime:   issue.FirstSeenAt.UTC().Format(time.RFC3339),
			LastSeenTime:    issue.LastSeenAt.UTC().Format(time.RFC3339),
		}
		// The readable identity is the check title on its target. The rule head may be
		// archived (the issue is still a problem) or gone entirely, so the path falls
		// back to the one the target GUID itself encodes.
		path := dataquality.TargetPathFromGUID(issue.TargetGUID)
		title := ""
		if rule := byID[issue.RuleID]; rule != nil {
			row.Rule = "qualityRules/" + rule.ResourceID
			row.RuleNumber = rule.Number
			title = rule.Title
			// The scanned snapshot is never nil but can be the empty object; an empty
			// path falls back to the identity the issue's GUID carries.
			if rule.TargetPath != nil && dataquality.TargetDisplayPath(rule.TargetPath) != "" {
				path = rule.TargetPath
			}
		}
		row.Display, _ = dataquality.RenderReferenceLabel(title, path)
		if issue.LastSeenExecutionID != nil && lastSeenNumbers != nil {
			row.LastSeenExecutionNumber = lastSeenNumbers[*issue.LastSeenExecutionID]
		}
		if issue.MutedUntil != nil {
			row.MutedUntil = issue.MutedUntil.UTC().Format(time.RFC3339)
		}
		rows = append(rows, row)
	}
	return rows
}
