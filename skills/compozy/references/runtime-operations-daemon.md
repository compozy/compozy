# Runtime Operations: Daemon

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

## Updating

Before global schema 255 advances to 256, stop the daemon and copy the complete home.
Include all session files, telemetry data and sidecars. This upgrade has no automatic backup.
Use a compatible binary for recovery. For an older binary, use a separate copy of the matching cold backup.
Keep the upgraded home. Later changes exist only there. Never edit the schema version.

For Cloud refresh recovery, apply migration 14 first. Upgrade and verify every refresh replica before clients send `rotation_id`.
Keep legacy replicas outside the refresh pool. A delayed retry on a legacy replica can revoke the session.
Retain the schema and signing secrets. Roll back only to a version with rotation recovery, or deploy a forward fix.
A revoked session requires a new sign-in.

`compozy update` installs the latest stable release; an install still on a v0.3.0 beta moves to it
in place. For install channels, follow the compozy.com docs instead of package managers, which may
lag the latest release.
If `runtime.managed` is true, the command does not change the runtime. This includes Linux packages and
binaries in the Go directory. Follow `runtime.recommendation` to update it.

The command checks both the runtime and desktop app, applies the runtime first, and stages a closed
app for its next launch. Use `--check` for a read-only result and `--cancel` only for a dormant
operation. The HTTP/UDS apply body is `{"targets":["runtime","app"]}` with runtime first; omit
unavailable or managed tracks. Read or control the same host-global operation through `GET /api/settings/update`,
`POST /api/settings/update/apply`, and `POST /api/settings/update/cancel` over HTTP or UDS.

Use `compozy update --if-idle -o json` when the local daemon already reports `safe_to_stop: true`.
It exits non-zero if the daemon is unsafe to stop. Use `compozy update --drain --drain-timeout 5m`
to close admission and wait before applying an available update. The default wait is two minutes.
If the wait fails, the command restores admission if it still owns the drain. A manual drain stays
in effect, including one requested during the wait. Choose one guard, and run `--check` and
`--cancel` separately.

After an update, `GET /api/status` can report `daemon.runtime_restart` when the daemon still
runs the previous executable. The Web app offers **Restart CompozyOS** if a replacement is available.
If the requested runtime version is already installed, the apply response has
`restart_operation_id`. Read `GET /api/settings/actions/restart/{operation_id}` to track this restart.

When an artifact-policy failure prevents an in-place update, follow the command's release-specific
manual replacement recommendation. The same release cannot succeed through another immediate
`compozy update` attempt.

## Daemon Drain

Use `compozy drain -o json` (or `POST /api/drain` over HTTP/UDS) to close daemon-global new-work admission while admitted prompts and claimed Loop executions finish. The stable response is `{"state":"draining"}`; repeated calls are no-ops. New session/prompt and Loop execution enqueue or dispatch attempts return 503 with `daemon is draining; new work admission is closed`, while cancellation, terminal transitions, and teardown remain available.

Use `compozy drain --status -o json` or `GET /api/drain` over HTTP or UDS to read the same snapshot
without changing admission. `safe_to_stop` requires completed boot recovery, closed admission,
and settled work, including operations preparing to start. An active daemon with no work can
still accept new work.
Queued prompts remain queued until admission reopens.

Confirm drain through `.daemon.status == "draining"` in `compozy status -o json` or the informational `daemon_draining` item in `compozy doctor -o json`. Use `compozy undrain -o json` or `POST /api/undrain` to restore `{"state":"active"}`. Drain is in-memory, applies across every workspace, and clears on daemon restart.

While the daemon is starting, new prompts return `503` with code `daemon_starting`,
`retryable: true`, and `daemon starting, retry when ready`. Wait for readiness before retrying
the same message identity. This is distinct from an operator drain, whose existing refusal stays unchanged.

## CLI Errors And Exit Codes

A failed command with `-o json` writes one JSON object to stderr: `error` has the text and `code` has the
reason. With `-o jsonl` the line is `{"type":"error","error":{...}}`. Branch on `code`, not on the text.
Errors without a more exact code use `usage_error`, `unavailable`, `timeout`, `canceled`, or
`command_failed`.

