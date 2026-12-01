package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

// The anonymous report page's URL carries the credential, so its shell must not
// be stored, indexed or used as a referrer. Every other response keeps the
// shared headers the app already sends.
func TestPublicSharePageHeaders(t *testing.T) {
	t.Parallel()

	e := echo.New()
	e.Use(publicSharePageHeaders)
	e.GET("/*", func(c echo.Context) error { return c.String(http.StatusOK, "ok") })

	recorder := httptest.NewRecorder()
	e.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/share/7fJt0Q", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
	require.Equal(t, "noindex", recorder.Header().Get("X-Robots-Tag"))
	require.Equal(t, "no-referrer", recorder.Header().Get("Referrer-Policy"))

	plain := httptest.NewRecorder()
	e.ServeHTTP(plain, httptest.NewRequest(http.MethodGet, "/reports/ws/abc", nil))
	require.Empty(t, plain.Header().Get("X-Robots-Tag"))
	require.Empty(t, plain.Header().Get("Cache-Control"))
}

// A share token must never reach a request log, including when a query string
// or a same-prefix path rides along.
func TestRedactShareLinkURI(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"/share/7fJt0Q":                  "/share/{token}",
		"/share/7fJt0Q?redirect=%2Fhome": "/share/{token}?redirect=%2Fhome",
		"/reports/ws/abc":                "/reports/ws/abc",
		"/shares/7fJt0Q":                 "/shares/7fJt0Q",
		"/":                              "/",
	}
	for uri, expected := range cases {
		require.Equal(t, expected, redactShareLinkURI(uri), "redacting %q", uri)
	}
}
