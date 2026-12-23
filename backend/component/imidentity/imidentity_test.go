package imidentity

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func TestFallbackIssuerIsAppScopedAndRequiresAnApp(t *testing.T) {
	t.Parallel()

	require.Equal(t, "tenant/app:cli_1", FallbackIssuer("tenant", "cli_1"))
	require.Equal(t, "app:cli_1", FallbackIssuer("", "cli_1"))
	require.Empty(t, FallbackIssuer("tenant", ""))
	require.Empty(t, FallbackIssuer("", ""))
}

func TestAccountKeyUsesStableKeysOnlyWithATrustedIssuer(t *testing.T) {
	t.Parallel()

	issuer, kind, key := AccountKey("tenant", "app", "on_1", "ou_1")
	require.Equal(t, "tenant", issuer)
	require.Equal(t, storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE, kind)
	require.Equal(t, "on_1", key)

	issuer, kind, key = AccountKey("", "app", "on_1", "ou_1")
	require.Equal(t, "app:app", issuer)
	require.Equal(t, storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_OPEN_ID_FALLBACK, kind)
	require.Equal(t, "ou_1", key)

	issuer, kind, key = AccountKey("tenant", "app", "", "ou_1")
	require.Equal(t, "tenant/app:app", issuer)
	require.Equal(t, storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_OPEN_ID_FALLBACK, kind)
	require.Equal(t, "ou_1", key)
}

func TestAccountIssuerValidPartitionsStableAndFallbackAccounts(t *testing.T) {
	t.Parallel()

	channel := Channel{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, AppID: "cli_1", Issuer: "tenant"}
	fallback := storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_OPEN_ID_FALLBACK
	stable := storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE

	require.True(t, AccountIssuerValid("tenant", stable, channel, "tenant"))
	require.False(t, AccountIssuerValid("other", stable, channel, "tenant"))
	require.False(t, AccountIssuerValid("tenant", stable, channel, ""), "no event issuer cannot validate a stable key")
	require.True(t, AccountIssuerValid("tenant/app:cli_1", fallback, channel, "tenant"))
	require.True(t, AccountIssuerValid("app:cli_1", fallback, channel, "tenant"), "legacy tenant-less fallback stays channel-scoped")
	require.False(t, AccountIssuerValid("tenant/app:other", fallback, channel, "tenant"))
	require.True(t, AccountIssuerValid("app:cli_1", fallback, Channel{AppID: "cli_1"}, ""), "an issuer-less event still resolves the app-scoped fallback")
	require.False(t, AccountIssuerValid("app:cli_1", fallback, Channel{}, "tenant"))
}

