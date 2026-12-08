package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A report row is the metadata the API renders and the access decision reads,
// so the scan must keep the owner, the lifecycle marks and the blob address.
func TestScanReportRoundTripsTheColumns(t *testing.T) {
	t.Parallel()

	ready := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	created := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	periodStart := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	message, err := scanReport(&fakeScanner{values: []any{
		int64(11), "RptAbc12345", "ws", int32(7), int32(8), int64(3), int64(4),
		"AGENT", "Weekly report", "summary", "text/markdown", int64(2048),
		[]byte{0xab, 0xcd}, "pg", "RptAbc12345", &periodStart, (*time.Time)(nil),
		true, &ready, "report-card:session:1:abcd", created, (*time.Time)(nil),
	}})
	require.NoError(t, err)
	require.Equal(t, int64(11), message.ID)
	require.Equal(t, "RptAbc12345", message.ResourceID)
	require.Equal(t, "ws", message.WorkspaceID)
	require.Equal(t, int32(7), message.OwnerPrincipalID)
	require.Equal(t, int32(8), message.CreatedByPrincipalID)
	require.Equal(t, int64(3), message.AgentID)
	require.Equal(t, int64(4), message.SessionID)
	require.Equal(t, "AGENT", message.Source)
	require.Equal(t, "Weekly report", message.Title)
	require.Equal(t, "text/markdown", message.ContentType)
	require.Equal(t, int64(2048), message.SizeBytes)
	require.Equal(t, []byte{0xab, 0xcd}, message.SHA256)
	require.Equal(t, "pg", message.BlobStore)
	require.Equal(t, "RptAbc12345", message.BlobKey)
	require.NotNil(t, message.PeriodStart)
	require.Nil(t, message.PeriodEnd)
	require.True(t, message.WorkspaceVisible)
	require.NotNil(t, message.ReadyAt)
	require.Equal(t, "report-card:session:1:abcd", message.IdempotencyKey)
	require.True(t, message.CreatedAt.Equal(created))
	require.Nil(t, message.DeletedAt)
}

// The reclaimers hard-delete unreachable reports. Workspace-wide visibility and
// a share, public link or comment each make a report reachable by someone, so the
// anti-join set is the invariant: dropping one branch turns a reader's link or
// thread into a 404, and dropping workspace_visible deletes a report every member
// can still open.
func TestUndeliveredReportReclaimersSkipReachableRows(t *testing.T) {
	t.Parallel()

	for name, query := range map[string]string{
		"system": deleteUndeliveredSystemReportsQuery,
		"agent":  deleteUndeliveredAgentReportsQuery,
	} {
		require.Contains(t, query, "NOT report.workspace_visible", "the %s reclaimer must skip a workspace-visible report", name)
		for _, table := range []string{"report_share", "report_share_link", "report_comment"} {
			require.Contains(t, query, "SELECT 1 FROM "+table, "the %s reclaimer must skip a report referenced by %s", name, table)
		}
	}
	// The system reclaimer also skips the two delivery links.
	for _, table := range []string{"quality_agent_message_report", "quality_agent_report"} {
		require.Contains(t, deleteUndeliveredSystemReportsQuery, "SELECT 1 FROM "+table)
	}
	require.Contains(t, deleteUndeliveredAgentReportsQuery, "SELECT 1 FROM quality_agent_message_report")
}

// The list's created_at window carries the caller's date filter. Dropping either
// predicate answers the whole workspace when the caller asked for one day, and a
// closed end (`created_at <= $11`) returns the boundary report in both adjacent
// days, so the window stays half-open and the column stays created_at — the same
// column the list is ordered by.
func TestListReportsQueryBoundsCreatedAtHalfOpen(t *testing.T) {
	t.Parallel()

	require.Contains(t, listReportsQuery, "($10::timestamptz IS NULL OR created_at >= $10)")
	require.Contains(t, listReportsQuery, "($11::timestamptz IS NULL OR created_at < $11)")
	require.Contains(t, listReportsQuery, "ORDER BY created_at DESC, id DESC")
}

// The query guard above cannot see the argument binding, and the two window
// bounds are not interchangeable: binding them the other way round answers the
// complement of the window the caller asked for, with no error anywhere.
func TestListReportsArgsBindTheWindowLast(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	args := listReportsArgs(&FindReportMessage{
		WorkspaceID: "ws",
		StartAt:     &start,
		EndAt:       &end,
	}, 51)

	require.Len(t, args, 11)
	require.Same(t, &start, args[9], "the window start binds $10")
	require.Same(t, &end, args[10], "the window end binds $11")
}
