# Agent Definitions

## Contents

- Files and precedence
- Minimal AGENT.md
- Fields
- Unrestricted workspace access
- Tool grants
- Providers and MCP
- Fleet reads
- Lifecycle reads and mutations
- Setup workflow
- Provider aliases and settings apply
- First-run verification of an always-on agent

## Files And Precedence

CompozyOS agent definitions live in AGENT.md files with YAML frontmatter and a Markdown prompt body. User-authored global agents live under $COMPOZY_HOME/agents/<name>/AGENT.md; workspace agents live under <workspace>/.compozy/agents/<name>/AGENT.md. Agents from enabled published extensions participate as global candidates; agents from active development links participate only in the linked workspace. Both keep their extension-local AGENT.md as the effective authored definition.

Runtime configuration starts from $COMPOZY_HOME/config.toml, then workspace configuration can overlay it with <workspace>/.compozy/config.toml. Agent-local skills and MCP sidecars are resolved after the effective agent definition is chosen.

Workspace definitions shadow same-name global definitions; CompozyOS never merges them. Structured reads expose `origin`, `workspace_id`, `skills`, and `definition_digest`, so use the daemon result instead of guessing precedence from paths.

To change only `permissions` (or `provider`, `model`, `reasoning_effort`, `speed`, `fallback_chain`) of a bundled,
extension, or global agent, the operator adds `[agents.overrides.<name>]` to a `config.toml` layer
instead of copying its AGENT.md; the prompt, appearance, and other fields keep tracking the source.
The override applies to whichever definition wins for that name, layers merge per field, and session
runtime selections and `[roles.<role>]` routes still win for the fields they set. Reads keep the
authored values and report the result in `effective_runtime` with source `config_override`. An override
`fallback_chain` replaces the whole authored chain (`fallback_chain = []` clears it) and is the chain
session starts, the first prompt bind of an unbound session, `--route` continuations, forks, and
resumes use; reads report it in
`effective_runtime.fallback_chain` with `sources.fallback_chain`. The table
is operator-only: `compozy__config_set`/`compozy__config_unset` refuse it with
`config_trust_root_forbidden`, and `compozy config set` inside an agent session refuses the scalar
fields with `agent_override_operator_only`. `compozy config set` does not accept
`agents.overrides.<name>.fallback_chain` for any caller (unsupported config path), so the chain is set
only by editing `config.toml`. Never ask an agent to raise its own level.

## Minimal AGENT.md

    ---
    name: general
    provider: claude
    model: claude-sonnet-5
    reasoning_effort: max
    permissions: approve-all
    ---
    You are a reliable software engineering agent.

The prompt body is required. CompozyOS rejects an agent definition with no prompt.

## Fields

- name is required. Outer whitespace is trimmed, and the result must match `^[a-z][a-z0-9_-]{0,105}$`: start with a lowercase ASCII letter, then use lowercase ASCII letters, numbers, hyphens, or underscores; the maximum length is 106 characters. Filesystem-loaded agents must also match the directory name.
- provider, model, reasoning_effort, speed, acp_options, and command can be omitted when defaults supply them.
- reasoning_effort is `none|minimal|low|medium|high|xhigh|max|ultra`; a session override wins over AGENT.md, which wins over the selected curated model's default effort. Empty after that cascade keeps the provider/adapter default.
- speed is `normal|fast`; prompt and durable session selection override AGENT.md. Each acp_options entry requires `id` and exactly one of `value_id` or `bool_value`.
- tools grants exact ToolIDs or namespace-prefix wildcard patterns.
- toolsets grants named ToolsetIDs such as compozy\_\_catalog.
- deny_tools narrows grants.
- permissions must be one of deny-all, approve-reads, approve-edits, auto, or approve-all. It sets static tool policy and the ordinary session cross-workspace boundary; see references/native-tools-workspaces.md (Workspace Boundary).
- `workspace_access` accepts only omission (default) or `unrestricted`; see Unrestricted Workspace Access below.
- category_path is display-only hierarchy and must be an array.
- mcp_servers declares per-agent MCP servers.
- session_env maps environment names to `env:NAME` or `vault:path` references, optionally expressed
  as `{ ref: "env:NAME", required: false }`. Shorthand references are required. Agent declarations
  override provider declarations by name; literals and reserved `COMPOZY_` names are rejected.
  Missing required values fail launch, while missing optional values are omitted with a diagnostic.
  This also applies to native-CLI agents and their terminals without changing provider login ownership.

Do not use categories or slash strings for hierarchy. They are not runtime semantics.

## Unrestricted Workspace Access

`workspace_access: unrestricted` lets sessions of one agent read and act on every workspace, the
User scope, and every profile, the way the operator does. It exists for always-on agents that live in
the operator's home. It is the only grant vocabulary in CompozyOS (User Scope Work ADR-003, which
supersedes cross-workspace ADR-007 §1 for this one field); there is no grants table, config section,
or grant-management tool.

    ---
    name: companion
    workspace_access: unrestricted
    permissions: approve-reads
    ---

- **Operator-authored only.** Set or raise it through the Web agent editor, HTTP/UDS agent routes
  without agent credentials, or a file edit (there is no CLI flag). Agent-authored writes (`compozy__agent_create`, agent update
  tools, HTTP with agent headers) that set or raise it fail with `403 workspace_access_operator_only`.
  Omit `workspace_access` from `compozy__agent_create` to use the default workspace access.
  Marketplace and extension definitions cannot ship it: the loader drops the field with diagnostic
  `workspace_access_untrusted_source`. Never ask an agent to grant itself access.
- **Effective per session.** The daemon resolves `effective_workspace_access` (`""` or
  `unrestricted`) once at session start and never changes it for that session; resume keeps it.
  Operator-originated sessions get the definition's value. Every agent-originated creation (spawn,
  subagent, `compozy__session_create`, HTTP with agent credentials, automations, and loop runs
  an agent authored) gets the minimum of the authenticated creator's effective grant and the
  definition. Caller-supplied parent or provenance fields never count as the creator.
- **Deferred execution.** Automation jobs and triggers, and Loop runs persist a
  `grant_ceiling` when authored. An agent edit of an executable field (prompt, target, agent,
  schedule, inputs) narrows it; restarts and retries keep it. Records created before this release have
  no ceiling until an operator saves them again.
