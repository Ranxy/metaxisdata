package dataquality

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func mustUsageLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(name)
	require.NoError(t, err)
	return location
}

// The window ends with the local day that contains now and has exactly the requested
// number of contiguous buckets.
func TestAgentUsageWindowEndsToday(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 29, 18, 30, 0, 0, time.UTC)
	window := AgentUsageWindowFor(now, 30, mustUsageLocation(t, "Asia/Shanghai"))
	require.Len(t, window.Dates, 30)
	require.Equal(t, "2026-11-30", window.Dates[29], "18:30 UTC is already the 30th in Shanghai")
	require.Equal(t, "2026-11-01", window.Dates[0])
	require.Equal(t, "2026-11-01", window.From.In(mustUsageLocation(t, "Asia/Shanghai")).Format("2006-01-02"))
	require.Equal(t, time.Date(2026, 11, 1, 0, 0, 0, 0, mustUsageLocation(t, "Asia/Shanghai")), window.From)
	require.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, mustUsageLocation(t, "Asia/Shanghai")), window.To)

	dayFrom, dayTo := window.DayWindow()
	require.Equal(t, "2026-11-30", dayFrom.In(mustUsageLocation(t, "Asia/Shanghai")).Format("2006-01-02"))
	require.Equal(t, window.To, dayTo)
}

// A zero or negative request reads as the default; a request beyond the cap is
// clamped instead of reading an unbounded window.
func TestAgentUsageWindowClampsDays(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	require.Len(t, AgentUsageWindowFor(now, 0, time.UTC).Dates, DefaultAgentUsageDays)
	require.Len(t, AgentUsageWindowFor(now, -3, time.UTC).Dates, DefaultAgentUsageDays)
	require.Len(t, AgentUsageWindowFor(now, MaxAgentUsageDays+1, time.UTC).Dates, MaxAgentUsageDays)
	require.Len(t, AgentUsageWindowFor(now, 7, time.UTC).Dates, 7)
}

// A daylight-saving day is one bucket: the window is built from local midnights, not
// from 24-hour steps, so the spring-forward day is 23 hours and the fall-back day is
// 25 hours long.
func TestAgentUsageWindowKeepsDaylightSavingDaysWhole(t *testing.T) {
	t.Parallel()

	newYork := mustUsageLocation(t, "America/New_York")
	// 2026-03-08 is the spring-forward day in New York; 2026-11-01 is the fall-back day.
	spring := AgentUsageWindowFor(time.Date(2026, 3, 9, 4, 0, 0, 0, time.UTC), 3, newYork)
	require.Equal(t, []string{"2026-03-07", "2026-03-08", "2026-03-09"}, spring.Dates)
	require.Equal(t, 23*time.Hour, spring.From.AddDate(0, 0, 2).Sub(spring.From.AddDate(0, 0, 1)))

	fall := AgentUsageWindowFor(time.Date(2026, 11, 2, 5, 0, 0, 0, time.UTC), 3, newYork)
	require.Equal(t, []string{"2026-10-31", "2026-11-01", "2026-11-02"}, fall.Dates)
	require.Equal(t, 25*time.Hour, fall.From.AddDate(0, 0, 2).Sub(fall.From.AddDate(0, 0, 1)))
}

// The window crosses a year boundary without special cases.
func TestAgentUsageWindowCrossesTheYear(t *testing.T) {
	t.Parallel()

	window := AgentUsageWindowFor(time.Date(2027, 1, 5, 12, 0, 0, 0, time.UTC), 7, time.UTC)
	require.Equal(t, "2026-12-30", window.Dates[0])
	require.Equal(t, "2027-01-05", window.Dates[6])
}

// A nil location falls back to UTC instead of panicking.
func TestAgentUsageWindowDefaultsToUTC(t *testing.T) {
	t.Parallel()

	window := AgentUsageWindowFor(time.Date(2026, 11, 29, 23, 30, 0, 0, time.UTC), 1, nil)
	require.Equal(t, []string{"2026-11-29"}, window.Dates)
}

// Some zones skip local midnight on a DST transition. The buckets must still be one
// distinct civil date each, and the day must start at the transition instant rather
// than collapsing into the previous date.
func TestAgentUsageWindowHandlesZonesThatSkipMidnight(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		zone string
		now  time.Time
		// skipDate is the civil date whose 00:00 does not exist.
		skipDate string
	}{
		{
			zone:     "America/Santiago",
			now:      time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC),
			skipDate: "2026-09-06",
		},
		{
			zone:     "America/Havana",
			now:      time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC),
			skipDate: "2026-03-08",
		},
		{
			zone:     "Asia/Beirut",
			now:      time.Date(2026, 3, 29, 12, 0, 0, 0, time.UTC),
			skipDate: "2026-03-29",
		},
	} {
		location := mustUsageLocation(t, testCase.zone)
		window := AgentUsageWindowFor(testCase.now, 7, location)
		require.Len(t, window.Dates, 7)
		localToday := testCase.now.In(location).Format("2006-01-02")
		require.Equal(t, localToday, window.Dates[6], "%s: the last bucket is the local day", testCase.zone)
		seen := make(map[string]bool, len(window.Dates))
		for index, date := range window.Dates {
			require.False(t, seen[date], "%s: duplicate bucket %s", testCase.zone, date)
			seen[date] = true
			if index > 0 {
				previous, err := time.Parse("2006-01-02", window.Dates[index-1])
				require.NoError(t, err)
				require.Equal(t, previous.AddDate(0, 0, 1).Format("2006-01-02"), date,
					"%s: buckets are contiguous", testCase.zone)
			}
		}
		from, to := window.DayWindow()
		require.Equal(t, localToday, from.In(location).Format("2006-01-02"))
		require.True(t, to.After(from))
		// The skipped date still gets a real start: the transition instant, which is
		// the first minute of that civil date rather than the previous day's 23:00.
		skipped, err := time.Parse("2006-01-02", testCase.skipDate)
		require.NoError(t, err)
		start := localDayStart(skipped, location)
		require.Equal(t, testCase.skipDate, start.In(location).Format("2006-01-02"),
			"%s: the skipped day starts at the transition", testCase.zone)
		require.NotZero(t, start.In(location).Hour(),
			"%s: local midnight does not exist on the skipped day", testCase.zone)
	}
}
