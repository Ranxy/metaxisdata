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
	// To is the first instant after today, the exclusive upper bound.
	To time.Time
	// location and today keep the today bucket exact in zones whose transition
	// skips local midnight; both are set by AgentUsageWindowFor.
	location *time.Location
	today    time.Time
}

// DayWindow is the today bucket inside a window: the first instant of today and
// the first instant after it.
func (w AgentUsageWindow) DayWindow() (from, to time.Time) {
	if w.location == nil {
		return w.To.AddDate(0, 0, -1), w.To
	}
	return localDayStart(w.today, w.location), localDayStart(w.today.AddDate(0, 0, 1), w.location)
}

// AgentUsageWindowFor returns the clamped daily buckets ending with the local day
// that contains now, cut in location. Each bucket starts at a local day start rather
// than at now minus 24-hour steps, so a daylight-saving day is 23 or 25 hours long
// and still one bucket. A nil location reads as UTC.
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
	// A noon anchor always exists, so the civil dates are computed from it and are
	// never shifted by a transition that skips local midnight.
	anchor := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, location)
	oldest := anchor.AddDate(0, 0, -(days - 1))
	tomorrow := anchor.AddDate(0, 0, 1)
	dates := make([]string, days)
	for index := range dates {
		dates[index] = oldest.AddDate(0, 0, index).Format("2006-01-02")
	}
	return AgentUsageWindow{
		Dates:    dates,
		From:     localDayStart(oldest, location),
		To:       localDayStart(tomorrow, location),
		location: location,
		today:    anchor,
	}
}

// localDayStart returns the first instant of the civil day that contains date. In a
// zone whose transition skips local midnight (America/Santiago, Asia/Beirut), the
// day starts at the transition hour instead; a plain time.Date at midnight would
// resolve to the previous day and collapse two buckets into one.
func localDayStart(date time.Time, location *time.Location) time.Time {
	year, month, day := date.Date()
	wanted := date.Format("2006-01-02")
	for hour := 0; hour < 24; hour++ {
		candidate := time.Date(year, month, day, hour, 0, 0, 0, location)
		if candidate.Format("2006-01-02") == wanted {
			return candidate
		}
	}
	// A civil day that does not exist at all (a date-line shift) has no first
	// instant; fall back to the normalized midnight rather than looping forever.
	return time.Date(year, month, day, 0, 0, 0, 0, location)
}