- Exit code 2: a subcommand, a flag, or an output format is not valid. The command did nothing.
- Exit code 69: the daemon does not answer (`daemon_unavailable`), or a request got no answer in time
  (`daemon_request_timeout`). After a timeout, a change can still complete. Read the result before you send
  the command again. `COMPOZY_CLIENT_TIMEOUT` or `client.request_timeout` sets a longer wait.

With `-o json`, `jsonl`, or `toon`, stderr has no progress line and no configuration warning. Run
`compozy config validate -o json` to read the warnings. `compozy daemon status` is the same command as
`compozy status`. A human table in a terminal hides empty columns and shortens long text: use `-o json`,
or `--wide` for a person.

Add `--yes` to `workspace remove`, `session remove`, `loop delete`, `vault delete`, `automation jobs delete`,
`automation triggers delete`, `extension remove --permanent`, `computer remove`, `remote unlink`, and
`remote devices revoke`. In a terminal these commands wait for the answer of a person. In all other calls they
delete and then write a warning to stderr. From v0.10.0 on, those calls need `--yes`. Delete only what the user
named: `workspace archive` and `session archive` keep the data.

`compozy tool invoke` without `--input` reads stdin to its end. Pass `--input '{}'` for a tool that needs no
input, or `--input -` to read stdin.

## CLI Errors And Exit Codes

A failed command with `-o json` writes one JSON object to stderr: `error` has the text and `code` has the
reason. With `-o jsonl` the line is `{"type":"error","error":{...}}`. Branch on `code`, not on the text.
Errors without a more exact code use `usage_error`, `unavailable`, `timeout`, `canceled`, or
`command_failed`.

- Exit code 2: a subcommand, a flag, or an output format is not valid. The command did nothing.
- Exit code 69: the daemon does not answer (`daemon_unavailable`), or a request got no answer in time
  (`daemon_request_timeout`). After a timeout, a change can still complete. Read the result before you send
  the command again. `COMPOZY_CLIENT_TIMEOUT` or `client.request_timeout` sets a longer wait.

With `-o json`, `jsonl`, or `toon`, stderr has no progress line and no configuration warning. Run
`compozy config validate -o json` to read the warnings. `compozy daemon status` is the same command as
`compozy status`. A human table in a terminal hides empty columns and shortens long text: use `-o json`,
or `--wide` for a person.

## Background Roles

CompozyOS routes daemon-owned background responsibilities through `[roles]`, currently `auto_title`
(the `coordinator` role was retired in CompozyOS v0.9.0; saved `[roles.coordinator]` blocks remain
tolerated and ignored without rewriting `config.toml`). Inspect the effective global or workspace
projection with structured output:

    compozy roles list -o json
    compozy roles list --workspace <id|name|path> -o json
    compozy roles show auto_title --workspace <id|name|path> -o json

HTTP and UDS expose the same `GET /api/roles` and `GET /api/roles/{role}` payloads. Each projection
reports `enabled`, `resolution_mode`, nullable agent/provider/model/reasoning/speed values, typed
`acp_options`, the ordered `fallback_chain`, per-field `provenance`, and
current `diagnostics`. Preserve nulls: `resolution_mode=inherit` means the invoking context decides at
invocation, not that a client should substitute `[defaults]`.

A configured authored agent that cannot be resolved produces `role_agent_not_found`; an unknown role
returns `role_unknown`. The reads are diagnostic only and never simulate a provider invocation.

Scalar role keys can be written through `compozy config set roles.<role>.<field> <value> -o json` or the
live `compozy__config_set` descriptor. Role writes are Live desired state at global or workspace scope
and affect later invocations without restarting the daemon. Use `config.toml` or the Settings Roles
API/UI for the ordered `fallback_chain`, which is an array of route tables and replaces as a whole in
a workspace overlay. A fallback may advance only at the owning invocation's pre-acceptance boundary;
an accepted ACP session is never silently rerouted, even when a later configuration step fails.
Immediately before each fallback attempt, CompozyOS emits `role.fallback.used` with the attempt,
provider, model, and `provider_command_fingerprint` when the route sets `command`; the event records
that the route was tried, not that it succeeded.

