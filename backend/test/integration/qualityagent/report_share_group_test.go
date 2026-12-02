//go:build integration

package qualityagent

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// TestReportGroupDeleteWaitsForAConcurrentShareWrite pins the serialization
// between the guarded group delete and a report-share write. The share writer
// holds the group row FOR SHARE and has inserted the share but not committed;
// the delete's FOR UPDATE must block on that lock, then see the committed share
// and refuse. A check-then-delete without the row lock passes the count first
// and deletes the group, leaving a share that points at a dead group and
// resurrecting access if the email is re-created.
func TestReportGroupDeleteWaitsForAConcurrentShareWrite(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	db := testEnv.Store.GetDB()
	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)

	email := fmt.Sprintf("it-share-group-%d@example.com", time.Now().UnixNano())
	_, err = testEnv.Store.CreateGroup(ctx, &store.GroupMessage{
		Email: email, Title: "Shared group", Payload: &storepb.GroupPayload{},
	})
	require.NoError(t, err)

	content := []byte("# Shared report\n")
	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	row, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:       resourceID,
		WorkspaceID:      workspaceID,
		OwnerPrincipalID: 1,
		Source:           store.ReportSourceSystem,
		Title:            "Shared report",
		ContentType:      "text/markdown",
		SizeBytes:        int64(len(content)),
		SHA256:           sum[:],
		BlobStore:        filestore.BackendPostgres,
		BlobKey:          resourceID,
		IdempotencyKey:   "it-share-group:" + resourceID,
	})
	require.NoError(t, err)
	require.True(t, created)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM report WHERE id = $1`, row.ID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM user_group WHERE email = $1`, email)
	})

	// The share writer holds the group row FOR SHARE and its share is inserted
	// but not committed; the guarded delete cannot pass that row lock.
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	var lockedEmail string
	require.NoError(t, tx.QueryRowContext(ctx,
		`SELECT email FROM user_group WHERE email = $1 FOR SHARE`, email).Scan(&lockedEmail))
	_, err = tx.ExecContext(ctx,
		`INSERT INTO report_share (report_id, member, member_type) VALUES ($1, $2, 'GROUP')`,
		row.ID, "groups/"+email)
	require.NoError(t, err)

	type deleteResult struct {
		deleted bool
		guard   store.GroupDeleteGuard
		err     error
	}
	results := make(chan deleteResult, 1)
	go func() {
		deleted, guard, deleteErr := testEnv.Store.DeleteGroupGuarded(ctx, email)
		results <- deleteResult{deleted: deleted, guard: guard, err: deleteErr}
	}()

	// Poll the lock view so the interleaving is observed, not slept past: the
	// delete has to be waiting on the share transaction's row lock.
	require.Eventually(t, func() bool {
		var blocked int
		queryErr := db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'
				AND query LIKE '%user_group%'`).Scan(&blocked)
		return queryErr == nil && blocked > 0
	}, 10*time.Second, 10*time.Millisecond, "the guarded delete never blocked on the share row lock")

	require.NoError(t, tx.Commit())

	select {
	case result := <-results:
		require.NoError(t, result.err)
		require.False(t, result.deleted, "a group a live report share names is not deleted")
		require.Equal(t, int64(1), result.guard.ReportShares)
	case <-time.After(10 * time.Second):
		t.Fatal("the guarded delete stayed blocked after the share committed")
	}

	// Once the share is revoked the same call deletes the group.
	_, err = db.ExecContext(ctx, `DELETE FROM report_share WHERE report_id = $1`, row.ID)
	require.NoError(t, err)
	deleted, guard, err := testEnv.Store.DeleteGroupGuarded(ctx, email)
	require.NoError(t, err)
	require.True(t, deleted)
	require.Zero(t, guard.ReportShares)
}

// TestReportShareWriteRefusesAGroupDeletedBeforeTheWrite pins the other half of
// the race: the share transaction takes a FOR SHARE lock on each group it names
// and aborts when the group is gone. Without the lock the replace inserted the
// share row pointing at a nonexistent group and changed the report's members,
// so a group re-created with the same email silently inherited the access. The
// failed replace must also leave the previous members untouched.
func TestReportShareWriteRefusesAGroupDeletedBeforeTheWrite(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	db := testEnv.Store.GetDB()
	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)

	content := []byte("# Shared report\n")
	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	row, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:       resourceID,
		WorkspaceID:      workspaceID,
		OwnerPrincipalID: 1,
		Source:           store.ReportSourceSystem,
		Title:            "Shared report",
		ContentType:      "text/markdown",
		SizeBytes:        int64(len(content)),
		SHA256:           sum[:],
		BlobStore:        filestore.BackendPostgres,
		BlobKey:          resourceID,
		IdempotencyKey:   "it-share-missing:" + resourceID,
	})
	require.NoError(t, err)
	require.True(t, created)
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), `DELETE FROM report WHERE id = $1`, row.ID)
	})

	member := common.FormatUserUID(1)
	_, err = testEnv.Store.ReplaceReportShares(ctx, row.ID, []string{member}, false, 0)
	require.NoError(t, err)

	missingEmail := fmt.Sprintf("it-share-missing-%d@example.com", time.Now().UnixNano())
	_, err = testEnv.Store.ReplaceReportShares(ctx, row.ID, []string{member, "groups/" + missingEmail}, false, 0)
	require.ErrorIs(t, err, store.ErrReportShareGroupGone)

	shares, err := testEnv.Store.ListReportShares(ctx, row.ID)
	require.NoError(t, err)
	require.Len(t, shares, 1, "a failed replace changes nothing")
	require.Equal(t, member, shares[0].Member)
}

// TestQualityAgentHTTPDeleteGroupRefusesAReportShare drives the group delete RPC
// through the real server: a group a report is still shared with answers
// FailedPrecondition with the share count, and revoking the share lets the same
// delete succeed. The store half of the race is covered separately; this pins
// the handler wiring and the actionable status.
func TestQualityAgentHTTPDeleteGroupRefusesAReportShare(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	adminToken := testEnv.AdminToken()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	reports := v1connect.NewReportServiceClient(httpClient, testEnv.BaseURL)
	groups := v1connect.NewGroupServiceClient(httpClient, testEnv.BaseURL)

	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)
	email := fmt.Sprintf("it-report-group-%d@example.com", time.Now().UnixNano())
	groupName := common.FormatGroupEmail(email)
	_, err = groups.CreateGroup(ctx, withToken(adminToken, &v1pb.CreateGroupRequest{
		Group: &v1pb.Group{Name: groupName, Title: "Report readers"},
	}))
	require.NoError(t, err)

	content := []byte("# Group shared report\n")
	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	row, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:       resourceID,
		WorkspaceID:      workspaceID,
		OwnerPrincipalID: 1,
		Source:           store.ReportSourceSystem,
		Title:            "Group shared report",
		ContentType:      "text/markdown",
		SizeBytes:        int64(len(content)),
		SHA256:           sum[:],
		BlobStore:        filestore.BackendPostgres,
		BlobKey:          resourceID,
		IdempotencyKey:   "it-report-group:" + resourceID,
	})
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, testEnv.Store.PutFileBlob(ctx, resourceID, content))
	require.NoError(t, testEnv.Store.MarkReportReady(ctx, row.ID))
	reportName := common.FormatReport(workspaceID, resourceID)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM notification WHERE dedupe_key LIKE 'report-%'`)
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM report WHERE id = $1`, row.ID)
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM user_group WHERE email = $1`, email)
		_ = testEnv.Store.DeleteFileBlob(cleanupCtx, resourceID)
	})

	_, err = reports.SetReportSharing(ctx, withToken(adminToken, &v1pb.SetReportSharingRequest{
		Report:  reportName,
		Members: []string{groupName},
	}))
	require.NoError(t, err)

	// A page projects the owner display name through the batched read; the owner
	// is the seeded SYSTEM principal, so a broken batch shows an empty name.
	listed, err := reports.ListReports(ctx, withToken(adminToken, &v1pb.ListReportsRequest{
		Parent: common.FormatWorkspace(workspaceID),
		View:   v1pb.ReportListView_REPORT_LIST_VIEW_ALL,
		Search: "Group shared report",
	}))
	require.NoError(t, err)
	var listedReport *v1pb.Report
	for _, view := range listed.Msg.GetReports() {
		if view.GetName() == reportName {
			listedReport = view
		}
	}
	require.NotNil(t, listedReport, "the shared report is in the administrator's list")
	require.Equal(t, "SYSTEM", listedReport.GetOwnerDisplayName(), "the page batch resolves the owner name")

	_, err = groups.DeleteGroup(ctx, withToken(adminToken, &v1pb.DeleteGroupRequest{Name: groupName}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.ErrorContains(t, err, "still shared on 1 report")

	_, err = reports.SetReportSharing(ctx, withToken(adminToken, &v1pb.SetReportSharingRequest{
		Report:  reportName,
		Members: []string{},
	}))
	require.NoError(t, err)
	_, err = groups.DeleteGroup(ctx, withToken(adminToken, &v1pb.DeleteGroupRequest{Name: groupName}))
	require.NoError(t, err)
}

// A scoped grant that names a group is the third reference the delete must not
// strand. The grant writer holds the group row FOR SHARE while its row is
// inserted but not committed; the guarded delete must block on that lock and
// then refuse, and delete the group once the grant is gone.
func TestGroupDeleteSerializesWithACreateGrant(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	db := testEnv.Store.GetDB()
	email := fmt.Sprintf("it-grant-group-%d@example.com", time.Now().UnixNano())
	_, err := testEnv.Store.CreateGroup(ctx, &store.GroupMessage{
		Email: email, Title: "Grant group", Payload: &storepb.GroupPayload{},
	})
	require.NoError(t, err)
	member := "groups/" + email
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM iam_grant WHERE member = $1`, member)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM user_group WHERE email = $1`, email)
	})

	// The grant writer holds the group row FOR SHARE and its grant is inserted
	// but not committed; the guarded delete cannot pass that row lock.
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	var lockedEmail string
	require.NoError(t, tx.QueryRowContext(ctx,
		`SELECT email FROM user_group WHERE email = $1 FOR SHARE`, email).Scan(&lockedEmail))
	_, err = tx.ExecContext(ctx, `
		INSERT INTO iam_grant (resource_type, resource_id, role, member, created_at)
		VALUES ('database', 'it-grant-db', 'roles/it-grant', $1, NOW())`, member)
	require.NoError(t, err)

	type deleteResult struct {
		deleted bool
		guard   store.GroupDeleteGuard
		err     error
	}
	results := make(chan deleteResult, 1)
	go func() {
		deleted, guard, deleteErr := testEnv.Store.DeleteGroupGuarded(ctx, email)
		results <- deleteResult{deleted: deleted, guard: guard, err: deleteErr}
	}()

	require.Eventually(t, func() bool {
		var blocked int
		queryErr := db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'
				AND query LIKE '%user_group%'`).Scan(&blocked)
		return queryErr == nil && blocked > 0
	}, 10*time.Second, 10*time.Millisecond, "the guarded delete never blocked on the grant's row lock")

	require.NoError(t, tx.Commit())

	select {
	case result := <-results:
		require.NoError(t, result.err)
		require.False(t, result.deleted, "a group a live grant names is not deleted")
		require.Len(t, result.guard.GrantScopes, 1)
	case <-time.After(10 * time.Second):
		t.Fatal("the guarded delete stayed blocked after the grant committed")
	}

	_, err = db.ExecContext(ctx, `DELETE FROM iam_grant WHERE member = $1`, member)
	require.NoError(t, err)
	deleted, guard, err := testEnv.Store.DeleteGroupGuarded(ctx, email)
	require.NoError(t, err)
	require.True(t, deleted)
	require.Empty(t, guard.GrantScopes)
}

// Two identical share writes racing must ring the new member's inbox once: the
// added set is computed under the report row lock, so the writer that commits
// second sees the member already there. A caller-side pre-read of the members
// reads the same old list in both requests and rings twice.
func TestConcurrentShareWritesNotifyTheNewMemberOnce(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	adminToken := testEnv.AdminToken()
	db := testEnv.Store.GetDB()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	reports := v1connect.NewReportServiceClient(httpClient, testEnv.BaseURL)
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)
	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)

	email := fmt.Sprintf("it-share-notify-%d@example.com", time.Now().UnixNano())
	const password = "Integration-Password-1!"
	createdUser, err := users.CreateUser(ctx, withToken(adminToken, &v1pb.CreateUserRequest{
		User: &v1pb.User{Email: email, Title: "Notified reader", Password: password, UserType: v1pb.UserType_END_USER},
	}))
	require.NoError(t, err)
	readerID, err := common.GetUserID(createdUser.Msg.GetName())
	require.NoError(t, err)
	admin, err := users.GetCurrentUser(ctx, withToken(adminToken, &emptypb.Empty{}))
	require.NoError(t, err)
	adminID, err := common.GetUserID(admin.Msg.GetName())
	require.NoError(t, err)

	content := []byte("# Shared report\n")
	resourceID, err := common.RandomString(12)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	row, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:       resourceID,
		WorkspaceID:      workspaceID,
		OwnerPrincipalID: int32(adminID),
		Source:           store.ReportSourceSystem,
		Title:            "Shared report",
		ContentType:      "text/markdown",
		SizeBytes:        int64(len(content)),
		SHA256:           sum[:],
		BlobStore:        filestore.BackendPostgres,
		BlobKey:          resourceID,
		IdempotencyKey:   "it-share-notify:" + resourceID,
	})
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, testEnv.Store.PutFileBlob(ctx, resourceID, content))
	require.NoError(t, testEnv.Store.MarkReportReady(ctx, row.ID))
	reportName := common.FormatReport(workspaceID, resourceID)
	t.Cleanup(func() {
		background := context.Background()
		_, _ = db.ExecContext(background, `DELETE FROM notification WHERE recipient_id = $1`, readerID)
		_, _ = db.ExecContext(background, `DELETE FROM report_share WHERE report_id = $1`, row.ID)
		_, _ = db.ExecContext(background, `DELETE FROM report WHERE id = $1`, row.ID)
		_ = testEnv.Store.DeleteFileBlob(background, resourceID)
	})

	// Hold the report row so both requests finish their member read (the pre-fix
	// implementation read it outside the transaction) and then park on the replace.
	// Releasing the lock is the interleaving this case pins: without it the two
	// goroutines can serialize by luck and the pre-fix code also passes.
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	var lockedReport int64
	require.NoError(t, tx.QueryRowContext(ctx,
		`SELECT id FROM report WHERE id = $1 FOR UPDATE`, row.ID).Scan(&lockedReport))

	member := common.FormatUserUID(readerID)
	var waiting sync.WaitGroup
	writeErrs := make([]error, 2)
	for index := range writeErrs {
		waiting.Add(1)
		go func() {
			defer waiting.Done()
			_, writeErrs[index] = reports.SetReportSharing(ctx, withToken(adminToken, &v1pb.SetReportSharingRequest{
				Report:  reportName,
				Members: []string{member},
			}))
		}()
	}
	require.Eventually(t, func() bool {
		var parked int
		queryErr := db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'
				AND query LIKE '%FROM report%' AND query LIKE '%FOR UPDATE%'`).Scan(&parked)
		return queryErr == nil && parked >= 2
	}, 10*time.Second, 10*time.Millisecond,
		"the two identical share writes never parked on the report row lock")
	require.NoError(t, tx.Commit())
	waiting.Wait()
	for _, writeErr := range writeErrs {
		require.NoError(t, writeErr, "both identical share writes succeed")
	}

	var notifications int
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM notification
		WHERE recipient_id = $1 AND payload->>'type' = 'NOTIFICATION_TYPE_REPORT'
			AND payload->'report'->>'kind' = 'REPORT_NOTIFICATION_KIND_SHARED'`, readerID).Scan(&notifications))
	require.Equal(t, 1, notifications, "two concurrent share writes add the member once and ring once")
}

// The writers that can bind a group take the group row FOR SHARE inside their own
// transaction, which is the documented half of the guarded-delete invariant. The
// existing serialization cases hand-write that lock, so they stay green if a
// writer drops it; here the real store call must fail with the actionable code
// when the group is deleted from under it.
func TestGroupBindingWritersFailWhenTheGroupIsDeletedUnderThem(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	db := testEnv.Store.GetDB()

	newGroup := func(prefix string) string {
		t.Helper()
		email := fmt.Sprintf("%s-%d@example.com", prefix, time.Now().UnixNano())
		_, err := testEnv.Store.CreateGroup(ctx, &store.GroupMessage{
			Email: email, Title: prefix, Payload: &storepb.GroupPayload{},
		})
		require.NoError(t, err)
		return email
	}
	lockGroup := func(t *testing.T, email string) *sql.Tx {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		var locked string
		require.NoError(t, tx.QueryRowContext(ctx,
			`SELECT email FROM user_group WHERE email = $1 FOR UPDATE`, email).Scan(&locked))
		return tx
	}
	waitForWriterLock := func(t *testing.T) {
		t.Helper()
		require.Eventually(t, func() bool {
			var parked int
			queryErr := db.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock'
					AND query LIKE '%user_group%' AND query LIKE '%FOR SHARE%'`).Scan(&parked)
			return queryErr == nil && parked > 0
		}, 10*time.Second, 10*time.Millisecond,
			"the writer never parked on the group row lock")
	}
	// raceWriter holds the group lock, starts the real writer, waits until it is
	// parked, deletes the group and commits, then returns the writer's error.
	raceWriter := func(t *testing.T, email string, write func(context.Context) error) error {
		t.Helper()
		tx := lockGroup(t, email)
		defer func() { _ = tx.Rollback() }()
		done := make(chan error, 1)
		go func() { done <- write(ctx) }()
		waitForWriterLock(t)
		_, err := tx.ExecContext(ctx, `DELETE FROM user_group WHERE email = $1`, email)
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
		select {
		case writeErr := <-done:
			return writeErr
		case <-time.After(10 * time.Second):
			t.Fatal("the writer stayed blocked after the group was deleted")
			return nil
		}
	}

	t.Run("scoped grant", func(t *testing.T) {
		email := newGroup("it-race-grant")
		member := common.FormatGroupEmail(email)
		t.Cleanup(func() {
			cleanupCtx := context.Background()
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM iam_grant WHERE member = $1`, member)
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM user_group WHERE email = $1`, email)
		})
		writeErr := raceWriter(t, email, func(ctx context.Context) error {
			_, err := testEnv.Store.CreateIamGrant(ctx, &store.IamGrantMessage{
				ResourceType: "database",
				ResourceID:   "it-race-db",
				Role:         "roles/it-race",
				Member:       member,
			})
			return err
		})
		require.Equal(t, common.Invalid, common.ErrorCode(writeErr),
			"a grant writer losing the race answers the actionable code")
		var grants int
		require.NoError(t, db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM iam_grant WHERE member = $1`, member).Scan(&grants))
		require.Zero(t, grants, "no grant was written against the deleted group")
	})

	t.Run("workspace policy", func(t *testing.T) {
		email := newGroup("it-race-policy")
		member := common.FormatGroupEmail(email)
		t.Cleanup(func() {
			_, _ = db.ExecContext(context.Background(), `DELETE FROM user_group WHERE email = $1`, email)
		})
		current, err := testEnv.Store.GetWorkspaceIamPolicy(ctx)
		require.NoError(t, err)
		require.NotNil(t, current.Policy)
		policy, ok := proto.Clone(current.Policy).(*storepb.IamPolicy)
		require.True(t, ok, "the stored policy clones to its own type")
		policy.Bindings = append(policy.Bindings, &storepb.Binding{
			Role:    common.FormatRole(common.WorkspaceMember),
			Members: []string{member},
		})
		writeErr := raceWriter(t, email, func(ctx context.Context) error {
			_, err := testEnv.Store.SetWorkspaceIamPolicy(ctx, policy, current.Etag)
			return err
		})
		require.Equal(t, common.Invalid, common.ErrorCode(writeErr))
		after, err := testEnv.Store.GetWorkspaceIamPolicy(ctx)
		require.NoError(t, err)
		require.True(t, proto.Equal(current.Policy, after.Policy),
			"a refused policy write changes nothing")
	})

	t.Run("notification route", func(t *testing.T) {
		email := newGroup("it-race-route")
		t.Cleanup(func() {
			_, _ = db.ExecContext(context.Background(), `DELETE FROM user_group WHERE email = $1`, email)
		})
		writeErr := raceWriter(t, email, func(ctx context.Context) error {
			_, err := testEnv.Store.CreateNotificationRoute(ctx, &store.CreateNotificationRouteMessage{
				Payload: &storepb.NotificationRoute{
					Match: &storepb.NotificationRouteMatch{Groups: []string{email}},
				},
			})
			return err
		})
		require.Equal(t, common.Invalid, common.ErrorCode(writeErr))
		var routes int
		require.NoError(t, db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM notification_route
			WHERE payload->'match'->'groups' ? $1`, email).Scan(&routes))
		require.Zero(t, routes, "no route was written against the deleted group")
	})
}

