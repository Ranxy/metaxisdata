package agentim

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/externalidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	ch "github.com/Ranxy/metaxisdata/backend/plugin/channel"
	"github.com/Ranxy/metaxisdata/backend/store"
)

func TestQuoteDisplayNameBoundsAndEscapes(t *testing.T) {
	t.Parallel()

	require.Equal(t, `""`, quoteDisplayName("  "))
	require.Equal(t, `"Ada"`, quoteDisplayName(" Ada "))
	require.Equal(t, `"line\nbreak"`, quoteDisplayName("line\nbreak"))
	require.LessOrEqual(t, len(quoteDisplayName(strings.Repeat("a", maxDisplayNameBytes+100))), maxDisplayNameBytes+4)
}

func TestImProviderLabelCoversEveryProvider(t *testing.T) {
	t.Parallel()

	for provider, want := range map[storepb.ExternalProvider]string{
		storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED: "external",
		storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU:      "Feishu",
		storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP:         "identity provider",
		storepb.ExternalProvider(99):                           "external",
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

func TestImSenderForMessageMapsTheChannelProvider(t *testing.T) {
	t.Parallel()

	channel := &store.QualityAgentChannelMessage{
		Provider: storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU,
	}
	message := &ch.MessageEvent{
		Sender: ch.Sender{
			Key:            ch.IdentityKey{Subject: " on_1 "},
			ChannelLocalID: " ou_1 ",
		},
	}
	sender := imSenderForMessage(channel, message, " tenant_it ")
	require.Equal(t, storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU, sender.Provider)
	require.Equal(t, "tenant_it", sender.Issuer)
	require.Equal(t, "on_1", sender.Subject)
	require.Equal(t, externalidentity.AliasKindOpenID, sender.AliasKind)
	require.Equal(t, "ou_1", sender.Alias)

	anonymous := imSenderForOpenID(&store.QualityAgentChannelMessage{
		Provider: storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED,
	}, "ou_2", "", "")
	require.Equal(t, storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED, anonymous.Provider)
	require.Empty(t, anonymous.Subject)
	require.Empty(t, anonymous.Issuer)
}
