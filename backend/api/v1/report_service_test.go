package v1

import (
	"context"
	"encoding/hex"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/report"
	"github.com/Ranxy/metaxisdata/backend/component/state"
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

// The picker search is counted per signed-in principal: an exhausted caller is
// refused while another caller keeps its own bucket. A source-address key would
// let one signed-in script spend everyone's budget behind one proxy.
func TestReportShareCandidateSearchIsThrottledPerCaller(t *testing.T) {
	t.Parallel()

	stateCfg, err := state.New(nil)
	require.NoError(t, err)
	service := &ReportService{stateCfg: stateCfg}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	caller := context.WithValue(context.Background(), common.UserContextKey, &store.UserMessage{ID: 7})
	otherCaller := context.WithValue(context.Background(), common.UserContextKey, &store.UserMessage{ID: 8})

	spent := 0
	for stateCfg.ReportShareCandidateRequestLimiter.Allow("user:7", now) {
		spent++
	}
	require.Positive(t, spent, "the seeded key has a budget to spend")

	require.False(t, service.allowReportShareCandidateSearch(caller, now), "the caller's budget is spent")
	require.True(t, service.allowReportShareCandidateSearch(otherCaller, now), "another caller has its own bucket")
}

// The stored member type is an open string (the column predates the API enum);
// the projection exposes only the closed set, and an unknown value is
// UNSPECIFIED rather than guessed.
func TestReportShareMemberTypeMapping(t *testing.T) {
	t.Parallel()

	require.Equal(t, v1pb.ReportShareMemberType_REPORT_SHARE_MEMBER_TYPE_USER,
		reportShareMemberTypeToV1("USER"))
	require.Equal(t, v1pb.ReportShareMemberType_REPORT_SHARE_MEMBER_TYPE_GROUP,
		reportShareMemberTypeToV1("GROUP"))
	require.Equal(t, v1pb.ReportShareMemberType_REPORT_SHARE_MEMBER_TYPE_UNSPECIFIED,
		reportShareMemberTypeToV1(""))
	require.Equal(t, v1pb.ReportShareMemberType_REPORT_SHARE_MEMBER_TYPE_UNSPECIFIED,
		reportShareMemberTypeToV1("SOMETHING_ELSE"))
}

// A saved quality report is a person's report, so the dedupe key names the owner:
// two people saving the same report must not converge on one private report,
// while the same person's repeat save of unchanged content still deduplicates.
// The key carries only the stable identity: the renderer normalises the request's
// language/meta-type/window, so those spellings never reach the key (a key that
// included them would let one document mint another key, and another 2 MiB row).
func TestQualityExportDeduplicationIsPerOwner(t *testing.T) {
	t.Parallel()

	const fingerprint = "0123456789abcdef"
	first := qualityExportIdempotencyKey(7, "inst;db;public;users", fingerprint)
	require.Contains(t, first, "quality-export:7:inst;db;public;users:"+fingerprint)
	require.Equal(t, first, qualityExportIdempotencyKey(7, "inst;db;public;users", fingerprint),
		"the same owner, target and content deduplicate")
	require.NotEqual(t, first, qualityExportIdempotencyKey(8, "inst;db;public;users", fingerprint),
		"another owner writes their own report")
	require.NotEqual(t, first, qualityExportIdempotencyKey(7, "inst;db;public;orders", fingerprint),
		"another target is another report")
	require.NotEqual(t, first, qualityExportIdempotencyKey(7, "inst;db;public;users", "fedcba9876543210"),
		"changed content is another report")
}

// The create_time bounds are optional, and an unset one must leave that side of
// the window open: mapping an unset end onto a zero time silently answers no
// reports at all, because `created_at < year 1` never holds. A bound outside the
// calendar the timestamp column stores, and an inverted window, are the caller's
// error — answering them with an internal error or an empty list both mislead.
func TestReportListWindow(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)

	t.Run("unset bounds leave the window open", func(t *testing.T) {
		t.Parallel()
		startAt, endAt, err := reportListWindow(nil, nil)
		require.NoError(t, err)
		require.Nil(t, startAt)
		require.Nil(t, endAt)
	})

	t.Run("one bound leaves the other side open", func(t *testing.T) {
		t.Parallel()
		startAt, endAt, err := reportListWindow(timestamppb.New(start), nil)
		require.NoError(t, err)
		require.True(t, startAt.Equal(start))
		require.Nil(t, endAt)
	})

	t.Run("an out-of-range timestamp is invalid, not internal", func(t *testing.T) {
		t.Parallel()
		_, _, err := reportListWindow(&timestamppb.Timestamp{Seconds: 253402300800000}, nil)
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	t.Run("an inverted window is invalid, not empty", func(t *testing.T) {
		t.Parallel()
		_, _, err := reportListWindow(timestamppb.New(end), timestamppb.New(start))
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
}

// A leaked public link is bounded by its own token digest, not only by the
// caller's address: reads of one link share one bucket while another link keeps
// its own. A service without the state (a unit test, a process without the
// component) charges nothing.
func TestAnonymousReportReadsAreThrottledPerTokenDigest(t *testing.T) {
	t.Parallel()

	stateCfg, err := state.New(nil)
	require.NoError(t, err)
	service := &ReportService{stateCfg: stateCfg}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	hash := report.ShareLinkTokenHash("one-token")
	require.True(t, service.allowReportShareTokenRead(hash, now), "the first read is inside the budget")
	for stateCfg.ReportShareTokenRequestLimiter.Allow(hex.EncodeToString(hash), now) {
	}
	require.False(t, service.allowReportShareTokenRead(hash, now), "the link's budget is spent")
	require.True(t, service.allowReportShareTokenRead(report.ShareLinkTokenHash("another-token"), now),
		"another link has its own bucket")
	require.True(t, (&ReportService{}).allowReportShareTokenRead(hash, now), "no state means no budget")
}

// A page's batched name directory is what the projection reads: the store is
// never touched per row, an absent id names nothing (the account may have been
// deleted between the snapshot and the read), and the agent id projects as a
// resource id.
func TestBatchedDisplayNamesProjectWithoutPerRowReads(t *testing.T) {
	t.Parallel()

	// A service without a store: the batched branch must not need one.
	service := &ReportService{}
	ctx := context.Background()
	batched := &reportDisplayNames{
		users:  map[int]string{7: "Ada"},
		agents: map[int64]string{3: "agent-3"},
	}

	require.Equal(t, "Ada", service.reportOwnerDisplayName(ctx, &store.ReportMessage{OwnerPrincipalID: 7}, batched))
	require.Empty(t, service.reportOwnerDisplayName(ctx, &store.ReportMessage{OwnerPrincipalID: 8}, batched),
		"an owner absent from the batch renders no name")
	require.Equal(t, "agent-3", service.reportAgentResourceID(ctx, &store.ReportMessage{AgentID: 3}, batched))
	require.Empty(t, service.reportAgentResourceID(ctx, &store.ReportMessage{AgentID: 4}, batched),
		"an agent absent from the batch renders no resource")

	require.Equal(t, "Ada", displayNameFor(batched.users, 7))
	require.Empty(t, displayNameFor(batched.users, 8))
	require.Empty(t, displayNameFor(nil, 7))
	require.Empty(t, displayNameFor(batched.users, 0))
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

	viewer := &store.ReportMessage{OwnerPrincipalID: 7}
	require.Equal(t, []string{"manageAll", "manage", "comment", "read"},
		reportViewerPermissions(1, viewer, true))
	require.Equal(t, []string{"manage", "comment", "read"},
		reportViewerPermissions(7, viewer, false))
	require.Equal(t, []string{"comment", "read"},
		reportViewerPermissions(9, viewer, false))
}

// A comment's actions are the short names comment, edit, delete and resolve;
// the edit window and the reply-vs-thread rule are part of the answer.
func TestCommentPermissions(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	report := &store.ReportMessage{OwnerPrincipalID: 7}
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
	roots, replies, more := splitCommentPage(comments, 2)
	require.Len(t, roots, 2)
	require.Equal(t, int64(1), roots[0].ID)
	require.Equal(t, int64(3), roots[1].ID)
	require.Len(t, replies, 2)
	require.Equal(t, int64(2), replies[0].ID)
	require.Equal(t, int64(4), replies[1].ID)
	require.True(t, more, "the extra root means another page exists")

	// Replies ride along with their roots, so a page whose roots all fit must not
	// claim another page just because the threads are busy. Counting the whole
	// slice produced a page token whose page was empty.
	busy := []*store.ReportCommentMessage{
		{ID: 10},
		{ID: 11, ParentID: 10},
		{ID: 12, ParentID: 10},
		{ID: 13, ParentID: 10},
		{ID: 14, ParentID: 10},
		{ID: 20},
		{ID: 21, ParentID: 20},
		{ID: 22, ParentID: 20},
	}
	roots, replies, more = splitCommentPage(busy, 2)
	require.Len(t, roots, 2)
	require.Len(t, replies, 6)
	require.False(t, more, "two roots fit the page even though their replies outnumber it")
}
