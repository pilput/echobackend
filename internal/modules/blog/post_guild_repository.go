package blog

import (
	"context"
	"fmt"

	"gorm.io/gorm"
)

// PostGuildRepository reads and writes the link between posts and guilds.
type PostGuildRepository interface {
	// ListPublicByGuild returns the guild's publicly visible posts, newest first.
	ListPublicByGuild(ctx context.Context, guildID string, limit, offset int) ([]*Post, int64, error)
	// SetGuild attaches the owner's post to a guild, or detaches it when
	// guildID is nil.
	SetGuild(ctx context.Context, postID, ownerID string, guildID *string) error
	// RemoveFromGuild detaches a post that belongs to guildID, whoever wrote it.
	RemoveFromGuild(ctx context.Context, postID, guildID string) error
}

type postGuildRepository struct {
	db *gorm.DB
}

// NewPostGuildRepository builds a PostGuildRepository.
func NewPostGuildRepository(db *gorm.DB) PostGuildRepository {
	return &postGuildRepository{db: db}
}

func (r *postGuildRepository) ListPublicByGuild(ctx context.Context, guildID string, limit, offset int) ([]*Post, int64, error) {
	published := func() *gorm.DB {
		return activePostUserJoin(r.db.WithContext(ctx).Model(&Post{})).
			Where("posts.guild_id = ? AND posts.published = ? AND posts.hidden_at IS NULL", guildID, true)
	}

	var total int64
	if err := published().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to count guild posts: %w", err)
	}

	var posts []*Post
	err := published().
		Scopes(preloadPost).
		Order("posts.created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&posts).Error
	if err != nil {
		return nil, 0, fmt.Errorf("failed to get guild posts: %w", err)
	}
	return posts, total, nil
}

func (r *postGuildRepository) SetGuild(ctx context.Context, postID, ownerID string, guildID *string) error {
	return r.updateGuild(ctx, guildID, "id = ? AND created_by = ?", postID, ownerID)
}

func (r *postGuildRepository) RemoveFromGuild(ctx context.Context, postID, guildID string) error {
	return r.updateGuild(ctx, nil, "id = ? AND guild_id = ?", postID, guildID)
}

// updateGuild writes guild_id on the post matched by the condition, which also
// carries the authorization scope, so check and write are one statement.
func (r *postGuildRepository) updateGuild(ctx context.Context, guildID *string, condition string, args ...any) error {
	result := r.db.WithContext(ctx).Model(&Post{}).
		Where(condition, args...).
		Updates(map[string]any{"guild_id": guildID})
	if result.Error != nil {
		return fmt.Errorf("failed to update post guild: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrPostNotFound
	}
	return nil
}
