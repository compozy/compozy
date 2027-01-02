# Runtime Operations: Diagnostics

Read `references/runtime-operations.md` first. It has the safety rules and the list of families.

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

Three doctor codes cover always-on features:

- `automation_precheck_failed` in the category `task`. Read `failing_prechecks`, and then the last error in the history of each automation.
- `native_app_permission` from the check `runtime.native_apps`. Read `state`, `enabled` and `platform`.
  On macOS, also read `accessibility`, `screen_recording` and `input_monitoring`. Only a person can change these permissions.
- `agent_move_unfinished` from the check `runtime.agent_moves`. Only the operator sees it. Read `move_id` and `phase`, and then the suggested status command.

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

For `legacy_database`, stop CompozyOS and preserve a cold copy of the complete containing `COMPOZY_HOME` or workspace `.compozy` family. Identify the originating release and a supported lossless upgrade path; if none exists, report the migration gap instead of resetting released user state. Preserve every sibling database and SQLite sidecar together; never edit migration history or move one live file. For `schema_ahead`, first use a newer compatible CompozyOS binary against the stopped, intact family—the state-preserving recovery. A separate fresh home is not recovery of the existing data; data loss requires the operator's explicit recorded decision. If CompozyOS reports SQLite corruption, stop it and cold-copy the complete containing family before inspection. CompozyOS leaves the named database and its `-wal` and `-shm` sidecars unchanged instead of quarantining or recreating them; diagnose a copy, then restore a complete known-good family and preserve retained state while an explicit recovery/migration decision is made. Stopped-daemon provider-auth, extension, and MCP-auth direct opens emit one JSON error document with `diagnostic.code` set to `legacy_database` or `schema_ahead`; use its surface and canonical-path evidence instead of parsing prose. `compozy doctor -o json` runs diagnostic probes; `--only`, `--exclude`, and `--quiet` bound the probe set for agents.

Use `compozy doctor -o json` to inspect the latest `runtime.memory` snapshot.
HTTP and UDS return the same report at `GET /api/doctor`. There is no native doctor tool.
When `enabled=false`, set `daemon.memory_report_interval` above zero and restart the daemon.

- Compare `resident_memory_bytes` across reports. The field `resident_memory_peak_bytes` records the highest value since startup.
- Inspect the Go heap, goroutine count and uptime. The daemon omits `non_go_memory_bytes` when the operating system cannot report current memory use.
- Check `sqlite_cache_bytes` after two idle minutes. SQLite releases idle writer pages without closing the session database. This measurement works without telemetry export.
- Compare `tool_catalogs` with `tool_catalog_bytes` and `session_rows` with `session_rows_bytes`. The field `history_cache_bytes` measures decoded transcripts.
- Check `hosted_sessions_http` and `hosted_sessions_stdio` for the number of live sessions on each tool transport.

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
`update-history.jsonl`. `--no-status` omits `status.json`, `doctor.json` and
`providers.json`. `manifest.json` lists what was omitted or truncated. The daemon keeps at most 500 crash bundles for 30 days, so a session's `crash_bundle_path` can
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

## Local database storage

Use `compozy daemon storage -o json` for a read-only report across the local home.
Read `databases[].totals` first. Check `partial` before you compare free bytes, objects or event types across groups.
Check `sampled`, each group's `inventory_partial` and `unreadable`, and each object's `lower_bound`.
The inventory covers up to 8,192 entries per directory. Details cover the eight largest files per group.
Multiply `free_pages` by `page_size` for reusable space. Session content covers up to 4,096 recent events per file.
Check `sample_fraction` for the share of recorded bytes in inspected files. Never extrapolate sampled event bytes to the whole home.
Use `--full --kind core` for exact sizes. Other kinds are `telemetry`, `search`, `session` and `workspace`.
Omit `--kind` for all groups. Full scans can take minutes. Each object has a separate read transaction.

## Local CPU export

Read `observability.pyroscope.enabled` (default `false`) and `observability.pyroscope.port` (default `4040`) with `compozy__config_get`.
Only the operator can change these global keys. Changes require a daemon restart.
The daemon also requires `observability.enabled`. OTLP is independent.
The daemon sends complete 15-second CPU profiles to Pyroscope on IPv4 loopback. Manual and automatic captures interrupt export.
In Grafana Explore, select Pyroscope and the CPU profile for `compozy-daemon`. The daemon dashboard shows metrics from OTLP.

## Slow SQLite statements and requests

Read `observability.slow.statement_threshold` and `observability.slow.request_threshold` with `compozy__config_get`.
Each duration defaults to `1s`. Zero restores the default. The daemon rejects negative durations.
Only the operator can change these global keys. Changes require a daemon restart.

