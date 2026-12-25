# Native Tools: Workspaces, Profiles And Scope

Read `references/native-tools.md` first. It has the safety rules and the list of families.

## Workspace And Agent Tools

Workspace tools: `compozy__workspace_list`, `compozy__workspace_info`, `compozy__workspace_describe`,
`compozy__agent_list`, `compozy__agent_create`. `compozy__workspace_describe` returns sessions owned
by the resolved workspace registration, even when its directory metadata has a different ID.
`compozy__agent_list` returns exact names from the
resolved workspace catalog. `compozy__agent_create` authors one public `AGENT.md` at `global` or
`workspace` scope; provide `scope`, `name`, `prompt`, and `workspace` for workspace scope. Provider,
model, and reasoning are optional agent-level overrides; when omitted, the definition inherits the
target project runtime defaults. Optional `fallback_chain` is an ordered array of routes
(`provider` and `model` required; `reasoning_effort`, `speed`, `acp_options`, and `command`
optional). A route `command` selects the account with the same grammar as `providers.<name>.command`
(leading `NAME=value` assignments are forwarded literally; use absolute paths, no `~`). An unknown
route provider or a command without an executable is rejected as invalid input. The returned agent
payload carries `fallback_chain` with `command_fingerprint` (`sha256:`) on routes that set `command`.

Fresh daemon boot does not register a workspace automatically, so `compozy__workspace_list` may return an empty catalog on a clean install. Register the intended project explicitly before starting workspace-bound work.

`compozy__workspace_archive` and `compozy__workspace_unarchive` take `workspace` and preserve the
project ID, history, layouts, worktrees and configuration. Archive refuses non-stopped sessions,
nonterminal Loops and enabled automations with `workspace_busy`; inspect the returned blockers,
stop or disable them, then retry. Unarchive has no preconditions. New sessions and resumed sessions
in an archived project fail with `workspace_archived`; history remains readable.
`compozy__workspace_list` excludes archived projects by default; `archived: true` lists only archived
projects. CLI parity: `compozy workspace archive|unarchive <name-or-id>` and
`compozy workspace list --archived`. HTTP/UDS parity: `POST /api/workspaces/{id}/archive|unarchive`
and `GET /api/workspaces?archived=true`. Default All projects aggregates omit archived projects.
A registered project whose folder is unavailable stays listed with `root_missing: true`; listing
never deletes its history. Restore the folder to clear the flag. History reads, Archive and Remove
remain available; new sessions fail with `workspace_root_missing`. Only explicit Remove deletes
the registration and stopped history.

A successful workspace catalog read reconciles registered roots before returning: entries whose directories no longer exist are durably unregistered, while other filesystem or deletion failures fail the read instead of hiding uncertain state. `compozy__workspace_list`, `compozy workspace list`, and HTTP/UDS `GET /api/workspaces` share this catalog. A bound session's `compozy__workspace_list` adds every workspace its permission mode already lets it address (never prompting); pass one to a tool's `workspace` input.

The workspace setup browser reads `GET /api/fs/browse`; its response includes `home` and every
filesystem `root` so the UI can navigate outside the operator home. Agents should register a known
path through the workspace management surface instead of browsing interactively.

Workspace unregister is atomic with credential cleanup: it removes workspace-scoped MCP OAuth rows and their encrypted access/refresh values, preserves global and sibling-workspace credentials, and leaves all state intact when cleanup fails.

## Profile Tools

`compozy__profile_list` returns the active and archived profile catalog and marks the profile bound to
the caller session, or the permanent default outside a bound session.
`compozy__profile_current` returns that immutable session profile with
`source: "session"`; outside a bound session it returns the permanent default with
`source: "default"`. Both are read-only catalog tools with empty input. Resolve their live descriptors
before calling them.

Profile selection and lifecycle mutations remain management surfaces. Use `compozy profile`, local
HTTP/UDS `/api/profiles` routes, the desktop, or the stable `profile.*` command-palette actions. Remote
profile-state writes are forbidden. Read `references/profiles.md` before changing profile state.

## Workspace Boundary

Registered IDs, durable workspace IDs, names and paths resolve to the same registered project before
policy and dispatch. Naming the current project does not require cross-workspace approval, and
native automation operations use the same project registration as CLI and HTTP/UDS reads.

`"@user"` is parsed before registry lookup on every descriptor with a `workspace` input and selects
the User scope of the call's profile. It is never a registered workspace, name, or path. User is a
scope of its own: a User session's own scope is User of its profile, and every registered project,
including folders inside the User work directory, is foreign to it. A project session that reads or
acts on User (lists User sessions, spawns into User, opens a User terminal) is equally cross-scope.
"Same scope" means the same workspace and profile, or User of the same profile; the same workspace
under a different profile is cross-profile and always reaches the policy. User has no worktrees:
worktree parameters with `@user` fail with `user_scope_worktree_unsupported`, and other project-only
operations fail with `user_scope_unsupported`.

