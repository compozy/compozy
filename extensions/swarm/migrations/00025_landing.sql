-- +goose Up
ALTER TABLE swarms ADD COLUMN landing_worktree_id TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE swarms DROP COLUMN landing_worktree_id;
