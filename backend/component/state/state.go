package state

import (
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/metrics"
)

type State struct {
	// TokenRevocationCache caches lookups in the persistent revoked_token table,
	// which is the authority; see RevocationCache.
	TokenRevocationCache *RevocationCache
	// GrantRevocationCache caches whether an MCP access token's connected app is
	// still live, in front of the grant row, which is the authority. It is a
	// separate instance from TokenRevocationCache: token entries are written on
	// every authenticated request, so sharing one bounded cache would let token
	// traffic evict connection entries.
	GrantRevocationCache *RevocationCache
	// instanceConnections hands out the per-instance connection budget to every
	// path that opens a driver against a target database; a path that dials
	// without acquiring here escapes the instance's limit.
	instanceConnections *connectionGovernor
	// LoginLimiter throttles failed password logins per account and per source.
	LoginLimiter *LoginLimiter
	// LoginRequestLimiter bounds anonymous Login requests per source and
	// globally, before either the account limiter or bcrypt runs.
	LoginRequestLimiter *WindowLimiter
	// CreateUserRequestLimiter bounds anonymous CreateUser requests per source
	// and globally; each one checks email existence and hashes a password.
	CreateUserRequestLimiter *WindowLimiter
	// LogoutRequestLimiter bounds anonymous Logout requests per source and
	// globally; each one writes a ledger row even when the revocation it asks
	// for is a repeated no-op.
	LogoutRequestLimiter *WindowLimiter
	// PrincipalRequestLimiter bounds the ledger-writing calls of a signed-in
	// caller, keyed by principal and procedure; the ledger never shrinks, so its
	// growth is bounded for an authenticated caller too. See
	// PrincipalThrottleInterceptor.
	PrincipalRequestLimiter *WindowLimiter
	// OAuthFlowStore holds the in-flight OAuth authorization-code flows started
	// by StartOAuth and StartIdentityProviderTest.
	OAuthFlowStore *OAuthFlowStore
	// OAuthChoiceStore holds the pending account choices produced when an OAuth
	// login matches no account.
	OAuthChoiceStore *OAuthChoiceStore
	// OAuthStartRequestLimiter bounds StartOAuth and StartIdentityProviderTest
	// requests per source and globally, before the handler adds a flow to
	// OAuthFlowStore. Without it an anonymous caller fills the bounded flow store
	// and evicts the state of everyone who is mid-sign-in.
	OAuthStartRequestLimiter *WindowLimiter
	// DeviceLoginStore holds the in-flight device authorization requests.
	DeviceLoginStore *DeviceLoginStore
	// DeviceLoginLimiter throttles CreateDeviceLogin per source address.
	DeviceLoginLimiter *WindowLimiter
	// DeviceLoginLookupLimiter throttles GetDeviceLogin and ApproveDeviceLogin
	// per caller, so holding an account does not buy unlimited guesses at
	// someone else's user code.
	DeviceLoginLookupLimiter *WindowLimiter
	// OAuthAuthorizationRequestStore holds the pending OAuth 2.1 authorization
	// requests and the single-use authorization codes minted from them.
	OAuthAuthorizationRequestStore *OAuthAuthorizationRequestStore
	// MCPCallLimiter throttles MCP tool calls per principal. The endpoint is a
	// remote entry point a model drives, and every call reads the registry and
	// writes a ledger row.
	MCPCallLimiter *WindowLimiter
	// MCPSourceCallLimiter bounds requests to the MCP endpoint per source
	// address, counted before the bearer check, so an unauthenticated probe is
	// bounded even though it never becomes a tool call.
	MCPSourceCallLimiter *WindowLimiter
	// ReportShareRequestLimiter bounds anonymous public report reads per source
	// address. A link is meant to be forwarded, so the budget is loose enough
	// for a shared document read by a group, and tight enough that one caller
	// cannot crawl the store through tokens it holds.
	ReportShareRequestLimiter *WindowLimiter
	// ReportShareTokenRequestLimiter bounds anonymous public report reads per
	// token digest, so a leaked link cannot be used to drive unbounded work even
	// from many addresses.
	ReportShareTokenRequestLimiter *WindowLimiter
	// ReportShareCandidateRequestLimiter bounds the share picker's search per
	// signed-in caller and per deployment. Each search runs two ILIKE '%query%'
	// scans, so the budget bounds a scripted loop, not normal typing: the dialog
	// debounces typed searches, and a person cannot type fast enough to reach it.
	ReportShareCandidateRequestLimiter *WindowLimiter
}

func New(m *metrics.Metrics) (*State, error) {
	revocationCache, err := newRevocationCache()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to create token revocation cache")
	}
	grantRevocationCache, err := newRevocationCache()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to create grant revocation cache")
	}
	return &State{
		instanceConnections:                newConnectionGovernor(m),
		TokenRevocationCache:               revocationCache,
		GrantRevocationCache:               grantRevocationCache,
		LoginLimiter:                       newLoginLimiter(),
		LoginRequestLimiter:                newLoginRequestLimiter(),
		CreateUserRequestLimiter:           newCreateUserRequestLimiter(),
		LogoutRequestLimiter:               newLogoutRequestLimiter(),
		PrincipalRequestLimiter:            newPrincipalRequestLimiter(),
		OAuthFlowStore:                     newOAuthFlowStore(),
		OAuthChoiceStore:                   newOAuthChoiceStore(),
		OAuthStartRequestLimiter:           newOAuthStartRequestLimiter(),
		DeviceLoginStore:                   newDeviceLoginStore(),
		DeviceLoginLimiter:                 newDeviceLoginCreateLimiter(),
		DeviceLoginLookupLimiter:           newDeviceLoginLookupLimiter(),
		OAuthAuthorizationRequestStore:     NewOAuthAuthorizationRequestStore(),
		MCPCallLimiter:                     newMCPCallLimiter(),
		MCPSourceCallLimiter:               newMCPSourceCallLimiter(),
		ReportShareRequestLimiter:          newReportShareRequestLimiter(),
		ReportShareTokenRequestLimiter:     newReportShareTokenRequestLimiter(),
		ReportShareCandidateRequestLimiter: newReportShareCandidateRequestLimiter(),
	}, nil
}