Renamed workspaces (reserved names `user`, `global`, and names starting with `@`) keep their former
name as a selector with a deprecation warning through v0.4.0; the aliases are removed in v0.5.0. Use
the workspace ID or the new name. On data tools `global` is not a workspace selector
(`workspace_reserved`) unless it is such a migration alias.

A call that names a workspace other than the bound session's, another profile (`profile`, `all_profiles`), or an All projects aggregate is a cross-scope request. An effective `workspace_access: unrestricted` grant allows it with audit source `agent_grant`; otherwise the session's effective permission mode decides:

- `approve-all`: another workspace is allowed at every seam, for reads and writes, as before. Another profile and aggregates are allowed for reads (read-only tools, `GET` routes); writes there are denied and need the grant.
- `deny-all`: denied at every seam, including native tools. CompozyOS never prompts for crossing under this mode.
- `approve-reads`, `approve-edits` and `auto`: the native-tool seam prompts the operator while the session is running; the agent-identity, spawn, and workspace-coordination seams deny unless an `allow_session` answer is already recorded. A write to another profile or through an aggregate is asked like any crossing and, once allowed, still denied for lack of the grant, so a missing target and a real one get the same prompt.

A session tool called with a `session_id` and no `workspace` resolves the target from that session: the daemon fills in its workspace (or `@user`) and authorizes against its own workspace and profile, so an `approve-all` session reads `compozy__session_status`, `compozy__session_history`, and the other session tools of any session by id alone. `compozy__session_describe` still describes the calling session. A caller the policy denies gets the same denial, and an `approve-reads` caller the same prompt (`Read session <id> outside this workspace or profile`), whether the session exists or not; a caller the policy allows gets `session_not_found` for a missing id.

Denied native calls return `workspace_access_denied`. The message names the axis that denied the call and what would allow it, never the target: `deny-all` mode, a missing `approve-reads` answer, a rejected answer, or a write to another profile or aggregate that needs `workspace_access: unrestricted`. Branch on the code and reason, not the text. Seams outside native tools keep this hint:

    access could not be authorized for the caller workspace and profile; ask the operator to inspect the session identity and workspace access policy

When a native call is allowed outside the caller's own workspace and profile, the dispatch boundary redacts the result before hooks, events, and the agent see it. Every string in the result (session names, messages, tool inputs and outputs, previews, metadata) passes the shared secret redactor with its heuristics always on: known credential shapes (`Authorization`/`Bearer` values, `key=value` and `--flag value` pairs whose key names a secret, URL userinfo, `env:`/`vault:` references, CompozyOS claim tokens and app credentials, registered runtime secrets), well-known provider token prefixes (`sk-`, `ghp_`, `github_pat_`, `xox*-`, `AKIA`, and others), and high-entropy mixed-case tokens of 28 or more characters become `[REDACTED]`. Fields named `*_id`, hashes, digests, and cursors stay readable. This is pattern-based: a secret with no recognizable shape or key, a short or low-entropy secret, or a secret split across fields can still pass, and errors and binary artifacts are not rewritten. Own-scope reads are unchanged. Redaction applies to native tool results; HTTP/UDS responses to agent-credentialed requests are not rewritten, because a process in the session can drop the agent headers and read as the operator (the soft boundary in `references/agent-definitions.md`).

Under `approve-reads`, a call that crosses two axes, such as `all_profiles` on another workspace, asks once per axis: first `Access workspace <id>`, then `Read all profiles` or `Read profile <id>`.

Session monitor targets also recheck the authenticated viewer's access and redact foreign names
on HTTP/UDS list and cancel responses. Operator monitor reads retain the authorized operator view.

Read prompts offer `allow_once` (this call), `allow_always` (remember this read scope),
`reject_once` (this call), and `reject_session` (deny later crossings by this session). An operator
`allow_always` persists a tool approval for the acting agent in its own workspace/profile, the tool,
and the exact target workspace/profile scope. Different session IDs and inputs in that scope reuse
it across session rotation and daemon restart. List and revoke it through tool approvals; revocation
restores prompting. User-scope agents own these grants in User; use `--workspace @user` to list or revoke them. It never approves other tools, target scopes, agents, profiles, writes, or
non-tool seams, and cannot bypass permission ceilings. Always-on agents cannot create durable grants
by answering approval prompts or using grant management tools.

