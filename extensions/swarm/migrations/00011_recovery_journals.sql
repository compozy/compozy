-- +goose Up
ALTER TABLE swarms ADD COLUMN usage_finalized INTEGER NOT NULL DEFAULT 0;
ALTER TABLE swarms ADD COLUMN usage_sampled_at TEXT;
CREATE INDEX swarms_usage_backfill ON swarms(usage_sampled_at, id)
    WHERE state = 'finished' AND usage_finalized = 0;
CREATE TABLE orphan_checkout_cleanup (
    session_id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    worktree_id TEXT NOT NULL,
    landing_session_id TEXT NOT NULL,
    disposition TEXT NOT NULL DEFAULT ''
);
CREATE INDEX captures_asset_ref ON captures(asset_id);
CREATE INDEX captures_thumbnail_ref ON captures(thumb_asset_id);

-- +goose Down
DROP INDEX captures_thumbnail_ref;
DROP INDEX captures_asset_ref;
DROP TABLE orphan_checkout_cleanup;
DROP INDEX swarms_usage_backfill;
ALTER TABLE swarms DROP COLUMN usage_sampled_at;
ALTER TABLE swarms DROP COLUMN usage_finalized;
