//go:build integration

package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/Ranxy/metaxisdata/backend/common"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/generated-go/v1/v1connect"
	integrationenv "github.com/Ranxy/metaxisdata/backend/test/integration/env"
)

// fakeIdentityProvider is a stand-in for an OAuth2 identity provider: its
// authorize endpoint redirects back with a code and echoes the state, its token
// endpoint hands out an access token, and its userinfo endpoint reports whatever
// claims the test sets, so one test can act as several people.
type fakeIdentityProvider struct {
	srv *httptest.Server

	mu     sync.Mutex
	claims map[string]any
	// The client credentials the token endpoint last received, so a test can prove
	// which secret the server actually presented rather than only that the call
	// succeeded.
	lastClientID     string
	lastClientSecret string
	// The browser-side flow facts the authorize endpoint received, so a test can
	// prove the server built the URL itself with PKCE.
	lastState               string
	lastCodeChallenge       string
	lastCodeChallengeMethod string
}

func newFakeIdentityProvider(t *testing.T) *fakeIdentityProvider {
	t.Helper()

	provider := &fakeIdentityProvider{}
	mux := http.NewServeMux()
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		provider.mu.Lock()
		provider.lastState = query.Get("state")
		provider.lastCodeChallenge = query.Get("code_challenge")
		provider.lastCodeChallengeMethod = query.Get("code_challenge_method")
		provider.mu.Unlock()
		redirect, err := url.Parse(query.Get("redirect_uri"))
		require.NoError(t, err)
		target := redirect.Query()
		target.Set("code", "fake-authorization-code")
		if state := query.Get("state"); state != "" {
			target.Set("state", state)
		}
		redirect.RawQuery = target.Encode()
		http.Redirect(w, r, redirect.String(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		values, err := url.ParseQuery(string(body))
		require.NoError(t, err)
		// The default auth style puts the credentials in the body; a provider
		// configured for IN_HEADER would present them as basic authorization.
		clientID, clientSecret := values.Get("client_id"), values.Get("client_secret")
		if basicID, basicSecret, ok := r.BasicAuth(); ok {
			clientID, clientSecret = basicID, basicSecret
		}
		provider.mu.Lock()
		provider.lastClientID, provider.lastClientSecret = clientID, clientSecret
		provider.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "fake-access-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
		})
	})
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, _ *http.Request) {
		provider.mu.Lock()
		claims := provider.claims
		provider.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(claims)
	})
	provider.srv = httptest.NewServer(mux)
	t.Cleanup(provider.srv.Close)
	return provider
}

// presentedClientSecret is the client secret the token endpoint last received.
func (p *fakeIdentityProvider) presentedClientSecret() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lastClientSecret
}

// setClaims makes the provider report the given person.
func (p *fakeIdentityProvider) setClaims(subject, email string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.claims = map[string]any{"sub": subject, "email": email, "name": "SSO " + subject}
}

// ensureIntegrationExternalURL sets the workspace's external URL for the duration
// of one test: the OAuth flow builds its callback URL from it, so the flow cannot
// run without one.
func ensureIntegrationExternalURL(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, client v1connect.SettingServiceClient, adminToken string) {
	t.Helper()

	previous, err := client.GetWorkspaceProfileSetting(ctx, connect.NewRequest(&v1pb.GetWorkspaceProfileSettingRequest{}))
	require.NoError(t, err)
	if previous.Msg.GetExternalUrl() != "" {
		return
	}
	_, err = client.UpdateWorkspaceProfileSetting(ctx, withToken(adminToken, &v1pb.UpdateWorkspaceProfileSettingRequest{
		Setting:    &v1pb.WorkspaceProfileSetting{ExternalUrl: env.BaseURL},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"external_url"}},
	}))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, restoreErr := client.UpdateWorkspaceProfileSetting(context.Background(), withToken(adminToken, &v1pb.UpdateWorkspaceProfileSettingRequest{
			Setting:    &v1pb.WorkspaceProfileSetting{ExternalUrl: previous.Msg.GetExternalUrl()},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"external_url"}},
		}))
		require.NoError(t, restoreErr)
	})
}