// The list read gate is a SQL predicate next to the in-memory CanView rule, and
// until this case only an administrator's ALL view was exercised. Pin the member
// matrix: owned, shared with the reader directly, shared with their group,
// workspace-visible, soft-deleted, and another member's own report. A widened
// predicate would hand the reader a private report with no other test turning red.
func TestQualityAgentHTTPReportListVisibilityMatrix(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	adminToken := testEnv.AdminToken()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)
	reports := v1connect.NewReportServiceClient(httpClient, testEnv.BaseURL)
	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)
	admin, err := users.GetCurrentUser(ctx, withToken(adminToken, &emptypb.Empty{}))
	require.NoError(t, err)
	adminID, err := common.GetUserID(admin.Msg.GetName())
	require.NoError(t, err)

	createUser := func(prefix string) (int, string) {
		t.Helper()
		email := fmt.Sprintf("%s-%d@example.com", prefix, time.Now().UnixNano())
		const password = "Integration-Password-1!"
		created, err := users.CreateUser(ctx, withToken(adminToken, &v1pb.CreateUserRequest{
			User: &v1pb.User{Email: email, Title: prefix, Password: password, UserType: v1pb.UserType_END_USER},
		}))
		require.NoError(t, err)
		id, err := common.GetUserID(created.Msg.GetName())
		require.NoError(t, err)
		token, err := testEnv.LoginAs(ctx, email, password)
		require.NoError(t, err)
		return id, token
	}
	readerID, readerToken := createUser("it-report-list-reader")
	otherID, _ := createUser("it-report-list-other")

	groupEmail := fmt.Sprintf("it-report-list-group-%d@example.com", time.Now().UnixNano())
	_, err = testEnv.Store.CreateGroup(ctx, &store.GroupMessage{
		Email: groupEmail,
		Title: "Report list readers",
		Payload: &storepb.GroupPayload{Members: []*storepb.GroupMember{{
			Member: common.FormatUserUID(readerID),
			Role:   storepb.GroupMember_MEMBER,
		}}},
	})
	require.NoError(t, err)

	createReport := func(title string, ownerID int, workspaceVisible bool) *store.ReportMessage {
		t.Helper()
		resourceID, err := common.RandomString(12)
		require.NoError(t, err)
		content := []byte("# " + title + "\n")
		sum := sha256.Sum256(content)
		row, created, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
			ResourceID:       resourceID,
			WorkspaceID:      workspaceID,
			OwnerPrincipalID: int32(ownerID),
			Source:           store.ReportSourceSystem,
			Title:            title,
			ContentType:      "text/markdown",
			SizeBytes:        int64(len(content)),
			SHA256:           sum[:],
			BlobStore:        filestore.BackendPostgres,
			BlobKey:          resourceID,
			WorkspaceVisible: workspaceVisible,
			IdempotencyKey:   "it-report-list:" + resourceID,
		})
		require.NoError(t, err)
		require.True(t, created)
		require.NoError(t, testEnv.Store.PutFileBlob(ctx, resourceID, content))
		require.NoError(t, testEnv.Store.MarkReportReady(ctx, row.ID))
		return row
	}

	privateReport := createReport("private under test", adminID, false)
	directShare := createReport("shared with the reader", adminID, false)
	groupShare := createReport("shared with the reader's group", adminID, false)
	workspaceVisible := createReport("workspace visible", adminID, true)
	deletedReport := createReport("deleted report", adminID, false)
	require.NoError(t, testEnv.Store.SoftDeleteReport(ctx, deletedReport.ID, time.Now().UTC()))
	otherOwn := createReport("another member's own", otherID, false)
	_, err = testEnv.Store.ReplaceReportShares(ctx, directShare.ID,
		[]string{common.FormatUserUID(readerID)}, false, 0)
	require.NoError(t, err)
	_, err = testEnv.Store.ReplaceReportShares(ctx, groupShare.ID,
		[]string{common.FormatGroupEmail(groupEmail)}, false, 0)
	require.NoError(t, err)

	t.Cleanup(func() {
		cleanupCtx := context.Background()
		for _, row := range []*store.ReportMessage{
			privateReport, directShare, groupShare, workspaceVisible, deletedReport, otherOwn,
		} {
			_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM report WHERE id = $1`, row.ID)
			_ = testEnv.Store.DeleteFileBlob(cleanupCtx, row.ResourceID)
		}
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM user_group WHERE email = $1`, groupEmail)
	})

	listed := func(token string, view v1pb.ReportListView) map[string]bool {
		t.Helper()
		response, err := reports.ListReports(ctx, withToken(token, &v1pb.ListReportsRequest{
			Parent: "workspaces/-",
			View:   view,
		}))
		require.NoError(t, err)
		got := make(map[string]bool, len(response.Msg.GetReports()))
		for _, item := range response.Msg.GetReports() {
			got[resourceIDFromName(item.GetName())] = true
		}
		return got
	}

	owned := listed(readerToken, v1pb.ReportListView_REPORT_LIST_VIEW_OWNED)
	require.Empty(t, owned, "the reader owns no report")

	shared := listed(readerToken, v1pb.ReportListView_REPORT_LIST_VIEW_SHARED)
	require.True(t, shared[directShare.ResourceID], "a report shared with the reader is listed")
	require.True(t, shared[groupShare.ResourceID], "a report shared with the reader's group is listed")
	require.True(t, shared[workspaceVisible.ResourceID], "a workspace-visible report is listed")
	require.False(t, shared[privateReport.ResourceID], "a private report of another member must not be listed")
	require.False(t, shared[deletedReport.ResourceID], "a deleted report is not listed")
	require.False(t, shared[otherOwn.ResourceID], "another member's own report must not be listed")

	defaultView := listed(readerToken, v1pb.ReportListView_REPORT_LIST_VIEW_UNSPECIFIED)
	require.Empty(t, defaultView, "an unspecified view defaults to the reader's own reports")

	_, err = reports.ListReports(ctx, withToken(readerToken, &v1pb.ListReportsRequest{
		Parent: "workspaces/-",
		View:   v1pb.ReportListView_REPORT_LIST_VIEW_ALL,
	}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err),
		"listing every report requires reports.manageAll")

	adminOwned := listed(adminToken, v1pb.ReportListView_REPORT_LIST_VIEW_OWNED)
	for _, row := range []*store.ReportMessage{privateReport, directShare, groupShare, workspaceVisible} {
		require.True(t, adminOwned[row.ResourceID], "the owner lists their own live report")
	}
	require.False(t, adminOwned[deletedReport.ResourceID], "a deleted report is not in the owner's list")

	adminAll := listed(adminToken, v1pb.ReportListView_REPORT_LIST_VIEW_ALL)
	require.True(t, adminAll[privateReport.ResourceID])
	require.True(t, adminAll[otherOwn.ResourceID], "an administrator's ALL view includes another member's report")
	require.False(t, adminAll[deletedReport.ResourceID], "the ALL view is still the live set")
}

