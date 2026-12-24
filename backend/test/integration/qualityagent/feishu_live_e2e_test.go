//go:build integration

package qualityagent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	apiv1 "github.com/Ranxy/metaxisdata/backend/api/v1"
	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/component/dataquality"
	"github.com/Ranxy/metaxisdata/backend/component/filestore"
	"github.com/Ranxy/metaxisdata/backend/component/iam"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
	"github.com/Ranxy/metaxisdata/backend/store"
)

const liveProviderAPIKey = "live-feishu-integration-key"

// TestFeishuLiveEndToEnd drives the real Feishu app through the product's actual
// HTTP API, long connection, outbox and approval runner. It is intentionally
// interactive: the test prints LIVE_ACTION lines and waits for a person to send
// direct messages, post in the configured group and click a real approval card.
// It is skipped unless METAXISDATA_FEISHU_TEST_E2E=1 is set together with the
// credentials and chat id used by TestFeishuLiveCredentials.
func TestFeishuLiveEndToEnd(t *testing.T) {
	appID, appSecret, baseDomain, chatID := requireLiveFeishuE2E(t)
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	channelsClient := v1connect.NewAgentChannelServiceClient(httpClient, testEnv.BaseURL)
	imClient := v1connect.NewQualityAgentImServiceClient(httpClient, testEnv.BaseURL)
	externalAccountsClient := v1connect.NewExternalAccountServiceClient(httpClient, testEnv.BaseURL)
	settingsClient := v1connect.NewSettingServiceClient(httpClient, testEnv.BaseURL)
	dataQualityClient := v1connect.NewDataQualityServiceClient(httpClient, testEnv.BaseURL)
	sdk := lark.NewClient(appID, appSecret,
		lark.WithOpenBaseUrl(baseDomain),
		lark.WithLogLevel(larkcore.LogLevelWarn),
		lark.WithReqTimeout(20*time.Second),
	)
	realFeishu := feishu.NewAdapter(feishu.Config{AppID: appID, AppSecret: appSecret, BaseDomain: baseDomain})
	chatInfo, err := realFeishu.ChatInfo(ctx, chatID)
	require.NoError(t, err, "the configured test chat must be readable by the bot")
	require.Equal(t, "group", chatInfo.Mode)
	require.False(t, chatInfo.External, "the live test chat must remain internal")
	t.Logf("live Feishu chat: name=%q owner=%s", chatInfo.Name, chatInfo.Owner.ChannelLocalID)

	provider := newLiveAgentProvider(t)
	f := newHTTPAgentFixtureWithOptions(t, httpAgentFixtureOptions{
		capabilities:    []string{"suggest"},
		providerBaseURL: provider.URL(),
		providerAPIKey:  liveProviderAPIKey,
	})
	t.Logf("agent fixture ready: agent=%s owner=%s", f.agentName, f.ownerName)
	t.Cleanup(func() {
		if t.Failed() {
			liveDumpDiagnostics(ctx, t, f, provider)
		}
	})

	// Create, test, bind and enable the real channel through the public API.
	created, err := channelsClient.CreateQualityAgentChannel(ctx, withToken(f.adminToken, &v1pb.CreateQualityAgentChannelRequest{
		Parent: common.FormatWorkspace(f.workspaceID),
		Channel: &v1pb.QualityAgentChannel{
			DisplayName: "Live Feishu E2E",
			AppId:       appID,
			Provider:    v1pb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		},
		AppSecret: appSecret,
	}))
	require.NoError(t, err)
	channelName := created.Msg.GetName()
	tested, err := channelsClient.TestQualityAgentChannel(ctx, withToken(f.adminToken, &v1pb.TestQualityAgentChannelRequest{Name: channelName}))
	require.NoError(t, err)
	require.NotEmpty(t, tested.Msg.GetBotOpenId(), "the channel test must record the real bot identity")
	_, err = channelsClient.BindQualityAgentChannel(ctx, withToken(f.ownerToken, &v1pb.BindQualityAgentChannelRequest{
		Name:  channelName,
		Agent: f.agentName,
	}))
	require.NoError(t, err, "the owner must be able to bind the channel")
	_, err = channelsClient.UpdateQualityAgentChannel(ctx, withToken(f.adminToken, &v1pb.UpdateQualityAgentChannelRequest{
		Channel: &v1pb.QualityAgentChannel{
			Name:   channelName,
			Status: v1pb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"status"}},
	}))
	require.NoError(t, err)
	channelRow, err := testEnv.Store.GetQualityAgentChannelByResourceID(ctx, resourceIDFromName(channelName))
	require.NoError(t, err)
	require.NotNil(t, channelRow)

	// The master switch is the only thing that starts the long connection.
	logOffset := len(testEnv.ServerLogs())
	liveSetMasterSwitch(ctx, t, settingsClient, true)
	liveWaitServerLog(t, logOffset, "the Feishu long connection is ready", 30*time.Second)
	settingsAfterSwitch, err := dataquality.LoadSettings(ctx, testEnv.Store)
	require.NoError(t, err)
	t.Logf("runner switches after enabling channels: agent_runner=%v im=%v", settingsAfterSwitch.AgentRunnerEnabled, settingsAfterSwitch.QualityAgentIMEnabled)

	// Reconcile once to create the pending binding before the owner links; after
	// the link a second pass promotes it to active. This is the same production
	// reconciler the runner uses, driven directly so the interactive test does not
	// wait ten minutes for the next periodic pass.
	reconciler := agentim.NewReconciler(testEnv.Store)
	require.NoError(t, reconciler.ReconcileChannel(ctx, channelRow, realFeishu))
	var initialBinding *store.QualityAgentGroupBindingMessage
	require.Eventually(t, func() bool {
		current, findErr := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, channelRow.ID, chatID)
		if findErr != nil || current == nil {
			return false
		}
		initialBinding = current
		return true
	}, 20*time.Second, 500*time.Millisecond, "the reconciler never created a binding for the test chat; logs:\n%s", liveLogsTail())
	t.Logf("initial group binding status=%s", initialBinding.Status)

	// Link the owner through the real one-time direct-message command.
	ownerID := *f.agent.OwnerPrincipalID
	linkCode, err := externalAccountsClient.CreateLinkCode(ctx, withToken(f.ownerToken, &v1pb.CreateLinkCodeRequest{
		Parent:   common.FormatUserUID(int(ownerID)),
		Provider: v1pb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
	}))
	require.NoError(t, err)
	linkCommand := strings.TrimSpace(linkCode.Msg.GetLinkCommand())
	require.NotEmpty(t, linkCommand)
	fmt.Printf("LIVE_ACTION: In Feishu, send this direct message to the bot: %s\n", linkCommand)
	fmt.Printf("LIVE_ACTION: Then send one more direct message to the bot: live dm check\n")
	var ownerOpenID string
	require.Eventually(t, func() bool {
		return testEnv.Store.GetDB().QueryRowContext(ctx,
			`SELECT al.alias FROM external_identifier al
			 JOIN external_account ac ON ac.id = al.account_id
			 WHERE al.channel_id = $1 AND ac.principal_id = $2
			   AND al.status = 1 AND ac.status = 1
			 ORDER BY al.id DESC LIMIT 1`,
			channelRow.ID, ownerID).Scan(&ownerOpenID) == nil
	}, 8*time.Minute, time.Second, "the owner link never arrived; server logs tail:\n%s", liveLogsTail())
	fmt.Printf("LIVE_STATUS: owner linked to Feishu open_id=%s\n", ownerOpenID)

	ownerConversation, err := testEnv.Store.EnsureOwnerConversation(ctx, f.workspaceID, f.agent.ID)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		current, findErr := testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, ownerConversation.ID)
		return findErr == nil && current != nil
	}, 30*time.Second, 500*time.Millisecond, "the owner direct-message binding never became active; logs:\n%s", liveLogsTail())

	var dmInbound *store.QualityAgentRoomMessage
	require.Eventually(t, func() bool {
		messages, listErr := testEnv.Store.ListQualityAgentRoomMessages(ctx, &store.FindQualityAgentRoomMessage{
			ConversationID: ownerConversation.ID,
			Limit:          100,
		})
		if listErr != nil {
			return false
		}
		for _, message := range messages {
			if message.Source == "FEISHU" && strings.Contains(message.Content, "live dm check") {
				dmInbound = message
				return true
			}
		}
		return false
	}, 3*time.Minute, 500*time.Millisecond, "the owner direct message never arrived; logs:\n%s", liveLogsTail())
	require.NotNil(t, dmInbound)

	var dmReply *store.QualityAgentRoomMessage
	require.Eventually(t, func() bool {
		messages, listErr := testEnv.Store.ListQualityAgentRoomMessages(ctx, &store.FindQualityAgentRoomMessage{
			ConversationID: ownerConversation.ID,
			Limit:          100,
		})
		if listErr != nil {
			return false
		}
		for _, message := range messages {
			if message.SenderKind == storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_AGENT &&
				strings.Contains(message.Content, "Live Feishu DM reply") {
				dmReply = message
				return true
			}
		}
		return false
	}, 2*time.Minute, 500*time.Millisecond, "the agent never replied to the owner direct message; provider calls=%d logs:\n%s", provider.calls(), liveLogsTail())
	require.NotNil(t, dmReply)
	liveWaitOutboundContent(ctx, t, sdk, "%Live Feishu DM reply%", "Live Feishu DM reply", 30*time.Second)
	fmt.Printf("LIVE_STATUS: owner direct message mirrored and the agent reply arrived in Feishu\n")

	// Promote the group binding now that the owner is linked.
	require.NoError(t, reconciler.ReconcileChannel(ctx, channelRow, realFeishu))
	groupBindingView := liveWaitGroupBinding(ctx, t, channelsClient, f.agentName, chatID, 20*time.Second)
	if groupBindingView.GetStatus() == v1pb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_PENDING {
		t.Log("the linked owner is not the chat owner, so the pending binding is approved through the API")
		approved, approveErr := channelsClient.ApproveQualityAgentGroupBinding(ctx, withToken(f.ownerToken,
			&v1pb.ApproveQualityAgentGroupBindingRequest{Name: groupBindingView.GetName()}))
		require.NoError(t, approveErr)
		require.Equal(t, v1pb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, approved.Msg.GetStatus())
	} else {
		require.Equal(t, v1pb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, groupBindingView.GetStatus())
	}
	groupBinding, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, channelRow.ID, chatID)
	require.NoError(t, err)
	require.NotNil(t, groupBinding)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, groupBinding.Status)

	// Keep the group read-only for this plain message (no wake) and prepare
	// collaboration only when the approval is requested below.
	updatedBinding, err := channelsClient.UpdateQualityAgentGroupBinding(ctx, withToken(f.ownerToken, &v1pb.UpdateQualityAgentGroupBindingRequest{
		GroupBinding: &v1pb.QualityAgentGroupBinding{
			Name:       groupBindingView.GetName(),
			Policy:     v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_COLLABORATE,
			WakePolicy: v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY,
		},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"policy", "wake_policy"}},
	}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentConversationPolicy_QUALITY_AGENT_CONVERSATION_POLICY_COLLABORATE, updatedBinding.Msg.GetPolicy())
	require.Equal(t, v1pb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY, updatedBinding.Msg.GetWakePolicy())

	// Share a real report to the bound group; the second call proves the
	// one-minute idempotency window against the live outbox.
	stamp := fmt.Sprintf("%d", time.Now().UnixNano())
	reportTitle := "Live Feishu report " + stamp
	reportContent := []byte("# " + reportTitle + "\n\nThis report verifies the live group share path.\n")
	reportResourceID, err := common.RandomString(12)
	require.NoError(t, err)
	reportSum := sha256.Sum256(reportContent)
	reportRow, createdReport, err := testEnv.Store.CreateReport(ctx, &store.ReportMessage{
		ResourceID:           reportResourceID,
		WorkspaceID:          f.workspaceID,
		OwnerPrincipalID:     ownerID,
		CreatedByPrincipalID: ownerID,
		AgentID:              f.agent.ID,
		Source:               store.ReportSourceAgent,
		Title:                reportTitle,
		Summary:              "Live report share verification",
		ContentType:          "text/markdown",
		SizeBytes:            int64(len(reportContent)),
		SHA256:               reportSum[:],
		BlobStore:            filestore.BackendPostgres,
		BlobKey:              reportResourceID,
		IdempotencyKey:       "live-feishu-report:" + reportResourceID,
	})
	require.NoError(t, err)
	require.True(t, createdReport)
	require.NoError(t, testEnv.Store.PutFileBlob(ctx, reportResourceID, reportContent))
	require.NoError(t, testEnv.Store.MarkReportReady(ctx, reportRow.ID))
	groupConversation, err := testEnv.Store.GetQualityAgentConversationByID(ctx, groupBinding.ConversationID)
	require.NoError(t, err)
	groupConversationName := common.FormatWorkspace(f.workspaceID) + "/qualityAgents/" + f.agent.ResourceID +
		"/conversations/" + groupConversation.ResourceID
	reportName := common.FormatReport(f.workspaceID, reportResourceID)
	share, err := imClient.ShareQualityAgentReport(ctx, withToken(f.ownerToken, &v1pb.ShareQualityAgentReportRequest{
		Report:       reportName,
		Conversation: groupConversationName,
	}))
	require.NoError(t, err)
	require.NotEmpty(t, share.Msg.GetRoomMessage())
	minute := time.Now().Unix() / 60
	shareAgain, err := imClient.ShareQualityAgentReport(ctx, withToken(f.ownerToken, &v1pb.ShareQualityAgentReportRequest{
		Report:       reportName,
		Conversation: groupConversationName,
	}))
	require.NoError(t, err)
	if time.Now().Unix()/60 == minute {
		require.Equal(t, share.Msg.GetRoomMessage(), shareAgain.Msg.GetRoomMessage(), "two shares in the same minute must converge on one message")
	}
	liveWaitRoomMessage(ctx, t, groupConversation.ID, func(message *store.QualityAgentRoomMessage) bool {
		return strings.Contains(message.Content, reportTitle)
	}, 30*time.Second)
	liveWaitOutboundContent(ctx, t, sdk, "%"+reportTitle+"%", reportTitle, 30*time.Second)
	fmt.Printf("LIVE_STATUS: report shared to the Feishu group (room message=%s)\n", share.Msg.GetRoomMessage())

	// A plain group message exercises the real inbound group lane without waking
	// the scripted model. The binding is mention-only so it is stored as history.
	fmt.Printf("LIVE_ACTION: In the Feishu test group %q, send this message (do not mention the bot): live group plain message\n", chatInfo.Name)
	var groupRequest *store.QualityAgentRoomMessage
	require.Eventually(t, func() bool {
		messages, listErr := testEnv.Store.ListQualityAgentRoomMessages(ctx, &store.FindQualityAgentRoomMessage{
			ConversationID: groupConversation.ID,
			Limit:          100,
		})
		if listErr != nil {
			return false
		}
		for _, message := range messages {
			if message.Source == "FEISHU" && strings.Contains(message.Content, "live group plain message") &&
				message.SenderKind == storepb.QualityAgentRoomSenderKind_QUALITY_AGENT_ROOM_SENDER_KIND_USER {
				groupRequest = message
				return true
			}
		}
		return false
	}, 3*time.Minute, 500*time.Millisecond, "the plain group message never arrived; logs:\n%s", liveLogsTail())
	require.NotNil(t, groupRequest)

	// A diagnosed case on an existing check is the frozen run plan.
	var (
		ruleID         int64
		ruleResourceID string
		ruleNumber     int64
	)
	require.NoError(t, testEnv.Store.GetDB().QueryRowContext(ctx, `
		SELECT id, resource_id, number FROM quality_rule WHERE target_guid = $1 ORDER BY id DESC LIMIT 1`,
		f.targetGUID).Scan(&ruleID, &ruleResourceID, &ruleNumber))
	caseRow, createdCase, err := testEnv.Store.CreateQualityAgentCase(ctx, &store.CreateQualityAgentCaseInput{
		WorkspaceID: f.workspaceID,
		AgentID:     f.agent.ID,
		TargetGUID:  f.targetGUID,
		TargetType:  storepb.MetaType_TABLE,
		RuleID:      &ruleID,
		State:       store.QualityAgentCaseStateDiagnosed,
		Attempts:    1,
		Summary:     "live feishu approval case",
	})
	require.NoError(t, err)
	require.True(t, createdCase)
	service := apiv1.NewDataQualityService(testEnv.Store, nil, nil, nil, nil, nil, nil, nil, nil)
	service.SetAuthorizer(iam.NewScopedAuthorizer(iam.NewManager(testEnv.Store), testEnv.Store))
	approvalResult, err := service.RequestQualityAgentActionApproval(ctx, dataquality.AgentActionApprovalRequest{
		AgentID:              f.agent.ID,
		ConversationID:       groupConversation.ID,
		RequestRoomMessageID: groupRequest.ID,
		Action:               storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_RUN_CHECK,
		Case:                 caseRow.ResourceID,
	})
	require.NoError(t, err)
	require.True(t, approvalResult.Created)
	approval, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approvalResult.ApprovalResourceID)
	require.NoError(t, err)
	require.NotNil(t, approval)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING, approval.Status)

	var cardRow *store.QualityAgentOutboundMessage
	require.Eventually(t, func() bool {
		rows, listErr := testEnv.Store.ListQualityAgentOutboundMessagesByIdempotencyKey(ctx, "approval-card:"+approval.ResourceID)
		if listErr != nil || len(rows) == 0 {
			return false
		}
		cardRow = rows[0]
		return cardRow.State == storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT && cardRow.ExternalMessageID != ""
	}, 30*time.Second, 500*time.Millisecond, "the approval card was never sent to the owner; logs:\n%s", liveLogsTail())
	cardContent, err := liveMessageContent(ctx, sdk, cardRow.ExternalMessageID)
	require.NoError(t, err)
	require.Contains(t, cardContent, "Action approval needed")
	fmt.Printf("LIVE_ACTION: Click Approve on the \"Action approval needed\" card in your direct message with the bot (message_id=%s)\n", cardRow.ExternalMessageID)

	var finalApproval *store.QualityAgentActionApprovalMessage
	require.Eventually(t, func() bool {
		current, findErr := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, approval.ResourceID)
		if findErr != nil || current == nil {
			return false
		}
		finalApproval = current
		switch current.Status {
		case storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED,
			storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_FAILED,
			storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_STALE,
			storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_DENIED,
			storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED:
			return true
		default:
			return false
		}
	}, 5*time.Minute, 500*time.Millisecond, "the approval was never decided; logs:\n%s", liveLogsTail())
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_EXECUTED, finalApproval.Status,
		"the approved action did not execute: error=%q", finalApproval.Error)

	require.Eventually(t, func() bool {
		content, contentErr := liveMessageContent(ctx, sdk, cardRow.ExternalMessageID)
		return contentErr == nil && strings.Contains(content, "Action executed")
	}, 30*time.Second, 500*time.Millisecond, "the approval card was not refreshed to its executed state; logs:\n%s", liveLogsTail())
	liveWaitRoomMessage(ctx, t, groupConversation.ID, func(message *store.QualityAgentRoomMessage) bool {
		return strings.Contains(message.Content, "Action approved and executed")
	}, 30*time.Second)
	liveWaitOutboundContent(ctx, t, sdk, "Action approved and executed%", "Action approved and executed", 30*time.Second)
	fmt.Printf("LIVE_STATUS: approval card updated, plan executed, and the group result notice arrived\n")

	// Lifecycle: a second pending approval is cancelled by pause; start resumes
	// only the pause-suspended binding; disable revokes it and archives the room.
	secondCase, createdSecondCase, err := testEnv.Store.CreateQualityAgentCase(ctx, &store.CreateQualityAgentCaseInput{
		WorkspaceID: f.workspaceID,
		AgentID:     f.agent.ID,
		TargetGUID:  f.targetGUID,
		TargetType:  storepb.MetaType_TABLE,
		RuleID:      &ruleID,
		State:       store.QualityAgentCaseStateDiagnosed,
		Attempts:    1,
		Summary:     "live feishu cancelled approval case",
	})
	require.NoError(t, err)
	require.True(t, createdSecondCase)
	secondResult, err := service.RequestQualityAgentActionApproval(ctx, dataquality.AgentActionApprovalRequest{
		AgentID:              f.agent.ID,
		ConversationID:       groupConversation.ID,
		RequestRoomMessageID: groupRequest.ID,
		Action:               storepb.QualityAgentActionKind_QUALITY_AGENT_ACTION_KIND_RUN_CHECK,
		Case:                 secondCase.ResourceID,
	})
	require.NoError(t, err)
	require.True(t, secondResult.Created)
	secondApproval, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, secondResult.ApprovalResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_PENDING, secondApproval.Status)

	paused, err := dataQualityClient.PauseQualityAgent(ctx, withToken(f.ownerToken, &v1pb.PauseQualityAgentRequest{Name: f.agentName}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentState_QUALITY_AGENT_STATE_PAUSED, paused.Msg.GetState())
	suspendedBinding, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, channelRow.ID, chatID)
	require.NoError(t, err)
	require.NotNil(t, suspendedBinding)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_SUSPENDED, suspendedBinding.Status)
	cancelledApproval, err := testEnv.Store.GetQualityAgentActionApproval(ctx, f.agent.ID, secondResult.ApprovalResourceID)
	require.NoError(t, err)
	require.Equal(t, storepb.QualityAgentActionApprovalStatus_QUALITY_AGENT_ACTION_APPROVAL_STATUS_CANCELLED, cancelledApproval.Status)

	started, err := dataQualityClient.StartQualityAgent(ctx, withToken(f.ownerToken, &v1pb.StartQualityAgentRequest{Name: f.agentName}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentState_QUALITY_AGENT_STATE_ACTIVE, started.Msg.GetState())
	resumedBinding, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, channelRow.ID, chatID)
	require.NoError(t, err)
	require.NotNil(t, resumedBinding)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, resumedBinding.Status)

	_, err = dataQualityClient.DisableQualityAgent(ctx, withToken(f.adminToken, &v1pb.DisableQualityAgentRequest{Name: f.agentName}))
	require.NoError(t, err)
	disabled, err := testEnv.Store.GetQualityAgentByID(ctx, f.agent.ID)
	require.NoError(t, err)
	require.Equal(t, store.QualityAgentStateDisabled, disabled.State)
	revokedBinding, err := testEnv.Store.GetQualityAgentGroupBinding(ctx, f.agent.ID, groupBinding.ResourceID)
	require.NoError(t, err)
	require.NotNil(t, revokedBinding)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_REVOKED, revokedBinding.Status)
	archivedConversation, err := testEnv.Store.GetQualityAgentConversationByID(ctx, groupBinding.ConversationID)
	require.NoError(t, err)
	require.NotNil(t, archivedConversation.ArchivedAt)

	t.Logf("Feishu live end-to-end check passed: channel=%s chat=%s rule=#%d (%s) provider_calls=%d",
		channelName, chatID, ruleNumber, ruleResourceID, provider.calls())
}

