-- +goose Up
-- ============================================
-- Comment reports (PIL-38): a user's report of a comment, modelled on
-- post_reports. Reports die with their comment (CASCADE); reporter_id and
-- reviewed_by survive the user's deletion as NULL so the report is kept.
-- ============================================
CREATE TABLE IF NOT EXISTS comment_reports (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    comment_id UUID NOT NULL,
    reporter_id UUID,
    reason VARCHAR(32) NOT NULL,
    details TEXT,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at TIMESTAMPTZ,
    reviewed_by UUID,
    CONSTRAINT chk_comment_reports_reason CHECK (reason IN ('spam', 'harassment', 'hate', 'nsfw', 'misinformation', 'other')),
    CONSTRAINT chk_comment_reports_status CHECK (status IN ('pending', 'reviewed', 'dismissed')),
    CONSTRAINT chk_comment_reports_details_length CHECK (details IS NULL OR char_length(details) <= 1000),
    -- One report per user per comment. A NULL reporter (deleted user) never
    -- conflicts, so their old reports are kept.
    CONSTRAINT uq_comment_reports_comment_reporter UNIQUE (comment_id, reporter_id)
);

-- "Reports of this comment" by status (also serves the CASCADE lookup).
CREATE INDEX IF NOT EXISTS idx_comment_reports_comment_status
    ON comment_reports(comment_id, status);
-- SET NULL lookup when a reporter is deleted.
CREATE INDEX IF NOT EXISTS idx_comment_reports_reporter_id
    ON comment_reports(reporter_id);

ALTER TABLE comment_reports
    ADD CONSTRAINT fk_comment_reports_comment_id
    FOREIGN KEY (comment_id) REFERENCES post_comments(id) ON DELETE CASCADE;
ALTER TABLE comment_reports
    ADD CONSTRAINT fk_comment_reports_reporter_id
    FOREIGN KEY (reporter_id) REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE comment_reports
    ADD CONSTRAINT fk_comment_reports_reviewed_by
    FOREIGN KEY (reviewed_by) REFERENCES users(id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE comment_reports DROP CONSTRAINT IF EXISTS fk_comment_reports_reviewed_by;
ALTER TABLE comment_reports DROP CONSTRAINT IF EXISTS fk_comment_reports_reporter_id;
ALTER TABLE comment_reports DROP CONSTRAINT IF EXISTS fk_comment_reports_comment_id;
DROP TABLE IF EXISTS comment_reports;
