package v1

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Ranxy/metaxisdata/backend/api/auth"
	"github.com/Ranxy/metaxisdata/backend/common"
	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/component/state"
	storepb "github.com/Ranxy/metaxisdata/backend/generated-go/store"
	v1pb "github.com/Ranxy/metaxisdata/backend/generated-go/v1"
	"github.com/Ranxy/metaxisdata/backend/plugin/idp"
	"github.com/Ranxy/metaxisdata/backend/plugin/idp/feishu"
	"github.com/Ranxy/metaxisdata/backend/plugin/idp/oauth2"
	"github.com/Ranxy/metaxisdata/backend/store"
)

// oauthStore is the slice of the store the OAuth sign-in paths use. It exists so
// their tests can substitute a fake without a database; in production the store
// itself implements it.
type oauthStore interface {
	GetIdentityProvider(ctx context.Context, find *store.FindIdentityProviderMessage) (*store.IdentityProviderMessage, error)
	GetWorkspaceGeneralSetting(ctx context.Context) (*storepb.WorkspaceProfileSetting, error)
	GetWorkspaceID(ctx context.Context) (string, error)
	GetUserByID(ctx context.Context, id int) (*store.UserMessage, error)
	ResolveOAuthLogin(ctx context.Context, input *store.ResolveOAuthLoginInput) (*store.ResolveOAuthLoginResult, error)
	ConnectOAuthIdentity(ctx context.Context, input *store.OAuthConnectInput) (*store.ExternalAccountMessage, error)
	BindOAuthIdentity(ctx context.Context, input *store.OAuthBindInput) (*store.ExternalAccountMessage, error)
	CreateAccountFromOAuth(ctx context.Context, input *store.CreateAccountFromOAuthInput) (*store.CreateAccountFromOAuthResult, error)
	CreateWebRefreshToken(ctx context.Context, create *store.WebRefreshToken) error
	ListGroups(ctx context.Context, find *store.FindGroupMessage) ([]*store.GroupMessage, error)
	UpdateGroup(ctx context.Context, email string, patch *store.UpdateGroupMessage) (*store.GroupMessage, error)
	RecordLastLogin(ctx context.Context, user *store.UserMessage, at time.Time) error
}

func (s *AuthService) oauthStore() oauthStore {
	if s.oauth != nil {
		return s.oauth
	}
	return s.store
}

func (s *AuthService) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// maxOAuthRedirectBytes bounds a stored redirect target. The value is echoed
// back to the browser after the provider callback, so an unbounded one would be
// a request-sized value parked in the pending flow store.
const maxOAuthRedirectBytes = 1024

// validateOAuthRedirect accepts an empty target or a same-origin path and
// rejects anything a browser could resolve to another origin. It mirrors the
// client-side sanitizer, but the server cannot rely on the client having run it:
// the redirect is stored server-side and returned after the callback.
func validateOAuthRedirect(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if len(raw) > maxOAuthRedirectBytes {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.Errorf("redirect must be at most %d bytes", maxOAuthRedirectBytes))
	}
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.New("redirect must be a same-origin path starting with /"))
	}
	for _, r := range raw {
		if r == '\\' || r < 0x20 || r == 0x7f {
			return "", connect.NewError(connect.CodeInvalidArgument, errors.New("redirect contains a character that is not allowed in a local path"))
		}
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || parsed.User != nil || !strings.HasPrefix(parsed.Path, "/") {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.New("redirect must be a same-origin path"))
	}
	return raw, nil
}

// usableOAuthEmail returns the lower-cased provider email claim when it is a
// valid address, and empty otherwise. Only a usable address can auto-claim an
// account or become a new account's email; anything else falls to the choice
// page and a generated placeholder.
func usableOAuthEmail(raw string) string {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" || validateEmail(email) != nil {
		return ""
	}
	return email
}

// validateGenericIDPSubjectMapping checks a generic OAuth2 provider's claim
// mapping before a sign-in reaches the provider: an account is bound to a
// stable subject the user cannot change to someone else's value, so the mapping
// has to name one distinct from the mutable identifier.
func validateGenericIDPSubjectMapping(mapping *storepb.FieldMapping) error {
	if mapping.GetSubject() == "" {
		return errors.New(`the field "fieldMapping.subject" is empty: map a stable claim such as the OIDC "sub"`)
	}
	if mapping.GetSubject() == mapping.GetIdentifier() {
		return errors.Errorf(`the field "fieldMapping.subject" has to name a stable claim distinct from "fieldMapping.identifier" (%q)`, mapping.GetIdentifier())
	}
	return nil
}