Work sessions use the agent definition's `fallback_chain` instead (agent frontmatter,
`compozy agent create|update --fallback-route`, or `compozy__agent_create`). It runs at the first
prompt of a logical session (phase `bind`) and at session-owned eager starts such as an agent-requested
spawn (phase `create`); role launches never run it. Before each fallback attempt CompozyOS writes the
session-scoped `session.fallback.used` event (`agent`, `phase`, `attempt`, `provider`, `model`,
`provider_command_fingerprint`); read it with `compozy logs --session <id> --type session.fallback.used -o json`
or `GET /api/logs?type=session.fallback.used&session_id=<id>`. Each refused route leaves one
`provider_failure` transcript marker attributed to that route's fingerprint; its `next_action` is
`use_fallback` when the refusal was `rate_limited` or `not_authenticated` and another route remains.
`use_fallback` needs no action: the runtime is already trying the next route. After ACP accepts a
route the chain never advances. The accepted route is stored with the session; a resume loads the
native ACP session only on a configured route with the same provider, auth mode, home policy, and
command fingerprint, and otherwise restarts on the primary route with context replay
(`fallback_reason: accepted_route_missing`).

Session-backed roles accept `enabled`, `agent`, `provider`, `model`, `reasoning_effort`, `speed`,
`acp_options`, and `fallback_chain`. ACP option entries require `id` and exactly one of `value_id` or
`bool_value`; fallback routes may set the same runtime fields. Do not move Loop runtime defaults/rules,
automation resources, or subsystem policy into `[roles]`.

## Status, Doctor, Logs, And Support

`compozy observe activity --days 7 --unattended -o json` reads daily permission totals by
UTC day, agent, and decision. Use `--agent`, `--profile`, or `--all-profiles` to narrow or
explicitly aggregate the profile lens. `GET /api/permissions/rollup` over HTTP/UDS accepts
`days` (1–90, default 30), `tz`, `agent`, `unattended`, and the profile selectors. `tz` is the
IANA name of the zone of the calendar days, such as `America/New_York`. Without `tz`, the days are
UTC days. The `since`, `until`, and `rollups` fields describe the complete filtered population, not
a page of audit rows.
Unattended means `automation`, `daemon`, or `extension`; unknown historical initiators,
humans, apps, and agent-session initiators are excluded when the filter is enabled.
`GET /api/permissions` takes the same selectors and returns `entries`: the newest 1,000
decisions in the window, each with `initiator_kind` and `initiator_id`. An empty initiator
means the row predates initiator tracking, so read it as unknown. Use the rollup for totals.

`compozy observe overview -o json` reads the selected profile by default. Use `--profile <name>` for
another active profile or `--all-profiles` for an intentional aggregate; combine either mode with
`--workspace <ref>` when the overview should cover one workspace. HTTP and UDS use the matching
`profile=<name>` or `all_profiles=true` query parameters on `GET /api/observe/overview`. The payload
contains attention items with only accepted verbs (`approve`, `reject`, `retry`, `open`), today's
terminal counters, 14-day run outcomes, retention-bounded daily token usage with estimated cost and
per-agent share (`--usage-window 7|30|90`), an hour-by-weekday event pulse, today's hook
counters, and freshness. Aggregate usage includes owner-labeled `usage.profiles` rows. The same
payload backs the web home dashboard.

`compozy status -o json` is the consolidated daemon-wide status surface for daemon health, providers, MCP servers, config apply status, schema migration streams, and log tail summary. To resolve skill diagnostics for one workspace, call `GET /api/status?workspace_id=<id>` or `GET /api/status?workspace=<id|name|path>`; bare `compozy status` does not select a workspace. Inspect `schema_streams` after startup to confirm that the global and telemetry streams report their expected versions, applied migration counts, and digests. An incompatible daemon-global `compozy.db` or `compozy.db.telemetry.db` is refused during boot, before readiness, and a restart checks both files before it stops the running daemon. An incompatible or damaged per-session `events.db` never stops boot: the daemon holds that session back and starts the others. A reader such as `compozy session history <id> -o json` or `GET /api/workspaces/{workspace_id}/sessions/{session_id}/history` then fails for that session only.

