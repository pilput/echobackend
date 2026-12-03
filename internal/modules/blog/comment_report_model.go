package blog

import (
	"echobackend/internal/core/userref"
	"time"
)

// Comment report statuses, matching chk_comment_reports_status.
const (
	CommentReportStatusPending   = "pending"
	CommentReportStatusReviewed  = "reviewed"
	CommentReportStatusDismissed = "dismissed"
)

// CommentReport is one user's report of one comment. A user can report a
// comment once (uq_comment_reports_comment_reporter). ReporterID and
// ReviewedBy are nulled when that user is deleted; the report dies with its
// comment. Reason takes the same values as PostReport.Reason.
type CommentReport struct {
	ID         string     `json:"id" gorm:"type:uuid;primaryKey;default:uuidv7()"`
	CommentID  string     `json:"comment_id" gorm:"type:uuid;not null"`
	ReporterID *string    `json:"reporter_id" gorm:"type:uuid"`
	Reason     string     `json:"reason" gorm:"type:varchar(32);not null"`
	Details    *string    `json:"details"`
	Status     string     `json:"status" gorm:"type:varchar(16);not null;default:pending"`
	CreatedAt  time.Time  `json:"created_at"`
	ReviewedAt *time.Time `json:"reviewed_at"`
	ReviewedBy *string    `json:"reviewed_by" gorm:"type:uuid"`

	Reporter *userref.Ref `gorm:"foreignKey:ReporterID" json:"reporter,omitempty"`
	Reviewer *userref.Ref `gorm:"foreignKey:ReviewedBy" json:"reviewer,omitempty"`
}

func (CommentReport) TableName() string {
	return "comment_reports"
}