// genericIDPEmail derives a usable email from a generic OAuth2 userinfo. The
// identifier claim is normally the address; when it is not an address the
// provider's configured domain is tried as a fallback, and an unusable result
// is empty (the login then falls to the choice page).
func genericIDPEmail(identityProvider *store.IdentityProviderMessage, userInfo *storepb.IdentityProviderUserInfo) string {
	identifier := strings.ToLower(strings.TrimSpace(userInfo.GetIdentifier()))
	if identifier == "" {
		return ""
	}
	if validateEmail(identifier) == nil {
		return identifier
	}
	if strings.Contains(identifier, "@") {
		return ""
	}
	domain := strings.ToLower(strings.TrimSpace(extractDomain(identityProvider.Domain)))
	if domain == "" {
		return ""
	}
	candidate := identifier + "@" + domain
	if validateEmail(candidate) != nil {
		return ""
	}
	return candidate
}

// externalProviderFromIDPType maps a stored identity provider type onto the
// provider-neutral external account provider. A provider type without a
// sign-in adapter is refused rather than guessed at.
func externalProviderFromIDPType(identityProviderType storepb.IdentityProviderType) (storepb.ExternalProvider, error) {
	switch identityProviderType {
	case storepb.IdentityProviderType_OAUTH2:
		return storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP, nil
	case storepb.IdentityProviderType_FEISHU:
		return storepb.ExternalProvider_EXTERNAL_PROVIDER_FEISHU, nil
	case storepb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED:
		return storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED, connect.NewError(connect.CodeFailedPrecondition, errors.New("the identity provider has no type"))
	default:
		return storepb.ExternalProvider_EXTERNAL_PROVIDER_UNSPECIFIED, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("identity provider type %s is not supported", identityProviderType.String()))
	}
}

// oauthAuthorizeURL builds the provider authorization URL for a stored provider
// and validates the configuration on the way. The server owns the state and the
// PKCE verifier; the browser only navigates to the returned URL.
func oauthAuthorizeURL(identityProvider *store.IdentityProviderMessage, redirectURI, stateValue, codeChallenge string) (string, error) {
	switch identityProvider.Type {
	case storepb.IdentityProviderType_OAUTH2:
		config := identityProvider.Config.GetOauth2Config()
		if config == nil {
			return "", connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("identity provider %q carries no oauth2 config", identityProvider.Title))
		}
		if err := validateGenericIDPSubjectMapping(config.GetFieldMapping()); err != nil {
			return "", connect.NewError(connect.CodeFailedPrecondition, errors.Wrapf(err, "identity provider %q cannot resolve logins", identityProvider.Title))
		}
		provider, err := oauth2.NewIdentityProvider(config)
		if err != nil {
			return "", connect.NewError(connect.CodeFailedPrecondition, errors.Wrap(err, "failed to build the OAuth2 identity provider"))
		}
		authorizeURL, err := provider.AuthorizeURL(redirectURI, stateValue, codeChallenge)
		if err != nil {
			return "", connect.NewError(connect.CodeFailedPrecondition, errors.Wrap(err, "failed to build the OAuth2 authorize URL"))
		}
		return authorizeURL, nil
	case storepb.IdentityProviderType_FEISHU:
		config := identityProvider.Config.GetFeishuConfig()
		if config == nil {
			return "", connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("identity provider %q carries no feishu config", identityProvider.Title))
		}
		provider, err := feishu.NewIdentityProvider(config)
		if err != nil {
			return "", connect.NewError(connect.CodeFailedPrecondition, errors.Wrap(err, "failed to build the Feishu identity provider"))
		}
		authorizeURL, err := provider.AuthorizeURL(redirectURI, stateValue, codeChallenge)
		if err != nil {
			return "", connect.NewError(connect.CodeFailedPrecondition, errors.Wrap(err, "failed to build the Feishu authorize URL"))
		}
		return authorizeURL, nil
	case storepb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED:
		return "", connect.NewError(connect.CodeFailedPrecondition, errors.New("the identity provider has no type"))
	default:
		return "", connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("identity provider type %s is not supported", identityProvider.Type.String()))
	}
}

