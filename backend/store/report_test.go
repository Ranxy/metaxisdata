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

// The reclaimer hard-deletes unreachable reports. A share, a public link or a
// comment makes a report reachable by someone, so the anti-join set is the
// invariant: dropping one branch turns a reader's link or thread into a 404.
func TestDeleteUndeliveredSystemReportsSkipsReachableRows(t *testing.T) {
	t.Parallel()

	for _, table := range []string{"quality_agent_message_report", "quality_agent_report", "report_share", "report_share_link", "report_comment"} {
		require.Contains(t, deleteUndeliveredSystemReportsQuery, "SELECT 1 FROM "+table, "the reclaimer must skip a report referenced by %s", table)
	}
}
