//go:build integration

package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/Ranxy/metaxisdata/backend/api/auth"
	"github.com/Ranxy/metaxisdata/backend/common/crypto"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

// storedIdentityProviderConfig reads the raw JSONB the API wrote, which is the
// only way to prove the secret is encrypted rather than merely hidden from the
// response.
func storedIdentityProviderConfig(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, resourceID string) string {
	t.Helper()

	var config string
	err := env.Store.GetDB().QueryRowContext(ctx,
		`SELECT config FROM idp WHERE resource_id = $1`, resourceID).Scan(&config)
	require.NoError(t, err)
	return config
}

// identityProviderConfigForUpdate is the config a client sends back after loading
// a provider: every non-secret field as stored, and the secret only when the
// operator typed a new one.
func identityProviderConfigForUpdate(baseURL, clientSecret string) *v1pb.IdentityProviderConfig {
	return &v1pb.IdentityProviderConfig{
		Config: &v1pb.IdentityProviderConfig_Oauth2Config{
			Oauth2Config: &v1pb.OAuth2IdentityProviderConfig{
				AuthUrl:      baseURL + "/authorize",
				TokenUrl:     baseURL + "/token",
				UserInfoUrl:  baseURL + "/userinfo",
				ClientId:     "admin-surface-client",
				ClientSecret: clientSecret,
				FieldMapping: &v1pb.FieldMapping{
					Identifier:  "email",
					Subject:     "sub",
					DisplayName: "name",
				},
			},
		},
	}
}

func createIdentityProviderThroughAPI(ctx context.Context, t *testing.T, client v1connect.IdentityProviderServiceClient, token, resourceID string, baseURL string) *v1pb.IdentityProvider {
	t.Helper()

	response, err := client.CreateIdentityProvider(ctx, withToken(token, &v1pb.CreateIdentityProviderRequest{
		IdentityProviderId: resourceID,
		IdentityProvider: &v1pb.IdentityProvider{
			Title:  "Admin Surface SSO",
			Domain: "example.com",
			Type:   v1pb.IdentityProviderType_OAUTH2,
			Config: identityProviderConfigForUpdate(baseURL, "admin-surface-secret"),
		},
	}))
	require.NoError(t, err)
	return response.Msg
}