`GET /api/status/identity` is the bounded HTTP/UDS process and listener identity used by the native
desktop shell and Web connectivity/recovery checks. Its optional `daemon.readiness` preserves
startup and recovery phases without collecting runtime diagnostics. Use `compozy status -o json`,
`GET /api/status`, or `compozy doctor -o json` for inspection.

Status reads never actively probe MCP servers. They reuse diagnostic observations for up to
30 seconds while checking current consent, authentication and runtime identity. Without a fresh
observation, MCP health is `unknown` with `probe: skipped` and reason `not_observed` or `stale`;
this does not prove the server is unavailable. Settings MCP diagnostics and Doctor probe and refresh
this observation. Explicit native MCP diagnostics still probe independently. Authorization changes
and known runtime failures take precedence over a previous successful probe.

Read `.health.reasons` before you act on `.health.status`. Each reason has a stable `code`
(`session_<failure kind>`, `agent_command_<probe status>`, `retention_sweep_failed`), a `severity`, a
`count`, `last_at`, and a `message`. Only a `warn` reason makes the status `degraded`. Session failures count
for 24 hours, and a canceled session is not a failure.

Each entry of `.providers` has `enabled`, `in_use`, and `unverified`. `in_use` is true for the default
provider, the provider of an agent or role, and each provider with a session in the last 30 days.
`unverified` is true when no live check confirmed `state`: run
`compozy provider auth status <name> -o json` before you report a sign-in problem.

`compozy doctor -o json` also has the local items `local.config`, `local.daemon`, `local.service`, and, when
free space is low, `local.disk`. Without a daemon it prints only these items on stdout, writes the daemon error to stderr, and
exits with an error. `--only` and `--exclude` accept a check id or a category, and an unknown value gets HTTP
400 with the valid names. With `--exit-code`, exit code 70 means a warning and 71 means an error. Without it,
read `.status`. When the configuration does not load, repair it with `compozy config validate` and
`compozy config set`, which work without a daemon.

Inspect `.subprocess_health` in `compozy status -o json` and run
`compozy doctor --only runtime.subprocess_health -o json` for active ACP subprocess verdicts. With the
default `daemon.subprocess_health_escalation_threshold = 3`, three consecutive failed checks—or an
unexpected ACP process exit—quarantine or park the exact linked nonterminal Loop execution once.
Terminal executions stay terminal. After repairing the provider or command, inspect the execution
with `compozy loop executions --run-id <run-id> -o json` and recover the node with
`compozy loop node requeue --run-id <run-id> --node <node-id> -o json`; CompozyOS never restarts
the subprocess automatically. Set the threshold to `0` and restart to keep diagnostics without
execution mutation.

For workspace-scoped MCP servers, `compozy doctor -o json` also reports durable dead-runtime
marks with the workspace, entity, redacted reason, and mark time. A mark follows five consecutive
confirmed permanent failures. Ordinary attempts are suppressed until the 60-second recovery window
opens; then a runtime probe may try once, and success clears the mark without a daemon restart.
Doctor is read-only and never consumes that recovery attempt. There is no manual clear/revive
surface: use the diagnostic to repair the underlying command, configuration, permission, or
authentication problem, then let the next due runtime access recover automatically.

For unreadable session metadata, run `compozy doctor --only runtime.session_metadata -o json`.
It reports live checked/unreadable counts and at most five session/error samples, including invalid
catalog creation witnesses. Versions 4 and 5 retain their original content-addressed identities;
unknown versions and corrupted witnesses remain unchanged. Preserve the complete home before repair.
Repeated listing warnings are summarized and backed off for five minutes when unchanged;
new failures are reported on the next scan. Doctor does not validate session event databases.

