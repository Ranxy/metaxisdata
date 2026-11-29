package dataquality

import "time"

// DefaultAgentUsageDays is the reporting window the agent usage read returns when
// the caller does not name one: the last 30 days, today included.
const DefaultAgentUsageDays = 30

// MaxAgentUsageDays bounds one agent usage read. The transcript is the ledger and is
// not pruned in this release, but a read that could ask for years of days would be
// unbounded work for a page; 90 days answers "this quarter".
const MaxAgentUsageDays = 90

// AgentUsageWindow is one request's daily bucket plan.
type AgentUsageWindow struct {
	// Dates are the YYYY-MM-DD labels of the buckets, oldest first; the last one is
	// the day that contains the request's now.
	Dates []string
	// From is the local midnight that opens the oldest bucket.
	From time.Time
	// To is the local midnight after today, the exclusive upper bound.
	To time.Time
}

// DayWindow is the today bucket inside a window: the local midnight that opens
// today and the exclusive midnight after it.
func (w AgentUsageWindow) DayWindow() (from, to time.Time) {
	return w.To.AddDate(0, 0, -1), w.To
}

// AgentUsageWindowFor returns the clamped daily buckets ending with the local day
// that contains now, cut in location. Each bucket starts at a local midnight built
// with time.Date rather than by adding 24 hours, so a daylight-saving day is 23 or
// 25 hours long and still one bucket. A nil location reads as UTC.
func AgentUsageWindowFor(now time.Time, days int, location *time.Location) AgentUsageWindow {
	if location == nil {
		location = time.UTC
	}
	if days <= 0 {
		days = DefaultAgentUsageDays
	}
	if days > MaxAgentUsageDays {
		days = MaxAgentUsageDays
	}
	local := now.In(location)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location)
	from := today.AddDate(0, 0, -(days - 1))
	dates := make([]string, days)
	for index := range dates {
		dates[index] = from.AddDate(0, 0, index).Format("2006-01-02")
	}
	return AgentUsageWindow{
		Dates: dates,
		From:  from,
		To:    today.AddDate(0, 0, 1),
	}
}