- **Orthogonal to tool risk.** `permissions` still governs destructive tools and approvals. The grant
  only removes the workspace-axis and profile-axis boundaries. Hooks (`tool.pre_call`) still run
  first and can deny or narrow granted calls.
- **Audit and visibility.** Every grant-authorized decision appends `workspace.access_granted` with
  source `agent_grant`, the acting session and profile, target kind (`workspace`, `user`, or
  `aggregate`), target workspace, and target profile. Session payloads expose
  `effective_workspace_access` (request `result_view: "full"` on native session reads); the Web shows an **Unrestricted** badge; `compozy agent info <name>`
  prints `workspace_access`.
- **Soft boundary.** A process inside a session can call the daemon without agent headers, and
  provider filesystem tools reach every file the OS user can. The grant is an authority statement for
  CompozyOS surfaces, not a sandbox.

Authority matrix (HTTP, UDS, and native tools enforce the same rules):

| Surface                                                                    | Operator | Ordinary agent                                                     | Agent with `unrestricted`            | App token         |
| -------------------------------------------------------------------------- | -------- | ------------------------------------------------------------------ | ------------------------------------ | ----------------- |
| Own workspace or own User scope                                            | allow    | allow                                                              | allow                                | per route         |
| Another workspace, or User from a project                                  | allow    | permission mode + consent                                          | allow, audited                       | per route         |
| Another profile (`profile=`, `all_profiles=true`, a session id in it)      | allow    | reads: permission mode + consent; writes: denied                   | allow, audited                       | per route         |
| All-projects aggregates                                                    | allow    | reads: permission mode + consent; writes: `403 agent_scope_denied` | allow, audited (`aggregate`)         | new routes denied |
| Window, desktop, layout tools on project partitions and own-profile `user` | allow    | own workspace only                                                 | allow, audited                       | per route         |
| Reserved `global` partition, other profiles' partitions                    | allow    | denied                                                             | denied                               | denied            |
| Presence leases, notification receipts and acknowledgements                | allow    | denied                                                             | denied                               | per route         |
| Set or raise `workspace_access`                                            | allow    | `403 workspace_access_operator_only`                               | `403 workspace_access_operator_only` | denied            |
| Tool-risk approvals                                                        | n/a      | per `permissions`                                                  | per `permissions`                    | n/a               |

"Permission mode + consent" means `approve-all` allows, `approve-reads` asks the operator at the
native-tool seam (and honors an `allow_session` answer at every seam), and `deny-all` never crosses.
An operator's "Always allow" on a read prompt is stored as a revocable tool approval scoped to the
agent, tool, and target workspace or profile (`access_scope`), so later reads of that scope by the
agent do not ask again; writes keep the per-session answer, and agents cannot create the grant.
Since issue #1169 (owner decision 2026-11-03, superseding the part of User Scope Work ADR-003 that
kept profiles and aggregates out of `approve-all`), an `approve-all` session reads other profiles
and All projects as the operator would; changing another profile, or writing through an aggregate
route, still needs `unrestricted`. Content an agent reads outside its own workspace or profile is
secret-redacted at the dispatch boundary; see `references/native-tools-workspaces.md` (Workspace Boundary).

Work a granted agent creates in profile P is owned by P. Older daemons reject AGENT.md files that
contain `workspace_access` (strict decode), so upgrade every daemon that reads the file first.

## Tool Grants

Do not add `compozy__bootstrap` or `compozy__catalog` only for discovery. Leaving `tools` and
`toolsets` empty means the agent has no agent-local allowlist; hosted MCP then projects the full
availability-gated callable catalog subject to runtime policy, denylists, session lineage, and
approval gates.

Keep frontmatter grants narrow and intentional. Add `tools` or `toolsets` only when the agent should
be limited to that explicit runtime surface.

## Managed Bundled Agent

CompozyOS ensures one managed agent definition exists on first boot and during `compozy install`:

- `general` — the default public general-purpose agent (`defaults.agent`). It is the agent operators see in public agent lists and the workspace sidebar unless a workspace-local `general` overrides it.

It is recreated only when missing; operator edits are preserved.

## Reserved Background-Role Identities

`coordinator` remains a reserved name (retired as an active background role in CompozyOS v0.8.5)
so legacy references never collide with user-authored agents. Do not create, update, rename,
duplicate, or bundle-materialize that name. Every authoring surface returns `agent_name_reserved`
and leaves the filesystem and catalog unchanged. `general` is not reserved; it remains the editable
managed public agent described above.

Active background routing lives under `[roles.auto_title]` (saved `[roles.coordinator]` blocks in
`config.toml` are tolerated and ignored without rewriting the file). A non-empty session-role
`agent` selects an authored definition; it does not customize an embedded builtin prompt. Read the
effective projection with `compozy roles list` or `compozy roles show <role>` before diagnosing
provider or model behavior.

## Providers And MCP

Built-in provider names include claude, codex, gemini, opencode, copilot, cursor, kimi-cli, qwen-code, and pi. Provider config can supply launch command, default model, API key environment, and provider-level MCP servers. Any other ACP CLI runs as a custom `[providers.<id>]` entry with its own `command`. The retired built-ins hermes, openclaw, blackbox, cline, goose, junie, kiro, openhands, qoder, mistral, groq, and minimax still resolve from a saved configuration with a `provider.retired_builtin` daemon-log warning whose `replacement` field holds the exact `[providers.<id>]` entry; declaring that entry silences it.

For standard ACP providers, CompozyOS applies model, replaces the option snapshot, applies Reasoning and Fast, then applies remaining ACP options in stable ID order, refreshing and revalidating after every response. Cursor resolves logical model plus option values to a private launch alias and replaces the process when that binding changes. Empty effort sends no RPC; explicit `none` does when advertised. Unknown or unsupported values fail; CompozyOS never falls back silently.

Providers that accept only remote MCP servers over ACP set `session_mcp_transport = "http"` (the `copilot` built-in does): CompozyOS serves each per-session stdio MCP server on a loopback endpoint with a per-session bearer token and closes it with the provider process. `approve-all` selects Copilot's `allow_all = on` option, and Copilot's Autopilot mode counts as unrestricted, so both require `approve-all`.

