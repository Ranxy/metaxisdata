package store

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

// The generated placeholder address has to stay inside the unreserved .invalid
// domain the product promises, carry the provider word and a lower-case base32
// random suffix, so a real address is never mistaken for one and no mail is
// ever routed to it.
func TestNewOAuthPlaceholderEmailFormat(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		provider storepb.ExternalProvider
		prefix   string
	}{
		{storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU, "oauth-feishu-"},
		{storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP, "oauth-idp-"},
	} {
		t.Run(tc.provider.String(), func(t *testing.T) {
			t.Parallel()
			first, err := newOAuthPlaceholderEmail(tc.provider)
			require.NoError(t, err)
			require.Contains(t, first, tc.prefix)
			require.True(t, strings.HasSuffix(first, "@"+oauthPlaceholderEmailDomain))
			require.Equal(t, strings.ToLower(first), first)
			randomPart := strings.TrimSuffix(strings.TrimPrefix(first, tc.prefix), "@"+oauthPlaceholderEmailDomain)
			require.Len(t, randomPart, oauthPlaceholderRandomLen)
			for _, r := range randomPart {
				require.True(t, strings.ContainsRune(oauthPlaceholderAlphabet, r), "unexpected character %q", r)
			}

			second, err := newOAuthPlaceholderEmail(tc.provider)
			require.NoError(t, err)
			require.NotEqual(t, first, second)
		})
	}

	_, err := newOAuthPlaceholderEmail(storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED)
	require.Error(t, err)
}

func TestOAuthPlaceholderOriginMapping(t *testing.T) {
	t.Parallel()

	require.Equal(t,
		storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_OAUTH_LOGIN,
		oauthIdentifierOrigin(storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_LOGIN))
	require.Equal(t,
		storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_OAUTH_CLAIM,
		oauthIdentifierOrigin(storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_CLAIM))
	require.Equal(t,
		storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_OAUTH_BIND,
		oauthIdentifierOrigin(storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_BIND))
	require.Equal(t,
		storepb.ExternalIdentifierOrigin_EXTERNAL_IDENTIFIER_ORIGIN_OAUTH_CONNECT,
		oauthIdentifierOrigin(storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_CONNECT))
}

// A Feishu identity must carry the app id and open_id alias that scope it; a
// generic IdP identity must carry none. Accepting either shape on the wrong
// provider would silently write a cross-app alias or a keyless account.
func TestNormalizeOAuthIdentity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   OAuthIdentityInput
		wantErr string
	}{
		{
			name: "feishu with app id and alias",
			input: OAuthIdentityInput{
				Provider:  storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
				Issuer:    " tenant_1 ",
				Subject:   " on_1 ",
				AppID:     " cli_a ",
				AliasKind: "open_id",
				Alias:     " ou_1 ",
				Email:     " Alice@Example.com ",
			},
		},
		{
			name: "generic idp without app-scoped identifier",
			input: OAuthIdentityInput{
				Provider: storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP,
				Issuer:   "idps/acme",
				Subject:  "sub-1",
			},
		},
		{
			name: "feishu missing alias",
			input: OAuthIdentityInput{
				Provider: storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
				Issuer:   "tenant_1",
				Subject:  "on_1",
				AppID:    "cli_a",
			},
			wantErr: "open_id alias",
		},
		{
			name: "generic idp carrying an app alias",
			input: OAuthIdentityInput{
				Provider:  storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP,
				Issuer:    "idps/acme",
				Subject:   "sub-1",
				AppID:     "cli_a",
				AliasKind: "open_id",
				Alias:     "ou_1",
			},
			wantErr: "no app-scoped identifier",
		},
		{
			name: "missing issuer",
			input: OAuthIdentityInput{
				Provider: storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP,
				Subject:  "sub-1",
			},
			wantErr: "issuer",
		},
		{
			name: "missing subject",
			input: OAuthIdentityInput{
				Provider: storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP,
				Issuer:   "idps/acme",
			},
			wantErr: "subject",
		},
		{
			name: "unsupported provider",
			input: OAuthIdentityInput{
				Provider: storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED,
				Issuer:   "tenant_1",
				Subject:  "on_1",
			},
			wantErr: "unsupported external provider",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			normalized, err := normalizeOAuthIdentity(test.input)
			if test.wantErr != "" {
				require.ErrorContains(t, err, test.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, strings.TrimSpace(test.input.Issuer), normalized.Issuer)
			require.Equal(t, strings.TrimSpace(test.input.Subject), normalized.Subject)
			require.Equal(t, strings.ToLower(strings.TrimSpace(test.input.Email)), normalized.Email)
		})
	}
}

func TestOAuthEmailLocalPart(t *testing.T) {
	t.Parallel()

	require.Equal(t, "alice", oauthEmailLocalPart("alice@example.com"))
	require.Empty(t, oauthEmailLocalPart("@example.com"))
	require.Empty(t, oauthEmailLocalPart("not-an-email"))
}
