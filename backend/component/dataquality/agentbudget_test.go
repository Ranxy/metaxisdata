package dataquality

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAgentTokenBudgetWindowIsTheCalendarMonth(t *testing.T) {
	t.Parallel()

	shanghai, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	now := time.Date(2026, 12, 22, 19, 30, 0, 0, shanghai)
	from, to := AgentTokenBudgetWindowFor(now, shanghai)
	require.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, shanghai), from)
	require.Equal(t, time.Date(2027, 1, 1, 0, 0, 0, 0, shanghai), to)

	// The window is cut in the supplied zone, not in UTC.
	utcFrom, _ := AgentTokenBudgetWindowFor(now, time.UTC)
	require.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), utcFrom)
	require.NotEqual(t, from, utcFrom)

	// A nil location reads as UTC.
	nilFrom, nilTo := AgentTokenBudgetWindowFor(now, nil)
	require.Equal(t, utcFrom, nilFrom)
	require.Equal(t, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), nilTo)
}