Per-agent MCP servers load from AGENT.md or an agent-local mcp.json sidecar. The Tools sheet's **Add MCP server** action and the additive `mcp_servers` create/update payload write only the sidecar; existing frontmatter keeps loading. Omitted or empty additions preserve all servers unless the update requests removal. Sidecar entries replace same-name frontmatter servers.

Detach each saved server with `compozy agent update <name> --remove-mcp-server example`. Repeat the flag as needed.
HTTP and UDS updates accept `agent.remove_mcp_servers`. Check `can_remove_mcp_servers` on the agent before an update.
A removal deletes that name from both sources and keeps Vault credentials. Do not attach and remove the same name together.

Attach an existing configured server using `{"name":"example","reference":true}`. The sidecar retains that name reference, resolves the current scoped definition at launch, and reports `broken_reference` when the configured server disappears. A broken reference prevents launching that connection; it does not silently retain a copy. `compozy agent create|update --mcp-server example` attaches the same reference. Do not use allowed-tool patterns to attach servers.

Managed `compozy__agent_create` calls may define new servers or attach configured names; credentials must use explicitly shared `vault:mcp/shared/` refs. Plaintext credential fields are operator-only HTTP/UDS inputs. If the needed credential is absent, the operator creates it in Vault or uses the Tools sheet.

For an operator-authored new definition, send `name` plus `command`/`args` for stdio or `transport: "http"` and `url` for remote HTTP. Header credentials use write-only `secret_header_values` or explicitly shared Vault refs in `secret_headers`; stdio credentials use `secret_env_values` or explicitly shared `secret_env` refs. Values are stored in Vault during save and never written to agent files or returned by reads. Credentials remain in Vault after a connection is replaced or an agent is deleted, because duplicated agents and explicit bindings can reuse them; remove unused credentials explicitly in Vault. Package- and extension-owned definitions remain read-only. Use provider-level MCP when every agent for that provider needs the server; use agent-level MCP when one agent needs it.

## Fleet Reads

`compozy agent info <name> -o json` and `GET /api/agents/{name}` include effective
`session_env_status` metadata under `effective_runtime`: reference, source, presence, and whether
the declaration is required. These reads never resolve Vault plaintext. The Web Configuration
tab displays the same metadata; unrelated Settings edits preserve authored environment maps.
`effective_runtime.policy_excluded_acp_options` lists the inherited unrestricted ACP options a new
session drops under its permission level; `effective_runtime.acp_options` still reports them.

Use `GET /api/agents/catalog?workspace=<ref>&profile=<name>` over HTTP or UDS when a workspace fleet needs an exact `name` filter, server-owned search, category/status filters, cursor pagination, or exact per-agent session metrics. Keep the same `name`, `q`, `category`, `status`, and `limit` when following the opaque `page.next_cursor`.

Omit `workspace` for Global. Definitions use the acting profile's shared resource resolution;
session metrics aggregate visible sessions by agent name across all projects and no-workspace
work. Project-local definitions are not merged into the Global list. A workspace selector still
narrows both effective definitions and metrics. Keep the same profile while following a cursor.

When `sessions_available` is true, each result's `sessions` object covers every visible retained session for that scope and agent name. It reports `total`, currently `active`, terminal `failed`, summed `runtime_seconds`, and `last_activity_at`. Runtime spans creation to the current read for active sessions and creation to the last persisted update for stopped sessions. Failed includes stopped sessions with a persisted failure or an `agent_crashed`/`error` stop reason. `last_activity_at` follows the session catalog's canonical activity timestamp.

`facets.total` and `facets.categories` describe the complete workspace-visible fleet before filters. `facets.active` and `facets.idle` are exact only when `sessions_available` is true. Otherwise, treat every omitted `sessions` value and metric as unavailable; do not infer zero, idle state, runtime, failure count, or last activity, and do not apply a client-side status filter.

## Lifecycle Reads And Mutations

Use structured CLI output for agent lifecycle work:

    compozy agent info <name> --workspace <ref> -o json
    compozy agent update <name> --workspace <ref> --expected-digest <digest> [overrides] -o json
    compozy agent duplicate <source> <new-name> --workspace <ref> [--scope global|workspace] [overrides] -o json
    compozy agent delete <name> --workspace <ref> --yes -o json

Create, update, and duplicate accept repeatable `--disable-skill <name>` flags. On update,
providing the flag replaces `skills.disabled`; pass `--disable-skill ""` to clear the list.
They also accept `--speed`, repeatable `--acp-option id=value`, and repeatable
`--acp-toggle id=true|false` for authored runtime defaults.

Create and update accept a repeatable, ordered `--fallback-route` that replaces the agent's
`fallback_chain`, and `--clear-fallback-chain` to empty it; omitting both keeps the current chain.
Keys are `provider`, `model`, `reasoning_effort`, `speed`, and `command`; `command` must be the last
key and takes the rest of the value verbatim (quote the whole flag value in the shell):

    compozy agent update reviewer --expected-digest <digest> \
      --fallback-route 'provider=claude,model=opus-4-8,command=CLAUDE_CONFIG_DIR=/Users/ada/.claude-work claude --acp' \
      --fallback-route provider=cursor,model=grok-4.6,reasoning_effort=high -o json

The `fallback_chain` frontmatter key holds the same route tables as `[[roles.<role>.fallback_chain]]`
(`provider` and `model` required; optional `reasoning_effort`, `speed`, `acp_options`, `command`,
`session_env`). Route environment declarations merge by name over the selected provider and agent
defaults. Use frontmatter or the typed HTTP/UDS route objects to author route `session_env`.
`compozy agent info` and `GET /api/agents/{name}` project it with `command_fingerprint` for routes that
set `command`. Invalid routes fail with a path such as
`agent "reviewer" fallback_chain[0].command: command is missing an executable`. Sessions a background
role launches with this agent run the role's chain, never the agent's.

`update` replaces the complete effective authored definition and requires the `definition_digest` from the last read. A 409 means the digest is stale: reload, reapply the intended change, and retry with the new digest.

When `--provider` selects a different underlying provider, `update` clears an omitted command, model, reasoning effort, and ACP options; equivalent built-in aliases and case variants keep those settings.

