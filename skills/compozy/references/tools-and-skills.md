# Tools And Skills

This file is the short index for tool calls, results and skills. It has the rules that apply to every call.

1. Read this file in full.
2. Find your operation in [Families](#families).
3. Read only that family file before the operation.

If `compozy__skill_view` is not available, use the rules in this file and the live descriptor of the tool.

## Tool-First Operating Model

CompozyOS exposes runtime capabilities through a policy-filtered tool registry. Prefer native CompozyOS tools over equivalent compozy shell commands when a dedicated tool is callable. Tool calls are structured, policy-aware, observable, and easier to redact and audit.

Use shell commands for repository work, explicit operator requests, and management flows CompozyOS keeps outside the normal tool-call loop.

## Discovery Loop

Use this sequence for CompozyOS-native work:

1. Resolve canonical `compozy__tool_search`, then search using the runtime domain or action.
2. Resolve canonical `compozy__tool_info`, then inspect the selected ToolID before first invocation.
3. Use the direct reference when available. For an unlisted callable tool, use the catalog procedure in this section.
4. Diagnose denied or missing tools from reason codes before changing surface.

`compozy__*` names are canonical IDs, not harness call names. Use them for registry, policy, CLI, descriptors, and `tool_id`; call only the reference the harness returns.

In catalog mode, Codex and agy receive a short list and a directory of other sources.
Search does not activate more tools. Resolve the harness reference for `compozy__tool_call`.
Pass the target's canonical ID in `tool_id` and its input object in `arguments` (default `{}`).
For example, use `{"tool_id":"compozy__tool_list","arguments":{"limit":10}}` to read the first ten entries.
Never call the router through itself. If the router is absent, use only the available direct references.
The target's policy and approval rules apply. The provider can request approval even for a read.
If a call returns `schema_invalid`, use `input_schema` when present or inspect the target again.

Other providers normally list the full callable catalog.
Agent definitions and session lineage can narrow the projection. If the operator enables
`tools.hosted_mcp.tool_list_threshold`, the Claude ACP bridge defers external MCP servers above the
threshold. Look for its bounded server directory in `compozy__tool_search`. Search with a server
name and an action, page `compozy__tool_list`, or inspect a known ID with `compozy__tool_info`.
Callable deferred matches are added to the current bind under their real names and use Claude's
normal schema loading. If Claude still defers a schema, load it by name with its ToolSearch.
After idle release, crash recovery, or restart, a new bind starts with its initial budget.
Rediscover deferred tools even if the transcript contains earlier calls to them.

Use the same discovery tools for denied diagnostics. Page `compozy__tool_list` with
`offset`/`next_offset` for compact summaries of the currently callable set, then read a complete
schema and backend descriptor with `compozy__tool_info`.

In a managed session, resolve canonical `compozy__skill_search`/`compozy__skill_view`, then call returned references. Do not invoke the operator CLI or read skill files directly. If policy denies the native tool, report the skill as unavailable. Operators can use `compozy skill view` from their own shell.

`compozy skill` commands reject accidental use while `COMPOZY_SESSION_ID` or `COMPOZY_AGENT` is present and point to native skill tools. Treat this as a supported-path guard, not authorization: clearing environment markers or opening the same-user operator socket is outside this guard.

Hosted MCP includes structured results as JSON text as well as `structuredContent`, so clients that
consume text can read the complete bounded result. A preview may precede that JSON.

Read `references/tools-and-skills-mcp.md` when a tool of an external MCP server is missing.

## Oversized Tool Results

A truncated tool result can carry a bounded `preview` and an opaque
`compozy://tool-artifacts/art_<sha256>` reference. Keep using the preview for immediate context, then
resolve canonical `compozy__tool_artifact_read` and page the exact retained result with the returned
tool reference. Pass the artifact URI unchanged; continue from `next_offset` until `eof`.

Set `encoding: "text"` in each read. The page then has `text`, which you can read directly, and it is
smaller than base64. A text page ends at a complete character, so it can have fewer bytes than
`limit`. Always continue at the returned `next_offset`. Join the `text` of all pages before you parse
the JSON. Without `encoding`, the page has the exact bytes in `data_base64`. If a page is not text, the
tool returns `tool_invalid_input`. Read that page with `encoding: "base64"`.

Over hosted MCP, a truncated result still returns `structuredContent`: instead of the declared payload
it carries the continuation envelope `{"truncated":true,"truncated_from_bytes":N,"preview":"...",
"artifacts":[{"uri":"compozy://tool-artifacts/..."}],"read_tool":"compozy__tool_artifact_read"}`.
Hosted native tools advertise no `outputSchema`.
In always-on sessions, hosted MCP also omits `outputSchema` for MCP and extension tools.
Structured continuations and typed
`{"error":{...}}` payloads remain unchanged. Read result contracts through `compozy__tool_info`.
Check `truncated` first and page retained results through `read_tool`. Artifact reads default to
32 KiB of decoded bytes: base64 plus the JSON text and `structuredContent` copies stay below a
128 KiB inline transport budget. A text page is not larger than a base64 page of the same `limit`.
Explicit reads up to 64 KiB remain supported; request smaller pages when the harness has a lower cap.

Workspace artifacts retain workspace-only ownership. User artifacts belong to User scope of the
producing profile. Missing, expired, and foreign-scope references share the same not-found result,
so do not infer ownership.
Operator fallback is `compozy tool artifact read <artifact-uri> --workspace <workspace> [--offset N]
[-o json]`; human output writes the exact page bytes, while structured output carries base64 bytes
and paging metadata. A `result_persistence_failed` tool error preserves a bounded partial result but
does not promise a durable artifact; inspect the partial result and do not fabricate or retry a URI.

The result of a Loop execution is a different resource. Resolve `compozy__loop_execution_result` and
page it by run ID and execution ID; never pass an execution reference to
`compozy__tool_artifact_read`.

## Read A Reference In Parts

`compozy__skill_view` returns the complete file by default. For a long reference, read less:

1. Call `compozy__skill_view` with `name`, `file` and `outline: true`. The result has the headings and their sizes, without the text.
2. Call it again with `section` set to one heading. The result has that heading and its subsections.

Read a file in full when a rule says "in full".

## Result views and discovery

### The selector

| Input         | Type   | Values            | Default   | Present on                |
| ------------- | ------ | ----------------- | --------- | ------------------------- |
| `result_view` | string | `compact`, `full` | `compact` | every tool that has views |

`result_view` changes only what is returned. It never changes what the tool does, its risk class, its
approval requirement or its permission match.

## Management-Surface Exceptions

Keep these on operator CLI, HTTP, or UDS surfaces unless CompozyOS explicitly exposes a scoped tool:

- daemon lifecycle, sockets, host/port, provider bootstrap, and destructive repair
- creating, stopping, or mutating arbitrary sessions outside scoped authority
- MCP OAuth login/logout and browser-based auth
- trust roots, raw secrets, OAuth credentials, provider API-key bindings, PKCE material, and MCP auth secrets
- cross-session terminal-state mutation

Read-only inspection tools may exist for these domains. Do not invent a mutating tool call.

## Consent And Trust Rules

- An agent cannot give consent to itself. `compozy__mcp_allow` always needs operator approval, including in `approve-all`.
- CompozyOS does not start an MCP server that waits for consent.
- Extension install, update, removal and publish need the approval that the descriptor states. Do not repeat a failed install before the local state changes.
- `marketplace.catalog.base_url`, OAuth sign-in, trust roots and raw secrets belong to the operator.
- Reads show the names of environment keys, never their values.
- Use `compozy__skill_search` and `compozy__skill_view` in a managed session. Do not read skill files directly.

## Families

| File                                         | Read it before you                                                                                            |
| -------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| `references/tools-and-skills-results.md`     | approve a call from the operator CLI, declare tool presentation, or act on a `result_view` error.             |
| `references/tools-and-skills-marketplace.md` | search, install, configure or sign in to Marketplace extensions and their MCP servers.                        |
| `references/tools-and-skills-mcp.md`         | give consent to an MCP server, repair missing MCP tools, or copy a runtime server to CompozyOS.               |
| `references/tools-and-skills-skills.md`      | find which skill is active, manage skill sources and exposure, or use slash commands and session tool grants. |

The native tools are in the index `references/native-tools.md`. Read it before you select a tool or a CLI fallback.
The operating rules of the terminal stay in `references/terminal.md`.
