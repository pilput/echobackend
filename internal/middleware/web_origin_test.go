package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
)

func TestFrontendOrigin(t *testing.T) {
	cases := map[string]string{
		"https://Pilput.net:443/path?x=1": "https://pilput.net",
		"HTTPS://pilput.net":              "https://pilput.net",
		"http://localhost:3000/":          "http://localhost:3000",
		"http://localhost:80":             "http://localhost",
		"https://pilput.net:80":           "https://pilput.net:80",
		"http://[::1]:3000":               "http://[::1]:3000",
		"pilput.net":                      "",
		"data:text/plain,x":               "",
		"https://":                        "",
		"https://pilpüt.net":              "",
		"":                                "",
	}
	for rawURL, want := range cases {
		if got := FrontendOrigin(rawURL); got != want {
			t.Errorf("FrontendOrigin(%q) = %q, want %q", rawURL, got, want)
		}
	}
}

func TestCORSCredentialsOnlyForFrontendOnWebAuthRoutes(t *testing.T) {
	const frontend = "https://pilput.net"

	preflight := func(allowOrigins []string, path, origin string) http.Header {
		conf := testConfig()
		conf.HTTP.AllowOrigins = allowOrigins
		conf.Frontend.URL = frontend
		e := newTestEcho(conf)
		e.POST("/api/auth/web/login", func(c *echo.Context) error { return c.NoContent(http.StatusNoContent) })
		e.POST("/api/auth/login", func(c *echo.Context) error { return c.NoContent(http.StatusNoContent) })

		req := httptest.NewRequestWithContext(context.Background(), http.MethodOptions, path, nil)
		req.Header.Set(echo.HeaderOrigin, origin)
		req.Header.Set(echo.HeaderAccessControlRequestMethod, http.MethodPost)
		req.Header.Set(echo.HeaderAccessControlRequestHeaders, "content-type")
		return serve(e, req).Header()
	}

	// Works whether or not the general policy lists the frontend.
	for _, allowOrigins := range [][]string{{"*"}, {"https://other.example"}} {
		h := preflight(allowOrigins, "/api/auth/web/login", frontend)
		if h.Get(echo.HeaderAccessControlAllowOrigin) != frontend ||
			h.Get(echo.HeaderAccessControlAllowCredentials) != "true" ||
			h.Get(echo.HeaderAccessControlAllowHeaders) != "content-type" ||
			h.Get(echo.HeaderAccessControlAllowMethods) == "" {
			t.Fatalf("allowOrigins=%v headers = %v", allowOrigins, h)
		}
	}

	for _, tc := range []struct{ path, origin string }{
		{"/api/auth/web/login", "https://storage.pilput.net"},
		{"/api/auth/login", frontend},
	} {
		h := preflight([]string{"*"}, tc.path, tc.origin)
		if got := h.Get(echo.HeaderAccessControlAllowOrigin); got != "*" {
			t.Errorf("%+v allow-origin = %q, want *", tc, got)
		}
		if got := h.Get(echo.HeaderAccessControlAllowCredentials); got != "" {
			t.Errorf("%+v allow-credentials = %q, want none", tc, got)
		}
	}
}
