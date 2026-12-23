package v1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	"github.com/Ranxy/metaxisdata/backend/api/auth"
	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/component/state"
	"github.com/Ranxy/metaxisdata/backend/config"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// fakeOAuthStore is the slice of the store the OAuth RPCs use, in memory. The
// tests exercise the full start -> provider -> complete flow against real
// provider adapters and a fake HTTP provider; only the durable writes are faked.
type fakeOAuthStore struct {
	idp         *store.IdentityProviderMessage
	setting     *storepb.WorkspaceProfileSetting
	workspaceID string
	users       map[int]*store.UserMessage
	groups      []*store.GroupMessage

	resolveFunc func(*store.ResolveOAuthLoginInput) (*store.ResolveOAuthLoginResult, error)
	connectFunc func(*store.OAuthConnectInput) (*store.ExternalAccountMessage, error)
	bindFunc    func(*store.OAuthBindInput) (*store.ExternalAccountMessage, error)
	createFunc  func(*store.CreateAccountFromOAuthInput) (*store.CreateAccountFromOAuthResult, error)

	lastResolve     *store.ResolveOAuthLoginInput
	lastConnect     *store.OAuthConnectInput
	lastBind        *store.OAuthBindInput
	lastCreate      *store.CreateAccountFromOAuthInput
	resolveCalls    int
	connectCalls    int
	bindCalls       int
	createCalls     int
	refreshTokens   []*store.WebRefreshToken
	lastLogins      []int
	updatedGroups   []string
	createdEmailGen bool
}

func (f *fakeOAuthStore) GetIdentityProvider(_ context.Context, find *store.FindIdentityProviderMessage) (*store.IdentityProviderMessage, error) {
	if f.idp == nil || find == nil || find.ResourceID == nil || *find.ResourceID != f.idp.ResourceID {
		return nil, nil
	}
	return f.idp, nil
}

func (f *fakeOAuthStore) GetWorkspaceGeneralSetting(context.Context) (*storepb.WorkspaceProfileSetting, error) {
	if f.setting == nil {
		return &storepb.WorkspaceProfileSetting{}, nil
	}
	return f.setting, nil
}

func (f *fakeOAuthStore) GetWorkspaceID(context.Context) (string, error) {
	if f.workspaceID == "" {
		return "ws-1", nil
	}
	return f.workspaceID, nil
}

func (f *fakeOAuthStore) GetUserByID(_ context.Context, id int) (*store.UserMessage, error) {
	return f.users[id], nil
}

func (f *fakeOAuthStore) ResolveOAuthLogin(_ context.Context, input *store.ResolveOAuthLoginInput) (*store.ResolveOAuthLoginResult, error) {
	f.resolveCalls++
	f.lastResolve = input
	if f.resolveFunc != nil {
		return f.resolveFunc(input)
	}
	return &store.ResolveOAuthLoginResult{NeedsChoice: true}, nil
}

func (f *fakeOAuthStore) ConnectOAuthIdentity(_ context.Context, input *store.OAuthConnectInput) (*store.ExternalAccountMessage, error) {
	f.connectCalls++
	f.lastConnect = input
	if f.connectFunc != nil {
		return f.connectFunc(input)
	}
	return testExternalAccount(input.PrincipalID, input.Identity.Provider), nil
}

func (f *fakeOAuthStore) BindOAuthIdentity(_ context.Context, input *store.OAuthBindInput) (*store.ExternalAccountMessage, error) {
	f.bindCalls++
	f.lastBind = input
	if f.bindFunc != nil {
		return f.bindFunc(input)
	}
	return testExternalAccount(input.PrincipalID, input.Identity.Provider), nil
}

func (f *fakeOAuthStore) CreateAccountFromOAuth(_ context.Context, input *store.CreateAccountFromOAuthInput) (*store.CreateAccountFromOAuthResult, error) {
	f.createCalls++
	f.lastCreate = input
	if f.createFunc != nil {
		return f.createFunc(input)
	}
	email := input.Identity.Email
	generated := f.createdEmailGen
	if email == "" || !strings.Contains(email, "@") {
		email = "oauth-test@users.metaxisdata.invalid"
		generated = true
	}
	user := &store.UserMessage{
		ID:             42,
		Email:          email,
		Name:           input.Name,
		Type:           storepb.PrincipalType_END_USER,
		EmailGenerated: generated,
		PasswordSet:    false,
	}
	if f.users == nil {
		f.users = map[int]*store.UserMessage{}
	}
	f.users[user.ID] = user
	return &store.CreateAccountFromOAuthResult{
		User:           user,
		Account:        testExternalAccount(int32(user.ID), input.Identity.Provider),
		EmailGenerated: generated,
	}, nil
}

func (f *fakeOAuthStore) CreateWebRefreshToken(_ context.Context, create *store.WebRefreshToken) error {
	f.refreshTokens = append(f.refreshTokens, create)
	return nil
}

func (f *fakeOAuthStore) ListGroups(context.Context, *store.FindGroupMessage) ([]*store.GroupMessage, error) {
	return f.groups, nil
}

func (f *fakeOAuthStore) UpdateGroup(_ context.Context, email string, _ *store.UpdateGroupMessage) (*store.GroupMessage, error) {
	f.updatedGroups = append(f.updatedGroups, email)
	return &store.GroupMessage{Email: email}, nil
}

func (f *fakeOAuthStore) RecordLastLogin(_ context.Context, user *store.UserMessage, _ time.Time) error {
	f.lastLogins = append(f.lastLogins, user.ID)
	return nil
}

func testExternalAccount(principalID int32, provider storepb.ExternalProvider) *store.ExternalAccountMessage {
	return &store.ExternalAccountMessage{
		ID:                 9,
		ResourceID:         "extacc1",
		PrincipalID:        principalID,
		Provider:           provider,
		Issuer:             "acme",
		Subject:            "sub-1",
		DisplayName:        "Alice",
		Status:             storepb.ExternalAccountStatus_EXTERNAL_ACCOUNT_STATUS_ACTIVE,
		LoginEnabled:       true,
		LoginSource:        storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_LOGIN,
		RecognitionEnabled: provider == storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
		LinkedAt:           time.Now(),
	}
}

func testOAuthIdentityProvider(srv *httptest.Server, resourceID string, mapping *storepb.FieldMapping) *store.IdentityProviderMessage {
	if mapping == nil {
		mapping = &storepb.FieldMapping{Identifier: "email", Subject: "sub", DisplayName: "name"}
	}
	return &store.IdentityProviderMessage{
		ResourceID: resourceID,
		Title:      "Acme SSO",
		Domain:     "example.com",
		Type:       storepb.IdentityProviderType_OAUTH2,
		Config: &storepb.IdentityProviderConfig{
			Config: &storepb.IdentityProviderConfig_Oauth2Config{
				Oauth2Config: &storepb.OAuth2IdentityProviderConfig{
					AuthUrl:      srv.URL + "/authorize",
					TokenUrl:     srv.URL + "/token",
					UserInfoUrl:  srv.URL + "/userinfo",
					ClientId:     "client-id",
					ClientSecret: "client-secret",
					Scopes:       []string{"openid", "email"},
					FieldMapping: mapping,
				},
			},
		},
	}
}