// liveDumpDiagnostics prints the rows that explain a failed interactive run:
// the runner switches, the channel event inbox, the lead session and its
// transcript, and the recent outbound rows.
func liveDumpDiagnostics(ctx context.Context, t *testing.T, f *httpAgentFixture, provider *liveAgentProvider) {
	t.Helper()
	settings, err := dataquality.LoadSettings(ctx, testEnv.Store)
	t.Logf("DIAG settings: err=%v agent_runner=%v im=%v provider_calls=%d", err, settings.AgentRunnerEnabled, settings.QualityAgentIMEnabled, provider.calls())
	agent, err := testEnv.Store.GetQualityAgentByID(ctx, f.agent.ID)
	if err != nil || agent == nil {
		t.Logf("DIAG agent: err=%v agent=%v", err, agent)
	} else {
		t.Logf("DIAG agent: state=%v capabilities=%v", agent.State, agent.Capabilities)
	}
	liveDumpChannelEvents(ctx, t)
	liveDumpSessions(ctx, t, f.agent.ID)
	liveDumpMessages(ctx, t, f.agent.ID)
	liveDumpOutbox(ctx, t)
}

func liveDumpChannelEvents(ctx context.Context, t *testing.T) {
	t.Helper()
	rows, err := testEnv.Store.GetDB().QueryContext(ctx, `
		SELECT id, event_type, status, attempts, COALESCE(last_error, ''), COALESCE(next_attempt_at::text, ''), received_at::text
		FROM quality_agent_channel_event ORDER BY id DESC LIMIT 20`)
	if err != nil {
		t.Logf("DIAG events query: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id                                 int64
			eventType                          string
			status, attempts                   int32
			lastError, nextAttempt, receivedAt string
		)
		if scanErr := rows.Scan(&id, &eventType, &status, &attempts, &lastError, &nextAttempt, &receivedAt); scanErr != nil {
			t.Logf("DIAG event scan: %v", scanErr)
			return
		}
		t.Logf("DIAG event: id=%d type=%s status=%d attempts=%d received=%s next=%s error=%q", id, eventType, status, attempts, receivedAt, nextAttempt, lastError)
	}
	if err := rows.Err(); err != nil {
		t.Logf("DIAG events rows: %v", err)
	}
}

