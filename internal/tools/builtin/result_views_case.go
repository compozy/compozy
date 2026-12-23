package builtin

// Closed schemas of the compact case views in internal/daemon/native_tool_result_views_case.go.

const caseCountsSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["sessions","attempts","failures","retries",` +
	`"again","stalls","waiting_operator","gaps"],"properties":{` +
	`"sessions":{"type":"integer"},"attempts":{"type":"integer"},"failures":{"type":"integer"},` +
	`"retries":{"type":"integer"},"again":{"type":"integer"},"stalls":{"type":"integer"},` +
	`"waiting_operator":{"type":"integer"},"gaps":{"type":"integer"}` +
	`}}`

const caseAgentRefSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["agent_name"],"properties":{` +
	`"agent_name":{"type":"string"},"role":{"type":"string"}` +
	`}}`

const caseMatchedSignalSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["key","title"],"properties":{` +
	`"key":{"type":"string"},"title":{"type":"string"}` +
	`}}`

const caseRowSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["id","case_key","title","state",` +
	`"needs_operator","updated_at","counts"],"properties":{` +
	`"id":{"type":"string"},"case_key":{"type":"string"},"title":{"type":"string"},"state":{"type":"string"},` +
	`"needs_operator":{"type":"boolean"},` +
	`"last_agent":` + caseAgentRefSchema + `,` +
	`"updated_at":{"type":"string"},` +
	`"counts":` + caseCountsSchema + `,` +
	`"matched_signal":` + caseMatchedSignalSchema +
	`}}`

const caseArtifactSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["ref","state"],"properties":{` +
	`"ref":{"type":"string"},"state":{"type":"string"}` +
	`}}`

const caseOutcomeSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["kind","stated_by","evidence"],"properties":{` +
	`"kind":{"type":"string"},` +
	`"artifact":` + caseArtifactSchema + `,` +
	`"url":{"type":"string"},"stated_by":{"type":"string"},"evidence":{"type":"string"}` +
	`}}`

const caseSignalSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["untrusted","key","title"],"properties":{` +
	`"untrusted":{"type":"boolean"},"key":{"type":"string"},"title":{"type":"string"},"url":{"type":"string"},` +
	`"state":{"type":"string"}` +
	`}}`

const caseOriginSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["kind","source_id","accessible","signals"],` +
	`"properties":{` +
	`"kind":{"type":"string"},"source_id":{"type":"string"},"accessible":{"type":"boolean"},` +
	`"signals":{"type":["array","null"],"items":` + caseSignalSchema + `}` +
	`}}`

const caseSessionRefSchema = `{"type":["object","null"],"additionalProperties":false,` +
	`"required":["accessible"],"properties":{` +
	`"accessible":{"type":"boolean"},"session_id":{"type":"string"},"workspace_id":{"type":"string"},` +
	`"title":{"type":"string"},"agent_name":{"type":"string"}` +
	`}}`

const caseRelationSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["kind","to","evidence"],"properties":{` +
	`"kind":{"type":"string"},"to":{"type":"string"},"evidence":{"type":"string"},"rule":{"type":"string"}` +
	`}}`

const caseAttemptErrorSchema = `{"type":"object","additionalProperties":false,` +
	`"properties":{` +
	`"code":{"type":"string"}` +
	`}}`

const caseAttemptSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["id","session","status"],"properties":{` +
	`"id":{"type":"string"},` +
	`"session":` + caseSessionRefSchema + `,` +
	`"status":{"type":"string"},"waiting_on":{"type":"string"},"started_at":{"type":"string"},` +
	`"ended_at":{"type":"string"},"signal_keys":{"type":["array","null"],"items":{"type":"string"}},` +
	`"signal_evidence":{"type":"string"},` +
	`"relation":` + caseRelationSchema + `,` +
	`"error":` + caseAttemptErrorSchema +
	`}}`

const caseStepSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["id","kind","label","on_main_path","attempts",` +
	`"attempts_total","status_totals","waiting_operator"],"properties":{` +
	`"id":{"type":"string"},"kind":{"type":"string"},"label":{"type":"string"},` +
	`"accessible":{"type":"boolean"},"on_main_path":{"type":"boolean"},"chosen_attempt_id":{"type":"string"},` +
	`"attempts":{"type":["array","null"],"items":` + caseAttemptSchema + `},` +
	`"attempts_total":{"type":"integer"},"next_cursor":{"type":"string"},` +
	`"status_totals":{"type":["object","null"],"x-compozy-free-form":true,"additionalProperties":{"type":"integer"}},` +
	`"waiting_operator":{"type":"integer"}` +
	`}}`

const caseGapSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["id","kind"],"properties":{` +
	`"id":{"type":"string"},"kind":{"type":"string"},` +
	`"between":{"type":["array","null"],"items":{"type":"string"}},"at":{"type":"string"}` +
	`}}`

const caseIdleSchema = `{"type":"object","additionalProperties":false,"required":["from","complete"],"properties":{` +
	`"from":{"type":"string"},"to":{"type":"string"},"complete":{"type":"boolean"}` +
	`}}`

const caseEventSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["id","kind","evidence"],"properties":{` +
	`"id":{"type":"string"},"at":{"type":"string"},"kind":{"type":"string"},"step_id":{"type":"string"},` +
	`"attempt_id":{"type":"string"},"signal_key":{"type":"string"},"stated_by":{"type":"string"},` +
	`"outcome":` + caseOutcomeSchema + `,` +
	`"evidence":{"type":"string"}` +
	`}}`

const caseListCompactOutputSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["cases","stage","total","no_work_total",` +
	`"changed_since","next_cursor"],"properties":{` +
	`"cases":{"type":["array","null"],"items":` + caseRowSchema + `},` +
	`"stage":{"type":"string"},"total":{"type":"integer"},"no_work_total":{"type":"integer"},` +
	`"changed_since":{"type":"integer"},"next_cursor":{"type":"string"},"backfill_pending":{"type":"boolean"}` +
	`}}`

// The case and the attempts page of one step share this tool, so no property is required.
const caseGetCompactOutputSchema = `{"type":"object","additionalProperties":false,` +
	`"properties":{` +
	`"id":{"type":"string"},"case_key":{"type":"string"},"key_evidence":{"type":"string"},` +
	`"title":{"type":"string"},"state":{"type":"string"},"needs_operator":{"type":"boolean"},` +
	`"path_kind":{"type":"string"},"main_path":{"type":["array","null"],"items":{"type":"string"}},` +
	`"current_step_id":{"type":"string"},"updated_at":{"type":"string"},` +
	`"outcome":` + caseOutcomeSchema + `,` +
	`"origin":` + caseOriginSchema + `,` +
	`"signals_total":{"type":"integer"},` +
	`"counts":` + caseCountsSchema + `,` +
	`"steps":{"type":["array","null"],"items":` + caseStepSchema + `},` +
	`"gaps":{"type":["array","null"],"items":` + caseGapSchema + `},` +
	`"idle":{"type":["array","null"],"items":` + caseIdleSchema + `},` +
	`"attempts":{"type":["array","null"],"items":` + caseAttemptSchema + `},` +
	`"total":{"type":"integer"},"next_cursor":{"type":"string"}` +
	`}}`

const caseEventsCompactOutputSchema = `{"type":"object","additionalProperties":false,` +
	`"required":["events","total","total_unfiltered",` +
	`"next_cursor"],"properties":{` +
	`"events":{"type":["array","null"],"items":` + caseEventSchema + `},` +
	`"total":{"type":"integer"},"total_unfiltered":{"type":"integer"},"complete_from":{"type":"string"},` +
	`"next_cursor":{"type":"string"}` +
	`}}`
