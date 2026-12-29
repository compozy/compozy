CREATE TABLE tool_approval_pending (
	approval_id TEXT NOT NULL PRIMARY KEY CHECK (approval_id LIKE 'apr_%'),
	profile_id TEXT NOT NULL REFERENCES profiles(id),
	workspace_id TEXT ,
	invocation_id TEXT NOT NULL UNIQUE CHECK (trim(invocation_id) <> ''),
	target_kind TEXT NOT NULL CHECK (target_kind IN ('tool', 'client_op', 'navigate', 'view', 'provider_action')),
	tool_id TEXT,
	target_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(target_json)),
	command_id TEXT,
	args_json TEXT NOT NULL CHECK (json_valid(args_json)),
	approval_status TEXT NOT NULL CHECK (
		approval_status IN ('pending', 'approved', 'denied', 'timeout', 'canceled')
	),
	execution_status TEXT CHECK (
		execution_status IS NULL OR execution_status IN ('dispatching', 'completed', 'failed', 'uncertain')
	),
	result_json TEXT CHECK (result_json IS NULL OR json_valid(result_json)),
	error_json TEXT CHECK (error_json IS NULL OR json_valid(error_json)),
	requested_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL CHECK (expires_at > requested_at),
	resolved_at INTEGER,
	executed_at INTEGER,
	resume_fence INTEGER NOT NULL DEFAULT 0 CHECK (resume_fence IN (0, 1)),
	session_id TEXT,
	instance_id TEXT REFERENCES agent_instances(id) ON DELETE CASCADE,
	origin TEXT NOT NULL DEFAULT 'palette' CHECK (origin IN ('palette', 'component', 'hosted_tool', 'provider_request')),
	executor_key TEXT NOT NULL DEFAULT '',
	request_digest TEXT NOT NULL DEFAULT '',
	input_digest TEXT NOT NULL DEFAULT '',
	original_args_json TEXT CHECK (original_args_json IS NULL OR json_valid(original_args_json)),
	editable_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(editable_json) AND json_type(editable_json) = 'array'),
	decided_by TEXT NOT NULL DEFAULT '',
	decision_note TEXT NOT NULL DEFAULT '',
	dispatch_started_at INTEGER,
	grant_state TEXT CHECK (grant_state IN ('waiting', 'ready', 'used', 'expired')),
	grant_expires_at INTEGER,
	wake_state TEXT NOT NULL DEFAULT 'none' CHECK (wake_state IN ('none', 'due', 'queued', 'done')),
	wake_session_id TEXT,
	CHECK (
		(origin IN ('palette', 'component') AND session_id IS NULL AND instance_id IS NULL)
		OR (origin IN ('hosted_tool', 'provider_request')
			AND trim(coalesce(session_id, '')) <> '' AND trim(coalesce(instance_id, '')) <> '')
	),
	CHECK ((origin = 'provider_request') = (target_kind = 'provider_action')),
	CHECK (origin <> 'provider_request' OR execution_status IS NULL),
	CHECK ((target_kind = 'tool' AND trim(coalesce(tool_id, '')) <> '') OR target_kind <> 'tool'),
	CHECK ((approval_status = 'pending' AND resolved_at IS NULL) OR (approval_status <> 'pending' AND resolved_at IS NOT NULL)),
	CHECK ((execution_status IS NULL AND executed_at IS NULL) OR execution_status IS NOT NULL)
);

CREATE INDEX idx_tool_approval_pending_workspace_status
	ON tool_approval_pending (workspace_id, approval_status, expires_at, approval_id);

CREATE INDEX idx_tool_approval_pending_recovery
	ON tool_approval_pending (approval_status, execution_status, resume_fence, expires_at);

CREATE UNIQUE INDEX idx_tool_approval_pending_request
	ON tool_approval_pending (session_id, origin, executor_key, request_digest)
	WHERE approval_status = 'pending' AND origin IN ('hosted_tool', 'provider_request');
