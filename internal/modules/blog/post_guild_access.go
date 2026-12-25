package blog

import (
	"context"

	"echobackend/internal/core/guildref"
)

// GuildAccess answers what a user may do in a guild. The guilds module
// implements it; blog only acts on the answer and never looks at roles.
type GuildAccess interface {
	ByID(ctx context.Context, guildID, userID string) (guildref.Access, error)
	BySlug(ctx context.Context, guildSlug, userID string) (guildref.Access, error)
}

// ensureCanPublish rejects putting content under a guild's name. A missing or
// private guild gets the same answer as a missing permission, so the response
// does not reveal which guild IDs exist.
func ensureCanPublish(ctx context.Context, guilds GuildAccess, guildID, userID string) error {
	access, err := guilds.ByID(ctx, guildID, userID)
	if err != nil {
		return err
	}
	if !access.CanPublish {
		return ErrGuildPublishForbidden
	}
	return nil
}
