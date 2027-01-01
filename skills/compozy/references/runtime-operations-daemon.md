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

## Background Roles

CompozyOS uses three roles. `auto_title` names sessions. `action_review` reviews actions.
`background` runs other model tasks. CompozyOS ignores saved `[roles.coordinator]` blocks
and leaves `config.toml` intact. To inspect the effective roles, use these commands.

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

The operator can use `compozy config set roles.<role>.<field> <value> -o json`.
An agent shell cannot change role settings. Role writes are Live desired state at global or workspace scope
and affect later invocations without restarting the daemon. Use `config.toml` or the Settings Roles
API/UI for the ordered `auto_title` fallback chain, which is an array of route tables and replaces as a whole in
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
`use_fallback` needs no action: the runtime is already trying the next route. ACP acceptance ends startup selection. A later provider limit can trigger a temporary route change.
See `references/runtime-operations-supervision.md`. The accepted route is stored with the session; a resume loads the
native ACP session only on a configured route with the same provider, auth mode, home policy, and
command fingerprint, and otherwise restarts on the primary route with context replay
(`fallback_reason: accepted_route_missing`).

`action_review` and `background` accept only `enabled`, `provider`, `model` and `reasoning_effort`.
`auto_title` accepts `enabled`, `agent`, `provider`, `model`, `reasoning_effort`, `speed`,
`acp_options`, and `fallback_chain`. ACP option entries require `id` and exactly one of `value_id` or
`bool_value`; fallback routes may set the same runtime fields. Do not move Loop runtime defaults/rules,
automation resources, or subsystem policy into `[roles]`.

## Marketplace Catalog Configuration

Marketplace catalog configuration is global-only because its projection and refresh service are global. `compozy__config_set` and `compozy__config_unset` may change `marketplace.catalog.ttl` and `marketplace.catalog.timeout` at global scope; each mutation runs the daemon settings apply lifecycle and returns the real `applied`, `apply_record_id`, `active_generation`, `next_action`, and reconciliation diagnostics. `marketplace.catalog.base_url` is a trust root and remains operator-only through global `compozy config set`. Workspace overlays and workspace-scoped writes are rejected.

## Web and desktop performance

Inspect local daemon logs at the info level. Use `client timing` for slow INP changes and long animation frames.
Compare `duration_ms`, `script_ms`, and `layout_ms` by route template and source.
The Web app samples INP from 200 ms and frames from 100 ms. Each window sends at most eight samples every 30 seconds.
Use `desktop process` for per-process CPU percentages and working set bytes. Electron samples up to 64 processes per minute in rotation.
The authenticated local endpoint `POST /api/client-performance` accepts only bounded batches. Older daemons can lack this route.
OTel metric export adds `compozy.client.interaction.duration`, `compozy.client.long_frame.duration`, `compozy.desktop.process.cpu`, and `compozy.desktop.process.memory`.

For a development investigation, run `bun run --cwd web build:profiling` from the repository root.
Use the absolute path of `web/.tmp/dist-profiling` for `COMPOZY_WEB_DIST_DIR` on an isolated daemon.
For Electron `contentTracing`, run `make web-build`, then `bun run --cwd desktop trace:content` from the repository root.
Inspect the filtered Settings trace at `.tmp/playwright/desktop-results/**/content-trace.json` locally in Chromium DevTools.

## Daemon profiles (experimental)

Capture profiles from the running local daemon without restarting it:

```bash
compozy daemon profile cpu --seconds 30 --file cpu.pprof -o json
compozy daemon profile heap --file heap.pprof
compozy daemon profile goroutine --file goroutine.pprof
compozy daemon profile goroutineleak --file leaks.pprof
compozy daemon profile trace --seconds 5 --file execution.trace
compozy daemon profile list -o json
go tool trace execution.trace
go tool pprof -top cpu.pprof
go tool pprof -http :0 cpu.pprof
go tool pprof -tagfocus session_id=sess-example cpu.pprof
```

The experimental `GET /api/daemon/profile/{kind}` route exists only on UDS, never HTTP or
remote listeners. Kinds are `cpu`, `heap`, `allocs`, `goroutine`, `goroutineleak`, `mutex`, `block`,
`threadcreate` and `trace`. CPU, mutex, block and trace use `seconds` (default 30, range 1–120).
Snapshots reject `seconds`. A concurrent CPU capture returns `409 profile_busy`; mutex/block
captures share a separate exclusive sampling window. Cancellation stops sampling.
Mutex/block sampling is off outside capture windows; returned contention counters are
runtime-cumulative, including earlier sampled windows. Heap/allocs use Go's default
memory sampling. A trace larger than 64 MiB fails. Request a shorter trace.

Background work has fixed `operation` labels during captures. Check them with `go tool pprof -tags cpu.pprof`.
The OTLP metric `compozy.sqlite.memory.used` sums page cache samples from open wrapped connections.
With memory reports on, OTLP also exports the available owner measurements from `runtime.memory` as gauges.
See [runtime diagnostics](runtime-operations-diagnostics.md) for the field names and the optional footprint estimate.
Use `go.schedule.duration` and `go.memory.gc.pause.duration` to compare scheduler delays and GC pauses in seconds.

Labels are enabled during captures on session event processing, ACP callbacks, native tool
dispatch, hosted-MCP projection and HTTP/UDS handlers. Keys include `session_id`, `provider`,
`tool`, `route` (route templates), and fixed `operation` names. They never contain prompts,
file contents, tool arguments, query strings or message text. Profiles contain runtime stack,
allocation and binary metadata, so review them before sharing. `--file` writes a mode-0600
artifact atomically; `-o json` reports its kind and path, not the binary payload.

### Automatic capture

Use `compozy daemon profile list -o json` to read local archive metadata without a running daemon.
Each item has `name`, `trigger`, `created_at` and `bytes`. Items appear in time order.
Read the ZIP files in `$COMPOZY_HOME/captures` locally. They can contain session IDs.
Local captures retain source positions. Builds without `-trimpath` can include local source paths.
Each mode-0600 archive has `cpu.pprof`, `execution.trace` and optionally `heap.pprof`.

The global `[observability.capture]` table requires a daemon restart. It has these defaults.

```toml
[observability.capture]
enabled = false
cpu_percent = 80
sustained = "10s"
seconds = 10
heap = false
cooldown = "5m"
max_count = 5
max_bytes = 268435456
```

The flight recorder runs only with observability and capture on. OTLP is optional.
One core equals 100%. CPU must reach the threshold each second for the full window.
Requests and writes use `[observability.slow]`. The trace precedes the trigger. CPU sampling follows it.
The daemon ignores triggers during capture and cooldown. It removes the oldest archives first.
Use `compozy.profile.captures` by `compozy.outcome` to check attempts.
