# Tools And Skills: MCP Servers

Read `references/tools-and-skills.md` first. It has the safety rules and the list of families.

## External MCP Declarations

See [Tool approvals and hooks](extension-authoring.md#tool-approvals-and-hooks) for editable fields, payments, idempotency keys and approval events.

External MCP declarations in user, personal-profile, workspace and workspace-profile config or
`mcp.json` feed the same hosted catalog. See [MCP Activation And Consent](#mcp-activation-and-consent)
for which sources are admitted, when open sessions see a change, and how to repair a missing tool.
Providers with session MCP disabled receive no tools. Direct stdio sidecars reload on launch
configuration changes at the next message as well; remote HTTP/OAuth require hosted MCP.
Workspace/profile isolation and delegated `mcp_servers` allowlists still apply.
Server allowlists use logical declaration names; allocated runtime names remain tool/routing identities.
Ready never overrides a denial.

## MCP Activation And Consent

**Consent comes from where a server is declared.** These are admitted without another step:
servers added through CompozyOS at any scope (Settings, `compozy mcp import`, agent create), servers in
operator-owned files under `$COMPOZY_HOME` (user and personal-profile `mcp.json`/`config.toml`),
servers of an enabled extension, and copies made with Copy to CompozyOS. A server declared in a file
under a workspace root (`.compozy/mcp.json`, project `config.toml`, `.compozy/profiles/<p>/…`, or an
agent or skill sidecar under the project) and changed outside CompozyOS **waits for approval**. A
waiting server is listed as metadata only; CompozyOS never starts, connects to, discovers, probes or
signs in to it. CompozyOS writes at workspace scope record the approval for the committed definition;
if that record fails, the write returns a warning and the server stays waiting.

- Approve with `compozy mcp allow <server> --workspace <ws>` (the CLI reads the current definition and
  sends its digest), `--digest <d>` to pin the definition you inspected, or `compozy__mcp_allow`
  with `definition_digest` from `compozy__mcp_list`. The native tool always requires operator
  approval, including in `approve-all`; an agent cannot grant itself consent. Revoke with `--revoke` / `decision: "revoke"`;
  the tools stop working on the next call. The HTTP/UDS route is
  `PUT|DELETE /api/settings/mcp-servers/{name}/approval`.
- An approval binds one (profile, workspace, server name) and one definition digest. Any change to
  the definition's non-secret fields (command, args, `cwd`, home choice, URL, env and header keys and values,
  Vault reference identities, OAuth registration) returns it to waiting. Rotating a value behind the same
  Vault reference does not.
- `GET /api/settings/mcp-servers` items carry `approval{required,state,definition_digest,reason}`
  (`state`: `not_required`, `waiting`, `allowed`; `reason`: `new` or `changed` while waiting) and
  `callable_in_sessions`. A stdio item also carries `launch{folder,folder_error,home,home_folder}`: the
  folder in which the server starts and the home that it gets (`home`: `isolated`, `operator` or `custom`).
  `compozy mcp allow` prints both before the approval, and `compozy__mcp_list` rows carry them.
- `tools.policy.external_default` applies only to sources without consent: project servers waiting
  for approval. `enabled` admits them; `disabled` (default) and `ask` keep them waiting and never start
  them. `ask` still prompts per call for consented sources. Dynamic tools stay denied.
- Blocked calls name the repair: `source_disabled` "`<server>` is waiting for approval in `<ws>`.
  Allow it in Settings → MCP servers." or "`<server>` was removed from CompozyOS"; `mcp_auth_required`
  "`<server>` needs sign-in. Sign in to `<server>` in CompozyOS (Settings → MCP servers)."

**Changes apply on the next message.** Adding, enabling, approving or signing in to a server, or
installing or enabling an extension, makes its tools callable in sessions already open, from their
next message. Removing, disabling, revoking or signing out withdraws the tools on the next call. At
prompt admission CompozyOS compares the session's activation fingerprint (the advertised MCP and
extension tools, `runtime_mcp` mode, and for runtimes that read their own servers only at start,
their runtime-server definitions). When it changed and the runtime has not refreshed itself, the
session reloads its native runtime before the message, keeping history. A turn in progress is never
interrupted. Health-only failures never trigger a reload. Each attempt emits
`session.mcp_reloaded{outcome,added,removed,reason}`:

- `applied`: the native session loaded with the new tools;
- `replayed`: the native load failed and the conversation continued from the transcript;
- `failed`: no runtime could start. The prompt is refused before acceptance with
  `409 session_mcp_reload_failed` (`retryable: true`, `provider_error`, `client_message_id`). Send it
  again; the next message retries. There is no separate reload operation.