// buildOAuthStart starts a pending flow for identityProvider and builds its
// authorization URL. It returns the RPC response and the oauth_flow cookie the
// caller must set.
func buildOAuthStart(ctx context.Context, stores *store.Store, stateCfg *state.State, setting *storepb.WorkspaceProfileSetting, identityProvider *store.IdentityProviderMessage, intent state.OAuthIntent, principalID int32, redirect string, now time.Time) (*v1pb.StartOAuthResponse, *http.Cookie, error) {
	if stateCfg == nil || stateCfg.OAuthFlowStore == nil {
		return nil, nil, connect.NewError(connect.CodeInternal, errors.New("the pending OAuth flow store is not configured"))
	}
	provider, err := externalProviderFromIDPType(identityProvider.Type)
	if err != nil {
		return nil, nil, err
	}
	externalURL := strings.TrimRight(strings.TrimSpace(setting.GetExternalUrl()), "/")
	if externalURL == "" {
		return nil, nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("external URL is not configured: set it in the workspace general settings"))
	}
	redirectURI := externalURL + "/oauth/callback"
	// Validate the configuration before allocating a flow, so a misconfigured
	// provider does not leave a pending entry behind.
	if _, err := oauthAuthorizeURL(identityProvider, redirectURI, "probe", "probe"); err != nil {
		return nil, nil, err
	}
	codeVerifier, codeChallenge, err := auth.GeneratePKCE()
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to generate the PKCE parameters"))
	}
	flow, browserSecret, err := stateCfg.OAuthFlowStore.Create(state.OAuthFlowInput{
		IDPResourceID: identityProvider.ResourceID,
		Provider:      provider,
		Intent:        intent,
		PrincipalID:   principalID,
		Redirect:      redirect,
		CodeVerifier:  codeVerifier,
	}, now)
	if err != nil {
		return nil, nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to start the OAuth flow"))
	}
	authorizeURL, err := oauthAuthorizeURL(identityProvider, redirectURI, flow.State, codeChallenge)
	if err != nil {
		return nil, nil, err
	}
	cookie := auth.GetOAuthFlowCookie(ctx, stores, browserSecret, flow.ExpiresAt)
	return &v1pb.StartOAuthResponse{
		AuthorizationUrl: authorizeURL,
		ExpiresAt:        timestamppb.New(flow.ExpiresAt),
	}, cookie, nil
}

// StartOAuth starts a server-side OAuth authorization-code flow for the named
// provider. See the proto for the intent contract.
func (s *AuthService) StartOAuth(ctx context.Context, req *connect.Request[v1pb.StartOAuthRequest]) (*connect.Response[v1pb.StartOAuthResponse], error) {
	request := req.Msg
	idpID, err := common.GetIdentityProviderID(request.GetIdpName())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.Wrap(err, "failed to get the identity provider ID"))
	}
	identityProvider, err := s.oauthStore().GetIdentityProvider(ctx, &store.FindIdentityProviderMessage{ResourceID: &idpID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get the identity provider"))
	}
	if identityProvider == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.Errorf("identity provider %q not found", request.GetIdpName()))
	}
	setting, err := s.oauthStore().GetWorkspaceGeneralSetting(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to find the workspace setting"))
	}

	var (
		intent      state.OAuthIntent
		principalID int32
		redirect    string
	)
	switch request.GetIntent() {
	case v1pb.OAuthIntent_OAUTH_INTENT_LOGIN:
		intent = state.OAuthIntentLogin
		redirect, err = validateOAuthRedirect(request.GetRedirect())
		if err != nil {
			return nil, err
		}
		if redirect == "" {
			redirect = "/"
		}
	case v1pb.OAuthIntent_OAUTH_INTENT_CONNECT:
		caller, ok := GetUserFromContext(ctx)
		if !ok || caller == nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication is required to connect an OAuth account"))
		}
		if caller.MemberDeleted || caller.Type != storepb.PrincipalType_END_USER {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only an active end user can connect an OAuth account"))
		}
		intent = state.OAuthIntentConnect
		principalID = int32(caller.ID)
		redirect, err = validateOAuthRedirect(request.GetRedirect())
		if err != nil {
			return nil, err
		}
	case v1pb.OAuthIntent_OAUTH_INTENT_UNSPECIFIED:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("intent must be OAUTH_INTENT_LOGIN or OAUTH_INTENT_CONNECT"))
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("intent must be OAUTH_INTENT_LOGIN or OAUTH_INTENT_CONNECT"))
	}

	response, cookie, err := buildOAuthStart(ctx, s.store, s.stateCfg, setting, identityProvider, intent, principalID, redirect, s.currentTime())
	if err != nil {
		return nil, err
	}
	resp := connect.NewResponse(response)
	resp.Header().Add("Set-Cookie", cookie.String())
	return resp, nil
}

// exchangedOAuthIdentity is one completed provider exchange: the normalized
// identity used to resolve or bind the account, and the user info the
// administrator-facing test outcome reports.
type exchangedOAuthIdentity struct {
	Identity *idp.OAuthIdentity
	UserInfo *storepb.IdentityProviderUserInfo
}

