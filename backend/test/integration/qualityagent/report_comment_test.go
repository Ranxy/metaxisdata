//go:build integration

package qualityagent

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	reportcomponent "github.com/Ranxy/metaxisdata/backend/component/report"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// TestQualityAgentHTTPReportComments drives the comment surface through the real
// server and stores: two people, an anchored root, a reply, resolve, the edit
// window, ownership, the comments switch, notifications and the audit redaction.
func TestQualityAgentHTTPReportComments(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	adminToken := testEnv.AdminToken()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	reports := v1connect.NewReportServiceClient(httpClient, testEnv.BaseURL)
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)

	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)
	admin, err := users.GetCurrentUser(ctx, withToken(adminToken, &emptypb.Empty{}))
	require.NoError(t, err)
	adminID, err := common.GetUserID(admin.Msg.GetName())
	require.NoError(t, err)

	// A second person, shared onto the report, is the other side of every rule.
	email := fmt.Sprintf("it-report-comments-%d@example.com", time.Now().UnixNano())
	const password = "Integration-Password-1!"
	createdUser, err := users.CreateUser(ctx, withToken(adminToken, &v1pb.CreateUserRequest{
		User: &v1pb.User{Email: email, Title: "Comment author", Password: password, UserType: v1pb.UserType_END_USER},
	}))
	require.NoError(t, err)
	authorID, err := common.GetUserID(createdUser.Msg.GetName())
	require.NoError(t, err)
	authorToken, err := testEnv.LoginAs(ctx, email, password)
	require.NoError(t, err)

	content := []byte("# Commented report\n\n## Details\n\nThe ten percent figure needs a source.\n")
	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	row, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:       resourceID,
		WorkspaceID:      workspaceID,
		OwnerPrincipalID: int32(adminID),
		Source:           store.ReportSourceSystem,
		Title:            "Commented report",
		ContentType:      "text/markdown",
		SizeBytes:        int64(len(content)),
		SHA256:           sum[:],
		BlobStore:        filestore.BackendPostgres,
		BlobKey:          resourceID,
		IdempotencyKey:   "it-report-comments:" + resourceID,
	})
	require.NoError(t, err)
	require.True(t, created)
	reportName := common.FormatReport(workspaceID, resourceID)
	// The share (and the read it grants) needs a READY report.
	require.NoError(t, testEnv.Store.PutFileBlob(ctx, resourceID, content))
	require.NoError(t, testEnv.Store.MarkReportReady(ctx, row.ID))
	_, err = reports.SetReportSharing(ctx, withToken(adminToken, &v1pb.SetReportSharingRequest{
		Report:  reportName,
		Members: []string{common.FormatUserUID(authorID)},
	}))
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM notification WHERE dedupe_key LIKE 'report-%'`)
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM report WHERE id = $1`, row.ID)
		_ = testEnv.Store.DeleteFileBlob(cleanupCtx, resourceID)
	})

	anchor := &v1pb.ReportAnchor{
		Kind:         "markdown",
		Quote:        "ten percent",
		SectionId:    "md-2-details",
		SectionLabel: "§ 2 Details",
	}
	// The format's registered anchor kind is the only one accepted.
	_, err = reports.CreateReportComment(ctx, withToken(authorToken, &v1pb.CreateReportCommentRequest{
		Parent:      reportName,
		MessageBody: "wrong codec",
		Anchor:      &v1pb.ReportAnchor{Kind: "html", Quote: "ten percent"},
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = reports.CreateReportComment(ctx, withToken(authorToken, &v1pb.CreateReportCommentRequest{
		Parent:      reportName,
		MessageBody: "no quote",
		Anchor:      &v1pb.ReportAnchor{Kind: "markdown"},
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	root, err := reports.CreateReportComment(ctx, withToken(authorToken, &v1pb.CreateReportCommentRequest{
		Parent:      reportName,
		MessageBody: "Where does this number come from?",
		Anchor:      anchor,
	}))
	require.NoError(t, err)
	require.Equal(t, "Where does this number come from?", root.Msg.GetMessageBody())
	require.Equal(t, "ten percent", root.Msg.GetAnchor().GetQuote())
	require.Equal(t, "md-2-details", root.Msg.GetAnchor().GetSectionId())
	require.Equal(t, common.FormatUserUID(authorID), root.Msg.GetAuthor())
	require.Empty(t, root.Msg.GetParent())
	for _, permission := range []string{"comment", "edit", "delete", "resolve"} {
		require.Contains(t, root.Msg.GetViewerPermissions(), permission)
	}

	// The stored selector is the protojson of the store anchor.
	var sectionID, anchorKind string
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT anchor_selector->>'sectionId', anchor_kind FROM report_comment
		WHERE resource_id = $1`, resourceIDFromName(root.Msg.GetName())).Scan(&sectionID, &anchorKind))
	require.Equal(t, "md-2-details", sectionID)
	require.Equal(t, "markdown", anchorKind)

	// A reply inherits the thread's anchor and names its root.
	reply, err := reports.CreateReportComment(ctx, withToken(adminToken, &v1pb.CreateReportCommentRequest{
		Parent:      reportName,
		MessageBody: "The monthly close report.",
		ReplyTo:     root.Msg.GetName(),
	}))
	require.NoError(t, err)
	require.Equal(t, root.Msg.GetName(), reply.Msg.GetParent())
	require.Empty(t, reply.Msg.GetAnchor(), "a reply carries no anchor of its own")

	// A reply to a reply is not a thread.
	_, err = reports.CreateReportComment(ctx, withToken(authorToken, &v1pb.CreateReportCommentRequest{
		Parent:      reportName,
		MessageBody: "nested",
		ReplyTo:     reply.Msg.GetName(),
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	listed, err := reports.ListReportComments(ctx, withToken(authorToken, &v1pb.ListReportCommentsRequest{
		Parent:          reportName,
		IncludeResolved: false,
	}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetComments(), 2)
	require.Equal(t, root.Msg.GetName(), listed.Msg.GetComments()[0].GetName())
	require.Equal(t, reply.Msg.GetName(), listed.Msg.GetComments()[1].GetName())
	// The report's read contract carries the thread counts the list renders.
	withCounts, err := reports.GetReport(ctx, withToken(authorToken, &v1pb.GetReportRequest{Name: reportName}))
	require.NoError(t, err)
	require.Equal(t, int32(2), withCounts.Msg.GetCommentCount())
	require.Equal(t, int32(1), withCounts.Msg.GetUnresolvedCommentCount())

	// Only the author may edit, and only inside the window.
	edited, err := reports.UpdateReportComment(ctx, withToken(authorToken, &v1pb.UpdateReportCommentRequest{
		Name:        root.Msg.GetName(),
		MessageBody: "Which report supports this number?",
	}))
	require.NoError(t, err)
	require.True(t, edited.Msg.GetEdited())
	_, err = reports.UpdateReportComment(ctx, withToken(adminToken, &v1pb.UpdateReportCommentRequest{
		Name:        root.Msg.GetName(),
		MessageBody: "admin edit",
	}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// The thread's author and the report's owner may resolve; a reply may not.
	_, err = reports.ResolveReportComment(ctx, withToken(authorToken, &v1pb.ResolveReportCommentRequest{
		Name:     reply.Msg.GetName(),
		Resolved: true,
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	resolved, err := reports.ResolveReportComment(ctx, withToken(adminToken, &v1pb.ResolveReportCommentRequest{
		Name:     root.Msg.GetName(),
		Resolved: true,
	}))
	require.NoError(t, err)
	require.True(t, resolved.Msg.GetResolved())
	open, err := reports.ListReportComments(ctx, withToken(authorToken, &v1pb.ListReportCommentsRequest{
		Parent:          reportName,
		IncludeResolved: false,
	}))
	require.NoError(t, err)
	require.Empty(t, open.Msg.GetComments(), "the open filter hides a resolved thread")
	all, err := reports.ListReportComments(ctx, withToken(authorToken, &v1pb.ListReportCommentsRequest{
		Parent:          reportName,
		IncludeResolved: true,
	}))
	require.NoError(t, err)
	require.Len(t, all.Msg.GetComments(), 2)

	// The owner may delete another person's thread; the notification rows exist.
	// Delete the root first, while its reply is still a live row: every read hides
	// a reply whose root is gone, so the report's counts must be zero. (Deleting the
	// reply first would make the count zero even if the count query still counted
	// hidden replies.)
	_, err = reports.DeleteReportComment(ctx, withToken(adminToken, &v1pb.DeleteReportCommentRequest{Name: root.Msg.GetName()}))
	require.NoError(t, err)
	afterDelete, err := reports.GetReport(ctx, withToken(adminToken, &v1pb.GetReportRequest{Name: reportName}))
	require.NoError(t, err)
	require.Zero(t, afterDelete.Msg.GetCommentCount(),
		"a reply hidden by its deleted root must not be counted")
	require.Zero(t, afterDelete.Msg.GetUnresolvedCommentCount())
	_, err = reports.DeleteReportComment(ctx, withToken(adminToken, &v1pb.DeleteReportCommentRequest{Name: reply.Msg.GetName()}))
	require.NoError(t, err, "delete the reply the deleted root hid")

	// The audit ledger records the writes and never the prose.
	var leaked int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM audit_log
		WHERE payload->>'method' = $1
			AND payload::text LIKE '%Where does this number come from%'`,
		"/metaxisdata.v1.ReportService/CreateReportComment").Scan(&leaked))
	require.Zero(t, leaked, "the comment body must not reach the audit ledger")
	// The anchor names a slice of the report document, and the response echoes it
	// as quotedText. Report content is as ledger-sensitive as the comment body, so
	// neither the request's anchor.quote nor the response's quotedText may be
	// stored.
	var quotedLeak int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM audit_log
		WHERE payload->>'method' = $1
			AND payload::text LIKE '%ten percent%'`,
		"/metaxisdata.v1.ReportService/CreateReportComment").Scan(&quotedLeak))
	require.Zero(t, quotedLeak, "the quoted report text must not reach the audit ledger")
	var audited int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM audit_log WHERE payload->>'method' = $1`,
		"/metaxisdata.v1.ReportService/CreateReportComment").Scan(&audited))
	require.NotZero(t, audited)

	// Sharing rang the new reader's inbox, and the comment/rereply/resolve
	// notifications reached their recipients.
	for _, expected := range []struct {
		recipient int
		kind      string
	}{
		{authorID, "REPORT_NOTIFICATION_KIND_SHARED"},
		{adminID, "REPORT_NOTIFICATION_KIND_COMMENTED"},
		{authorID, "REPORT_NOTIFICATION_KIND_REPLIED"},
		{authorID, "REPORT_NOTIFICATION_KIND_RESOLVED"},
	} {
		var count int
		require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
			SELECT COUNT(*) FROM notification
			WHERE recipient_id = $1 AND payload->>'type' = 'NOTIFICATION_TYPE_REPORT'
				AND payload->'report'->>'kind' = $2`,
			expected.recipient, expected.kind).Scan(&count))
		require.NotZero(t, count, "missing %s notification for principal %d", expected.kind, expected.recipient)
	}

	// Removing a share and adding it back makes the recipient new again, so the
	// doorbell must ring again; a retried request would not, because the replace
	// reports no addition and no notification is attempted.
	_, err = reports.SetReportSharing(ctx, withToken(adminToken, &v1pb.SetReportSharingRequest{
		Report: reportName,
	}))
	require.NoError(t, err)
	_, err = reports.SetReportSharing(ctx, withToken(adminToken, &v1pb.SetReportSharingRequest{
		Report:  reportName,
		Members: []string{common.FormatUserUID(authorID)},
	}))
	require.NoError(t, err)
	var sharedCount int
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT COUNT(*) FROM notification
		WHERE recipient_id = $1 AND payload->>'type' = 'NOTIFICATION_TYPE_REPORT'
			AND payload->'report'->>'kind' = 'REPORT_NOTIFICATION_KIND_SHARED'`,
		authorID).Scan(&sharedCount))
	require.Equal(t, 2, sharedCount, "a re-added member is notified again")

	// Turning commenting off keeps the thread readable and refuses new comments.
	_, err = testEnv.Store.GetDB().ExecContext(ctx, `UPDATE report SET comments_enabled = FALSE WHERE id = $1`, row.ID)
	require.NoError(t, err)
	_, err = reports.CreateReportComment(ctx, withToken(authorToken, &v1pb.CreateReportCommentRequest{
		Parent:      reportName,
		MessageBody: "one more",
		Anchor:      anchor,
	}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = reports.ListReportComments(ctx, withToken(authorToken, &v1pb.ListReportCommentsRequest{
		Parent:          reportName,
		IncludeResolved: true,
	}))
	require.NoError(t, err, "comments stay readable when new ones are closed")
}

// A reader who cannot see the report cannot see or write its comments, and the
// answer is NotFound so the report's existence does not leak.
func TestQualityAgentHTTPReportCommentsRespectTheReportReadRule(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	adminToken := testEnv.AdminToken()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	reports := v1connect.NewReportServiceClient(httpClient, testEnv.BaseURL)
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)

	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)
	admin, err := users.GetCurrentUser(ctx, withToken(adminToken, &emptypb.Empty{}))
	require.NoError(t, err)
	adminID, err := common.GetUserID(admin.Msg.GetName())
	require.NoError(t, err)

	email := fmt.Sprintf("it-report-stranger-%d@example.com", time.Now().UnixNano())
	const password = "Integration-Password-1!"
	_, err = users.CreateUser(ctx, withToken(adminToken, &v1pb.CreateUserRequest{
		User: &v1pb.User{Email: email, Title: "Stranger", Password: password, UserType: v1pb.UserType_END_USER},
	}))
	require.NoError(t, err)
	strangerToken, err := testEnv.LoginAs(ctx, email, password)
	require.NoError(t, err)

	content := []byte("# Private report\n")
	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	row, _, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:       resourceID,
		WorkspaceID:      workspaceID,
		OwnerPrincipalID: int32(adminID),
		Source:           store.ReportSourceSystem,
		Title:            "Private report",
		ContentType:      "text/markdown",
		SizeBytes:        int64(len(content)),
		SHA256:           sum[:],
		BlobStore:        filestore.BackendPostgres,
		BlobKey:          resourceID,
		IdempotencyKey:   "it-report-stranger:" + resourceID,
	})
	require.NoError(t, err)
	require.NoError(t, testEnv.Store.PutFileBlob(ctx, resourceID, content))
	require.NoError(t, testEnv.Store.MarkReportReady(ctx, row.ID))
	reportName := common.FormatReport(workspaceID, resourceID)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM notification WHERE dedupe_key LIKE 'report-%'`)
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM report WHERE id = $1`, row.ID)
		_ = testEnv.Store.DeleteFileBlob(cleanupCtx, resourceID)
	})
	_, err = reports.ListReportComments(ctx, withToken(strangerToken, &v1pb.ListReportCommentsRequest{Parent: reportName}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = reports.CreateReportComment(ctx, withToken(strangerToken, &v1pb.CreateReportCommentRequest{
		Parent:      reportName,
		MessageBody: "hello",
		Anchor:      &v1pb.ReportAnchor{Kind: "markdown", Quote: "Private report"},
	}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

// The comment rail is newest-first and paged by thread root: a just-written
// thread lands on the first page, and an older thread (with its replies) is one
// page further back. This is what a notification deep link pages through.
func TestQualityAgentHTTPReportCommentPagesAreNewestFirst(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	adminToken := testEnv.AdminToken()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	reports := v1connect.NewReportServiceClient(httpClient, testEnv.BaseURL)
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)

	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)
	admin, err := users.GetCurrentUser(ctx, withToken(adminToken, &emptypb.Empty{}))
	require.NoError(t, err)
	adminID, err := common.GetUserID(admin.Msg.GetName())
	require.NoError(t, err)

	content := []byte("# Paged report\n\n## Details\n\nten percent\n")
	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	row, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:       resourceID,
		WorkspaceID:      workspaceID,
		OwnerPrincipalID: int32(adminID),
		Source:           store.ReportSourceSystem,
		Title:            "Paged report",
		ContentType:      "text/markdown",
		SizeBytes:        int64(len(content)),
		SHA256:           sum[:],
		BlobStore:        filestore.BackendPostgres,
		BlobKey:          resourceID,
		IdempotencyKey:   "it-report-paging:" + resourceID,
	})
	require.NoError(t, err)
	require.True(t, created)
	reportName := common.FormatReport(workspaceID, resourceID)
	require.NoError(t, testEnv.Store.PutFileBlob(ctx, resourceID, content))
	require.NoError(t, testEnv.Store.MarkReportReady(ctx, row.ID))
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM report WHERE id = $1`, row.ID)
		_ = testEnv.Store.DeleteFileBlob(cleanupCtx, resourceID)
	})

	anchor := &v1pb.ReportAnchor{Kind: "markdown", Quote: "ten percent", SectionId: "md-2-details"}
	root := func(body string) *v1pb.ReportComment {
		t.Helper()
		created, err := reports.CreateReportComment(ctx, withToken(adminToken, &v1pb.CreateReportCommentRequest{
			Parent:      reportName,
			MessageBody: body,
			Anchor:      anchor,
		}))
		require.NoError(t, err, "create %q", body)
		return created.Msg
	}
	older := root("older thread")
	newer := root("newer thread")
	reply, err := reports.CreateReportComment(ctx, withToken(adminToken, &v1pb.CreateReportCommentRequest{
		Parent:      reportName,
		MessageBody: "a reply",
		ReplyTo:     older.GetName(),
	}))
	require.NoError(t, err)

	first, err := reports.ListReportComments(ctx, withToken(adminToken, &v1pb.ListReportCommentsRequest{
		Parent:   reportName,
		PageSize: 1,
	}))
	require.NoError(t, err)
	require.Len(t, first.Msg.GetComments(), 1, "a page of one thread carries no other thread's rows")
	require.Equal(t, newer.GetName(), first.Msg.GetComments()[0].GetName(), "the newest thread is first")
	require.NotEmpty(t, first.Msg.GetNextPageToken())

	// Delete the thread the first page showed before reading the next page: a
	// cursor names the last thread read, so the deletion cannot shift the window
	// and skip the older thread the way an offset would.
	_, err = reports.DeleteReportComment(ctx, withToken(adminToken, &v1pb.DeleteReportCommentRequest{Name: newer.GetName()}))
	require.NoError(t, err, "delete the thread the first page showed")

	second, err := reports.ListReportComments(ctx, withToken(adminToken, &v1pb.ListReportCommentsRequest{
		Parent:    reportName,
		PageSize:  1,
		PageToken: first.Msg.GetNextPageToken(),
	}))
	require.NoError(t, err)
	require.Len(t, second.Msg.GetComments(), 2, "the older thread and its reply, none skipped by the delete")
	require.Equal(t, older.GetName(), second.Msg.GetComments()[0].GetName())
	require.Equal(t, reply.Msg.GetName(), second.Msg.GetComments()[1].GetName(),
		"a thread's replies stay in creation order under it")
	require.Empty(t, second.Msg.GetNextPageToken())
}

// A thread holds at most report.MaxThreadReplies replies: the page returns every
// reply of each root on its page, so an unbounded thread would make every later
// read of that page unbounded. The refusal is an actionable precondition, and a
// deleted reply frees a slot because only live replies count.
func TestQualityAgentHTTPReportCommentThreadHasAReplyLimit(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	adminToken := testEnv.AdminToken()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	reports := v1connect.NewReportServiceClient(httpClient, testEnv.BaseURL)
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)

	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)
	admin, err := users.GetCurrentUser(ctx, withToken(adminToken, &emptypb.Empty{}))
	require.NoError(t, err)
	adminID, err := common.GetUserID(admin.Msg.GetName())
	require.NoError(t, err)

	content := []byte("# Threaded report\n\n## Details\n\nten percent\n")
	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	row, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:       resourceID,
		WorkspaceID:      workspaceID,
		OwnerPrincipalID: int32(adminID),
		Source:           store.ReportSourceSystem,
		Title:            "Threaded report",
		ContentType:      "text/markdown",
		SizeBytes:        int64(len(content)),
		SHA256:           sum[:],
		BlobStore:        filestore.BackendPostgres,
		BlobKey:          resourceID,
		IdempotencyKey:   "it-report-reply-limit:" + resourceID,
	})
	require.NoError(t, err)
	require.True(t, created)
	reportName := common.FormatReport(workspaceID, resourceID)
	require.NoError(t, testEnv.Store.PutFileBlob(ctx, resourceID, content))
	require.NoError(t, testEnv.Store.MarkReportReady(ctx, row.ID))
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM report WHERE id = $1`, row.ID)
		_ = testEnv.Store.DeleteFileBlob(cleanupCtx, resourceID)
	})

	root, err := reports.CreateReportComment(ctx, withToken(adminToken, &v1pb.CreateReportCommentRequest{
		Parent:      reportName,
		MessageBody: "the thread",
		Anchor:      &v1pb.ReportAnchor{Kind: "markdown", Quote: "ten percent", SectionId: "md-2-details"},
	}))
	require.NoError(t, err)
	reply := func(body string) (*v1pb.ReportComment, error) {
		created, err := reports.CreateReportComment(ctx, withToken(adminToken, &v1pb.CreateReportCommentRequest{
			Parent:      reportName,
			MessageBody: body,
			ReplyTo:     root.Msg.GetName(),
		}))
		if err != nil {
			return nil, err
		}
		return created.Msg, nil
	}
	var firstReply *v1pb.ReportComment
	for index := 0; index < reportcomponent.MaxThreadReplies; index++ {
		created, err := reply(fmt.Sprintf("reply %d", index))
		require.NoError(t, err, "reply %d is inside the limit", index)
		if index == 0 {
			firstReply = created
		}
	}
	_, err = reply("one reply too many")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.ErrorContains(t, err, "reply limit")

	// Only live replies count: deleting one reopens the slot.
	_, err = reports.DeleteReportComment(ctx, withToken(adminToken, &v1pb.DeleteReportCommentRequest{Name: firstReply.GetName()}))
	require.NoError(t, err)
	_, err = reply("back inside the limit")
	require.NoError(t, err)
}
