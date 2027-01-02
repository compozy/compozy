package builtin

const subagentCapabilitiesOutputSchema = `{"type":"object","oneOf":[{"type":"object","properties":{"parent_session_id":{"type":"string"},"inherited":{"type":"object","properties":{"agent":{"type":"string"},"provider":{"type":"string"},"model":{"type":"string"},"reasoning_effort":{"type":"string"},"speed":{"type":"string"}},"required":["agent","provider","model","reasoning_effort","speed"],"additionalProperties":false},"permission_mode":{"type":"string"},"depth":{"type":"integer"},"distribution":` + subagentDistributionSchema + `,"live_subagents":{"type":"integer"},"agents":{"type":"array","items":{"type":"object","properties":{"name":{"type":"string"},"provider":{"type":"string"},"model":{"type":"string"},"reasoning_effort":{"type":"string"},"speed":{"type":"string"},"can_delegate":{"type":"boolean"},"constraints":{"type":"array","items":{"type":"string"}}},"required":["name","provider","model","reasoning_effort","speed","can_delegate","constraints"],"additionalProperties":false}},"providers":{"type":"array","items":{"type":"object","properties":{"provider":{"type":"string"},"display_name":{"type":"string"},"can_delegate":{"type":"boolean"},"constraints":{"type":"array","items":{"type":"string"}},"models_total":{"type":"integer"},"models_truncated":{"type":"boolean"},"models":{"type":"array","maxItems":40,"items":{"type":"object","properties":{"id":{"type":"string"},"label":{"type":"string"},"reasoning_efforts":{"type":"array","items":{"type":"string"}},"speeds":{"type":"array","items":{"type":"string"}}},"required":["id","label","reasoning_efforts","speeds"],"additionalProperties":false}}},"required":["provider","display_name","can_delegate","constraints","models","models_total","models_truncated"],"additionalProperties":false}}},"required":["parent_session_id","inherited","permission_mode","depth","distribution","live_subagents","agents","providers"],"additionalProperties":false},{"type":"object","properties":{"error":{"type":"object","properties":{"code":{"type":"string"},"message":{"type":"string"}},"required":["code","message"],"additionalProperties":false}},"required":["error"],"additionalProperties":false}]}`

const remoteSubagentFields = `
"computer":{
  "type":"object",
  "properties":{
    "id":{"type":"string"},"name":{"type":"string"},"session_id":{"type":"string"},
    "workspace_id":{"type":"string"},"connection":{"type":"string"},"start":{"type":"string"},
    "cancel":{"type":"string"},"waiting_for":{"type":["string","null"]},
    "account_label":{"type":"string"},"last_contact_at":{"type":"string"},
    "absent":{
      "type":"object",
      "properties":{
        "skills":{"type":"array","items":{"type":"string"}},"skills_total":{"type":"integer"},
        "mcp_servers":{"type":"array","items":{"type":"string"}},"mcp_servers_total":{"type":"integer"}
      },
      "required":["skills","skills_total","mcp_servers","mcp_servers_total"],"additionalProperties":false
    },
    "failure":{
      "type":"object",
      "properties":{"code":{"type":"string","minLength":1},"name":{"type":"string"}},
      "required":["code"],"additionalProperties":false
    }
  },
  "required":["id","name","connection","start","cancel","waiting_for","last_contact_at"],
  "additionalProperties":false
},
"placement":{
  "type":"object",
  "properties":{"reason":{"type":"string"},"cause":{"type":"string"},"message":{"type":"string"}},
  "required":["reason","message"],"additionalProperties":false
},
"code_return":{
  "type":"object",
  "properties":{
    "state":{"type":"string"},"ref":{"type":"string"},"base_sha":{"type":"string"},"head_sha":{"type":"string"},
    "commits":{"type":"integer"},"changed_files":{"type":"array","items":{"type":"string"}},
    "changed_files_total":{"type":"integer"},"uncommitted_files":{"type":"integer"},
    "merge":{"type":"string"},"expires_at":{"type":"string"}
  },
  "required":["state","commits","changed_files_total","uncommitted_files","merge"],"additionalProperties":false
},`

