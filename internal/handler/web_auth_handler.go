package handler

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"echobackend/config"
	apperrors "echobackend/internal/apperror"
	"echobackend/internal/dto"
	"echobackend/internal/model"
	"echobackend/internal/service"
	"echobackend/pkg/applog"
	"echobackend/pkg/response"

	"github.com/labstack/echo/v5"
)

const (
	// The __Host- prefix makes browsers insist on Secure, Path=/ and no Domain,
	// so other pilput.net subdomains can neither read nor overwrite the cookie.
	secureRefreshCookie = "__Host-refresh_token"
	// Plain-http local development only: __Host- requires Secure.
	insecureRefreshCookie = "refresh_token"
)

var webAuthLog = applog.Component("web_auth")

// WebAuthHandler serves browser sessions (/api/auth/web/*).
//
// The refresh token travels only in an HttpOnly cookie, so page scripts never
// see it. The JSON endpoints (/api/auth/login, /refresh, /logout) stay for
// native clients and never read this cookie; these endpoints never return a
// refresh token in a body. Keep it that way: a route that takes the cookie and
// answers with the token would hand it to any injected script.
//
// Every route sits behind middleware.RequireOrigin (CSRF).
type WebAuthHandler struct {
	authService     service.AuthService
	activityService service.AuthActivityService
	secure          bool
	cookieMaxAge    int
}

func NewWebAuthHandler(
	authService service.AuthService,
	activityService service.AuthActivityService,
	frontendConfig config.FrontendConfig,
	refreshTokenExpiry time.Duration,
) *WebAuthHandler {
	return &WebAuthHandler{
		authService:     authService,
		activityService: activityService,
		// Secure unless the frontend is explicitly served over plain http.
		secure:       !strings.HasPrefix(strings.ToLower(frontendConfig.URL), "http://"),
		cookieMaxAge: int(refreshTokenExpiry.Seconds()),
	}
}

// Login handles POST /api/auth/web/login.
func (h *WebAuthHandler) Login(c *echo.Context) error {
	var req dto.LoginRequest
	if err := c.Bind(&req); err != nil {
		return response.BadRequest(c, "Invalid request format", err)
	}
	if err := c.Validate(req); err != nil {
		return response.FromValidateError(c, err)
	}

	accessToken, refreshToken, user, err := h.authService.Login(
		c.Request().Context(), req.Identifier, req.Password, c.RealIP(), c.Request().UserAgent())
	if err != nil {
		return respondLoginError(c, err)
	}
	return h.startSession(c, "Login successful", accessToken, refreshToken, user)
}

// Refresh handles POST /api/auth/web/refresh, which takes no body. A dead
// session also clears the cookie; any other failure (e.g. the database) keeps
// it for a retry.
func (h *WebAuthHandler) Refresh(c *echo.Context) error {
	token := h.refreshCookie(c)
	if token == "" {
		return respondRefreshError(c, apperrors.ErrInvalidToken)
	}

	accessToken, refreshToken, user, err := h.authService.RefreshToken(
		c.Request().Context(), token, c.RealIP(), c.Request().UserAgent())
	if err != nil {
		if errors.Is(err, apperrors.ErrInvalidToken) || errors.Is(err, apperrors.ErrTokenExpired) {
			h.clearRefreshCookie(c)
		}
		return respondRefreshError(c, err)
	}
	return h.startSession(c, "Token refreshed successfully", accessToken, refreshToken, user)
}

// Logout handles POST /api/auth/web/logout. The cookie is the credential, so
// logging out works after the access token has expired. It always clears the
// cookie.
func (h *WebAuthHandler) Logout(c *echo.Context) error {
	if token := h.refreshCookie(c); token != "" {
		ctx := c.Request().Context()
		userID, err := h.authService.LogoutByRefreshToken(ctx, token)
		if err != nil {
			webAuthLog.Error("failed to revoke the session on logout", "error", err)
		} else if userID != "" {
			h.activityService.LogActivity(ctx, &userID, model.ActivityLogout, model.StatusSuccess,
				c.RealIP(), c.Request().UserAgent(), nil, nil)
		}
	}

	h.clearRefreshCookie(c)
	return response.Success(c, "Logout successful", nil)
}

// ExchangeOAuthCode handles POST /api/auth/web/oauth/exchange, the only way to
// redeem a GitHub login code. Those codes land in a frontend URL, which an
// injected script can read, so they must never be exchangeable for a refresh
// token in a body.
func (h *WebAuthHandler) ExchangeOAuthCode(c *echo.Context) error {
	var req dto.OAuthExchangeRequest
	if err := c.Bind(&req); err != nil {
		return response.BadRequest(c, "Invalid request format", err)
	}
	if err := c.Validate(req); err != nil {
		return response.FromValidateError(c, err)
	}

	accessToken, refreshToken, user, err := h.authService.ExchangeOAuthCode(c.Request().Context(), req.Code)
	if errors.Is(err, apperrors.ErrInvalidToken) {
		return response.Unauthorized(c, "Invalid or expired OAuth code")
	}
	if err != nil {
		return response.InternalServerError(c, "Failed to exchange OAuth code", err)
	}
	return h.startSession(c, "OAuth code exchanged successfully", accessToken, refreshToken, user)
}

// startSession puts the refresh token in the cookie and everything else in the
// body. The cookie slides with the session. It can outlive the absolute
// session cap, which the server enforces on refresh.
func (h *WebAuthHandler) startSession(c *echo.Context, message, accessToken, refreshToken string, user *model.User) error {
	h.setRefreshCookie(c, refreshToken, h.cookieMaxAge)
	return response.Success(c, message, map[string]any{
		"access_token": accessToken,
		"user": map[string]any{
			"id":       user.ID,
			"email":    user.Email,
			"username": user.Username,
		},
	})
}

func (h *WebAuthHandler) cookieName() string {
	if h.secure {
		return secureRefreshCookie
	}
	return insecureRefreshCookie
}

// refreshCookie returns the refresh token cookie, or "" without one.
func (h *WebAuthHandler) refreshCookie(c *echo.Context) string {
	cookie, err := c.Cookie(h.cookieName())
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (h *WebAuthHandler) clearRefreshCookie(c *echo.Context) {
	h.setRefreshCookie(c, "", -1) // rendered as Max-Age=0
}

func (h *WebAuthHandler) setRefreshCookie(c *echo.Context, token string, maxAge int) {
	c.SetCookie(&http.Cookie{
		Name:     h.cookieName(),
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   h.secure,
		SameSite: http.SameSiteStrictMode,
	})
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
}