`duplicate` copies the whole authored directory on the daemon side, including soul, heartbeat, MCP, and other sidecars, then applies explicit AGENT.md overrides. The target must not exist. `delete` removes the effective authored directory but preserves session and event history. Deleting a workspace winner can reveal a same-name global definition; inspect `unshadowed_origin` in the response.

Extension AGENT.md definitions can be updated at their effective source using the same digest
check. Bundled edits survive restart while the shipped bundle is unchanged; an updated bundle can
replace them. Duplicate into an authored definition when the customization must be independent
of package updates. Package-owned agents cannot be deleted individually; disable the extension.

The matching daemon endpoints are `PUT /api/agents/:name`, `DELETE /api/agents/:name`, and `POST /api/agents/:name/duplicate`. No native update/delete/duplicate tool exists; use CLI or HTTP/UDS rather than inventing a `compozy__agent_*` mutation.

## Authored Context and Profiles

SOUL.md and HEARTBEAT.md authoring follows the effective definition's scope. A User-scope agent
needs no project placement: Instructions and Heartbeat can open from All projects. Revisions and
snapshots belong to the selected profile and agent, including when the agent runs in a project;
other profiles cannot reuse its history, rollback targets, or snapshots. A missing HEARTBEAT.md
reads as all day with all five context sources.

In HEARTBEAT.md, omit `preferences.active_days` for every day. Otherwise use a nonempty list
from `mon` through `sun`. Set `preferences.timezone` to an IANA name for weekday checks.
Each active or quiet window can specify `days`. Overnight windows use the start day.
`agents.heartbeat.allow_active_hours_preferences` controls these settings. A dry run reports
`outside_active_days` on excluded weekdays unless a scheduled job overrides the window.

Select the intended Profile for named-agent SOUL.md and HEARTBEAT.md operations. The CLI's global
`--profile` selector is forwarded by its common transport; the corresponding HTTP read, validate,
write, delete, history, rollback, status, and wake routes accept the optional `profile` query.
Omitting it retains `default`. Request bodies and CLI subcommands are unchanged.

History and rollback belong to the winning authored source path, so same-named agents in different
Profiles cannot read or restore each other's revisions. Session targets retain their persisted
Profile; an explicit status/wake session must belong to the selected Profile and agent. Managed
extension SOUL.md and HEARTBEAT.md sources remain protected from writes.

A managed write, delete, or rollback first stores text that changed outside CompozyOS as a revision
with actor kind `system`. Read `history` and roll back to that revision to restore a hand-written
file. If the text cannot be stored, the operation fails and the file stays unchanged.

A `SOUL.md` that still carries the retired memory-policy frontmatter key from an earlier release stays
valid: any value is accepted and ignored. `compozy agent soul validate` reports no diagnostic, the key is
never rendered into a session, and CompozyOS does not rewrite the file.

## Always-On Permission Level

- An always-on agent runs at the `permissions` set on its own definition, and `approve-all` stays
  `approve-all`. With no level on an always-on definition it runs at `approve-edits`; on-demand sessions use `[permissions].mode`
  without a permission-level rewrite. This holds for instances created by the operator or by an agent,
  and for main sessions resumed after an older release lowered them.
- Sessions an instance starts do not inherit its level. Each uses the `permissions` of its own
  definition, or `[permissions].mode`. A delegation that omits `permission_mode` or sets `inherit` gets
  that level; a lower `permission_mode` is kept; a higher one fails with `permission_escalation_denied`.
- An operator `[agents.overrides.<name>].permissions` counts as the level set on the definition.
- Only the level comes from the definition. Tool, skill, MCP server, and path ceilings still narrow
  descendants exactly as before. Provider built-in tools in triage stay read-only at every level; hosted tools follow the approved check-in policy.
- The level is read when a session starts and has no frozen ceiling, unlike `workspace_access`. A session
  that can write `.compozy/agents/<name>/AGENT.md` or the workspace `.compozy/config.toml` changes the
  level of the next start. Treat write access to those files as authority over the level.

## Hidden Triage

Hidden triage requires a confirmed read-only provider mode. Claude and OpenCode
use the verified `plan` mode; Codex advertises `read-only`. Mode choices may
arrive through ACP `configOptions` without a legacy modes list. The daemon
confirms a config-option selection before prompting. Other providers' modes
(including `agy` and `muse`) are not accepted without a verified read-only
contract and fail closed with `triage_unsupported` or native tool-policy
rejection. Operators can set `agents.heartbeat.triage_provider` (and optional
`agents.heartbeat.triage_models.<provider>`) to route hidden proactive checks to
a read-only-capable provider without changing the main session provider.

## Always-On Agent Memory

Always-on agent memory is partitioned by profile, definition origin, and agent name.
Agent-authenticated memory routes and native memory tools require a daemon-resolved
instance lineage for that agent; a manually started session with the same name is
not sufficient. Operator memory routes retain their explicit target selection.
Entries record the source workspace name, or `Global`. Document and history digests
use `sha256:<hex>`; pass the complete digest back when making a digest-checked edit.

## Setup Workflow

1. Set common defaults in $COMPOZY_HOME/config.toml.
2. Create $COMPOZY_HOME/agents/<name>/AGENT.md or workspace-local equivalent.
3. Keep frontmatter small and put behavior in the Markdown body.
4. Add only the toolsets and MCP servers the agent actually needs.
5. Reconcile desired config with runtime truth after config edits, using `compozy config reload -o json` when the daemon is running.
6. Validate with CompozyOS CLI/API rather than guessing from file shape.

If CompozyOS rejects the agent, inspect the name format, invalid permissions, empty prompt body, malformed mcp_servers, or a directory/name mismatch first. Use names such as `code-reviewer` or `code_reviewer`; names with spaces or uppercase letters are invalid.

## Provider Aliases And Settings Apply

Provider aliases are small built-in conveniences, not user-configured compatibility keys. `claude-code` resolves to the canonical `claude` provider; aliases such as `ai-gateway`, `vercel`, `kimi`, `glm`, `x.ai`, `grok`, `open-code`, and `qwen` resolve before launch. Config files must still reference canonical provider IDs, and the removed `providers.<id>.aliases` key is rejected.