const subagentOutputSchema = `{"type":"object","oneOf":[{"type":"object","properties":{"subagent_id":{"type":"string"},"parent_session_id":{"type":"string"},"parent_turn_id":{"type":"string"},"title":{"type":"string"},"role":{"type":"string"},"progress":{"type":"string"},"child_session_id":{"type":["string","null"]},"origin":{"type":"string","enum":["delegated","provider_native"]},"status":{"type":"string","enum":["queued","running","waiting","completed","failed","canceled","interrupted"]},"work_state":{"type":"string","enum":["working","waiting_for_children","result_available"]},"child_activity":{"type":"string","enum":["working","idle","stopped"]},"usage":{"type":"object","properties":{"total_tokens":{"type":"integer"},"tool_uses":{"type":"integer"}},"required":["total_tokens","tool_uses"],"additionalProperties":false},"warnings":{"type":"array","items":{"type":"string"}},"labels":{"type":"object","additionalProperties":{"type":"string"}},"runtime":{"type":"object","properties":{"agent":{"type":"string"},"provider":{"type":"string"},"model":{"type":"string"},"reasoning_effort":{"type":"string"},"speed":{"type":"string"}},"required":["agent","provider","model","reasoning_effort","speed"],"additionalProperties":false},"depth":{"type":"integer","minimum":0},"result":{"type":["string","null"]},"result_truncated":{"type":"boolean"},"error":{"type":["string","null"]},"wait_timed_out":{"type":"boolean"},"delivery":{"type":"string","enum":["none","pending","claimed","delivered","acknowledged","disposed"]},"started_at":{"type":["string","null"]},"settled_at":{"type":["string","null"]},"hint":{"type":"string"},"hints":{"type":"array","items":{"type":"string"}},` + remoteSubagentFields + `"file_return":{"type":"object","properties":{"state":{"type":"string","enum":["pending","returned","no_files","too_large","failed"]},"path":{"type":"string"},"files":{"type":"array","maxItems":20,"items":{"type":"string"}},"files_total":{"type":"integer"},"bytes":{"type":"integer"},"skipped":{"type":"array","maxItems":20,"items":{"type":"object","properties":{"path":{"type":"string"},"reason":{"type":"string","enum":["credential","link","not_ignored","agent_configuration","committed","not_requested"]}},"required":["path","reason"],"additionalProperties":false}},"expires_at":{"type":"string"}},"required":["state"],"additionalProperties":false},"isolation":{"type":"string","enum":["shared","worktree"]},"worktree":{"type":"object","properties":{"id":{"type":"string"},"name":{"type":"string"},"branch":{"type":"string"},"base_ref":{"type":"string"},"base_sha":{"type":"string"},"path":{"type":"string"},"head_sha":{"type":"string"},"observed_at":{"type":"string"},"pull_request_status":{"type":"string","enum":["open","draft","merged","closed","none","unknown"]},"commits_ahead":{"type":"integer"},"dirty_files":{"type":"integer"},"pull_request":{"type":"object","properties":{"url":{"type":"string"},"number":{"type":"integer"},"state":{"type":"string"}},"required":["url","number","state"],"additionalProperties":false}},"required":["id","name","branch","base_ref","path"],"additionalProperties":false}},"required":["subagent_id","parent_session_id","parent_turn_id","title","role","progress","child_session_id","origin","status","work_state","runtime","depth","result","result_truncated","error","wait_timed_out","delivery","started_at","settled_at","isolation"],"additionalProperties":false},{"type":"object","properties":{"error":{"type":"object","properties":{"code":{"type":"string"},"message":{"type":"string"}},"required":["code","message"],"additionalProperties":false}},"required":["error"],"additionalProperties":false}]}`

const subagentCancelOutputSchema = `{"type":"object","oneOf":[{"type":"object","properties":{"subagent_id":{"type":"string"},"status":{"type":"string","enum":["cancel_requested","completed","failed","canceled","interrupted"]}},"required":["subagent_id","status"],"additionalProperties":false},{"type":"object","properties":{"error":{"type":"object","properties":{"code":{"type":"string"},"message":{"type":"string"}},"required":["code","message"],"additionalProperties":false}},"required":["error"],"additionalProperties":false}]}`