Write prompts retain `allow_session` instead of `allow_always`. A `*_session` answer lives only in
daemon memory, applies at every seam, and expires when the session stops or the daemon restarts.
A prompt timeout, transport failure, or unknown answer denies and stores no answer.

Granted agents may also select any active `profile` for writes, use `all_profiles` on reads, and read aggregate routes regardless of mode. Work a granted agent creates in profile P is owned by P; the acting session's tool-approval grants apply. Tool-risk approvals still follow the session's `permissions` mode. Desktop tools remain restricted to project partitions and the caller profile's `user` partition; `global`, another profile's partitions, presence leases, and notification receipts stay operator-only. The full authority matrix and the operator-only authoring rule are in `references/agent-definitions.md` (Unrestricted Workspace Access). User Scope Work ADR-003 supersedes cross-workspace ADR-007 §1 for this one operator-authored field.

The id-only orchestration tools `session_wait`, `session_stop`, `session_approve`,
`session_clarify_answer`, `session_prompt_cancel`, and `session_compact` use this target-owner policy;
no workspace selector is needed. Domain restrictions, self-target refusals and approval authority still
apply. Cross-profile mutations still require `workspace_access: unrestricted`.

Explicit exceptions retain their own boundary: `session_processes_*` requires the caller workspace
and profile; `session_reparent` can select an authorized workspace but keeps source and parent in that
workspace and the caller profile. `session_move_to_profile` keeps the source in the selected workspace
and caller profile and authorizes the target-profile write. Taking over a governed worker remains
operator-only. Pull-request monitors use the caller's repository/workspace and terminal tools and
terminal monitors use the caller workspace/profile; there is no cross-workspace selector for them.

`scope=global` and `scope=all` reads use the same policy rather than an unconditional grant barrier.
Task reads, including `all_profiles`, classify each row as a read; mutations still classify as writes.
`agent_create` and `extensions_install` are writes, so their global-scope gate still needs the operator
or unrestricted grant. Extension installation also retains its service boundary: agent changes stay
in the caller workspace/profile and cannot replace code shared outside it; global/shared installation
requires the operator. `workspace_folder_*` and cleanup `all_workspaces` keep their operator or
unrestricted requirement. `agent_memory_*` requires the owning always-on-agent main session; changing
permission mode does not confer that identity.

A successful native read admitted by the separate consent gate also records `workspace.access_granted` with source `tool_consent`; the initial policy miss remains attributable.

Each policy evaluation attempts a best-effort `workspace.access_granted` or `workspace.access_denied` audit append with actor/target profiles, target kind/workspace, seam, decision source, and mode. A prompt-eligible miss is a denied policy evaluation even when the operator then allows that one call; later evaluations allowed by `allow_session` are granted. Read persisted events through `compozy__logs`, `compozy__observe_search`, `compozy logs --type <event-type>`, or `GET /api/logs`.

On denial, report the hint to the operator and stop that line of work. Do not retry the same call, re-enter through another seam, spawn a child to cross for you, or edit `permissions.*` in config or an agent definition. `compozy__config_set` on `permissions.*` fail-closes; the operator owns the mode.

## All-Projects Aggregates

All projects means every registered project plus User rows (`workspace_id` absent or empty), within
the current profile lens. It never widens the profile lens; that remains `profile=` or
`all_profiles=true`. Agent identities read aggregates through the workspace-access policy: an
effective unrestricted grant or `approve-all` allows the read (an `approve-reads` session needs a
recorded `allow_session` answer), audited with target kind `aggregate`; other agents and every
agent write through an aggregate route without the grant get `403 agent_scope_denied` with the
denying axis in the message. The new aggregate routes deny app tokens. Native list tools keep their
workspace-bound inputs and gain no aggregate parameters, so use the CLI or HTTP/UDS for these reads.

Breadth vocabulary, the same on every route (each route keeps its existing selector, omission
population, and envelope):

- `all_workspaces=true`: every project plus User rows.
- `workspace_ids=<id>`: repeatable, only with `all_workspaces=true`; narrows the aggregate. `@user`
  selects User rows. Values are trimmed, deduplicated, and sorted; an empty value fails with
  `workspace_breadth_invalid`, `global` with `workspace_reserved`.
- `all_workspaces=true` combined with the route's single-project selector or a workspace path, or
  `workspace_ids` without it, fails with `400 workspace_breadth_invalid`.
- Cursors embed breadth, filter, and profile. Reusing one under another selection fails with the
  route's existing query-invalid error; restart paging instead.

