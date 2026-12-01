package server

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/pkg/errors"

	"github.com/Ranxy/metaxisdata/backend/common/log"
	"github.com/Ranxy/metaxisdata/backend/common/version"
	"github.com/Ranxy/metaxisdata/backend/config"
	"github.com/Ranxy/metaxisdata/backend/metrics"

	connectcors "connectrpc.com/cors"
)

func configureEchoRouters(
	e *echo.Echo,
	profile *config.Profile,
	m *metrics.Metrics,
) {
	e.Use(recoverMiddleware)

	// Installed early so requests refused by the body limit or CSRF protection are
	// still counted. It labels by route template, never the raw path, and skips
	// health, pprof and the REST gateway's loopback self-request.
	e.Use(httpMetricsMiddleware(m))

	// A public report link opens a signed-out reader on a document whose URL is
	// the credential: it must not be cached, indexed or leak through a Referer to
	// whatever the report links to. The middleware marks only the /share/ shell
	// and leaves every other response alone.
	e.Use(publicSharePageHeaders)

	// The SPA is the only document this server serves and it rides on an
	// HttpOnly session cookie, so it must not be framed (the /device approval
	// page is the one a clickjacker wants) and may load nothing but its own
	// code. HSTS is deliberately not set: it needs a trustworthy https signal,
	// and the middleware would take a caller-supplied X-Forwarded-Proto as one.
	e.Use(middleware.SecureWithConfig(middleware.SecureConfig{
		// Deprecated, and only harmful in browsers that still honor it.
		XSSProtection:         "",
		ContentTypeNosniff:    "nosniff",
		XFrameOptions:         "DENY",
		ContentSecurityPolicy: contentSecurityPolicy,
	}))

	// Cap the request body. The REST gateway allowed up to 100MB to be received
	// but never bounded what a client could send.
	e.Use(middleware.BodyLimit("100M"))

	// CORS is installed only for explicitly configured origins. A credentialed
	// CORS policy that echoes any origin lets any website issue authenticated
	// requests, so the wide-open dev default is gone.
	if len(profile.CORSAllowOrigins) > 0 {
		e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
			AllowOrigins:     profile.CORSAllowOrigins,
			AllowMethods:     []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodOptions},
			AllowHeaders:     connectcors.AllowedHeaders(),
			ExposeHeaders:    connectcors.ExposedHeaders(),
			AllowCredentials: true,
		}))
	}

	// Defense in depth for the cookie-based web login: a state-changing request
	// that rides a session cookie must come from a trusted origin.
	e.Use(csrfProtectionMiddleware(profile))

	e.Use(middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		LogURI:    true,
		LogMethod: true,
		LogStatus: true,
		LogError:  true,
		LogValuesFunc: func(_ echo.Context, values middleware.RequestLoggerValues) error {
			if values.Error != nil {
				slog.Error("echo request logger", "method", values.Method, "uri", redactShareLinkURI(values.URI), "status", values.Status, log.WithError(values.Error))
			}
			return nil
		},
	}))

	// /api/version reports the build metadata the binary was produced from,
	// which the SPA renders in its user menu. It is registered before the SPA
	// catch-all and is anonymous like /healthz: a version is not a secret and
	// an operator's uptime check should not need a session.
	e.GET("/api/version", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{
			"version":    version.Version,
			"git_commit": version.GitCommit,
			"build_time": version.BuildTime,
		})
	})

	embedFrontend(e)

	e.HideBanner = true
	e.HidePort = true

	registerPprof(e, &profile.RuntimeDebug)

	// /metrics is not served on the API port. It moved to the dedicated
	// --metrics-addr listener, which is off by default and independent of the
	// runtime debug switch (see backend/server/server.go).

	e.GET("/healthz", func(c echo.Context) error {
		return c.String(http.StatusOK, "OK")
	})
}

// contentSecurityPolicy is served with every response. Scripts are restricted
// to what the bundle ships — no inline script and no eval — which is also the
// second line of defense behind the link whitelist in
// backend/plugin/openlineage/airflow_links.go. Three relaxations are needed by
// the SPA and are the least that keeps it working: Vue binds dynamic styles and
// monaco-editor injects a stylesheet at runtime (`style-src`), monaco ships its
// glyphs as data: images (`img-src`) and loads a same-origin module worker
// (`worker-src`). eval is not among them: vue-i18n compiles its catalogs with
// JIT (see frontend/vite.config.ts). `base-uri 'none'` and `form-action 'self'`
// cost nothing today — the app has no <base> and every form is submitted by
// script to its own origin — and keep an injected <base> or <form> from
// re-pointing relative URLs or posting the session elsewhere. The Vite dev
// server serves the SPA itself and sends none of these headers.
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; " +
	"worker-src 'self'; " +
	"object-src 'none'; " +
	"base-uri 'none'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// publicSharePageHeaders marks the anonymous report page's SPA shell. The token
// is in the path, so the response carries no-store, noindex and no-referrer:
// caching would leave the document on disk after revocation, indexing would
// publish a credential, and a Referer would hand the token to a third-party
// destination the report content links to.
func publicSharePageHeaders(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if strings.HasPrefix(c.Request().URL.Path, "/share/") {
			header := c.Response().Header()
			header.Set("Cache-Control", "no-store")
			header.Set("X-Robots-Tag", "noindex")
			header.Set("Referrer-Policy", "no-referrer")
		}
		return next(c)
	}
}

// redactShareLinkURI removes the token from a logged request URI. A public link
// token is a bearer capability, and the request log is forwarded to operator
// log stores that outlive the link.
func redactShareLinkURI(uri string) string {
	path, query, hasQuery := strings.Cut(uri, "?")
	if !strings.HasPrefix(path, "/share/") {
		return uri
	}
	if !hasQuery {
		return "/share/{token}"
	}
	return "/share/{token}?" + query
}

func recoverMiddleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		defer func() {
			if r := recover(); r != nil {
				err, ok := r.(error)
				if !ok {
					err = errors.Errorf("%v", r)
				}
				slog.Error("Middleware PANIC RECOVER", log.WithError(err), log.Stack("panic-stack"))

				c.Error(err)
			}
		}()
		return next(c)
	}
}
