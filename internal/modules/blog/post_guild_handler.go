package blog

import (
	"errors"

	"echobackend/internal/middleware"
	"echobackend/pkg/response"
	"echobackend/pkg/validator"

	"github.com/labstack/echo/v5"
)

// PostGuildHandler serves the endpoints linking posts and guilds.
type PostGuildHandler struct {
	service PostGuildService
}

// NewPostGuildHandler builds a PostGuildHandler.
func NewPostGuildHandler(service PostGuildService) *PostGuildHandler {
	return &PostGuildHandler{service: service}
}

func (h *PostGuildHandler) respondError(c *echo.Context, message string, err error) error {
	switch {
	case errors.Is(err, ErrPostNotFound), errors.Is(err, ErrGuildNotFound):
		return response.NotFound(c, message, err)
	case errors.Is(err, ErrGuildPublishForbidden), errors.Is(err, ErrGuildManageForbidden):
		return response.Forbidden(c, err.Error())
	default:
		return response.InternalServerError(c, message, err)
	}
}

// ListGuildPosts serves GET /guilds/:slug/posts.
func (h *PostGuildHandler) ListGuildPosts(c *echo.Context) error {
	limit, offset := response.ParsePaginationParams(c, 10)

	posts, total, err := h.service.ListGuildPosts(c.Request().Context(), c.Param("slug"), limit, offset)
	if err != nil {
		return h.respondError(c, "Failed to get guild posts", err)
	}

	TruncatePostBodies(posts, 250)

	return response.SuccessWithMeta(c, "Successfully retrieved guild posts", posts,
		response.CalculatePaginationMeta(total, offset, limit))
}

// PublishToGuild serves PUT /posts/me/:id/guild.
func (h *PostGuildHandler) PublishToGuild(c *echo.Context) error {
	postID := c.Param("id")
	if !validator.IsValidUUID(postID) {
		return response.BadRequest(c, "Invalid post ID", nil)
	}
	var req SetPostGuildRequest
	if err := c.Bind(&req); err != nil {
		return response.BadRequest(c, "Failed to publish post to guild", err)
	}
	if err := c.Validate(req); err != nil {
		return response.FromValidateError(c, err)
	}
	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	if err := h.service.PublishToGuild(c.Request().Context(), postID, userID, req.GuildID); err != nil {
		return h.respondError(c, "Failed to publish post to guild", err)
	}
	return response.Success(c, "Successfully published post to guild", nil)
}

// WithdrawFromGuild serves DELETE /posts/me/:id/guild.
func (h *PostGuildHandler) WithdrawFromGuild(c *echo.Context) error {
	postID := c.Param("id")
	if !validator.IsValidUUID(postID) {
		return response.BadRequest(c, "Invalid post ID", nil)
	}
	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	if err := h.service.WithdrawFromGuild(c.Request().Context(), postID, userID); err != nil {
		return h.respondError(c, "Failed to withdraw post from guild", err)
	}
	return response.Success(c, "Successfully withdrew post from guild", nil)
}

// RemoveFromGuild serves DELETE /guilds/:slug/posts/:id.
func (h *PostGuildHandler) RemoveFromGuild(c *echo.Context) error {
	postID := c.Param("id")
	if !validator.IsValidUUID(postID) {
		return response.BadRequest(c, "Invalid post ID", nil)
	}
	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	if err := h.service.RemoveFromGuild(c.Request().Context(), c.Param("slug"), postID, userID); err != nil {
		return h.respondError(c, "Failed to remove post from guild", err)
	}
	return response.Success(c, "Successfully removed post from guild", nil)
}
