package builtin

const automationJobRecordCompactOutputSchema = `{
 "type":"object",
 "required":["job"],
 "properties":{
  "job":` + automationJobCompactRecordSchema + `
 },
 "additionalProperties":false
}`

const automationJobsListCompactOutputSchema = `{
 "type":"object",
 "required":["jobs","page"],
 "properties":{
  "jobs":{"type":["array","null"],"items":` + automationJobCompactRecordSchema + `},
  "page":` + automationCompactPageSchema + `
 },
 "additionalProperties":false
}`

const automationJobCompactRecordSchema = `{
 "type":"object",
 "required":["id","profile_id","profile_name","scope","name","target_kind","agent_name","enabled","source"],
 "properties":{
  "id":{"type":"string"},
  "profile_id":{"type":"string"},
  "profile_name":{"type":"string"},
  "scope":{"type":"string"},
  "name":{"type":"string"},
  "target_kind":{"type":"string"},
  "agent_name":{"type":"string"},
  "workspace_id":{"type":"string"},
  "target_instance_scope":{"type":"string"},
  "expires_at":{"type":"string","format":"date-time"},
  "action_id":{"type":"string"},
 "action_linked_by":{"type":"string"},
 "delivery_mode":{"type":"string","enum":["check","report_always","act"]},
  "warning":{"type":"string"},
  "authored_by":{"type":"string"},
  "author_level":{"type":"string"},
  "respect_quiet_window":{"type":"boolean"},
  "precheck":` + automationPrecheckSchema + `,
  "required_reads":` + requiredReadsSchema + `,
  "last_read_status":{
   "type":"object",
   "required":["occurrence_id","checked_at","read_status","unsatisfied_reads"],
   "properties":{
    "occurrence_id":{"type":"string"},
    "checked_at":{"type":"string","format":"date-time"},
    "verified_at":{"type":"string","format":"date-time"},
    "read_status":{"type":"string"},
    "error_code":{"type":"string"},
    "unsatisfied_reads":{"type":"array","items":{
     "type":"object",
     "required":["read_id","reason"],
     "properties":{"read_id":{"type":"string"},"reason":{"type":"string"},
      "observed":{"type":"boolean"},"call_seq":{"type":"integer"}},
     "additionalProperties":false
    }}
   },
   "additionalProperties":false
  },
  "schedule":{
   "type":"object",
   "required":["mode"],
   "properties":{
    "mode":{"type":"string"},
    "expr":{"type":"string"},
    "timezone":{"type":"string"},
    "interval":{"type":"string"},
    "time":{"type":"string"},
    "catch_up_policy":{"type":"string"},
    "misfire_grace_seconds":{"type":"integer"}
   },
   "additionalProperties":false
  },
  "enabled":{"type":"boolean"},
  "failure_limit":{"type":"integer"},
  "source":{"type":"string"},
  "next_run":{"type":"string"},
  "last_run":` + automationCompactLastRunSchema + `,
  "loop_target":` + automationCompactLoopTargetSchema + `,
  "task":{
   "type":"object",
   "required":[],
   "properties":{
    "title":{"type":"string"}
   },
   "additionalProperties":false
  },
  "scheduler":{
   "type":"object",
   "required":["registered"],
   "properties":{
    "registered":{"type":"boolean"},
    "consecutive_resume_failures":{"type":"integer"},
    "misfire_count":{"type":"integer"},
    "last_misfire_at":{"type":"string"}
   },
   "additionalProperties":false
  }
 },
 "additionalProperties":false
}`

const automationCompactLastRunSchema = `{
 "type":"object",
 "required":["id","status"],
 "properties":{
  "id":{"type":"string"},
  "status":{"type":"string"},
  "started_at":{"type":"string"},
  "ended_at":{"type":"string"},
  "skip_reason":{"type":"string"},
  "quiet_count":{"type":"integer"},
  "quiet_since":{"type":"string"},
  "precheck_result":{"type":"string"},
  "change_count":{"type":"integer"},
  "failure_streak":{"type":"integer"},
  "paused_job":{"type":"boolean"}
 },
 "additionalProperties":false
}`

const automationCompactLoopTargetSchema = `{
 "type":"object",
 "required":["workspace_id","loop_name"],
 "properties":{
  "workspace_id":{"type":"string"},
  "loop_name":{"type":"string"}
 },
 "additionalProperties":false
}`

const automationCompactPageSchema = `{
 "type":"object",
 "required":["has_more","total","limit"],
 "properties":{
  "next_cursor":{"type":"string"},
  "has_more":{"type":"boolean"},
  "total":{"type":"integer"},
  "limit":{"type":"integer"}
 },
 "additionalProperties":false
}`
