package guilds

import (
	"context"
	"errors"
	"slices"

	"echobackend/internal/core/guildref"
)

// AccessService tells other modules what a user may do in a guild. It is the
// only place that turns roles into permissions for them, so a new role or a
// per-guild publishing setting is a change to accessFor alone.
type AccessService struct {
	repo GuildRepository
}

// NewAccessService builds an AccessService on the guild repository.
func NewAccessService(repo GuildRepository) *AccessService {
	return &AccessService{repo: repo}
}

// ByID returns userID's access to the guild; userID may be empty for an
// anonymous viewer. A missing guild yields the zero Access, not an error.
func (s *AccessService) ByID(ctx context.Context, guildID, userID string) (guildref.Access, error) {
	guild, err := s.repo.FindGuildByID(ctx, guildID)
	if err != nil {
		return noAccessIfMissing(err)
	}
	return s.accessOf(ctx, guild, userID)
}

// BySlug is ByID for a guild addressed by its slug.
func (s *AccessService) BySlug(ctx context.Context, guildSlug, userID string) (guildref.Access, error) {
	guild, err := s.repo.FindGuildBySlug(ctx, guildSlug)
	if err != nil {
		return noAccessIfMissing(err)
	}
	return s.accessOf(ctx, guild, userID)
}

func (s *AccessService) accessOf(ctx context.Context, guild *Guild, userID string) (guildref.Access, error) {
	member, err := lookupMembership(ctx, s.repo, guild.ID, userID)
	if err != nil {
		return guildref.Access{}, err
	}
	return accessFor(guild, member), nil
}

func noAccessIfMissing(err error) (guildref.Access, error) {
	if errors.Is(err, ErrGuildNotFound) {
		return guildref.Access{}, nil
	}
	return guildref.Access{}, err
}

// accessFor is the permission policy. member is nil for non-members.
func accessFor(guild *Guild, member *GuildMember) guildref.Access {
	manages := member != nil && isGuildManager(member.Role)
	return guildref.Access{
		GuildID:  guild.ID,
		IsPublic: guild.IsPublic,
		IsMember: member != nil,
		// Anyone can join a public guild, so membership alone must not be
		// enough to speak in its name. Private guilds publish nothing.
		CanPublish:     guild.IsPublic && manages,
		CanManagePosts: manages,
	}
}

// guildManagerRoles are the roles that may administer a guild. The publishable
// guild listing filters on them too, so it cannot drift from accessFor.
var guildManagerRoles = []string{GuildRoleOwner, GuildRoleAdmin}

// isGuildManager reports whether the role may administer the guild.
func isGuildManager(role string) bool {
	return slices.Contains(guildManagerRoles, role)
}
