-- +goose Up
-- Allow right issue (HMETD) events in the corporate actions calendar.
ALTER TABLE corporate_actions
    DROP CONSTRAINT IF EXISTS chk_corporate_actions_type,
    ADD CONSTRAINT chk_corporate_actions_type CHECK (type IN ('dividend', 'rups', 'right_issue'));

-- +goose Down
-- Right issues are re-synced from IDX, so they can be removed here.
DELETE FROM corporate_actions WHERE type = 'right_issue';
ALTER TABLE corporate_actions
    DROP CONSTRAINT IF EXISTS chk_corporate_actions_type,
    ADD CONSTRAINT chk_corporate_actions_type CHECK (type IN ('dividend', 'rups'));
