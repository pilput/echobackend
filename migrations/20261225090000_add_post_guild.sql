-- +goose Up
-- A post may be published under a guild. created_by stays the author; guild_id
-- is NULL for a personal post. Deleting a guild turns its posts back into
-- personal ones instead of deleting what people wrote.
ALTER TABLE posts ADD COLUMN IF NOT EXISTS guild_id UUID;

ALTER TABLE posts
    ADD CONSTRAINT fk_posts_guild_id
    FOREIGN KEY (guild_id) REFERENCES guilds(id) ON DELETE SET NULL;

-- Guild page listing, newest first. Also serves the ON DELETE SET NULL lookup.
CREATE INDEX IF NOT EXISTS idx_posts_guild_created
    ON posts(guild_id, created_at DESC)
    WHERE guild_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_posts_guild_created;
ALTER TABLE posts DROP CONSTRAINT IF EXISTS fk_posts_guild_id;
ALTER TABLE posts DROP COLUMN IF EXISTS guild_id;