// registerIntegrationIdentityProvider configures an identity provider pointing at
// the stand-in provider, through the admin API the way an operator would.
func registerIntegrationIdentityProvider(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, provider *fakeIdentityProvider, resourceID string, mapping *storepb.FieldMapping, adminToken string) {
	t.Helper()

	httpClient := &http.Client{Timeout: 15 * time.Second}
	client := v1connect.NewIdentityProviderServiceClient(httpClient, env.BaseURL)
	_, err := client.CreateIdentityProvider(ctx, withToken(adminToken, &v1pb.CreateIdentityProviderRequest{
		IdentityProviderId: resourceID,
		IdentityProvider: &v1pb.IdentityProvider{
			Title:  "Integration SSO",
			Domain: "example.com",
			Type:   v1pb.IdentityProviderType_OAUTH2,
			Config: &v1pb.IdentityProviderConfig{
				Config: &v1pb.IdentityProviderConfig_Oauth2Config{
					Oauth2Config: &v1pb.OAuth2IdentityProviderConfig{
						AuthUrl:      provider.srv.URL + "/authorize",
						TokenUrl:     provider.srv.URL + "/token",
						UserInfoUrl:  provider.srv.URL + "/userinfo",
						ClientId:     "integration-client",
						ClientSecret: "integration-secret",
						FieldMapping: &v1pb.FieldMapping{
							Identifier:  mapping.GetIdentifier(),
							DisplayName: mapping.GetDisplayName(),
							Phone:       mapping.GetPhone(),
							Subject:     mapping.GetSubject(),
							Groups:      mapping.GetGroups(),
						},
					},
				},
			},
		},
	}))
	require.NoError(t, err)

	t.Cleanup(func() {
		_, _ = client.DeleteIdentityProvider(context.Background(), withToken(adminToken, &v1pb.DeleteIdentityProviderRequest{
			Name: "idps/" + resourceID,
		}))
	})
}

// newOAuthJarClient returns a client with its own cookie jar, so the browser-bound
// oauth_flow and oauth_choice cookies and the web session cookies travel as a
// browser would send them.
func newOAuthJarClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	client := &http.Client{Timeout: 15 * time.Second, Jar: jar}
	t.Cleanup(client.CloseIdleConnections)
	return client
}

func responseCookie(header http.Header, name string) *http.Cookie {
	for _, cookie := range (&http.Response{Header: header}).Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

// followFakeAuthorize navigates to the provider authorize URL without following
// the callback redirect, and returns the code and state the provider echoed in
// the callback Location.
func followFakeAuthorize(t *testing.T, authorizeURL string) (code, state string) {
	t.Helper()
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Get(authorizeURL)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusFound, resp.StatusCode)
	location, err := url.Parse(resp.Header.Get("Location"))
	require.NoError(t, err)
	return location.Query().Get("code"), location.Query().Get("state")
}

// startIntegrationOAuth runs StartOAuth as a browser would: the returned client
// call stores the oauth_flow cookie in authClient's jar.
func startIntegrationOAuth(ctx context.Context, t *testing.T, authClient v1connect.AuthServiceClient, idpResourceID, redirect string) *v1pb.StartOAuthResponse {
	t.Helper()
	resp, err := authClient.StartOAuth(ctx, connect.NewRequest(&v1pb.StartOAuthRequest{
		IdpName:  "idps/" + idpResourceID,
		Intent:   v1pb.OAuthIntent_OAUTH_INTENT_LOGIN,
		Redirect: redirect,
	}))
	require.NoError(t, err)
	return resp.Msg
}

