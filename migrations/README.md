# Database Migrations

Managed via [goose](https://github.com/pressly/goose). Env vars configured in `.env`.

## Running Migrations

`GOOSE_TABLE=custom.goose_migrations` stores version history in the `custom` schema. Create that schema once before the first run:

```bash
# External Postgres only (Docker Compose applies scripts/init-db.sql automatically on init):
psql "$DATABASE_URL" -f scripts/init-db.sql
goose up
```

On Windows (PowerShell / Command Prompt):

```powershell
# Ensure GOOSE_* variables are set in .env, then run:
goose up
# Or via make (under Git Bash/WSL):
make migrate-up
```

```bash
# Apply all pending migrations
goose up

# Rollback one migration
goose down

# Check current status
goose status

# Create a new migration
goose create nama_migration sql
```

## Notes

- All `CREATE TABLE` and `ADD COLUMN` statements use `IF NOT EXISTS` / `IF NOT EXISTS` for idempotency
- Foreign key constraints with `ON DELETE CASCADE` ensure data integrity
- Database triggers automatically maintain count fields (view_count, like_count, bookmark_count, followers_count, following_count)
- `followers_count`/`following_count` (20261029120000): `update_user_follow_counts()` also runs `AFTER UPDATE OF deleted_at`, so a soft unfollow decrements and a restore increments; INSERT/DELETE only count live rows. The migration recomputes both columns from live `user_follows` rows (like 011)
- Soft deletes (`deleted_at`) apply to `users`, `post_views`, `post_comments`, `user_follows`, `files` and `chat_conversations` only. `posts` and `post_likes` are hard-deleted as of 014, and their children follow through `ON DELETE CASCADE`
- A query that opts out of GORM's model scope with `.Table(...)` does **not** get the `deleted_at IS NULL` predicate for free — write it by hand
- UUID primary keys use `uuidv7()` by default (PostgreSQL 18+)
- `guild_channels` and `guild_channel_messages` (20260924090000) are hard-deleted: deleting a guild cascades to its channels, and deleting a channel to its messages. Every guild has a `general` channel — the migration backfills it, and new guilds get it in the same transaction as the owner membership
- `post_reports` and `post_moderation_actions` (20260930100000): users report posts (one *pending* report per user per post, enforced by a partial unique index); admins decide through `post_moderation_actions` (hide / unhide / dismiss), one audit row per decision. Reports cascade with their post; audit rows survive it with `post_id`/`post_author_id` set to NULL. Hiding sets `posts.hidden_at` (reversible) instead of deleting: every public post query must filter `posts.hidden_at IS NULL`, and like/comment/bookmark/view/report refuse hidden posts via `ensurePostInteractable`, while owner/admin lookups by ID intentionally do not
- `account_deletion_tokens` (20261109120000): one-time tokens emailed by `POST /api/auth/account/delete-request`; `POST /api/auth/account/delete-confirm` spends one and soft-deletes the user. Only the SHA-256 hash is stored (unique index), tokens live 30 minutes, and `MarkUsed` is a conditional `UPDATE ... WHERE used_at IS NULL` so a link cannot be used twice. Rows cascade with their user
- `post_comments.status` (20261203090000): `visible` (default) / `hidden` / `spam`, enforced by `post_comments_status_check`, plus `moderated_at` and `moderated_by` (`ON DELETE SET NULL`, so the audit trail survives the moderator's account). Public comment listings must filter `status = 'visible'`; the partial index `idx_post_comments_post_status_created` (`post_id, status, created_at DESC WHERE deleted_at IS NULL`) backs that query
- `comment_reports` (20261203120000): a user's report of a comment, modelled on `post_reports` (same `reason` values and `details` limit). `status` is `pending` / `reviewed` / `dismissed`; one report per (`comment_id`, `reporter_id`) via `uq_comment_reports_comment_reporter`. Reports cascade with their comment; `reporter_id` and `reviewed_by` are set to NULL when that user is deleted
- `posts.guild_id` (20261225090000): nullable, `ON DELETE SET NULL`, so deleting a guild turns its posts into personal ones instead of deleting them