func liveDumpSessions(ctx context.Context, t *testing.T, agentID int64) {
	t.Helper()
	rows, err := testEnv.Store.GetDB().QueryContext(ctx, `
		SELECT id, resource_id, role, state, COALESCE(blocked_code, ''), COALESCE(blocked_reason, ''),
			COALESCE(next_wake_at::text, ''), COALESCE(lease_until::text, ''), wake_count, processed_seq, activity_state
		FROM quality_agent_session WHERE agent_id = $1 ORDER BY id`, agentID)
	if err != nil {
		t.Logf("DIAG sessions query: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id, wakeCount, processedSeq     int64
			resourceID, blockedCode, reason string
			role, state, activityState      int16
			nextWake, leaseUntil            string
		)
		if scanErr := rows.Scan(&id, &resourceID, &role, &state, &blockedCode, &reason, &nextWake, &leaseUntil, &wakeCount, &processedSeq, &activityState); scanErr != nil {
			t.Logf("DIAG session scan: %v", scanErr)
			return
		}
		t.Logf("DIAG session: id=%d resource=%s role=%d state=%d activity=%d wake_count=%d processed_seq=%d next_wake=%s lease_until=%s blocked_code=%q blocked_reason=%q",
			id, resourceID, role, state, activityState, wakeCount, processedSeq, nextWake, leaseUntil, blockedCode, reason)
	}
	if err := rows.Err(); err != nil {
		t.Logf("DIAG sessions rows: %v", err)
	}
}

