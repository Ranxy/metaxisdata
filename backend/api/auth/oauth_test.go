package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGeneratePKCEProducesAnS256Challenge(t *testing.T) {
	t.Parallel()

	verifier, challenge, err := GeneratePKCE()
	require.NoError(t, err)
	require.Len(t, verifier, 43, "43 unreserved characters carry more than 256 bits")
	sum := sha256.Sum256([]byte(verifier))
	require.Equal(t, base64.RawURLEncoding.EncodeToString(sum[:]), challenge)

	otherVerifier, _, err := GeneratePKCE()
	require.NoError(t, err)
	require.NotEqual(t, verifier, otherVerifier)
}

func TestOAuthPendingCookiesAreHttpOnlyBrowserBoundAndDistinct(t *testing.T) {
	t.Parallel()

	require.NotEqual(t, OAuthFlowCookieName, OAuthChoiceCookieName)
	require.NotEqual(t, OAuthFlowCookieName, AccessTokenCookieName)
	require.NotEqual(t, OAuthChoiceCookieName, RefreshTokenCookieName)

	expiresAt := time.Now().Add(10 * time.Minute).Truncate(time.Second)
	for _, cookie := range []*http.Cookie{
		GetOAuthFlowCookie(context.Background(), nil, "flow-secret", expiresAt),
		GetOAuthChoiceCookie(context.Background(), nil, "choice-secret", expiresAt),
	} {
		require.True(t, cookie.HttpOnly, "page JavaScript must not read the binding secret")
		require.Equal(t, "/", cookie.Path)
		require.Equal(t, expiresAt, cookie.Expires)
		require.Equal(t, http.SameSiteLaxMode, cookie.SameSite, "an http deployment gets Lax")
		require.False(t, cookie.Secure)
	}

	cleared := GetOAuthChoiceCookie(context.Background(), nil, "", time.Time{})
	require.Equal(t, OAuthChoiceCookieName, cleared.Name)
	require.Empty(t, cleared.Value)
	require.True(t, cleared.Expires.Before(time.Now()), "clearing must expire the cookie")

	// A deployment served over https switches to the cross-site cookie shape,
	// derived from the server-side external URL just like the session cookies.
	secure, sameSite := cookieSecurityForExternalURL("https://mx.example.com")
	cookie := oauthPendingCookie(OAuthFlowCookieName, "flow-secret", expiresAt, secure, sameSite)
	require.True(t, cookie.Secure)
	require.Equal(t, http.SameSiteNoneMode, cookie.SameSite)
}

func TestGetOAuthCookiesFromHeaders(t *testing.T) {
	t.Parallel()

	headers := http.Header{}
	headers.Add("Cookie", "other=1; "+OAuthFlowCookieName+"=flow-secret; "+OAuthChoiceCookieName+"=choice-secret")
	require.Equal(t, "flow-secret", GetOAuthFlowFromCookie(headers))
	require.Equal(t, "choice-secret", GetOAuthChoiceFromCookie(headers))

	require.Empty(t, GetOAuthFlowFromCookie(http.Header{}))
	require.Empty(t, GetOAuthChoiceFromCookie(http.Header{"Cookie": []string{"other=1"}}))
}
