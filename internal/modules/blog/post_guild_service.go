package blog

import "context"

// PostGuildService covers publishing under a guild's name, apart from choosing
// the guild at creation time, which PostService does.
type PostGuildService interface {
	ListGuildPosts(ctx context.Context, guildSlug string, limit, offset int) ([]*PostResponse, int64, error)
	// PublishToGuild puts the author's own post under a guild.
	PublishToGuild(ctx context.Context, postID, userID, guildID string) error
	// WithdrawFromGuild makes the author's own post personal again. It needs no
	// guild permission: authors can always take their writing back.
	WithdrawFromGuild(ctx context.Context, postID, userID string) error
	// RemoveFromGuild lets a guild's managers take a post off the guild. The
	// post itself stays with its author.
	RemoveFromGuild(ctx context.Context, guildSlug, postID, userID string) error
}

type postGuildService struct {
	repo   PostGuildRepository
	guilds GuildAccess
}

// NewPostGuildService builds a PostGuildService.
func NewPostGuildService(repo PostGuildRepository, guilds GuildAccess) PostGuildService {
	return &postGuildService{repo: repo, guilds: guilds}
}

func (s *postGuildService) ListGuildPosts(ctx context.Context, guildSlug string, limit, offset int) ([]*PostResponse, int64, error) {
	access, err := s.guilds.BySlug(ctx, guildSlug, "")
	if err != nil {
		return nil, 0, err
	}
	if !access.IsPublic {
		return nil, 0, ErrGuildNotFound
	}

	posts, total, err := s.repo.ListPublicByGuild(ctx, access.GuildID, limit, offset)
	if err != nil {
		return nil, 0, err
	}

	out := make([]*PostResponse, 0, len(posts))
	for _, post := range posts {
		out = append(out, PostToResponse(post))
	}
	return out, total, nil
}

func (s *postGuildService) PublishToGuild(ctx context.Context, postID, userID, guildID string) error {
	if err := ensureCanPublish(ctx, s.guilds, guildID, userID); err != nil {
		return err
	}
	return s.repo.SetGuild(ctx, postID, userID, &guildID)
}

func (s *postGuildService) WithdrawFromGuild(ctx context.Context, postID, userID string) error {
	return s.repo.SetGuild(ctx, postID, userID, nil)
}

func (s *postGuildService) RemoveFromGuild(ctx context.Context, guildSlug, postID, userID string) error {
	access, err := s.guilds.BySlug(ctx, guildSlug, userID)
	if err != nil {
		return err
	}
	if !access.IsVisible() {
		return ErrGuildNotFound
	}
	if !access.CanManagePosts {
		return ErrGuildManageForbidden
	}
	return s.repo.RemoveFromGuild(ctx, postID, access.GuildID)
}