func liveDumpMessages(ctx context.Context, t *testing.T, agentID int64) {
	t.Helper()
	rows, err := testEnv.Store.GetDB().QueryContext(ctx, `
		SELECT m.id, m.session_id, m.seq, m.wake, m.role, m.origin, m.audience, left(m.content, 200), m.idempotency_key, COALESCE(m.room_message_id::text, '')
		FROM quality_agent_message m
		WHERE m.session_id IN (SELECT id FROM quality_agent_session WHERE agent_id = $1)
		ORDER BY m.id DESC LIMIT 20`, agentID)
	if err != nil {
		t.Logf("DIAG messages query: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id, sessionID, seq, wake int64
			role, origin, audience   int16
			content, key, roomID     string
		)
		if scanErr := rows.Scan(&id, &sessionID, &seq, &wake, &role, &origin, &audience, &content, &key, &roomID); scanErr != nil {
			t.Logf("DIAG message scan: %v", scanErr)
			return
		}
		t.Logf("DIAG message: id=%d session=%d seq=%d wake=%d role=%d origin=%d audience=%d room=%s key=%q content=%q",
			id, sessionID, seq, wake, role, origin, audience, roomID, key, content)
	}
	if err := rows.Err(); err != nil {
		t.Logf("DIAG messages rows: %v", err)
	}
}

