package blog

import "time"

// UpdateCommentStatusRequest is the body of PATCH
// /posts/:id/comments/:comment_id/status. The list mirrors
// post_comments_status_check.
type UpdateCommentStatusRequest struct {
	Status string `json:"status" validate:"required,oneof=visible hidden spam"`
}

// CreateCommentReportRequest is the body of POST
// /posts/:id/comments/:comment_id/reports. The reason list mirrors
// chk_comment_reports_reason.
type CreateCommentReportRequest struct {
	Reason  string  `json:"reason" validate:"required,oneof=spam harassment hate nsfw misinformation other"`
	Details *string `json:"details" validate:"omitempty,max=1000"`
}

// ResolveCommentReportsRequest is the body of PATCH
// /posts/:id/comments/:comment_id/reports.
type ResolveCommentReportsRequest struct {
	Status string `json:"status" validate:"required,oneof=reviewed dismissed"`
}

// MyPostCommentsQuery holds the filters of GET /posts/me/comments and
// /posts/me/comments/counts.
type MyPostCommentsQuery struct {
	PostID string `validate:"omitempty,uuid"`
	Status string `validate:"omitempty,oneof=all visible hidden spam reported"`
	Search string `validate:"max=200"`
}

// CommentPostSummary is the post a managed comment belongs to.
type CommentPostSummary struct {
	ID    string  `json:"id"`
	Title *string `json:"title"`
	Slug  *string `json:"slug"`
}

// CommentReportSummary describes the pending reports of one comment.
type CommentReportSummary struct {
	Pending int64 `json:"pending"`
	// Reasons are the distinct reasons, most frequent first.
	Reasons []string `json:"reasons"`
}

// ManagedCommentResponse is a comment as its post's owner (or an admin) sees
// it: the public shape plus moderation state, post and pending reports.
type ManagedCommentResponse struct {
	CommentResponse
	Status      string               `json:"status"`
	ModeratedAt *time.Time           `json:"moderated_at"`
	Post        *CommentPostSummary  `json:"post,omitempty"`
	Reports     CommentReportSummary `json:"reports"`
}

func commentToManagedResponse(pc *PostComment, reports CommentReportSummary) *ManagedCommentResponse {
	if reports.Reasons == nil {
		reports.Reasons = []string{}
	}
	resp := &ManagedCommentResponse{
		CommentResponse: *CommentToResponse(pc),
		Status:          pc.Status,
		ModeratedAt:     pc.ModeratedAt,
		Reports:         reports,
	}
	if pc.Post != nil {
		resp.Post = &CommentPostSummary{ID: pc.Post.ID, Title: pc.Post.Title, Slug: pc.Post.Slug}
	}
	return resp
}

// CommentStatusCounts is GET /posts/me/comments/counts. All is the sum of the
// statuses; Reported (a pending report, any status) overlaps them.
type CommentStatusCounts struct {
	All      int64 `json:"all"`
	Visible  int64 `json:"visible"`
	Hidden   int64 `json:"hidden"`
	Spam     int64 `json:"spam"`
	Reported int64 `json:"reported"`
}

// CommentReportResponse is one report as shown to the post owner. It
// deliberately does not disclose the reporter.
type CommentReportResponse struct {
	ID         string     `json:"id"`
	CommentID  string     `json:"comment_id"`
	Reason     string     `json:"reason"`
	Details    *string    `json:"details,omitempty"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	ReviewedAt *time.Time `json:"reviewed_at"`
}

func commentReportToResponse(r *CommentReport) *CommentReportResponse {
	return &CommentReportResponse{
		ID:         r.ID,
		CommentID:  r.CommentID,
		Reason:     r.Reason,
		Details:    r.Details,
		Status:     r.Status,
		CreatedAt:  r.CreatedAt,
		ReviewedAt: r.ReviewedAt,
	}
}

// ResolvedCommentReports is the result of settling a comment's reports.
type ResolvedCommentReports struct {
	CommentID string `json:"comment_id"`
	Status    string `json:"status"`
	// Resolved is how many pending reports changed.
	Resolved int64 `json:"resolved"`
}