Settings writes are governed by the config apply lifecycle. Provider model-only changes are live; provider command/auth changes remain restart-required. After config edits, inspect `lifecycle`, `applied`, `next_action`, `active_generation`, and `apply_record_id` in the command response or `compozy config apply-history -o json`.

After `compozy provider auth login <provider>`, read `compozy provider list` or Settings to check the daemon's verdict. The CLI reports its local result and asks the running local daemon to probe providers with an `auth_status_command` or ACP readiness check. An `authenticated` daemon result clears cached startup failures and retries earlier live model discovery failures in the checked profile. Each workspace/profile still checks its own credentials.

For sign-in outside CompozyOS, refresh the daemon's verdict with `compozy provider auth status <provider> --remote`. This returns the daemon's payload from `POST /api/providers/:provider_id/auth/probe` through the configured client target. The route runs non-interactive probes only. Plain `status` uses the local daemon for native status commands when reachable (`probe_source: daemon`) and reports `probe_source: local` for in-process probes. `--local` forces an in-process probe.

After it starts, the daemon checks each installed `native_cli` provider that has an `auth_status_command` once in the background, two at a time. `compozy provider list` then reports `authenticated` (or `needs_login`) with `last_probe_at` without a manual probe.

Claude's default `claude auth status` JSON is supported directly: only a valid
`loggedIn: true` with exit zero permits authentication, while `false` requires
native login. Invalid or missing verdicts remain unknown and error classifications
retain precedence. Structured status output retains only the verdict, excluding
account and organization details from probe responses and diagnostics.

## Identity and kind

Create supports `display_name` (80 characters), `description` (280), `kind` (`on_demand` by default or `always_on`),
and an open `appearance` object. `compozy__agent_create` accepts these fields; agent reads include `label`,
`kind`, authored `appearance`, and `resolved_appearance` (pass `result_view: "full"` on native reads for authored and resolved appearance). The label falls back to the humanized slug.
A generated appearance uses `{version:1, avatar:"generated", seed:<slug>, generation:1, color:"#7c5cff"}`.
Icon and emoji forms use `avatar:"icon", icon:<Lucide slug>` or `avatar:"emoji", emoji:<one emoji>` with a color,
plus optional `background:"none"` to drop the tinted plate (`"plate"` or unset keeps it). Every write needs
`version:1` and a `#rrggbb` color. Unsupported saved appearance never fails a read: it resolves to the default
face with an `agent_appearance_invalid` diagnostic, survives unrelated edits, and is replaced by the next valid save.
Duplicate drops it, so the copy gets the default face seeded by its new name; an explicit appearance
override on duplicate is still validated.

Kind is fixed at creation. Use `compozy agent duplicate <source> <name> --kind on_demand` to choose another kind.
Changing it through update returns `agent_kind_immutable`. PUT preserves omitted identity fields and ignores
`label` and `resolved_appearance`. `GET /api/agents/catalog?group=agent` groups identical slug and digest
across authorized scopes, with `items`, `scopes`, `active`, and `next_cursor`; label search uses `q`.
Extension AGENT.md files use the same keys; installing an extension never creates an instance.
Bundled on-demand built-in agents ship a bare gray Lucide icon (`background:"none"`, color `#8a8f98`); bundled
always-on agents ship no `appearance` and keep their generated face, like every always-on agent. The bootstrap
`general` agent resolves the same kind of icon (`sparkles`) while its AGENT.md has no `appearance`, so an existing
install changes face without its file being rewritten. The CLI sets the plate with `--appearance-background none|plate`.

v0.5.3 removed `stays_on` input compatibility. Use `always_on` in AGENT.md,
`--kind`, HTTP/UDS create/update/duplicate and native creation. Old input fails with
`agent_kind_invalid`: "agent kind must be on_demand or always_on (stays_on was renamed to always_on in v0.5.1)".
Persisted `[agents.stays_on]` tables migrate on load to `[agents.always_on]`. Canonical keys
win conflicts; original values and source text are retained as inactive comments. Persisted
AGENT.md files with `kind: stays_on` migrate when loaded from any discovery root.
Writable user-owned scalar layouts update only the kind value. Extension packages are never
edited. Read-only files and unsupported edit layouts still decode as `always_on` and log guidance
to update the source. v0.6.1 rejected these files, which could stop CompozyOS from starting;
v0.6.2 restores the migration. A later release removes this persisted-file shim.
CLI/native `agents.stays_on.*` paths still fail with replacement guidance; public creation,
update and duplicate inputs still reject the retired kind. Database rows already migrated in v0.5.1.

## Always-on approval authority

Always-on lineages cannot create or revoke durable tool approval grants through
native tools, HTTP or UDS. An operator manages these grants. This restriction
also applies to descendants without an instance ID and is independent of the
permission level and `session_approval` setting.

## Permission levels and reviewer status

The `permissions` agent field and `[permissions].mode` accept `deny-all`,
`approve-reads`, `approve-edits`, `auto` and `approve-all`, in increasing order.
An unset always-on definition uses `approve-edits`; provider built-in tools in triage remain read-only.
The app labels the levels Ask before every action (`deny-all`), Ask before changes
(`approve-reads`), Accept edits (`approve-edits`), Auto-review (`auto`), and Full access
(`approve-all`); use the wire value in files, config, and calls.
On-demand children resolve their own definition or settings level.

| Level                       | Claude                                  | Codex                                    |
| --------------------------- | --------------------------------------- | ---------------------------------------- |
| `deny-all`, `approve-reads` | Existing read-only candidates           | `read-only`                              |
| `approve-edits`             | `acceptEdits`                           | `workspace-write`                        |
| `auto`                      | Declared and advertised `auto` reviewer | Declared and advertised `agent` reviewer |
| `approve-all`               | `bypassPermissions`                     | `agent-full-access`                      |

`approve-all` alone selects the unrestricted mode, also Copilot `allow_all = on` and the `auto` mode advertised by Google Antigravity's CLI; an agent's explicit
`mode` or `allow_all` selection wins, and a narrower session level drops it. The retired
`permissions.provider_full_access` key is ignored and removed from config files on load (backup:
`config.toml.retired-keys.bak`); use `permissions.mode`.
If a provider does not uniquely advertise a `mode` config option, Full access skips the unrestricted
startup selection. Later runtime changes may retain that same skipped intent without applying it;
new mode selections still require a unique advertisement. Advertised options require supported
values and confirmation.

