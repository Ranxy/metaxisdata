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
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality/agentcapability"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	reportcomponent "github.com/Ranxy/metaxisdata/backend/component/report"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// TestQualityAgentReportsMoveWithTheAgentOwner pins the owner handover: a report
// published in the agent's owner conversation belongs to that conversation's
// owner, so reassigning the agent moves the report with it. Without the move the
// cards in the transferred history would open a report the new owner may not read.
func TestQualityAgentReportsMoveWithTheAgentOwner(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	dataQuality := v1connect.NewDataQualityServiceClient(httpClient, testEnv.BaseURL)
	reports := v1connect.NewReportServiceClient(httpClient, testEnv.BaseURL)
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)

	workspaceID, err := testEnv.Store.GetWorkspaceID(ctx)
	require.NoError(t, err)

	const password = "Integration-Password-1!"
	sequenceNano := time.Now().UnixNano()
	createMember := func(label string) (string, int32, string) {
		email := fmt.Sprintf("itqa-%s-%d@example.com", label, sequenceNano)
		created, err := users.CreateUser(ctx, withToken(testEnv.AdminToken(), &v1pb.CreateUserRequest{
			User: &v1pb.User{
				Email:    email,
				Title:    "Integration report owner " + label,
				Password: password,
				UserType: v1pb.UserType_END_USER,
			},
		}))
		require.NoError(t, err)
		id, err := common.GetUserID(created.Msg.GetName())
		require.NoError(t, err)
		token, err := testEnv.LoginAs(ctx, email, password)
		require.NoError(t, err)
		return created.Msg.GetName(), int32(id), token
	}
	_, oldOwnerID, oldOwnerToken := createMember("old-owner")
	newOwnerName, newOwnerID, newOwnerToken := createMember("new-owner")

	llm := v1connect.NewLLMServiceClient(httpClient, testEnv.BaseURL)
	profile, err := llm.CreateLLMProviderProfile(ctx, withToken(testEnv.AdminToken(), &v1pb.CreateLLMProviderProfileRequest{
		Profile: &v1pb.LlmProviderProfile{
			Title:   "integration owner transfer provider",
			Type:    v1pb.LLMProviderType_LLM_PROVIDER_TYPE_OPENAI,
			BaseUrl: "http://127.0.0.1:1/v1",
			ApiKey:  "integration-api-key",
			Models:  []*v1pb.LlmProviderModel{{Name: "it-owner-transfer-model", Enabled: true}},
		},
	}))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = llm.DeleteLLMProviderProfile(context.Background(), withToken(testEnv.AdminToken(),
			&v1pb.DeleteLLMProviderProfileRequest{Name: profile.Msg.GetName()}))
	})

	resourceID := fmt.Sprintf("itowntransfer%d", sequenceNano%1_000_000_000)
	agent, err := testEnv.Store.CreateQualityAgent(ctx, resourceID, "Report owner transfer agent", "", nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		background := context.Background()
		_, _ = testEnv.Store.GetDB().ExecContext(background, `DELETE FROM report
			WHERE agent_id = $1 OR idempotency_key LIKE 'it-owner-transfer-%'`, agent.ID)
		_, _ = testEnv.Store.GetDB().ExecContext(background, `DELETE FROM quality_agent WHERE id = $1`, agent.ID)
		_, _ = testEnv.Store.GetDB().ExecContext(background, `UPDATE principal SET deleted = TRUE WHERE id = $1`, agent.PrincipalID)
	})
	owner := oldOwnerID
	agent.OwnerPrincipalID = &owner
	agent.Capabilities = []string{agentcapability.Patrol}
	agent.ProviderProfile = profile.Msg.GetName()
	agent.ProviderModel = "it-owner-transfer-model"
	agent, err = testEnv.Store.UpdateQualityAgentConfig(ctx, agent)
	require.NoError(t, err)
	// The config RPC validates its merged document, and an agent without a
	// database scope is not a valid document; the scope's existence is not checked.
	require.NoError(t, testEnv.Store.ReplaceQualityAgentDatabases(ctx, agent.ID, []string{
		common.FormatDatabase("it-owner-transfer", "it_owner_transfer"),
	}))

	conversation, err := testEnv.Store.EnsureQualityAgentConversation(ctx, workspaceID, agent.ID)
	require.NoError(t, err)
	registry := filestore.NewRegistry(map[string]filestore.Store{
		filestore.BackendPostgres: filestore.NewPostgres(testEnv.Store),
	})
	artifacts := reportcomponent.NewService(testEnv.Store, registry)
	artifact, _, err := artifacts.Create(ctx, &reportcomponent.CreateInput{
		WorkspaceID:          workspaceID,
		OwnerPrincipalID:     oldOwnerID,
		CreatedByPrincipalID: int32(agent.PrincipalID),
		AgentID:              agent.ID,
		SessionID:            conversation.ID,
		Source:               reportcomponent.SourceAgent,
		Title:                "Owner transfer report",
		ContentType:          "text/markdown",
		Content:              []byte("# Owner transfer\n\none fact\n"),
		IdempotencyKey:       fmt.Sprintf("it-owner-transfer-%d", sequenceNano),
	})
	require.NoError(t, err)
	// The other two producers: the patrol runner's SYSTEM artifact follows the agent,
	// a person's saved USER report belongs to the person and must not.
	patrolArtifact, _, err := artifacts.Create(ctx, &reportcomponent.CreateInput{
		WorkspaceID:          workspaceID,
		OwnerPrincipalID:     oldOwnerID,
		CreatedByPrincipalID: int32(agent.PrincipalID),
		AgentID:              agent.ID,
		Source:               reportcomponent.SourceSystem,
		Title:                "Patrol report",
		ContentType:          "text/markdown",
		Content:              []byte("# Patrol\n\none fact\n"),
		IdempotencyKey:       fmt.Sprintf("it-owner-transfer-patrol-%d", sequenceNano),
	})
	require.NoError(t, err)
	userArtifact, _, err := artifacts.Create(ctx, &reportcomponent.CreateInput{
		WorkspaceID:          workspaceID,
		OwnerPrincipalID:     oldOwnerID,
		CreatedByPrincipalID: oldOwnerID,
		Source:               reportcomponent.SourceUser,
		Title:                "Saved quality report",
		ContentType:          "text/markdown",
		Content:              []byte("# Saved\n\none fact\n"),
		IdempotencyKey:       fmt.Sprintf("it-owner-transfer-user-%d", sequenceNano),
	})
	require.NoError(t, err)
	_, err = testEnv.Store.AppendQualityAgentTranscriptMessage(ctx, &store.QualityAgentTranscriptMessage{
		SessionID:      conversation.ID,
		WorkspaceID:    workspaceID,
		Wake:           conversation.WakeCount + 1,
		Role:           storepb.QualityAgentMessageRole_QUALITY_AGENT_MESSAGE_ROLE_ASSISTANT,
		Origin:         storepb.QualityAgentMessageOrigin_QUALITY_AGENT_MESSAGE_ORIGIN_MODEL,
		Intent:         storepb.QualityAgentMessageIntent_QUALITY_AGENT_MESSAGE_INTENT_REPORT,
		Audience:       storepb.QualityAgentMessageAudience_QUALITY_AGENT_MESSAGE_AUDIENCE_OWNER,
		Reports:        []*store.ReportMessage{artifact},
		IdempotencyKey: fmt.Sprintf("it-owner-transfer-card-%d", sequenceNano),
	})
	require.NoError(t, err)

	reportName := common.FormatReport(workspaceID, artifact.ResourceID)
	// The old owner, a plain member, can open the card's report before the handover.
	_, err = reports.GetReport(ctx, withToken(oldOwnerToken, &v1pb.GetReportRequest{Name: reportName}))
	require.NoError(t, err)

	agentName := common.FormatWorkspace(workspaceID) + "/qualityAgents/" + agent.ResourceID
	_, err = dataQuality.UpdateQualityAgent(ctx, withToken(testEnv.AdminToken(), &v1pb.UpdateQualityAgentRequest{
		QualityAgent: &v1pb.QualityAgent{Name: agentName, Owner: newOwnerName},
		UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"owner"}},
	}))
	require.NoError(t, err)

	// The artifact moved with the agent, and the old owner's access ended with the
	// handover (a member owner is the only read gate besides an administrator).
	stored, err := testEnv.Store.GetReportByResourceID(ctx, artifact.ResourceID)
	require.NoError(t, err)
	require.NotNil(t, stored)
	require.Equal(t, newOwnerID, stored.OwnerPrincipalID, "the report must move with the agent")
	patrolStored, err := testEnv.Store.GetReportByResourceID(ctx, patrolArtifact.ResourceID)
	require.NoError(t, err)
	require.Equal(t, newOwnerID, patrolStored.OwnerPrincipalID, "a patrol artifact moves with the agent too")
	userStored, err := testEnv.Store.GetReportByResourceID(ctx, userArtifact.ResourceID)
	require.NoError(t, err)
	require.Equal(t, oldOwnerID, userStored.OwnerPrincipalID, "a person's saved report does not follow the agent")
	_, err = reports.GetReport(ctx, withToken(newOwnerToken, &v1pb.GetReportRequest{Name: reportName}))
	require.NoError(t, err, "the new owner must be able to open the transferred card")
	_, err = reports.GetReport(ctx, withToken(oldOwnerToken, &v1pb.GetReportRequest{Name: reportName}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "the old owner loses the report with the agent")

	// The conversation the new owner reads still delivers the report card.
	conversationView, err := dataQuality.ListQualityAgentConversationMessages(ctx, withToken(newOwnerToken,
		&v1pb.ListQualityAgentConversationMessagesRequest{Parent: agentName, PageSize: 100}))
	require.NoError(t, err)
	var delivered []string
	for _, message := range conversationView.Msg.GetQualityAgentConversationMessages() {
		for _, report := range message.GetReports() {
			delivered = append(delivered, report.GetName())
		}
	}
	require.Contains(t, delivered, reportName)
}
