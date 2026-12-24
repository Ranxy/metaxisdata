package externalidentity

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func TestEffectiveIssuerPrefersTheEventAndFallsBackToTheChannel(t *testing.T) {
	t.Parallel()

	channel := Channel{Issuer: "tenant"}
	require.Equal(t, "tenant", EffectiveIssuer(channel, Sender{}))
	require.Equal(t, "event", EffectiveIssuer(channel, Sender{Issuer: "event"}))
	require.Empty(t, EffectiveIssuer(Channel{}, Sender{Issuer: "  "}))
}

func TestSupportedProviderNamesOnlyImplementedProviders(t *testing.T) {
	t.Parallel()

	require.True(t, SupportedProvider(storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU))
	require.True(t, SupportedProvider(storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP))
	require.False(t, SupportedProvider(storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED))
	require.False(t, SupportedProvider(storepb.ExternalProvider(99)))
}

func TestProviderFromChannelMapsOnlyFeishuChannels(t *testing.T) {
	t.Parallel()

	require.Equal(t, storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
		ProviderFromChannel(storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU))
	require.Equal(t, storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED,
		ProviderFromChannel(storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED))
	require.Equal(t, storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED,
		ProviderFromChannel(storepb.QualityAgentChannelProvider(99)))
}

