package v1

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/component/report"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestReportViewerAndSourceMappings(t *testing.T) {
	t.Parallel()

	require.Equal(t, v1pb.ReportViewer_REPORT_VIEWER_MARKDOWN, reportViewerToV1(report.ViewerMarkdown))
	require.Equal(t, v1pb.ReportViewer_REPORT_VIEWER_HTML, reportViewerToV1(report.ViewerHTML))
	require.Equal(t, v1pb.ReportViewer_REPORT_VIEWER_DOWNLOAD, reportViewerToV1(report.ViewerDownload))
	require.Equal(t, v1pb.ReportViewer_REPORT_VIEWER_DOWNLOAD, reportViewerToV1(report.Viewer(99)))

	require.Equal(t, v1pb.ReportSource_REPORT_SOURCE_AGENT, reportSourceToV1(store.ReportSourceAgent))
	require.Equal(t, v1pb.ReportSource_REPORT_SOURCE_SYSTEM, reportSourceToV1(store.ReportSourceSystem))
	require.Equal(t, v1pb.ReportSource_REPORT_SOURCE_USER, reportSourceToV1(store.ReportSourceUser))
	require.Equal(t, v1pb.ReportSource_REPORT_SOURCE_UNSPECIFIED, reportSourceToV1("OTHER"))
}

// The conversation card is metadata-only: it must not expose the bytes or an
// owner directory read.
func TestConvertReportSummariesKeepsTheCardFields(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	out := convertReportSummariesToV1("ws", []*store.ReportMessage{{
		ResourceID: "abc", Title: "Weekly", Summary: "summary", ContentType: "text/markdown",
		SizeBytes: 123, SHA256: []byte{0xab, 0xcd}, Source: store.ReportSourceAgent, CreatedAt: created,
	}})
	require.Len(t, out, 1)
	require.Equal(t, "workspaces/ws/reports/abc", out[0].GetName())
	require.Equal(t, "Weekly", out[0].GetTitle())
	require.Equal(t, "text/markdown", out[0].GetFormat().GetContentType())
	require.Equal(t, v1pb.ReportViewer_REPORT_VIEWER_MARKDOWN, out[0].GetFormat().GetViewer())
	require.Equal(t, int64(123), out[0].GetSizeBytes())
	require.Equal(t, "abcd", out[0].GetSha256())
	require.True(t, out[0].GetCreateTime().AsTime().Equal(created))
}

// An owner-requested expiry is opt-in: no timestamp means the link never
// expires, and an explicit one must be in the future and inside the deployment
// ceiling.
func TestShareLinkExpiry(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	expiresAt, err := shareLinkExpiry(nil, now)
	require.NoError(t, err)
	require.Nil(t, expiresAt)

	requested := now.Add(30 * 24 * time.Hour)
	expiresAt, err = shareLinkExpiry(timestamppb.New(requested), now)
	require.NoError(t, err)
	require.NotNil(t, expiresAt)
	require.True(t, expiresAt.Equal(requested))

	for name, timestamp := range map[string]*timestamppb.Timestamp{
		"the past":            timestamppb.New(now.Add(-time.Minute)),
		"now":                 timestamppb.New(now),
		"beyond the ceiling":  timestamppb.New(now.Add(report.MaxShareLinkLifetime + 24*time.Hour)),
		"not a valid instant": {Seconds: 0, Nanos: 1e9},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := shareLinkExpiry(timestamp, now)
			requireInvalidArgument(t, err)
		})
	}
}

// The owner sees the newest link with an honest live answer: an expired or
// revoked link still carries its fingerprint for the UI, but exists is false.
func TestReportShareLinkToV1(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	created := now.Add(-time.Hour)
	expires := now.Add(time.Hour)
	revoked := now.Add(-time.Minute)

	require.Nil(t, reportShareLinkToV1(nil, now))

	live := reportShareLinkToV1(&store.ReportShareLinkMessage{
		TokenFingerprint: "abcdef", CreatedAt: created, ExpiresAt: &expires,
	}, now)
	require.True(t, live.GetExists())
	require.Equal(t, "abcdef", live.GetFingerprint())
	require.False(t, live.GetRevoked())
	require.True(t, live.GetExpiresAt().AsTime().Equal(expires))
	require.True(t, live.GetCreateTime().AsTime().Equal(created))

	revokedView := reportShareLinkToV1(&store.ReportShareLinkMessage{
		TokenFingerprint: "abcdef", CreatedAt: created, RevokedAt: &revoked,
	}, now)
	require.False(t, revokedView.GetExists())
	require.True(t, revokedView.GetRevoked())
	require.Nil(t, revokedView.GetExpiresAt())
}

