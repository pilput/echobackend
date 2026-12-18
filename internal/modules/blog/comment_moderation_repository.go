package blog

import (
	"context"
	"fmt"
	"time"

	"echobackend/internal/core/userref"
	"echobackend/internal/platform/database"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// maxListedCommentReports caps the reports returned for one comment.
const maxListedCommentReports = 100

// OwnerCommentFilter narrows the comments on an author's posts; empty fields
// do not filter.
type OwnerCommentFilter struct {
	PostID string
	// Status is a comment status or CommentFilterReported.
	Status string
	// Search is a case-insensitive substring of the comment text.
	Search string
}

// preloadPostSummary limits a post preload to what moderation needs: the
// owner and the CommentPostSummary columns.
func preloadPostSummary(db *gorm.DB) *gorm.DB {
	return db.Select("id", "title", "slug", "created_by")
}

// resolvePendingReports moves every pending report of a comment to status.
func resolvePendingReports(db *gorm.DB, commentID, status, reviewerID string) (int64, error) {
	res := db.Model(&CommentReport{}).
		Where("comment_id = ? AND status = ?", commentID, CommentReportStatusPending).
		Updates(map[string]any{
			"status":      status,
			"reviewed_at": time.Now(),
			"reviewed_by": reviewerID,
		})
	if res.Error != nil {
		return 0, fmt.Errorf("failed to resolve comment reports: %w", res.Error)
	}
	return res.RowsAffected, nil
}

func (r *commentRepository) SetCommentStatus(ctx context.Context, id, status, moderatorID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&PostComment{}).
			Where("id = ?", id).
			Updates(map[string]any{
				"status":       status,
				"moderated_at": time.Now(),
				"moderated_by": moderatorID,
			})
		if res.Error != nil {
			return fmt.Errorf("failed to update comment status: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrCommentNotFound
		}
		if status == CommentStatusVisible {
			return nil
		}
		_, err := resolvePendingReports(tx, id, CommentReportStatusReviewed, moderatorID)
		return err
	})
}

// ownerComments selects the live comments on ownerID's posts.
func (r *commentRepository) ownerComments(ctx context.Context, ownerID string, filter OwnerCommentFilter) *gorm.DB {
	q := r.db.WithContext(ctx).Model(&PostComment{}).
		Joins("JOIN posts ON posts.id = post_comments.post_id").
		Where("posts.created_by = ?", ownerID)
	if filter.PostID != "" {
		q = q.Where("post_comments.post_id = ?", filter.PostID)
	}
	switch filter.Status {
	case "":
	case CommentFilterReported:
		q = q.Where("EXISTS (SELECT 1 FROM comment_reports WHERE comment_reports.comment_id = post_comments.id AND comment_reports.status = ?)",
			CommentReportStatusPending)
	default:
		q = q.Where("post_comments.status = ?", filter.Status)
	}
	if filter.Search != "" {
		q = q.Where("post_comments.text ILIKE ?", "%"+database.EscapeLike(filter.Search)+"%")
	}
	return q
}

func (r *commentRepository) ListByPostOwner(ctx context.Context, ownerID string, filter OwnerCommentFilter, limit, offset int) ([]*PostComment, int64, error) {
	var total int64
	if err := r.ownerComments(ctx, ownerID, filter).Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to count comments: %w", err)
	}

	var comments []*PostComment
	if err := r.ownerComments(ctx, ownerID, filter).
		Preload("User", userref.PreloadBrief).
		Preload("Post", preloadPostSummary).
		Order("post_comments.created_at DESC, post_comments.id DESC").
		Limit(limit).
		Offset(offset).
		Find(&comments).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to list comments: %w", err)
	}
	return comments, total, nil
}

func (r *commentRepository) CountByPostOwner(ctx context.Context, ownerID string, filter OwnerCommentFilter) (*CommentStatusCounts, error) {
	var rows []struct {
		Status string
		Count  int64
	}
	filter.Status = ""
	if err := r.ownerComments(ctx, ownerID, filter).
		Select("post_comments.status, COUNT(*) AS count").
		Group("post_comments.status").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("failed to count comments by status: %w", err)
	}

	counts := &CommentStatusCounts{}
	for _, row := range rows {
		counts.All += row.Count
		switch row.Status {
		case CommentStatusVisible:
			counts.Visible = row.Count
		case CommentStatusHidden:
			counts.Hidden = row.Count
		case CommentStatusSpam:
			counts.Spam = row.Count
		}
	}

	filter.Status = CommentFilterReported
	if err := r.ownerComments(ctx, ownerID, filter).Count(&counts.Reported).Error; err != nil {
		return nil, fmt.Errorf("failed to count reported comments: %w", err)
	}
	return counts, nil
}

func (r *commentRepository) CreateReport(ctx context.Context, report *CommentReport) error {
	err := r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "comment_id"}, {Name: "reporter_id"}},
			DoNothing: true,
		}).
		Create(report).Error
	if err != nil {
		return fmt.Errorf("failed to create comment report: %w", err)
	}
	return nil
}

func (r *commentRepository) ListReports(ctx context.Context, commentID string) ([]*CommentReport, error) {
	var reports []*CommentReport
	if err := r.db.WithContext(ctx).
		Where("comment_id = ?", commentID).
		Order("(status = 'pending') DESC, created_at DESC").
		Limit(maxListedCommentReports).
		Find(&reports).Error; err != nil {
		return nil, fmt.Errorf("failed to list comment reports: %w", err)
	}
	return reports, nil
}

func (r *commentRepository) ResolveReports(ctx context.Context, commentID, status, reviewerID string) (int64, error) {
	return resolvePendingReports(r.db.WithContext(ctx), commentID, status, reviewerID)
}

func (r *commentRepository) PendingReportSummaries(ctx context.Context, commentIDs []string) (map[string]CommentReportSummary, error) {
	summaries := make(map[string]CommentReportSummary)
	if len(commentIDs) == 0 {
		return summaries, nil
	}
	var rows []struct {
		CommentID string
		Reason    string
		Count     int64
	}
	if err := r.db.WithContext(ctx).Model(&CommentReport{}).
		Select("comment_id, reason, COUNT(*) AS count").
		Where("comment_id IN ? AND status = ?", commentIDs, CommentReportStatusPending).
		Group("comment_id, reason").
		Order("count DESC, reason ASC").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("failed to summarize comment reports: %w", err)
	}
	for _, row := range rows {
		s := summaries[row.CommentID]
		s.Pending += row.Count
		s.Reasons = append(s.Reasons, row.Reason)
		summaries[row.CommentID] = s
	}
	return summaries, nil
}
