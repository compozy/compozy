-- +goose Up
-- add table "autonomy_events"
CREATE TABLE autonomy_events (
	id TEXT NOT NULL PRIMARY KEY,
	workspace_id TEXT NOT NULL,
	profile_id TEXT,
	task_set TEXT,
	task_id TEXT,
	kind TEXT NOT NULL,
	at INTEGER NOT NULL,
	run_id TEXT,
	"commit" TEXT,
	reason TEXT,
	CHECK (kind IN ('delivery', 'rework', 'blocked', 'first_evidence')),
	CHECK (reason IS NULL OR reason IN ('gate_rejected', 'review_rework', 'invalid_output'))
);
CREATE UNIQUE INDEX idx_autonomy_events_dedupe
	ON autonomy_events (workspace_id, ifnull(task_set, ''), ifnull(task_id, ''), kind, ifnull(run_id, ''), ifnull("commit", ''));
CREATE INDEX idx_autonomy_events_scope_at
	ON autonomy_events (workspace_id, profile_id, at, id);

-- +goose Down
DROP TABLE autonomy_events;
