package feishu

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
)

func newTestProvider(t *testing.T, oauthDomain, baseDomain string) *IdentityProvider {
	t.Helper()
	provider, err := NewIdentityProvider(&storepb.FeishuIdentityProviderConfig{
		AppId:       "cli_a",
		AppSecret:   "app-secret",
		OauthDomain: oauthDomain,
		BaseDomain:  baseDomain,
		Scopes:      []string{"contact:user.email:readonly", " "},
	})
	require.NoError(t, err)
	return provider
}

// The authorize URL has to carry the Feishu query parameter names: client_id (not
// app_id), response_type=code, the encoded redirect_uri, the server-issued state
// and the S256 PKCE challenge. A browser only navigates to it.
func TestAuthorizeURLUsesFeishuParametersAndPKCE(t *testing.T) {
	t.Parallel()

	provider := newTestProvider(t, "", "")
	authorize, err := provider.AuthorizeURL("https://mx.example.com/oauth/callback", "the-state", "the-challenge")
	require.NoError(t, err)
	parsed, err := url.Parse(authorize)
	require.NoError(t, err)
	require.Equal(t, "https://accounts.feishu.cn/open-apis/authen/v1/authorize", parsed.Scheme+"://"+parsed.Host+parsed.Path)

	query := parsed.Query()
	require.Equal(t, "cli_a", query.Get("client_id"))
	require.Equal(t, "code", query.Get("response_type"))
	require.Equal(t, "https://mx.example.com/oauth/callback", query.Get("redirect_uri"))
	require.Equal(t, "the-state", query.Get("state"))
	require.Equal(t, "the-challenge", query.Get("code_challenge"))
	require.Equal(t, "S256", query.Get("code_challenge_method"))
	require.Equal(t, "contact:user.email:readonly", query.Get("scope"))
	require.Empty(t, query.Get("app_id"), "Feishu names the app id client_id")
}

func TestAuthorizeURLHonorsDomainOverrides(t *testing.T) {
	t.Parallel()

	provider := newTestProvider(t, "https://accounts.example.com/", "https://open.example.com/")
	authorize, err := provider.AuthorizeURL("https://mx.example.com/oauth/callback", "state", "challenge")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(authorize, "https://accounts.example.com/open-apis/authen/v1/authorize?"))
}

func TestExchangeIdentityUsesTheV3TokenBodyAndReadsUserInfo(t *testing.T) {
	t.Parallel()

	var tokenBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case tokenPath:
			require.Equal(t, http.MethodPost, r.Method)
			require.NoError(t, json.NewDecoder(r.Body).Decode(&tokenBody))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":         0,
				"access_token": "user-token",
				"token_type":   "Bearer",
				"expires_in":   7200,
			})
		case userInfoPath:
			require.Equal(t, http.MethodGet, r.Method)
			require.Equal(t, "Bearer user-token", r.Header.Get("Authorization"))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"msg":  "success",
				"data": map[string]any{
					"name":       "Alice",
					"open_id":    "ou_1",
					"union_id":   "on_1",
					"tenant_key": "tenant_1",
					"email":      "Alice@Example.com",
				},
			})
		default:
			t.Errorf("unexpected request path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	provider := newTestProvider(t, server.URL, server.URL)
	identity, err := provider.ExchangeIdentity(context.Background(), "https://mx.example.com/oauth/callback", "auth-code", "pkce-verifier")
	require.NoError(t, err)

	require.Equal(t, "authorization_code", tokenBody["grant_type"])
	require.Equal(t, "cli_a", tokenBody["client_id"])
	require.Equal(t, "app-secret", tokenBody["client_secret"])
	require.Equal(t, "auth-code", tokenBody["code"])
	require.Equal(t, "https://mx.example.com/oauth/callback", tokenBody["redirect_uri"])
	require.Equal(t, "pkce-verifier", tokenBody["code_verifier"])

	require.Equal(t, storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU, identity.Provider)
	require.Equal(t, "tenant_1", identity.Issuer, "issuer is the tenant key")
	require.Equal(t, "on_1", identity.Subject, "subject is the union id")
	require.Equal(t, "cli_a", identity.AppID)
	require.Equal(t, "open_id", identity.AliasKind)
	require.Equal(t, "ou_1", identity.Alias)
	require.Equal(t, "Alice", identity.DisplayName)
	require.Equal(t, "Alice@Example.com", identity.Email)
}

func TestExchangeIdentityRefusesMissingStableIDs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		data    map[string]any
		wantErr string
	}{
		{
			name:    "missing tenant_key",
			data:    map[string]any{"open_id": "ou_1", "union_id": "on_1", "name": "Alice"},
			wantErr: "tenant_key",
		},
		{
			name:    "missing union_id",
			data:    map[string]any{"open_id": "ou_1", "tenant_key": "tenant_1", "name": "Alice"},
			wantErr: "union_id",
		},
		{
			name:    "missing open_id",
			data:    map[string]any{"union_id": "on_1", "tenant_key": "tenant_1", "name": "Alice"},
			wantErr: "open_id",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tokenPath {
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "access_token": "user-token"})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": test.data})
			}))
			t.Cleanup(server.Close)

			provider := newTestProvider(t, server.URL, server.URL)
			_, err := provider.ExchangeIdentity(context.Background(), "https://mx.example.com/oauth/callback", "code", "verifier")
			require.ErrorContains(t, err, test.wantErr)
		})
	}
}

func TestExchangeTokenReportsProviderErrors(t *testing.T) {
	t.Parallel()

	t.Run("http error with oauth error body", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":              20003,
				"error":             "invalid_grant",
				"error_description": "the code is invalid",
			})
		}))
		t.Cleanup(server.Close)

		provider := newTestProvider(t, server.URL, server.URL)
		_, err := provider.ExchangeToken(context.Background(), "https://mx.example.com/oauth/callback", "code", "")
		require.ErrorContains(t, err, "the code is invalid")
	})

	t.Run("http 200 with a business error", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 20029, "error": "invalid_request"})
		}))
		t.Cleanup(server.Close)

		provider := newTestProvider(t, server.URL, server.URL)
		_, err := provider.ExchangeToken(context.Background(), "https://mx.example.com/oauth/callback", "code", "")
		require.ErrorContains(t, err, "invalid_request")
	})

	t.Run("empty access token", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0})
		}))
		t.Cleanup(server.Close)

		provider := newTestProvider(t, server.URL, server.URL)
		_, err := provider.ExchangeToken(context.Background(), "https://mx.example.com/oauth/callback", "code", "")
		require.ErrorContains(t, err, "access_token")
	})
}

func TestNewIdentityProviderRequiresAppCredentials(t *testing.T) {
	t.Parallel()

	for name, config := range map[string]*storepb.FeishuIdentityProviderConfig{
		"nil config":         nil,
		"missing app id":     {AppSecret: "secret"},
		"missing app secret": {AppId: "cli_a"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := NewIdentityProvider(config)
			require.Error(t, err)
		})
	}
}