// exchangeOAuthIdentity exchanges the authorization code and reads the user
// info through the same adapter every OAuth intent uses.
func exchangeOAuthIdentity(ctx context.Context, identityProvider *store.IdentityProviderMessage, redirectURL, code, codeVerifier string) (*exchangedOAuthIdentity, error) {
	switch identityProvider.Type {
	case storepb.IdentityProviderType_OAUTH2:
		config := identityProvider.Config.GetOauth2Config()
		if config == nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("identity provider %q carries no oauth2 config", identityProvider.Title))
		}
		if err := validateGenericIDPSubjectMapping(config.GetFieldMapping()); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Wrapf(err, "identity provider %q cannot resolve logins", identityProvider.Title))
		}
		provider, err := oauth2.NewIdentityProvider(config)
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Wrap(err, "failed to build the OAuth2 identity provider"))
		}
		token, err := provider.ExchangeToken(ctx, redirectURL, code, codeVerifier)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to exchange the authorization code"))
		}
		userInfo, _, err := provider.UserInfo(ctx, token)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to read the user info"))
		}
		if userInfo == nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("identity provider %q returned no user info", identityProvider.Title))
		}
		subject := strings.TrimSpace(userInfo.GetSubject())
		if subject == "" {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("identity provider %q returned no subject claim", identityProvider.Title))
		}
		userInfo.Subject = subject
		identity := &idp.OAuthIdentity{
			Provider:    storepb.ExternalProvider_EXTERNAL_PROVIDER_IDP,
			Issuer:      identityProvider.ResourceID,
			Subject:     subject,
			DisplayName: strings.TrimSpace(userInfo.GetDisplayName()),
			Email:       genericIDPEmail(identityProvider, userInfo),
			Phone:       userInfo.GetPhone(),
			Groups:      userInfo.GetGroups(),
			HasGroups:   userInfo.GetHasGroups(),
		}
		return &exchangedOAuthIdentity{Identity: identity, UserInfo: userInfo}, nil
	case storepb.IdentityProviderType_FEISHU:
		config := identityProvider.Config.GetFeishuConfig()
		if config == nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("identity provider %q carries no feishu config", identityProvider.Title))
		}
		provider, err := feishu.NewIdentityProvider(config)
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Wrap(err, "failed to build the Feishu identity provider"))
		}
		identity, err := provider.ExchangeIdentity(ctx, redirectURL, code, codeVerifier)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to exchange the Feishu authorization code"))
		}
		identity.Email = strings.TrimSpace(identity.Email)
		identifier := identity.Email
		if identifier == "" {
			identifier = identity.Alias
		}
		userInfo := &storepb.IdentityProviderUserInfo{
			Identifier:  identifier,
			Subject:     identity.Subject,
			DisplayName: identity.DisplayName,
			Phone:       identity.Phone,
		}
		return &exchangedOAuthIdentity{Identity: identity, UserInfo: userInfo}, nil
	case storepb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED:
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the identity provider has no type"))
	default:
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.Errorf("identity provider type %s is not supported", identityProvider.Type.String()))
	}
}

// oauthIdentityInput turns a provider identity into the store input. The email
// stays empty when the claim is not a valid address, so the store never claims
// or creates an account at a malformed address.
func oauthIdentityInput(identity *idp.OAuthIdentity) store.OAuthIdentityInput {
	return store.OAuthIdentityInput{
		Provider:    identity.Provider,
		Issuer:      identity.Issuer,
		Subject:     identity.Subject,
		AppID:       identity.AppID,
		AliasKind:   identity.AliasKind,
		Alias:       identity.Alias,
		DisplayName: identity.DisplayName,
		Email:       usableOAuthEmail(identity.Email),
		Phone:       identity.Phone,
	}
}

// choiceIdentityFromOAuth keeps the provider's display fields and groups for
// the choice page and the later bind/create. The email is kept as the provider
// returned it for display; the bind/create paths re-validate it.
func choiceIdentityFromOAuth(identity *idp.OAuthIdentity) state.OAuthChoiceIdentity {
	return state.OAuthChoiceIdentity{
		Provider:    identity.Provider,
		Issuer:      identity.Issuer,
		Subject:     identity.Subject,
		AppID:       identity.AppID,
		AliasKind:   identity.AliasKind,
		Alias:       identity.Alias,
		DisplayName: identity.DisplayName,
		Email:       strings.TrimSpace(identity.Email),
		Phone:       identity.Phone,
		Groups:      append([]string(nil), identity.Groups...),
		HasGroups:   identity.HasGroups,
	}
}

func storeIdentityFromChoice(choice state.OAuthChoice) store.OAuthIdentityInput {
	return store.OAuthIdentityInput{
		Provider:    choice.Identity.Provider,
		Issuer:      choice.Identity.Issuer,
		Subject:     choice.Identity.Subject,
		AppID:       choice.Identity.AppID,
		AliasKind:   choice.Identity.AliasKind,
		Alias:       choice.Identity.Alias,
		DisplayName: choice.Identity.DisplayName,
		Email:       usableOAuthEmail(choice.Identity.Email),
		Phone:       choice.Identity.Phone,
	}
}