// completeIntegrationOAuth follows the fake provider authorize redirect and calls
// CompleteOAuth with the same jar-carrying client.
func completeIntegrationOAuth(ctx context.Context, t *testing.T, authClient v1connect.AuthServiceClient, start *v1pb.StartOAuthResponse) (*v1pb.CompleteOAuthResponse, error) {
	t.Helper()
	code, state := followFakeAuthorize(t, start.GetAuthorizationUrl())
	resp, err := authClient.CompleteOAuth(ctx, connect.NewRequest(&v1pb.CompleteOAuthRequest{
		Code:  code,
		State: state,
	}))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

// loginViaIntegrationIdentityProvider runs one complete OAuth login end to end:
// start the flow, let the provider redirect back, and complete it.
func loginViaIntegrationIdentityProvider(ctx context.Context, t *testing.T, authClient v1connect.AuthServiceClient, idpResourceID string) (*v1pb.CompleteOAuthResponse, error) {
	t.Helper()
	resp, err := authClient.StartOAuth(ctx, connect.NewRequest(&v1pb.StartOAuthRequest{
		IdpName: "idps/" + idpResourceID,
		Intent:  v1pb.OAuthIntent_OAUTH_INTENT_LOGIN,
	}))
	if err != nil {
		return nil, err
	}
	code, state := followFakeAuthorize(t, resp.Msg.GetAuthorizationUrl())
	completed, err := authClient.CompleteOAuth(ctx, connect.NewRequest(&v1pb.CompleteOAuthRequest{
		Code:  code,
		State: state,
	}))
	if err != nil {
		return nil, err
	}
	return completed.Msg, nil
}

type externalAccountRow struct {
	provider           int16
	issuer             string
	principalID        int32
	loginEnabled       bool
	loginSource        int16
	recognitionEnabled bool
}

func readExternalAccountRow(ctx context.Context, t *testing.T, env *integrationenv.ServiceEnv, subject string) externalAccountRow {
	t.Helper()
	var row externalAccountRow
	err := env.Store.GetDB().QueryRowContext(ctx, `
		SELECT provider, issuer, principal_id, login_enabled, COALESCE(login_source, 0), recognition_enabled
		FROM external_account WHERE subject = $1 AND status = 1`, subject).Scan(
		&row.provider, &row.issuer, &row.principalID, &row.loginEnabled, &row.loginSource, &row.recognitionEnabled)
	require.NoError(t, err)
	return row
}

// TestOAuthLoginFlowRealServerIntegration pins the unified OAuth resolution order
// against a running server and a stand-in provider: an unknown identity asks for
// an account choice, a provider email matching an active end user is auto-claimed
// non-destructively, a service account's address is refused, and a deactivated
// account's external identity cannot sign in again.
func TestOAuthLoginFlowRealServerIntegration(t *testing.T) {
	// Not parallel: this test registers an identity provider and edits
	// workspace-wide settings on the shared server.
	ctx := context.Background()
	env := sharedPostgresServiceEnvNoReset(t)
	httpClient := &http.Client{Timeout: 15 * time.Second}
	adminToken := env.AdminToken()
	userClient := v1connect.NewUserServiceClient(httpClient, env.BaseURL)
	settingClient := v1connect.NewSettingServiceClient(httpClient, env.BaseURL)

	ensureIntegrationExternalURL(ctx, t, env, settingClient, adminToken)

	provider := newFakeIdentityProvider(t)
	idpResourceID := fmt.Sprintf("oauth-it-%d", time.Now().UnixNano())
	registerIntegrationIdentityProvider(ctx, t, env, provider, idpResourceID, &storepb.FieldMapping{
		Identifier:  "email",
		Subject:     "sub",
		DisplayName: "name",
	}, adminToken)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	const password = "Integration-Pass-1!"

	t.Run("an unknown identity asks for an account choice and creates an account", func(t *testing.T) {
		authHTTP := newOAuthJarClient(t)
		authClient := v1connect.NewAuthServiceClient(authHTTP, env.BaseURL)

		subject := "oauth-new-" + suffix
		email := fmt.Sprintf("oauth-new-%s@example.com", suffix)
		provider.setClaims(subject, email)

		start := startIntegrationOAuth(ctx, t, authClient, idpResourceID, "/welcome")
		completed, err := completeIntegrationOAuth(ctx, t, authClient, start)
		require.NoError(t, err)
		choice := completed.GetLogin().GetAccountChoice()
		require.NotNil(t, choice, "an unknown identity must not sign in silently or create an account")
		require.Nil(t, completed.GetLogin().GetUser())
		require.Equal(t, email, choice.GetEmail())
		require.Equal(t, "SSO "+subject, choice.GetDisplayName())
		require.Equal(t, "/welcome", choice.GetRedirect())

		// The oauth_choice cookie is in the jar; creating the account uses the same
		// browser session and establishes the web session.
		created, err := authClient.CreateAccountFromOAuth(ctx, connect.NewRequest(&v1pb.CreateAccountFromOAuthRequest{Token: choice.GetToken()}))
		require.NoError(t, err)
		require.Equal(t, email, created.Msg.GetUser().GetEmail())
		require.False(t, created.Msg.GetEmailGenerated())
		require.False(t, created.Msg.GetUser().GetPasswordSet(), "an OAuth-created account has no chosen password")
		require.Equal(t, "/welcome", created.Msg.GetRedirect())
		require.Equal(t, v1pb.UserType_END_USER, created.Msg.GetUser().GetUserType())

		// The web session cookie works without a bearer token.
		authedUserClient := v1connect.NewUserServiceClient(authHTTP, env.BaseURL)
		current, err := authedUserClient.GetCurrentUser(ctx, connect.NewRequest(&emptypb.Empty{}))
		require.NoError(t, err)
		require.Equal(t, created.Msg.GetUser().GetName(), current.Msg.GetName())

		row := readExternalAccountRow(ctx, t, env, subject)
		require.Equal(t, int16(storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP), row.provider)
		require.Equal(t, idpResourceID, row.issuer)
		require.True(t, row.loginEnabled)
		require.Equal(t, int16(storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_LOGIN), row.loginSource)
		require.False(t, row.recognitionEnabled, "a generic IdP account has no recognition surface")

		// A later login resolves the same account through the external account.
		againClient := v1connect.NewAuthServiceClient(newOAuthJarClient(t), env.BaseURL)
		login, err := loginViaIntegrationIdentityProvider(ctx, t, againClient, idpResourceID)
		require.NoError(t, err)
		require.Nil(t, login.GetLogin().GetAccountChoice())
		require.Equal(t, created.Msg.GetUser().GetName(), login.GetLogin().GetUser().GetName())
		require.False(t, login.GetLogin().GetAccountClaimed())
	})

	t.Run("a pending choice binds to an existing account after sign-in", func(t *testing.T) {
		email := fmt.Sprintf("oauth-bind-%s@example.com", suffix)
		created, err := userClient.CreateUser(ctx, withToken(adminToken, &v1pb.CreateUserRequest{
			User: &v1pb.User{
				Email:    email,
				Title:    "Choice binder",
				Password: password,
				UserType: v1pb.UserType_END_USER,
			},
		}))
		require.NoError(t, err)
		principalID, err := common.GetUserID(created.Msg.GetName())
		require.NoError(t, err)

		subject := "oauth-bind-" + suffix
		provider.setClaims(subject, fmt.Sprintf("oauth-bind-unmatched-%s@example.com", suffix))
		authHTTP := newOAuthJarClient(t)
		authClient := v1connect.NewAuthServiceClient(authHTTP, env.BaseURL)
		start := startIntegrationOAuth(ctx, t, authClient, idpResourceID, "/welcome")
		code, state := followFakeAuthorize(t, start.GetAuthorizationUrl())
		completedResp, err := authClient.CompleteOAuth(ctx, connect.NewRequest(&v1pb.CompleteOAuthRequest{
			Code:  code,
			State: state,
		}))
		require.NoError(t, err)
		completed := completedResp.Msg
		choice := completed.GetLogin().GetAccountChoice()
		require.NotNil(t, choice)
		choiceCookie := responseCookie(completedResp.Header(), "oauth_choice")
		require.NotNil(t, choiceCookie)

		// The visitor proves ownership of the existing account in the same browser;
		// the oauth_choice cookie stays in the jar for the bind call.
		_, err = authClient.Login(ctx, connect.NewRequest(&v1pb.LoginRequest{
			Email:    email,
			Password: password,
			Web:      true,
		}))
		require.NoError(t, err)
		bound, err := authClient.BindOAuthAccountToExisting(ctx, connect.NewRequest(&v1pb.BindOAuthAccountToExistingRequest{
			Token: choice.GetToken(),
		}))
		require.NoError(t, err)
		require.Equal(t, "/welcome", bound.Msg.GetRedirect())
		require.Equal(t, v1pb.ExternalProvider_EXTERNAL_PROVIDER_IDP, bound.Msg.GetExternalAccount().GetProvider())

		// The session that proved ownership is still alive.
		authedUserClient := v1connect.NewUserServiceClient(authHTTP, env.BaseURL)
		current, err := authedUserClient.GetCurrentUser(ctx, connect.NewRequest(&emptypb.Empty{}))
		require.NoError(t, err)
		require.Equal(t, created.Msg.GetName(), current.Msg.GetName())

		row := readExternalAccountRow(ctx, t, env, subject)
		require.Equal(t, int32(principalID), row.principalID)
		require.True(t, row.loginEnabled, "binding proves ownership and enables sign-in")
		require.Equal(t, int16(storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_BIND), row.loginSource)
		require.False(t, row.recognitionEnabled, "a generic IdP account has no recognition surface")

		plainClient := &http.Client{Timeout: 15 * time.Second}
		plainAuthClient := v1connect.NewAuthServiceClient(plainClient, env.BaseURL)
		replay := connect.NewRequest(&v1pb.GetOAuthAccountChoiceRequest{
			Token: choice.GetToken(),
		})
		replay.Header().Set("Cookie", "oauth_choice="+choiceCookie.Value)
		_, err = plainAuthClient.GetOAuthAccountChoice(ctx, replay)
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "the bind consumes the choice")
	})

	t.Run("an email matching an existing end user is auto-claimed non-destructively", func(t *testing.T) {
		email := fmt.Sprintf("oauth-claim-%s@example.com", suffix)
		created, err := userClient.CreateUser(ctx, withToken(adminToken, &v1pb.CreateUserRequest{
			User: &v1pb.User{
				Email:    email,
				Title:    "Pre-provisioned member",
				Password: password,
				UserType: v1pb.UserType_END_USER,
			},
		}))
		require.NoError(t, err)

		oldToken, err := env.LoginAs(ctx, email, password)
		require.NoError(t, err)

		subject := "oauth-claim-" + suffix
		provider.setClaims(subject, strings.ToUpper(email))
		authHTTP := newOAuthJarClient(t)
		authClient := v1connect.NewAuthServiceClient(authHTTP, env.BaseURL)
		start := startIntegrationOAuth(ctx, t, authClient, idpResourceID, "")
		login, err := completeIntegrationOAuth(ctx, t, authClient, start)
		require.NoError(t, err)
		require.True(t, login.GetLogin().GetAccountClaimed(), "the email match must be reported as a claim")
		require.Equal(t, created.Msg.GetName(), login.GetLogin().GetUser().GetName())
		require.Equal(t, email, login.GetLogin().GetUser().GetEmail())

		// Non-destructive: the password still works, the old session is alive, and
		// the account keeps its name and email.
		_, err = env.LoginAs(ctx, email, password)
		require.NoError(t, err, "auto-claim must not change the password")
		_, err = userClient.GetCurrentUser(ctx, withToken(oldToken, &emptypb.Empty{}))
		require.NoError(t, err, "auto-claim must not invalidate existing sessions")

		row := readExternalAccountRow(ctx, t, env, subject)
		require.Equal(t, int16(storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_CLAIM), row.loginSource)
		require.Equal(t, int16(storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP), row.provider)
	})

	t.Run("a provider email belonging to a service account is refused", func(t *testing.T) {
		serviceEmail := fmt.Sprintf("oauth-service-%s@example.com", suffix)
		_, err := userClient.CreateUser(ctx, withToken(adminToken, &v1pb.CreateUserRequest{
			User: &v1pb.User{
				Email:    serviceEmail,
				Title:    "Integration service account",
				UserType: v1pb.UserType_SERVICE_ACCOUNT,
			},
		}))
		require.NoError(t, err)

		subject := "oauth-service-" + suffix
		provider.setClaims(subject, serviceEmail)
		authClient := v1connect.NewAuthServiceClient(newOAuthJarClient(t), env.BaseURL)
		start := startIntegrationOAuth(ctx, t, authClient, idpResourceID, "")
		_, err = completeIntegrationOAuth(ctx, t, authClient, start)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "unexpected error: %v", err)

		var count int
		require.NoError(t, env.Store.GetDB().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM external_account WHERE subject = $1`, subject).Scan(&count))
		require.Zero(t, count, "no external account may be created for a service account's email")
	})

	t.Run("a deactivated account's external identity cannot sign in again", func(t *testing.T) {
		email := fmt.Sprintf("oauth-deactivated-%s@example.com", suffix)
		subject := "oauth-deactivated-" + suffix
		created, err := userClient.CreateUser(ctx, withToken(adminToken, &v1pb.CreateUserRequest{
			User: &v1pb.User{
				Email:    email,
				Title:    "Soon deactivated",
				Password: password,
				UserType: v1pb.UserType_END_USER,
			},
		}))
		require.NoError(t, err)

		provider.setClaims(subject, email)
		firstClient := v1connect.NewAuthServiceClient(newOAuthJarClient(t), env.BaseURL)
		start := startIntegrationOAuth(ctx, t, firstClient, idpResourceID, "")
		_, err = completeIntegrationOAuth(ctx, t, firstClient, start)
		require.NoError(t, err)

		_, err = userClient.DeleteUser(ctx, withToken(adminToken, &v1pb.DeleteUserRequest{Name: created.Msg.GetName()}))
		require.NoError(t, err)

		laterClient := v1connect.NewAuthServiceClient(newOAuthJarClient(t), env.BaseURL)
		start = startIntegrationOAuth(ctx, t, laterClient, idpResourceID, "")
		_, err = completeIntegrationOAuth(ctx, t, laterClient, start)
		require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "unexpected error: %v", err)

		// The login-enabled external account is retained for a possible Undelete, so
		// a new account is not created at the same key.
		var count int
		require.NoError(t, env.Store.GetDB().QueryRowContext(ctx,
			`SELECT COUNT(*) FROM external_account WHERE subject = $1 AND status = 1`, subject).Scan(&count))
		require.Equal(t, 1, count)
	})
}

// TestOAuthConnectRealServerIntegration pins the signed-in connect intent: the
// external account is attached to the caller and the provider email never claims
// another account.
func TestOAuthConnectRealServerIntegration(t *testing.T) {
	// Not parallel: this test registers an identity provider and edits
	// workspace-wide settings on the shared server.
	ctx := context.Background()
	env := sharedPostgresServiceEnvNoReset(t)
	httpClient := &http.Client{Timeout: 15 * time.Second}
	adminToken := env.AdminToken()
	userClient := v1connect.NewUserServiceClient(httpClient, env.BaseURL)
	settingClient := v1connect.NewSettingServiceClient(httpClient, env.BaseURL)

	ensureIntegrationExternalURL(ctx, t, env, settingClient, adminToken)

	provider := newFakeIdentityProvider(t)
	idpResourceID := fmt.Sprintf("oauth-connect-%d", time.Now().UnixNano())
	registerIntegrationIdentityProvider(ctx, t, env, provider, idpResourceID, &storepb.FieldMapping{
		Identifier:  "email",
		Subject:     "sub",
		DisplayName: "name",
	}, adminToken)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	const password = "Integration-Pass-1!"

	callerEmail := fmt.Sprintf("oauth-connector-%s@example.com", suffix)
	_, err := userClient.CreateUser(ctx, withToken(adminToken, &v1pb.CreateUserRequest{
		User: &v1pb.User{Email: callerEmail, Title: "Connector", Password: password, UserType: v1pb.UserType_END_USER},
	}))
	require.NoError(t, err)
	otherEmail := fmt.Sprintf("oauth-other-%s@example.com", suffix)
	_, err = userClient.CreateUser(ctx, withToken(adminToken, &v1pb.CreateUserRequest{
		User: &v1pb.User{Email: otherEmail, Title: "Other", Password: password, UserType: v1pb.UserType_END_USER},
	}))
	require.NoError(t, err)

	// The provider reports the OTHER member's address for a new subject: connect
	// must attach the identity to the caller, never claim the other account.
	subject := "oauth-connect-" + suffix
	provider.setClaims(subject, otherEmail)

	callerToken, err := env.LoginAs(ctx, callerEmail, password)
	require.NoError(t, err)
	authHTTP := newOAuthJarClient(t)
	authClient := v1connect.NewAuthServiceClient(authHTTP, env.BaseURL)

	startResp, err := authClient.StartOAuth(ctx, withToken(callerToken, &v1pb.StartOAuthRequest{
		IdpName:  "idps/" + idpResourceID,
		Intent:   v1pb.OAuthIntent_OAUTH_INTENT_CONNECT,
		Redirect: "/linked-accounts",
	}))
	require.NoError(t, err)
	code, state := followFakeAuthorize(t, startResp.Msg.GetAuthorizationUrl())
	connected, err := authClient.CompleteOAuth(ctx, withToken(callerToken, &v1pb.CompleteOAuthRequest{Code: code, State: state}))
	require.NoError(t, err)

	outcome := connected.Msg.GetConnect()
	require.NotNil(t, outcome)
	require.Equal(t, "/linked-accounts", outcome.GetRedirect())
	require.Equal(t, v1pb.ExternalProvider_EXTERNAL_PROVIDER_IDP, outcome.GetExternalAccount().GetProvider())
	require.Contains(t, outcome.GetExternalAccount().GetName(), "/externalAccounts/")

	row := readExternalAccountRow(ctx, t, env, subject)
	require.Equal(t, int16(storepb.ExternalLoginSource_EXTERNAL_LOGIN_SOURCE_OAUTH_CONNECT), row.loginSource)
	require.True(t, row.loginEnabled)

	// The owner is the caller, not the user whose email the provider reported.
	var callerPrincipalID int32
	require.NoError(t, env.Store.GetDB().QueryRowContext(ctx,
		`SELECT id FROM principal WHERE email = $1`, callerEmail).Scan(&callerPrincipalID))
	require.Equal(t, callerPrincipalID, row.principalID)
}

// M15: StartOAuth is anonymous and writes one pending flow into a bounded store
// per call, so the Connect entry budgets it per source. Without the budget a
// caller fills that store and every user who is mid-sign-in loses their flow. The
// client binds a second loopback address so the flood spends its own bucket
// instead of the one every other test's 127.0.0.1 client shares.
func TestOAuthStartIsBudgetedRealServerIntegration(t *testing.T) {
	t.Parallel()

	// 127.0.0.2 is bindable on Linux but not everywhere, so skip where it is not.
	probe, err := net.Listen("tcp", "127.0.0.2:0")
	if err != nil {
		t.Skipf("127.0.0.2 is not bindable here: %v", err)
	}
	require.NoError(t, probe.Close())

	env := sharedPostgresServiceEnvNoReset(t)
	dialer := &net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.2")}}
	httpClient := &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{DialContext: dialer.DialContext},
	}
	t.Cleanup(httpClient.CloseIdleConnections)
	authClient := v1connect.NewAuthServiceClient(httpClient, env.BaseURL)

	ctx := context.Background()
	// The budget is the state package's constant, repeated here so a silent change
	// to it shows up as a failing test rather than passing either way.
	const oauthStartSourceBudget = 120
	startRequest := func() *connect.Request[v1pb.StartOAuthRequest] {
		return connect.NewRequest(&v1pb.StartOAuthRequest{
			IdpName: "idps/oauth-budget-missing",
			Intent:  v1pb.OAuthIntent_OAUTH_INTENT_LOGIN,
		})
	}
	for i := range oauthStartSourceBudget {
		_, err := authClient.StartOAuth(ctx, startRequest())
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "request %d is inside the budget and reaches the handler", i+1)
	}
	_, err = authClient.StartOAuth(ctx, startRequest())
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err),
		"an anonymous caller cannot start OAuth flows without bound: %v", err)

	// The buckets are per source, so the REST check is only meaningful while the
	// address a lost stamp would fall back to — the shared 127.0.0.1 client's — still
	// has room. Asserting that first keeps an already-spent loopback bucket from
	// hiding a stamping failure.
	loopbackClient := v1connect.NewAuthServiceClient(&http.Client{Timeout: 5 * time.Second}, env.BaseURL)
	_, err = loopbackClient.StartOAuth(ctx, startRequest())
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "the loopback client's own bucket must still have room")

	// The REST gateway answers /v1/* from the server's own loopback connection, so
	// the bucket has to be the outer peer's or a caller could bypass the budget by
	// switching to the REST form of the same method.
	restReq, err := http.NewRequestWithContext(ctx, http.MethodPost, env.BaseURL+"/v1/auth/oauth:start",
		strings.NewReader(`{"idpName":"idps/oauth-budget-missing","intent":"OAUTH_INTENT_LOGIN"}`))
	require.NoError(t, err)
	restReq.Header.Set("Content-Type", "application/json")
	restResp, err := httpClient.Do(restReq)
	require.NoError(t, err)
	defer restResp.Body.Close()
	require.Equal(t, http.StatusTooManyRequests, restResp.StatusCode,
		"the REST gateway must spend the same per-source bucket as the Connect entry")
}

// newHangingIdentityProvider is a stand-in provider that completes the token
// exchange and then never answers the userinfo call, so nothing but the caller
// giving up can end that request. It reports when the call arrived and when it
// ended.
func newHangingIdentityProvider(t *testing.T) (provider *fakeIdentityProvider, started, finished <-chan struct{}) {
	t.Helper()

	startedCh := make(chan struct{})
	finishedCh := make(chan struct{})
	var startedOnce, finishedOnce sync.Once

	mux := http.NewServeMux()
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		redirect, err := url.Parse(query.Get("redirect_uri"))
		require.NoError(t, err)
		target := redirect.Query()
		target.Set("code", "fake-authorization-code")
		target.Set("state", query.Get("state"))
		redirect.RawQuery = target.Encode()
		http.Redirect(w, r, redirect.String(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "fake-access-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
		})
	})
	mux.HandleFunc("/userinfo", func(_ http.ResponseWriter, r *http.Request) {
		startedOnce.Do(func() { close(startedCh) })
		<-r.Context().Done()
		finishedOnce.Do(func() { close(finishedCh) })
	})

	provider = &fakeIdentityProvider{srv: httptest.NewServer(mux)}
	t.Cleanup(func() {
		// The handler waits on its request context, so closing the connections ends it
		// even if the test failed before the caller gave up.
		provider.srv.CloseClientConnections()
		provider.srv.Close()
	})
	return provider, startedCh, finishedCh
}

// M15: the OAuth callback hands its own context to the identity provider call, so
// a caller that gives up ends the outbound request instead of leaving it to run
// until the client's 30-second timeout. The Connect client returns as soon as it
// stops waiting either way, so the provider is the only observer: the stub reports
// the userinfo call finishing.
func TestOAuthCallbackStopsWhenCallerGivesUpRealServerIntegration(t *testing.T) {
	// Not parallel: it registers an identity provider and may edit workspace-wide
	// settings on the shared server.
	ctx := context.Background()
	env := sharedPostgresServiceEnvNoReset(t)
	httpClient := &http.Client{Timeout: 15 * time.Second}
	settingClient := v1connect.NewSettingServiceClient(httpClient, env.BaseURL)
	ensureIntegrationExternalURL(ctx, t, env, settingClient, env.AdminToken())

	provider, userInfoStarted, userInfoFinished := newHangingIdentityProvider(t)
	idpResourceID := fmt.Sprintf("oauth-hang-%d", time.Now().UnixNano())
	registerIntegrationIdentityProvider(ctx, t, env, provider, idpResourceID, &storepb.FieldMapping{
		Identifier:  "email",
		Subject:     "sub",
		DisplayName: "name",
	}, env.AdminToken())

	authClient := v1connect.NewAuthServiceClient(newOAuthJarClient(t), env.BaseURL)
	start := startIntegrationOAuth(ctx, t, authClient, idpResourceID, "")
	code, state := followFakeAuthorize(t, start.GetAuthorizationUrl())

	completeCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	loginDone := make(chan struct{})
	go func() {
		defer close(loginDone)
		// The error is expected — the caller gave up — and what it says is not the
		// point; the provider reports whether the call really stopped.
		_, _ = authClient.CompleteOAuth(completeCtx, connect.NewRequest(&v1pb.CompleteOAuthRequest{Code: code, State: state}))
	}()

	select {
	case <-userInfoStarted:
	case <-time.After(15 * time.Second):
		t.Fatal("the identity provider never received the userinfo call")
	}

	cancel()
	select {
	case <-userInfoFinished:
	case <-time.After(5 * time.Second):
		t.Fatal("the outbound userinfo call outlived the caller: the callback context did not reach the provider")
	}
	<-loginDone
}
