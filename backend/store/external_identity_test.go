package store

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/component/externalidentity"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// externalTestScanner feeds scanExternalAccountFacts the columns it expects
// without a database.
type externalTestScanner struct {
	values []any
}

func (s externalTestScanner) Scan(dest ...any) error {
	if len(dest) != len(s.values) {
		return fmt.Errorf("external test scanner: got %d destinations for %d values", len(dest), len(s.values))
	}
	for index := range dest {
		switch target := dest[index].(type) {
		case *int64:
			value, ok := s.values[index].(int64)
			if !ok {
				return fmt.Errorf("external test scanner: value %d is not int64", index)
			}
			*target = value
		case *int32:
			value, ok := s.values[index].(int32)
			if !ok {
				return fmt.Errorf("external test scanner: value %d is not int32", index)
			}
			*target = value
		case *int16:
			value, ok := s.values[index].(int16)
			if !ok {
				return fmt.Errorf("external test scanner: value %d is not int16", index)
			}
			*target = value
		case *string:
			value, ok := s.values[index].(string)
			if !ok {
				return fmt.Errorf("external test scanner: value %d is not string", index)
			}
			*target = value
		case *bool:
			value, ok := s.values[index].(bool)
			if !ok {
				return fmt.Errorf("external test scanner: value %d is not bool", index)
			}
			*target = value
		default:
			return fmt.Errorf("external test scanner: unsupported destination %T", target)
		}
	}
	return nil
}

func TestScanExternalAccountFactsMapsCapabilityAndPrincipalState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                string
		status              int16
		recognitionEnabled  bool
		deleted             bool
		principalType       string
		wantAccountActive   bool
		wantPrincipalActive bool
	}{
		{
			name:                "active account of an active END_USER",
			status:              int16(storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE),
			recognitionEnabled:  true,
			deleted:             false,
			principalType:       "END_USER",
			wantAccountActive:   true,
			wantPrincipalActive: true,
		},
		{
			name:                "revoked account is never active",
			status:              int16(storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_REVOKED),
			recognitionEnabled:  true,
			deleted:             false,
			principalType:       "END_USER",
			wantAccountActive:   false,
			wantPrincipalActive: true,
		},
		{
			name:                "deleted principal is never active",
			status:              int16(storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE),
			recognitionEnabled:  true,
			deleted:             true,
			principalType:       "END_USER",
			wantAccountActive:   true,
			wantPrincipalActive: false,
		},
		{
			name:                "non-END_USER principal is never active",
			status:              int16(storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE),
			recognitionEnabled:  true,
			deleted:             false,
			principalType:       "ADMIN",
			wantAccountActive:   true,
			wantPrincipalActive: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			facts, err := scanExternalAccountFacts(externalTestScanner{values: []any{
				int64(7), "ea_1", int32(11),
				"idp_1", test.status, "Feishu name", test.recognitionEnabled,
				"Ada", test.deleted, test.principalType,
			}})
			require.NoError(t, err)
			require.Equal(t, int64(7), facts.Account.ID)
			require.Equal(t, int32(11), facts.Account.PrincipalID)
			require.Equal(t, "idp_1", facts.Account.Issuer)
			require.Equal(t, "Feishu name", facts.Account.DisplayName)
			require.Equal(t, test.recognitionEnabled, facts.Account.RecognitionEnabled)
			require.Equal(t, test.wantAccountActive, facts.Account.AccountActive)
			require.Equal(t, test.wantPrincipalActive, facts.Account.PrincipalActive)
			require.Equal(t, "Ada", facts.Account.PrincipalName)
			require.Equal(t, "ea_1", facts.ResourceID)
		})
	}
}

func TestExternalConflictKindMapsEveryStoredReason(t *testing.T) {
	t.Parallel()

	tests := []struct {
		reason string
		want   storepb.ExternalIdentityConflictKind
		wantOK bool
	}{
		{reason: externalidentity.ReasonAliasIssuerMismatch, want: storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_ALIAS_ISSUER_MISMATCH, wantOK: true},
		{reason: externalidentity.ReasonIssuerMismatch, want: storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_ALIAS_ISSUER_MISMATCH, wantOK: true},
		{reason: externalidentity.ReasonAliasStableMismatch, want: storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_ALIAS_STABLE_MISMATCH, wantOK: true},
		{reason: externalidentity.ReasonPrincipalAliasConflict, want: storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_PRINCIPAL_ALIAS_CONFLICT, wantOK: true},
		{reason: externalidentity.ReasonProviderMismatch, want: storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_UNSPECIFIED, wantOK: false},
		{reason: "unknown_conflict", want: storepb.ExternalIdentityConflictKind_EXTERNAL_IDENTITY_CONFLICT_KIND_UNSPECIFIED, wantOK: false},
	}
	for _, test := range tests {
		t.Run(test.reason, func(t *testing.T) {
			t.Parallel()

			got, ok := externalConflictKind(test.reason)
			require.Equal(t, test.want, got)
			require.Equal(t, test.wantOK, ok)
		})
	}
}

func TestExternalChannelProviderMapsFeishuOnly(t *testing.T) {
	t.Parallel()

	provider, ok := externalChannelProvider(storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU)
	require.True(t, ok)
	require.Equal(t, storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_FEISHU, provider)

	for _, unsupported := range []storepb.ExternalProvider{
		storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED,
		storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP,
		storepb.ExternalProvider(99),
	} {
		got, supported := externalChannelProvider(unsupported)
		require.False(t, supported)
		require.Equal(t, storepb.QualityAgentChannelProvider_QUALITY_AGENT_CHANNEL_PROVIDER_UNSPECIFIED, got)
	}
}

func TestExternalAccountLockKeyNormalizesTheStableKey(t *testing.T) {
	t.Parallel()

	require.Equal(t, "external_account:1:tenant:on_1",
		externalAccountLockKey(storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU, " tenant ", " on_1 "))
	require.NotEqual(t,
		externalAccountLockKey(storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU, "tenant", "on_1"),
		externalAccountLockKey(storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP, "tenant", "on_1"),
		"the provider is part of the key")
}

func TestDedupeExternalInt64KeepsTheFirstOccurrence(t *testing.T) {
	t.Parallel()

	require.Nil(t, dedupeExternalInt64(nil))
	require.Equal(t, []int64{3, 1, 2}, dedupeExternalInt64([]int64{3, 1, 3, 2, 1}))
}