| Read                                  | CLI (`--all-workspaces`, exclusive with `--workspace`) | HTTP/UDS                                                                                                |
| ------------------------------------- | ------------------------------------------------------ | ------------------------------------------------------------------------------------------------------- |
| Sessions (finished summary)           | `compozy session list --all-workspaces`                | `GET /api/sessions?all_workspaces=true` (facets add `by_profile`), `GET /api/sessions/finished-summary` |
| Home overview                         | —                                                      | `GET /api/observe/overview` with `all_workspaces=true`                                                  |
| Loop executions & outcomes summary    | `compozy loop executions --all-workspaces`             | `GET /api/loop-executions?all_workspaces=true`, `GET /api/loop-executions/summary`                      |
| Loop runs (Goals: `--origin session`) | `compozy loop runs --all-workspaces`                   | `GET /api/loop-runs?all_workspaces=true`                                                                |
| Loop attention nodes                  | `compozy loop nodes --all-workspaces`                  | `GET /api/loop-nodes?attention=true&all_workspaces=true`                                                |
| Loop requests                         | `compozy loop requests --all-workspaces`               | `GET /api/loop-requests?all_workspaces=true`                                                            |
| Loop definitions                      | `compozy loop list --all-workspaces`                   | `GET /api/loops?all_workspaces=true`                                                                    |
| Automation jobs, triggers             | `compozy automation jobs\|triggers --all-workspaces`   | `GET /api/automation/jobs\|triggers?all_workspaces=true`                                                |
| Automation runs                       | `compozy automation runs --all-workspaces`             | `GET /api/automation/runs?all_workspaces=true`                                                          |
| Automation suggestions                | `compozy automation suggestions --all-workspaces`      | `GET /api/automation/suggestions?all_workspaces=true`                                                   |
| Worktrees                             | `compozy worktree list --all-workspaces`               | `GET /api/worktrees?all_workspaces=true`                                                                |
| Terminals (local listener only)       | `compozy terminal list --all-workspaces`               | `GET /api/terminals`, `/api/terminals/catalog-stream` with `all_workspaces=true`                        |
| Agents                                | `compozy agent list --all-workspaces`                  | `GET /api/agents/aggregate`                                                                             |

Human CLI output adds a `PROJECT` column: the project name, `User` for User rows, `?` for unknown.
JSON keeps `workspace_id` (and `attribution` on automation runs); join names from
`GET /api/workspaces`.

Route specifics:

- **Loop runs** use `created_at DESC, id DESC` only; `order=operational` requires a workspace path.
- **Loop requests** keep the shared pending/resolved order with a rowid cursor that carries the
  breadth; the profile lens applies through the owning run, and each request carries `workspace_id`.
- **Loop definitions** and **agents** resolve for one concrete profile (`profile`, else the acting
  profile); `all_profiles=true` is rejected. Identity is `(workspace_id, name)`. A User row
  (`workspace_id` empty) lists each user/profile-layer definition and counts only User runs; a
  project row lists definitions authored or overridden there, plus inherited user-layer definitions
  with a run in that project in the last 30 days. Loop definitions return `entries`, per-workspace
  `errors`, and `truncated` (200 entries per workspace, 2,000 total); each entry carries
  `workspace_id` and `source.layer`. The existing workspace catalogs keep their envelopes. Agent
  aggregate cursors and metrics use `(name, workspace_id)`.
- **Automation jobs and triggers** accept `all_workspaces=true` with the same population as
  omission, plus `workspace_ids`. **Runs** add `workspace_id`, `all_workspaces`, `workspace_ids`,
  and an opaque `cursor` (`page.next_cursor`). A run's `workspace_id` is the source definition's
  project at reservation, independent of where it executed; `attribution` is `recorded` for new
  runs, `derived` for historical runs whose source still exists, and `unknown` without evidence.
  Unknown runs are excluded by any `workspace_ids` filter and read as "Unknown project", never User.
- **Worktrees** read cached store state with no Git discovery or refresh; `--refresh` cannot
  accompany `--all-workspaces`.
- **Terminals** aggregate only on the local computer. The stream's
  `Last-Event-ID` is `<sequence>.<selection-fingerprint>`; a profile or filter change, or a replay
  older than retention, yields a fresh `terminal.snapshot` with `reset: true`. Workspace-path
  streams keep numeric cursors.
- **Existing app-allowed routes** (`/api/automation/{jobs,triggers,runs}`, `/api/agents/catalog`)
  keep their app access; `all_workspaces=true` never widens what an app token already reads by
  omission. `/api/agents/catalog` rejects `all_workspaces`; use `/api/agents/aggregate`.

The needs-you bell (`GET /api/notifications/attention`) stays operator-wide across every profile and
labels User items `"User"` (previously `"Global"`; a display string).
