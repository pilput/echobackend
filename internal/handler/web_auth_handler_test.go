package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"echobackend/config"
	apperrors "echobackend/internal/apperror"
	"echobackend/internal/model"

	"github.com/labstack/echo/v5"
)

func newWebAuthHandler(svc *mockAuthService, frontendURL string) *WebAuthHandler {
	return NewWebAuthHandler(svc, &mockAuthActivityService{}, config.FrontendConfig{URL: frontendURL}, time.Minute)
}

func issueTestTokens() (string, string, *model.User, error) {
	return "access-123", "pl_secret", &model.User{ID: "user-1", Email: "user@example.com"}, nil
}

func TestWebAuthTokenIsInCookieAndNeverInBody(t *testing.T) {
	svc := &mockAuthService{
		loginFn: func(context.Context, string, string, string, string) (string, string, *model.User, error) {
			return issueTestTokens()
		},
		refreshTokenFn: func(_ context.Context, token string) (string, string, *model.User, error) {
			if token != "pl_old" {
				t.Errorf("refreshed %q, want the cookie's token", token)
			}
			return issueTestTokens()
		},
		exchangeOAuthCodeFn: func(context.Context, string) (string, string, *model.User, error) {
			return issueTestTokens()
		},
	}
	secure := "__Host-refresh_token=pl_secret; Path=/; Max-Age=60; HttpOnly; Secure; SameSite=Strict"
	insecure := "refresh_token=pl_secret; Path=/; Max-Age=60; HttpOnly; SameSite=Strict"

	for _, env := range []struct{ url, oldCookie, want string }{
		{"https://pilput.net", "__Host-refresh_token=pl_old", secure},
		{"http://localhost:3000", "refresh_token=pl_old", insecure},
	} {
		h := newWebAuthHandler(svc, env.url)
		for name, tc := range map[string]struct {
			call echo.HandlerFunc
			body string
		}{
			"login":    {h.Login, `{"identifier":"cecep","password":"secret123"}`},
			"refresh":  {h.Refresh, ""},
			"exchange": {h.ExchangeOAuthCode, `{"code":"oc_x"}`},
		} {
			t.Run(name+" "+env.url, func(t *testing.T) {
				c, rec := newAuthTestContext(t, http.MethodPost, "/api/auth/web/"+name, tc.body)
				// HTTP/2 clients may split cookies over several headers.
				c.Request().Header.Add(echo.HeaderCookie, "a=1; b=2")
				c.Request().Header.Add(echo.HeaderCookie, env.oldCookie)

				if err := tc.call(c); err != nil {
					t.Fatal(err)
				}
				if rec.Code != http.StatusOK {
					t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
				}
				if got := rec.Header().Get(echo.HeaderSetCookie); got != env.want {
					t.Errorf("Set-Cookie = %q, want %q", got, env.want)
				}
				if got := rec.Header().Get(echo.HeaderCacheControl); got != "no-store" {
					t.Errorf("Cache-Control = %q, want no-store", got)
				}
				body := rec.Body.String()
				if strings.Contains(body, "pl_secret") || strings.Contains(body, "refresh_token") || !strings.Contains(body, "access-123") {
					t.Errorf("body = %s", body)
				}
			})
		}
	}
}

func TestWebRefreshIgnoresTokenInBodyAndEmptyCookie(t *testing.T) {
	h := newWebAuthHandler(&mockAuthService{
		refreshTokenFn: func(context.Context, string) (string, string, *model.User, error) {
			t.Error("must not look up a token")
			return "", "", nil, apperrors.ErrInvalidToken
		},
	}, "https://pilput.net")

	// The plain cookie name is not accepted when the frontend uses https.
	for _, cookie := range []string{"", "__Host-refresh_token=", "refresh_token=pl_plain"} {
		c, rec := newAuthTestContext(t, http.MethodPost, "/api/auth/web/refresh", `{"refresh_token":"pl_body"}`)
		c.Request().Header.Set(echo.HeaderCookie, cookie)
		if err := h.Refresh(c); err != nil {
			t.Fatal(err)
		}
		if out := decodeAuthResponse(t, rec); rec.Code != http.StatusUnauthorized || out.Message != "Invalid or expired refresh token" {
			t.Errorf("cookie %q: status=%d message=%q", cookie, rec.Code, out.Message)
		}
	}
}

func TestWebRefreshClearsCookieOnlyForDeadSessions(t *testing.T) {
	for _, tc := range []struct {
		err        error
		wantStatus int
		wantClear  bool
	}{
		{apperrors.ErrInvalidToken, http.StatusUnauthorized, true},
		{apperrors.ErrTokenExpired, http.StatusUnauthorized, true},
		{errors.New("connection refused"), http.StatusInternalServerError, false},
	} {
		h := newWebAuthHandler(&mockAuthService{
			refreshTokenFn: func(context.Context, string) (string, string, *model.User, error) {
				return "", "", nil, tc.err
			},
		}, "https://pilput.net")
		c, rec := newAuthTestContext(t, http.MethodPost, "/api/auth/web/refresh", "")
		c.Request().Header.Set(echo.HeaderCookie, "__Host-refresh_token=pl_old")
		if err := h.Refresh(c); err != nil {
			t.Fatal(err)
		}
		cleared := strings.Contains(rec.Header().Get(echo.HeaderSetCookie), "Max-Age=0")
		if rec.Code != tc.wantStatus || cleared != tc.wantClear {
			t.Errorf("%v: status=%d cleared=%v", tc.err, rec.Code, cleared)
		}
	}
}

func TestWebLogoutAlwaysClearsCookie(t *testing.T) {
	for _, tc := range []struct {
		cookie, wantToken string
		err               error
	}{
		{"", "", nil},
		{"__Host-refresh_token=pl_old", "pl_old", nil},
		{"__Host-refresh_token=pl_old", "pl_old", errors.New("connection refused")},
	} {
		var gotToken string
		h := newWebAuthHandler(&mockAuthService{
			logoutByTokenFn: func(_ context.Context, token string) (string, error) {
				gotToken = token
				return "user-1", tc.err
			},
		}, "https://pilput.net")
		c, rec := newAuthTestContext(t, http.MethodPost, "/api/auth/web/logout", "")
		c.Request().Header.Set(echo.HeaderCookie, tc.cookie)
		if err := h.Logout(c); err != nil {
			t.Fatal(err)
		}
		want := "__Host-refresh_token=; Path=/; Max-Age=0; HttpOnly; Secure; SameSite=Strict"
		if got := rec.Header().Get(echo.HeaderSetCookie); rec.Code != http.StatusOK || got != want || gotToken != tc.wantToken {
			t.Errorf("%+v: status=%d Set-Cookie=%q token=%q", tc, rec.Code, got, gotToken)
		}
	}
}

func TestJSONRefreshIgnoresWebCookie(t *testing.T) {
	h := NewAuthHandler(&mockAuthService{
		refreshTokenFn: func(context.Context, string) (string, string, *model.User, error) {
			t.Error("must not read the web cookie")
			return "", "", nil, apperrors.ErrInvalidToken
		},
	}, &mockAuthActivityService{}, config.FrontendConfig{})
	c, rec := newAuthTestContext(t, http.MethodPost, "/api/auth/refresh", "{}")
	c.Request().Header.Set(echo.HeaderCookie, "__Host-refresh_token=pl_cookie; refresh_token=pl_cookie")
	if err := h.RefreshToken(c); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}
