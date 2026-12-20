//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// channelFixture is a bound agent with a linked owner and an active p2p
// binding: everything the owner DM bridge and outbox need.
type channelFixture struct {
	agent        *draftAgent
	owner        *store.UserMessage
	channel      *store.QualityAgentChannelMessage
	conversation *store.QualityAgentConversationMessage
	openID       string
}

func newIntegrationMember(t *testing.T, label, name string) *store.UserMessage {
	t.Helper()
	ctx := context.Background()
	email := fmt.Sprintf("itqa-%s-%d@example.com", label, fixtureSequence.Add(1))
	user, err := testEnv.Store.CreateUser(ctx, &store.UserMessage{
		Email:        email,
		Name:         name,
		Type:         storepb.PrincipalType_END_USER,
		PasswordHash: "integration-password",
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = testEnv.Store.GetDB().ExecContext(context.Background(),
			`UPDATE principal SET deleted = TRUE WHERE id = $1`, user.ID)
	})
	return user
}

func newChannelFixture(t *testing.T) *channelFixture {
	t.Helper()
	ctx := context.Background()
	agent := newDraftAgent(t)
	owner := newIntegrationMember(t, "channel-owner", "Channel Owner")
	ownerID := int32(owner.ID)
	agent.agent.OwnerPrincipalID = &ownerID
	updated, err := testEnv.Store.UpdateQualityAgentConfig(ctx, agent.agent)
	require.NoError(t, err)
	agent.agent = updated

	sequence := fixtureSequence.Add(1)
	channel, err := testEnv.Store.CreateQualityAgentChannel(ctx, &store.CreateQualityAgentChannelInput{
		WorkspaceID: agent.env.workspaceID,
		Provider:    storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		DisplayName: fmt.Sprintf("Integration Feishu %d", sequence),
		AppID:       fmt.Sprintf("cli_it_channel_%d", sequence),
		AppSecret:   "it-channel-secret",
		Status:      storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = testEnv.Store.DeleteQualityAgentChannel(context.Background(), channel.ResourceID)
	})
	require.NoError(t, testEnv.Store.SetQualityAgentChannelBotIdentity(ctx, channel.ResourceID, "ou_it_bot", "IT Bot", "tenant_it"))
	require.NoError(t, testEnv.Store.BindQualityAgentChannel(ctx, channel.ID, agent.agent.ID, &ownerID))
	channel, err = testEnv.Store.GetQualityAgentChannelByResourceID(ctx, channel.ResourceID)
	require.NoError(t, err)
	require.Equal(t, agent.agent.ID, channel.AgentID)

	openID := fmt.Sprintf("ou_it_owner_%d", sequence)
	linkCode, err := testEnv.Store.CreateQualityAgentLinkCode(ctx, agent.env.workspaceID, channel.ID, ownerID)
	require.NoError(t, err)
	_, err = testEnv.Store.ConsumeQualityAgentLinkCode(ctx, channel.ID, linkCode.Code, openID, "on_it_owner", "tenant_it", "")
	require.NoError(t, err)

	conversation, err := testEnv.Store.EnsureOwnerConversation(ctx, agent.env.workspaceID, agent.agent.ID)
	require.NoError(t, err)
	_, err = testEnv.Store.EnsureQualityAgentP2PBinding(ctx, &store.EnsureQualityAgentP2PBindingInput{
		ConversationID: conversation.ID,
		ChannelID:      channel.ID,
		ExternalChatID: fmt.Sprintf("oc_it_p2p_%d", sequence),
		TenantKey:      "tenant_it",
	})
	require.NoError(t, err)
	return &channelFixture{
		agent:        agent,
		owner:        owner,
		channel:      channel,
		conversation: conversation,
		openID:       openID,
	}
}
