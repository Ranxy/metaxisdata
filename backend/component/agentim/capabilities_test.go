package agentim

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/channeltest"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestBridgeIgnoresEventsOutsideAdapterCapabilities(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	channel := &store.QualityAgentChannelMessage{
		ID: 1, AppID: "cli_1", TenantKey: "tenant",
		Provider: storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
	}
	bridge := NewBridge(nil, nil)

	disabled := channeltest.New().WithCapabilities(ch.Capabilities{})
	direct := &ch.Event{
		EventID: "evt_dm", AppID: "cli_1", Issuer: "tenant", Kind: ch.EventMessage,
		Message: &ch.MessageEvent{
			MessageID: "om_1", ChatID: "oc_1", ChatType: ch.ChatTypeDirect, Text: "hello",
			Sender: ch.Sender{ChannelLocalID: "ou_1", Kind: ch.SenderHuman},
		},
	}
	outcome, err := bridge.Process(ctx, channel, direct, disabled)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	require.Equal(t, "the channel provider does not support direct messages", outcome.Reason)

	group := &ch.Event{
		EventID: "evt_group", AppID: "cli_1", Issuer: "tenant", Kind: ch.EventMessage,
		Message: &ch.MessageEvent{
			MessageID: "om_2", ChatID: "oc_2", ChatType: ch.ChatTypeGroup, Text: "hello",
			Sender: ch.Sender{ChannelLocalID: "ou_1", Kind: ch.SenderHuman},
		},
	}
	outcome, err = bridge.Process(ctx, channel, group, disabled)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	require.Equal(t, "the channel provider does not support group chats", outcome.Reason)

	card := &ch.Event{
		EventID: "evt_card", AppID: "cli_1", Issuer: "tenant", Kind: ch.EventCardAction,
		Card: &ch.CardAction{Operator: ch.Sender{ChannelLocalID: "ou_1", Kind: ch.SenderHuman}},
	}
	outcome, err = bridge.Process(ctx, channel, card, disabled)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	require.Equal(t, "the channel provider does not support cards", outcome.Reason)

	membership := &ch.Event{
		EventID: "evt_member", AppID: "cli_1", Issuer: "tenant", Kind: ch.EventChatLifecycle,
		Chat: &ch.ChatLifecycle{Kind: ch.ChatLifecycleUserAdded, ChatID: "oc_2"},
	}
	outcome, err = bridge.Process(ctx, channel, membership, disabled)
	require.NoError(t, err)
	require.True(t, outcome.Ignored)
	require.Equal(t, "the channel provider does not deliver membership events", outcome.Reason)
}

func TestReconcileSkipsProvidersWithoutChatList(t *testing.T) {
	t.Parallel()

	reconciler := NewReconciler(nil)
	channel := &store.QualityAgentChannelMessage{
		ID: 1, AgentID: 9,
		Status: storepb.QualityAgentChannelStatus_QUALITY_AGENT_CHANNEL_STATUS_ENABLED,
	}
	adapter := channeltest.New().WithCapabilities(ch.Capabilities{ChatList: false})
	require.NoError(t, reconciler.ReconcileChannel(context.Background(), channel, adapter))
}

func TestOutboxCardFallbackAndThreadGating(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	adapter := channeltest.New().WithCapabilities(ch.Capabilities{
		DirectMessage: true, GroupChats: true, RichText: true,
	})
	worker := &OutboxWorker{}
	card := `{"Title":"Action approval","Tone":"info","Lines":["Please review"],"Link":{"Text":"Open in metaxisdata","URL":"https://example.com/a"},"Buttons":[{"Label":"Approve","Style":"primary","Payload":{"kind":"approval"}}]}`
	message := &store.QualityAgentOutboundMessage{
		ChannelID: 1, ExternalChatID: "oc_1", ReplyToExternalID: "om_target", ReplyInThread: true,
		Kind: storepb.QualityAgentOutboundKind_QUALITY_AGENT_OUTBOUND_KIND_CARD, UUID: "uuid-1",
	}
	_, err := worker.sendWithTarget(ctx, adapter, message, card, "om_target", true)
	require.NoError(t, err)
	sends := adapter.Sends()
	require.Len(t, sends, 1)
	require.Nil(t, sends[0].Card, "a provider without cards gets the text fallback")
	require.False(t, sends[0].InThread, "a provider without threads gets a top-level reply")
	require.Contains(t, sends[0].Text, "Action approval")
	require.Contains(t, sends[0].Text, "Open in metaxisdata")
}

func TestOutboxRejectsFilesOnProvidersWithoutFiles(t *testing.T) {
	t.Parallel()

	adapter := channeltest.New().WithCapabilities(ch.Capabilities{ChatList: true, Files: false})
	worker := &OutboxWorker{}
	_, err := worker.sendFile(context.Background(), adapter,
		&store.QualityAgentOutboundMessage{ExternalChatID: "oc_1", UUID: "uuid-1"},
		&outboundFile{name: "a.txt", data: []byte("x")}, "", false)
	require.Error(t, err)
	require.Equal(t, ch.ErrorKindPermanent, ch.ErrorKindOf(err))
}