func liveDumpOutbox(ctx context.Context, t *testing.T) {
	t.Helper()
	rows, err := testEnv.Store.GetDB().QueryContext(ctx, `
		SELECT id, kind, state, attempts, COALESCE(last_error, ''), left(content, 160), COALESCE(external_message_id, '')
		FROM quality_agent_outbound_message ORDER BY id DESC LIMIT 20`)
	if err != nil {
		t.Logf("DIAG outbox query: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id, attempts            int64
			kind, state             int16
			lastError, content, ext string
		)
		if scanErr := rows.Scan(&id, &kind, &state, &attempts, &lastError, &content, &ext); scanErr != nil {
			t.Logf("DIAG outbox scan: %v", scanErr)
			return
		}
		t.Logf("DIAG outbox: id=%d kind=%d state=%d attempts=%d external=%s error=%q content=%q", id, kind, state, attempts, ext, lastError, content)
	}
	if err := rows.Err(); err != nil {
		t.Logf("DIAG outbox rows: %v", err)
	}
}

func requireLiveFeishuE2E(t *testing.T) (appID, appSecret, baseDomain, chatID string) {
	t.Helper()
	if os.Getenv("METAXISDATA_FEISHU_TEST_E2E") != "1" {
		t.Skip("set METAXISDATA_FEISHU_TEST_E2E=1 to run the interactive live Feishu end-to-end check")
	}
	appID = os.Getenv("METAXISDATA_FEISHU_TEST_APP_ID")
	appSecret = os.Getenv("METAXISDATA_FEISHU_TEST_APP_SECRET")
	chatID = os.Getenv("METAXISDATA_FEISHU_TEST_CHAT_ID")
	if appID == "" || appSecret == "" || chatID == "" {
		t.Skip("set METAXISDATA_FEISHU_TEST_APP_ID, METAXISDATA_FEISHU_TEST_APP_SECRET and METAXISDATA_FEISHU_TEST_CHAT_ID to run the interactive live Feishu check")
	}
	baseDomain = strings.TrimRight(os.Getenv("METAXISDATA_FEISHU_TEST_BASE_DOMAIN"), "/")
	if baseDomain == "" {
		baseDomain = "https://open.feishu.cn"
	}
	return appID, appSecret, baseDomain, chatID
}

