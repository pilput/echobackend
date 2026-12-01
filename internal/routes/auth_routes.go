package routes

import (
	appmiddleware "echobackend/internal/middleware"
	"time"

	"github.com/labstack/echo/v5"
)

func (r *Routes) setupAuthRoutes(api *echo.Group) {
	auth := api.Group("/auth")
	loginRateLimit := appmiddleware.FixedWindowRateLimiterWithCache(r.cache, "auth:login", 5, 5*time.Minute)
	registerRateLimit := appmiddleware.FixedWindowRateLimiterWithCache(r.cache, "auth:register", 5, 5*time.Minute)
	forgotPasswordRateLimit := appmiddleware.FixedWindowRateLimiterWithCache(r.cache, "auth:forgot-password", 3, 5*time.Minute)
	resetPasswordRateLimit := appmiddleware.FixedWindowRateLimiterWithCache(r.cache, "auth:reset-password", 5, 5*time.Minute)
	accountDeletionRequestRateLimit := appmiddleware.FixedWindowRateLimiterWithCache(r.cache, "auth:account-delete-request", 3, 5*time.Minute)
	accountDeletionConfirmRateLimit := appmiddleware.FixedWindowRateLimiterWithCache(r.cache, "auth:account-delete-confirm", 5, 5*time.Minute)
	refreshRateLimit := appmiddleware.FixedWindowRateLimiterWithCache(r.cache, "auth:refresh", 30, time.Minute)
	oauthExchangeRateLimit := appmiddleware.FixedWindowRateLimiterWithCache(r.cache, "auth:oauth-exchange", 10, time.Minute)
	checkUsernameRateLimit := appmiddleware.FixedWindowRateLimiterWithCache(r.cache, "auth:check-username", 20, 5*time.Minute)
	{
		auth.POST("/register", r.authHandler.Register, registerRateLimit)
		auth.POST("/login", r.authHandler.Login, loginRateLimit)
		auth.POST("/forgot-password", r.authHandler.ForgotPassword, forgotPasswordRateLimit)
		auth.POST("/reset-password", r.authHandler.ResetPassword, resetPasswordRateLimit)
		auth.POST("/refresh", r.authHandler.RefreshToken, refreshRateLimit)
		auth.POST("/check-username", r.authHandler.CheckUsername, checkUsernameRateLimit)
		auth.POST("/logout", r.authHandler.Logout, r.authMiddleware.Auth())
		auth.GET("/profile", r.authHandler.GetProfile, r.authMiddleware.Auth())
		auth.PUT("/profile", r.authHandler.UpdateProfile, r.authMiddleware.Auth())
		// Deleting an account takes two steps: the request emails a one-time
		// link, and only the confirm call with that link's token deletes it.
		auth.POST("/account/delete-request", r.authHandler.RequestAccountDeletion, r.authMiddleware.Auth(), accountDeletionRequestRateLimit)
		auth.POST("/account/delete-confirm", r.authHandler.ConfirmAccountDeletion, accountDeletionConfirmRateLimit)
		auth.PATCH("/password", r.authHandler.ChangePassword, r.authMiddleware.Auth())
		auth.GET("/activity-logs", r.authHandler.GetActivityLogs, r.authMiddleware.Auth())
		auth.GET("/activity-logs/recent", r.authHandler.GetRecentActivity, r.authMiddleware.Auth())
		auth.GET("/activity-logs/failed-logins", r.authHandler.GetFailedLogins, r.authMiddleware.Auth(), r.authMiddleware.AuthAdmin())
		// Admin session termination (OWASP ASVS v5.0 7.4.5). The platform-wide
		// revoke is a POST, not a DELETE on the collection, so it cannot be
		// triggered by trimming a user id off the URL below — and it takes a
		// confirmation body.
		auth.POST("/sessions/revoke-all", r.authHandler.RevokeAllSessions, r.authMiddleware.Auth(), r.authMiddleware.AuthAdmin())
		auth.DELETE("/sessions/:userId", r.authHandler.RevokeUserSessions, r.authMiddleware.Auth(), r.authMiddleware.AuthAdmin())
		auth.GET("/oauth/github", r.authHandler.GithubOAuthRedirect)
		auth.GET("/oauth/github/callback", r.authHandler.GithubOAuthCallback)
		// There is deliberately no JSON /oauth/exchange: see
		// WebAuthHandler.ExchangeOAuthCode.

		// Browser sessions. They share the JSON endpoints' budgets, so using
		// both does not double the allowed attempts. The origin check comes
		// first: a cross-site request never consumes the visitor's budget. It
		// is set per route because group middleware would also answer unknown
		// paths.
		webOrigin := appmiddleware.RequireOrigin(appmiddleware.FrontendOrigin(r.config.Frontend.URL))
		auth.POST("/web/login", r.webAuthHandler.Login, webOrigin, loginRateLimit)
		auth.POST("/web/refresh", r.webAuthHandler.Refresh, webOrigin, refreshRateLimit)
		auth.POST("/web/logout", r.webAuthHandler.Logout, webOrigin)
		auth.POST("/web/oauth/exchange", r.webAuthHandler.ExchangeOAuthCode, webOrigin, oauthExchangeRateLimit)
	}
}
