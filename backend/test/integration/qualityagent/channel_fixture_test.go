//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	"github.com/Ranxy/metaxisdata/backend/component/imidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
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
	ownerUnionID string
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

// imChannelIssuer is the tenant every test channel freezes as its issuer.
const imChannelIssuer = "tenant_it"

// channelImSender builds the identity facts the channel bridge sees for one
// Feishu sender.
func channelImSender(openID, unionID string) imidentity.Sender {
	return imidentity.Sender{
		Key: imidentity.IdentityKey{
			Provider: storepb.ImProvider_IM_PROVIDER_FEISHU,
			Issuer:   imChannelIssuer,
			Subject:  unionID,
		},
		AliasKind: imidentity.AliasKindOpenID,
		Alias:     openID,
	}
}

// channelSender builds the neutral inbound sender facts for one test account.
func channelSender(openID, unionID string) ch.Sender {
	return ch.Sender{
		Key:            ch.IdentityKey{Provider: ch.ProviderFeishu, Issuer: imChannelIssuer, Subject: unionID},
		ChannelLocalID: openID,
		Kind:           ch.SenderHuman,
	}
}

// channelCardAction builds one neutral card button callback.
func channelCardAction(operatorOpenID, operatorUnionID, chatID, messageID string, value map[string]any) *ch.CardAction {
	return &ch.CardAction{
		Operator:    channelSender(operatorOpenID, operatorUnionID),
		ChatID:      chatID,
		MessageID:   messageID,
		ActionValue: value,
	}
}

// outboundAdapterFactory returns a factory yielding the test adapter for every
// channel; tests inject it instead of opening a real provider adapter.
func outboundAdapterFactory(adapter ch.Adapter) agentim.AdapterFactory {
	return func(ch.Provider, ch.Credentials) (ch.Adapter, error) { return adapter, nil }
}

// ensureChannelIssuer freezes the channel issuer and returns the refreshed row
// so callers that resolve identities through the bridge see the captured tenant.
func ensureChannelIssuer(t *testing.T, channel *store.QualityAgentChannelMessage) *store.QualityAgentChannelMessage {
	t.Helper()
	ctx := context.Background()
	_, err := testEnv.Store.EnsureQualityAgentChannelIssuer(ctx, channel.ID, imChannelIssuer)
	require.NoError(t, err)
	refreshed, err := testEnv.Store.GetQualityAgentChannelByID(ctx, channel.ID)
	require.NoError(t, err)
	require.NotNil(t, refreshed)
	return refreshed
}

// linkChannelAccount creates a channel-narrowed code and consumes it as one
// sender, the new account/alias path fixtures use for an already-linked owner
// or member.
func linkChannelAccount(t *testing.T, channel *store.QualityAgentChannelMessage, principalID int32, openID, unionID string) *store.ImLinkConsumeResult {
	t.Helper()
	ctx := context.Background()
	targetChannelID := channel.ID
	code, err := testEnv.Store.CreateImLinkCode(ctx, &store.CreateImLinkCodeInput{
		WorkspaceID:     channel.WorkspaceID,
		PrincipalID:     principalID,
		Provider:        storepb.ImProvider_IM_PROVIDER_FEISHU,
		TargetChannelID: &targetChannelID,
		TargetIssuer:    imChannelIssuer,
	})
	require.NoError(t, err)
	linked, err := testEnv.Store.ConsumeImLinkCode(ctx, &store.ImLinkConsumeInput{
		Channel: channel,
		Sender:  channelImSender(openID, unionID),
		Code:    code.Code,
	})
	require.NoError(t, err)
	require.Equal(t, store.ImLinkConsumeLinked, linked.Outcome)
	require.True(t, linked.LinkedNow)
	return linked
}

// newAgentChannelForOwner creates a second bound, enabled channel for a fresh
// agent owned by ownerID, with the issuer captured and no owner alias yet. Tests
// use it for cross-agent (D1) recognition: an account linked on one channel is
// observed on another channel of the same issuer.
func newAgentChannelForOwner(t *testing.T, ownerID int32, label string) *store.QualityAgentChannelMessage {
	t.Helper()
	ctx := context.Background()
	agent := newDraftAgent(t)
	agent.agent.OwnerPrincipalID = &ownerID
	updated, err := testEnv.Store.UpdateQualityAgentConfig(ctx, agent.agent)
	require.NoError(t, err)
	agent.agent = updated
	sequence := fixtureSequence.Add(1)
	channel, err := testEnv.Store.CreateQualityAgentChannel(ctx, &store.CreateQualityAgentChannelInput{
		WorkspaceID: agent.env.workspaceID,
		Provider:    storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
		DisplayName: fmt.Sprintf("Integration D1 %s %d", label, sequence),
		AppID:       fmt.Sprintf("cli_it_d1_%s_%d", label, sequence),
		AppSecret:   "it-d1-secret",
		Status:      storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED,
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = testEnv.Store.DeleteQualityAgentChannel(context.Background(), channel.ResourceID)
	})
	require.NoError(t, testEnv.Store.SetQualityAgentChannelBotIdentity(ctx, channel.ResourceID,
		fmt.Sprintf("ou_it_d1_bot_%s_%d", label, sequence), "IT D1 Bot "+label))
	require.NoError(t, testEnv.Store.BindQualityAgentChannel(ctx, channel.ID, agent.agent.ID, &ownerID))
	channel = ensureChannelIssuer(t, channel)
	require.Equal(t, agent.agent.ID, channel.AgentID)
	return channel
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
	require.NoError(t, testEnv.Store.SetQualityAgentChannelBotIdentity(ctx, channel.ResourceID, "ou_it_bot", "IT Bot"))
	require.NoError(t, testEnv.Store.BindQualityAgentChannel(ctx, channel.ID, agent.agent.ID, &ownerID))
	channel = ensureChannelIssuer(t, channel)
	require.Equal(t, agent.agent.ID, channel.AgentID)

	openID := fmt.Sprintf("ou_it_owner_%d", sequence)
	ownerUnionID := fmt.Sprintf("on_it_owner_%d", sequence)
	linkChannelAccount(t, channel, ownerID, openID, ownerUnionID)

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
		ownerUnionID: ownerUnionID,
	}
}