// oauthFlowStoreError maps the pending-flow lifecycle errors onto the RPC. A
// missing, consumed, expired or mismatched flow is a permission refusal: the
// caller has to start a new sign-in either way.
func oauthFlowStoreError(err error) error {
	switch {
	case errors.Is(err, state.ErrOAuthFlowNotFound):
		return connect.NewError(connect.CodePermissionDenied, errors.New("invalid or expired OAuth state, request a new sign-in first"))
	case errors.Is(err, state.ErrOAuthFlowExpired):
		return connect.NewError(connect.CodePermissionDenied, errors.New("the OAuth sign-in expired, request a new one"))
	case errors.Is(err, state.ErrOAuthFlowBrowserMismatch):
		return connect.NewError(connect.CodePermissionDenied, errors.New("the OAuth callback does not belong to this browser"))
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}

func oauthChoiceStoreError(err error) error {
	switch {
	case errors.Is(err, state.ErrOAuthChoiceNotFound):
		return connect.NewError(connect.CodeNotFound, errors.New("the OAuth account choice is no longer valid; start again"))
	case errors.Is(err, state.ErrOAuthChoiceExpired):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("the OAuth account choice expired; start again"))
	case errors.Is(err, state.ErrOAuthChoiceBrowserMismatch):
		return connect.NewError(connect.CodePermissionDenied, errors.New("the OAuth account choice does not belong to this browser"))
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}

// oauthStoreError maps the OAuth store errors onto Connect codes.
func oauthStoreError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrOAuthIdentityOwnerInactive):
		return connect.NewError(connect.CodePermissionDenied, errors.New("this external account belongs to a deactivated user; ask an administrator"))
	case errors.Is(err, store.ErrOAuthPrincipalInactive):
		return connect.NewError(connect.CodeUnauthenticated, errors.New("the user account is not active"))
	case errors.Is(err, store.ErrOAuthEmailConflict):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("the provider email already belongs to an active account; sign in with that account instead"))
	case errors.Is(err, store.ErrOAuthWorkspaceHasNoActiveUser):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("the workspace has no active user: an administrator has to register before an OAuth account can be created"))
	case errors.Is(err, store.ErrExternalIdentityConflict):
		return connect.NewError(connect.CodeAlreadyExists, errors.New("this external account is already linked to another user"))
	case errors.Is(err, store.ErrOAuthIdentityChanged):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("the external identity changed while signing in; try again"))
	}
	var commonErr *common.Error
	if errors.As(err, &commonErr) {
		switch commonErr.Code {
		case common.Invalid:
			return connect.NewError(connect.CodeInvalidArgument, err)
		case common.Conflict:
			return connect.NewError(connect.CodeAlreadyExists, err)
		case common.NotAuthorized:
			return connect.NewError(connect.CodePermissionDenied, err)
		default:
			return connect.NewError(connect.CodeInternal, err)
		}
	}
	return connect.NewError(connect.CodeInternal, err)
}

// CompleteOAuth completes a flow started by StartOAuth or
// StartIdentityProviderTest. It consumes the server-side state, validates the
// browser-bound cookie, exchanges the code and dispatches on the stored intent.
func (s *AuthService) CompleteOAuth(ctx context.Context, req *connect.Request[v1pb.CompleteOAuthRequest]) (*connect.Response[v1pb.CompleteOAuthResponse], error) {
	code := req.Msg.GetCode()
	stateToken := req.Msg.GetState()
	if code == "" || stateToken == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("code and state are required"))
	}
	browserSecret := auth.GetOAuthFlowFromCookie(req.Header())
	if browserSecret == "" {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("the OAuth sign-in is not bound to this browser; start again from the login page"))
	}
	now := s.currentTime()
	flow, err := s.stateCfg.OAuthFlowStore.Consume(stateToken, browserSecret, now)
	if err != nil {
		return nil, oauthFlowStoreError(err)
	}
	clearFlowCookie := auth.GetOAuthFlowCookie(ctx, s.store, "", time.Time{})

	identityProvider, err := s.oauthStore().GetIdentityProvider(ctx, &store.FindIdentityProviderMessage{ResourceID: &flow.IDPResourceID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get the identity provider"))
	}
	if identityProvider == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the identity provider is no longer configured; start again"))
	}
	setting, err := s.oauthStore().GetWorkspaceGeneralSetting(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to find the workspace setting"))
	}
	externalURL := strings.TrimRight(strings.TrimSpace(setting.GetExternalUrl()), "/")
	if externalURL == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("external URL is not configured: the callback URL cannot be built without it"))
	}
	exchanged, err := exchangeOAuthIdentity(ctx, identityProvider, externalURL+"/oauth/callback", code, flow.CodeVerifier)
	if err != nil {
		return nil, err
	}

	switch flow.Intent {
	case state.OAuthIntentTest:
		resp := connect.NewResponse(&v1pb.CompleteOAuthResponse{
			Outcome: &v1pb.CompleteOAuthResponse_Test{Test: &v1pb.OAuthTestOutcome{
				UserInfo: convertIdentityProviderUserInfo(exchanged.UserInfo),
			}},
		})
		resp.Header().Add("Set-Cookie", clearFlowCookie.String())
		return resp, nil
	case state.OAuthIntentConnect:
		return s.completeOAuthConnect(ctx, flow, exchanged.Identity, clearFlowCookie)
	case state.OAuthIntentLogin:
		return s.completeOAuthLogin(ctx, identityProvider, flow, exchanged.Identity, clearFlowCookie, now)
	default:
		return nil, connect.NewError(connect.CodeInternal, errors.New("the pending OAuth flow carries an unknown intent"))
	}
}