// The picker's search runs one bounded page: the store searches users and groups
// separately, and the union used to return up to twice the requested page size
// even though the proto promises one page with no token.
func TestQualityAgentHTTPReportShareCandidatesRespectThePageSize(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	adminToken := testEnv.AdminToken()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	reports := v1connect.NewReportServiceClient(httpClient, testEnv.BaseURL)
	prefix := fmt.Sprintf("it-candidates-%d", time.Now().UnixNano())
	for index := range 3 {
		_, err := testEnv.Store.CreateGroup(ctx, &store.GroupMessage{
			Email:   fmt.Sprintf("%s-%d@example.com", prefix, index),
			Title:   fmt.Sprintf("Candidate %d", index),
			Payload: &storepb.GroupPayload{},
		})
		require.NoError(t, err)
	}
	t.Cleanup(func() {
		_, _ = testEnv.Store.GetDB().ExecContext(context.Background(),
			`DELETE FROM user_group WHERE email LIKE $1`, prefix+"%")
	})

	response, err := reports.ListReportShareCandidates(ctx, withToken(adminToken,
		&v1pb.ListReportShareCandidatesRequest{
			Parent:   "workspaces/-",
			Query:    prefix,
			PageSize: 2,
		}))
	require.NoError(t, err)
	require.Len(t, response.Msg.GetCandidates(), 2,
		"one page holds the requested number of candidates across both searches")
}