The same refusal applies if hosted MCP misses its bind deadline or cannot project tools while
starting a session's first or idle-released runtime. The message was never accepted, and sending it
again retries the bind. A bind without a pending MCP change does not emit `session.mcp_reloaded`.
Other agents, and Claude or Codex behind a custom command, continue without the tools. The transcript
then has `transcript_marker.tools_unavailable`, and the next message loads the tools again.
If the provider itself does not start, the refusal is `409 provider_start_failed` (`retryable: true`,
`provider_error`). Retry the same message, or select another provider.

`session.mcp_changed` carries the new `mcp_summary{usable,attention,pending_reload}` for open
sessions; the single-session payload has the same `mcp_summary`.

`expired` with `token_present: true` and `refreshable: true` means the credential can renew.
Offer sign-in when the credential needs a new OAuth grant.

**Turn one configured server off or on** in Settings → MCP servers or with
`compozy mcp disable <name>` / `compozy mcp enable <name>`. Use the exact `--scope`, `--workspace`,
`--profile`, and `--owner extension:<installed-name>` selectors for the declaration. When names
repeat in one scope, pass the declaring path as `--definition-source`. HTTP and UDS use
`PUT /api/settings/mcp-servers/{name}/enabled` with the same query selectors as authentication,
the optional `definition_source` selector, and `{"enabled": false}` or `{"enabled": true}`. Manual `config.toml` and `mcp.json` definitions
accept `disabled`; definitions that omit it are on by default. Turning a server off keeps its
definition, credentials and approval. CompozyOS skips connection, discovery, checks and renewal for
that server. `compozy__mcp_list` exposes `disabled`, `compozy__mcp_status` reports `state: "off"`,
and `compozy__mcp_auth_status` includes `status.disabled` alongside the redacted credential state.

**Derived sessions follow the current server set.** Forks, continues, provenance and recovery
sessions inherit the current admitted servers of their own profile and workspace. A child inherits
unless its spawn or a hook named an MCP list; a hook can narrow but never widen. A child stays
inside the parent's ceiling recorded at spawn, and a child in another workspace or profile never gets
servers its parent did not have. Naming a server without naming its tools admits all of that
server's tools. Extension tools follow the same inherit-or-list rule. Always-on instances without an
authored list inherit. `permission_policy.mcp_servers` on public lineage reports the effective list.

**Diagnose a missing MCP tool** with `compozy__session_mcp_list` (CLI `compozy session mcp <id>`,
HTTP `GET /api/workspaces/{ws}/sessions/{id}/mcp`). It lists every configured server of the session's
scope, including waiting, signed-out and excluded ones, with a repair reason. `needs_sign_in` → run
the sign-in flow above; `waiting_approval` → allow it; `off` → turn it back on in Settings;
`not_available` → the session's restriction
excludes it (start a session without that restriction); `applies_next_message` → send the next
message.

**Catalog discovery runs in the background.** A new hosted session binds with the tools already
available. Session MCP rows report pending discovery, timeout, and unreachable-server reasons.
A successful refresh publishes the changed catalog to bound proxies. HTTP subscriptions and
stdio notifications invalidate the affected server's listing. When a server has no live
`tools/list_changed` subscription, background refresh runs only while an authorized session
is bound. Sessions share one refresh per server and credential binding. The interval is at
least 60 seconds, or the server's `ttlMs` hint if it is longer. Without a hint, it is two
minutes. Until the next successful refresh, these servers can show an older catalog. An
unchanged listing reuses the existing descriptors and projection. Stdio backoff is visible
in a runtime check's diagnostic.

Use `compozy session mcp check <id> <name> [--owner extension:<name>]` to retry one server.
The session POST route is `/api/workspaces/{ws}/sessions/{id}/mcp/servers/{name}/check`;
`owner` defaults to `manual`. It returns refreshed session MCP availability, performs discovery
only for that effective server, and never restarts the agent. Waiting, restricted, or needs-sign-in servers stay
unprobed. An off server returns `off` without making a request to it. A recovered server that needs
activation reports `applies_next_message`.
Settings can retry one item with `compozy mcp check <name>` or
`POST /api/settings/mcp-servers/{name}/check` with the same
`scope`, `workspace_id`, `profile`, and `owner` selectors as authentication. It returns the item
with `runtime_status`, including `state: "off"`, `probe: "skipped"` and `reason: "server_disabled"`
for an off server. A successful check refreshes the selected server's session catalog and clears its
previous discovery failure. These check routes deny app tokens and preserve consent requirements.
Session rows expose `scope`, optional `workspace_id`/`profile`, `transport`, and `source.kind`.
Only `waiting_approval` rows expose the definition preview (`command`/`args`/`url`, `source.path`)
and `approval{reason,definition_digest}`. Preview text is redacted; URLs omit userinfo and mask
all query values. App-token reads omit the preview entirely. Checks bypass tools/list caches,
retain last-known-good tools on failure, and publish changed session summaries without a reload.
Invalid checks return 400, unavailable checks 503, and client-canceled checks 499.
Settings items expose the declaration file as `definition_source` when available.