func liveSetMasterSwitch(ctx context.Context, t *testing.T, settings v1connect.SettingServiceClient, enabled bool) {
	t.Helper()
	current, err := settings.GetWorkspaceProfileSetting(ctx, withToken(testEnv.AdminToken(), &v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	dataQualitySetting := &v1pb.DataQualitySetting{}
	if existing := current.Msg.GetDataQuality(); existing != nil {
		cloned, ok := proto.Clone(existing).(*v1pb.DataQualitySetting)
		require.True(t, ok)
		dataQualitySetting = cloned
	}
	dataQualitySetting.QualityAgentImEnabled = enabled
	_, err = settings.UpdateWorkspaceProfileSetting(ctx, withToken(testEnv.AdminToken(), &v1pb.UpdateWorkspaceProfileSettingRequest{
		Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: dataQualitySetting},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
	}))
	require.NoError(t, err)
}

func liveWaitGroupBinding(ctx context.Context, t *testing.T, channels v1connect.AgentChannelServiceClient, agentName, chatID string, timeout time.Duration) *v1pb.QualityAgentGroupBinding {
	t.Helper()
	var binding *v1pb.QualityAgentGroupBinding
	require.Eventually(t, func() bool {
		listed, err := channels.ListQualityAgentGroupBindings(ctx, withToken(testEnv.AdminToken(), &v1pb.ListQualityAgentGroupBindingsRequest{Parent: agentName}))
		if err != nil {
			return false
		}
		for _, candidate := range listed.Msg.GetQualityAgentGroupBindings() {
			if candidate.GetChatId() == chatID {
				binding = candidate
				return true
			}
		}
		return false
	}, timeout, 500*time.Millisecond, "no group binding appeared for the live chat; logs:\n%s", liveLogsTail())
	return binding
}

func liveWaitRoomMessage(ctx context.Context, t *testing.T, conversationID int64, accept func(*store.QualityAgentRoomMessage) bool, timeout time.Duration) {
	t.Helper()
	require.Eventually(t, func() bool {
		messages, err := testEnv.Store.ListQualityAgentRoomMessages(ctx, &store.FindQualityAgentRoomMessage{
			ConversationID: conversationID,
			Limit:          100,
		})
		if err != nil {
			return false
		}
		for _, message := range messages {
			if accept(message) {
				return true
			}
		}
		return false
	}, timeout, 500*time.Millisecond, "the expected room message never appeared; logs:\n%s", liveLogsTail())
}

// liveWaitOutboundContent waits for a text outbox row to be SENT, then reads
// the delivered message back by id. Reading with GET avoids relying on the
// chat list's indexing lag and keeps polling off the rate-limited list API.
func liveWaitOutboundContent(ctx context.Context, t *testing.T, sdk *lark.Client, contentLike, marker string, timeout time.Duration) {
	t.Helper()
	var externalID string
	require.Eventually(t, func() bool {
		err := testEnv.Store.GetDB().QueryRowContext(ctx, `
			SELECT external_message_id FROM quality_agent_outbound_message
			WHERE kind = $1 AND state = $2 AND content LIKE $3 AND external_message_id <> ''
			ORDER BY id DESC LIMIT 1`,
			int16(storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_TEXT),
			int16(storepb.QualityAgentOutboundState_QUALITY_AGENT_OUTBOUND_STATE_SENT),
			contentLike).Scan(&externalID)
		return err == nil && externalID != ""
	}, timeout, 500*time.Millisecond, "no delivered outbound text matched %q; logs:\n%s", contentLike, liveLogsTail())
	require.Eventually(t, func() bool {
		content, err := liveMessageContent(ctx, sdk, externalID)
		return err == nil && strings.Contains(content, marker)
	}, 30*time.Second, time.Second, "the delivered Feishu message %s never contained %q; logs:\n%s", externalID, marker, liveLogsTail())
}

func liveWaitServerLog(t *testing.T, offset int, marker string, timeout time.Duration) {
	t.Helper()
	require.Eventually(t, func() bool {
		logs := testEnv.ServerLogs()
		return len(logs) > offset && strings.Contains(logs[offset:], marker)
	}, timeout, 250*time.Millisecond, "the server never logged %q; logs tail:\n%s", marker, liveLogsTail())
}

func liveLogsTail() string {
	logs := testEnv.ServerLogs()
	const tail = 4000
	if len(logs) > tail {
		return logs[len(logs)-tail:]
	}
	return logs
}

type liveAgentProvider struct {
	mu     sync.Mutex
	count  int
	server *httptest.Server
}

func newLiveAgentProvider(t *testing.T) *liveAgentProvider {
	t.Helper()
	provider := &liveAgentProvider{}
	provider.server = httptest.NewServer(http.HandlerFunc(provider.serveHTTP))
	t.Cleanup(provider.server.Close)
	return provider
}

func (p *liveAgentProvider) URL() string { return p.server.URL }

func (p *liveAgentProvider) calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.count
}