Local diagnostics work without OTLP export. Successful slow GET requests appear at `info`, except for event streams and WebSocket upgrades.
Session, terminal and browser waits, tool calls and manual profiles do not trigger automatic request captures.
Group `slow SQLite statement` warnings by `database` and `statement_id`.
Use `statement_shape` to locate the query in the code. It shows up to 400 bytes of normalized SQL.
The daemon omits comments and masks literals, quoted identifiers, parameters and `IN` lists.
Each group permits one warning per minute, with 256 groups per minute.
The statement threshold also identifies slow writes for automatic capture.

With metric export on, compare `compozy.db.read.duration` with changes in `compozy.db.pool.wait.count` and `compozy.db.pool.wait.duration`.
Read duration includes the time that the caller spends between rows until the result closes.
The counters measure waits for a connection and cumulative wait seconds.
Group by `compozy.db.kind` (`core`, `telemetry`, `search`, `session` or `other`).

## OpenTelemetry Export

`[observability.otel]` exports daemon traces and metrics over OTLP. It is global-only and every key
is `restart-required` (apply reports `restart-daemon`). Workspace config that sets it fails to load
(`observability.otel settings are global-only`), workspace-scope writes are rejected, and profile
overlays deny the `observability` block. Export also needs `observability.enabled = true`.

| Key                                       | Default            | Notes                                                                                   |
| ----------------------------------------- | ------------------ | --------------------------------------------------------------------------------------- |
| `observability.otel.enabled`              | `false`            | Master switch.                                                                          |
| `observability.otel.protocol`             | `"http/protobuf"`  | `"http/protobuf"` or `"grpc"`.                                                          |
| `observability.otel.endpoint`             | `""`               | `""` → `OTEL_EXPORTER_OTLP_ENDPOINT` → `http://localhost:4318` (`grpc`: `:4317`).       |
| `observability.otel.traces` / `.metrics`  | `true`             | Per-signal switches.                                                                    |
| `observability.otel.sample_ratio`         | `1.0`              | `0`–`1`; new traces and unsampled parents. A sampled external parent is always kept.    |
| `observability.otel.metric_interval`      | `"60s"`            | Minimum `"5s"`.                                                                         |
| `observability.otel.service_name`         | `"compozy-daemon"` | `^[A-Za-z0-9._-]{1,64}$`.                                                               |
| `observability.otel.slow_db_write_ms`     | `50`               | `db.write` span threshold; `0` disables write spans.                                    |
| `observability.otel.forward_to_providers` | `false`            | Operator policy: providers started afterwards receive OTLP env and `TRACEPARENT`.       |
| `observability.otel.headers.<name>`       | none               | `env:` or `vault:observability/` refs only; edited in the file (`compozy config edit`). |

`OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_PROTOCOL`, `OTEL_EXPORTER_OTLP_HEADERS`, and
`OTEL_SERVICE_NAME` fill only values `config.toml` does not set (a written value wins even when it
equals the default; an empty `endpoint` is not set; a non-empty headers table replaces env headers).
Only the process environment counts, never a workspace `.env`. They are validated only while export can run
(`observability.enabled`, `otel.enabled`, and a signal on). `OTEL_SDK_DISABLED=true` or both signals off reads `disabled`;
`OTEL_RESOURCE_ATTRIBUTES` is ignored.

Operator-only: `compozy__config_set` refuses every `observability.otel.*` key with
`config_trust_root_forbidden`. Agents read keys with `compozy__config_get` (header values read as `[REDACTED]`: agent-facing
output masks every `env:`/`vault:` ref, so only the operator's `compozy config get` shows them;
`OTEL_*` values never appear) and runtime state from `compozy status --json` `.otel` or
`GET /api/status`: `state` (`disabled`, `inactive_observability_disabled`, `ok`, `degraded`),
`protocol`, `endpoint_host`, `sample_ratio`, `forward_to_providers`, `traces`/`metrics`
(`enabled`, `last_export_at`, `last_error_class`, `failed_exports`), and `dropped_spans`. Error
classes: `http_400`, `http_401`, `http_403`, `http_404`, `http_413`, `http_429`, `http_5xx`,
`unavailable`, `deadline_exceeded`, `tls`, `header_ref_unresolved`, `other`. A missing `otel`
object means an older daemon (unknown). Exports carry IDs and registered names only, never prompt
text, tool payloads, paths, or secrets.

Provider forwarding: with `forward_to_providers = true` and export running (not disabled, inactive,
or degraded at start), providers started afterwards receive `OTEL_EXPORTER_OTLP_ENDPOINT`,
`OTEL_EXPORTER_OTLP_PROTOCOL`, `OTEL_EXPORTER_OTLP_HEADERS` (`name=<resolved value>`),
`OTEL_RESOURCE_ATTRIBUTES` (`compozy.session_id=…,compozy.agent=…`), and `TRACEPARENT` from the
sampled `acp.process.spawn` span. **This is an operator policy, not covered by the daemon privacy
guarantee:** the provider decides what it exports (possibly prompt text or tool payloads) and
receives the resolved header values. Agent-defined `OTEL_*` values win. Status shows
`forward_to_providers: true` and the human line ends with `forwarding to providers`.