Reviewer declarations use `[providers.<id>].reviewer_mode` in global or profile
configuration. Workspace declarations are ignored with a diagnostic. Unrestricted
modes cannot be reviewers, except verified builtin provider/mode pairs.
If the current provider mode does not confirm the declared reviewer, session status
reports `effective_permissions: approve-edits` and `permission_mode_degraded: true`.
Read `compozy__session_status` with `result_view: "full"` for `effective_permissions`;
`permission_mode_degraded` is present in compact.
This fallback preserves the configured `auto` intent for a later resume.

At `approve-edits` and `auto`, CompozyOS-native tools are decided once, by declared risk:
built-in coordination tools (monitors, child sessions, worktrees and bindings, session names and
links, layouts) run without asking. A child session runs at its own agent's level, not the
caller's. Shell commands, terminal tools, Loop tools (their command criteria run shell commands),
Automations, destructive or open-world tools, and changes to config, tool
approvals, hooks, extensions, agent definitions or persistent agents still ask, once per call.
Answering another session's prompts asks unless the caller is an always-on lineage answering its
descendants. Extension and MCP tools ask unless read-only. The built-in always-on Orchestrator ships `permissions: auto`.

## Check-in sources

Declare external facts under `context.sources`. Each entry has a unique local `id`, exactly one of `script` or `kind`, and optional `with` data (up to 4 KiB). Scripts live in the agent definition's `sources/` folder. Kind names use `<extension>/<kind>`; kinds unavailable in the current workspace remain visible as unavailable. The bundled `forge-github` extension provides `forge-github/issues` (New GitHub issues).
The optional `with` keys are `repo`, `labels`, `exclude_labels`, `assignee`, `exclude_assignee`, `backfill`, and `body_concurrency`.
Without `backfill`, the first poll records the newest open issue.
Set `body_concurrency` from 1 to 25 to limit parallel body requests. The default is 4.
Continue while `more` is true. The source retains the same time filter across all pages.

Set `assignee` to a GitHub login or to the literal `none` for unassigned issues. Set `exclude_assignee` to skip issues with that GitHub login, even if they match `assignee` through another assignee. GitHub logins match without regard to case. These filters also apply during backfill.

```yaml
context:
  include: []
  sources:
    - id: deploys
      script: failed-deploys
      with:
        environment: production
```

Run `compozy agent heartbeat sources <agent>` to inspect scripts and effective limits. Review the script, then approve its exact hash with `compozy agent heartbeat sources approve <agent> <script>`. Use `--sha256` and `--yes` for a noninteractive approval. Only the operator may approve or revoke; agent credentials are rejected. Editing the script requires a new approval. Approve self-contained scripts: commands and files they load remain trusted operator input outside the approved hash. Extension-owned scripts never execute.

A script receives version 1 JSON on stdin with `source_id`, `params`, committed `state`, `limits`, `workspace`, `now`, and `dry_run`. Return one JSON object with `items` (unique `key`, `title`, optional `summary`, `url`, `attributes`), optional next `state`, and `more`. Page within `limits.max_items`; never advance state past returned items. Exit zero with `{"items":[]}` when nothing changed. Omitting `state` preserves the previous cursor.

Each item requires a unique stable `key` matching `[A-Za-z0-9][A-Za-z0-9._:/#@+-]{0,199}` (ASCII, at most 200 bytes) and a nonempty `title` of at most 200 Unicode characters. `summary` is at most 1 KiB; the daemon shortens longer summaries at a UTF-8 boundary. `attributes` JSON is at most 2 KiB, and `url` is at most 2 KiB of UTF-8. Invalid keys, titles, attributes or URLs fail the poll with `source_output_invalid`. `[agents.heartbeat.sources].max_output_bytes` caps script stdout and the encoded extension result before summary shortening (`source_output_too_large`); `max_state_bytes` bounds opaque state. Item text is redacted and fenced as untrusted input before triage.

Two optional item fields feed case tracking. `case_key` has the same characters and limit as `key`:
items of one source with the same value are one case. `status` is `open` (default) or `resolved`; a
resolved item ends its case and runs no model. The request lists what the daemon accepts in
`features`; send a new field only when it is listed, because an older daemon rejects unknown fields.
An invalid `case_key` or `status` is reported as a source warning and the item keeps its own key or
stays open.

Polls run before model work. Empty or unchanged source digests skip the model even when standing guidance is present, and source-backed checks keep their configured cadence. Item text is untrusted data. State commits only after a successful check, or on an empty skipped batch; failures retry from the previous state. `compozy agent instance check <agent> --dry-run` polls without changing state or status, including on a paused instance.

Scripts run a private copy of approved bytes with the workspace as cwd. They receive `PATH`, `HOME`, `LANG`, `TMPDIR`, `USER`, `COMPOZY_SOURCE_ID`, `COMPOZY_AGENT`, and explicitly allowed daemon environment variables; they never receive `session_env`. Stdout, state, runtime and stderr are bounded. Upgrade every daemon reading a file before adding `context.sources`; older daemons reject the new key on downgrade.

Healthy, unapproved and disabled sources are eligible on every check that passes the collection gates, including manual and event-pulled checks. `next_poll_at` is only a failing source’s retry backoff. A batch with `more: true` schedules the next timer check at `agents.heartbeat.min_interval` plus jitter, including when triage skips an unchanged digest. Other source-backed checks use the resolved agent cadence without quiet backoff. Reserved `COMPOZY_*` names are rejected in `env_allow`.

### Activity summaries

`GET /api/agents/{name}/activity` reads one profile and aggregates authorized workspaces when
`workspace` is omitted (`@user` selects User). `days` defaults to 30 and accepts 1–365.
For team views, `POST /api/agents/activity?profile=<name>` accepts
`{"days":14,"items":[{"name":"reviewer","workspaces":["@user","project-id"]}]}`.
It returns `{"activities":[<activity>]}` in request order; each entry keeps the existing
`reports_by_day`, `cost_by_project` and `busy_by_hour` shape. Use the definition's own resolved
workspaces for each item. Limits are 100 items, 100 workspace references per item and 5,000
authorized workspace selections overall. Both HTTP/UDS reads enforce profile/workspace access;
app tokens cannot call them. No native tool ID, CLI command, hook or configuration key changes.

