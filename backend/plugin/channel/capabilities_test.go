package channel_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/channeltest"
	"github.com/Ranxy/metaxisdata/backend/plugin/channel/feishu"
)

func TestFeishuCapabilitiesExposeItsFeaturesAndLimits(t *testing.T) {
	t.Parallel()
	adapter := feishu.NewAdapter(feishu.Config{})
	capabilities := adapter.Capabilities()
	require.True(t, capabilities.DirectMessage)
	require.True(t, capabilities.GroupChats)
	require.True(t, capabilities.Threads)
	require.True(t, capabilities.Mentions)
	require.True(t, capabilities.RichText)
	require.True(t, capabilities.Cards)
	require.True(t, capabilities.CardUpdate)
	require.True(t, capabilities.Files)
	require.True(t, capabilities.ChatMetadata)
	require.True(t, capabilities.ChatList)
	require.True(t, capabilities.ExternalChatFlag)
	require.True(t, capabilities.ChatDissolvedFlag)
	require.True(t, capabilities.MembershipEvents)
	require.True(t, capabilities.InboundConnection)
	assert.Equal(t, int64(30<<20), capabilities.MaxUploadBytes, "Feishu's 30 MB upload limit")
	assert.Equal(t, 30<<10, capabilities.MaxTextBytes, "Feishu's 30 KB message body limit")
	assert.Equal(t, 200*time.Millisecond, capabilities.SendInterval, "the 5 QPS per-chat pacing")

	registered, ok := channel.Lookup(channel.ProviderFeishu)
	require.True(t, ok)
	assert.Equal(t, "Feishu", registered.Label)
	assert.Equal(t, capabilities, registered.Capabilities, "the registration baseline must match the adapter")
}

func TestFakeCapabilitiesDefaultToTheUnconstrainedBaselineAndCanBeOverridden(t *testing.T) {
	t.Parallel()
	fake := channeltest.New()
	require.Equal(t, channeltest.DefaultCapabilities(), fake.Capabilities())
	require.True(t, fake.Capabilities().InboundConnection)
	require.Zero(t, fake.Capabilities().MaxUploadBytes)
	require.Zero(t, fake.Capabilities().MaxTextBytes)
	require.Zero(t, fake.Capabilities().SendInterval)

	override := channeltest.DefaultCapabilities()
	override.Threads = false
	override.Cards = false
	override.CardUpdate = false
	override.Files = false
	override.ChatList = false
	override.ExternalChatFlag = false
	override.MembershipEvents = false
	override.InboundConnection = false
	override.MaxUploadBytes = 1 << 20
	override.MaxTextBytes = 4096
	override.SendInterval = time.Second

	fake.WithCapabilities(override)
	require.Equal(t, override, fake.Capabilities())
}

func TestAdaptersShareTheCapabilityShapeAndRequestValidation(t *testing.T) {
	t.Parallel()
	adapters := map[string]channel.Adapter{
		"feishu": feishu.NewAdapter(feishu.Config{}),
		"fake":   channeltest.New(),
	}
	for name, adapter := range adapters {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			capabilities := adapter.Capabilities()
			require.True(t, capabilities.DirectMessage)
			require.True(t, capabilities.GroupChats)
			require.True(t, capabilities.Cards)
			require.True(t, capabilities.InboundConnection)

			_, err := adapter.Send(t.Context(), channel.SendRequest{})
			require.Error(t, err)
			assert.Equal(t, channel.ErrorKindInvalid, channel.ErrorKindOf(err))
			assert.False(t, channel.IsRetryable(err))

			err = adapter.UpdateCard(t.Context(), channel.CardUpdate{})
			require.Error(t, err)
			assert.Equal(t, channel.ErrorKindInvalid, channel.ErrorKindOf(err))
			assert.False(t, channel.IsRetryable(err))
		})
	}
}