// requireInvalidArgument asserts an InvalidArgument Connect error without
// pinning its wording.
func requireInvalidArgument(t *testing.T, err error) {
	t.Helper()
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeInvalidArgument, connectErr.Code(), "unexpected error: %v", err)
}

// The client compares short action names (manageAll, manage, comment, read), so
// the server must emit exactly those; a permission catalog string here silently
// hides every action in the UI.
func TestReportViewerPermissionsUseTheShortClientNames(t *testing.T) {
	t.Parallel()

	report := &store.ReportMessage{OwnerPrincipalID: 7, CommentsEnabled: true}
	require.Equal(t, []string{"manageAll", "manage", "comment", "read"},
		reportViewerPermissions(1, report, true))
	require.Equal(t, []string{"manage", "comment", "read"},
		reportViewerPermissions(7, report, false))
	require.Equal(t, []string{"comment", "read"},
		reportViewerPermissions(9, report, false))

	closed := &store.ReportMessage{OwnerPrincipalID: 7, CommentsEnabled: false}
	require.Equal(t, []string{"manage", "read"}, reportViewerPermissions(7, closed, false))
	require.Equal(t, []string{"read"}, reportViewerPermissions(9, closed, false))
}

// A comment's actions are the short names comment, edit, delete and resolve;
// the edit window and the reply-vs-thread rule are part of the answer.
func TestCommentPermissions(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	report := &store.ReportMessage{OwnerPrincipalID: 7, CommentsEnabled: true}
	root := &store.ReportCommentMessage{AuthorPrincipalID: 9, CreatedAt: now.Add(-time.Minute)}
	reply := &store.ReportCommentMessage{ParentID: 1, AuthorPrincipalID: 9, CreatedAt: now.Add(-time.Minute)}
	old := &store.ReportCommentMessage{AuthorPrincipalID: 9, CreatedAt: now.Add(-time.Hour)}

	require.Equal(t, []string{"comment", "edit", "delete", "resolve"},
		commentPermissions(9, report, root, false, now))
	require.Equal(t, []string{"comment", "edit", "delete"},
		commentPermissions(9, report, reply, false, now))
	require.Equal(t, []string{"comment", "delete", "resolve"},
		commentPermissions(9, report, old, false, now), "the edit window closes")
	require.Equal(t, []string{"comment", "delete", "resolve"},
		commentPermissions(7, report, root, false, now), "the owner acts on another person's thread")
	require.Equal(t, []string{"comment", "delete", "resolve"},
		commentPermissions(1, report, root, true, now), "an administrator acts on any thread")
	require.Equal(t, []string{"delete", "resolve"},
		commentPermissions(7, &store.ReportMessage{OwnerPrincipalID: 7}, root, false, now),
		"comments disabled drops the comment action but keeps thread management")
	require.Equal(t, []string{"edit", "delete", "resolve"},
		commentPermissions(9, &store.ReportMessage{OwnerPrincipalID: 7}, root, false, now),
		"the author may still edit and delete when comments are closed")
}

// A comment page is one page of roots with their replies; the extra root the
// store returns to signal a next page must not leak into the response.
func TestSplitCommentPage(t *testing.T) {
	t.Parallel()

	comments := []*store.ReportCommentMessage{
		{ID: 1},
		{ID: 2, ParentID: 1},
		{ID: 3},
		{ID: 4, ParentID: 3},
		{ID: 5}, // the extra root: its presence means there is another page
	}
	roots, replies := splitCommentPage(comments, 2)
	require.Len(t, roots, 2)
	require.Equal(t, int64(1), roots[0].ID)
	require.Equal(t, int64(3), roots[1].ID)
	require.Len(t, replies, 2)
	require.Equal(t, int64(2), replies[0].ID)
	require.Equal(t, int64(4), replies[1].ID)
}