### Check-in tools and authority

`HEARTBEAT.md` accepts `check_ins.allow_writes` (up to 32 canonical IDs or
`mcp__<server>__*` selectors), `max_tool_calls` and `max_write_calls` (may lower the
daemon caps). With no block, check-ins gain native/MCP reads only through the hosted
gateway. The current main session's permissions and grants bound every call.
Only `compozy__notify` is an eligible native write. Other native mutations remain
proposals for the main session. MCP writes require a matching selector and must run
without an approval under the main session's permissions. `compozy__clarify` and
other interaction tools are always denied `check_in_tool_not_writable`. With no main session, every check-in
call is denied `check_in_no_main_session`.

The operator approves the exact block digest with `agent heartbeat authority
show|approve|revoke <agent>`; `approve --sha256 <digest> --yes` is noninteractive.
`heartbeat write` displays the block and confirms (`--approve-authority --yes` for
scripts). HTTP saves approve only with an explicit matching
`approve_authority_sha256`. Agent credentials never approve. The digest covers
`allow_writes`, both caps, every action (`id`, `title`, `instructions`,
`auto_accept`) and the agent's MCP `read_only_tools` overrides. Changed, unapproved
blocks are ignored whole: reads only with default caps, no actions offered, overrides
not applied (those tools stay writes in check-ins and the main session), and picks
send the proposal title only. Operator-authored MCP declarations may
list raw names in `read_only_tools`; extension/catalog overrides are ignored.
Destructive annotations always classify a tool as write.

### Check-in actions

`HEARTBEAT.md` accepts up to eight `actions` with unique `id`
(`^[a-z][a-z0-9-]{0,39}$`), `title` (1–120 characters), `instructions`
(1–1,000 characters), and `auto_accept` (default false). The authority digest
includes every action. Actions take effect only after operator approval of that
exact digest. An auto-accept proposal that was not picked records
`auto_accept_skip` (`limit`, `queue_full`, `unapproved`, `no_main`, `inactive`) at
publication; reads project it as `auto_accept_status`. Picks use the main session's own
permissions and preserve proposal text inside an untrusted fence. Auto picks are
synthetic turns and count toward the unattended limit. Pause/archive cancels
queued auto picks; picks never retarget a rotated main session.

## First-Run Verification

Use this walkthrough before the first automatic check of a source-backed always-on agent. It
follows one item from source approval to action dispatch. Each step gives the command, what the
result proves, and where to look when the next step does not occur. Add `-o json` for structured
output. Replace `<agent>`, `<ref>`, and IDs with real values.

Only the operator can approve scripts, approve authority, change proposals, or start real checks in this walkthrough.
The other commands read state or run a dry run.

