-- +goose Up
-- Comment moderation (PIL-38): a comment is visible, hidden or spam. Public
-- comment listings only return status = 'visible'. moderated_by survives the
-- moderator's account being hard-deleted (SET NULL).
ALTER TABLE post_comments
    ADD COLUMN IF NOT EXISTS status VARCHAR(16) NOT NULL DEFAULT 'visible',
    ADD COLUMN IF NOT EXISTS moderated_at TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS moderated_by UUID NULL REFERENCES users (id) ON DELETE SET NULL;

ALTER TABLE post_comments
    ADD CONSTRAINT post_comments_status_check CHECK (status IN ('visible', 'hidden', 'spam'));

CREATE INDEX IF NOT EXISTS idx_post_comments_post_status_created
    ON post_comments (post_id, status, created_at DESC)
    WHERE deleted_at IS NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_post_comments_post_status_created;
ALTER TABLE post_comments DROP CONSTRAINT IF EXISTS post_comments_status_check;
-- Dropping moderated_by also drops its foreign key.
ALTER TABLE post_comments
    DROP COLUMN IF EXISTS moderated_by,
    DROP COLUMN IF EXISTS moderated_at,
    DROP COLUMN IF EXISTS status;