func TestDecideTruthTable(t *testing.T) {
	t.Parallel()

	channel := Channel{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, AppID: "cli_1", Issuer: "tenant"}
	sender := Sender{
		Key:       IdentityKey{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, Issuer: "tenant", Subject: "on_1"},
		AliasKind: AliasKindOpenID,
		Alias:     "ou_1",
	}
	stableAccount := func(id int64, principal int32) *Account {
		return &Account{
			ID:              id,
			PrincipalID:     principal,
			SubjectKind:     storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE,
			Issuer:          "tenant",
			AccountActive:   true,
			PrincipalActive: true,
			PrincipalName:   "Ada",
		}
	}
	fallbackAccount := func(id int64, principal int32) *Account {
		return &Account{
			ID:              id,
			PrincipalID:     principal,
			SubjectKind:     storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_OPEN_ID_FALLBACK,
			Issuer:          "tenant/app:cli_1",
			AccountActive:   true,
			PrincipalActive: true,
			PrincipalName:   "Ada",
		}
	}

	tests := []struct {
		name          string
		facts         Facts
		wantStatus    Status
		wantAction    Action
		wantReason    string
		wantAccountID int64
	}{
		{
			name:       "no alias and no stable key is unlinked",
			facts:      Facts{Channel: channel, Sender: sender},
			wantStatus: StatusUnlinked,
		},
		{
			name:          "alias-only stable account resolves",
			facts:         Facts{Channel: channel, Sender: sender, Alias: stableAccount(1, 10)},
			wantStatus:    StatusLinked,
			wantAccountID: 1,
		},
		{
			name: "alias-only fallback account resolves without a subject",
			facts: Facts{
				Channel: channel,
				Sender:  Sender{Key: IdentityKey{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, Issuer: "tenant"}, AliasKind: AliasKindOpenID, Alias: "ou_1"},
				Alias:   fallbackAccount(2, 10),
			},
			wantStatus:    StatusLinked,
			wantAccountID: 2,
		},
		{
			name:          "fallback alias upgrades when a later event carries a subject",
			facts:         Facts{Channel: channel, Sender: sender, Alias: fallbackAccount(2, 10)},
			wantStatus:    StatusLinked,
			wantAction:    ActionUpgradeFallback,
			wantAccountID: 2,
		},
		{
			name: "alias with a mismatched issuer fails closed",
			facts: Facts{Channel: channel, Sender: sender, Alias: &Account{
				ID: 3, PrincipalID: 10, SubjectKind: storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE,
				Issuer: "other", AccountActive: true, PrincipalActive: true,
			}},
			wantStatus: StatusConflict,
			wantReason: ReasonAliasIssuerMismatch,
		},
		{
			name:          "stable-only account creates an observed alias",
			facts:         Facts{Channel: channel, Sender: Sender{Key: IdentityKey{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, Issuer: "tenant", Subject: "on_1"}, AliasKind: AliasKindOpenID, Alias: "ou_2"}, Stable: stableAccount(1, 10)},
			wantStatus:    StatusLinked,
			wantAction:    ActionCreateAlias,
			wantAccountID: 1,
		},
		{
			name: "stable-only account does not add a second alias for one principal in one channel",
			facts: Facts{
				Channel:                channel,
				Sender:                 Sender{Key: IdentityKey{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, Issuer: "tenant", Subject: "on_1"}, AliasKind: AliasKindOpenID, Alias: "ou_2"},
				Stable:                 stableAccount(1, 10),
				PrincipalHasOtherAlias: true,
			},
			wantStatus: StatusConflict,
			wantReason: ReasonPrincipalAliasConflict,
		},
		{
			name:          "alias and stable pointing to the same account resolve",
			facts:         Facts{Channel: channel, Sender: sender, Alias: stableAccount(1, 10), Stable: stableAccount(1, 10)},
			wantStatus:    StatusLinked,
			wantAccountID: 1,
		},
		{
			name:          "same principal fallback alias merges into the stable account",
			facts:         Facts{Channel: channel, Sender: sender, Alias: fallbackAccount(2, 10), Stable: stableAccount(1, 10)},
			wantStatus:    StatusLinked,
			wantAction:    ActionMergeFallback,
			wantAccountID: 1,
		},
		{
			name:       "different principals fail closed",
			facts:      Facts{Channel: channel, Sender: sender, Alias: fallbackAccount(2, 10), Stable: stableAccount(1, 11)},
			wantStatus: StatusConflict,
			wantReason: ReasonAliasStableMismatch,
		},
		{
			name: "two stable accounts for one principal fail closed",
			facts: Facts{Channel: channel, Sender: sender, Alias: &Account{
				ID: 9, PrincipalID: 10, SubjectKind: storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE,
				Issuer: "tenant", AccountActive: true, PrincipalActive: true,
			}, Stable: stableAccount(1, 10)},
			wantStatus: StatusConflict,
			wantReason: ReasonAliasStableMismatch,
		},
		{
			name: "linked principal that is deleted is inactive, never unlinked",
			facts: Facts{Channel: channel, Sender: sender, Alias: &Account{
				ID: 4, PrincipalID: 12, SubjectKind: storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE,
				Issuer: "tenant", AccountActive: true, PrincipalActive: false,
			}},
			wantStatus:    StatusInactive,
			wantAccountID: 4,
		},
		{
			name: "stable account whose principal is deleted is inactive",
			facts: Facts{
				Channel: channel,
				Sender:  Sender{Key: IdentityKey{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, Issuer: "tenant", Subject: "on_1"}, AliasKind: AliasKindOpenID, Alias: "ou_2"},
				Stable: &Account{
					ID: 5, PrincipalID: 12, SubjectKind: storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE,
					Issuer: "tenant", AccountActive: true, PrincipalActive: false,
				},
			},
			wantStatus:    StatusInactive,
			wantAccountID: 5,
		},
		{
			name: "revoked alias account is treated as absent and a stable key can recreate it",
			facts: Facts{
				Channel: channel,
				Sender:  sender,
				Alias: &Account{
					ID: 6, PrincipalID: 10, SubjectKind: storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE,
					Issuer: "tenant", AccountActive: false, PrincipalActive: true,
				},
				Stable: stableAccount(1, 10),
			},
			wantStatus:    StatusLinked,
			wantAction:    ActionCreateAlias,
			wantAccountID: 1,
		},
		{
			name:       "bot senders never resolve",
			facts:      Facts{Channel: channel, Sender: Sender{Key: sender.Key, AliasKind: AliasKindOpenID, Alias: "ou_bot", IsBot: true}, Alias: stableAccount(1, 10)},
			wantStatus: StatusUnlinked,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := Decide(test.facts)
			require.Equal(t, test.wantStatus, got.Status)
			require.Equal(t, test.wantAction, got.Action)
			require.Equal(t, test.wantReason, got.Reason)
			if test.wantAccountID > 0 {
				require.Equal(t, test.wantAccountID, got.AccountID)
			}
		})
	}
}

