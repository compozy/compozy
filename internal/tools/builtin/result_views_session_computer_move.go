package builtin

const sessionMoveLocationSchema = `{
 "type":"object",
 "properties":{"computer_id":{"type":"string"},"computer_name":{"type":"string"},"session_id":{"type":"string"}},
 "required":["computer_id","computer_name","session_id"],
 "additionalProperties":false
}`

const sessionMoveWriterSchema = `{
 "type":"object",
 "properties":{"kind":{"type":"string"},"id":{"type":"string"},"name":{"type":"string"},"command":{"type":"string"}},
 "required":["kind","id","name"],
 "additionalProperties":false
}`

const sessionMoveWriterListSchema = `{"type":["array","null"],"items":` + sessionMoveWriterSchema + `}`

const sessionComputerMoveResultSchema = `{
 "type":"object",
 "properties":{
  "move_id":{"type":"string"},
  "role":{"type":"string"},
  "phase":{"type":"string"},
  "pending_reason":{"type":"string"},
  "writers":{
   "type":"object",
   "properties":{
    "revision":{"type":"integer"},
    "current":` + sessionMoveWriterListSchema + `,
    "confirmed":` + sessionMoveWriterListSchema + `
   },
   "required":["revision","current","confirmed"],
   "additionalProperties":false
  },
  "prepare_step":{"type":"string"},
  "deadline_at":{"type":"string"},
  "generation":{"type":"integer"},
  "source":` + sessionMoveLocationSchema + `,
  "target":` + sessionMoveLocationSchema + `,
  "worktree":{
   "type":"object",
   "properties":{"disposition":{"type":"string"},"reason":{"type":"string"}},
   "required":["disposition"],
   "additionalProperties":false
  },
  "retained_until":{"type":"string"},
  "error":{
   "type":"object",
   "properties":{
    "code":{"type":"string"},"message":{"type":"string"},"stopped_writers":` + sessionMoveWriterListSchema + `
   },
   "required":["code","message"],
   "additionalProperties":false
  },
  "updated_at":{"type":"string"}
 },
 "required":["move_id","role","phase","generation","source","target","updated_at"],
 "additionalProperties":false
}`

const sessionComputerMoveRequestSchema = `{
 "type":"object",
 "properties":{
  "request_id":{"type":"string"},
  "computer":{
   "type":"object",
   "properties":{"id":{"type":"string"},"name":{"type":"string"},"status":{"type":"string"}},
   "required":["id","name","status"],
   "additionalProperties":false
  },
  "reason":{"type":"string"},
  "continuation_prompt":{"type":"string"},
  "status":{"type":"string"},
  "move_id":{"type":"string"},
  "created_at":{"type":"string"}
 },
 "required":["request_id","reason","continuation_prompt","status","created_at"],
 "additionalProperties":false
}`
