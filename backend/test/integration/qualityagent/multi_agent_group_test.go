//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// Two agents' bots share one group chat. A mention of bot A must never wake or
// store a relevant message in agent B; @all mentions neither bot, and another
// bot's message is ignored.
func TestQualityAgentMultiAgentSameGroupIsolatesMentions(t *testing.T) {
	ctx := context.Background()
	agentA := newGroupFixture(t)
	agentB := newGroupFixture(t)
	sequence := fixtureSequence.Add(1)
	botBOpenID := fmt.Sprintf("ou_it_group_bot_b_%d", sequence)
	require.NoError(t, testEnv.Store.SetQualityAgentChannelBotIdentity(ctx, agentB.channel.ResourceID, botBOpenID, "IT Group Bot B"))
	channelB, err := testEnv.Store.GetQualityAgentChannelByResourceID(ctx, agentB.channel.ResourceID)
	require.NoError(t, err)
	agentB.channel = channelB

	// Both bots are in agent A's chat: a second binding for B's channel on A's chat.
	bOwnerID := int32(agentB.owner.ID)
	second, _, err := testEnv.Store.CreateQualityAgentGroupBinding(ctx, &store.CreateQualityAgentGroupBindingInput{
		WorkspaceID:       agentB.agent.env.workspaceID,
		AgentID:           agentB.agent.agent.ID,
		ChannelID:         agentB.channel.ID,
		ExternalChatID:    agentA.chatID,
		ExternalChatMode:  "group",
		ExternalTenantKey: "tenant_it",
		Title:             "Shared group",
		AddedByExternalID: agentB.ownerOpenID,
		AutoApprove:       true,
		ApprovedBy:        &bOwnerID,
	})
	require.NoError(t, err)
	mentionOnly := storepb.QualityAgentConversationWakePolicy_QUALITY_AGENT_CONVERSATION_WAKE_POLICY_MENTION_ONLY
	relevantOnly := storepb.QualityAgentConversationStoragePolicy_QUALITY_AGENT_CONVERSATION_STORAGE_POLICY_RELEVANT_ONLY
	_, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentB.agent.agent.ID, second.ResourceID, &store.UpdateQualityAgentGroupBindingInput{
		WakePolicy:    &mentionOnly,
		StoragePolicy: &relevantOnly,
	})
	require.NoError(t, err)
	_, err = testEnv.Store.UpdateQualityAgentGroupBinding(ctx, agentA.agent.agent.ID, agentA.binding.ResourceID, &store.UpdateQualityAgentGroupBindingInput{
		WakePolicy: &mentionOnly,
	})
	require.NoError(t, err)

	member := newIntegrationMember(t, "multi-agent-member", "Multi Agent Member")
	memberID := int32(member.ID)
	openID := fmt.Sprintf("ou_it_multi_member_%d", sequence)
	unionID := fmt.Sprintf("on_it_multi_member_%d", sequence)
	// Link the member once on agent A's channel; agent B's channel of the same
	// issuer must recognize the stable account without a second link (D1).
	linkChannelAccount(t, agentA.channel, memberID, openID, unionID)

	bridge := agentim.NewBridge(testEnv.Store, nil)
	mentionA := ch.Mention{Key: "@_user_1", User: channelSender(agentA.channel.BotOpenID, ""), Name: "Agent A", MentionedType: "bot"}
	mentionAll := ch.Mention{Key: "@_all", User: channelSender("all", ""), Name: "All", MentionedType: "all"}
	aEvent := &ch.Event{
		Kind:   ch.EventMessage,
		Issuer: imChannelIssuer,
		Message: &ch.MessageEvent{
			MessageID:    fmt.Sprintf("om_it_multi_%d_mention_a", sequence),
			ChatID:       agentA.chatID,
			ChatType:     ch.ChatTypeGroup,
			MessageType:  "text",
			Text:         "@Agent A hi",
			Sender:       channelSender(openID, unionID),
			Mentions:     []ch.Mention{mentionA},
			MentionedBot: true,
		},
	}
	// Feishu gives each bot the same mention list, but only A's bot matches it.
	bEvent := &ch.Event{
		Kind:   ch.EventMessage,
		Issuer: imChannelIssuer,
		Message: &ch.MessageEvent{
			MessageID:    fmt.Sprintf("om_it_multi_%d_mention_a", sequence),
			ChatID:       agentA.chatID,
			ChatType:     ch.ChatTypeGroup,
			MessageType:  "text",
			Text:         "@Agent A hi",
			Sender:       channelSender(openID, unionID),
			Mentions:     []ch.Mention{mentionA},
			MentionedBot: false,
		},
	}
	outcome, err := bridge.Process(ctx, agentA.channel, aEvent, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, outcome.Reason)
	outcome, err = bridge.Process(ctx, agentB.channel, bEvent, nil)
	require.NoError(t, err)
	_ = outcome
	links, err := testEnv.Store.ListExternalChannelLinksByPrincipal(ctx, memberID)
	require.NoError(t, err)
	require.Contains(t, links, agentA.channel.ID)
	require.Contains(t, links, agentB.channel.ID, "a STABLE account linked on A is recognized on B")
	unreadA, err := testEnv.Store.ListQualityAgentUnreadGroupRooms(ctx, agentA.agent.agent.ID, false, 10)
	require.NoError(t, err)
	require.Len(t, unreadA, 1, "A's room has one relevant mention")
	unreadB, err := testEnv.Store.ListQualityAgentUnreadGroupRooms(ctx, agentB.agent.agent.ID, false, 10)
	require.NoError(t, err)
	require.Empty(t, unreadB, "B's binding on the same chat must not treat A's mention as relevant")

	// @all never counts as a mention of either bot.
	allEvent := &ch.Event{
		Kind:   ch.EventMessage,
		Issuer: imChannelIssuer,
		Message: &ch.MessageEvent{
			MessageID:   fmt.Sprintf("om_it_multi_%d_all", sequence),
			ChatID:      agentA.chatID,
			ChatType:    ch.ChatTypeGroup,
			MessageType: "text",
			Text:        "@all hi",
			Sender:      channelSender(openID, unionID),
			Mentions:    []ch.Mention{mentionAll},
		},
	}
	outcome, err = bridge.Process(ctx, agentB.channel, allEvent, nil)
	require.NoError(t, err)
	_ = outcome
	unreadA, err = testEnv.Store.ListQualityAgentUnreadGroupRooms(ctx, agentA.agent.agent.ID, false, 10)
	require.NoError(t, err)
	require.Len(t, unreadA, 1, "@all does not add a relevant message to A")
	unreadB, err = testEnv.Store.ListQualityAgentUnreadGroupRooms(ctx, agentB.agent.agent.ID, false, 10)
	require.NoError(t, err)
	require.Empty(t, unreadB)

	// Another bot's message is ignored, not stored as work.
	botEvent := &ch.Event{
		Kind:   ch.EventMessage,
		Issuer: imChannelIssuer,
		Message: &ch.MessageEvent{
			MessageID:   fmt.Sprintf("om_it_multi_%d_bot", sequence),
			ChatID:      agentA.chatID,
			ChatType:    ch.ChatTypeGroup,
			MessageType: "text",
			Text:        "a message from another bot",
			Sender: ch.Sender{
				Key:            ch.IdentityKey{Provider: ch.ProviderFeishu, Issuer: imChannelIssuer},
				ChannelLocalID: agentB.channel.BotOpenID,
				Kind:           ch.SenderBot,
			},
		},
	}
	outcome, err = bridge.Process(ctx, agentB.channel, botEvent, nil)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	require.Contains(t, outcome.Reason, "bot")
}

