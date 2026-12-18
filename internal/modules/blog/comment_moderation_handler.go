package blog

import (
	"echobackend/internal/middleware"
	"echobackend/pkg/response"
	"echobackend/pkg/validator"

	"github.com/labstack/echo/v5"
)

// commentAction wraps the /:id/comments/:comment_id moderation handlers: it
// validates both path IDs and the caller before running next.
func commentAction(next func(c *echo.Context, postID, commentID, userID string) error) echo.HandlerFunc {
	return func(c *echo.Context) error {
		postID := c.Param("id")
		if !validator.IsValidUUID(postID) {
			return response.BadRequest(c, "Invalid post ID", nil)
		}
		commentID := c.Param("comment_id")
		if !validator.IsValidUUID(commentID) {
			return response.BadRequest(c, "Invalid comment ID", nil)
		}
		userID, ok := middleware.UserIDFromContext(c)
		if !ok {
			return response.Unauthorized(c, "User not authenticated")
		}
		return next(c, postID, commentID, userID)
	}
}

func (h *CommentHandler) UpdateCommentStatus(c *echo.Context, postID, commentID, userID string) error {
	var req UpdateCommentStatusRequest
	if err := c.Bind(&req); err != nil {
		return response.BadRequest(c, "Invalid request payload", err)
	}
	if err := c.Validate(req); err != nil {
		return response.FromValidateError(c, err)
	}

	ctx := c.Request().Context()
	comment, err := h.commentService.SetCommentStatus(ctx, postID, commentID, req.Status, userID, isSuperAdmin(ctx, h.admins, userID))
	if err != nil {
		return respondError(c, "Failed to update comment status", err)
	}
	return response.Success(c, "Comment status updated successfully", comment)
}

func myPostCommentsQuery(c *echo.Context) MyPostCommentsQuery {
	return MyPostCommentsQuery{
		PostID: c.QueryParam("post_id"),
		Status: c.QueryParam("status"),
		Search: c.QueryParam("search"),
	}
}

// GetCommentsOnMyPosts lists the comments on the caller's posts, in every
// status unless filtered.
func (h *CommentHandler) GetCommentsOnMyPosts(c *echo.Context) error {
	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}
	query := myPostCommentsQuery(c)
	if err := c.Validate(query); err != nil {
		return response.FromValidateError(c, err)
	}

	limit, offset := response.ParsePaginationParams(c, 20)
	comments, total, err := h.commentService.ListCommentsOnMyPosts(c.Request().Context(), userID, query, limit, offset)
	if err != nil {
		return respondError(c, "Comments fetched failed", err)
	}
	meta := response.CalculatePaginationMeta(total, offset, limit)
	return response.SuccessWithMeta(c, "Comments fetched successfully", comments, meta)
}

// GetCommentCountsOnMyPosts counts the same comments per status. It takes the
// listing's post_id and search filters.
func (h *CommentHandler) GetCommentCountsOnMyPosts(c *echo.Context) error {
	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}
	query := myPostCommentsQuery(c)
	if err := c.Validate(query); err != nil {
		return response.FromValidateError(c, err)
	}

	counts, err := h.commentService.CountCommentsOnMyPosts(c.Request().Context(), userID, query)
	if err != nil {
		return respondError(c, "Comment counts fetched failed", err)
	}
	return response.Success(c, "Comment counts fetched successfully", counts)
}

func (h *CommentHandler) ReportComment(c *echo.Context, postID, commentID, userID string) error {
	var req CreateCommentReportRequest
	if err := c.Bind(&req); err != nil {
		return response.BadRequest(c, "Invalid request payload", err)
	}
	if err := c.Validate(req); err != nil {
		return response.FromValidateError(c, err)
	}

	if err := h.commentService.ReportComment(c.Request().Context(), postID, commentID, userID, req); err != nil {
		return respondError(c, "Failed to report comment", err)
	}
	// A repeat report also answers 201, so the response never reveals whether
	// the comment was already reported.
	return response.Created(c, "Report submitted", nil)
}

func (h *CommentHandler) ListCommentReports(c *echo.Context, postID, commentID, userID string) error {
	ctx := c.Request().Context()
	reports, err := h.commentService.ListCommentReports(ctx, postID, commentID, userID, isSuperAdmin(ctx, h.admins, userID))
	if err != nil {
		return respondError(c, "Failed to fetch comment reports", err)
	}
	return response.Success(c, "Comment reports fetched successfully", reports)
}

func (h *CommentHandler) ResolveCommentReports(c *echo.Context, postID, commentID, userID string) error {
	var req ResolveCommentReportsRequest
	if err := c.Bind(&req); err != nil {
		return response.BadRequest(c, "Invalid request payload", err)
	}
	if err := c.Validate(req); err != nil {
		return response.FromValidateError(c, err)
	}

	ctx := c.Request().Context()
	resolved, err := h.commentService.ResolveCommentReports(ctx, postID, commentID, req.Status, userID, isSuperAdmin(ctx, h.admins, userID))
	if err != nil {
		return respondError(c, "Failed to resolve comment reports", err)
	}
	return response.Success(c, "Comment reports resolved successfully", resolved)
}