For sessions that the last start could not recover, run
`compozy doctor --only runtime.session_recovery -o json`. Each `doctor.session.<id>.recovery` warning has
`session_id`, `workspace_id`, `cause` and `error` in its evidence and the next step in its message. The causes
are `corrupt`, `missing_database`, `owner_mismatch`, `schema_ahead`, `legacy_database`, `io`, `timeout`,
`stop_pending` and `other`. The daemon keeps the files of a held session and tries it again at the next start.
Do not edit, move or delete these files to make the warning go away. The probe names at most 20 sessions; a
summary item counts the rest. The daemon log has a `daemon: session held back` error for each session, up to
the limit of 300 equal messages in a minute.

Event summaries live in the sibling `compozy.db.telemetry.db`, independently of the core writer. The lossless upgrade copies and verifies bounded batches and resumes after interruption. Preserve both files and their sidecars together; missing, uninitialized or mismatched telemetry identity is a startup error, not permission to create or rebind a database. Restore the complete matching family from a cold backup.

For major schema upgrades such as `v0.8.x` -> `v0.9.0`, CompozyOS performs an automatic atomic
copy-then-swap SQLite upgrade under an exclusive lock: it stages the new database in
`$COMPOZY_HOME/upgrade/compozy.db`, writes a verified pre-upgrade backup to
`$COMPOZY_HOME/backups/compozy-<schema>-<ts>.db` with a `.ok` marker (plus an optional matching
`.telemetry.db` backup), and swaps the upgraded database in atomically. While the upgrade runs,
`GET /api/status` reports `database_upgrade_pending` or `database_upgrade_in_progress`. Pre-upgrade
database backups in `backups/` are excluded from support bundles. Historical Task tables remain
archived read-only and can be exported offline with `compozy tasks-archive export --out <file>`.

For `legacy_database`, stop CompozyOS and preserve a cold copy of the complete containing `COMPOZY_HOME` or workspace `.compozy` family. Identify the originating release and a supported lossless upgrade path; if none exists, report the migration gap instead of resetting released user state. Preserve every sibling database and SQLite sidecar together; never edit migration history or move one live file. For `schema_ahead`, first use a newer compatible CompozyOS binary against the stopped, intact family—the state-preserving recovery. A separate fresh home is not recovery of the existing data; data loss requires the operator's explicit recorded decision. If CompozyOS reports SQLite corruption, stop it and cold-copy the complete containing family before inspection. CompozyOS leaves the named database and its `-wal` and `-shm` sidecars unchanged instead of quarantining or recreating them; diagnose a copy, then restore a complete known-good family and preserve retained state while an explicit recovery/migration decision is made. Stopped-daemon provider-auth, extension, and MCP-auth direct opens emit one JSON error document with `diagnostic.code` set to `legacy_database` or `schema_ahead`; use its surface and canonical-path evidence instead of parsing prose. `compozy doctor -o json` runs diagnostic probes; `--only`, `--exclude`, and `--quiet` bound the probe set for agents. Its `runtime.memory` item reports the latest daemon-owned heap, goroutine, uptime, and resident-memory snapshot. `resident_memory_bytes` is current use, and `resident_memory_peak_bytes` is the highest value since the daemon started. Only a current value that rises from report to report shows a leak. When `enabled=false`, set `daemon.memory_report_interval` above zero and restart the daemon; there is no native doctor tool.

Commands with `--follow` (`compozy logs`, `compozy session events`, `compozy extension logs`) connect again
after the last event for about two minutes when the daemon restarts. Then they exit with code 69.

`compozy logs --follow -o jsonl` streams redacted runtime logs over SSE. Use filters such as `--session`, `--workspace`, `--run`, `--actor kind:id`, `--provider`, `--component`, `--outcome`, and `--error-only` before broad log reads. Without `--follow`, `compozy logs` returns every matching row: use `--last <n>` or `--since` for a short result. `GET /api/logs` returns one page of 200 rows by default and 1,000 rows at most. When `truncated` is `true`, send `next_before_seq` as `before_seq` for older rows, or `next_after_seq` as `after_seq` for a forward read.

