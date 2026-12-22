package dataquality

import (
	"errors"
	"time"
)

// ErrWorkspaceTokenBudgetExhausted is the refusal every quality-agent caller
// returns when the workspace's monthly token limit is spent. It is distinct from
// a provider rate limit: the fix is to raise the workspace limit or wait for the
// next month, not to retry the turn.
var ErrWorkspaceTokenBudgetExhausted = errors.New("the workspace reached its monthly agent token limit; raise it in Settings → Quality agents or wait for the next month")

// AgentTokenBudgetWindowFor returns the calendar month in location that contains
// now: from is the first instant of the month and to is the first instant of the
// next. The workspace's single monthly token limit is counted inside this
// window. A nil location reads as UTC.
func AgentTokenBudgetWindowFor(now time.Time, location *time.Location) (from, to time.Time) {
	if location == nil {
		location = time.UTC
	}
	local := now.In(location)
	anchor := time.Date(local.Year(), local.Month(), 1, 12, 0, 0, 0, location)
	from = localDayStart(anchor, location)
	to = localDayStart(anchor.AddDate(0, 1, 0), location)
	return from, to
}