func testFeishuIdentityProvider(srv *httptest.Server, resourceID string) *store.IdentityProviderMessage {
	return &store.IdentityProviderMessage{
		ResourceID: resourceID,
		Title:      "Feishu",
		Type:       storepb.IdentityProviderType_FEISHU,
		Config: &storepb.IdentityProviderConfig{
			Config: &storepb.IdentityProviderConfig_FeishuConfig{
				FeishuConfig: &storepb.FeishuIdentityProviderConfig{
					AppId:       "cli_a",
					AppSecret:   "feishu-secret",
					OauthDomain: srv.URL,
					BaseDomain:  srv.URL,
					Scopes:      []string{"contact:user.email:readonly"},
				},
			},
		},
	}
}

// newTestGenericProvider serves the token and userinfo endpoints of a generic
// OAuth2 provider and reports the claims the test sets.
func newTestGenericProvider(t *testing.T, claims map[string]any) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "provider-access-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
		})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer provider-access-token", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(claims)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// newTestFeishuProvider serves the Feishu authorize host, token endpoint and
// user_info endpoint and records the token exchange body so the test can assert
// the exact request shape.
func newTestFeishuProvider(t *testing.T, userInfo map[string]any) (*httptest.Server, *map[string]any) {
	t.Helper()

	var (
		mu   sync.Mutex
		body map[string]any
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/open-apis/authen/v1/authorize", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/open-apis/authen/v2/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		mu.Lock()
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		mu.Unlock()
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
	return srv, &body
}

func newTestOAuthAuthService(store *fakeOAuthStore, stateCfg *state.State, now func() time.Time) *AuthService {
	if now == nil {
		now = time.Now
	}
	return &AuthService{
		secret:   "test-secret",
		profile:  &config.Profile{Mode: common.ReleaseModeDev},
		stateCfg: stateCfg,
		oauth:    store,
		now:      now,
	}
}

func newOAuthTestState(t *testing.T) *state.State {
	t.Helper()
	stateCfg, err := state.New(nil)
	require.NoError(t, err)
	return stateCfg
}

func setCookiesFromHeader(header http.Header) []*http.Cookie {
	return (&http.Response{Header: header}).Cookies()
}

func findSetCookie(header http.Header, name string) *http.Cookie {
	for _, cookie := range setCookiesFromHeader(header) {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func cookieHeader(cookies ...*http.Cookie) string {
	parts := make([]string, 0, len(cookies))
	for _, cookie := range cookies {
		if cookie == nil || cookie.Value == "" {
			continue
		}
		parts = append(parts, cookie.Name+"="+cookie.Value)
	}
	return strings.Join(parts, "; ")
}

func oauthStateFromAuthorizeURL(t *testing.T, authorizeURL string) string {
	t.Helper()
	parsed, err := url.Parse(authorizeURL)
	require.NoError(t, err)
	return parsed.Query().Get("state")
}

// startTestFlow runs StartOAuth and returns the parsed state and the oauth_flow
// browser cookie the response set.
func startTestFlow(ctx context.Context, t *testing.T, svc *AuthService, idpResourceID string, intent v1pb.OAuthIntent, redirect string) (stateValue string, flowCookie *http.Cookie) {
	t.Helper()
	req := connect.NewRequest(&v1pb.StartOAuthRequest{
		IdpName:  "idps/" + idpResourceID,
		Intent:   intent,
		Redirect: redirect,
	})
	resp, err := svc.StartOAuth(ctx, req)
	require.NoError(t, err)
	flowCookie = findSetCookie(resp.Header(), auth.OAuthFlowCookieName)
	require.NotNil(t, flowCookie, "StartOAuth must set the oauth_flow cookie")
	return oauthStateFromAuthorizeURL(t, resp.Msg.GetAuthorizationUrl()), flowCookie
}

func completeTestFlow(ctx context.Context, t *testing.T, svc *AuthService, flowCookie *http.Cookie, stateValue string) (*v1pb.CompleteOAuthResponse, http.Header, error) {
	t.Helper()
	req := connect.NewRequest(&v1pb.CompleteOAuthRequest{Code: "provider-code", State: stateValue})
	req.Header().Set("Cookie", cookieHeader(flowCookie))
	resp, err := svc.CompleteOAuth(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	return resp.Msg, resp.Header(), nil
}

func withSessionUser(ctx context.Context, id int, name, email string) context.Context {
	return context.WithValue(ctx, common.UserContextKey, &store.UserMessage{
		ID:    id,
		Name:  name,
		Email: email,
		Type:  storepb.PrincipalType_END_USER,
	})
}

// TestStartOAuthBuildsProviderURLAndBrowserCookie pins the server-side flow start:
// the browser only navigates to the returned URL, every OAuth parameter is set by
// the server, the redirect target stays same-origin, and the flow is bound to the
// browser through an HttpOnly cookie.
func TestStartOAuthBuildsProviderURLAndBrowserCookie(t *testing.T) {
	srv := newTestGenericProvider(t, map[string]any{"sub": "sub-1", "email": "alice@example.com", "name": "Alice"})
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	stateCfg := newOAuthTestState(t)
	fakeStore := &fakeOAuthStore{
		idp:     testOAuthIdentityProvider(srv, "acme", nil),
		setting: &storepb.WorkspaceProfileSetting{ExternalUrl: "https://mx.example.com"},
	}
	svc := newTestOAuthAuthService(fakeStore, stateCfg, func() time.Time { return now })
	ctx := context.Background()

	t.Run("login builds the authorize URL and sets the browser cookie", func(t *testing.T) {
		resp, err := svc.StartOAuth(ctx, connect.NewRequest(&v1pb.StartOAuthRequest{
			IdpName:  "idps/acme",
			Intent:   v1pb.OAuthIntent_OAUTH_INTENT_LOGIN,
			Redirect: "/lineage?tab=1",
		}))
		require.NoError(t, err)

		parsed, err := url.Parse(resp.Msg.GetAuthorizationUrl())
		require.NoError(t, err)
		query := parsed.Query()
		require.Equal(t, srv.URL+"/authorize", parsed.Scheme+"://"+parsed.Host+parsed.Path)
		require.Equal(t, "client-id", query.Get("client_id"))
		require.Equal(t, "https://mx.example.com/oauth/callback", query.Get("redirect_uri"))
		require.Equal(t, "openid email", query.Get("scope"))
		require.NotEmpty(t, query.Get("state"))
		require.NotEmpty(t, query.Get("code_challenge"))
		require.Equal(t, "S256", query.Get("code_challenge_method"))
		require.Equal(t, "code", query.Get("response_type"))

		require.Equal(t, now.Add(state.OAuthFlowTTL), resp.Msg.GetExpiresAt().AsTime())
		cookie := findSetCookie(resp.Header(), auth.OAuthFlowCookieName)
		require.NotNil(t, cookie)
		require.True(t, cookie.HttpOnly)
		require.Equal(t, "/", cookie.Path)
		require.Equal(t, now.Add(state.OAuthFlowTTL), cookie.Expires)
		require.NotEqual(t, query.Get("state"), cookie.Value, "the browser secret must not be the state in the URL")

		// A second start gets a different state and secret.
		second, err := svc.StartOAuth(ctx, connect.NewRequest(&v1pb.StartOAuthRequest{
			IdpName: "idps/acme",
			Intent:  v1pb.OAuthIntent_OAUTH_INTENT_LOGIN,
		}))
		require.NoError(t, err)
		require.NotEqual(t, query.Get("state"), oauthStateFromAuthorizeURL(t, second.Msg.GetAuthorizationUrl()))
	})

	t.Run("a missing login redirect lands on the root", func(t *testing.T) {
		stateValue, cookie := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
		flow, err := stateCfg.OAuthFlowStore.Consume(stateValue, cookie.Value, now)
		require.NoError(t, err)
		require.Equal(t, "/", flow.Redirect)
	})

	t.Run("an unsafe redirect is rejected before a flow is stored", func(t *testing.T) {
		for _, redirect := range []string{"https://evil.example.com/", "//evil.example.com/", "/\\evil.example.com/", "/\t/evil.example.com/", "lineage", "/ok\u0000"} {
			_, err := svc.StartOAuth(ctx, connect.NewRequest(&v1pb.StartOAuthRequest{
				IdpName:  "idps/acme",
				Intent:   v1pb.OAuthIntent_OAUTH_INTENT_LOGIN,
				Redirect: redirect,
			}))
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "redirect %q", redirect)
		}
	})

	t.Run("an unknown provider is not found", func(t *testing.T) {
		_, err := svc.StartOAuth(ctx, connect.NewRequest(&v1pb.StartOAuthRequest{
			IdpName: "idps/missing",
			Intent:  v1pb.OAuthIntent_OAUTH_INTENT_LOGIN,
		}))
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	})

	t.Run("the intent and provider name must be valid", func(t *testing.T) {
		_, err := svc.StartOAuth(ctx, connect.NewRequest(&v1pb.StartOAuthRequest{
			IdpName: "idps/acme",
			Intent:  v1pb.OAuthIntent_OAUTH_INTENT_UNSPECIFIED,
		}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

		_, err = svc.StartOAuth(ctx, connect.NewRequest(&v1pb.StartOAuthRequest{
			Intent: v1pb.OAuthIntent_OAUTH_INTENT_LOGIN,
		}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	t.Run("connect requires a signed-in caller and stores that principal", func(t *testing.T) {
		_, err := svc.StartOAuth(ctx, connect.NewRequest(&v1pb.StartOAuthRequest{
			IdpName: "idps/acme",
			Intent:  v1pb.OAuthIntent_OAUTH_INTENT_CONNECT,
		}))
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))

		caller := withSessionUser(ctx, 7, "Alice", "alice@example.com")
		stateValue, cookie := startTestFlow(caller, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_CONNECT, "/linked-accounts")
		flow, err := stateCfg.OAuthFlowStore.Consume(stateValue, cookie.Value, now)
		require.NoError(t, err)
		require.Equal(t, int32(7), flow.PrincipalID)
		require.Equal(t, state.OAuthIntentConnect, flow.Intent)
		require.Equal(t, "/linked-accounts", flow.Redirect)
	})

	t.Run("a provider without a stable subject mapping is refused before redirect", func(t *testing.T) {
		bad := &fakeOAuthStore{
			idp:     testOAuthIdentityProvider(srv, "bad", &storepb.FieldMapping{Identifier: "email"}),
			setting: &storepb.WorkspaceProfileSetting{ExternalUrl: "https://mx.example.com"},
		}
		_, err := newTestOAuthAuthService(bad, stateCfg, func() time.Time { return now }).StartOAuth(ctx, connect.NewRequest(&v1pb.StartOAuthRequest{
			IdpName: "idps/bad",
			Intent:  v1pb.OAuthIntent_OAUTH_INTENT_LOGIN,
		}))
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	})

	t.Run("a missing external URL is refused", func(t *testing.T) {
		noURL := &fakeOAuthStore{idp: testOAuthIdentityProvider(srv, "acme", nil), setting: &storepb.WorkspaceProfileSetting{}}
		_, err := newTestOAuthAuthService(noURL, stateCfg, func() time.Time { return now }).StartOAuth(ctx, connect.NewRequest(&v1pb.StartOAuthRequest{
			IdpName: "idps/acme",
			Intent:  v1pb.OAuthIntent_OAUTH_INTENT_LOGIN,
		}))
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	})
}

// TestCompleteOAuthGenericLogin pins the generic OAuth2 login outcome: an existing
// account signs in and gets a web session, an email match is auto-claimed
// non-destructively, and group claims sync memberships.
func TestCompleteOAuthGenericLogin(t *testing.T) {
	srv := newTestGenericProvider(t, map[string]any{"sub": "sub-1", "email": "Alice@Example.com", "name": "Alice"})
	stateCfg := newOAuthTestState(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	user := &store.UserMessage{ID: 7, Email: "alice@example.com", Name: "Alice", Type: storepb.PrincipalType_END_USER, PasswordSet: true}
	fakeStore := &fakeOAuthStore{
		idp:     testOAuthIdentityProvider(srv, "acme", nil),
		setting: &storepb.WorkspaceProfileSetting{ExternalUrl: "https://mx.example.com"},
		users:   map[int]*store.UserMessage{7: user},
	}
	svc := newTestOAuthAuthService(fakeStore, stateCfg, func() time.Time { return now })
	ctx := context.Background()

	t.Run("an existing external account signs in with a web session", func(t *testing.T) {
		fakeStore.resolveFunc = func(_ *store.ResolveOAuthLoginInput) (*store.ResolveOAuthLoginResult, error) {
			return &store.ResolveOAuthLoginResult{
				Account: testExternalAccount(7, storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP),
				User:    user,
			}, nil
		}
		stateValue, cookie := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "/lineage")
		resp, header, err := completeTestFlow(ctx, t, svc, cookie, stateValue)
		require.NoError(t, err)

		login := resp.GetLogin()
		require.NotNil(t, login)
		require.Equal(t, "/lineage", login.GetRedirect())
		require.False(t, login.GetAccountClaimed())
		require.Nil(t, login.GetAccountChoice())
		require.Equal(t, "users/7", login.GetUser().GetName())
		require.Equal(t, "alice@example.com", login.GetUser().GetEmail())

		// The identity handed to the store carries the provider-neutral key and
		// the lower-cased claim.
		require.Equal(t, storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP, fakeStore.lastResolve.Identity.Provider)
		require.Equal(t, "acme", fakeStore.lastResolve.Identity.Issuer, "a generic IdP's issuer is its resource id")
		require.Equal(t, "sub-1", fakeStore.lastResolve.Identity.Subject)
		require.Equal(t, "alice@example.com", fakeStore.lastResolve.Identity.Email)
		require.Equal(t, "Alice", fakeStore.lastResolve.Identity.DisplayName)
		require.Empty(t, fakeStore.lastResolve.Identity.Alias, "a generic IdP identity has no app-scoped alias")

		// Web session cookies are set and the flow cookie is cleared.
		require.NotNil(t, findSetCookie(header, auth.AccessTokenCookieName))
		require.NotNil(t, findSetCookie(header, auth.RefreshTokenCookieName))
		cleared := findSetCookie(header, auth.OAuthFlowCookieName)
		require.NotNil(t, cleared, "CompleteOAuth must clear the oauth_flow cookie")
		require.Empty(t, cleared.Value)
		require.Len(t, fakeStore.refreshTokens, 1)
		require.Equal(t, []int{7}, fakeStore.lastLogins)
		require.NotNil(t, login.GetUser().GetProfile().GetLastLoginTime())
	})

	t.Run("a non-destructive email claim signs in and reports it", func(t *testing.T) {
		user.EmailGenerated = false
		fakeStore.resolveFunc = func(_ *store.ResolveOAuthLoginInput) (*store.ResolveOAuthLoginResult, error) {
			return &store.ResolveOAuthLoginResult{
				Account:        testExternalAccount(7, storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP),
				User:           user,
				AccountClaimed: true,
			}, nil
		}
		stateValue, cookie := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
		resp, _, err := completeTestFlow(ctx, t, svc, cookie, stateValue)
		require.NoError(t, err)
		require.True(t, resp.GetLogin().GetAccountClaimed())
		require.Equal(t, "alice@example.com", fakeStore.lastResolve.Identity.Email)
		require.Equal(t, "/", resp.GetLogin().GetRedirect())
	})

	t.Run("group claims sync workspace group membership", func(t *testing.T) {
		grouped := newTestGenericProvider(t, map[string]any{
			"sub":    "sub-1",
			"email":  "alice@example.com",
			"name":   "Alice",
			"groups": []any{"dev"},
		})
		groupStore := &fakeOAuthStore{
			idp: testOAuthIdentityProvider(grouped, "acme", &storepb.FieldMapping{
				Identifier: "email", Subject: "sub", DisplayName: "name", Groups: "groups",
			}),
			setting: &storepb.WorkspaceProfileSetting{ExternalUrl: "https://mx.example.com"},
			users:   map[int]*store.UserMessage{7: user},
			groups:  []*store.GroupMessage{{Email: "dev", Payload: &storepb.GroupPayload{}}},
		}
		groupStore.resolveFunc = func(*store.ResolveOAuthLoginInput) (*store.ResolveOAuthLoginResult, error) {
			return &store.ResolveOAuthLoginResult{User: user}, nil
		}
		groupSvc := newTestOAuthAuthService(groupStore, stateCfg, func() time.Time { return now })
		stateValue, cookie := startTestFlow(ctx, t, groupSvc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
		_, _, err := completeTestFlow(ctx, t, groupSvc, cookie, stateValue)
		require.NoError(t, err)
		require.Equal(t, []string{"dev"}, groupStore.updatedGroups)
	})

	t.Run("the signed-in account's provider errors map onto Connect codes", func(t *testing.T) {
		tests := []struct {
			name     string
			err      error
			wantCode connect.Code
		}{
			{"inactive owner", store.ErrOAuthIdentityOwnerInactive, connect.CodePermissionDenied},
			{"email taken by another account", store.ErrOAuthEmailConflict, connect.CodeFailedPrecondition},
			{"identity changed", store.ErrOAuthIdentityChanged, connect.CodeFailedPrecondition},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				fakeStore.resolveFunc = func(*store.ResolveOAuthLoginInput) (*store.ResolveOAuthLoginResult, error) {
					return nil, test.err
				}
				stateValue, cookie := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
				_, _, err := completeTestFlow(ctx, t, svc, cookie, stateValue)
				require.Equal(t, test.wantCode, connect.CodeOf(err))
			})
		}
	})
}

// TestCompleteOAuthChoiceAndCreateAccount pins the account choice page contract:
// no match issues no session and sets the oauth_choice cookie; the choice can be
// read, bound to the signed-in caller, used to create a new account (with a
// placeholder email when the claim is unusable), or cancelled.
func TestCompleteOAuthChoiceAndCreateAccount(t *testing.T) {
	srv := newTestGenericProvider(t, map[string]any{"sub": "sub-new", "email": "New@Example.com", "name": "New User"})
	stateCfg := newOAuthTestState(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	fakeStore := &fakeOAuthStore{
		idp:     testOAuthIdentityProvider(srv, "acme", nil),
		setting: &storepb.WorkspaceProfileSetting{ExternalUrl: "https://mx.example.com"},
		users:   map[int]*store.UserMessage{},
	}
	svc := newTestOAuthAuthService(fakeStore, stateCfg, func() time.Time { return now })
	ctx := context.Background()

	stateValue, flowCookie := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "/welcome")
	resp, header, err := completeTestFlow(ctx, t, svc, flowCookie, stateValue)
	require.NoError(t, err)
	login := resp.GetLogin()
	require.NotNil(t, login)
	require.Nil(t, login.GetUser(), "a pending choice issues no user")
	choice := login.GetAccountChoice()
	require.NotNil(t, choice)
	require.NotEmpty(t, choice.GetToken())
	require.Equal(t, v1pb.ExternalProvider_EXTERNAL_PROVIDER_IDP, choice.GetProvider())
	require.Equal(t, "Acme SSO", choice.GetProviderTitle())
	require.Equal(t, "New User", choice.GetDisplayName())
	require.Equal(t, "new@example.com", choice.GetEmail())
	require.Equal(t, "/welcome", choice.GetRedirect())
	require.Equal(t, now.Add(state.OAuthChoiceTTL), choice.GetExpiresAt().AsTime())
	require.Nil(t, findSetCookie(header, auth.AccessTokenCookieName), "a pending choice must not establish a session")
	require.Nil(t, findSetCookie(header, auth.RefreshTokenCookieName))
	choiceCookie := findSetCookie(header, auth.OAuthChoiceCookieName)
	require.NotNil(t, choiceCookie)
	require.True(t, choiceCookie.HttpOnly)
	require.NotNil(t, findSetCookie(header, auth.OAuthFlowCookieName), "the flow cookie is cleared")
	require.Empty(t, findSetCookie(header, auth.OAuthFlowCookieName).Value)
	choiceToken := choice.GetToken()

	t.Run("the choice can be read only with the browser cookie", func(t *testing.T) {
		req := connect.NewRequest(&v1pb.GetOAuthAccountChoiceRequest{Token: choiceToken})
		req.Header().Set("Cookie", cookieHeader(choiceCookie))
		got, err := svc.GetOAuthAccountChoice(ctx, req)
		require.NoError(t, err)
		require.Equal(t, choiceToken, got.Msg.GetToken())
		require.Equal(t, "New User", got.Msg.GetDisplayName())
		require.Equal(t, "new@example.com", got.Msg.GetEmail())

		_, err = svc.GetOAuthAccountChoice(ctx, connect.NewRequest(&v1pb.GetOAuthAccountChoiceRequest{Token: choiceToken}))
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	})

	t.Run("binding requires a session and clears the choice cookie", func(t *testing.T) {
		req := connect.NewRequest(&v1pb.BindOAuthAccountToExistingRequest{Token: choiceToken})
		req.Header().Set("Cookie", cookieHeader(choiceCookie))
		_, err := svc.BindOAuthAccountToExisting(ctx, req)
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))

		caller := withSessionUser(ctx, 7, "Existing", "existing@example.com")
		bindReq := connect.NewRequest(&v1pb.BindOAuthAccountToExistingRequest{Token: choiceToken})
		bindReq.Header().Set("Cookie", cookieHeader(choiceCookie))
		bound, err := svc.BindOAuthAccountToExisting(caller, bindReq)
		require.NoError(t, err)
		require.Equal(t, int32(7), fakeStore.lastBind.PrincipalID)
		require.Equal(t, "sub-new", fakeStore.lastBind.Identity.Subject)
		require.Equal(t, "new@example.com", fakeStore.lastBind.Identity.Email)
		require.Equal(t, "users/7/externalAccounts/extacc1", bound.Msg.GetExternalAccount().GetName())
		require.Equal(t, "/welcome", bound.Msg.GetRedirect())
		require.Empty(t, findSetCookie(bound.Header(), auth.OAuthChoiceCookieName).Value)

		// The choice was consumed by the successful bind.
		getReq := connect.NewRequest(&v1pb.GetOAuthAccountChoiceRequest{Token: choiceToken})
		getReq.Header().Set("Cookie", cookieHeader(choiceCookie))
		_, err = svc.GetOAuthAccountChoice(ctx, getReq)
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	})

	t.Run("create refuses an authenticated caller and creates a new account otherwise", func(t *testing.T) {
		// The choice above was consumed by the bind, so start a fresh one.
		stateValue, flowCookie := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "/welcome")
		resp, header, err := completeTestFlow(ctx, t, svc, flowCookie, stateValue)
		require.NoError(t, err)
		token := resp.GetLogin().GetAccountChoice().GetToken()
		freshChoice := findSetCookie(header, auth.OAuthChoiceCookieName)

		// An authenticated caller cannot create a second account.
		signedIn := withSessionUser(ctx, 7, "Existing", "existing@example.com")
		req := connect.NewRequest(&v1pb.CreateAccountFromOAuthRequest{Token: token})
		req.Header().Set("Cookie", cookieHeader(freshChoice))
		_, err = svc.CreateAccountFromOAuth(signedIn, req)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

		createReq := connect.NewRequest(&v1pb.CreateAccountFromOAuthRequest{Token: token})
		createReq.Header().Set("Cookie", cookieHeader(freshChoice))
		created, err := svc.CreateAccountFromOAuth(ctx, createReq)
		require.NoError(t, err)
		require.Equal(t, "new@example.com", fakeStore.lastCreate.Identity.Email)
		require.Equal(t, "New User", fakeStore.lastCreate.Name)
		require.NotEmpty(t, fakeStore.lastCreate.PasswordHash, "the new account starts with a placeholder hash")
		require.Equal(t, "new@example.com", created.Msg.GetUser().GetEmail())
		require.False(t, created.Msg.GetEmailGenerated())
		require.False(t, created.Msg.GetUser().GetEmailGenerated())
		require.False(t, created.Msg.GetUser().GetPasswordSet(), "an OAuth-created account has no chosen password yet")
		require.Equal(t, "/welcome", created.Msg.GetRedirect())
		require.NotNil(t, findSetCookie(created.Header(), auth.AccessTokenCookieName))
		require.NotNil(t, findSetCookie(created.Header(), auth.RefreshTokenCookieName))
		require.Empty(t, findSetCookie(created.Header(), auth.OAuthChoiceCookieName).Value)

		// The token is single-use: a repeat finds nothing.
		repeatReq := connect.NewRequest(&v1pb.CreateAccountFromOAuthRequest{Token: token})
		repeatReq.Header().Set("Cookie", cookieHeader(freshChoice))
		_, err = svc.CreateAccountFromOAuth(ctx, repeatReq)
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	})

	t.Run("an invalid provider email yields a generated placeholder", func(t *testing.T) {
		badEmail, _ := newTestFeishuProvider(t, map[string]any{
			"name":       "Bad",
			"open_id":    "ou_bad",
			"union_id":   "on_bad",
			"tenant_key": "tenant_1",
			"email":      "not-an-email",
		})
		badStore := &fakeOAuthStore{
			idp:     testFeishuIdentityProvider(badEmail, "feishu"),
			setting: &storepb.WorkspaceProfileSetting{ExternalUrl: "https://mx.example.com"},
			users:   map[int]*store.UserMessage{},
		}
		badSvc := newTestOAuthAuthService(badStore, stateCfg, func() time.Time { return now })
		stateValue, flowCookie := startTestFlow(ctx, t, badSvc, "feishu", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
		resp, header, err := completeTestFlow(ctx, t, badSvc, flowCookie, stateValue)
		require.NoError(t, err)
		require.Equal(t, "not-an-email", resp.GetLogin().GetAccountChoice().GetEmail(), "the claim stays visible for display")
		choiceCookie := findSetCookie(header, auth.OAuthChoiceCookieName)
		createReq := connect.NewRequest(&v1pb.CreateAccountFromOAuthRequest{Token: resp.GetLogin().GetAccountChoice().GetToken()})
		createReq.Header().Set("Cookie", cookieHeader(choiceCookie))
		created, err := badSvc.CreateAccountFromOAuth(ctx, createReq)
		require.NoError(t, err)
		require.Empty(t, badStore.lastCreate.Identity.Email, "an invalid claim is never used as the account email")
		require.True(t, created.Msg.GetEmailGenerated())
		require.True(t, created.Msg.GetUser().GetEmailGenerated())
		require.Contains(t, created.Msg.GetUser().GetEmail(), "@"+oauthPlaceholderDomainForTest)
	})

	t.Run("a create-store conflict or guard maps onto Connect codes", func(t *testing.T) {
		tests := []struct {
			name     string
			err      error
			wantCode connect.Code
		}{
			{"other owner", store.ErrExternalIdentityConflict, connect.CodeAlreadyExists},
			{"no active user", store.ErrOAuthWorkspaceHasNoActiveUser, connect.CodeFailedPrecondition},
			{"email conflict", store.ErrOAuthEmailConflict, connect.CodeFailedPrecondition},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				fakeStore.createFunc = func(*store.CreateAccountFromOAuthInput) (*store.CreateAccountFromOAuthResult, error) {
					return nil, test.err
				}
				stateValue, flowCookie := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
				resp, header, err := completeTestFlow(ctx, t, svc, flowCookie, stateValue)
				require.NoError(t, err)
				choiceCookie := findSetCookie(header, auth.OAuthChoiceCookieName)
				createReq := connect.NewRequest(&v1pb.CreateAccountFromOAuthRequest{Token: resp.GetLogin().GetAccountChoice().GetToken()})
				createReq.Header().Set("Cookie", cookieHeader(choiceCookie))
				_, err = svc.CreateAccountFromOAuth(ctx, createReq)
				require.Equal(t, test.wantCode, connect.CodeOf(err))
			})
		}
	})

	t.Run("a bind conflict maps onto a Connect conflict code", func(t *testing.T) {
		fakeStore.bindFunc = func(*store.OAuthBindInput) (*store.ExternalAccountMessage, error) {
			return nil, store.ErrExternalIdentityConflict
		}
		stateValue, flowCookie := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
		resp, header, err := completeTestFlow(ctx, t, svc, flowCookie, stateValue)
		require.NoError(t, err)
		choiceCookie := findSetCookie(header, auth.OAuthChoiceCookieName)
		caller := withSessionUser(ctx, 7, "Existing", "existing@example.com")
		bindReq := connect.NewRequest(&v1pb.BindOAuthAccountToExistingRequest{Token: resp.GetLogin().GetAccountChoice().GetToken()})
		bindReq.Header().Set("Cookie", cookieHeader(choiceCookie))
		_, err = svc.BindOAuthAccountToExisting(caller, bindReq)
		require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	})

	t.Run("cancel consumes the choice and is idempotent", func(t *testing.T) {
		stateValue, flowCookie := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
		resp, header, err := completeTestFlow(ctx, t, svc, flowCookie, stateValue)
		require.NoError(t, err)
		choiceCookie := findSetCookie(header, auth.OAuthChoiceCookieName)
		token := resp.GetLogin().GetAccountChoice().GetToken()

		cancelReq := connect.NewRequest(&v1pb.CancelOAuthAccountChoiceRequest{Token: token})
		cancelReq.Header().Set("Cookie", cookieHeader(choiceCookie))
		canceled, err := svc.CancelOAuthAccountChoice(ctx, cancelReq)
		require.NoError(t, err)
		require.Empty(t, findSetCookie(canceled.Header(), auth.OAuthChoiceCookieName).Value)

		// A second cancel finds nothing and still succeeds, so the page can always
		// finish its cleanup.
		cancelAgain := connect.NewRequest(&v1pb.CancelOAuthAccountChoiceRequest{Token: token})
		cancelAgain.Header().Set("Cookie", cookieHeader(choiceCookie))
		_, err = svc.CancelOAuthAccountChoice(ctx, cancelAgain)
		require.NoError(t, err)

		// A wrong browser cannot cancel somebody else's choice.
		stateValue, flowCookie = startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
		resp, header, err = completeTestFlow(ctx, t, svc, flowCookie, stateValue)
		require.NoError(t, err)
		wrongBrowser := connect.NewRequest(&v1pb.CancelOAuthAccountChoiceRequest{Token: resp.GetLogin().GetAccountChoice().GetToken()})
		wrongBrowser.Header().Set("Cookie", "oauth_choice=not-this-browser")
		_, err = svc.CancelOAuthAccountChoice(ctx, wrongBrowser)
		require.NoError(t, err, "cancel is idempotent and does not reveal whether the token exists")
		liveChoiceCookie := findSetCookie(header, auth.OAuthChoiceCookieName)
		getReq := connect.NewRequest(&v1pb.GetOAuthAccountChoiceRequest{Token: resp.GetLogin().GetAccountChoice().GetToken()})
		getReq.Header().Set("Cookie", cookieHeader(liveChoiceCookie))
		live, err := svc.GetOAuthAccountChoice(ctx, getReq)
		require.NoError(t, err, "the wrong browser must not cancel the real browser's choice")
		require.Equal(t, resp.GetLogin().GetAccountChoice().GetToken(), live.Msg.GetToken())
	})
}

const oauthPlaceholderDomainForTest = "users.metaxisdata.invalid"

// TestCompleteOAuthConnect pins the signed-in connect intent: it binds to the
// caller, never creates a session, never auto-claims by email, and refuses a
// callback that arrives in another user's session.
func TestCompleteOAuthConnect(t *testing.T) {
	srv := newTestGenericProvider(t, map[string]any{"sub": "sub-connect", "email": "someone-else@example.com", "name": "Connect Me"})
	stateCfg := newOAuthTestState(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	fakeStore := &fakeOAuthStore{
		idp:     testOAuthIdentityProvider(srv, "acme", nil),
		setting: &storepb.WorkspaceProfileSetting{ExternalUrl: "https://mx.example.com"},
	}
	svc := newTestOAuthAuthService(fakeStore, stateCfg, func() time.Time { return now })
	ctx := context.Background()
	caller := withSessionUser(ctx, 7, "Alice", "alice@example.com")

	stateValue, cookie := startTestFlow(caller, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_CONNECT, "/linked-accounts")

	t.Run("the callback connects to the caller and sets no session cookie", func(t *testing.T) {
		resp, header, err := completeTestFlow(caller, t, svc, cookie, stateValue)
		require.NoError(t, err)
		connectOutcome := resp.GetConnect()
		require.NotNil(t, connectOutcome)
		require.Equal(t, "users/7/externalAccounts/extacc1", connectOutcome.GetExternalAccount().GetName())
		require.Equal(t, "/linked-accounts", connectOutcome.GetRedirect())
		require.Equal(t, int32(7), fakeStore.lastConnect.PrincipalID)
		require.Equal(t, "sub-connect", fakeStore.lastConnect.Identity.Subject)
		require.Equal(t, "someone-else@example.com", fakeStore.lastConnect.Identity.Email)
		require.Zero(t, fakeStore.resolveCalls, "connect must not run login resolution")
		require.Nil(t, findSetCookie(header, auth.AccessTokenCookieName))
		require.Nil(t, findSetCookie(header, auth.RefreshTokenCookieName))
		require.Empty(t, findSetCookie(header, auth.OAuthFlowCookieName).Value)
	})

	t.Run("a callback arriving in another session is refused", func(t *testing.T) {
		// A fresh flow so the state is not consumed.
		fakeStore.connectCalls = 0
		stateValue, cookie := startTestFlow(caller, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_CONNECT, "/linked-accounts")
		other := withSessionUser(ctx, 8, "Bob", "bob@example.com")
		_, _, err := completeTestFlow(other, t, svc, cookie, stateValue)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
		require.Zero(t, fakeStore.connectCalls)
	})

	t.Run("a callback without a session is refused", func(t *testing.T) {
		fakeStore.connectCalls = 0
		stateValue, cookie := startTestFlow(caller, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_CONNECT, "/linked-accounts")
		_, _, err := completeTestFlow(ctx, t, svc, cookie, stateValue)
		require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
		require.Zero(t, fakeStore.connectCalls)
	})

	t.Run("connect errors map onto Connect codes", func(t *testing.T) {
		tests := []struct {
			name     string
			err      error
			wantCode connect.Code
		}{
			{"linked to another user", store.ErrExternalIdentityConflict, connect.CodeAlreadyExists},
			{"owner inactive", store.ErrOAuthIdentityOwnerInactive, connect.CodePermissionDenied},
			{"caller inactive", store.ErrOAuthPrincipalInactive, connect.CodeUnauthenticated},
		}
		for _, test := range tests {
			t.Run(test.name, func(t *testing.T) {
				fakeStore.connectFunc = func(*store.OAuthConnectInput) (*store.ExternalAccountMessage, error) {
					return nil, test.err
				}
				stateValue, cookie := startTestFlow(caller, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_CONNECT, "/linked-accounts")
				_, _, err := completeTestFlow(caller, t, svc, cookie, stateValue)
				require.Equal(t, test.wantCode, connect.CodeOf(err))
			})
		}
	})
}

// TestCompleteOAuthFeishuMapping pins the Feishu adapter end-to-end through the
// RPC layer: the authorize URL carries Feishu's parameter names and PKCE, the
// token v3 JSON body is built by the adapter, and the resolved identity uses
// tenant_key as issuer and union_id as subject.
func TestCompleteOAuthFeishuMapping(t *testing.T) {
	t.Parallel()

	srv, tokenBody := newTestFeishuProvider(t, map[string]any{
		"name":       "Alice",
		"open_id":    "ou_1",
		"union_id":   "on_1",
		"tenant_key": "tenant_1",
		"email":      "Alice@Example.com",
	})
	stateCfg := newOAuthTestState(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	fakeStore := &fakeOAuthStore{
		idp:     testFeishuIdentityProvider(srv, "feishu"),
		setting: &storepb.WorkspaceProfileSetting{ExternalUrl: "https://mx.example.com"},
		users:   map[int]*store.UserMessage{},
	}
	svc := newTestOAuthAuthService(fakeStore, stateCfg, func() time.Time { return now })
	ctx := context.Background()
	fakeStore.resolveFunc = func(_ *store.ResolveOAuthLoginInput) (*store.ResolveOAuthLoginResult, error) {
		return &store.ResolveOAuthLoginResult{NeedsChoice: true}, nil
	}

	resp, err := svc.StartOAuth(ctx, connect.NewRequest(&v1pb.StartOAuthRequest{
		IdpName: "idps/feishu",
		Intent:  v1pb.OAuthIntent_OAUTH_INTENT_LOGIN,
	}))
	require.NoError(t, err)
	parsed, err := url.Parse(resp.Msg.GetAuthorizationUrl())
	require.NoError(t, err)
	require.Equal(t, srv.URL+"/open-apis/authen/v1/authorize", parsed.Scheme+"://"+parsed.Host+parsed.Path)
	query := parsed.Query()
	require.Equal(t, "cli_a", query.Get("client_id"))
	require.Equal(t, "https://mx.example.com/oauth/callback", query.Get("redirect_uri"))
	require.Equal(t, "code", query.Get("response_type"))
	require.Equal(t, "contact:user.email:readonly", query.Get("scope"))
	require.Equal(t, "S256", query.Get("code_challenge_method"))
	require.NotEmpty(t, query.Get("code_challenge"))

	flowCookie := findSetCookie(resp.Header(), auth.OAuthFlowCookieName)
	stateValue := oauthStateFromAuthorizeURL(t, resp.Msg.GetAuthorizationUrl())
	completed, header, err := completeTestFlow(ctx, t, svc, flowCookie, stateValue)
	require.NoError(t, err)
	require.NotNil(t, completed.GetLogin().GetAccountChoice())
	require.Equal(t, v1pb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU, completed.GetLogin().GetAccountChoice().GetProvider())
	require.Equal(t, "Feishu", completed.GetLogin().GetAccountChoice().GetProviderTitle())
	require.Equal(t, "Alice", completed.GetLogin().GetAccountChoice().GetDisplayName())
	require.Equal(t, "Alice@Example.com", completed.GetLogin().GetAccountChoice().GetEmail())
	require.NotNil(t, findSetCookie(header, auth.OAuthChoiceCookieName))

	// The Feishu token v3 request holds the authorization-code exchange body.
	require.Equal(t, "authorization_code", (*tokenBody)["grant_type"])
	require.Equal(t, "cli_a", (*tokenBody)["client_id"])
	require.Equal(t, "feishu-secret", (*tokenBody)["client_secret"])
	require.Equal(t, "provider-code", (*tokenBody)["code"])
	require.Equal(t, "https://mx.example.com/oauth/callback", (*tokenBody)["redirect_uri"])
	require.NotEmpty(t, (*tokenBody)["code_verifier"])

	identity := fakeStore.lastResolve.Identity
	require.Equal(t, storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU, identity.Provider)
	require.Equal(t, "tenant_1", identity.Issuer)
	require.Equal(t, "on_1", identity.Subject)
	require.Equal(t, "cli_a", identity.AppID)
	require.Equal(t, "open_id", identity.AliasKind)
	require.Equal(t, "ou_1", identity.Alias)
	require.Equal(t, "Alice", identity.DisplayName)
	require.Equal(t, "alice@example.com", identity.Email)
}

// TestCompleteOAuthTestIntent pins the provider-connectivity test outcome: the
// resolved identity is reported, no account is resolved or connected, and no
// session is issued.
func TestCompleteOAuthTestIntent(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	t.Run("generic idp", func(t *testing.T) {
		t.Parallel()

		srv := newTestGenericProvider(t, map[string]any{"sub": "sub-1", "email": "alice@example.com", "name": "Alice"})
		stateCfg := newOAuthTestState(t)
		fakeStore := &fakeOAuthStore{
			idp:     testOAuthIdentityProvider(srv, "acme", nil),
			setting: &storepb.WorkspaceProfileSetting{ExternalUrl: "https://mx.example.com"},
		}
		svc := newTestOAuthAuthService(fakeStore, stateCfg, func() time.Time { return now })
		flow, browserSecret, err := stateCfg.OAuthFlowStore.Create(state.OAuthFlowInput{
			IDPResourceID: "acme",
			Provider:      storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP,
			Intent:        state.OAuthIntentTest,
			PrincipalID:   1,
		}, now)
		require.NoError(t, err)

		resp, header, err := completeTestFlow(context.Background(), t, svc, &http.Cookie{Name: auth.OAuthFlowCookieName, Value: browserSecret}, flow.State)
		require.NoError(t, err)
		userInfo := resp.GetTest().GetUserInfo()
		require.NotNil(t, userInfo)
		require.Equal(t, "alice@example.com", userInfo.GetIdentifier())
		require.Equal(t, "sub-1", userInfo.GetSubject())
		require.Equal(t, "Alice", userInfo.GetDisplayName())
		require.Zero(t, fakeStore.resolveCalls)
		require.Zero(t, fakeStore.connectCalls)
		require.Nil(t, findSetCookie(header, auth.AccessTokenCookieName))
		require.Nil(t, findSetCookie(header, auth.RefreshTokenCookieName))
		require.Empty(t, findSetCookie(header, auth.OAuthFlowCookieName).Value)
	})

	t.Run("feishu", func(t *testing.T) {
		t.Parallel()

		srv, _ := newTestFeishuProvider(t, map[string]any{
			"name":       "Alice",
			"open_id":    "ou_1",
			"union_id":   "on_1",
			"tenant_key": "tenant_1",
			"email":      "alice@example.com",
		})
		stateCfg := newOAuthTestState(t)
		fakeStore := &fakeOAuthStore{
			idp:     testFeishuIdentityProvider(srv, "feishu"),
			setting: &storepb.WorkspaceProfileSetting{ExternalUrl: "https://mx.example.com"},
		}
		svc := newTestOAuthAuthService(fakeStore, stateCfg, func() time.Time { return now })
		flow, browserSecret, err := stateCfg.OAuthFlowStore.Create(state.OAuthFlowInput{
			IDPResourceID: "feishu",
			Provider:      storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
			Intent:        state.OAuthIntentTest,
			PrincipalID:   1,
		}, now)
		require.NoError(t, err)

		resp, _, err := completeTestFlow(context.Background(), t, svc, &http.Cookie{Name: auth.OAuthFlowCookieName, Value: browserSecret}, flow.State)
		require.NoError(t, err)
		userInfo := resp.GetTest().GetUserInfo()
		require.NotNil(t, userInfo)
		require.Equal(t, "alice@example.com", userInfo.GetIdentifier())
		require.Equal(t, "on_1", userInfo.GetSubject(), "the bound identity is the union_id")
	})
}

// TestCompleteOAuthFlowBindingAndExpiry pins the browser binding and single-use
// properties of the pending flow: a callback for another browser is refused
// without consuming the flow, a consumed state cannot be replayed, and an
// expired flow is refused.
func TestCompleteOAuthFlowBindingAndExpiry(t *testing.T) {
	srv := newTestGenericProvider(t, map[string]any{"sub": "sub-1", "email": "alice@example.com", "name": "Alice"})
	stateCfg := newOAuthTestState(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	user := &store.UserMessage{ID: 7, Email: "alice@example.com", Name: "Alice", Type: storepb.PrincipalType_END_USER}
	fakeStore := &fakeOAuthStore{
		idp:     testOAuthIdentityProvider(srv, "acme", nil),
		setting: &storepb.WorkspaceProfileSetting{ExternalUrl: "https://mx.example.com"},
		users:   map[int]*store.UserMessage{7: user},
	}
	fakeStore.resolveFunc = func(*store.ResolveOAuthLoginInput) (*store.ResolveOAuthLoginResult, error) {
		return &store.ResolveOAuthLoginResult{User: user}, nil
	}
	svc := newTestOAuthAuthService(fakeStore, stateCfg, func() time.Time { return now })
	ctx := context.Background()

	t.Run("a callback without the browser cookie is refused", func(t *testing.T) {
		stateValue, _ := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
		req := connect.NewRequest(&v1pb.CompleteOAuthRequest{Code: "provider-code", State: stateValue})
		_, err := svc.CompleteOAuth(ctx, req)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	})

	t.Run("a wrong cookie does not consume the flow", func(t *testing.T) {
		stateValue, cookie := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
		_, _, err := completeTestFlow(ctx, t, svc, &http.Cookie{Name: auth.OAuthFlowCookieName, Value: "another-browser"}, stateValue)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

		// The real browser can still complete its flow.
		resp, _, err := completeTestFlow(ctx, t, svc, cookie, stateValue)
		require.NoError(t, err)
		require.NotNil(t, resp.GetLogin())
	})

	t.Run("a state can be completed only once", func(t *testing.T) {
		stateValue, cookie := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
		_, _, err := completeTestFlow(ctx, t, svc, cookie, stateValue)
		require.NoError(t, err)
		_, _, err = completeTestFlow(ctx, t, svc, cookie, stateValue)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	})

	t.Run("an expired flow is refused", func(t *testing.T) {
		stateValue, cookie := startTestFlow(ctx, t, svc, "acme", v1pb.OAuthIntent_OAUTH_INTENT_LOGIN, "")
		svc.now = func() time.Time { return now.Add(state.OAuthFlowTTL + time.Second) }
		defer func() { svc.now = func() time.Time { return now } }()
		_, _, err := completeTestFlow(ctx, t, svc, cookie, stateValue)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	})

	t.Run("the request requires code and state", func(t *testing.T) {
		_, err := svc.CompleteOAuth(ctx, connect.NewRequest(&v1pb.CompleteOAuthRequest{Code: "provider-code"}))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
}

func TestValidateOAuthRedirect(t *testing.T) {
	t.Parallel()

	for _, valid := range []string{"", "/", "/lineage", "/lineage?tab=1", "/oauth/authorize?client_id=x"} {
		got, err := validateOAuthRedirect(valid)
		require.NoError(t, err, "redirect %q", valid)
		require.Equal(t, valid, got)
	}
	for _, invalid := range []string{
		"https://evil.example.com/",
		"http://evil.example.com/",
		"//evil.example.com/",
		"/\\evil.example.com/",
		"/\t/evil.example.com/",
		"/\n/evil.example.com/",
		"/\r/evil.example.com/",
		"/\u0000/evil.example.com/",
		"instances",
		"/" + strings.Repeat("a", maxOAuthRedirectBytes),
	} {
		_, err := validateOAuthRedirect(invalid)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "redirect %q", invalid)
	}
}

func TestGenericIDPEmailDerivation(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		identifier string
		want       string
	}{
		{"an address claim is used", "Alice@Example.com", "alice@example.com"},
		{"a non-address identifier is not synthesized into an address", "alice", ""},
		{"no usable email is empty", "", ""},
		{"an invalid address with an @ is not appended to", "bad@", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, genericIDPEmail(&storepb.IdentityProviderUserInfo{Identifier: tc.identifier}))
		})
	}
}

func TestNewOAuthAccountName(t *testing.T) {
	t.Parallel()

	require.Equal(t, "Provider Name", newOAuthAccountName(state.OAuthChoiceIdentity{DisplayName: "Provider Name", Email: "local@example.com"}))
	require.Equal(t, "local", newOAuthAccountName(state.OAuthChoiceIdentity{Email: "local@example.com"}))
	require.Equal(t, "用户", newOAuthAccountName(state.OAuthChoiceIdentity{}))
	long := strings.Repeat("a", maxUserTitleBytes+10)
	require.Len(t, newOAuthAccountName(state.OAuthChoiceIdentity{DisplayName: long}), maxUserTitleBytes)
}