func TestDecideUsesTenantlessFallbackOnlyThroughItsAlias(t *testing.T) {
	t.Parallel()

	channel := Channel{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, AppID: "cli_1"}
	fallback := &Account{
		ID: 7, PrincipalID: 10,
		SubjectKind: storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_OPEN_ID_FALLBACK,
		Issuer:      "app:cli_1", AccountActive: true, PrincipalActive: true,
	}
	// An empty event issuer means no stable-key matching, but the channel-scoped
	// fallback alias still resolves.
	got := Decide(Facts{
		Channel: channel,
		Sender: Sender{
			Key:       IdentityKey{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, Subject: "on_1"},
			AliasKind: AliasKindOpenID, Alias: "ou_1",
		},
		Alias: fallback,
	})
	require.Equal(t, StatusLinked, got.Status)
	require.Equal(t, ActionNone, got.Action)

	// A stable account cannot resolve without a trusted issuer.
	got = Decide(Facts{
		Channel: channel,
		Sender: Sender{
			Key:       IdentityKey{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, Subject: "on_1"},
			AliasKind: AliasKindOpenID, Alias: "ou_1",
		},
		Alias: &Account{
			ID: 8, PrincipalID: 10,
			SubjectKind: storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE,
			Issuer:      "tenant", AccountActive: true, PrincipalActive: true,
		},
	})
	require.Equal(t, StatusConflict, got.Status)
	require.Equal(t, ReasonAliasIssuerMismatch, got.Reason)
}

func TestSupportedProviderHasOneRegisteredProvider(t *testing.T) {
	t.Parallel()

	require.True(t, SupportedProvider(storepb.ImProvider_IM_PROVIDER_FEISHU))
	require.False(t, SupportedProvider(storepb.ImProvider_IM_PROVIDER_UNSPECIFIED))
	require.False(t, SupportedProvider(storepb.ImProvider_IM_PROVIDER_DINGTALK))
	require.False(t, SupportedProvider(storepb.ImProvider_IM_PROVIDER_WECOM))
	require.False(t, SupportedProvider(storepb.ImProvider_IM_PROVIDER_SLACK))
	require.False(t, SupportedProvider(storepb.ImProvider_IM_PROVIDER_MSTEAMS))
	require.False(t, SupportedProvider(storepb.ImProvider(99)))
}

func TestDecideRejectsIssuerAndProviderMismatch(t *testing.T) {
	t.Parallel()

	channel := Channel{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, AppID: "cli_1", Issuer: "tenant"}
	stable := &Account{
		ID: 1, PrincipalID: 10,
		SubjectKind: storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE,
		Issuer:      "other", AccountActive: true, PrincipalActive: true,
	}
	got := Decide(Facts{
		Channel: channel,
		Sender: Sender{
			Key:       IdentityKey{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, Issuer: "other", Subject: "on_1"},
			AliasKind: AliasKindOpenID, Alias: "ou_1",
		},
		Alias: stable,
	})
	require.Equal(t, StatusConflict, got.Status)
	require.Equal(t, ReasonIssuerMismatch, got.Reason, "a caller-supplied issuer cannot override the frozen channel issuer")

	stable.Issuer = "tenant"
	got = Decide(Facts{
		Channel: channel,
		Sender: Sender{
			Key:       IdentityKey{Provider: storepb.ImProvider_IM_PROVIDER_DINGTALK, Issuer: "tenant", Subject: "on_1"},
			AliasKind: AliasKindOpenID, Alias: "ou_1",
		},
		Alias: stable,
	})
	require.Equal(t, StatusConflict, got.Status)
	require.Equal(t, ReasonProviderMismatch, got.Reason)
}

func TestDecideKeepsDisplayNameForInactiveStableAccount(t *testing.T) {
	t.Parallel()

	channel := Channel{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, AppID: "cli_1", Issuer: "tenant"}
	got := Decide(Facts{
		Channel: channel,
		Sender: Sender{
			Key:       IdentityKey{Provider: storepb.ImProvider_IM_PROVIDER_FEISHU, Issuer: "tenant", Subject: "on_1"},
			AliasKind: AliasKindOpenID, Alias: "ou_1",
		},
		Stable: &Account{
			ID: 5, PrincipalID: 12,
			SubjectKind: storepb.ImAccountSubjectKind_IM_ACCOUNT_SUBJECT_KIND_STABLE,
			Issuer:      "tenant", AccountActive: true, PrincipalActive: false, PrincipalName: "Deleted Owner",
		},
	})
	require.Equal(t, StatusInactive, got.Status)
	require.Equal(t, "Deleted Owner", got.DisplayName, "historical group messages keep the last known product label")
}

func TestStatusString(t *testing.T) {
	t.Parallel()

	for status, want := range map[Status]string{
		StatusUnlinked: "unlinked",
		StatusLinked:   "linked",
		StatusInactive: "inactive",
		StatusConflict: "conflict",
		Status(99):     "unknown",
	} {
		require.Equal(t, want, status.String())
	}
	require.Equal(t, "linked", strings.TrimSpace(StatusLinked.String()))
}
