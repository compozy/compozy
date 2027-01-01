# Native Tools: Check-Ins of Always-On Agents

Read `references/native-tools.md` first. It has the safety rules and the list of families.

## Heartbeat Tools

Authored context tools: `compozy__agent_heartbeat_status`, `compozy__agent_heartbeat_wake`.
Wake `source` may be omitted for `manual`; explicit values must be exact documented enum members.
The native schema rejects empty or padded values before dispatch. A dry run writes nothing and
reuses a matching persisted policy snapshot ID when available.
For Heartbeat status in User scope, omit `workspace` or set it to `@user`.
A workspace session selects its own workspace when it omits `workspace`.
For heartbeat status, `include_session_health: true` requires a nonblank `session_id`;
otherwise the tool returns `tool_invalid_input` naming `session_id`.

## Instance proactive checks

Call `compozy__agent_instance_check` with `id` or the `agent` and `workspace` pair. Select a `mode`.

- Agents need approval for `run` (default). This mode shares the timer slot. It returns `occurrence_id` or a stopping `gate`.
  During a source poll, `source_poll_in_flight` blocks the run.
- `dry_run` (legacy `dry_run: true`) polls without admission or changes to state or status.
- Only `read_preview` accepts `instruction` and `required_reads`. It uses a model turn and the live slot.
  It blocks writes and publishes no report. Budget holds return `gate: "daily_budget_paused"`. Busy slots return `no_slot`.

Dry runs and previews require instance ownership and workspace read access.
With `context.sources`, results include `sources` outcomes (`id`, `result`, `items`, `more`, `duration_ms`, optional `error`)
and digest keys `source:<id>:<item key>`.

Poll `compozy__agent_instance_occurrence` with the instance selector and `occurrence_id` until `state` changes from `running` to `finished`.
Reads stay within the authorized profile and instance.
Inspect `result`, `reason`, `read_status`, `unsatisfied_reads`, `read_evidence`, `tool_calls` and optional `report_id`.
Previews add `preview: true`, `preview_proposals` and optional `preview_summary`.

For previews and scheduled `agent_instance` jobs, specify `required_reads` rules such as
`{"id":"thread","tool":"mcp__mail__get_thread","expected_args":{"threadId":"A"},"require_complete":true}`.
Each rule needs a unique ID and a successful, permitted read. Complete coverage is the default.
Match `call_seq` to the same tool and `matched_read_ids`. Never infer absence from `incomplete_read`.
For provider rejection, inspect the instance's `triage_remediation`.
Set rules with `compozy__automation_jobs_create` or `compozy__automation_jobs_update`. Send an empty array to remove them.

Without `required_reads`, each check audits all allowed gateway reads.
Only a later successful call to the same tool with the same final input clears a failure.
For `observed: true`, match `unsatisfied_reads[].call_seq` to `tool_calls[].seq`. The `read_id` identifies the tool.
`call_incomplete` indicates a timeout, cancellation, open call or unknown outcome. Inspect `error_code` for the cause.
A check can retain proposals with `read_status: "incomplete_read"`.
Inspect the occurrence even if a repeated failure has no new report.

- `compozy__agent_instance_get` returns `sources` by default. Each has `id`, `kind` or `script`,
  `status` (`pending_first_poll`, `ok`, `failing`, `unavailable`, `disabled`, `unapproved`),
  `failure_streak`, optional `error`, `next_poll_at` and `awaiting_approval`.
  Request `result_view: "full"` for poll timestamps and `last_item_count`.
- `compozy__agent_instance_checks` requires `enabled`. Only the operator can enable checks.
  The daemon schedules the first check one interval ahead. The instance's agent can disable checks.
- `compozy__agent_instance_skill_auto_approve` (experimental) requires the instance selector and `enabled`.
  Only the operator can enable it. Agents that try receive `skill_auto_approve_operator_only`.
  The instance's agent can send `enabled: false` even under a narrower tool policy.
  When enabled, the daemon immediately approves up to 3 high-confidence lessons per UTC day.
  Each must change only skills this instance installed. The resulting tree must run nothing automatically. See `skill-authoring.md`.
- `compozy__agent_instance_clear_main` requires the operator and instance selector.
  It discards the main conversation and starts a new provider thread with the same session ID.
  It preserves queued inputs, agent memory and the instance. It rejects an absent main, an active turn or `dry_run`.
  A provider account or backend mismatch needs no reset. The next wake rotates the thread and replays the transcript.

For operators, `compozy agent instance check <agent> --workspace <workspace>` waits for the result.
`--no-wait` returns the occurrence ID. `--dry-run` inspects gates without admission.
Read results with `compozy agent instance occurrence <occurrence-id> -o json`.
Change scheduling with `compozy agent instance checks on|off <agent> --workspace <workspace>`.
After an upgrade, checks stay off for existing instances until the operator enables them. Only the operator can resume a fatigue pause.
Quiet triage removes its hidden session. Proposals publish a report and notification without a main prompt.

## Check-in source catalog

`compozy__agent_heartbeat_sources` is read-only. Pass `agent`, `workspace`, and `result_view: "full"` to list
scoped extension `kinds` (including `params_schema`), local `scripts` and their approval
status, `scripts_enabled`, and effective `limits`. The full view returns the same catalog JSON as
`compozy agent heartbeat sources <agent> -o json` and HTTP/UDS source discovery.

## Check-in call audit

`agent_instance_check_ins` includes `occurrence_id`, `tools_status`
(`enabled`, `disabled`, `unavailable`) and `tool_calls`. `proposals.cases` lists the case `id`,
`attempt_id`, `proposal_index` and `proposal_title` of each picked proposal; read the case with
`compozy__case_get`. `agent_instance_reports`
projects `tool_calls` counts from the durable audit. Tool descriptors expose `access`
(`read` or `write`) and `check_in_writable` (whether it belongs in the check-in
write selector). Each attempt records decision, outcome, redacted argument
preview and effect (`none`, `done`, `maybe`); tool results are never stored.
CLI `instance reports` text prints per-proposal pick state and `auto_accept_status`
plus the tool summary. `instance check-ins` text has WHEN, OUTCOME, TOOLS and
PROPOSALS columns, with counts such as `1 auto-accepted, 1 waiting`.
An otherwise silent check-in with completed or uncertain writes publishes an
`activity` report. Cancellation retains its outcome and discards pending source state.
Triage cannot create approval or clarification requests. `compozy__clarify` and other
interaction tools are always denied (`check_in_tool_not_writable`). With no main
session, every check-in call is denied `check_in_no_main_session`. Only the operator can approve standing
check-in authority through the heartbeat authority CLI or HTTP/UDS routes; there is
no authority-approve native tool.