// completeOAuthConnect attaches the external identity to the signed-in caller.
// It never claims by email and never creates a new principal.
func (s *AuthService) completeOAuthConnect(ctx context.Context, flow state.OAuthFlow, identity *idp.OAuthIdentity, clearFlowCookie *http.Cookie) (*connect.Response[v1pb.CompleteOAuthResponse], error) {
	caller, ok := GetUserFromContext(ctx)
	if !ok || caller == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication is required to connect an OAuth account"))
	}
	if int32(caller.ID) != flow.PrincipalID {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("the signed-in user does not match the account that started this connection"))
	}
	account, err := s.oauthStore().ConnectOAuthIdentity(ctx, &store.OAuthConnectInput{
		PrincipalID: int32(caller.ID),
		Identity:    oauthIdentityInput(identity),
	})
	if err != nil {
		return nil, oauthStoreError(err)
	}
	if identity.HasGroups {
		if err := s.syncUserGroups(ctx, caller, identity.Groups); err != nil {
			return nil, err
		}
	}
	workspaceID, err := s.oauthStore().GetWorkspaceID(ctx)
	if err != nil {
		slog.Error("failed to read the workspace id for the connected external account", log.WithError(err))
	}
	resp := connect.NewResponse(&v1pb.CompleteOAuthResponse{
		Outcome: &v1pb.CompleteOAuthResponse_Connect{Connect: &v1pb.OAuthConnectOutcome{
			ExternalAccount: externalAccountToV1(workspaceID, account),
			Redirect:        flow.Redirect,
		}},
	})
	resp.Header().Add("Set-Cookie", clearFlowCookie.String())
	return resp, nil
}

// completeOAuthLogin resolves a login: an existing account or an email claim
// signs in with a web session; no match starts the account choice page without
// issuing a session.
func (s *AuthService) completeOAuthLogin(ctx context.Context, identityProvider *store.IdentityProviderMessage, flow state.OAuthFlow, identity *idp.OAuthIdentity, clearFlowCookie *http.Cookie, now time.Time) (*connect.Response[v1pb.CompleteOAuthResponse], error) {
	result, err := s.oauthStore().ResolveOAuthLogin(ctx, &store.ResolveOAuthLoginInput{Identity: oauthIdentityInput(identity)})
	if err != nil {
		return nil, oauthStoreError(err)
	}
	if result.NeedsChoice {
		choice, browserSecret, err := s.stateCfg.OAuthChoiceStore.Create(state.OAuthChoiceInput{
			ProviderTitle: identityProvider.Title,
			Identity:      choiceIdentityFromOAuth(identity),
			Redirect:      flow.Redirect,
		}, now)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to start the OAuth account choice"))
		}
		resp := connect.NewResponse(&v1pb.CompleteOAuthResponse{
			Outcome: &v1pb.CompleteOAuthResponse_Login{Login: &v1pb.OAuthLoginOutcome{
				Redirect:      flow.Redirect,
				AccountChoice: oauthAccountChoiceToV1(choice),
			}},
		})
		resp.Header().Add("Set-Cookie", clearFlowCookie.String())
		resp.Header().Add("Set-Cookie", auth.GetOAuthChoiceCookie(ctx, s.store, browserSecret, choice.ExpiresAt).String())
		return resp, nil
	}
	user := result.User
	if user == nil || user.MemberDeleted || user.Type != storepb.PrincipalType_END_USER {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("the resolved account cannot sign in"))
	}
	if identity.HasGroups {
		if err := s.syncUserGroups(ctx, user, identity.Groups); err != nil {
			return nil, err
		}
		if refreshed, err := s.oauthStore().GetUserByID(ctx, user.ID); err == nil && refreshed != nil && !refreshed.MemberDeleted {
			user = refreshed
		}
	}

	accessToken, err := auth.GenerateAccessToken(user.Name, user.ID, s.profile.Mode, s.secret, auth.GetTokenDuration())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to generate API access token"))
	}
	resp := connect.NewResponse(&v1pb.CompleteOAuthResponse{
		Outcome: &v1pb.CompleteOAuthResponse_Login{Login: &v1pb.OAuthLoginOutcome{
			User:           convertToUser(user),
			AccountClaimed: result.AccountClaimed,
			Redirect:       flow.Redirect,
		}},
	})
	if err := s.setWebRefreshCookie(ctx, resp.Header(), user); err != nil {
		return nil, err
	}
	resp.Header().Add("Set-Cookie", auth.GetTokenCookie(ctx, s.store, accessToken).String())
	resp.Header().Add("Set-Cookie", clearFlowCookie.String())
	if err := s.oauthStore().RecordLastLogin(ctx, user, now); err != nil {
		slog.Error("failed to update user profile", log.WithError(err), slog.Int("user_id", user.ID))
	}
	// The response reports the login this request just recorded, mirroring Login.
	responseUser := *user
	responseUser.Profile = profileWithLastLogin(user.Profile)
	resp.Msg.GetLogin().User = convertToUser(&responseUser)
	return resp, nil
}

