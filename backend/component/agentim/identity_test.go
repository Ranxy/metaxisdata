package agentim

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
)

func TestLinkAttemptLimiterBlocksThenExpires(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 22, 4, 0, 0, 0, time.UTC)
	bridge := NewBridge(nil, nil)
	bridge.now = func() time.Time { return now }

	for range linkAttemptLimit {
		require.False(t, bridge.linkAttemptBlocked(11, "ou_1"))
		bridge.recordLinkFailure(11, "ou_1")
	}
	require.True(t, bridge.linkAttemptBlocked(11, "ou_1"))
	require.False(t, bridge.linkAttemptBlocked(11, "ou_2"), "the limit is per sender")
	require.False(t, bridge.linkAttemptBlocked(12, "ou_1"), "the limit is per channel")

	now = now.Add(linkAttemptWindow)
	require.False(t, bridge.linkAttemptBlocked(11, "ou_1"), "the window expires")

	bridge.recordLinkFailure(11, "ou_1")
	require.False(t, bridge.linkAttemptBlocked(11, "ou_1"))
	bridge.clearLinkFailures(11, "ou_1")
	require.False(t, bridge.linkAttemptBlocked(11, "ou_1"))
}

func TestQuoteDisplayNameBoundsAndEscapes(t *testing.T) {
	t.Parallel()

	require.Equal(t, `""`, quoteDisplayName("  "))
	require.Equal(t, `"Ada"`, quoteDisplayName(" Ada "))
	require.Equal(t, `"line\nbreak"`, quoteDisplayName("line\nbreak"))
	require.LessOrEqual(t, len(quoteDisplayName(strings.Repeat("a", maxDisplayNameBytes+100))), maxDisplayNameBytes+4)
}

func TestImProviderLabelCoversEveryProvider(t *testing.T) {
	t.Parallel()

	for provider, want := range map[storepb.ImProvider]string{
		storepb.ImProvider_IM_PROVIDER_UNSPECIFIED: "IM",
		storepb.ImProvider_IM_PROVIDER_FEISHU:      "Feishu",
		storepb.ImProvider_IM_PROVIDER_DINGTALK:    "DingTalk",
		storepb.ImProvider_IM_PROVIDER_WECOM:       "WeCom",
		storepb.ImProvider_IM_PROVIDER_SLACK:       "Slack",
		storepb.ImProvider_IM_PROVIDER_MSTEAMS:     "Microsoft Teams",
		storepb.ImProvider(99):                     "IM",
	} {
		require.Equal(t, want, imProviderLabel(provider))
	}
}

func TestChannelProviderMappingRoundTrips(t *testing.T) {
	t.Parallel()

	provider, ok := StoreChannelProvider(ch.ProviderFeishu)
	require.True(t, ok)
	require.Equal(t, storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU, provider)
	require.Equal(t, ch.ProviderFeishu, ChannelProvider(provider))

	_, ok = StoreChannelProvider("")
	require.False(t, ok)
	_, ok = StoreChannelProvider("not-a-provider")
	require.False(t, ok, "a provider without a stored enum value is rejected")
	require.Empty(t, ChannelProvider(storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED))
}