// An owner linked on Agent A's channel is recognized as the owner on Agent B's
// channel of the same issuer (D1): adding B's bot to a group auto-approves the
// binding even though B's channel never had an owner alias before.
func TestQualityAgentCrossAgentOwnerAutoApprove(t *testing.T) {
	ctx := context.Background()
	ownerFixture := newGroupFixture(t)
	ownerID := int32(ownerFixture.owner.ID)
	channelB := newAgentChannelForOwner(t, ownerID, "autoapprove")
	chatID := fmt.Sprintf("oc_it_d1_auto_%d", fixtureSequence.Add(1))
	api := newFakeGroupChatAPI(ch.ChatInfo{
		ChatID: chatID,
		Name:   "D1 auto approve",
		Mode:   "group",
		Owner:  channelSender("ou_it_unrelated_chat_owner", ""),
	})
	bridge := agentim.NewBridge(testEnv.Store, nil)
	event := groupLifecycleEvent(fmt.Sprintf("evt_d1_auto_%d", fixtureSequence.Add(1)),
		ch.ChatLifecycleBotAdded, chatID, ownerFixture.ownerOpenID,
		&ch.ChatLifecycle{Operator: channelSender(ownerFixture.ownerOpenID, ownerFixture.ownerUnionID)})
	outcome, err := bridge.Process(ctx, channelB, event, api)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, "bot added was ignored: %s", outcome.Reason)
	binding, err := testEnv.Store.GetQualityAgentGroupBindingByChat(ctx, channelB.ID, chatID)
	require.NoError(t, err)
	require.NotNil(t, binding)
	require.Equal(t, storepb.QualityAgentConversationBindingStatus_QUALITY_AGENT_CONVERSATION_BINDING_STATUS_ACTIVE, binding.Status)
	require.NotNil(t, binding.ApprovedBy)
	require.Equal(t, ownerID, *binding.ApprovedBy)
	links, err := testEnv.Store.ListExternalChannelLinksByPrincipal(ctx, ownerID)
	require.NoError(t, err)
	require.Contains(t, links, channelB.ID, "the operator's account is observed on B")
}
