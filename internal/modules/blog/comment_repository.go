package blog

import (
	"context"
	"echobackend/internal/core/userref"
	"errors"

	"gorm.io/gorm"
)

type CommentRepository interface {
	CreateComment(ctx context.Context, comment *PostComment) error
	GetCommentsByPostID(ctx context.Context, postID string) ([]*PostComment, error)
	GetCommentByID(ctx context.Context, id string) (*PostComment, error)
	GetCommentByPostAndID(ctx context.Context, postID string, id string) (*PostComment, error)
	UpdateComment(ctx context.Context, comment *PostComment) error
	// DeleteComment soft-deletes the comment and marks its pending reports
	// reviewed by actorID.
	DeleteComment(ctx context.Context, id, actorID string) error
	// SetCommentStatus moderates a live comment. Hiding it or marking it spam
	// also marks its pending reports reviewed; restoring leaves them pending.
	SetCommentStatus(ctx context.Context, id, status, moderatorID string) error
	// ListByPostOwner pages the live comments on every post of ownerID, newest
	// first, with User and Post loaded.
	ListByPostOwner(ctx context.Context, ownerID string, filter OwnerCommentFilter, limit, offset int) ([]*PostComment, int64, error)
	// CountByPostOwner counts the same comments per status; filter.Status is
	// ignored.
	CountByPostOwner(ctx context.Context, ownerID string, filter OwnerCommentFilter) (*CommentStatusCounts, error)

	// CreateReport stores a report. A repeat report by the same user is
	// silently ignored.
	CreateReport(ctx context.Context, report *CommentReport) error
	// ListReports returns up to maxListedCommentReports reports of a comment,
	// pending ones first, then newest.
	ListReports(ctx context.Context, commentID string) ([]*CommentReport, error)
	// ResolveReports moves every pending report of a comment to status and
	// returns how many changed.
	ResolveReports(ctx context.Context, commentID, status, reviewerID string) (int64, error)
	// PendingReportSummaries summarizes the pending reports per comment;
	// comments without any are absent.
	PendingReportSummaries(ctx context.Context, commentIDs []string) (map[string]CommentReportSummary, error)
}

type commentRepository struct {
	db *gorm.DB
}

func NewCommentRepository(db *gorm.DB) CommentRepository {
	return &commentRepository{
		db: db,
	}
}

func (r *commentRepository) CreateComment(ctx context.Context, comment *PostComment) error {
	return r.db.WithContext(ctx).Create(comment).Error
}

func (r *commentRepository) GetCommentsByPostID(ctx context.Context, postID string) ([]*PostComment, error) {
	var comments []*PostComment

	// Get all comments with user information
	if err := r.db.WithContext(ctx).
		Preload("User", userref.PreloadBrief).
		Where("post_id = ? AND status = ?", postID, CommentStatusVisible).
		Order("created_at DESC").
		Find(&comments).Error; err != nil {
		return nil, err
	}

	return comments, nil
}

func (r *commentRepository) GetCommentByID(ctx context.Context, id string) (*PostComment, error) {
	var comment PostComment
	if err := r.db.WithContext(ctx).
		Preload("User", userref.PreloadBrief).
		Where("id = ?", id).
		First(&comment).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCommentNotFound
		}
		return nil, err
	}
	return &comment, nil
}

// GetCommentByPostAndID loads a comment only when it belongs to postID, so a
// comment cannot be reached through another post's URL. Post carries only the
// preloadPostSummary columns.
func (r *commentRepository) GetCommentByPostAndID(ctx context.Context, postID string, id string) (*PostComment, error) {
	var comment PostComment
	if err := r.db.WithContext(ctx).
		Preload("User", userref.PreloadBrief).
		Preload("Post", preloadPostSummary).
		Where("id = ? AND post_id = ?", id, postID).
		First(&comment).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCommentNotFound
		}
		return nil, err
	}
	return &comment, nil
}

func (r *commentRepository) UpdateComment(ctx context.Context, comment *PostComment) error {
	// Only the text: saving the whole row would undo a status change made
	// since it was read.
	return r.db.WithContext(ctx).Model(&PostComment{}).
		Where("id = ?", comment.ID).
		Update("text", comment.Text).Error
}

func (r *commentRepository) DeleteComment(ctx context.Context, id, actorID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ?", id).Delete(&PostComment{}).Error; err != nil {
			return err
		}
		_, err := resolvePendingReports(tx, id, CommentReportStatusReviewed, actorID)
		return err
	})
}
