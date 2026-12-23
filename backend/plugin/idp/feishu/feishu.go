// Package feishu is the OAuth adapter for a Feishu self-built application used
// for web sign-in. It implements the authorization-code flow with PKCE against
// the Feishu accounts host and reads the user info from the open API host.
//
// It is independent of the channel adapter under plugin/channel/feishu: the
// sign-in app is configured by the workspace administrator, while the channel
// app is configured per agent channel. Both share the tenant's (issuer, union_id)
// account key, so a user who signs in with one is recognized by the other only
// through an alias learned from a channel event or link code.
package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	"github.com/Ranxy/metaxisdata/backend/plugin/idp"
)

const (
	defaultBaseDomain  = "https://open.feishu.cn"
	defaultOAuthDomain = "https://accounts.feishu.cn"

	authorizePath = "/open-apis/authen/v1/authorize"
	// Feishu's OAuth v3 token endpoint (accounts.feishu.cn/oauth/v3/token)
	// currently rejects a valid RFC 7636 PKCE exchange with 20049 "PKCE code
	// challenge failed" for self-built apps, while its documented v2 token
	// endpoint accepts the same PKCE body. Use the v2 endpoint; the request and
	// response shapes are the same.
	tokenPath    = "/open-apis/authen/v2/oauth/token"
	userInfoPath = "/open-apis/authen/v1/user_info"

	// feishuRequestTimeout bounds one HTTP exchange with Feishu, from dialing
	// through reading the response: the login handler runs the call on the
	// request's context, which carries no deadline.
	feishuRequestTimeout = 30 * time.Second
	// maxFeishuResponseBytes bounds a provider response body. The response
	// carries personal data, so it is never logged whole; the bound keeps a
	// misbehaving endpoint from exhausting the process memory instead.
	maxFeishuResponseBytes = 1 << 20
	// aliasKindOpenID is the identifier kind of a Feishu open_id. It is scoped to
	// one app, which is why the app_id travels beside it.
	aliasKindOpenID = "open_id"
)

// IdentityProvider calls the Feishu OAuth endpoints for one configured app.
type IdentityProvider struct {
	client      *http.Client
	config      *storepb.FeishuIdentityProviderConfig
	oauthDomain string
	baseDomain  string
}

// NewIdentityProvider initializes a Feishu OAuth client for config. An empty
// oauth_domain/base_domain uses the production hosts; the overrides exist so a
// deployment behind a proxy or a test against a fake server can point elsewhere.
func NewIdentityProvider(config *storepb.FeishuIdentityProviderConfig) (*IdentityProvider, error) {
	if config == nil {
		return nil, errors.New("the feishu config is empty")
	}
	if strings.TrimSpace(config.GetAppId()) == "" {
		return nil, errors.New(`the field "appId" is empty but required`)
	}
	if config.GetAppSecret() == "" {
		return nil, errors.New(`the field "appSecret" is empty but required`)
	}
	oauthDomain := strings.TrimRight(strings.TrimSpace(config.GetOauthDomain()), "/")
	if oauthDomain == "" {
		oauthDomain = defaultOAuthDomain
	}
	baseDomain := strings.TrimRight(strings.TrimSpace(config.GetBaseDomain()), "/")
	if baseDomain == "" {
		baseDomain = defaultBaseDomain
	}
	return &IdentityProvider{
		client:      &http.Client{Timeout: feishuRequestTimeout},
		config:      config,
		oauthDomain: oauthDomain,
		baseDomain:  baseDomain,
	}, nil
}