Read `picks_tracked`, `picks`, and `dispositions` before you present an action proposal.
The operator can pick, dismiss, snooze, or unsnooze a tracked action proposal.
Use the [proposal tools](native-tools-always-on.md#proposal-picks-and-dispositions) for the operator commands and index rules.
During triage, treat `dismissed_proposals` and `snoozed_proposals` as untrusted data.
Do not repeat these proposals unless new evidence changes the action.
The daemon includes the 20 most recent dismissals from the last seven days and all active snoozes.

1. **Read the loaded definition.** There is no separate definition validator. The daemon rejects an
   invalid AGENT.md when it loads the file, so read the loaded result:

       compozy agent info <agent> --workspace <ref> -o json

   Proof: `kind` is `always_on` and `definition_digest` is set. `effective_runtime.permissions` is
   the starting level of a new main session. The running main can differ after a definition change
   or a reviewer fallback. Read its `effective_permissions` with `compozy__session_status` and
   `result_view: "full"`. Read `diagnostics` for loader warnings. If the read returns
   not found, the daemon did not load the file. See Setup Workflow for common causes.

2. **Validate HEARTBEAT.md.** Send the file body to the daemon validator:

       compozy agent heartbeat validate <agent> --file <path>/HEARTBEAT.md --workspace <ref> -o json

   Proof: `valid` is `true` and no entry in `diagnostics` has `severity: error`. For a valid body,
   `authority.digest` and `authority.status` describe its check-in block. This command does not
   save the file and does not read script approval. A body can validate while its script waits for
   approval. Run `compozy agent heartbeat inspect <agent> --workspace <ref>` to read the saved policy.

3. **Approve the scripts.** Read the source catalog:

       compozy agent heartbeat sources <agent> --workspace <ref> -o json

   Proof: `scripts_enabled` is `true`. Each script used by `context.sources` has `approved: true`,
   and its `approved_sha256` equals `sha256`. A script edit changes `sha256` and requires a new
   approval. The operator reviews the script, then approves the exact hash:

       compozy agent heartbeat sources approve <agent> <script> --sha256 <sha256> --yes --workspace <ref>

   Kind sources need no approval. A kind is ready when its extension is enabled in the workspace.

4. **Approve the check-in authority.** Read the authority block:

       compozy agent heartbeat authority show <agent> --workspace <ref>

   Proof: `status` is `approved`. `none` means the file has no `check_ins` block and no actions.
   `unapproved` means the block is new or changed. Then the daemon ignores the whole block. It
   offers no actions and makes no automatic picks. The operator approves the exact digest:

       compozy agent heartbeat authority approve <agent> --sha256 <digest> --yes --workspace <ref>

5. **Read the instance.** Create the instance first if it does not exist
   (`compozy agent instance create <agent> --workspace <ref>`). Then read it:

       compozy agent instance show <agent> --workspace <ref> -o json

   Proof: in the `instance` object, `state` is `active`, `checks_enabled` is `true`,
   `main_session_id` is set, and `authority_status` is `approved`, or `none` without a check-in
   block. Each entry in `instance.sources` names its `status`. Treat `awaiting_approval: true` as a
   blocker, even before the first poll. `next_wake_at` shows the next timer check. A new instance
   runs its first timer check one cadence after creation. Upgraded instances keep checks off until
   the operator runs `compozy agent instance checks on <agent> --workspace <ref>`.

6. **Read the heartbeat status.** Read the policy and the wake state of the main session:

       compozy agent heartbeat status <agent> --session <main-session-id> --workspace <ref> -o json

   Proof: `valid`, `enabled`, and `active` are `true`. `session_health.eligible_for_wake` is `true`.
   Otherwise `session_health.ineligibility_reason` names the cause. Add `--include-wake-events` to
   read recent wake decisions. To test the wake gates without a prompt, run
   `compozy agent heartbeat wake <agent> --session <main-session-id> --workspace <ref> --dry-run`.
   The dry run writes nothing. Its JSON output has `result` and `reason` at the top level.

7. **Run a dry-run check.** Poll the sources without a model turn:

       compozy agent instance check <agent> --workspace <ref> --dry-run

   Proof: the first text line is `Would run: yes`, and `Digest` lists the items. In JSON, `gate` is
   `would_run`. Each `sources` entry has `result: ok`. Other gates name the blocker, for
   example `digest_empty`, `digest_unchanged`, `quiet_window`, `policy_disabled`,
   `heartbeat_disabled`, `heartbeat_invalid`, or `session_prompt_active`. A source result of
   `unapproved`, `disabled`, `unavailable`, or `failing` names a source blocker. Its `error.code`
   gives the cause. A dry run works on a paused instance. It does not commit source state, run
   hooks, run triage, create proposals, or dispatch actions.

   **Verify an external read before scheduling it.** Use the exact tool ID and resource argument.

       compozy agent instance check <agent> --workspace <ref> --read-preview \
         --instruction 'Read thread A and identify the last sender.' \
         --require-read 'id=thread,tool=mcp__mail__get_thread,arg:threadId=A,complete=true' --json

   A preview uses a real model turn. Wait for `state: "finished"`. Check that `read_status` is
   `ok`. Find `thread` in `matched_read_ids` on an allowed read with `outcome: "ok"`. Match its
   sequence number to `read_evidence[].call_seq`. Inspect the resource, summary, and `complete`
   flag even when the result is quiet. Treat `incomplete_read` as unknown coverage. Inspect
   `unsatisfied_reads` before you make an absence claim. Reuse the same rule on the job.
   The gateway denies all writes, including approved writes. A preview publishes no report.
   A daily budget hold blocks the preview. A manual pause permits an operator preview.

8. **Test dispatch with a real item.** Steps 1–7 prove only the prerequisites. Triage, proposals,
   auto-accept, and action dispatch need a real item and a real check. When the item exists, the
   operator runs a real check, or the timer runs it:

       compozy agent instance check <agent> --workspace <ref>

   Read the result in this order:

   - `compozy agent instance check-ins <agent> --workspace <ref> -o json` lists `check_ins`. Each
     entry gives `result`, `reason`, `proposals`, and `tool_calls`. `proposals.cases` names the
     case (`id`, `attempt_id`) of each picked proposal.
   - `compozy agent instance reports <agent> --workspace <ref> -o json` lists `reports`. Read
     `action`, `item_keys`, `sources`, and `auto_accept_status` for each entry in `proposals`.
   - `auto_accept_status: picked` means the daemon sent the action to the main session. `none` means
     no automatic pick occurred, for example with `auto_accept: false`. Pick proposal `<n>` with
     `compozy agent instance pick <agent> <report-id> <n> --workspace <ref>`. `unapproved`,
     `no_main`, `inactive`, `limit`, and `queue_full` name the blocker.
   - Read the main session transcript. It shows whether the agent ran the action instructions.

9. **Optional: launch a child from the instance.** Do this step only when an action delegates work.
   A launch from an operator session does not prove the instance's ceilings. The instance ceilings
   narrow tools, skills, MCP servers, and paths for every descendant. Send the test request to the
   main session:

       compozy session prompt <main-session-id> "<the delegation request from the action>"

   Then read the child with `compozy session status <child-session-id> -o json`. Its `lineage` names
   the main session. The child runs at the level of its own definition. A request for a higher
   level fails with `permission_escalation_denied`. One successful launch proves only that request.
   Test each target agent and isolation option, such as a managed worktree, that the action uses.

## Reduced Claude environment

Set `lean_environment: true` in an `AGENT.md` definition to exclude Claude Code MCP
servers outside the CompozyOS launch, claude.ai connectors, and auto-memory. CompozyOS
still supplies the session's configured MCP servers. Repository `CLAUDE.md`
instructions, native skills, built-in tools, and settings hooks remain available.
The option applies on creation and resume and is ignored by non-Claude providers.

Daemon `system` and heartbeat `triage` sessions always use this reduced environment.
User and spawned worker sessions retain the existing environment unless their
definition opts in; `false` keeps the ordinary environment for these roles. The
input-only title pass retains its stricter tool-free environment.

An `always_on` agent that leaves `lean_environment` unset gets the MCP half of the
reduced environment: Claude Code MCP servers outside the CompozyOS launch and
claude.ai connectors are excluded, and auto-memory stays on. A long-lived agent
otherwise carries every server and connector of the operator's own Claude setup in
its context, outside CompozyOS tool policy. Declare the servers it needs in
`mcp_servers` (definition, provider or global config), or set
`lean_environment: false` to inherit the operator's Claude environment again.
Codex and other providers load their own configured MCP servers; CompozyOS cannot
narrow those over ACP.

## Input forms for peers

An always-on agent can declare the input forms it answers so peers know how to
address it. Either list them in frontmatter:

```yaml
accepts:
  - "intake: <text>"
  - "sweep:"
```

or keep an `## Input` heading in the prompt followed by a fenced block with one form
per line; that block is used when `accepts` is absent. At most 8 forms of 160
characters are kept; extra entries and characters are dropped, never rejected.
The forms appear in the peer roster of other always-on agents and in the `accepts`
field of `compozy__agent_instance_list` with `peers: true`. They are a hint for
senders: the receiving agent still decides what it accepts. Frontmatter is decoded
strictly, so a release that predates `accepts` rejects a definition that uses the
key; prefer the `## Input` block for definitions shared with older daemons.
