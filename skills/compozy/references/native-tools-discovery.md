# Native Tools: Discovery And Contracts

Read `references/native-tools.md` first. It has the safety rules and the list of families.

## Pi Bridge

For `pi_acp`, CompozyOS loads its versioned session extension through Pi's
`--extension` option. Pi's native MCP client exposes the hosted tools under its
`mcp__...` names; discover by the canonical `compozy__*` ID and call the returned
reference. Do not construct the session-specific namespace. The bridge requires
Pi's `registerMcpServer` API and native MCP support (verified on Pi 1.4.0).
Startup checks tool registration before advertising native tools. A
`pi_native_tools_*` runtime warning means the bridge is unavailable and startup
uses CLI guidance. The launch layer does not edit native Pi settings or copy login
credentials; bound-secret sessions keep their managed Pi directory.

## Error Codes

| Code                                           | Meaning and next action                                                                                                                    |
| ---------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `daemon_starting` with `retryable: true`       | Boot recovery is still running. Wait for daemon readiness, then retry the same message identity.                                           |
| `subagent_archive_follows_parent`              | Legacy archive conflict code. Earlier daemons required the parent to own the archive.                                                      |
| `subagent_archive_requires_settled`            | The delegation must settle. The child session must have no turn in flight.                                                                 |
| `subagent_unarchive_parent_archived`           | Restore the parent session first.                                                                                                          |
| `subagent_not_archivable`                      | The subagent has no delegated child session to archive or restore.                                                                         |
| `subagent_not_renamable`                       | The subagent has no delegated child session to rename.                                                                                     |
| `subagent_not_deletable`                       | The subagent is provider-native and follows its parent turn.                                                                               |
| `session_archive_requires_stopped`             | Stop the session before archiving. A detached runtime is not a stopped session.                                                            |
| `session_in_later`                             | The session is parked in Later. Bring it back with `compozy__session_resume_later`, or let the operator prompt it.                         |
| `subagent_later_follows_parent`                | A subagent moves to Later with its parent. Park the parent instead.                                                                        |
| `session_later_stop_failed`                    | Later could not stop the session tree or its processes; nothing was parked. Inspect the session and retry.                                 |
| `session_later_instance_main`                  | Later cannot park a live instance main. Pause the instance. Its sessions and monitors stay active.                                         |
| `session_superseded`                           | The main rotated. Retry pin or unpin with `current_main_session_id`.                                                                       |
| `agent_instance_conflict`                      | Another live instance occupies that profile, agent name, and workspace. Inspect both instances before you retry.                           |
| `attention_requires_action`                    | Mark as seen was refused: the session still waits on an answer, a sign-in, a stop, or a work signal. Resolve that instead.                 |
| `worktree_name_taken`                          | Inspect the existing worktree or choose another name.                                                                                      |
| `worktree_session_active`                      | Inspect and release the session binding before removing the worktree.                                                                      |
| `tool_backend_failed` with `backend_unhealthy` | A backend operation failed. Inspect the sanitized cause before retrying; for example, workspace pruning may be blocked by active sessions. |

## Discovery And Catalog Toolsets

- Toolset `compozy__bootstrap`: `compozy__tool_list`, `compozy__tool_search`, `compozy__tool_info`, `compozy__tool_call`.
- Toolset `compozy__catalog`: agent, command, skill, and redacted Vault-reference catalog access plus bootstrap tools.

Codex and agy use catalog mode. The hosted server lists up to 24 core tools.
If other tools are available, the server also lists `compozy__tool_call` unless policy denies it.
Read the source directory in the server instructions. Search for the canonical ID with
`compozy__tool_search`. Inspect the schema with `compozy__tool_info`.
For a callable tool without a direct reference, call the harness reference for `compozy__tool_call`.
Pass the canonical ID as `tool_id` and the input object as `arguments`. The default input is `{}`.
Do not wait for a list change. Never route a call to the router itself.
If policy denies the router, the server lists up to 2,048 permitted tools directly.

