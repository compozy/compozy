package builtin

const goalcontrolCompactSchema = `{"type":"object","properties":{"outcome":{"type":"string"},` +
	`"reason_code":{"anyOf":[{"type":"string"},{"type":"null"}]},` +
	`"snapshot":{"anyOf":[{"type":"object",` +
	`"properties":{"goal_session_id":{"type":"string"},"instance_id":{"type":"string"},` +
	`"worktree_id":{"type":"string"},"branch":{"type":"string"},` +
	`"link_state":{"type":"string"},"shared_folder":{"type":"boolean"},` +
	`"run_id":{"type":"string"},"node_id":{"type":"string"},` +
	`"origin_session_id":{"type":"string"},"bound_session_id":{"type":"string"},` +
	`"status":{"type":"string"},"run_status":{"type":"string"},` +
	`"cause":{"anyOf":[{"type":"string"},{"type":"null"}]},` +
	`"turns_used":{"type":"integer"},"turn_limit":{"type":"integer"},` +
	`"live":{"type":"boolean"},"pause_requested":{"type":"boolean"},` +
	`"last_verdict":{"anyOf":[{"type":"object",` +
	`"properties":{"outcome":{"type":"string"},"blocking_issues":{"type":["array",` +
	`"null"],"items":{"type":"object","properties":{"id":{"type":"string"},` +
	`"note":{"type":"string"}},"additionalProperties":false,"required":["id","note"]}},` +
	`"evidence_ref":{"anyOf":[{"type":"string"},{"type":"null"}]},` +
	`"evaluated_at":{"type":"string"}},"additionalProperties":false,` +
	`"required":["outcome","blocking_issues","evidence_ref","evaluated_at"]},` +
	`{"type":"null"}]},"context":{"type":"object",` +
	`"properties":{"state":{"type":"string"},"diagnostic":{"type":"string"}},` +
	`"additionalProperties":false,"required":["state"]}},"additionalProperties":false,` +
	`"required":["run_id","node_id","origin_session_id","bound_session_id","status",` +
	`"run_status","cause","turns_used","turn_limit","live","last_verdict","context"]},` +
	`{"type":"null"}]},"replaced_run_id":{"anyOf":[{"type":"string"},{"type":"null"}]}},` +
	`"additionalProperties":false,"required":["outcome","reason_code","snapshot",` +
	`"replaced_run_id"]}`
