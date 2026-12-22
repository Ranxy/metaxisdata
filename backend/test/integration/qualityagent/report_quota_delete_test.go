//go:build integration

package qualityagent

import (
	"context"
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
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// TestQualityAgentHTTPReportDelete drives the agent report delete lifecycle through
// the real store and server: publishing is no longer limited by a daily quota,
// delete hides the report from every read, the conversation card keeps a tombstone,
// a public link is revoked, and the maintenance reclaim removes the row past its
// grace window.
func TestQualityAgentHTTPReportDelete(t *testing.T) {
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

	agent, err := testEnv.Store.CreateQualityAgent(ctx, fmt.Sprintf("itquot%09d", time.Now().UnixNano()%1_000_000_000), "Quota agent", "", nil)
	require.NoError(t, err)
	conversation, err := testEnv.Store.EnsureQualityAgentConversation(ctx, workspaceID, agent.ID)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM notification WHERE dedupe_key LIKE 'report-%'`)
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM report WHERE agent_id = $1`, agent.ID)
		_, _ = testEnv.Store.GetDB().ExecContext(cleanupCtx, `DELETE FROM quality_agent WHERE id = $1`, agent.ID)
	})

	registry := filestore.NewRegistry(map[string]filestore.Store{
		filestore.BackendPostgres: filestore.NewPostgres(testEnv.Store),
	})
	service := reportcomponent.NewService(testEnv.Store, registry)
	createInput := func(key, title string) *reportcomponent.CreateInput {
		return &reportcomponent.CreateInput{
			WorkspaceID:          workspaceID,
			OwnerPrincipalID:     int32(adminID),
			CreatedByPrincipalID: int32(adminID),
			AgentID:              agent.ID,
			SessionID:            conversation.ID,
			Source:               reportcomponent.SourceAgent,
			Title:                title,
			ContentType:          "text/markdown",
			Content:              []byte("# Quota report\n\none fact\n"),
			IdempotencyKey:       key,
		}
	}
	first, created, err := service.Create(ctx, createInput("it-report-1", "Report one"))
	require.NoError(t, err)
	require.True(t, created)

	// The report publication quota was removed: a second report is accepted.
	second, created, err := service.Create(ctx, createInput("it-report-2", "Report two"))
	require.NoError(t, err)
	require.True(t, created)
	require.NotEqual(t, first.ID, second.ID)

	// A retried publish still reuses its artifact.
	retried, created, err := service.Create(ctx, createInput("it-report-1", "Report one"))
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, first.ID, retried.ID)

	// Deliver the report on a conversation card, then delete it.
	_, err = testEnv.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID:      conversation.ID,
		WorkspaceID:    workspaceID,
		Wake:           conversation.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		Reports:        []*store.ReportMessage{first},
		IdempotencyKey: "it-quota-card",
	})
	require.NoError(t, err)

	reportName := common.FormatReport(workspaceID, first.ResourceID)
	// A public link is made and then revoked by the delete.
	_, err = testEnv.Store.ReplaceReportShareLink(ctx, first.ID, []byte{1, 2, 3}, "abcdef", 0, nil)
	require.NoError(t, err)

	_, err = reports.DeleteReport(ctx, withToken(adminToken, &v1pb.DeleteReportRequest{Name: reportName}))
	require.NoError(t, err)
	_, err = reports.GetReport(ctx, withToken(adminToken, &v1pb.GetReportRequest{Name: reportName}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = reports.GetReportContent(ctx, withToken(adminToken, &v1pb.GetReportContentRequest{Name: reportName}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	link, err := testEnv.Store.GetReportShareLink(ctx, first.ID)
	require.NoError(t, err)
	require.NotNil(t, link)
	require.False(t, link.Active(time.Now()), "delete revokes the public link")

	// The conversation join keeps projecting the row as a tombstone.
	messages, err := testEnv.Store.ListQualityAgentTranscriptMessages(ctx, &store.FindQualityAgentTranscriptMessage{
		SessionID: conversation.ID,
		Limit:     10,
	})
	require.NoError(t, err)
	var messageID int64
	for _, message := range messages {
		if message.Intent == storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT {
			messageID = message.ID
		}
	}
	require.NotZero(t, messageID)
	delivered, err := testEnv.Store.ListQualityAgentMessageReports(ctx, []int64{messageID})
	require.NoError(t, err)
	require.Len(t, delivered[messageID], 1)
	require.NotNil(t, delivered[messageID][0].DeletedAt, "a deleted report stays as a card tombstone")

	// The maintenance reclaim removes the row once its grace window has passed.
	_, err = testEnv.Store.GetDB().ExecContext(ctx,
		`UPDATE report SET deleted_at = NOW() - INTERVAL '8 days' WHERE id = $1`, first.ID)
	require.NoError(t, err)
	reclaimed, err := testEnv.Store.DeleteReclaimedReports(ctx, time.Now().Add(-7*24*time.Hour), 100)
	require.NoError(t, err)
	require.GreaterOrEqual(t, reclaimed, int64(1))
	gone, err := testEnv.Store.GetReportByResourceID(ctx, first.ResourceID)
	require.NoError(t, err)
	require.Nil(t, gone, "the reclaimed row is gone")
}