Other providers normally list the full callable catalog.
The experimental `tools.hosted_mcp.tool_list_threshold` lets the Claude ACP bridge defer
large external MCP servers. The search tool description lists up to 16 of those servers with their
tool counts. Callable matches returned by `compozy__tool_search`, `compozy__tool_list`, and
`compozy__tool_info` are registered under their real names. They use Claude's normal schema
loading. If discovery reports that the list is still refreshing, retry discovery after the refresh
if the name is unavailable. Idle release, crash recovery, and restart create a fresh bind. Rediscover
deferred tools even if their earlier calls appear in the transcript. Explicit agent `tools`,
`toolsets`, `deny_tools`, session lineage, disabled sources, and approval/risk gates still apply.

The discovery loop is in `references/tools-and-skills.md`. The denial rules are in `references/native-tools.md`.

`compozy__tool_search` defaults to 20 results (maximum 100; zero uses the default).
Each word must match descriptor text or provenance. Exact canonical IDs rank first. Other results
sum the best field score for each word, with identity fields weighted above hints and descriptions.
Ties keep projection order.
Continue with `offset: next_offset` and the same query. Both views include `count`, `total` and `has_more`; `offset` and `next_offset` are omitted when zero.
Compact rows summarize descriptors; `result_view: "full"` retains complete descriptors.
`tool_info` reads one complete descriptor. The response keeps `tool.descriptor`, `tool.availability`, and `tool.decision`.
The adjacent `listed_schema` field is `short` or `full`. For a short schema, read `tool.descriptor.input_schema` before you call the tool.
The daemon validates the full input schema. Discovery still activates a callable tool.
After a clean restart, a list can use saved MCP descriptors. The first call checks the live definition before approval.
Operator and session HTTP/UDS search share these bounds; CLI uses `tool search --limit --offset`.

## Listed schemas

`[tools.hosted_mcp].schema_max_bytes` defaults to `5000`. Set `0` to disable shortening or use `1000` through `1000000` bytes.
The next list uses the new limit on existing stdio and HTTP connections. Remove this key before a downgrade.
Only external MCP and extension tools can have short input schemas. The daemon can exceed the limit to keep required constraints.
Use `compozy__tool_info` to inspect the full schema.

## Discovering both contracts

```json
// call
{ "tool": "compozy__tool_info", "input": { "tool_id": "compozy__session_status" } }

// result (descriptor excerpt; inside tool.descriptor)
{
  "id": "compozy__session_status",
  "description": "Read one session. Returns the compact result; pass result_view \"full\" for the complete record.",
  "input_schema": {
    "type": "object",
    "properties": {
      "session_id": { "type": "string" },
      "result_view": {
        "type": "string",
        "enum": ["compact", "full"]
      }
    },
    "additionalProperties": false
  },
  "output_schema": { "type": "object", "required": ["session"], "additionalProperties": false },
  "output_schema_digest": "5d1c0e…",
  "output_views": {
    "compact": { "schema": { "type": "object", "required": ["session"], "additionalProperties": false }, "digest": "5d1c0e…" },
    "full": { "schema": { "type": "object", "required": ["session"], "additionalProperties": false }, "digest": "a2c799…" }
  }
}
```

Hosted MCP omits `outputSchema` for every native tool.
In always-on sessions, hosted MCP also omits `outputSchema` for MCP and extension tools.
Input selectors and result
`structuredContent` plus serialized JSON text are unchanged, including continuations and typed
errors. Read contracts here through tool info or the HTTP/UDS descriptor routes (`output_views`).

For a tool with views, `output_schema` and `output_schema_digest` describe the compact view. The schemas above are
shortened. Full schemas can leave parts of a record open; inspect the live schema and result
before referencing a field.

A single-result tool has no `output_views` and no `result_view` input:

```json
{ "tool": "compozy__tool_info", "input": { "tool_id": "compozy__skill_view" } }
// descriptor has "output_schema" only.
```