func (p *liveAgentProvider) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/chat/completions" {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+liveProviderAPIKey {
		http.Error(w, "unexpected credential", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var request providerRequest
	if err := json.Unmarshal(body, &request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	p.count++
	p.mu.Unlock()
	response := liveProviderResponse(request)
	w.Header().Set("Content-Type", "application/json")
	payload := map[string]any{
		"choices": []any{map[string]any{
			"message": map[string]any{
				"content":    response.Content,
				"tool_calls": response.ToolCalls,
			},
			"finish_reason": finishReason(response),
		}},
		"usage": map[string]any{"prompt_tokens": 100, "completion_tokens": 10, "total_tokens": 110},
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func liveProviderResponse(request providerRequest) providerResponse {
	switch liveProviderRole(request) {
	case "lead":
		// The owner message is its own transcript row earlier in the request;
		// the final user message is the wake prompt. Return the reply as the
		// wake's final content, which the engine mirrors to owner-visible chat.
		if liveRequestContains(request, "live dm check") {
			return providerResponse{Content: "Live Feishu DM reply: received your message."}
		}
		return providerResponse{Content: "live owner wake acknowledged"}
	case "collab":
		return providerResponse{Content: "live group wake acknowledged"}
	case "target":
		return providerResponse{Content: "live target wake acknowledged"}
	default:
		return providerResponse{Content: "live wake acknowledged"}
	}
}

func liveRequestContains(request providerRequest, marker string) bool {
	for _, message := range request.Messages {
		if message.Role == "user" && strings.Contains(message.Content, marker) {
			return true
		}
	}
	return false
}

func liveProviderRole(request providerRequest) string {
	for _, message := range request.Messages {
		if message.Role != "system" {
			continue
		}
		switch {
		case strings.Contains(message.Content, "You are the lead of a quality agent"):
			return "lead"
		case strings.Contains(message.Content, "participant in its bound external group chats"):
			return "collab"
		case strings.Contains(message.Content, "You are a fixed subagent of the quality agent"):
			return "target"
		default:
		}
	}
	return "unknown"
}