`redact.enabled` controls the additive heuristic for likely credentials in content and log
messages. The daemon snapshots it at boot; `compozy config set redact.enabled <true|false> -o json` or
the live `compozy__config_set` descriptor records restart-required desired state and does not change the
running process. Exact claim-token, secret-reference, and registered-secret protections remain
active when the heuristic is disabled. Correlation IDs, hashes, digests, and fingerprints stay
structural rather than heuristic candidates.

`compozy support bundle --yes` creates a redacted support bundle and returns its path under
`$COMPOZY_HOME/support-bundles/`; `--output <path>` downloads a copy. It contains the doctor, provider,
session, event-summary, and config-apply snapshots, the 20 newest session crash bundles, and the tails
of `compozy.log`, `daemon-stdio.log` (raw daemon output with the trace of a daemon crash), and
`update-history.jsonl`. `--no-status` omits `status.json`. `manifest.json` lists what was omitted or
truncated. The daemon keeps at most 500 crash bundles for 30 days, so a session's `crash_bundle_path` can
name a removed file. A provider refusal such as a rate limit creates no
crash bundle while the provider process runs. Treat support bundles as operator artifacts, not native
tool calls.

For a failed desktop start, use `compozy app diagnose -o json` before daemon diagnostics. It returns
the redacted desktop report even when the daemon is unavailable. To save a local-only archive, use
`compozy app diagnose --bundle --yes -o json`; this explicit write never uploads or deletes data and
is separate from the daemon-owned support bundle. The archive contains `manifest.json` and may
include bounded, redacted `desktop.log` and `desktop-bootstrap.jsonl` tails from the current boot and
from a boot that crashed before it; it never includes `compozy.log`, raw logs, databases,
configuration, credentials, sessions, or transcripts.

## Marketplace Catalog Configuration

Marketplace catalog configuration is global-only because its projection and refresh service are global. `compozy__config_set` and `compozy__config_unset` may change `marketplace.catalog.ttl` and `marketplace.catalog.timeout` at global scope; each mutation runs the daemon settings apply lifecycle and returns the real `applied`, `apply_record_id`, `active_generation`, `next_action`, and reconciliation diagnostics. `marketplace.catalog.base_url` is a trust root and remains operator-only through global `compozy config set`. Workspace overlays and workspace-scoped writes are rejected.

## Daemon profiles (experimental)

Capture profiles from the running local daemon without restarting it:

```bash
compozy daemon profile cpu --seconds 30 --file cpu.pprof -o json
compozy daemon profile heap --file heap.pprof
compozy daemon profile goroutine --file goroutine.pprof
go tool pprof -top cpu.pprof
go tool pprof -http :0 cpu.pprof
go tool pprof -tagfocus session_id=sess-example cpu.pprof
```

The experimental `GET /api/daemon/profile/{kind}` route exists only on UDS, never HTTP or
remote listeners. Kinds are `cpu`, `heap`, `allocs`, `goroutine`, `mutex`, `block`, and
`threadcreate`. CPU, mutex and block use `seconds` (default 30, range 1–120); snapshots
reject `seconds`. A concurrent CPU capture returns `409 profile_busy`; mutex/block
captures share a separate exclusive sampling window. Cancellation stops sampling.
Mutex/block sampling is off outside capture windows; returned contention counters are
runtime-cumulative, including earlier sampled windows. Heap/allocs use Go's default
memory sampling. No background collector or profiling configuration is added.

Labels are enabled during captures on session event processing, ACP callbacks, native tool
dispatch, hosted-MCP projection and HTTP/UDS handlers. Keys include `session_id`, `provider`,
`tool`, `route` (route templates), and fixed `operation` names. They never contain prompts,
file contents, tool arguments, query strings or message text. Profiles contain runtime stack,
allocation and binary metadata, so review them before sharing. `--file` writes a mode-0600
artifact atomically; `-o json` reports its kind and path, not the binary payload.
