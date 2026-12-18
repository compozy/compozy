CREATE TABLE dead_entities (
	profile_id   TEXT NOT NULL REFERENCES profiles(id),
	workspace_id TEXT NOT NULL,
	kind         TEXT NOT NULL CHECK (kind IN ('extension', 'mcp_sidecar', 'loop_target')),
	entity_id    TEXT NOT NULL CHECK (trim(entity_id) <> ''),
	reason       TEXT NOT NULL CHECK (trim(reason) <> ''),
	marked_at    TEXT NOT NULL,
	reason_code  TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (profile_id, workspace_id, kind, entity_id)
);