func oauthAccountChoiceToV1(choice state.OAuthChoice) *v1pb.OAuthAccountChoice {
	return &v1pb.OAuthAccountChoice{
		Token:         choice.Token,
		Provider:      v1pb.ExternalProvider(choice.Identity.Provider),
		ProviderTitle: choice.ProviderTitle,
		DisplayName:   choice.Identity.DisplayName,
		Email:         choice.Identity.Email,
		ExpiresAt:     timestamppb.New(choice.ExpiresAt),
		Redirect:      choice.Redirect,
	}
}

// GetOAuthAccountChoice reads a pending account choice. The browser-bound
// oauth_choice cookie must match the token.
func (s *AuthService) GetOAuthAccountChoice(_ context.Context, req *connect.Request[v1pb.GetOAuthAccountChoiceRequest]) (*connect.Response[v1pb.OAuthAccountChoice], error) {
	token := req.Msg.GetToken()
	if token == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("token is required"))
	}
	browserSecret := auth.GetOAuthChoiceFromCookie(req.Header())
	if browserSecret == "" {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("the account choice is not bound to this browser"))
	}
	choice, err := s.stateCfg.OAuthChoiceStore.Get(token, browserSecret, s.currentTime())
	if err != nil {
		return nil, oauthChoiceStoreError(err)
	}
	return connect.NewResponse(oauthAccountChoiceToV1(choice)), nil
}

// BindOAuthAccountToExisting binds the pending OAuth identity to the signed-in
// caller. Ownership is proved by the session, never matched by email here.
func (s *AuthService) BindOAuthAccountToExisting(ctx context.Context, req *connect.Request[v1pb.BindOAuthAccountToExistingRequest]) (*connect.Response[v1pb.BindOAuthAccountToExistingResponse], error) {
	caller, ok := GetUserFromContext(ctx)
	if !ok || caller == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication is required to bind an external account"))
	}
	if caller.MemberDeleted || caller.Type != storepb.PrincipalType_END_USER {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only an active end user can bind an external account"))
	}
	token := req.Msg.GetToken()
	if token == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("token is required"))
	}
	browserSecret := auth.GetOAuthChoiceFromCookie(req.Header())
	if browserSecret == "" {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("the account choice is not bound to this browser"))
	}
	now := s.currentTime()
	choice, err := s.stateCfg.OAuthChoiceStore.Get(token, browserSecret, now)
	if err != nil {
		return nil, oauthChoiceStoreError(err)
	}
	account, err := s.oauthStore().BindOAuthIdentity(ctx, &store.OAuthBindInput{
		PrincipalID: int32(caller.ID),
		Identity:    storeIdentityFromChoice(choice),
	})
	if err != nil {
		return nil, oauthStoreError(err)
	}
	// The bind committed; consume the choice so its token cannot be replayed. A
	// failure here leaves an entry that expires on its own.
	if _, err := s.stateCfg.OAuthChoiceStore.Consume(token, browserSecret, now); err != nil {
		slog.Warn("failed to consume the bound OAuth account choice", log.WithError(err))
	}
	if choice.Identity.HasGroups {
		if err := s.syncUserGroups(ctx, caller, choice.Identity.Groups); err != nil {
			return nil, err
		}
	}
	workspaceID, err := s.oauthStore().GetWorkspaceID(ctx)
	if err != nil {
		slog.Error("failed to read the workspace id for the bound external account", log.WithError(err))
	}
	resp := connect.NewResponse(&v1pb.BindOAuthAccountToExistingResponse{
		ExternalAccount: externalAccountToV1(workspaceID, account),
		Redirect:        choice.Redirect,
	})
	resp.Header().Add("Set-Cookie", auth.GetOAuthChoiceCookie(ctx, s.store, "", time.Time{}).String())
	return resp, nil
}

