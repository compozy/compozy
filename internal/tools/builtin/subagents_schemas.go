package builtin

// subagentLabelsDescription documents the labels object of the delegate schema.
// It is concatenated so the reserved-key list stays readable and every source
// line stays under the lll line limit.
const subagentLabelsDescription = "Optional labels: 16 keys max, 32/256-byte key/value, 2048 bytes total. " +
	"Keys and values are trimmed; trimmed keys must be nonempty and unique. " +
	"Reserved keys are rejected: subagent_id, parent_session_id, workspace_id, event, timestamp, status."

const subagentFilesDescription = "Worktree only. Send files or folders that the starting commit ignores. " +
	"Search the current directory, checkout root, then project root. Each direction permits 500 files and 50 MiB. " +
	"Exclude credentials, links and agent configuration."

const subagentReturnFilesDescription = "Worktree only. List paths relative to the new worktree. " +
	"Changed inputs also return. Missing paths are optional. Read file_return for the separate output folder."

const subagentDistributionSchema = `{"type":"object","additionalProperties":false,
 "required":["enabled","requires_isolation","computers"],"properties":{
 "enabled":{"type":"boolean"},"requires_isolation":{"type":"string","enum":["worktree"]},
 "computers":{"type":"array","items":{"type":"object","additionalProperties":false,
 "required":["name","free_slots"],"properties":{
 "name":{"type":"string"},"free_slots":{"type":"integer","minimum":0}}}}}}`

const subagentDelegateInputSchema = `{
  "type": "object",
  "properties": {
    "computer": {
      "type": "string",
      "minLength": 1,
      "description": "Use local, auto with load balancing, or a computer name or ID. Remote work needs a worktree."
    },
    "signal_keys": {
      "type": "array",
      "maxItems": 100,
      "items": { "type": "string", "maxLength": 200 },
      "description": "Signal keys of the caller's case. Unknown keys warn and are ignored. Not in the fingerprint."
    },
    "task": {
      "type": "string",
      "minLength": 1,
      "maxLength": 120000,
      "description": "Self-contained brief. The task and formatted handoff must fit within 120000 characters."
    },
    "prior_subagent_id": {
      "type": "string",
      "maxLength": 64,
      "description": "Optional ID of a prior subagent from the same parent session and workspace."
    },
    "handoff": {
      "type": "object",
      "properties": {
        "objections": {
          "type": "string",
          "maxLength": 40000,
          "description": "Unresolved objections or verification failures from the prior round."
        },
        "findings": {
          "type": "string",
          "maxLength": 40000,
          "description": "Key findings or conclusions to carry forward."
        },
        "files": {
          "type": "array",
          "maxItems": 64,
          "items": {
            "type": "string",
            "maxLength": 1024
          },
          "description": "Relevant file paths already inspected or modified."
        }
      },
      "additionalProperties": false
    },
    "title": {
      "type": "string",
      "maxLength": 512
    },
    "role": {
      "type": "string",
      "enum": [
        "general",
        "implementation",
        "research",
        "review",
        "design",
        "test"
      ],
      "default": "general"
    },
    "target": {
      "type": "object",
      "properties": {
        "agent": {
          "type": "string"
        },
        "provider": {
          "type": "string"
        },
        "model": {
          "type": "string"
        },
        "reasoning_effort": {
          "type": "string"
        },
        "speed": {
          "type": "string",
          "enum": [
            "normal",
            "fast"
          ]
        },
        "acp_options": {
          "type": "array",
          "items": {
            "type": "object",
            "properties": {
              "id": {
                "type": "string",
                "minLength": 1
              },
              "value": {
                "type": "string"
              }
            },
            "required": [
              "id",
              "value"
            ],
            "additionalProperties": false
          }
        },
        "runtime_policy": {
          "type": "string",
          "enum": [
            "inherit",
            "pinned"
          ],
          "default": "inherit",
          "description": "pinned resolves the agent's configured runtime or fails with runtime_unpinned."
        }
      },
      "required": [],
      "additionalProperties": false
    },
    "mode": {
      "type": "string",
      "enum": [
        "async",
        "wait"
      ],
      "default": "async"
    },
    "timeout_ms": {
      "type": "integer",
      "default": 600000,
      "description": "Wait only; clamped to 1000\u20133600000 ms. Timeout never cancels the child."
    },
    "idempotency_key": {
      "type": "string",
      "maxLength": 256,
      "description": "Defaults to the invoking tool call id."
    },
    "permission_mode": {
      "type": "string",
      "enum": [
        "inherit",
        "deny-all",
        "approve-reads",
        "approve-edits",
        "auto",
        "approve-all"
      ],
      "default": "inherit"
    },
    "tools": {
      "type": "array",
      "items": {
        "type": "string"
      },
      "description": "Omitted inherits the caller budget; [] grants none. Narrowing only."
    },
    "skills": {
      "type": "array",
      "items": {
        "type": "string"
      },
      "description": "Omitted inherits the caller budget; [] grants none. Narrowing only."
    },
    "mcp_servers": {
      "type": "array",
      "items": {
        "type": "string"
      },
      "description": "Omitted inherits the caller budget; [] grants none. Narrowing only."
    },
    "workspace_paths": {
      "type": "array",
      "items": {
        "type": "string"
      },
      "description": "Omitted inherits the caller budget; [] grants none. Narrowing only."
    },
    "labels": {
      "type": "object",
      "maxProperties": 16,
      "additionalProperties": {
        "type": "string"
      },
      "description": "` + subagentLabelsDescription + `"
    },
    "isolation": {
      "type": "string",
      "enum": [
        "shared",
        "worktree"
      ],
      "description": "Shared uses the caller checkout (default); worktree creates a separate branch and checkout."
    },
    "files": {
      "type": "array", "maxItems": 64, "items": {"type": "string", "minLength": 1},
      "description": "` + subagentFilesDescription + `"
    },
    "return_files": {
      "type": "array", "maxItems": 64, "items": {"type": "string", "minLength": 1},
      "description": "` + subagentReturnFilesDescription + `"
    },
    "base_ref": {
      "type": "string",
      "description": "Worktree only. Defaults to the linked prior subagent's worktree branch or the caller HEAD."
    }
  },
  "required": [
    "task"
  ],
  "additionalProperties": false
}`

