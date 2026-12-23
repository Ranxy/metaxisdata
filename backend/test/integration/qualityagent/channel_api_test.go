//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// The channel RPCs are exercised over HTTP so ACL, owner-or-admin checks,
// write-only secret handling and the ownership transfer handover are verified
// at the API boundary, not only in the store.
func TestQualityAgentChannelAndOwnershipAPI(t *testing.T) {
	require.NotNil(t, testEnv)
	ctx := context.Background()
	httpClient := &http.Client{Timeout: 30 * time.Second}
	channels := v1connect.NewAgentChannelServiceClient(httpClient, testEnv.BaseURL)
	dataQuality := v1connect.NewDataQualityServiceClient(httpClient, testEnv.BaseURL)
	notifications := v1connect.NewNotificationServiceClient(httpClient, testEnv.BaseURL)
	settings := v1connect.NewSettingServiceClient(httpClient, testEnv.BaseURL)
	users := v1connect.NewUserServiceClient(httpClient, testEnv.BaseURL)

	// The two workspace switches round-trip through the settings RPC.
	originalSettings, err := settings.GetWorkspaceProfileSetting(ctx, withToken(testEnv.AdminToken(), &v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	originalQuality, ok := proto.Clone(originalSettings.Msg.GetDataQuality()).(*v1pb.DataQualitySetting)
	require.True(t, ok)
	t.Cleanup(func() {
		_, _ = settings.UpdateWorkspaceProfileSetting(context.Background(), withToken(testEnv.AdminToken(),
			&v1pb.UpdateWorkspaceProfileSettingRequest{
				Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: originalQuality},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
			}))
	})
	switched, ok := proto.Clone(originalQuality).(*v1pb.DataQualitySetting)
	require.True(t, ok)
	switched.QualityAgentImEnabled = true
	switched.FeishuGuestReadOnly = true //nolint:staticcheck // legacy dual-read
	_, err = settings.UpdateWorkspaceProfileSetting(ctx, withToken(testEnv.AdminToken(),
		&v1pb.UpdateWorkspaceProfileSettingRequest{
			Setting:    &v1pb.WorkspaceProfileSetting{DataQuality: switched},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_quality"}},
		}))
	require.NoError(t, err)
	readBack, err := settings.GetWorkspaceProfileSetting(ctx, withToken(testEnv.AdminToken(), &v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	require.True(t, readBack.Msg.GetDataQuality().GetQualityAgentImEnabled())
	require.True(t, readBack.Msg.GetDataQuality().GetFeishuGuestReadOnly())

	const password = "Integration-Password-1!"
	sequence := fixtureSequence.Add(1)
	createMember := func(label string) (string, int32, string) {
		email := fmt.Sprintf("itqa-channel-api-%s-%d@example.com", label, sequence)
		created, err := users.CreateUser(ctx, withToken(testEnv.AdminToken(), &v1pb.CreateUserRequest{
			User: &v1pb.User{
				Email:    email,
				Title:    "Channel API " + label,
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
	oldOwnerName, oldOwnerID, oldOwnerToken := createMember("old-owner")
	newOwnerName, _, newOwnerToken := createMember("new-owner")

	agent := newDraftAgent(t)
	agent.agent.OwnerPrincipalID = &oldOwnerID
	agent.agent.Capabilities = []string{"suggest"}
	agent.agent.ProviderProfile = "llm-provider-profiles/integration"
	agent.agent.ProviderModel = "it-channel-model"
	require.NoError(t, testEnv.Store.ReplaceQualityAgentDatabases(ctx, agent.agent.ID, []string{
		common.FormatDatabase("it-channel-api", "it_channel_api"),
	}))
	updated, err := testEnv.Store.UpdateQualityAgentConfig(ctx, agent.agent)
	require.NoError(t, err)
	agent.agent = updated
	agentName := common.FormatWorkspace(agent.env.workspaceID) + "/qualityAgents/" + agent.agent.ResourceID

	// Creating a channel is administrator-only; the owner may read and bind.
	createRequest := &v1pb.CreateQualityAgentChannelRequest{
		Parent: common.FormatWorkspace(agent.env.workspaceID),
		Channel: &v1pb.QualityAgentChannel{
			DisplayName: "Integration Feishu app",
			AppId:       fmt.Sprintf("cli_it_api_%d", sequence),
			Provider:    v1pb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		},
		AppSecret: "it-api-secret",
	}
	_, err = channels.CreateQualityAgentChannel(ctx, withToken(oldOwnerToken, createRequest))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "only an administrator creates channels")

	noProvider, ok := proto.Clone(createRequest).(*v1pb.CreateQualityAgentChannelRequest)
	require.True(t, ok)
	noProvider.GetChannel().Provider = v1pb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED
	_, err = channels.CreateQualityAgentChannel(ctx, withToken(testEnv.AdminToken(), noProvider))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a channel provider must be explicit")

	created, err := channels.CreateQualityAgentChannel(ctx, withToken(testEnv.AdminToken(), createRequest))
	require.NoError(t, err)
	channel := created.Msg
	require.Equal(t, v1pb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_DISABLED, channel.GetStatus())
	require.True(t, channel.GetHasAppSecret())
	t.Cleanup(func() {
		_, _ = channels.DeleteQualityAgentChannel(context.Background(), withToken(testEnv.AdminToken(),
			&v1pb.DeleteQualityAgentChannelRequest{Name: channel.GetName()}))
	})

	// Enabling before a credential test is refused; after the test records the bot
	// identity, enabling succeeds.
	_, err = channels.UpdateQualityAgentChannel(ctx, withToken(testEnv.AdminToken(), &v1pb.UpdateQualityAgentChannelRequest{
		Channel:    &v1pb.QualityAgentChannel{Name: channel.GetName(), Status: v1pb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"status"}},
	}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	channelID := channelResourceID(t, testEnv.Store, channel.GetName())
	require.NoError(t, testEnv.Store.SetQualityAgentChannelBotIdentity(ctx, channelPathID(channel.GetName()), "ou_it_api_bot", "IT API Bot"))
	_, err = testEnv.Store.EnsureQualityAgentChannelIssuer(ctx, channelID, "tenant_it")
	require.NoError(t, err)
	channelRow, err := testEnv.Store.GetQualityAgentChannelByID(ctx, channelID)
	require.NoError(t, err)
	require.NotNil(t, channelRow)
	enabled, err := channels.UpdateQualityAgentChannel(ctx, withToken(testEnv.AdminToken(), &v1pb.UpdateQualityAgentChannelRequest{
		Channel:    &v1pb.QualityAgentChannel{Name: channel.GetName(), Status: v1pb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"status"}},
	}))
	require.NoError(t, err)
	require.Equal(t, v1pb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED, enabled.Msg.GetStatus())
	channel = enabled.Msg
	_, err = channels.UpdateQualityAgentChannel(ctx, withToken(testEnv.AdminToken(), &v1pb.UpdateQualityAgentChannelRequest{
		Channel:    &v1pb.QualityAgentChannel{Name: channel.GetName()},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"app_secret"}},
		AppSecret:  "rotated-secret",
	}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err),
		"credentials cannot change while the channel is enabled")

	// The owner binds the channel to their agent.
	bound, err := channels.BindQualityAgentChannel(ctx, withToken(oldOwnerToken, &v1pb.BindQualityAgentChannelRequest{
		Name:  channel.GetName(),
		Agent: agentName,
	}))
	require.NoError(t, err)
	require.Equal(t, agentName, bound.Msg.GetAgent())
	require.Equal(t, oldOwnerName, bound.Msg.GetBoundBy())

	// A member who is not the agent's owner cannot bind; the admin can unbind.
	_, err = channels.BindQualityAgentChannel(ctx, withToken(newOwnerToken, &v1pb.BindQualityAgentChannelRequest{
		Name:  channel.GetName(),
		Agent: agentName,
	}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// The old owner's viewer permissions before the transfer.
	before, err := dataQuality.GetQualityAgent(ctx, withToken(oldOwnerToken, &v1pb.GetQualityAgentRequest{Name: agentName}))
	require.NoError(t, err)
	require.True(t, before.Msg.GetViewerPermissions().GetCanSendOwnerDm())
	require.False(t, before.Msg.GetViewerPermissions().GetCanManageChannels())
	require.True(t, before.Msg.GetViewerPermissions().GetCanTransferOwnership())
	require.True(t, before.Msg.GetViewerPermissions().GetCanManageAgentChannel())
	adminView, err := dataQuality.GetQualityAgent(ctx, withToken(testEnv.AdminToken(), &v1pb.GetQualityAgentRequest{Name: agentName}))
	require.NoError(t, err)
	require.True(t, adminView.Msg.GetViewerPermissions().GetCanManageAgent())
	require.True(t, adminView.Msg.GetViewerPermissions().GetCanManageChannels())

	// Link a Feishu identity through a one-time code; the list reflects it and
	// turning recognition off removes it.
	linkCode, err := testEnv.Store.CreateExternalLinkCode(ctx, &store.CreateExternalLinkCodeInput{
		WorkspaceID: agent.env.workspaceID,
		PrincipalID: oldOwnerID,
		Provider:    storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
	})
	require.NoError(t, err)
	linked, err := testEnv.Store.ConsumeExternalLinkCode(ctx, &store.ExternalLinkConsumeInput{
		Channel: channelRow,
		Sender:  channelImSender("ou_it_api_owner", "on_it_api_owner"),
		Code:    linkCode.Code,
	})
	require.NoError(t, err)
	require.True(t, linked.LinkedNow)
	require.Equal(t, oldOwnerID, linked.PrincipalID)
	linkedList, err := channels.ListQualityAgentChannels(ctx, withToken(oldOwnerToken,
		&v1pb.ListQualityAgentChannelsRequest{Parent: common.FormatWorkspace(agent.env.workspaceID)}))
	require.NoError(t, err)
	foundLinked := false
	for _, item := range linkedList.Msg.GetQualityAgentChannels() {
		if item.GetName() == channel.GetName() {
			foundLinked = item.GetCallerLinked()
		}
	}
	require.True(t, foundLinked)
	accounts, err := testEnv.Store.ListExternalAccountsByPrincipal(ctx, oldOwnerID)
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	_, err = testEnv.Store.SetExternalAccountRecognition(ctx, &store.SetExternalAccountRecognitionInput{
		PrincipalID: oldOwnerID,
		ResourceID:  accounts[0].ResourceID,
		Enabled:     false,
	})
	require.NoError(t, err)
	unlinkedList, err := channels.ListQualityAgentChannels(ctx, withToken(oldOwnerToken,
		&v1pb.ListQualityAgentChannelsRequest{Parent: common.FormatWorkspace(agent.env.workspaceID)}))
	require.NoError(t, err)
	for _, item := range unlinkedList.Msg.GetQualityAgentChannels() {
		if item.GetName() == channel.GetName() {
			require.False(t, item.GetCallerLinked())
		}
	}

	// Seed a p2p binding and a pending outbound row, then transfer ownership. The
	// old owner loses the agent; the new owner gains it; the old p2p binding and
	// the pending message are revoked as part of the handover.
	ownerConversation, err := testEnv.Store.EnsureOwnerConversation(ctx, agent.env.workspaceID, agent.agent.ID)
	require.NoError(t, err)
	p2p, err := testEnv.Store.EnsureQualityAgentP2PBinding(ctx, &store.EnsureQualityAgentP2PBindingInput{
		ConversationID: ownerConversation.ID,
		ChannelID:      channelID,
		ExternalChatID: "oc_it_api_p2p",
		TenantKey:      "tenant_it",
	})
	require.NoError(t, err)
	conversationValue, bindingValue := ownerConversation.ID, p2p.ID
	_, err = testEnv.Store.EnqueueQualityAgentOutboundMessage(ctx, &store.CreateQualityAgentOutboundMessageInput{
		ConversationID:        &conversationValue,
		ConversationBindingID: &bindingValue,
		ChannelID:             channelID,
		ExternalChatID:        "oc_it_api_p2p",
		Content:               "pending before transfer",
		IdempotencyKey:        fmt.Sprintf("it-transfer-%d", fixtureSequence.Add(1)),
	})
	require.NoError(t, err)
	transferred, err := dataQuality.TransferQualityAgentOwnership(ctx, withToken(oldOwnerToken,
		&v1pb.TransferQualityAgentOwnershipRequest{Name: agentName, Owner: newOwnerName}))
	require.NoError(t, err)
	require.Equal(t, newOwnerName, transferred.Msg.GetOwner())
	require.False(t, transferred.Msg.GetViewerPermissions().GetCanSendOwnerDm(), "the old owner is no longer the owner")
	inbox, err := notifications.ListNotifications(ctx, withToken(newOwnerToken,
		&v1pb.ListNotificationsRequest{Parent: common.FormatWorkspace(agent.env.workspaceID)}))
	require.NoError(t, err)
	var ownershipNotice *v1pb.Notification
	for _, notification := range inbox.Msg.GetNotifications() {
		if notification.GetType() == v1pb.NotificationType_NOTIFICATION_TYPE_QUALITY_AGENT_OWNERSHIP {
			ownershipNotice = notification
		}
	}
	require.NotNil(t, ownershipNotice, "the new owner is notified of the transfer")
	require.Equal(t, agentName, ownershipNotice.GetQualityAgentOwnership().GetAgent())
	require.Equal(t, "Channel API new-owner", ownershipNotice.GetQualityAgentOwnership().GetNewOwnerName())
	_, err = dataQuality.GetQualityAgent(ctx, withToken(oldOwnerToken, &v1pb.GetQualityAgentRequest{Name: agentName}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	newView, err := dataQuality.GetQualityAgent(ctx, withToken(newOwnerToken, &v1pb.GetQualityAgentRequest{Name: agentName}))
	require.NoError(t, err)
	require.True(t, newView.Msg.GetViewerPermissions().GetCanSendOwnerDm())
	require.Equal(t, newOwnerName, newView.Msg.GetOwner())
	editedAfterTransfer, err := dataQuality.UpdateQualityAgent(ctx, withToken(testEnv.AdminToken(), &v1pb.UpdateQualityAgentRequest{
		QualityAgent: &v1pb.QualityAgent{Name: agentName, Description: "edited after transfer"},
		UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"description"}},
	}))
	require.NoError(t, err)
	require.Equal(t, newOwnerName, editedAfterTransfer.Msg.GetOwner(),
		"a configuration edit must not overwrite the new owner")
	active, err := testEnv.Store.GetQualityAgentActiveP2PBinding(ctx, ownerConversation.ID)
	require.NoError(t, err)
	require.Nil(t, active, "the old owner's direct-message binding is revoked")

	// The old UpdateQualityAgent owner mask is refused; the transfer RPC is the
	// only path that moves ownership.
	_, err = dataQuality.UpdateQualityAgent(ctx, withToken(testEnv.AdminToken(), &v1pb.UpdateQualityAgentRequest{
		QualityAgent: &v1pb.QualityAgent{Name: agentName, Owner: oldOwnerName},
		UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"owner"}},
	}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// The new owner can unbind the channel; the admin deletes it.
	unbound, err := channels.UnbindQualityAgentChannel(ctx, withToken(newOwnerToken,
		&v1pb.UnbindQualityAgentChannelRequest{Name: channel.GetName()}))
	require.NoError(t, err)
	require.Empty(t, unbound.Msg.GetAgent())
	_, err = channels.DeleteQualityAgentChannel(ctx, withToken(testEnv.AdminToken(),
		&v1pb.DeleteQualityAgentChannelRequest{Name: channel.GetName()}))
	require.NoError(t, err)
	// The deleted resource is gone.
	_, err = channels.GetQualityAgentChannel(ctx, withToken(testEnv.AdminToken(),
		&v1pb.GetQualityAgentChannelRequest{Name: channel.GetName()}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func channelResourceID(t *testing.T, stores *store.Store, name string) int64 {
	t.Helper()
	message, err := stores.GetQualityAgentChannelByResourceID(context.Background(), channelPathID(name))
	require.NoError(t, err)
	require.NotNil(t, message)
	return message.ID
}

func channelPathID(name string) string {
	if index := strings.LastIndex(name, "/"); index >= 0 {
		return name[index+1:]
	}
	return name
}