// newOAuthAccountName picks the new principal's display name: the provider
// display name, then the email local part, then the localized "用户" fallback.
func newOAuthAccountName(identity state.OAuthChoiceIdentity) string {
	name := strings.TrimSpace(identity.DisplayName)
	if name == "" {
		if email := strings.TrimSpace(identity.Email); email != "" {
			if at := strings.IndexByte(email, '@'); at > 0 {
				name = email[:at]
			}
		}
	}
	if name == "" {
		name = "用户"
	}
	return clampUserTitle(name)
}

// CreateAccountFromOAuth creates a new end user for the pending OAuth identity
// and signs it in. It refuses an already signed-in caller, requires an active
// workspace user, and applies no signup, domain or password policy.
func (s *AuthService) CreateAccountFromOAuth(ctx context.Context, req *connect.Request[v1pb.CreateAccountFromOAuthRequest]) (*connect.Response[v1pb.CreateAccountFromOAuthResponse], error) {
	if caller, ok := GetUserFromContext(ctx); ok && caller != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("already signed in: sign out before creating another account"))
	}
	token := req.Msg.GetToken()
	if token == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("token is required"))
	}
	browserSecret := auth.GetOAuthChoiceFromCookie(req.Header())
	if browserSecret == "" {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("the account choice is not bound to this browser"))
	}
	now := s.currentTime()
	choice, err := s.stateCfg.OAuthChoiceStore.Get(token, browserSecret, now)
	if err != nil {
		return nil, oauthChoiceStoreError(err)
	}
	passwordHash, err := randomPasswordHash()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	created, err := s.oauthStore().CreateAccountFromOAuth(ctx, &store.CreateAccountFromOAuthInput{
		Identity:     storeIdentityFromChoice(choice),
		Name:         newOAuthAccountName(choice.Identity),
		PasswordHash: passwordHash,
	})
	if err != nil {
		return nil, oauthStoreError(err)
	}
	// The account exists; consume the choice so its token cannot create a second
	// one. A failure here leaves an entry that expires on its own.
	if _, err := s.stateCfg.OAuthChoiceStore.Consume(token, browserSecret, now); err != nil {
		slog.Warn("failed to consume the created OAuth account choice", log.WithError(err))
	}
	user := created.User
	if choice.Identity.HasGroups {
		if err := s.syncUserGroups(ctx, user, choice.Identity.Groups); err != nil {
			return nil, err
		}
		if refreshed, err := s.oauthStore().GetUserByID(ctx, user.ID); err == nil && refreshed != nil && !refreshed.MemberDeleted {
			user = refreshed
		}
	}

	accessToken, err := auth.GenerateAccessToken(user.Name, user.ID, s.profile.Mode, s.secret, auth.GetTokenDuration())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Errorf("failed to generate API access token"))
	}
	resp := connect.NewResponse(&v1pb.CreateAccountFromOAuthResponse{
		User:           convertToUser(user),
		Redirect:       choice.Redirect,
		EmailGenerated: created.EmailGenerated,
	})
	if err := s.setWebRefreshCookie(ctx, resp.Header(), user); err != nil {
		return nil, err
	}
	resp.Header().Add("Set-Cookie", auth.GetTokenCookie(ctx, s.store, accessToken).String())
	resp.Header().Add("Set-Cookie", auth.GetOAuthChoiceCookie(ctx, s.store, "", time.Time{}).String())
	if err := s.oauthStore().RecordLastLogin(ctx, user, now); err != nil {
		slog.Error("failed to update user profile", log.WithError(err), slog.Int("user_id", user.ID))
	}
	// The response reports the login this request just recorded, mirroring Login.
	responseUser := *user
	responseUser.Profile = profileWithLastLogin(user.Profile)
	resp.Msg.User = convertToUser(&responseUser)
	return resp, nil
}

// CancelOAuthAccountChoice discards a pending account choice. An unknown or
// expired choice is treated as already cancelled, so the page can always finish
// its cleanup.
func (s *AuthService) CancelOAuthAccountChoice(ctx context.Context, req *connect.Request[v1pb.CancelOAuthAccountChoiceRequest]) (*connect.Response[emptypb.Empty], error) {
	token := req.Msg.GetToken()
	if token == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("token is required"))
	}
	browserSecret := auth.GetOAuthChoiceFromCookie(req.Header())
	if browserSecret == "" {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("the account choice is not bound to this browser"))
	}
	if err := s.stateCfg.OAuthChoiceStore.Cancel(token, browserSecret, s.currentTime()); err != nil &&
		!errors.Is(err, state.ErrOAuthChoiceNotFound) && !errors.Is(err, state.ErrOAuthChoiceExpired) {
		return nil, oauthChoiceStoreError(err)
	}
	resp := connect.NewResponse(&emptypb.Empty{})
	resp.Header().Add("Set-Cookie", auth.GetOAuthChoiceCookie(ctx, s.store, "", time.Time{}).String())
	return resp, nil
}