// AuthorizeURL returns the Feishu authorization page URL with every query
// parameter set. codeChallenge is the PKCE S256 challenge; the verifier never
// leaves this server.
func (p *IdentityProvider) AuthorizeURL(redirectURI, state, codeChallenge string) (string, error) {
	parsed, err := url.Parse(p.oauthDomain + authorizePath)
	if err != nil {
		return "", errors.Wrap(err, "failed to build the feishu authorize URL")
	}
	query := parsed.Query()
	query.Set("client_id", p.config.GetAppId())
	query.Set("response_type", "code")
	query.Set("redirect_uri", redirectURI)
	if state != "" {
		query.Set("state", state)
	}
	if codeChallenge != "" {
		query.Set("code_challenge", codeChallenge)
		query.Set("code_challenge_method", "S256")
	}
	if scopes := p.scopes(); len(scopes) > 0 {
		query.Set("scope", strings.Join(scopes, " "))
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

// scopes returns the configured scopes trimmed, dropping blanks.
func (p *IdentityProvider) scopes() []string {
	scopes := make([]string, 0, len(p.config.GetScopes()))
	for _, scope := range p.config.GetScopes() {
		if trimmed := strings.TrimSpace(scope); trimmed != "" {
			scopes = append(scopes, trimmed)
		}
	}
	return scopes
}

type tokenRequest struct {
	GrantType    string `json:"grant_type"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	Code         string `json:"code"`
	RedirectURI  string `json:"redirect_uri"`
	CodeVerifier string `json:"code_verifier,omitempty"`
}

type tokenResponse struct {
	Code             int    `json:"code"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
	AccessToken      string `json:"access_token"`
	TokenType        string `json:"token_type"`
	ExpiresIn        int    `json:"expires_in"`
}

// ExchangeToken exchanges the authorization code for a user access token
// through the Feishu OAuth v2 token endpoint (the v3 endpoint currently rejects
// valid PKCE exchanges). The code and the token are credentials; neither is ever
// logged.
func (p *IdentityProvider) ExchangeToken(ctx context.Context, redirectURI, code, codeVerifier string) (string, error) {
	body, err := json.Marshal(&tokenRequest{
		GrantType:    "authorization_code",
		ClientID:     p.config.GetAppId(),
		ClientSecret: p.config.GetAppSecret(),
		Code:         code,
		RedirectURI:  redirectURI,
		CodeVerifier: codeVerifier,
	})
	if err != nil {
		return "", errors.Wrap(err, "failed to encode the feishu token request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseDomain+tokenPath, bytes.NewReader(body))
	if err != nil {
		return "", errors.Wrap(err, "failed to create the feishu token request")
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		slog.Error("Failed to exchange the Feishu access token", log.WithError(err))
		return "", errors.Wrap(err, "failed to exchange the Feishu access token")
	}
	defer resp.Body.Close()
	raw, err := readBounded(resp.Body)
	if err != nil {
		return "", errors.Wrap(err, "failed to read the Feishu token response")
	}

	var answer tokenResponse
	if err := json.Unmarshal(raw, &answer); err != nil {
		slog.Error("Failed to decode the Feishu token response", slog.Int("bodyBytes", len(raw)), log.WithError(err))
		return "", errors.Wrap(err, "failed to decode the Feishu token response")
	}
	if resp.StatusCode != http.StatusOK || answer.Code != 0 || answer.Error != "" {
		reason := answer.ErrorDescription
		if reason == "" {
			reason = answer.Error
		}
		if reason == "" {
			reason = resp.Status
		}
		return "", errors.Errorf("the Feishu token endpoint refused the exchange (code %d): %s", answer.Code, reason)
	}
	if answer.AccessToken == "" {
		return "", errors.New("the Feishu token response carries no access_token")
	}
	return answer.AccessToken, nil
}

type userInfoResponse struct {
	Code int           `json:"code"`
	Msg  string        `json:"msg"`
	Data *userInfoData `json:"data"`
}

type userInfoData struct {
	Name            string `json:"name"`
	EnName          string `json:"en_name"`
	OpenID          string `json:"open_id"`
	UnionID         string `json:"union_id"`
	Email           string `json:"email"`
	EnterpriseEmail string `json:"enterprise_email"`
	Mobile          string `json:"mobile"`
	TenantKey       string `json:"tenant_key"`
}

// ExchangeIdentity runs the code exchange and reads the user info, returning
// the provider-neutral identity. A response missing tenant_key, union_id or
// open_id is refused: the stable account key and the app-scoped identifier are
// both required, and guessing either would bind the wrong account.
func (p *IdentityProvider) ExchangeIdentity(ctx context.Context, redirectURI, code, codeVerifier string) (*idp.OAuthIdentity, error) {
	token, err := p.ExchangeToken(ctx, redirectURI, code, codeVerifier)
	if err != nil {
		return nil, err
	}
	return p.UserInfo(ctx, token)
}

// UserInfo reads the signed-in user's profile with the user access token.
func (p *IdentityProvider) UserInfo(ctx context.Context, token string) (*idp.OAuthIdentity, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseDomain+userInfoPath, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create the Feishu user info request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))

	resp, err := p.client.Do(req)
	if err != nil {
		slog.Error("Failed to get Feishu user info", log.WithError(err))
		return nil, errors.Wrap(err, "failed to get the Feishu user info")
	}
	defer resp.Body.Close()
	raw, err := readBounded(resp.Body)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the Feishu user info response")
	}

	var answer userInfoResponse
	if err := json.Unmarshal(raw, &answer); err != nil {
		slog.Error("Failed to decode the Feishu user info response", slog.Int("bodyBytes", len(raw)), log.WithError(err))
		return nil, errors.Wrap(err, "failed to decode the Feishu user info response")
	}
	if resp.StatusCode != http.StatusOK || answer.Code != 0 {
		reason := answer.Msg
		if reason == "" {
			reason = resp.Status
		}
		return nil, errors.Errorf("the Feishu user info endpoint refused the read (code %d): %s", answer.Code, reason)
	}
	if answer.Data == nil {
		return nil, errors.New("the Feishu user info response carries no data")
	}
	return p.identityFromUserInfo(answer.Data)
}

func (p *IdentityProvider) identityFromUserInfo(data *userInfoData) (*idp.OAuthIdentity, error) {
	tenantKey := strings.TrimSpace(data.TenantKey)
	unionID := strings.TrimSpace(data.UnionID)
	openID := strings.TrimSpace(data.OpenID)
	if tenantKey == "" {
		return nil, errors.New("the Feishu user info carries no tenant_key")
	}
	if unionID == "" {
		return nil, errors.New("the Feishu user info carries no union_id")
	}
	if openID == "" {
		return nil, errors.New("the Feishu user info carries no open_id")
	}

	displayName := strings.TrimSpace(data.Name)
	if displayName == "" {
		displayName = strings.TrimSpace(data.EnName)
	}
	email := strings.TrimSpace(data.Email)
	if email == "" {
		email = strings.TrimSpace(data.EnterpriseEmail)
	}
	return &idp.OAuthIdentity{
		Provider:    storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU,
		Issuer:      tenantKey,
		Subject:     unionID,
		AppID:       p.config.GetAppId(),
		AliasKind:   aliasKindOpenID,
		Alias:       openID,
		DisplayName: displayName,
		Email:       email,
	}, nil
}

func readBounded(body io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(body, maxFeishuResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxFeishuResponseBytes {
		return nil, errors.New("the response body is larger than the allowed bound")
	}
	return raw, nil
}
