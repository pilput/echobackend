package blog

import (
	"echobackend/internal/core/guildref"
	"echobackend/internal/core/userref"

	"gorm.io/gorm"
)

// preloadPost loads every relation PostToResponse renders. Use it for any
// query that returns posts, so no listing drops the author or guild label.
func preloadPost(db *gorm.DB) *gorm.DB {
	return db.Preload("User", userref.PreloadBrief).
		Preload("Tags").
		Preload("Guild", guildref.PreloadBrief)
}

// preloadBookmarkedPost is preloadPost for the post nested in a bookmark; the
// bookmark responses carry no tags.
func preloadBookmarkedPost(db *gorm.DB) *gorm.DB {
	return db.Preload("Post").
		Preload("Post.User", userref.PreloadBrief).
		Preload("Post.Guild", guildref.PreloadBrief)
}

// activePostUserJoin restricts a posts query to authors that are not deleted.
func activePostUserJoin(db *gorm.DB) *gorm.DB {
	return db.Joins("JOIN users ON users.id = posts.created_by AND users.deleted_at IS NULL")
}