// newFakeFeishuProvider is a stand-in for a Feishu self-built app's OAuth
// endpoints: authorize redirects with a code and state, the token endpoint
// returns a user access token, and user_info reports the configured profile.
func newFakeFeishuProvider(t *testing.T, userInfo map[string]any) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/open-apis/authen/v1/authorize", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		redirect, err := url.Parse(query.Get("redirect_uri"))
		require.NoError(t, err)
		target := redirect.Query()
		target.Set("code", "feishu-authorization-code")
		target.Set("state", query.Get("state"))
		redirect.RawQuery = target.Encode()
		http.Redirect(w, r, redirect.String(), http.StatusFound)
	})
	mux.HandleFunc("/open-apis/authen/v2/oauth/token", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code":         0,
			"access_token": "feishu-user-token",
			"token_type":   "Bearer",
			"expires_in":   7200,
		})
	})
	mux.HandleFunc("/open-apis/authen/v1/user_info", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer feishu-user-token", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "msg": "success", "data": userInfo})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// TestIdentityProviderAdminSurfaceRealServerIntegration pins the behaviors the
// admin surface exists for: it is the only write path, the secrets never leave the
// server, an empty secret on update keeps the stored one, and a test start reports
// the resolved identity without changing the administrator's session.
func TestIdentityProviderAdminSurfaceRealServerIntegration(t *testing.T) {
	// Not parallel: it edits workspace-wide settings on the shared server.
	ctx := context.Background()
	env := sharedPostgresServiceEnvNoReset(t)
	httpClient := &http.Client{Timeout: 15 * time.Second}
	adminToken := env.AdminToken()
	idpClient := v1connect.NewIdentityProviderServiceClient(httpClient, env.BaseURL)
	settingClient := v1connect.NewSettingServiceClient(httpClient, env.BaseURL)

	ensureIntegrationExternalURL(ctx, t, env, settingClient, adminToken)

	provider := newFakeIdentityProvider(t)
	idpResourceID := fmt.Sprintf("sso-admin-%d", time.Now().UnixNano())
	idpName := "idps/" + idpResourceID
	subject := "admin-surface-employee"
	provider.setClaims(subject, "admin-surface@example.com")

	t.Cleanup(func() {
		_, _ = idpClient.DeleteIdentityProvider(context.Background(), withToken(adminToken, &v1pb.DeleteIdentityProviderRequest{Name: idpName}))
	})

	t.Run("the login page can list providers without credentials", func(t *testing.T) {
		// No token on the request: this is exactly the call the login page makes
		// before anyone has signed in. What it must not do is require a session.
		_, err := idpClient.ListIdentityProviders(ctx, connect.NewRequest(&v1pb.ListIdentityProvidersRequest{}))
		require.NoError(t, err)
	})

	t.Run("an anonymous caller cannot configure a provider", func(t *testing.T) {
		_, err := idpClient.CreateIdentityProvider(ctx, connect.NewRequest(&v1pb.CreateIdentityProviderRequest{
			IdentityProviderId: "anonymous-attempt",
			IdentityProvider:   &v1pb.IdentityProvider{Type: v1pb.IdentityProviderType_OAUTH2},
		}))
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))

		_, err = idpClient.DeleteIdentityProvider(ctx, connect.NewRequest(&v1pb.DeleteIdentityProviderRequest{Name: idpName}))
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	})

	t.Run("a bad id and a bad config are refused", func(t *testing.T) {
		_, err := idpClient.CreateIdentityProvider(ctx, withToken(adminToken, &v1pb.CreateIdentityProviderRequest{
			IdentityProviderId: "Not-A-Valid-Id",
			IdentityProvider:   &v1pb.IdentityProvider{Type: v1pb.IdentityProviderType_OAUTH2},
		}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

		_, err = idpClient.CreateIdentityProvider(ctx, withToken(adminToken, &v1pb.CreateIdentityProviderRequest{
			IdentityProviderId: "missing-secret",
			IdentityProvider: &v1pb.IdentityProvider{
				Title: "Incomplete",
				Type:  v1pb.IdentityProviderType_OAUTH2,
				Config: &v1pb.IdentityProviderConfig{
					Config: &v1pb.IdentityProviderConfig_Oauth2Config{
						Oauth2Config: &v1pb.OAuth2IdentityProviderConfig{
							AuthUrl:      provider.srv.URL + "/authorize",
							TokenUrl:     provider.srv.URL + "/token",
							UserInfoUrl:  provider.srv.URL + "/userinfo",
							ClientId:     "client",
							FieldMapping: &v1pb.FieldMapping{Identifier: "email", Subject: "sub"},
						},
					},
				},
			},
		}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

		// A generic OAuth2 mapping without a stable subject is refused: an account
		// is bound to the subject, never to the mutable address claim.
		_, err = idpClient.CreateIdentityProvider(ctx, withToken(adminToken, &v1pb.CreateIdentityProviderRequest{
			IdentityProviderId: "missing-subject",
			IdentityProvider: &v1pb.IdentityProvider{
				Title: "Incomplete mapping",
				Type:  v1pb.IdentityProviderType_OAUTH2,
				Config: &v1pb.IdentityProviderConfig{
					Config: &v1pb.IdentityProviderConfig_Oauth2Config{
						Oauth2Config: &v1pb.OAuth2IdentityProviderConfig{
							AuthUrl:      provider.srv.URL + "/authorize",
							TokenUrl:     provider.srv.URL + "/token",
							UserInfoUrl:  provider.srv.URL + "/userinfo",
							ClientId:     "client",
							ClientSecret: "secret",
							FieldMapping: &v1pb.FieldMapping{Identifier: "email"},
						},
					},
				},
			},
		}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	createIdentityProviderThroughAPI(ctx, t, idpClient, adminToken, idpResourceID, provider.srv.URL)

	storedAfterCreate := storedIdentityProviderConfig(ctx, t, env, idpResourceID)

	t.Run("the stored secret is a ciphertext", func(t *testing.T) {
		require.Contains(t, storedAfterCreate, crypto.AADPrefix,
			"the client secret was not encrypted and bound to the row before it reached the row")
		require.NotContains(t, storedAfterCreate, "admin-surface-secret",
			"the client secret is in the row in the clear")
	})

	t.Run("no read returns the secret", func(t *testing.T) {
		got, err := idpClient.GetIdentityProvider(ctx, withToken(adminToken, &v1pb.GetIdentityProviderRequest{Name: idpName}))
		require.NoError(t, err)
		require.Empty(t, got.Msg.GetConfig().GetOauth2Config().GetClientSecret())

		listed, err := idpClient.ListIdentityProviders(ctx, connect.NewRequest(&v1pb.ListIdentityProvidersRequest{}))
		require.NoError(t, err)
		for _, identityProvider := range listed.Msg.GetIdentityProviders() {
			require.Empty(t, identityProvider.GetConfig().GetOauth2Config().GetClientSecret(),
				"provider %q leaked its secret through List", identityProvider.GetName())
		}
	})

	t.Run("the same id cannot be created twice", func(t *testing.T) {
		_, err := idpClient.CreateIdentityProvider(ctx, withToken(adminToken, &v1pb.CreateIdentityProviderRequest{
			IdentityProviderId: idpResourceID,
			IdentityProvider: &v1pb.IdentityProvider{
				Title: "Duplicate",
				Type:  v1pb.IdentityProviderType_OAUTH2,
				Config: &v1pb.IdentityProviderConfig{
					Config: &v1pb.IdentityProviderConfig_Oauth2Config{
						Oauth2Config: &v1pb.OAuth2IdentityProviderConfig{
							AuthUrl:      provider.srv.URL + "/authorize",
							TokenUrl:     provider.srv.URL + "/token",
							UserInfoUrl:  provider.srv.URL + "/userinfo",
							ClientId:     "client",
							ClientSecret: "secret",
							FieldMapping: &v1pb.FieldMapping{Identifier: "email", Subject: "sub"},
						},
					},
				},
			},
		}))
		require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	})

	t.Run("a title-only update does not rewrite the config", func(t *testing.T) {
		_, err := idpClient.UpdateIdentityProvider(ctx, withToken(adminToken, &v1pb.UpdateIdentityProviderRequest{
			IdentityProvider: &v1pb.IdentityProvider{
				Name:  idpName,
				Title: "Renamed SSO",
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
		}))
		require.NoError(t, err)

		got, err := idpClient.GetIdentityProvider(ctx, withToken(adminToken, &v1pb.GetIdentityProviderRequest{Name: idpName}))
		require.NoError(t, err)
		require.Equal(t, "Renamed SSO", got.Msg.GetTitle())
		// The config JSONB holds the outer IdentityProviderConfig, and this read
		// decodes it: a mapping that came back blank here is what a sign-in would
		// then refuse, which is exactly the failure this assertion pins.
		require.Equal(t, "sub", got.Msg.GetConfig().GetOauth2Config().GetFieldMapping().GetSubject(),
			"the stored claim mapping was lost across an update")

		require.Equal(t, storedAfterCreate, storedIdentityProviderConfig(ctx, t, env, idpResourceID),
			"a title-only update rewrote the encrypted config")
	})

	t.Run("a config update that sends no secret keeps the stored one", func(t *testing.T) {
		// The read path never returned the secret, so this is exactly what a client
		// sends when the operator opens the provider and saves without retyping it.
		// The update is accepted only because the server put the stored secret back:
		// validation rejects an empty one.
		_, err := idpClient.UpdateIdentityProvider(ctx, withToken(adminToken, &v1pb.UpdateIdentityProviderRequest{
			IdentityProvider: &v1pb.IdentityProvider{
				Name:   idpName,
				Title:  "Renamed SSO",
				Config: identityProviderConfigForUpdate(provider.srv.URL, ""),
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"config"}},
		}))
		require.NoError(t, err)

		require.Contains(t, storedIdentityProviderConfig(ctx, t, env, idpResourceID), crypto.AADPrefix,
			"the config update left no bound ciphertext behind")

		// And the secret the server presents is still the original one. Any OAuth
		// intent exchanges the code with the stored secret; the provider reports it.
		authClient := v1connect.NewAuthServiceClient(newOAuthJarClient(t, 15*time.Second), env.BaseURL)
		_, err = loginViaIntegrationIdentityProvider(ctx, t, authClient, idpResourceID)
		require.NoError(t, err)
		require.Equal(t, "admin-surface-secret", provider.presentedClientSecret(),
			"the server presented something other than the stored secret")
	})

	t.Run("a config update that replaces the secret encrypts and presents the replacement", func(t *testing.T) {
		before := storedIdentityProviderConfig(ctx, t, env, idpResourceID)

		_, err := idpClient.UpdateIdentityProvider(ctx, withToken(adminToken, &v1pb.UpdateIdentityProviderRequest{
			IdentityProvider: &v1pb.IdentityProvider{
				Name:   idpName,
				Title:  "Renamed SSO",
				Config: identityProviderConfigForUpdate(provider.srv.URL, "replacement-secret"),
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"config"}},
		}))
		require.NoError(t, err)

		stored := storedIdentityProviderConfig(ctx, t, env, idpResourceID)
		require.NotEqual(t, before, stored, "the config was not rewritten")
		require.Contains(t, stored, crypto.AADPrefix)
		require.NotContains(t, stored, "replacement-secret",
			"the replacement secret reached the row in the clear")

		authClient := v1connect.NewAuthServiceClient(newOAuthJarClient(t, 15*time.Second), env.BaseURL)
		_, err = loginViaIntegrationIdentityProvider(ctx, t, authClient, idpResourceID)
		require.NoError(t, err)
		require.Equal(t, "replacement-secret", provider.presentedClientSecret())
	})

	t.Run("the stored secret still authenticates a login", func(t *testing.T) {
		authClient := v1connect.NewAuthServiceClient(newOAuthJarClient(t, 15*time.Second), env.BaseURL)
		response, err := loginViaIntegrationIdentityProvider(ctx, t, authClient, idpResourceID)
		require.NoError(t, err)
		require.NotNil(t, response.GetLogin())
	})

	t.Run("a test start reports the resolved identity without changing the admin session", func(t *testing.T) {
		// The admin's browser carries the oauth_flow cookie and the admin bearer
		// token; the callback resolves the identity through the same adapter a login
		// uses and reports it without touching the administrator's session.
		oauthHTTP := newOAuthJarClient(t, 15*time.Second)
		testIDPClient := v1connect.NewIdentityProviderServiceClient(oauthHTTP, env.BaseURL)
		testAuthClient := v1connect.NewAuthServiceClient(oauthHTTP, env.BaseURL)

		start, err := testIDPClient.StartIdentityProviderTest(ctx, withToken(adminToken, &v1pb.StartIdentityProviderTestRequest{Name: idpName}))
		require.NoError(t, err)
		require.NotNil(t, responseCookie(start.Header(), auth.OAuthFlowCookieName))

		code, state := followFakeAuthorize(t, start.Msg.GetAuthorizationUrl())
		completed, err := testAuthClient.CompleteOAuth(ctx, withToken(adminToken, &v1pb.CompleteOAuthRequest{Code: code, State: state}))
		require.NoError(t, err)
		userInfo := completed.Msg.GetTest().GetUserInfo()
		require.NotNil(t, userInfo)
		require.Equal(t, subject, userInfo.GetSubject())
		require.Equal(t, "admin-surface@example.com", userInfo.GetIdentifier())
		require.Equal(t, "SSO "+subject, userInfo.GetDisplayName())
		require.Nil(t, completed.Msg.GetLogin())

		// The administrator is still signed in with the same token.
		userClient := v1connect.NewUserServiceClient(httpClient, env.BaseURL)
		_, err = userClient.GetCurrentUser(ctx, withToken(adminToken, &emptypb.Empty{}))
		require.NoError(t, err)
	})

	t.Run("the start test is permission-gated", func(t *testing.T) {
		_, err := idpClient.StartIdentityProviderTest(ctx, connect.NewRequest(&v1pb.StartIdentityProviderTestRequest{Name: idpName}))
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	})

	t.Run("a deleted provider is gone", func(t *testing.T) {
		_, err := idpClient.DeleteIdentityProvider(ctx, withToken(adminToken, &v1pb.DeleteIdentityProviderRequest{Name: idpName}))
		require.NoError(t, err)

		_, err = idpClient.GetIdentityProvider(ctx, withToken(adminToken, &v1pb.GetIdentityProviderRequest{Name: idpName}))
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	})
}

// TestFeishuIdentityProviderRealServerIntegration pins the Feishu provider type:
// its app secret is encrypted at rest and never read back, its configuration is
// validated, and the test start resolves the Feishu identity through the same
// authorize/token/user_info flow an actual sign-in uses.
func TestFeishuIdentityProviderRealServerIntegration(t *testing.T) {
	// Not parallel: it registers an identity provider and edits workspace-wide
	// settings on the shared server.
	ctx := context.Background()
	env := sharedPostgresServiceEnvNoReset(t)
	httpClient := &http.Client{Timeout: 15 * time.Second}
	adminToken := env.AdminToken()
	idpClient := v1connect.NewIdentityProviderServiceClient(httpClient, env.BaseURL)
	settingClient := v1connect.NewSettingServiceClient(httpClient, env.BaseURL)
	ensureIntegrationExternalURL(ctx, t, env, settingClient, adminToken)

	feishu := newFakeFeishuProvider(t, map[string]any{
		"name":       "Feishu Alice",
		"open_id":    "ou_it_1",
		"union_id":   "on_it_1",
		"tenant_key": "tenant_it",
		"email":      "feishu-alice@example.com",
	})
	resourceID := fmt.Sprintf("feishu-it-%d", time.Now().UnixNano())
	name := "idps/" + resourceID
	feishuConfig := func(secret string) *v1pb.IdentityProviderConfig {
		return &v1pb.IdentityProviderConfig{
			Config: &v1pb.IdentityProviderConfig_FeishuConfig{
				FeishuConfig: &v1pb.FeishuIdentityProviderConfig{
					AppId:       "cli_it",
					AppSecret:   secret,
					OauthDomain: feishu.URL,
					BaseDomain:  feishu.URL,
					Scopes:      []string{"contact:user.email:readonly"},
				},
			},
		}
	}
	t.Cleanup(func() {
		_, _ = idpClient.DeleteIdentityProvider(context.Background(), withToken(adminToken, &v1pb.DeleteIdentityProviderRequest{Name: name}))
	})

	t.Run("a Feishu provider needs its app id and app secret", func(t *testing.T) {
		_, err := idpClient.CreateIdentityProvider(ctx, withToken(adminToken, &v1pb.CreateIdentityProviderRequest{
			IdentityProviderId: resourceID + "-bad",
			IdentityProvider: &v1pb.IdentityProvider{
				Title:  "Incomplete Feishu",
				Type:   v1pb.IdentityProviderType_FEISHU,
				Config: feishuConfig(""),
			},
		}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	created, err := idpClient.CreateIdentityProvider(ctx, withToken(adminToken, &v1pb.CreateIdentityProviderRequest{
		IdentityProviderId: resourceID,
		IdentityProvider: &v1pb.IdentityProvider{
			Title:  "Feishu",
			Type:   v1pb.IdentityProviderType_FEISHU,
			Config: feishuConfig("feishu-it-secret"),
		},
	}))
	require.NoError(t, err)
	require.Equal(t, v1pb.IdentityProviderType_FEISHU, created.Msg.GetType())
	require.Empty(t, created.Msg.GetConfig().GetFeishuConfig().GetAppSecret(), "the app secret must never be returned")

	stored := storedIdentityProviderConfig(ctx, t, env, resourceID)
	require.Contains(t, stored, crypto.AADPrefix)
	require.NotContains(t, stored, "feishu-it-secret", "the app secret reached the row in the clear")
	require.Contains(t, stored, "feishuConfig")

	t.Run("an update that sends no app secret keeps the stored one", func(t *testing.T) {
		_, err := idpClient.UpdateIdentityProvider(ctx, withToken(adminToken, &v1pb.UpdateIdentityProviderRequest{
			IdentityProvider: &v1pb.IdentityProvider{
				Name:   name,
				Title:  "Feishu",
				Config: feishuConfig(""),
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"config"}},
		}))
		require.NoError(t, err)
		after := storedIdentityProviderConfig(ctx, t, env, resourceID)
		require.Contains(t, after, crypto.AADPrefix)
		require.NotContains(t, after, "feishu-it-secret")
	})

	t.Run("the test start reports the Feishu identity", func(t *testing.T) {
		oauthHTTP := newOAuthJarClient(t, 15*time.Second)
		testIDPClient := v1connect.NewIdentityProviderServiceClient(oauthHTTP, env.BaseURL)
		testAuthClient := v1connect.NewAuthServiceClient(oauthHTTP, env.BaseURL)

		start, err := testIDPClient.StartIdentityProviderTest(ctx, withToken(adminToken, &v1pb.StartIdentityProviderTestRequest{Name: name}))
		require.NoError(t, err)
		parsed, err := url.Parse(start.Msg.GetAuthorizationUrl())
		require.NoError(t, err)
		require.True(t, strings.HasSuffix(parsed.Path, "/open-apis/authen/v1/authorize"))
		require.Equal(t, "cli_it", parsed.Query().Get("client_id"))
		require.Equal(t, "S256", parsed.Query().Get("code_challenge_method"))

		code, state := followFakeAuthorize(t, start.Msg.GetAuthorizationUrl())
		completed, err := testAuthClient.CompleteOAuth(ctx, withToken(adminToken, &v1pb.CompleteOAuthRequest{Code: code, State: state}))
		require.NoError(t, err)
		userInfo := completed.Msg.GetTest().GetUserInfo()
		require.NotNil(t, userInfo)
		require.Equal(t, "on_it_1", userInfo.GetSubject())
		require.Equal(t, "feishu-alice@example.com", userInfo.GetIdentifier())
		require.Equal(t, "Feishu Alice", userInfo.GetDisplayName())
	})
}
