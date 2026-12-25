---
id: TA-automation-last-run-agent
area: TA
title: Agents read each automation's last run from the list calls
persona: Ada
journey: J-24
expected: "Every job and trigger item from `compozy automation jobs|triggers -o json`, `GET /api/automation/{jobs,triggers}` over HTTP and UDS, `compozy__automation_{jobs,triggers}_{list,get}` and the single-item get routes carries `last_run` {id, status, started_at, ended_at when ended, skip_reason for a skipped fire stored as canceled}, equal to the first run of `…/{id}/runs?limit=1`; an automation that never ran omits the key. The CLI human table shows a Last Run column (failed 7h ago; — when it never ran; skipped for an overlap and missed for misfire_grace_exceeded, never canceled); `-o toon` adds last_run_status and last_run_started_at. `--target agent|loop|agent_instance` (and the `target` query/tool input) filters both lists server-side with honest totals (`task` target creation returns `automation_target_retired` in v0.9.0 while pre-v0.9.0 `job.task` records load disabled). Every other verb, route, argument and output is unchanged, and the Web listing row shows the same truth."
entry_points: `compozy automation jobs|triggers`; `GET /api/automation/jobs`; `GET /api/automation/triggers`; `compozy__automation_jobs_list`; `compozy__automation_triggers_list`
qa_status: partial
bug_ids: BUG-20261103-target-instance-id-accepted
fix_status: fixed
retest_status: verified
fix_commits: 4056dbcc2
evidence: .compozy/tasks/automations/screens/; .compozy/tasks/automations/reports/q1-qa-walk.md (Round 2); docs/qa/reports/artifacts/2026-11-03-stays-on-hardening-qa/ (2026-11-03 always-on QA walk)
last_report: docs/qa/reports/2026-11-03-stays-on-hardening-qa.md
overlaps: TA-web-automations-listing; TA-schedule-catchup-overlap
---

New in the Automations spec (task 07; US-034, US-035; ADR-003). Produce one completed, one failed, one `self_overlap` skip and one never-run automation of each kind, then compare the four surfaces against `…/runs?limit=1` for the same ids and against the Web row text. Check a workspace-scoped read never returns another project's runs in `last_run`.

## Always-on event delivery

Create a workspace webhook trigger with `--target-instance`, sign one delivery and inspect its
completed run: `session_id` is empty and metadata identifies the stored instance event and check
status. Run the check with a provider advertising read-only mode, including an attempted edit.
The edit is refused, a proposal retains trigger/run/event source IDs, and the main has no new user
message. Repeat with `ext.acme.ticket`; it uses the same dispatcher. Disable checks and verify the
run explains why no check reads the event. A missing target fails the run while keeping the trigger
enabled. Verify pause retains events, retention counts omissions, and a successful check consumes
only its bounded batch.

Backend evidence: `daemon.TestInstanceWebhookCheckIntegration` (signed HTTP ingress, real ACP,
SQLite and public proposal read), `automation.TestDispatchInstanceEvents`, and the canonical
`globaldb.TestInstanceEventDelivery` / `TestInstanceWakeTransactions` suites. Results are recorded
in `docs/qa/reports/2026-11-03-stays-on-hardening-backend.md`; Web presentation remains separate.

QA verification 2026-11-03 (always-on event delivery, soh/qa 583415ef5, isolated acpmock lab): Partial. A workspace webhook trigger with `--target-instance inbox` accepted one signed delivery (HTTP 200). The completed run had `session_id: null` and metadata naming `instance_event_id`, instance, trigger and `instance_event_check_scheduled: true`. The read-only check produced proposal `arpt-…` whose sources carry `event_id`, `trigger_id` and `run_id`, and the main gained no user message (`webhook-run.json`, `inbox-reports.json`). With checks disabled, the run reported `instance_event_reason: checks_disabled`. Finding: `--target-instance <instance-id>` first demands `--prompt` with an error naming `--agent`; once given a prompt it stores the ID as `agent_name`, and every delivery returns 404 `trigger_target_instance_not_found` (BUG-20261103-target-instance-id-accepted). Not walked: an `ext.*` event, a failed run for a missing target, retention counts, and evidence of the refused edit.

Re-walk 2026-11-03 on 4056dbcc2: the trigger flow passes (other legs remain as recorded above). BUG-20261103-target-instance-id-accepted is verified fixed. `--target-instance ainst-…` is rejected at create time ("is an agent instance id; target an always-on agent by its agent name"). `--target-instance inbox` without `--prompt` creates the trigger. A signed delivery completed with `session_id: null`, and the check produced a proposal whose source summary is readable text (`rewalk-trigger-create.txt`, `rewalk-webhook.txt`).

## Manual job admission and explicit waits

With an agent job whose turn lasts longer than the trigger client's request timeout:

1. Trigger through CLI JSON, HTTP, UDS and `compozy__automation_jobs_trigger`. Each
   returns the same run envelope with a nonempty id, session id and `running` status
   after prompt acceptance, before the turn finishes. CLI exits 0.
2. Let the requesting client disconnect or reach its deadline. Read the returned run:
   it keeps running and later records its real terminal outcome. Concurrency and
   fire-limit admission still apply while that turn is active.
3. Opt in with CLI `--wait --timeout 5m`, HTTP/UDS `?wait=true&timeout=5m`, or native
   `{wait:true,timeout:"5m"}`. A finished turn returns its final outcome. An expired
   wait returns the running admission receipt and leaves execution active.
4. Refuse invalid waits and timeouts before admission. A pre-admission prompt failure
   returns an error. Loop targets retain their delegated correlation receipt (retired `job.task`
   definitions load disabled in v0.9.0 and never dispatch).
5. Stop the isolated daemon through its supported shutdown flow. Manual dispatches
   are canceled and joined; their final run state is persisted.

Regression coverage belongs to the automation manager, shared handler, CLI transport
and native-tool suites, plus the daemon/ACP integration journey.

QA impact 2026-12-25: `last_run` of a job also has `failure_streak` and `paused_job` on the run that
reached the failure limit. Compare CLI, HTTP, UDS and the native tools for one paused job. The fields are
absent on each other run.