func TestDecideTruthTable(t *testing.T) {
	t.Parallel()

	channel := Channel{
		Provider: storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
		AppID:    "cli_1",
		Issuer:   "tenant",
	}
	sender := Sender{
		Provider:  storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
		Issuer:    "tenant",
		Subject:   "on_1",
		AliasKind: AliasKindOpenID,
		Alias:     "ou_1",
	}
	account := func(id int64, principal int32, issuer string) *Account {
		return &Account{
			ID:                 id,
			PrincipalID:        principal,
			Issuer:             issuer,
			AccountActive:      true,
			RecognitionEnabled: true,
			PrincipalActive:    true,
			PrincipalName:      "Ada",
		}
	}

	tests := []struct {
		name            string
		facts           Facts
		wantStatus      Status
		wantAction      Action
		wantReason      string
		wantAccountID   int64
		wantAliasID     int64
		wantStableID    int64
		wantDisplayName string
	}{
		{
			name:       "a bot is never resolved",
			facts:      Facts{Channel: channel, Sender: Sender{Provider: channel.Provider, Issuer: "tenant", Alias: "ou_1", IsBot: true}},
			wantStatus: StatusUnlinked,
		},
		{
			name:       "an empty alias is never resolved",
			facts:      Facts{Channel: channel, Sender: Sender{Provider: channel.Provider, Issuer: "tenant", Subject: "on_1", Alias: "  "}},
			wantStatus: StatusUnlinked,
		},
		{
			name: "a sender provider mismatch fails closed",
			facts: Facts{
				Channel: channel,
				Sender:  Sender{Provider: storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP, Issuer: "tenant", Alias: "ou_1"},
			},
			wantStatus: StatusConflict,
			wantReason: ReasonProviderMismatch,
		},
		{
			name: "a sender issuer mismatch fails closed",
			facts: Facts{
				Channel: channel,
				Sender:  Sender{Provider: channel.Provider, Issuer: "other", Alias: "ou_1"},
			},
			wantStatus: StatusConflict,
			wantReason: ReasonIssuerMismatch,
		},
		{
			name:       "no alias and no stable key is unlinked",
			facts:      Facts{Channel: channel, Sender: sender},
			wantStatus: StatusUnlinked,
		},
		{
			name:            "an alias-only active account resolves",
			facts:           Facts{Channel: channel, Sender: sender, Alias: account(1, 10, "tenant")},
			wantStatus:      StatusLinked,
			wantAccountID:   1,
			wantAliasID:     1,
			wantDisplayName: "Ada",
		},
		{
			name: "a recognition-disabled alias is treated as absent",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Alias: &Account{
					ID: 1, PrincipalID: 10, Issuer: "tenant",
					AccountActive: true, RecognitionEnabled: false, PrincipalActive: true,
				},
			},
			wantStatus: StatusUnlinked,
		},
		{
			name: "a revoked alias account is treated as absent",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Alias: &Account{
					ID: 1, PrincipalID: 10, Issuer: "tenant",
					AccountActive: false, RecognitionEnabled: true, PrincipalActive: true,
				},
			},
			wantStatus: StatusUnlinked,
		},
		{
			name: "an alias with a mismatched issuer fails closed",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Alias:   account(3, 10, "other"),
			},
			wantStatus:   StatusConflict,
			wantReason:   ReasonAliasIssuerMismatch,
			wantAliasID:  3,
			wantStableID: 0,
		},
		{
			name: "an alias without an event or channel issuer fails closed",
			facts: Facts{
				Channel: Channel{Provider: channel.Provider},
				Sender:  Sender{Provider: channel.Provider, Alias: "ou_1"},
				Alias:   account(3, 10, "tenant"),
			},
			wantStatus:  StatusConflict,
			wantReason:  ReasonAliasIssuerMismatch,
			wantAliasID: 3,
		},
		{
			name: "an alias naming a deleted principal is inactive",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Alias: &Account{
					ID: 4, PrincipalID: 12, Issuer: "tenant",
					AccountActive: true, RecognitionEnabled: true, PrincipalActive: false,
				},
			},
			wantStatus:    StatusInactive,
			wantAccountID: 4,
			wantAliasID:   4,
		},
		{
			name: "an alias naming a deleted principal with another stable user fails closed",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Alias: &Account{
					ID: 4, PrincipalID: 12, Issuer: "tenant",
					AccountActive: true, RecognitionEnabled: true, PrincipalActive: false,
				},
				Stable: account(1, 11, "tenant"),
			},
			wantStatus:   StatusConflict,
			wantReason:   ReasonAliasStableMismatch,
			wantAliasID:  4,
			wantStableID: 1,
		},
		{
			name: "a stable-only active account creates an observed alias",
			facts: Facts{
				Channel: channel,
				Sender:  Sender{Provider: channel.Provider, Issuer: "tenant", Subject: "on_1", AliasKind: AliasKindOpenID, Alias: "ou_2"},
				Stable:  account(1, 10, "tenant"),
			},
			wantStatus:      StatusLinked,
			wantAction:      ActionCreateAlias,
			wantAccountID:   1,
			wantStableID:    1,
			wantDisplayName: "Ada",
		},
		{
			name: "a stable-only sender without a channel alias resolves by its stable key",
			facts: Facts{
				Channel: channel,
				Sender:  Sender{Provider: channel.Provider, Issuer: "tenant", Subject: "on_1", AliasKind: AliasKindOpenID},
				Stable:  account(1, 10, "tenant"),
			},
			wantStatus:      StatusLinked,
			wantAction:      ActionCreateAlias,
			wantAccountID:   1,
			wantStableID:    1,
			wantDisplayName: "Ada",
		},
		{
			name: "a stable-only account whose principal is deleted is inactive",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Stable: &Account{
					ID: 5, PrincipalID: 12, Issuer: "tenant",
					AccountActive: true, RecognitionEnabled: true, PrincipalActive: false,
				},
			},
			wantStatus:    StatusInactive,
			wantAccountID: 5,
			wantStableID:  5,
		},
		{
			name: "a recognition-disabled stable account is treated as absent",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Stable: &Account{
					ID: 5, PrincipalID: 10, Issuer: "tenant",
					AccountActive: true, RecognitionEnabled: false, PrincipalActive: true,
				},
			},
			wantStatus: StatusUnlinked,
		},
		{
			name: "a stable account with another issuer is treated as absent",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Stable:  account(5, 10, "other"),
			},
			wantStatus: StatusUnlinked,
		},
		{
			name: "a stable-only account does not add a second alias for one principal in one channel",
			facts: Facts{
				Channel:                channel,
				Sender:                 Sender{Provider: channel.Provider, Issuer: "tenant", Subject: "on_1", AliasKind: AliasKindOpenID, Alias: "ou_2"},
				Stable:                 account(1, 10, "tenant"),
				PrincipalHasOtherAlias: true,
			},
			wantStatus:   StatusConflict,
			wantReason:   ReasonPrincipalAliasConflict,
			wantStableID: 1,
		},
		{
			name: "an alias and stable key naming the same account resolve",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Alias:   account(1, 10, "tenant"),
				Stable:  account(1, 10, "tenant"),
			},
			wantStatus:      StatusLinked,
			wantAccountID:   1,
			wantAliasID:     1,
			wantStableID:    1,
			wantDisplayName: "Ada",
		},
		{
			name: "an alias and stable key naming different principals fail closed",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Alias:   account(2, 10, "tenant"),
				Stable:  account(1, 11, "tenant"),
			},
			wantStatus:   StatusConflict,
			wantReason:   ReasonAliasStableMismatch,
			wantAliasID:  2,
			wantStableID: 1,
		},
		{
			name: "two stable accounts of one principal fail closed",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Alias:   account(9, 10, "tenant"),
				Stable:  account(1, 10, "tenant"),
			},
			wantStatus:   StatusConflict,
			wantReason:   ReasonAliasStableMismatch,
			wantAliasID:  9,
			wantStableID: 1,
		},
		{
			name: "a stable-only account uses the channel issuer when the event omits it",
			facts: Facts{
				Channel: Channel{Provider: channel.Provider, Issuer: "tenant"},
				Sender:  Sender{Provider: channel.Provider, Subject: "on_1", Alias: "ou_2"},
				Stable:  account(1, 10, "tenant"),
			},
			wantStatus:      StatusLinked,
			wantAction:      ActionCreateAlias,
			wantAccountID:   1,
			wantStableID:    1,
			wantDisplayName: "Ada",
		},
		{
			name: "an alias account display name is used when the principal name is empty",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Alias: &Account{
					ID: 6, PrincipalID: 10, Issuer: "tenant", DisplayName: "Feishu name",
					AccountActive: true, RecognitionEnabled: true, PrincipalActive: true,
				},
			},
			wantStatus:      StatusLinked,
			wantAccountID:   6,
			wantAliasID:     6,
			wantDisplayName: "Feishu name",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got := Decide(test.facts)
			require.Equal(t, test.wantStatus, got.Status)
			require.Equal(t, test.wantAction, got.Action)
			require.Equal(t, test.wantReason, got.Reason)
			require.Equal(t, test.wantAccountID, got.AccountID)
			require.Equal(t, test.wantAliasID, got.AliasAccountID)
			require.Equal(t, test.wantStableID, got.StableAccountID)
			require.Equal(t, test.wantDisplayName, got.DisplayName)
		})
	}
}

func TestStatusStringNamesEveryStatus(t *testing.T) {
	t.Parallel()

	require.Equal(t, "unlinked", StatusUnlinked.String())
	require.Equal(t, "linked", StatusLinked.String())
	require.Equal(t, "inactive", StatusInactive.String())
	require.Equal(t, "conflict", StatusConflict.String())
	require.Equal(t, "unknown", Status(99).String())
}