const subagentStatusInputSchema = `{
  "type": "object",
  "properties": {
    "subagent_id": {
      "type": "string",
      "minLength": 1
    }
  },
  "required": [
    "subagent_id"
  ],
  "additionalProperties": false
}`

const subagentCancelInputSchema = `{
  "type": "object",
  "properties": {
    "subagent_id": {
      "type": "string",
      "minLength": 1
    },
    "reason": {
      "type": "string"
    }
  },
  "required": [
    "subagent_id"
  ],
  "additionalProperties": false
}`

const subagentDeleteInputSchema = `{
  "type": "object",
  "properties": {
    "subagent_id": {"type": "string", "minLength": 1},
    "workspace": {"type": "string"},
    "with_children": {"type": "boolean", "description": "Also delete descendants of the child session."},
    "processes": {
      "type": "string",
      "enum": ["keep", "terminate"],
      "description": "Keep or terminate session-owned processes. Defaults to keep."
    }
  },
  "required": ["subagent_id"],
  "additionalProperties": false
}`

const subagentMutationInputSchema = `{
  "type":"object",
  "properties":{"subagent_id":{"type":"string","minLength":1},"workspace":{"type":"string"}},
  "required":["subagent_id"],
  "additionalProperties":false
}`

const subagentRenameInputSchema = `{
  "type": "object",
  "properties": {
    "subagent_id": {
      "type": "string",
      "minLength": 1
    },
    "workspace": {
      "type": "string"
    },
    "title": {
      "type": "string",
      "minLength": 1
    }
  },
  "required": [
    "subagent_id",
    "title"
  ],
  "additionalProperties": false
}`

const subagentMutationOutputSchema = `{
  "type": "object",
  "oneOf": [
    {
      "properties": {
        "subagent_id": {
          "type": "string"
        },
        "deleted": {
          "type": "boolean"
        }
      },
      "required": [
        "subagent_id",
        "deleted"
      ],
      "additionalProperties": false
    },
    {
      "properties": {
        "subagent_id": {
          "type": "string"
        },
        "child_session_id": {
          "type": [
            "string",
            "null"
          ]
        },
        "title": {
          "type": "string"
        },
        "archived_at": {
          "type": [
            "string",
            "null"
          ]
        }
      },
      "required": [
        "subagent_id",
        "child_session_id",
        "title",
        "archived_at"
      ],
      "additionalProperties": false
    },
    {
      "properties": {
        "error": {
          "type": "object",
          "properties": {
            "code": {
              "type": "string"
            },
            "message": {
              "type": "string"
            }
          },
          "required": [
            "code",
            "message"
          ]
        }
      },
      "required": [
        "error"
      ],
      "additionalProperties": false
    }
  ]
}`
