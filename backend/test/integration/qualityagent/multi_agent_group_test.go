//go:build integration

package qualityagent

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/agentim"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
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
	require.NoError(t, testEnv.Store.SetQualityAgentChannelBotIdentity(ctx, agentB.channel.ResourceID, botBOpenID, "IT Group Bot B", "tenant_it"))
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
	for _, channel := range []*store.QualityAgentChannelMessage{agentA.channel, agentB.channel} {
		code, codeErr := testEnv.Store.CreateQualityAgentLinkCode(ctx, agentA.agent.env.workspaceID, channel.ID, memberID)
		require.NoError(t, codeErr)
		_, consumeErr := testEnv.Store.ConsumeQualityAgentLinkCode(ctx, channel.ID, code.Code, openID, "on_it_multi", "tenant_it", "Multi Agent Member")
		require.NoError(t, consumeErr)
	}

	bridge := agentim.NewBridge(testEnv.Store, nil)
	mentionA := feishu.Mention{Key: "@_user_1", OpenID: agentA.channel.BotOpenID, Name: "Agent A", MentionedType: "bot"}
	mentionAll := feishu.Mention{Key: "@_all", OpenID: "all", Name: "All", MentionedType: "all"}
	aEvent := &feishu.Event{
		Kind: feishu.EventMessage,
		Message: &feishu.MessageEvent{
			MessageID:    fmt.Sprintf("om_it_multi_%d_mention_a", sequence),
			ChatID:       agentA.chatID,
			ChatType:     "group",
			MessageType:  "text",
			Text:         "@Agent A hi",
			SenderOpenID: openID,
			SenderType:   "user",
			Mentions:     []feishu.Mention{mentionA},
			MentionedBot: true,
		},
	}
	// Feishu gives each bot the same mention list, but only A's bot matches it.
	bEvent := &feishu.Event{
		Kind: feishu.EventMessage,
		Message: &feishu.MessageEvent{
			MessageID:    fmt.Sprintf("om_it_multi_%d_mention_a", sequence),
			ChatID:       agentA.chatID,
			ChatType:     "group",
			MessageType:  "text",
			Text:         "@Agent A hi",
			SenderOpenID: openID,
			SenderType:   "user",
			Mentions:     []feishu.Mention{mentionA},
			MentionedBot: false,
		},
	}
	outcome, err := bridge.Process(ctx, agentA.channel, aEvent, nil)
	require.NoError(t, err)
	require.False(t, outcome.Ignored, outcome.Reason)
	outcome, err = bridge.Process(ctx, agentB.channel, bEvent, nil)
	require.NoError(t, err)
	_ = outcome
	unreadA, err := testEnv.Store.ListQualityAgentUnreadGroupRooms(ctx, agentA.agent.agent.ID, false, 10)
	require.NoError(t, err)
	require.Len(t, unreadA, 1, "A's room has one relevant mention")
	unreadB, err := testEnv.Store.ListQualityAgentUnreadGroupRooms(ctx, agentB.agent.agent.ID, false, 10)
	require.NoError(t, err)
	require.Empty(t, unreadB, "B's binding on the same chat must not treat A's mention as relevant")

	// @all never counts as a mention of either bot.
	allEvent := &feishu.Event{
		Kind: feishu.EventMessage,
		Message: &feishu.MessageEvent{
			MessageID:    fmt.Sprintf("om_it_multi_%d_all", sequence),
			ChatID:       agentA.chatID,
			ChatType:     "group",
			MessageType:  "text",
			Text:         "@all hi",
			SenderOpenID: openID,
			SenderType:   "user",
			Mentions:     []feishu.Mention{mentionAll},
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
	botEvent := &feishu.Event{
		Kind: feishu.EventMessage,
		Message: &feishu.MessageEvent{
			MessageID:    fmt.Sprintf("om_it_multi_%d_bot", sequence),
			ChatID:       agentA.chatID,
			ChatType:     "group",
			MessageType:  "text",
			Text:         "a message from another bot",
			SenderOpenID: agentB.channel.BotOpenID,
			SenderType:   "bot",
		},
	}
	outcome, err = bridge.Process(ctx, agentB.channel, botEvent, nil)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	require.Contains(t, outcome.Reason, "bot")
}
