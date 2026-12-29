# Configuration

## Contents

- Desired state and apply lifecycle
- Profile layers and credentials
- Host update cadence
- Editor command
- Marketplace catalog
- Skill sources
- Tool and Loop action result bounds
- Worktrees and retired task config
- Loop defaults and observability
- Goals
- Profile selection environment
- Automation schedules
- Session rebuild bounds
- Session moves
- Host load management
- Agent limit
- [Always-on agents](#always-on-agents)
- Stdio MCP server processes
- Runtime MCP switch and external tool policy
- Session messaging
- Agent overrides
- Retired memory and compaction settings
- Session attachments
- Auto-title role
- Window manager
- Terminal
- Shell session preferences
- Provider usage
- Activity record and storage
- User-scope execution directory

## Desired State And Apply Lifecycle

`config.toml` is desired state. Runtime truth advances only when the daemon applies that desired change to the active generation or records why it cannot. Effective configuration merges user → personal profile → workspace → workspace named profile. The last layer wins and binds only when its directory name matches the active profile.

Settings changes surface lifecycle status, not just file writes. The public contract names are:

- `SettingsApplyTargetName`: `general`, `skills`, `automation`, `observability`, `hooks-extensions`, `window-manager`, `shell`, `providers`, `mcp-servers`, and `hooks`.
- `SettingsMutationBehavior`: `applied_now`, `restart_required`, or `action_trigger`.
- `SettingsApplyLifecycle`: `live`, `live-add`, `live-remove-if-unused`, `restart-required`, or `session-rebind`.
- `ConfigApplyStatus`: `pending_apply`, `applied`, `blocked`, or `failed`.
- `SettingsApplyNextAction`: `none`, `restart-daemon`, `new-session`, or `retry`.

Use `compozy config reload -o json` to reconcile edited desired state with the active generation. Use `compozy config apply-history -o json` or `GET /api/settings/apply` to inspect persisted apply records. A settings write is incomplete until you can see whether it applied live, requires a daemon restart, affects only new sessions, or failed with retryable diagnostics.

A source that does not load never stops the daemon or the other projects. This applies to a project with an
invalid `config.toml`, `mcp.json`, `workspace.toml` or hook, and to one profile, personal agent, skill or Loop.
CompozyOS holds it back: the published records of a project, a profile or a Loop stay, so a running session
keeps its guard hooks. Read `config.diagnostics` in `compozy status -o json` or run `compozy doctor -o json`.
Each entry gives the item, its path and the cause, and `config.status` is `warn`. Correct the file.
CompozyOS then reads it again without a restart. An invalid user `config.toml` still stops the daemon start.

A save response describes the key that you saved. A `session-rebind` key reports `applied: true` and
`next_action: "new-session"`: the next session uses it without a restart, and open sessions keep their
values. A live save applies while another key waits for a restart, and that key stays pending in
`compozy status --json` and `compozy config reload -o json`.

`compozy status --json` reports the current `config.restart_required` flag. The Web Settings banner
uses that runtime truth, including changes saved from CLI or API after a previous restart.
Choosing **Not now** dismisses the observed change; a later apply record can show the notice again.

`POST /api/settings/actions/restart` (HTTP or UDS) pre-flights the replacement binary before the
running daemon is signaled: config load and validation, plus a read-only global database migration
plan. A positive failure returns `409` with the reason, records the restart operation as `failed`
with that `failure_reason`, and leaves the running daemon serving; fix the cause and request the
restart again. An unavailable or timed-out pre-flight never blocks the restart.

Read and write scalar keys with `compozy config show|list|get|set|unset|path` or the `compozy__config_*` native tools. Resolve the live `compozy__config_set` descriptor before mutating: it names the key's scope, lifecycle, and validation. Structured values (arrays, route tables) are edited through `config.toml` or the typed Settings APIs, never guessed into a scalar write.
`compozy__config_get` reports an absent key as `config_path_not_found: config path not found`; after `compozy__config_set`, read the same path again and confirm its structured value.

## Project approvals and local HTTP

Use `compozy workspace approvals list --workspace <id> -o json` to inspect project declarations for one profile.
CompozyOS records each approval only for the current profile and requests it again in profiles you create later.
Check `source`, `details`, `state`, and `active` for each declaration. Do not approve or revoke a change from an agent session.
Direct the operator to **Settings → General → Project approvals**. **Settings → Hooks** also shows waiting hooks.
The operator can use `compozy workspace approvals allow <id>` or `compozy workspace approvals revoke <id>`.
Approvals apply without a restart. If a declaration changes, the operator must review the new version.
A waiting hook cannot run. Other waiting values remain active for this release. From v0.9.0 they require approval.
The first upgrade approves existing projects once. A new clone needs review. An operator save approves the declaration that changed.

In User scope, `approve-edits` and `auto` allow ordinary edits in the home folder.
Credentials, shell startup files, autostart entries and the CompozyOS home still require approval.

The user can set `http.enabled = false` to disable the TCP listener and retain the private socket.
Restart the daemon after a change to this setting.

## Profile Layers And Credentials

`default` writes `$COMPOZY_HOME/config.toml`; a non-default active profile writes
`$COMPOZY_HOME/profiles/<name>/config.toml`. Override with `--scope user|profile|workspace`. The
repository layer `<workspace>/.compozy/profiles/<name>/config.toml` is read-only. A successful lower
layer write may return `ok_overridden`; inspect `winning_layer` before claiming the value is active.

Profile overlays reject `http`, `daemon`, `log`, `database`, `shell`, `marketplace`,
`observability`, and `window_manager.global_shortcuts` with
`profile_config_key_denied`; write machine-only keys with `--scope user`.

Write provider credentials with `compozy --profile <name> secret set
providers/<provider>/<slot> --value-stdin`.
Non-default profiles use `vault:profiles/<name>/...`; `--from-env` fails with
`profile_secret_env_forbidden` because the process environment is shared. Verify only redacted source
metadata with `provider inspect`. For a non-default profile, `secret rm` falls back to the user
credential and requires `--yes` for non-interactive removal when the profile owns work.

Protocol-authenticated providers (`native_cli` with `auth_acp_method`, such as the `agy` built-in)
declare no credential slots: their login state lives in the operator home the
provider owns, shared across profiles by design. Isolate clean-room logins with an explicitly
authorized separate home, never by copying saved authentication. In Settings → Providers their
native-auth editor offers an optional `Sign-in method` instead of key fields: empty uses the
built-in default while the harness is `acp`. Switching to `pi_acp` with an empty method drops the
inherited ACP method without changing `native_cli` ownership; an explicit nonempty method is rejected.
Clearing a custom value under `acp` removes the local override so the built-in default applies again.

### Credential Approval

Set `[credentials]` only in the user configuration. `request_ttl` defaults to `"24h"` and accepts `"10m"` through `"72h"`.
`max_grant` defaults to `"8h"` and accepts `"0"` through `"24h"`. Use `"0"` for single uses only.
A change applies without a daemon restart. Open requests keep their time limit.

For 1Password references, requests and approved uses, read [credentials.md](credentials.md).

### Declared Session Environment

`[providers.<id>.session_env]` explicitly passes named environment variables to launched agents,
including `native_cli` providers. Each value is an `env:NAME` or `vault:path` reference, or a table
`{ ref = "env:NAME", required = false }`. Shorthand references are required by default. Literals
are rejected. Missing required values fail launch; missing optional values are omitted with a
diagnostic. Undeclared sensitive names and socket variables remain filtered. Declare
`SSH_AUTH_SOCK = "env:SSH_AUTH_SOCK"` to opt into SSH agent socket access. `COMPOZY_` names are reserved.

AGENT.md and fallback route `session_env` maps override provider declarations by name. Values resolve
at launch within the selected profile's Vault namespace. Inspect declarations and presence/source
metadata with `provider inspect`; resolved values are never configuration output. Agent-owned
terminals use their active session's accepted declarations; human terminals use the selected
workspace/profile default agent. System terminals do not inherit agent declarations.

Use `compozy config set providers.codex.session_env.GH_TOKEN env:GH_TOKEN -o json` for one binding.
For an optional binding, pass a quoted JSON object such as
`'{"ref":"env:SSH_AUTH_SOCK","required":false}'`. The complete `providers.<id>.session_env` table
also accepts a JSON object. The matching native config tool accepts structured objects directly.
Read the same path back and inspect the apply lifecycle before starting a new session.

### Vault Key Provider

`vault.key_provider` is a machine-only key: `file` is the default and `os-keyring` is opt-in.
Unix file keys must deny group and other access. On Windows, filesystem access controls govern
access to `vault.key` and `mcp-digest.key`.
The default Vault path never probes or accesses the OS credential store. Selecting `os-keyring`
alone does not import a key: run `compozy vault key migrate -o json` explicitly in the intended
local CompozyOS home. The command may prompt for OS permission. It imports the existing `vault.key`,
reads it back, verifies every encrypted record, then switches the provider. Failures preserve the
previous selection; an unavailable or locked keyring never falls back silently to the file.

The migration retains `vault.key` and warns about this plaintext copy unless
`--remove-file-key` is supplied. Repeating the migration is supported. With the file retained,
rollback selects `file` by editing `vault.key_provider` in the home config. The key provider is
a machine trust setting and is not mutable through native config tools.
After removal, restore the original key from a secure backup before rollback; no key export
command is provided. Changing the provider through generic config surfaces is restart-required.

The OS key is cached in memory after the first access for the daemon process lifetime, including
an initial read failure; after unlocking a failed store, restart the daemon deliberately.
On macOS, go-keyring uses `/usr/bin/security`. An unlocked login keychain normally needs no prompt,
but creation or a locked keychain can prompt. Do not promise prompt-free opt-in operation.

For a declared extension environment name, use `compozy --profile <name> extension secrets set
<extension> --env <ENV_NAME> --value-stdin`. This stores the value and creates the instance/profile-owned
binding; verify redacted presence with `extension secrets list <extension>` and remove it with
`extension secrets unset <extension> --env <ENV_NAME>`, using the same profile and workspace selection.
Generic `secret set extensions/<extension>/<key>` only stores a Vault value: its
`vault:profiles/<name>/extensions/...` ref is not an extension environment binding and cannot be passed
to `extension secrets bind`. Managed bindings use `vault:extensions/...` with instance and profile
ownership. Prefer `extension secrets set` instead of constructing those refs manually.

## Host update cadence

`[app] update_check` defaults to `true`; `update_check_interval` defaults to `15m` and accepts
`15m` through `168h`. The daemon is the sole consumer and schedules read-only runtime and app
checks. The shell reads no update config. Read the host-global operation with
`GET /api/settings/update`; mutate it with `POST /api/settings/update/apply` using a non-empty
`targets` array (runtime first), or through
`POST /api/settings/update/cancel` over HTTP or UDS. Use `compozy update --check -o json`,
`compozy update -o json`, and `compozy update --cancel -o json` as the CLI paths.
Read or change the cadence with `compozy config get|set|unset app.update_check -o json` and
`app.update_check_interval`, or the matching `compozy__config_get|set` native tools. Setting
`update_check` to `false` stops background checks on both tracks; manual `--check` remains
available. Both keys are restart-required. Read each key back from the same structured surface after
mutation, then restart the daemon.

## Desktop close and host sleep

Read `desktop.close_behavior` and `daemon.keep_awake` with `compozy config get <key> -o json`.
The operator changes these preferences through Settings → General → Advanced or `compozy config set --scope user <key> <value>`.
The native `compozy__config_set` tool cannot change them.

- `desktop.close_behavior` accepts `quit` (default), `ask`, or `tray`. Quit stops only the desktop app. Without a tray, close quits the app.
- `daemon.keep_awake` accepts `off` (default), `working` for active turns, or `always` for the daemon lifetime. Changes require a daemon restart.
- Read `keep_awake_active` in `compozy daemon status -o json` for the actual state. The display can sleep. A closed lid can suspend the host.

## Editor command

`[desktop] editor_command` is the command the desktop app runs when the operator Cmd/Ctrl+clicks a
file path in an assistant message. It defaults to `""`, which opens the system text editor without
line support. The value is an argument template, never run through a shell: `{path}` is required,
`{line}` and `{col}` are optional (missing values become `1`), and no other `{name}` placeholder is
allowed. Validation also requires valid UTF-8, at most 1024 bytes after trimming, no control
characters, and balanced quotes; failures name `desktop.editor_command`.

The key is machine-only (global `config.toml` only; workspace and profile overlays reject it) and
applies live. Read it with `compozy config get desktop.editor_command -o json`, the
`compozy__config_get` native tool, or `GET /api/settings/general` (`config.desktop.editor_command`).
Only the operator writes it: `compozy config set desktop.editor_command 'code -g {path}:{line}:{col}'`,
Settings → General, or `PATCH /api/settings/general`. `compozy__config_set` refuses this path. Do
not change it through shell access either unless the operator asks; it decides which program the
desktop app launches. There is no CLI verb or native tool that opens a file in the editor.

## Session Voice

`session.voice.endpoint` (empty: dictation runs Whisper in the browser), `session.voice.model` (`whisper-1`),
`session.voice.language` (empty, auto-detect), `session.voice.timeout` (2m, at most 5m),
and `session.voice.max_bytes` (25 MiB) configure composer dictation. The
daemon forwards each recording to the OpenAI-compatible transcription endpoint and returns only text,
storing nothing. Without an endpoint, a browser with WebGPU runs Whisper large-v3 turbo itself: after
the operator agrees, the daemon downloads the model and runtime (about 590 MB) into
`~/.compozy/voice-models/`, verifies each file against a pinned SHA-256 digest and serves them to the
page (`/api/voice/local-model`, refused to app tokens); audio never leaves the browser. The composer cuts a recording into parts of under 30
seconds at pauses and transcribes each while recording continues. At the 30 minute limit it
transcribes everything recorded and waits, paused, for the operator to finish; a part that fails keeps
its audio and the dictation stays open for Retry instead of finishing without it. Each finished part's
final text joins the draft while recording; the part in progress is never sent early, so shown text
never changes. Leave `language` empty for operators who dictate in several languages, since a fixed
language makes Whisper write other speech in it. All five paths are restart-required.
`session.voice.endpoint` is an operator-only trust root, because it receives microphone audio: agents
read it but `compozy__config_set` refuses to change it. The other four are agent-mutable. Change them
with `compozy config set`, `compozy__config_set`, or Settings → General → Voice dictation, restart the
daemon, then confirm with a structured read. `timeout` accepts up to 5 minutes and `max_bytes` 256 KiB
to 100 MiB. Through a remote computer, the bridge waits up to that 5 minute cap for a transcription
reply, unlike other bridged routes.

## Session Attachments

`session.attachments.max_file_bytes` (10 MiB), `session.attachments.max_files_per_prompt` (10), and
`session.attachments.allowed_mime` (the v1 PNG/JPEG/WebP/PDF/Markdown/plain-text allowlist) control
admission. The files of one prompt also have a fixed limit of 22 MiB in total, which no key changes.
`session.attachments.retention.max_count` (5000),
`session.attachments.retention.max_bytes` (1 GiB), and `session.attachments.retention.max_age` (720h)
control retention. A workspace config overlay supplies the effective values. All six paths are
agent-mutable and restart-required; inspect or change them with `compozy config get|set|unset -o json`
or the typed `compozy__config_*` tools, then confirm the result through a structured read. The v1 store
preserves image bytes, including EXIF metadata; support bundles exclude the attachment tree. Retention
sweeps run at startup and every hour while the daemon is running. An upload removes the oldest files
until the new file fits. A read of an attachment that is no longer stored returns HTTP 404 with the
code `attachment_not_found`. A damaged attachment does not stop the others.

## Marketplace Catalog

`[marketplace.catalog]` controls CompozyOS's curated extension catalog.
`base_url` defaults to the public `compozy/compozy` catalog on `main`, `ttl` defaults to `1h`, and
`timeout` defaults to `10s`; all three paths apply live to the next fetch. Use the structured config
surfaces plus `compozy config reload -o json` and apply history to change or verify them. The `extensions.trust.*` and `extensions.sources.*` distribution settings remain independent.
Retired `skills.marketplace.registry` and `.base_url` values are archived as inactive comments in
the same config file on load; new writes are rejected. `extensions.trust.allow_unverified` applies live; every
other `extensions.*` path is restart-required.

Marketplace catalog configuration is global-only because its projection and refresh service are global. `compozy__config_set` and `compozy__config_unset` may change `marketplace.catalog.ttl` and `marketplace.catalog.timeout` at global scope. `marketplace.catalog.base_url` is a trust root and remains operator-only through global `compozy config set`. Workspace overlays and workspace-scoped writes are rejected.

## Skill Sources

`skills.sources` selects folder conventions besides CompozyOS's own; the closed preset table is
`agents` (default on) and `claude` (off). Any other name fails with `unknown_skill_source`, which
carries `valid` and `suggestion`. `skills.custom_sources` lists extra directories scanned exactly as
written; absolute and `~/` paths are valid at every scope, workspace-relative paths only at workspace
scope (`invalid_source_path`), and a path another source already owns fails with
`duplicate_skill_source`. Both keys are `live` and pass through the four overlays independently: an
absent key inherits, a list replaces, an empty list disables that key's configured roots. The skills
settings section at workspace scope writes only these two keys; another field returns
`workspace_scope_field_forbidden`.

Read effective sources with `compozy skill sources -o json` or `GET /api/settings/skills`.
`compozy__config_set` and `compozy__config_unset` write both keys at user and workspace scope and
refuse agent and profile scope with `config_scope_not_allowed`; operators change them with
`compozy config set|unset skills.sources|skills.custom_sources` at user, exact profile
(`--profile <name> --scope profile`), or workspace scope. `PATCH /api/settings/skills` uses the same
profile lens; its workspace body is `{"override": {...}}`, where an absent field is untouched and
`null` clears the override. Workspace-profile config remains repository-authored and read-only.
Before acting on what a source change does to the catalog — precedence, origins, suppression,
exposure — read the Skill sources and exposure section of `references/tools-and-skills-skills.md`.

## Tool And Loop Action Result Bounds

`tools.default_max_result_bytes` defaults to 256 KiB. It is the outer bound for tool results and
Loop action persistence; a smaller tool descriptor limit wins. Set `0` only to select the 16 MiB
platform ceiling. Accepted Loop action values above 16 KiB are stored by content reference and read
through the Loop execution result paging surface (`compozy__loop_execution_result` /
`compozy loop execution result`). This setting is restart-required and has no second
Loop-specific key or Settings control.

## Worktrees And Retired Task Config

`[worktrees]` controls the parent-workspace Worktree lifecycle. `root` defaults to
`$COMPOZY_HOME/worktrees`; `run_branch_namespace` defaults to `run/`; `copy_list`,
`setup_command` and `teardown_command` default empty; `setup_timeout` and `teardown_timeout` default
to `10m`; `checkout_timeout` (the `git worktree add` deadline) defaults to `15m`; and `discovery_cache_ttl` defaults to `30s`. Root must be empty or absolute, the namespace must be lowercase and slash-terminated,
copy entries must be non-empty relative Git pathspecs, and all durations must be positive. The copy
candidate set is limited to ignored, untracked files matched by those pathspecs. Workspace overlays
merge each field independently. `worktrees.*` applies live to later creation, removal and discovery
without moving existing paths or changing an accepted creation.

`worktrees.clone_child_checkouts` (boolean, default `true`) lets child checkouts that start from the
caller's commit, such as `own` Swarm members, share unchanged files with the caller's checkout. It
applies to later creations only. Set it to `false` for a full Git checkout. An older daemon rejects a
config file that contains this key: unset it in every scope before a downgrade. Read
`references/worktrees.md` for supported filesystems and the log event.

Teardown runs after `worktree.pre_remove` approval and before managed checkout removal, with the
setup environment. Failure or timeout emits a redacted `worktree.teardown_failed` event and removal
continues; stdout/stderr use `worktree.teardown_output`. Dismiss never executes commands. See
`references/worktrees.md` for ordering, retries and missing-checkout behavior.

In CompozyOS v0.8.5, `[task]`, `[autonomy]`, and `[roles.coordinator]` are permanently recognized at
load and ignored without rewriting `config.toml`, emitting a diagnostic warning. Loop execution
capacity moved to `[loops] max_active_executions_per_workspace` (default `16`, `0` disables,
restart-required, `@user` exempt). When unset in a config layer, CompozyOS translates any saved
`task.orchestration.max_active_runs_per_workspace` value from that same layer automatically.

## Loop Defaults And Observability

`loops.max_active_executions_per_workspace` defaults to `16` (`0` disables) and is
restart-required. It bounds active daemon-owned Loop executions per project workspace; User-scope
(`@user`) executions are exempt. Only node workers and Goal segments that work use a place.
Coordinators and Goals in a verified wait do not.

`loops.reconcile_interval` defaults to `1m`, accepts only positive durations, and is
restart-required. The interval controls the daemon sweep that settles execution records owned by a
terminal or missing Loop run. Startup performs the same repair before execution recovery even when
the next interval has not elapsed. Read or change it through the structured config surfaces and
confirm the stored value before restarting the daemon.

`[loops.defaults.delivery]` and `[loops.defaults.watch]` seed new loop effective config before per-loop `loop_config` overrides; they are desired-state defaults, not the DB-backed override plane. Delivery defaults are `iteration_cap = 50`, `no_progress.window = 3`, `gates.max_revisions = 10`, `budget.tokens = 0`, `budget.wall_clock_sec = 0`, `budget.on_exceeded = "halt"`, and `fan_out_width = 4`. Watch defaults are `iteration_cap = 0`, `no_progress.window = 2`, `budget.tokens = 0`, `budget.wall_clock_sec = 0`, `budget.on_exceeded = "halt"`, and `fan_out_width = 2`; gate revisions remain unset for watch unless configured. Both families accept optional positive `requests.expire_after`, used when an ask or review request omits authored expiry, plus field-merged `runtime_defaults.worker|judge.{provider,model,reasoning}` and ordered `runtime_rules`. Rules match one exact `id`, one `type`, one `complexity`, or the conjunction `type + complexity`. The conjunction is AND. Specificity is `id > type + complexity > type > complexity`; later equal-specificity rules win per non-empty runtime field. Operator config may set any nonnegative `fan_out_width`; it controls the active lane window while each node's positive `max_fan_out` bounds logical width. No-progress window must not exceed `30`, and gate revisions must not exceed `64`. `budget.on_exceeded` accepts only `halt` or `escalate`. These paths are restart-required config lifecycle entries; use `compozy config reload -o json` and apply history to inspect activation.

Effective Loop responses carry `sources`, a JSON Pointer map to the winning logical layer. Values are
`builtin`, `definition`, `loops.defaults.delivery`, `loops.defaults.watch`,
`inherited_environment`, `loop_config`, or `per_run`. This is provenance for the resolved runtime
value, not the physical user/profile/workspace scope that supplied a `config.toml` file. Inspect and
dry-run resolve current values; run status reads the pinned effective config from that run's stored
definition snapshot.

For example, this matrix rule applies only when both task fields match:

```toml
[[loops.defaults.delivery.runtime_rules]]
[loops.defaults.delivery.runtime_rules.match]
type = "frontend"
complexity = "high"

[loops.defaults.delivery.runtime_rules.runtime]
provider = "claude"
model = "opus"
reasoning = "high"
```

Declared Loop inputs may have global or workspace defaults under `[loops.inputs.<loop-name>]`.
Scalar values and partial runtime objects are writable through
`compozy config get|set|unset loops.inputs.<loop-name>.<key>` and the matching native config tools.
Entity existence is checked when the effective value is used, not when config is written. A change
applies to the next run without a restart. Config reads mask an input whose name looks like a secret,
such as `api_token`, and native tools refuse to write it. `loops.breaker.*` applies live. Resolution
order and the rest of the lifecycle live in `references/loops.md`.

Loop observability is durable runtime state, not a transient UI stream. `loop_run_events` persists replayable workspace-scoped events for status changes, node running/terminal outcomes, gate verdicts, generation starts, token ticks, and needs-approval pauses. Payloads are redacted and bounded before persistence; token ticks preserve only usage counters and terminal markers.

## Host CPU Scheduling

`daemon.load.agent_niceness` applies to agent-owned terminal process groups, including
commands requested through ACP `terminal/create`, as well as the ACP process itself.
Human and system terminals retain the daemon's inherited priority. Managed Goal
work, continuation, and compaction prompts use background admission before beginning
a durable submission; cancelling the Goal also cancels that admission wait.

The Goal event and cleanup relays drain complete batches without waiting for another
sweep. A failed batch waits for the next wake before retrying, preserving durable
events and cleanup obligations without a tight retry loop.

## Agent Limit

`limits.max_concurrent_agents` sets how many agents can work at the same time before background starts
wait. An absent key or `0` sets no limit. An agent counts from its start until the end of its turn, and
an idle session does not count. At the limit:

- New sessions of scheduled or triggered automations and of Loops wait until an agent ends its turn.
- `compozy__session_spawn` waits up to 20 seconds. Then it fails with `agent_limit_reached`. The caller also counts.
- `compozy__subagent_delegate` queues the request until capacity returns. Use async mode so the parent can release its slot.
- The scheduled check of an always-on agent stays due.
- A session that the user starts goes through, and the daemon log gets `session.start.over_agent_limit`.

The daemon reads the user configuration at start: a workspace value has no effect, and a change needs a
restart. The `daemon.reload_timeouts.*` and `agents.heartbeat.active_session_only` keys are deprecated,
have no effect, and are removed in v0.10.0. Do not set them.

## Goals

`[goals]` sets `max_turns = 20` and `context_nudge_ratio = 0.8` for new Goals, plus the daemon-wide durable session-event relay controls `outbox_batch_size = 50` and `outbox_poll_interval = "2s"`. The Goal defaults are global/workspace-overridable; relay controls use global config because one relay serves every workspace. All four are agent-mutable, restart-required paths. `max_turns` must be positive; the ratio accepts `0.0` through `1.0`, with zero preserved; the relay batch accepts `1` through `200`; and its poll interval must be positive. The poll interval is only a fallback sweep: committed enqueues wake the relay immediately. Each Run pins its resolved ratio and every Goal checkpoint copies that value, so config reload or daemon restart cannot change an active Goal. Relay settings take effect when the daemon starts.

## Profile Selection Environment

Profiles add no `config.toml` key. `COMPOZY_PROFILE` selects one active profile for commands in the
current process environment, after an explicit root `--profile` flag and before the remembered
choice shared by every workspace. `daemon`, `doctor`, and `update` ignore both inputs. Persist that
choice with `compozy profile use`; read `references/profiles.md` for the complete precedence and
lifecycle contract.

## Time Zone

`defaults.timezone` is the user's IANA zone for CompozyOS as a whole. First creation of the user
config writes the host's detected, loadable IANA zone there, or `UTC` if detection fails. Agents
receive the zone in the situation context `clock` block (`timezone`, `utc_offset`, local `now`);
every other context timestamp stays UTC, so convert those with the clock block and show times to
the user in their zone. The agent zone resolves `defaults.timezone`, then an explicit
`automation.timezone`, then the detected host zone, then `UTC`. Set it at user scope with
`compozy config set --scope user defaults.timezone America/Sao_Paulo` or Settings → General → Time
zone, then restart the daemon; profile and workspace writes are refused and overlay values ignored.
Both zone keys reject names Go cannot load in the file being written, even when a higher layer
overrides them.

## Automation Schedules

Use `[[automation.jobs]]` with `target_kind = "agent_instance"` and `agent` to schedule a read-only
check for the matching always-on agent. The prompt is optional. Set `delivery_mode = "report_always"`
for a briefing. Set `respect_quiet_window = false` only for an explicit exception to active days and hours.
Use an RFC3339 `expires_at` to stop execution at a deadline.

Cron uses the job's `schedule.timezone` first. Otherwise schedules use `automation.timezone`,
then `defaults.timezone`, then `UTC`. The shared automation key is
an optional override; Settings → Automation shows the inherited zone and can clear an override.
Existing configs without either key retain UTC schedules on upgrade and reinstall, and an explicit
`automation.timezone` written by an earlier release keeps its schedules. Set an override with
`compozy config set automation.timezone America/Sao_Paulo` or the searchable Settings picker; clear
it with `compozy config unset automation.timezone`. `config get automation.timezone` and the
Automation settings `config.timezone` report the effective zone; `config.timezone_inherited` tells
whether it inherits.
Settings offers the daemon host zone (not the browser zone) and signals a mismatch; detection failure
omits the shortcut. Review existing schedules before changing the shared zone. Keep cron in local
time: manually converting it to a fixed UTC offset breaks where daylight saving time changes.
The zone change requires a daemon restart. Cron cursors then recalculate in the new zone; interval
and absolute-time schedules are unchanged. Already deferred fires retain their identity and run
once before the new cron cursor continues. Legacy cursor identity upgrades preserve pending times
and catch-up work.

Automation schedule catch-up policy is part of the public schedule contract. Recurring schedules accept `skip_missed`, `coalesce`, `replay`, and `run_once_on_catchup`; one-time `at` schedules reject catch-up fields. Omit the policy for the target-aware default: Loop targets with a `watch-source` use `coalesce`, while other scheduled targets use `skip_missed`. `misfire_grace_seconds=0` uses the daemon jitter grace. Durable canceled runs identify `misfire_grace_exceeded` and `self_overlap` under `metadata.reason`. Catch-up starts carry structured automation-run metadata so agents can distinguish normal starts from recovered starts and reason about `concurrency: forbid|queue` outcomes.

A new one-time `at` schedule with a past time fails with `invalid_schedule_time` (HTTP/UDS 422). An `at` fire that passes while the daemon is off does not run later: it leaves a `canceled` run with `misfire_grace_exceeded`. When the clock goes back, a cron with a fixed hour runs one time, and a cron with a wildcard hour runs in both hours.

`failure_limit` on a job pauses it after that many scheduled runs fail in a row. `0` never pauses it. A new dynamic job gets `5`. Older, `[[automation.jobs]]` and package jobs have no limit unless their definition sets one, and only `[[automation.jobs]]` can set it in a file. CLI: `--failure-limit` on `automation jobs create|update`. Manual runs and runs that a restart interrupted do not count.

CLI automation creation supports the Agent-or-Loop target union. Use `automation jobs create --loop` with repeatable `--loop-input` values and optional `--loop-input-command` for scheduled Loop starts; triggers also accept repeatable `--loop-input-mapping` templates. Global definitions require `--loop-workspace`. CLI updates change common fields and patch `--loop-input-command` on Loop jobs without replacing the target; use native tools or HTTP/UDS for target replacement.

Triggers additionally accept experimental `target_kind = "agent_instance"`, `agent`, an optional
`prompt`, and `target_instance_scope` equal to their own workspace or `global`. CLI creation uses
`--target-instance` and `--workspace` (or `@user` for global). Delivery feeds
the existing instance's check-in and completes the run without prompting its main. Events
stay pending across pause and quiet windows: newest 200 retained, at most 20 and 8 KiB read per check,
2 KiB per summary, and `events_omitted` counts retention loss. This collector ignores `context.include`.
A failed/cancelled check retains its batch; successful completion consumes only admitted event IDs.
A pending event starts its check at the first minute outside a quiet window or inactive day. A busy
main is tried again after `agents.heartbeat.min_interval`.
Run metadata states whether a check was scheduled, disabled or unsupported. A missing instance gives
`trigger_target_instance_not_found` without disabling the trigger. Proposals retain event/run/trigger
sources. Payloads grant no authority; picking a proposal is the operator's decision.

Trigger events are `session.created`, `session.stopped`, `hook.<hook_name>.completed`, `webhook`, or `ext.*`. Unknown names and surrounding whitespace are rejected; `ext.*` suffixes stay free-form. The session or hook that fires a trigger does not wait for its run. A trigger that matches its own sessions stops after two nested runs, so set a `filter`.

## Session Rebuild Bounds

`[session.derive]` sets `max_replay_bytes` (default `131072`, at least `4096`) and `max_message_bytes`
(default `16384`, between `1024` and `max_replay_bytes`). They bound every transcript replay into a new
agent session: resume without native load, runtime or model replacement, account fallback, prompt
recovery, and `session continue|fork`. The replay never exceeds `max_replay_bytes`; one message over
`max_message_bytes` is truncated. Validation rejects `max_message_bytes` outside 1024 through
`max_replay_bytes`, so lowering `max_replay_bytes` below the default `max_message_bytes` (16384) requires
lowering `max_message_bytes` too. Edit these keys in `config.toml`; `compozy config set` does not accept
them. Claude sessions accept `providers.claude.auto_compact_window` (100000–1000000 tokens),
capped at the model window and always forwarded as a full token count,
with `auto_compact_window` in an agent definition taking precedence. Omission preserves the provider
default; the value is forwarded on new, load and resume. This is independent of retired
`session.compaction` keys, which the loader archives. Manual compaction is
requested through the surfaces in
`references/runtime-operations-context-usage.md`. Changes to `session.derive.*` apply to the next
session start without a daemon restart.

## Session Spawn Budget

`[session.spawn] max_children` (default `5`, at least `1`) sets the live governed-child cap of a
session whose stored spawn budget has no cap: user sessions and sessions created with `--parent`.
A spawned child stores the cap of its parent at creation, so a changed value does not change
existing children. The key is global-only: a workspace or profile `config.toml` that sets it fails to
load, and workspace-scope or profile-scope writes refuse it. Changes require a daemon restart. Spawn refusals
for a default cap name `session.spawn.max_children` in their recovery text.

## Session Checkpoints

Set `[session.checkpoints]` in the user `config.toml` only. Workspace overrides are invalid.
All five keys apply live. Use `compozy config get|set|unset` or the corresponding `compozy__config_*`
tools. After a write, read the same key with `compozy__config_get` and confirm the active value.

| Key                           | Default   | Effect and bounds                                                                      |
| ----------------------------- | --------- | -------------------------------------------------------------------------------------- |
| `enabled`                     | `true`    | Enables shadow Git snapshots. Conversation checkpoints remain available when disabled. |
| `capture_timeout`             | `"5s"`    | Allows `500ms` to `30s` for the checkout lock and baseline capture together.           |
| `max_untracked_file_bytes`    | `2097152` | Skips larger untracked files. Accepts 64 KiB to 64 MiB in bytes.                       |
| `max_checkpoints_per_session` | `100`     | Retains 10 to 1000 file checkpoints per session.                                       |
| `retention`                   | `"336h"`  | Allows `1h` to `2160h` before unpinned snapshots expire.                               |

A timeout permits prompt dispatch and records `file_state: "failed"` with `capture_timeout`.
A pruned snapshot leaves the user message available for conversation rewind. The daemon keeps
shadow Git data under `$COMPOZY_HOME/checkpoints`. It protects pinned recovery refs from cleanup.
See `references/runtime-operations-rewind-fork-move.md` before a rewind.

## Session Moves

`[session.move]` bounds "Continue on another computer": `max_bundle_bytes` (200 MiB, 1 MiB–2 GiB),
`max_transcript_bytes` (8 MiB, 64 KiB–64 MiB), `retention` (`336h`, `0s` deletes the sent copy at
completion), `phase_timeout` (`10m`, `1m`–`15m`; read on the source and the controller),
`writer_stop_timeout` (`10s`, `1s`–`2m`), `clone_root` (`~/Code`, absolute after `~` expansion; read
on the target) and `ignored_regenerable` (plain top-level folder names such as `node_modules`; they
are left out of the deleted-files warning and the release preview, but removal still deletes them).
`compozy session move-to-profile` reads the same list: it copies every Git-ignored file of the
worktree except the ignored folders with these names, at any depth.
The keys are global: `compozy config set session.move.<key> <value>` and `compozy__config_set` write
the user config, and a workspace scope returns `session.move must be set in user config`. Changes
are restart-required. The wait for a running turn is not counted in `phase_timeout`; the target's
`worktrees.setup_timeout` is added to the source deadline while setup runs.

## Host Load Management

`[daemon.load]` keeps many agents from saturating the host. `daemon.load.agent_niceness` (default `10`,
`0`-`19`, `0` disables) lowers the CPU priority of each agent's process group on macOS/Linux, so the
tests, linters, and builds an agent runs inherit it; it cannot be raised back without root and is a
no-op on Windows. `daemon.load.admission_threshold` (default `1.5`, `0` disables sampling) is the
1-minute load average divided by logical CPUs above which new sessions and prompts from scheduled or
triggered automations, Loops, and scheduler wakes wait; `daemon.load.admission_max_wait` (default `2m`,
`1s`-`30m`) bounds that wait, after which the work proceeds. User-initiated prompts and sessions and
manual automation runs are never delayed. Read the live state from the `runtime.load` item of
`compozy doctor -o json` (`pressured`, `normalized_load`, `waiting`, `deferred_total`). All three keys
are restart-required.

See [subagent admission](runtime-operations-subagents.md#subagent-admission) for queue limits and CPU pressure.

## Stdio MCP Server Processes

The daemon keeps one stdio MCP server process per MCP target and launch definition, shared by tool
discovery, `compozy__mcp_status` probes, and tool calls. `[mcp.stdio]` sets `idle_timeout = "10m"`
(close an unused process), `connect_timeout = "60s"` (one launch plus MCP handshake; a slow first
start keeps running after the caller's deadline), and `max_concurrent_calls = 8` (in-flight requests
per process, `1` through `64`). `mcp.status_probe_timeout = "15s"` bounds one status probe of any MCP
server. Runtime catalog discovery shares this timeout across its visible sources, capped at half
the hosted bind window. A slow source is omitted without canceling healthy discovery or shortening
tool-call deadlines. `mcp.tool_call_timeout = "5m"` (at most `24h`) limits one tool call on any MCP server
after the request goes out. Each MCP progress notification starts the limit again. `tool_timeout` on one
server overrides it. All five are restart-required, user-scope only, and rejected in workspace and profile
layers; none is agent-mutable.

A call that reaches its limit fails with `tool_timed_out` / `call_timed_out`. The message names the server,
the limit and the setting that changes it. The call may still run on the server, so read its state before you
send the call again.

A stdio server of a project starts in the project root, also for a session in a worktree, so `"."` is the
project folder. `cwd` selects another folder: an absolute path, or a path inside the project. A user or
profile server without `cwd` starts in its own home, and a relative `cwd` is refused there.

A process that fails to start or exits unexpectedly is relaunched only after an exponential backoff
(1 second doubling up to 60 seconds); requests inside the window fail fast with `mcp_unreachable`
and a diagnostic naming the remaining wait. `compozy__mcp_status` diagnostics append the redacted
stderr tail of the current or last process. When a server stops, every process in its process group
stops too, including a background helper that the server started. `npx` and `uvx` package caches persist in
`$COMPOZY_HOME/cache/mcp/npm` and `$COMPOZY_HOME/cache/mcp/uv`.

Each server gets its own `HOME`, `XDG_CONFIG_HOME` and `XDG_CACHE_HOME` under `$COMPOZY_HOME/mcp/homes/`. The
folder stays between two starts, so sign-ins and caches of the server persist. It is removed when the
operator deletes the server in Settings, or at a daemon start after 30 days without use when no definition
names the server. The server does not see the operator's home. `home_policy = "operator"` on the server gives
it the operator's home. A `HOME` entry in `env` or `secret_env` has priority.

The tool calls of one CompozyOS session share one MCP session on each remote server, so state such as an open
page or a transaction stays between two calls. It ends when the session stops, after `idle_timeout` without a
call, or when the sign-in or the definition changes.

## Turn Off A Provider

`providers.<id>.enabled = false` turns off a provider the operator doesn't use. It is global and
profile config only (workspace layers are rejected), applies live, and defaults to `true`. Set it with
`compozy config set providers.<id>.enabled false`, `compozy__config_set`, or
`PATCH /api/settings/providers/{name}/enabled`.

- Inventories (`compozy provider list`, `GET /api/providers`, Settings) keep the provider with
  `enabled: false`; selection surfaces (pickers, model catalog, `compozy__provider_models_list`,
  `compozy__subagent_capabilities`, usage) drop it.
- New starts, stopped-session resumes, runtime changes and loop/goal runs on it fail with
  `provider_disabled` (HTTP 409); running sessions continue. Fallback chains and roles skip it.
- The default provider can't be turned off (`provider_default_disable_rejected`); change
  `defaults.provider` first. Re-enabling removes the key and an emptied `[providers.<id>]` block.

## Runtime MCP Switch And External Tool Policy

See [listed schemas](native-tools-discovery.md#listed-schemas) for `tools.hosted_mcp.schema_max_bytes`.

`[tools.hosted_mcp].tool_list_threshold` is experimental and read at daemon startup. The default
`0` keeps the full MCP listing. Set a positive count to defer tools from external servers above
that count in Claude ACP sessions that have `compozy__tool_search`. Search, list, or inspect a
callable match to register it under its real name. Other providers keep the full listing.

`[providers.<id>] runtime_mcp` decides whether a runtime CLI loads its own MCP servers (the ones in
its own files, listed read-only by `compozy mcp list`) in CompozyOS sessions. Default `"load"`.
`"off"` is accepted only for `claude`, `copilot` and `qwen-code`; any other provider fails validation
with `runtime_mcp_unsupported` ("<Runtime> always loads its own MCP servers; runtime_mcp can only be
\"load\""). The key is live: set it with `compozy config set providers.claude.runtime_mcp off`,
`compozy__config_set`, the provider PUT behind Settings → Providers, or the switch on that runtime's
group in Settings → MCP servers. Open sessions apply it on their next message (one reload, reason
`runtime_mcp`).

- Claude: `off` launches with a strict MCP config and claude.ai connectors disabled. When the machine
  has a managed `managed-mcp.json`, the stored `off` stays valid but has no effect, and the inventory
  reports the switch unavailable with a note.
- Copilot and Qwen Code: `off` passes one `--disable-mcp-server <name>` per server in the session's
  runtime inventory (Copilot also `--disable-builtin-mcps`), recomputed at every launch. A server added
  to the runtime file later triggers a reload at the next message. If that inventory cannot be read,
  the `off` launch is refused instead of loading servers silently.
- Always-on agents keep their existing isolation whatever the value.

`tools.policy.external_default` keeps its values (`disabled` default, `ask`, `enabled`) and now
applies only to MCP sources without operator consent: project-file servers waiting for approval.
Servers added through CompozyOS, servers in operator-owned home files, enabled extensions and their
servers are admitted regardless. `enabled` admits unapproved project servers; `disabled` and `ask`
keep them waiting and never start them. `ask` still prompts per call for consented sources. Dynamic
tools stay denied. Grant `external_default` and `trusted_sources` in user or personal profile config.
Workspace and workspace-profile layers can only restrict inherited policy: `disabled` is stricter than
`ask`, which is stricter than `enabled`, and trusted sources are intersected with the preceding layer.
Omit the trust list to inherit it; `[]` removes all trust. Attempted grants are ignored with one warning
per daemon process. Project files cannot grant their own consent or read-only trust. Approval workflow: `references/tools-and-skills-mcp.md` (MCP Activation And Consent).

## Provider Sign-In Recovery

`session.auth_recovery` controls how long a turn waits when the provider sign-in goes missing mid-turn:
`enabled` (default `true`), `window` (`10m`), `initial_delay` (`15s`, doubles per retry), and
`max_delay` (`1m`). It is global-only (workspace-scope writes are rejected) and restart-required. See
`references/runtime-operations-session-lifecycle.md` for the recovery behavior.

## Idle Session Settings

`session.supervision.idle_release_after` (default `30m`, `0` disables) frees the agent process of an
idle, resumable session; the session is never ended (see `references/runtime-operations-supervision.md`). Web
Settings → General → "Pause idle agents after" edits it, and the general settings HTTP/UDS DTO
carries it as `config.idle_release_after` (omit it on update to keep the current value). It is
restart-required. `session.limits.timeout` and the DTO field `config.session_timeout` are deprecated
and enforce nothing: no session ends when they elapse. They stay readable and writable through v0.9
(a non-zero value logs a load warning, and a PATCH that sends a non-zero `session_timeout` gets a
`Warning` header) and are removed in v0.10.0. Never set them to bound session lifetime.

## Busy Session Input

`[session.busy_input] steer_boundary_timeout` defaults to `"45s"` and is restart-required.
For operator steering without native injection, it bounds the wait for all open tools before
cancellation and reprompt. `"0s"` preserves immediate cancellation; negative durations are invalid.
If the adapter emits no tool events, steering queues after the turn instead. Explicit interrupt
always cancels immediately. `default_mode` still defaults to `steer`; choose `queue` for after-turn
follow-ups on every provider. Read `steer_delivery` in the acceptance receipt: `pending_boundary`
waits for tools and `after_turn` queues; native injection keeps its existing delivery values.

## Session Messaging

`[session.messaging]` bounds agent-to-agent messages sent with `compozy__session_prompt` (or
`compozy session prompt --from-session`). Values apply when the daemon starts.

- `rate_limit_messages` (default `30`, 1–10000, `-1` disables) and `rate_limit_window` (default `10m`,
  1s–24h): the per sender→target budget, counted from durable admissions. A send past it returns
  `message_rate_limited` (HTTP 429) with `limit`, `window`, and `retry_after_seconds`; only that send
  is refused.
- `reply_watch_ttl` (default `24h`, 1m–720h; `0s` never expires): an outstanding `notify_on_complete`
  watch, including one awaiting a follow-up, wakes its sender with the `expired` outcome at the
  original deadline and stops counting as work.
- `queue_promote_after` (default `2m`, 10s–24h; `0s` disables): a queued agent message or coalesced
  monitor wake waiting on a target in one turn this long is injected as steer when the provider supports injection and no
  operator input waits. A failed injection returns to after-turn queue delivery; it never interrupts.

## Agent Overrides

`[agents.overrides.<name>]` replaces `permissions`, `provider`, `model`, `reasoning_effort`, `speed`, or
`fallback_chain` of the effective agent named `<name>` without forking its AGENT.md. Unset fields and the prompt keep
tracking the source. Global, profile, and workspace layers merge per agent and per field. A changed
provider drops the definition's `command`, `model`, and `reasoning_effort`; a changed model drops its
`reasoning_effort`, unless the table restates them. `[[agents.overrides.<name>.fallback_chain]]` uses the
AGENT.md route shape and replaces the whole chain; the narrowest layer that sets it wins and
`fallback_chain = []` clears it. It is a trust root for native config tools
(`config_trust_root_forbidden`), and `compozy config set` refuses the scalar fields from an agent
session (`agent_override_operator_only`). `compozy config set` rejects
`agents.overrides.<name>.fallback_chain` for every caller as an unsupported config path, so the chain
is set only by editing `config.toml`; only the operator writes it. See `references/agent-definitions.md`.

## Retired Memory And Compaction Settings

For automatic learning, use the [instance switch](agent-memory.md#automatic-memory). Keep these retired keys inactive.

A `config.toml` (global, profile, or workspace) that still carries settings of the removed memory and
CompozyOS-side compaction features loads without failing. On load, CompozyOS archives these settings
in place: the `memory` table and its sub-tables, `roles.dream`, `roles.checkpoint_summary`,
`roles.memory_extractor`, `roles.memory_controller`, `session.compaction`, every
`[[automation.triggers]]` entry whose `event` is `memory.consolidated`, and the hook matcher keys
`compaction_reason` and `compaction_strategy`. The values move, commented and inactive, under
`# Archived retired memory and compaction settings; these values are inactive.` at the end of the same
file, every other setting is kept, the daemon logs `config.retired_keys_archived` once, and the next load
finds nothing to archive. It is non-fatal: if the rewrite is refused because the file changed
concurrently, or fails because the file or its directory is not writable, the loader logs the warning
`config.retired_keys_archive_failed` (`path`, `reason`), loads with the retired values inactive, leaves
the file untouched, and retries on the next load. Treat that warning as work to do: fix the permission
or finish the edit. (A file whose only retired settings are the older `skills.marketplace` values still
fails the load when its rewrite cannot publish.) `compozy config set` on a retired key is still refused.

`compaction_reason` and `compaction_strategy` in an `AGENT.md` hook matcher are ignored with one
`agent.retired_entries_ignored` (`agent`, `entries`) warning and the file is not rewritten (other
invalid fields still fail).

A later release removes both shims. v0.6.1 shipped without them and a v0.6.0 file that
still held these values stopped the daemon from starting; v0.6.2 restores them. Replace the matcher
keys with `compaction_trigger`.

Still rejected, as in v0.6.1: the same matcher keys in a `SKILL.md` or an extension manifest,
`memory.consolidated` extension automation triggers, and retired memory manifest entries. They fail
only that skill or extension. An installed extension whose packaged resources fail to load is skipped
with an `extension.resources.skipped` warning (`extension`, `error`) and the daemon still starts.

## Auto-Title Role

`roles.auto_title.enabled` defaults to `true` and gates the daemon-owned title pass for unnamed user
sessions after their first persisted assistant response. The remaining `roles.auto_title.*` fields
select its agent, provider, model, reasoning effort, and ordered fallback routes. Role changes are
Live desired state for later invocations at global or workspace scope. Explicit names win; disabled
or failed generation leaves the session unnamed. Generation has a fixed 60-second deadline with no
configuration key. The title child is input-only: it gets no provider tools or hosted MCP, and a
Claude route skips the operator's Claude Code tools, MCP servers, plugins, skills, settings hooks,
CLAUDE.md files, and auto-memory. A failed attempt records `role.auto_title.failed` (`operation`,
`attempt`, `max_attempts`, `retry_on_later_turn`, bounded `error`) and is retried on a later turn,
at most three attempts per session:

    compozy logs --workspace <ref> --session <session-id> --type role.auto_title.failed --last 10 -o json

Other `[roles]` routing keys and the fallback-chain rules live in `references/runtime-operations-daemon.md` (Background Roles).

A fallback route may name an account with `command`, using the same grammar as
`providers.<name>.command` and `agent.command`: shell-style quoting, no shell, and leading `NAME=value`
tokens become private environment forwarded literally (no `~` or `$HOME` expansion — use absolute
paths). Empty `command` inherits the agent's command on its own provider, otherwise the route
provider's command. Parsing is the only validation (no route-count or length limit):

    [[roles.auto_title.fallback_chain]]
    provider = "claude"
    model = "haiku-4-5"
    command = "CLAUDE_CONFIG_DIR=/Users/ada/.claude-work claude --acp"

`compozy roles show auto_title` prints the `command` column; `role.fallback.used` records only
`provider_command_fingerprint` (`sha256:`), never the raw command.

## Persona Defaults

Persona defaults select the agent and session runtime used for new work: `[defaults] agent`,
`provider`, and the optional `model` and `reasoning_effort` that refine that provider. Read them through
`GET /api/settings/persona` and update them through `PATCH /api/settings/persona`. Omit `scope` for
the user layer; use `scope=profile&profile=<name>` for a personal profile layer. The response names
the effective scope, profile owner, available scopes, write target, and the `agent`, `provider`,
`model`, and `reasoning_effort` defaults (empty fields are omitted). Profile updates affect only later
work started under that profile. The four keys are `session-rebind`: they apply to new sessions without a
daemon restart. `defaults.timezone` still requires a restart. `permissions.mode`, `agents.soul.*` and
`agents.overrides.*` are also `session-rebind`.
Only the operator can set or remove `permissions.mode` or `agents.overrides.*` through the CLI.

`model` and `reasoning_effort` require `provider` and apply only to sessions whose provider comes from
`defaults.provider` and whose agent omits `model`; an explicit session runtime wins. A layer or write
that changes or deletes `defaults.provider` drops the model and reasoning saved for the previous provider, and
`compozy install` replaces them with its own model choice. Scalar writes use
`compozy config set defaults.model <id>` and `compozy config set defaults.reasoning_effort <effort>`
(or `compozy__config_set`); set the provider first. Web Settings → General → Session defaults edits the
same keys; the retired `/settings/defaults` route redirects there.

## Command Palette

`[cmd_palette]` owns `fallback_targets`, the live `personalization` flag, and the
`[cmd_palette.aliases]` command-to-alias map. `fallback_targets = ["agent"]` enables the agent row for
a non-empty query without a strong result; `[]` disables it. Enter creates a new default-agent
session with the query as its opening prompt, and no query is sent before Enter. Aliases are
workspace-scoped vocabulary: 1–32 characters, no whitespace, and unique per workspace. Read or
write scalar settings with `compozy config get|set cmd_palette.<key>`. Use the typed
`GET|PATCH /api/settings/cmd-palette` surface for live fallback and personalization controls, and
`compozy cmd-palette alias set|clear` for atomic alias changes through the daemon.

## Window Manager

`[window_manager]` controls global behavior defaults for new-window placement (`tab` or
`beside_focus`), small-viewport fallback, focus policy, the swap modifier, bounded history, desktop
transitions, gaps, and shortcuts. The retired keys `raise_on_focus`, `drag_away_policy`,
`group_move_modifier`, `snap.*`, `bindings.top_center`, and `bindings.bottom_center` still load with
one `warning:` and are ignored; `new_window_policy = "floating"` loads as `"tab"` with a
warning. Remove them instead of setting them. Every `window_manager.*` path is
live-applied only after the complete candidate validates; a failed apply keeps the prior active
generation. Workspace topology overrides remain part of revisioned layout documents rather than a
second Settings scope. Field detail lives in `references/window-management.md` (Configuration and hooks).

Shortcut entries accept a string, a string array, an empty binding, or an indexed range for
`desktop.switch` (`1..9`) and `window.tab.jump` (`1..8`). Read
`compozy config get window_manager -o json` to inspect daemon defaults and the effective map before
writing an override. The daemon expands
ranges and validates the full map atomically; a collision stores nothing.

Use `compozy cmd-palette bindings` to read the workspace effective keymap, aliases, dormant
extension defaults, and conflicts. `bind|unbind` mutate workspace bindings; `--overwrite` transfers
a conflicting chord from the owner named by the daemon.

`[window_manager.global_shortcuts]` maps any registry command ID to one desktop-global chord. It
defaults `palette.summon.global = "meta+shift+Space"`. Use `compozy cmd-palette bind <id> <chord>
--global` or `unbind <id> --global`; `--overwrite` transfers a collision atomically. The daemon owns
intended bindings, while each Electron shell reports its own `registered`, `failed_in_use`,
`failed_permission`, or `unsupported` state. A plain browser cannot register these chords.

## Attention

`[attention]` controls operator notification delivery. `toasts` and `sound` default to `true`,
and `system` defaults to `false`. Every `attention.*` config path applies live as one validated
candidate.

Workspace mutes are profile-owned state, not `config.toml` keys. Read or replace the default
profile's mute set with `GET/PATCH /api/settings/attention?scope=user`; use
`scope=profile&profile=<name>` for another profile. A muted workspace receives no notification
event, but its attention rows and counts remain unchanged. Workspace removal deletes every profile's
mute row through the workspace foreign key.

Omit `config.muted_workspaces` when changing only delivery channels; this preserves the selected
profile's current mute set. An explicit array replaces that set, and an empty array clears it.
A replacement referencing a removed or unknown workspace is refused with 404 and preserves the
previous complete policy. The open Web policy rereads after the workspace catalog observes deletion.

Use `compozy config get attention.toasts|sound|system --profile default` to read global delivery
controls and `compozy config set attention.toasts|sound|system <value> --scope user` to change them.
An omitted write scope selects the active owner, which can be a profile overlay rather than the
global policy. The typed Settings route above provides the complete view. The title count is always
on and is not a config key.

## Terminal

Every `[terminal]` path applies live. The eleven keys are:

| Key                        | Default   | Validation                                                                                                               |
| -------------------------- | --------- | ------------------------------------------------------------------------------------------------------------------------ |
| `default_shell`            | `""`      | Empty, a bare executable name, or an absolute path. Empty: account login shell, then `$SHELL`, then zsh/bash/sh.         |
| `shell_integration`        | `true`    | Boolean.                                                                                                                 |
| `scrollback_bytes`         | `1048576` | Positive integer.                                                                                                        |
| `detached_ttl`             | `"24h"`   | Positive duration.                                                                                                       |
| `exit_retention`           | `"15m"`   | Positive duration.                                                                                                       |
| `agent_idle_ttl`           | `"10m"`   | Zero or a positive duration. `"0s"` turns the rule off.                                                                  |
| `recording`                | `false`   | Boolean; records new terminals created by terminal open operations through supported CLI, API, and native-tool surfaces. |
| `recording_retention_days` | `30`      | Positive integer.                                                                                                        |
| `max_per_workspace`        | `32`      | Positive integer, counted per profile and workspace.                                                                     |
| `max_per_daemon`           | `128`     | Positive integer; daemon-global.                                                                                         |
| `max_subscribers`          | `16`      | Positive integer per terminal.                                                                                           |

Use `compozy config get|set|unset terminal.<key> -o json`, then read the same path back. The native
`compozy__config_*` mutation surface does not expose these paths. Profile overlays may set the ten
profile-scoped keys, but reject `terminal.max_per_daemon` with `profile_config_key_denied` because it
governs one daemon. Workspace overlays remain valid.

`agent_idle_ttl` closes an idle shell that an agent opened. The time starts at the end of the run or at
the last output, whichever is later. The rule never closes a busy shell or a terminal that an operator
opened. See `terminal.md` for the full conditions.

## Shell Session Preferences

`shell.sessions.sort` persists ordering (`created`, `name`, `last_activity`, `attention`, or `manual`).
`shell.sessions.group_by` accepts `none`, `project` (default), or `profile`.
`shell.sessions.computers` accepts `together` or `separate` (default).
`shell.sessions.always_on` accepts `inline` (default), `strip`, or `drawer`; it places always-on agents.
These user-scope keys apply live to windows without a choice for that option.
List and Kanban share the window's choices. The Web stores its choices in window state.
Use `compozy config get|set shell.sessions.<key>` or `GET/PATCH /api/settings/shell`.
PATCH preserves omitted preferences and returns the apply receipt and the effective config.
Shell settings responses omit `computers` and `always_on` when the operator or agent has not set them.

`shell.appearance.ui_font` and `shell.appearance.mono_font` hold the Interface and Code font family
names shown in Settings › Appearance › Text (empty = the built-in Figtree / Geist Mono). They are
daemon-wide, so every connected Web and desktop client repaints with them; a family missing on one
device falls back to the built-in stack there. Each value is one family name of letters, digits,
spaces, `-`, `_`, `.`, or `'` (at most 128 characters); anything else fails with
`shell_config_invalid`. `Geist Variable`, `Inter Variable`, `Instrument Sans Variable` and
`JetBrains Mono Variable` ship with the app and load only when chosen or previewed in the font list.
`compozy config set shell.appearance.mono_font "JetBrains Mono Variable"` sets one;
`compozy config unset shell.appearance.mono_font` (or PATCH `""`) restores the default.

`shell.appearance.text_size` (`small`, `default`, `large`, `larger`) scales every text size of the
Web and desktop apps together, and `shell.appearance.letter_spacing` (`tight`, `default`,
`relaxed`, `wide`) sets the interface text tracking; the terminal keeps its own size. Both are
daemon-wide and live. Unset reads as `default`, and PATCH `"default"` or `compozy config unset`
removes the key. Any other value fails with `shell_config_invalid`.

`shell.sessions.scope` remains stored and functional as legacy breadth intent
(`workspace` or `all-workspaces`). Writes return a deprecation warning naming `group_by` and the topbar
globe. While grouping is unset, either scope value reads `group_by=project`; an explicit grouping wins.
The response's `legacy_scope` reports `value`, whether the user overlay is `explicit`, and a durable
`revision` that advances even for same-value writes. Default-only scope is never a breadth instruction.
Do not write the legacy key in new clients: a later release removes it.
`group_by = "project"` takes effect only under All projects and `profile` only under All profiles;
an inapplicable value renders as `none` without being rewritten, so one project's list stays flat
under the default. An explicitly persisted `none` stays flat. Unknown values fail with
`shell_config_invalid`. Breadth (All projects versus one project or User) is browser state owned by
the topbar globe, not a config key.

## Provider Adapters

`provider_adapters.auto_update` (default `true`) installs eligible releases of the managed ACP
adapters in the background. `false` stops updates and the first background install. The daemon still
checks, reports, and repairs an installed version, and the first session start still installs the
adapter. The key is user/machine scope only and applies live. A workspace config that sets it fails to load. Use
`compozy config set provider_adapters.auto_update <true|false>`.

## Provider Usage

`[provider_usage]` is experimental, user/machine scope only, and applies live. Workspace config that
sets it fails to load (`provider_usage settings are global-only`) and profile overlays reject it
(`profile_config_key_denied`).

| Key                                               | Default | Notes                                                                                                   |
| ------------------------------------------------- | ------- | ------------------------------------------------------------------------------------------------------- |
| `provider_usage.enabled`                          | `true`  | `false` removes the tray meter, stops collection, and empties envelopes.                                |
| `provider_usage.refresh_interval`                 | `5m`    | Background cadence, `1m`–`1h`.                                                                          |
| `provider_usage.providers.<id>.enabled`           | `true`  | Canonical built-in or configured provider ID; `false` hides that provider.                              |
| `provider_usage.providers.claude.keychain_access` | `false` | macOS consent for Keychain reads; interactive authorization is local-only; revocation clears the token. |
| `provider_usage.providers.agy.keychain_access`    | `false` | Consent to read the Antigravity CLI login on macOS, Linux, or Windows.                                  |

Use `compozy config set provider_usage.<key> <value>` or `GET/PATCH /api/settings/provider-usage`
(the PATCH body carries the complete `config` section; the response adds read-only
`keychain_supported`, `true` only on a macOS daemon). Agents may change `enabled`,
`refresh_interval`, and `providers.<id>.enabled` through `compozy__config_set`, but not
`keychain_access`: consent is operator-only. With existing consent, scheduled collection may
reread the routed Keychain item through `security` after a noninteractive metadata check. Unsafe
metadata prevents the read. An item change racing that check can briefly prompt; a 1.5-second
background timeout terminates the reader and reports `keychain_read_timeout`. Explicit local
refreshes may request OS authorization; agents cannot request interactive refreshes. CompozyOS never exchanges Claude Code or Antigravity refresh tokens. `keychain_access` under any other provider is rejected with `is only valid for agy or claude`.

On Linux, Antigravity reads the unlocked Secret Service keyring over the daemon user's D-Bus session.
On Windows, it reads the daemon user's Credential Manager. An unavailable store reports `provider_unavailable`.

## Activity Record And Storage

`observability.enabled = false` stops the record of prompts, agent messages, thoughts, plans, tool
calls, and token use in the event log that `compozy logs` reads. Turn outcomes, permission and
clarification requests, and lifecycle events stay. The value also stops the OpenTelemetry export and
the retention sweep, so earlier activity stays. Conversations, token totals, and budgets do not change.
The `[observability.otel]` keys are in `references/runtime-operations-diagnostics.md`.

`observability.max_global_bytes` is a warning level. CompozyOS deletes nothing when the databases
reach it. The `observability.transcripts.*` keys are deprecated, have no effect, and are removed in
v0.10.0. Do not set them.

## User-scope execution directory

`[user_scope] work_dir = "~"` selects the User execution directory. A personal profile overlay may
replace it. Resolution expands `~` and requires an existing absolute directory, otherwise returning
`user_scope_work_dir_invalid`. Validation is deferred until use; changes affect later starts.
The execution directory contributes no workspace or workspace-profile configuration.

`@user` is a public User reference, never a registered workspace id. CLI workspace resolution forwards
it verbatim. Project-only routes refuse it with `user_scope_unsupported`; worktree routes take
precedence with `user_scope_worktree_unsupported`. New registrations and renames reject `user`,
`global`, and names starting with `@` (`workspace_name_reserved`). Registration also rejects both the
operator home and `COMPOZY_HOME` (`workspace_home_forbidden`).

User work upgrades from the former `COMPOZY_HOME` pseudo-project without registering a replacement.
The daemon verifies profile journal rows and retained blobs, keeps the source journal as `.migrated`,
and copies layouts before removing the old registration. Worktree-bearing sources and sources used
by Loop-targeting automations remain projects. Migration collisions and workspace-only bindings are
retained in `user_scope_migration_archive`; progress is recorded in `user_scope_migrations`.
Do not remove retained directories or bypass a migration refusal. Reserved-name aliases still work
with a warning, and a later release removes them. On data selectors, `global` resolves only a migration-created alias;
on window-manager surfaces it always means the reserved partition. `@user` always means User.

## Always-on agents

Use the home `config.toml` for these settings. Merge keys into existing tables.
The example shows the defaults and one optional inspection pattern.
All settings in this example apply live. An open request keeps its original `expires_at`.

```toml
[roles.action_review]
enabled = true

[roles.background]
enabled = true

[agents.always_on]
hold_timeout = "72h"
delivery_check = true
repeat_limit = 4
routine_suggestions = true
monthly_usd_limit = 0
monthly_token_limit = 0

[remote.push]
reminder_delays = ["15m", "4h"]
quiet_hours = "22:00-08:00"

[[tools.terminal.inspection]]
argv = ["go", "version"]
```

Inspect the applied values and the target instance.

```sh
compozy config reload -o json
compozy config apply-history -o json
compozy roles show action_review
compozy roles show background
compozy agent instance show assistant --workspace site --json
```

For built-in tools, use `compozy__config_get` with `{"path":"agents.always_on.hold_timeout"}`.
Use `compozy__agent_instance_get` with `{"agent":"assistant","workspace":"site"}` to inspect the instance.
Read `monthly_budget`, `global_monthly_budget`, `follow_ups_enabled` and `auto_memory_enabled`.
The last two switches start enabled. See [agent memory and follow-ups](agent-memory.md#automatic-memory) for operator commands.

### Roles and controls

Both roles accept only `enabled`, `provider`, `model` and `reasoning_effort`.
By default, they use the agent's provider. An explicit provider can send data to another provider.
The daemon selects an available economy model with a lower input price. Otherwise it retains the agent's model.

- `action_review` evaluates eligible actions without tools. If review cannot run, the operator decides.
- `background` handles extraction, automatic memory, routine suggestions and delivery checks without tools.
  Check-ins retain their own tool permissions. When the role is disabled, they retain the configured triage route.
- `hold_timeout` sets the expiry of new held actions. Blocking approvals keep `approval_timeout` (default `"12h"`).
- `delivery_check` checks whether a main session delivered the requested result.
- `repeat_limit` stops repeated actions. Set 2–20 or use 0 to disable the limit.
- `routine_suggestions` enables suggestions from repeated work. The operator decides whether to create a job.
- `reminder_delays` accepts up to two increasing positive durations from the original request.
  Use `[]` to keep only the first notice. Quiet hours defer reminders until the local end time.
  Use `quiet_hours = ""` to disable the interval.
- Terminal inspection has no custom patterns by default. Specify an executable name first.
  Use `*` only as a complete argument. Include only commands that inspect data.

### Monthly budgets

Only the operator can change or resume monthly budgets.
Set the shared limits in the home configuration. Usage totals stay separate for each profile.
Profile and workspace files cannot set these keys.
Zero or an absent monthly value removes that limit. A daily limit is optional.
The daemon counts usage for the local calendar month. Unpriced usage makes the USD total a lower bound.
Use a token limit to cover models without prices.

The daemon sends one warning at 80%. At 100%, new autonomous work waits.
Active work can finish. The operator can still converse with the agent.
The pause survives a restart.

Each monthly command replaces both instance limits. Specify both to retain both.
Use a separate command for daily limits.

```sh
compozy agent instance budget assistant --workspace site --monthly-usd 20 --monthly-tokens 500000
```

For a monthly pause, the operator can resume one instance with `compozy agent instance resume assistant --workspace site`.
Use `compozy agent instance budget resume --all-agents` for the shared limit.
See [always-on operations](runtime-operations-always-on.md) for decisions and recovery.

### Proactive checks

Proactive checks use `[agents.heartbeat]` limits: `max_concurrent_triage = 2` and
`max_interval = "24h"` (at least `quiet_backoff_cap`). `[agents.always_on]` retains
`max_proposals = 2` and `triage_timeout = "10m"`.
`[agents.always_on]` was renamed in v0.5.1. Its old config paths are rejected since v0.5.3 with
errors naming the replacement; a saved table with the old name migrates on load. See "Identity and kind" in
`references/agent-definitions.md`. Validation messages name `agents.always_on.*`.
All must be positive; `max_proposals` cannot exceed 20. Changes take effect after daemon
restart. Cadence, enabled state and event retention use the existing `[agents.heartbeat]`
settings. Boot settles interrupted checks before scheduler timer traffic starts.

`cases.retention` (default `"8760h"`) sets how long a case stays after its work ends. `"0s"` keeps
all cases; any other value must be at least `"48h"`. Set it in the global `config.toml`. A case with
live work never expires, and a change applies at the next maintenance sweep. Quiet heartbeats follow
`agents.heartbeat.wake_event_retention` instead.

Timer checks double the interval after each three consecutive quiet outcomes, capped by
`agents.heartbeat.quiet_backoff_cap` (default `"4h"`). Failures back off exponentially, capped
by `agents.heartbeat.max_interval`. `agents.heartbeat.fatigue_limit` (default 10) pauses the
instance after consecutive failures; both new settings must be positive. A reported outcome resets the delay to the resolved cadence.
Finalization persists the delay with the outcome; retries do not compound it. Explicit checks
update outcome streaks but preserve the timer deadline, as do cancelled occurrences.

Proactive proposals are deduplicated within each instance against reports from the last 24 hours,
regardless of delivery state. Identity uses sorted unique item keys, or a lowercase title with
collapsed whitespace when no keys remain. Body edits do not create a new identity. A batch with
only duplicates records `duplicate_suppressed` without inserting another report; mixed batches
retain only new proposals. Deduplication and finalization commit in the same transaction.

`agents.heartbeat.triage_provider` optionally overrides the provider used for hidden
proactive checks while keeping the agent's main session provider unchanged (empty by default).
`[agents.heartbeat.triage_models]` maps provider names to model IDs for hidden
proactive checks. It is empty by default. An explicit background model takes priority.
For the same provider, a configured triage model takes priority over automatic economy selection. A more specific configuration layer replaces the map; an empty
table clears it. Model IDs and provider names must be nonempty and trimmed.
When the provider rejects the configured model or runtime options, the check finishes
`failed` with reason `triage_config_unavailable` and a detail naming the rejected value.
That configuration diagnostic does not advance `failure_streak`, so it never triggers the
`fatigue_limit` pause. Timer checks retry it only after `max_interval`; fix the model and run
a manual check, or wait for the next timer check, to resume normally.

HEARTBEAT.md `context.include` selects proactive collectors. Omitting `context`
uses all seven collectors, including `follow_ups`. An explicit `include: []` disables them.
The empty list survives saves, reloads and policy rollbacks.

### `[agents.heartbeat.sources]`

These settings are daemon-wide and require a restart. Workspace and profile overlays are ignored with a warning.

```toml
[agents.heartbeat.sources]
scripts_enabled = true
timeout = "30s"
max_concurrent_polls = 4
max_per_agent = 8
max_items = 20
max_output_bytes = 262144
max_state_bytes = 16384
failure_threshold = 3
env_allow = []
```

`timeout` must be 1s–5m; concurrent polls and sources per agent 1–32; items 1–100; output 4 KiB–4 MiB; state 1 KiB–256 KiB; failure threshold 1–20. Scripts require operator hash approval even when enabled. `env_allow` names daemon variables explicitly passed to scripts.

### Check-in tool bounds

`[agents.always_on]` accepts `check_in_tools = "enabled"` (`disabled` restores
no hosted tools in triage), `check_in_max_tool_calls = 25` (1–100),
`check_in_max_write_calls = 5` (0–50), and `check_in_audit_retention = "720h"`
(24h–8760h). Attempts count toward the total cap; only allowed writes count toward
the write cap. Listing never spends budget. Retention removes audit rows daily.
Operator-authored MCP declarations support `read_only_tools` with raw tool names;
extension/catalog declarations cannot override classification.

`[agents.always_on].auto_accept_per_day` defaults to 20 and accepts 0–200.
It limits auto-accepted proposals per instance over a rolling 24 hours. Zero
disables auto picks. Queue capacity, approved authority, active lifecycle state,
deduplication, fatigue and unattended limits still apply. A queue-cap miss leaves
the proposal waiting and does not fail the completed check-in.

## Client request budget

`[client] request_timeout` (duration, default `30s`, bounds 5s–30m) bounds one unary CLI request to the
daemon. `COMPOZY_CLIENT_TIMEOUT` overrides it for one invocation and wins over the file; both sources
reject an out-of-range value. Streams are not bounded by it. Extension installs, extension updates and
marketplace source changes or refreshes are not bounded by it either, because the daemon limits their
downloads. `compozy session move-to-profile` is not bounded by it, because the daemon limits the move.
Profile and workspace layers reject `client.*`. Set it with `compozy config set client.request_timeout 2m`.

A command that carries its own wait adds it to this budget: `terminal exec --yield`, `browser ... --timeout-ms`,
`provider usage refresh --wait`, and `automation jobs trigger --wait`. `tool invoke` and `extension exec` add the
longest approval and answer (24h10m). `extension install` and `extension update` wait without a limit. Do not raise
`client.request_timeout` for these commands. An expired budget ends a `terminal exec` command, a browser action or a
tool call that runs inside the request.

Hosted MCP calls with no caller deadline get a separate transport budget. The
proxy allows the highest finite tool wait (24h), the maximum tool approval wait
(10m), and the configured `client.request_timeout` for the response. An
unbounded clarification or extension tool wait remains open while the daemon
reports progress. If the daemon stops responding, the proxy closes the request
when that budget elapses. Caller deadlines and cancellation still apply.