Use the canonical ID returned by tool discovery in approvals and policy selectors. A tool such as
`_dd_gff` can appear as `mcp__<server>__raw__x<base32>`. The original name is sent to the server on
each call, and `mcp__<server>__*` covers both encoded and ordinary IDs. A ready server can have a
runtime diagnostic for names that could not be normalized or IDs shared by multiple tools.

### Registry and server status

Use `GET /api/tools?view=summary` for a picker. It omits schemas, schema digests, and output views.
Use `view=full` or `compozy tool list -o json` for complete descriptors. Send the previous ETag
in `If-None-Match` to reuse an unchanged response in the same scope.

`GET /api/settings/mcp-servers?status=cached` returns configured rows while a shared probe refreshes
old observations. Read `runtime_status.observed_at` for the last observation and `checking` for a
pending probe. Use `status=live` or the Check action to wait for a fresh result. The default remains live.
The first `compozy mcp list --compozy-only -o json` call waits for live status.
Use `compozy mcp auth status` without a server name to read authorization details without waiting for tool discovery.
The definition lookup for `compozy mcp allow` also requests cached runtime status.

### Runtime MCP Inventory

Each runtime CLI (Claude Code, Codex, Gemini CLI, OpenCode, Kimi CLI, Qwen Code, GitHub Copilot CLI,
Cursor Agent, Antigravity, Pi) can load its own MCP servers from its own files. CompozyOS lists them
read-only: `compozy mcp list [--runtime <id>] [--workspace <ws>] [--compozy-only|--runtime-only]`,
`compozy__mcp_list`, `GET /api/settings/runtime-mcp-servers`. Runtime IDs are `claude`, `codex`,
`gemini`, `opencode`, `kimi-cli`, `qwen-code`, `copilot`, `cursor`, `agy`, `pi`; Pi-based providers
share `pi`. Rows report name, scope, transport, source file, whether the runtime enables or approves
it, `also_in_compozy`, `copyable`/`copy_blocked_reason`, and env/header key names, never values.
The reader parses files only. It never runs the runtime, connects to servers or reads keychains, so
runtime sign-in state is `unknown` outside a session. An unparseable or oversized file marks only
that runtime `read_state: "unreadable"`. Session status reads the runtime's files from the session's
own provider home and working directory. Antigravity's inventory source is
`.gemini/config/mcp_config.json`; its optional HTTP MCP transport requires Google's
`--process-per-session` runtime option, and CompozyOS keeps the default stdio transport for hosted
native tools.

CompozyOS never edits runtime files. To manage a runtime server in CompozyOS, copy it:
`compozy mcp import <runtime>/<server> [--scope user|profile|workspace] [--workspace <ws>] [--name <n>]`,
`compozy__mcp_import`, or `POST /api/settings/runtime-mcp-servers/{runtime}/{name}/import` (escape
`:` in names). Only stdio (command, args, `cwd`, literal env) and streamable HTTP (URL without query,
literal headers, OAuth registration) definitions copy, with the tool limit of a Codex server. A stdio copy
gets its own home: set `home_policy` to `operator` when the server needs files or sign-ins of the operator. Literal values become Vault secrets; OAuth
tokens are never copied, so sign in again in CompozyOS. Plugin, claude.ai connector, built-in and
managed sources, SSE/WebSocket, header helpers, env passthrough, per-tool filters, URL query
strings and runtime-specific OAuth clients are refused with the reason. The runtime keeps loading
its own copy.

`[providers.<id>] runtime_mcp = "off"` stops a runtime from loading its own servers in CompozyOS
sessions, from each session's next message. Only `claude`, `copilot` and `qwen-code` accept it;
others fail `runtime_mcp_unsupported`. Claude reports the switch unavailable while a machine
`managed-mcp.json` exists. See `references/configuration.md`.
