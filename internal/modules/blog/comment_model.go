package blog

import (
	"echobackend/internal/core/userref"
	"time"

	"gorm.io/gorm"
)

type PostComment struct {
	ID              string         `gorm:"type:uuid;primaryKey;default:uuidv7()" json:"id"`
	CreatedAt       *time.Time     `json:"created_at"`
	UpdatedAt       *time.Time     `json:"updated_at"`
	DeletedAt       gorm.DeletedAt `json:"-" gorm:"index"`
	Text            string         `json:"text" gorm:"type:text;not null"`
	PostID          string         `json:"post_id" gorm:"type:uuid;not null"`
	ParentCommentID *string        `json:"parent_comment_id" gorm:"type:uuid;index"`
	CreatedBy       string         `json:"created_by" gorm:"type:uuid;not null"`
	// Status is visible, hidden or spam (CHECK post_comments_status_check).
	// Public listings only return CommentStatusVisible.
	Status      string     `json:"status" gorm:"type:varchar(16);not null;default:visible"`
	ModeratedAt *time.Time `json:"moderated_at,omitempty"`
	ModeratedBy *string    `json:"moderated_by,omitempty" gorm:"type:uuid"`

	User          *userref.Ref `gorm:"foreignKey:CreatedBy" json:"user,omitempty"`
	Post          *Post        `gorm:"foreignKey:PostID" json:"post,omitempty"`
	ParentComment *PostComment `gorm:"foreignKey:ParentCommentID" json:"parent_comment,omitempty"`
}

// Comment moderation statuses, matching post_comments_status_check.
const (
	CommentStatusVisible = "visible"
	CommentStatusHidden  = "hidden"
	CommentStatusSpam    = "spam"
)

// CommentFilterReported is the extra status value of the owner listing: any
// status, with at least one pending report.
const CommentFilterReported = "reported"

func (PostComment) TableName() string {
	return "post_comments"
}

// Comment is an alias for PostComment to ensure naming consistency across layers.
type Comment = PostComment
