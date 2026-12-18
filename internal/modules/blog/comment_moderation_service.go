package blog

import (
	"context"
	"strings"
)

// ownsCommentedPost reports whether userID wrote the post the comment is on.
func ownsCommentedPost(comment *PostComment, userID string) bool {
	return comment.Post != nil && comment.Post.CreatedBy != nil && *comment.Post.CreatedBy == userID
}

// requireModerator checks that the live comment of postID exists and that
// userID may moderate it: the post's owner or a super admin. The comment's own
// author may not.
func (s *commentService) requireModerator(ctx context.Context, postID, id, userID string, isAdmin bool) error {
	comment, err := s.commentRepo.GetCommentByPostAndID(ctx, postID, id)
	if err != nil {
		return err
	}
	if !isAdmin && !ownsCommentedPost(comment, userID) {
		return ErrCommentNotOwned
	}
	return nil
}

func (s *commentService) SetCommentStatus(ctx context.Context, postID, id, status, userID string, isAdmin bool) (*ManagedCommentResponse, error) {
	if err := s.requireModerator(ctx, postID, id, userID, isAdmin); err != nil {
		return nil, err
	}
	if err := s.commentRepo.SetCommentStatus(ctx, id, status, userID); err != nil {
		return nil, err
	}

	updated, err := s.commentRepo.GetCommentByPostAndID(ctx, postID, id)
	if err != nil {
		return nil, err
	}
	summaries, err := s.commentRepo.PendingReportSummaries(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	return commentToManagedResponse(updated, summaries[id]), nil
}

func (q MyPostCommentsQuery) filter() OwnerCommentFilter {
	f := OwnerCommentFilter{PostID: q.PostID, Status: q.Status, Search: strings.TrimSpace(q.Search)}
	if f.Status == "all" {
		f.Status = ""
	}
	return f
}

func (s *commentService) ListCommentsOnMyPosts(ctx context.Context, ownerID string, q MyPostCommentsQuery, limit, offset int) ([]*ManagedCommentResponse, int64, error) {
	comments, total, err := s.commentRepo.ListByPostOwner(ctx, ownerID, q.filter(), limit, offset)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]string, len(comments))
	for i, comment := range comments {
		ids[i] = comment.ID
	}
	summaries, err := s.commentRepo.PendingReportSummaries(ctx, ids)
	if err != nil {
		return nil, 0, err
	}

	out := make([]*ManagedCommentResponse, len(comments))
	for i, comment := range comments {
		out[i] = commentToManagedResponse(comment, summaries[comment.ID])
	}
	return out, total, nil
}

func (s *commentService) CountCommentsOnMyPosts(ctx context.Context, ownerID string, q MyPostCommentsQuery) (*CommentStatusCounts, error) {
	return s.commentRepo.CountByPostOwner(ctx, ownerID, q.filter())
}

func (s *commentService) ReportComment(ctx context.Context, postID, id, reporterID string, req CreateCommentReportRequest) error {
	post, err := s.postRepo.GetPostByID(ctx, postID)
	if err != nil {
		return err
	}
	if err := ensurePostInteractable(post); err != nil {
		return err
	}

	comment, err := s.commentRepo.GetCommentByPostAndID(ctx, postID, id)
	if err != nil {
		return err
	}
	if comment.Status != CommentStatusVisible {
		return ErrCommentNotFound
	}
	if comment.CreatedBy == reporterID {
		return ErrCannotReportOwnComment
	}

	// Blank details carry no information; store them as NULL.
	details := req.Details
	if details != nil && strings.TrimSpace(*details) == "" {
		details = nil
	}
	return s.commentRepo.CreateReport(ctx, &CommentReport{
		CommentID:  id,
		ReporterID: &reporterID,
		Reason:     req.Reason,
		Details:    details,
		Status:     CommentReportStatusPending,
	})
}

func (s *commentService) ListCommentReports(ctx context.Context, postID, id, userID string, isAdmin bool) ([]*CommentReportResponse, error) {
	if err := s.requireModerator(ctx, postID, id, userID, isAdmin); err != nil {
		return nil, err
	}
	reports, err := s.commentRepo.ListReports(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]*CommentReportResponse, len(reports))
	for i, report := range reports {
		out[i] = commentReportToResponse(report)
	}
	return out, nil
}

func (s *commentService) ResolveCommentReports(ctx context.Context, postID, id, status, userID string, isAdmin bool) (*ResolvedCommentReports, error) {
	if err := s.requireModerator(ctx, postID, id, userID, isAdmin); err != nil {
		return nil, err
	}
	resolved, err := s.commentRepo.ResolveReports(ctx, id, status, userID)
	if err != nil {
		return nil, err
	}
	if resolved == 0 {
		return nil, ErrCommentNoPendingReports
	}
	return &ResolvedCommentReports{CommentID: id, Status: status, Resolved: resolved}, nil
}
