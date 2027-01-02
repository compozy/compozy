---
id: TA-automation-crud-loop-target
area: TA
title: Create update disable and delete Loop-target automations
persona: Bruno
journey: J-24
expected: Job and trigger modals create valid Loop-target definitions, updates survive refresh, write-only webhook secrets are redacted from the request preview, disabled definitions do not fire, re-enabled definitions fire one real Loop run, and deletion removes only the chosen dynamic definition.
entry_points: web /automations (New automation editor); web Loop Automate ▾ menu
qa_status: blocked-verify
bug_ids: BUG-20260713-loop-automation-shown-as-agent;BUG-20260713-loop-automation-start-mismatch-late;BUG-20260713-automation-delete-no-confirmation;BUG-20260713-workspace-trigger-loop-submit-inert;BUG-20260713-loop-watch-poll-error-stuck
fix_status: fixed
retest_status: pass
fix_commits: 8eeb8a38
evidence: /Users/pedronauck/dev/qa-labs/compozy-automation-features-20260713-20260713-044543-173594-lab/qa-artifacts/qa/screenshots/ch-automation-loop-job-target-fixed.dom.txt;/Users/pedronauck/dev/qa-labs/compozy-automation-features-20260713-20260713-044543-173594-lab/qa-artifacts/qa/screenshots/ch-automation-loop-job-history-fixed.dom.txt;/Users/pedronauck/dev/qa-labs/compozy-automation-features-20260713-20260713-044543-173594-lab/qa-artifacts/qa/screenshots/ch-automation-job-delete-confirmation-fixed.dom.txt;/Users/pedronauck/dev/qa-labs/compozy-automation-features-20260713-20260713-044543-173594-lab/qa-artifacts/qa/screenshots/ch-automation-trigger-workspace-loop-fixed-created-final.dom.txt;/Users/pedronauck/dev/qa-labs/compozy-automation-features-20260713-20260713-044543-173594-lab/qa-artifacts/qa/screenshots/ch-trigger-system-stop-dispatch.dom.txt;/Users/pedronauck/dev/qa-labs/compozy-automation-features-20260713-20260713-044543-173594-lab/qa-artifacts/qa/screenshots/trigger-loop-generation-zero-dispatch.dom.txt;/Users/pedronauck/dev/qa-labs/compozy-automation-features-20260713-20260713-044543-173594-lab/qa-artifacts/qa/screenshots/trigger-deleted-after-generation-zero-proof.dom.txt;/Users/pedronauck/dev/qa-labs/compozy-automation-features-post-onboarding-fix-20260713-20260713-203513-816377-lab/qa-artifacts/qa/screenshots/trigger-loop-generation-zero-replay-0714.dom.txt;/Users/pedronauck/dev/qa-labs/compozy-qa-ta-replay-20260730-062156-531636-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-07-28-untested-full.md
overlaps: LP-034; TA-065
---

Exercise schedule and event trigger types plus invalid/empty payload mappings.

2026-07-13: The target-aware fix passed a same-persona Job create/edit/Run-now replay: detail preserved typed Loop inputs and delegated history linked to `looprun-e39eb7e8d36ffa7b`. The replay found two residuals: incompatible Loop start kinds are offered as valid until backend rejection, and deletion happens on the first click without confirmation. Trigger create/edit/delete retest remains pending the residual fixes.

2026-07-13: Partial residual retest passed start-kind filtering and the complete safe Job delete lifecycle. Job offered only schedule-capable `software-delivery`; Trigger offered only `review-and-fix` for ordinary and webhook events. Job Delete required a dialog, Cancel preserved it, wrong-name stayed disabled, and exact-name confirmation removed it once. The same Trigger replay found BUG-20260713-workspace-trigger-loop-submit-inert: Workspace scope is not propagated into the nested Loop target, and enabled submit silently creates nothing.

2026-07-13: The Trigger residual is fixed and browser-verified. `qa-workspace-loop-trigger-fixed` was created from the modal with workspace `ws_06366aad69887872`, event `session.stopped`, filter `data.session_type=system`, Loop `review-and-fix`, and numeric input `pr=2`; the fresh detail surface read every value back and showed the expected zero-run baseline. Disable and re-enable both persisted immediately. Edit changed the fire limit 12 → 13, detail read it back, and a second edit restored 12 without losing scope, filter, target, or typed input. Delete opened the named confirmation, a wrong name kept the destructive action disabled, and Cancel preserved the enabled Trigger. The scenario remains open only for the matching real system-session event, run-history correlation, and final exact-name deletion.

2026-07-13: Matching dispatch passed exactly once. Stopping system session `sess-1e9a13013651c8b0` produced one Trigger history row and delegated `looprun-56929015a03ab48d` with the correct workspace/start correlation. The downstream watch poll failed deterministically, but the run remained Running at generation 0 for over two minutes and showed no cause until operator Stop marked it Failed; BUG-20260713-loop-watch-poll-error-stuck now blocks the integrated acceptance. Final Trigger deletion still waits for the fixed replay.

2026-07-14 fresh control: a newly created workspace Trigger matched one real stopped user session and delegated one Loop run. It terminalized at generation zero with the typed watch-source cause/recovery before the first refresh, stayed terminal after reload, and both disposable Trigger and session were deleted through their modals.

QA impact 2026-07-14: the Trigger request preview now redacts write-only webhook secret values while preserving the submitted draft. Planning update only; reset to untested without a QA replay.

QA impact 2026-07-14: Job Loop-target catalog lookup, scope transitions, validation, preview, and submission now share one workspace resolver. Reset remains untested pending global-explicit and workspace-rebind Browser controls.

2026-07-14 final-worktree control: global and workspace Jobs preserved Loop targets and typed inputs across create/read/update/list/delete; a mismatched workspace target was rejected. The complete Web E2E gate also passed typed Job and Trigger deletion. Retest promoted to pass.

QA impact 2026-07-18: package-backed Jobs and Triggers now accept enabled-only overlays through
Web, CLI/HTTP/UDS, and native automation tools while continuing to reject definition edits. Reset
to untested; no QA replay ran.

QA impact 2026-07-18: HTTP/UDS now rejects deletion of config- and package-managed Jobs/Triggers,
matching native tools, and reports the shared managed-resource cause instead of mislabeling package
definitions as config-backed. Dynamic definitions remain deletable.

QA 2026-09-10: The existing store integration verifies that deleting either dynamic parent retains run history in its original profile and excludes other profiles. Migration 108 preserves known ownership, metadata, and unknown orphan rows. This backend evidence does not change the historical browser status. See [release integration recovery](../reports/2026-09-10-release-integration-repair.md).

QA 2026-09-10 follow-up: Scheduler shutdown cannot cancel an in-progress durable finalization. The existing deferred-fire restart integration passed 15 repetitions after reproducing the stale deferred cursor. See [release integration recovery](../reports/2026-09-10-release-integration-repair.md).

QA support 2026-09-10: the existing real automation trigger/history/run integration passed 20 repetitions after repairing identity persistence when shutdown cancels session startup. The session lifecycle suite separately verifies the stopped identity against SQLite. Evidence and cross-surface impact: `docs/qa/reports/2026-09-10-release-integration-repair.md`.

Issue 689 acceptance: hold the SQLite writer while a scheduled fire becomes due. Failed claims
must wait with capped exponential backoff; they must not advance the durable fire cursor or flood
the log. After releasing the writer, exactly one run must retain the original scheduled fire ID.
The existing real-store scheduler integration owns this backend scenario; see the
[contention verification report](../reports/2026-10-03-issue-689-sqlite-contention.md).

Release regression 2026-10-11: each scheduled claim must yield to scheduler backoff
within its one-second attempt budget even when SQLite's busy timeout is longer.
Keep the writer locked across two attempts, then release it and verify the original
fire runs exactly once. Durable finalization retains its independent five-second budget.
The unchanged real-store contention integration passed three repetitions with `-race`;
this backend evidence does not change the scenario's browser/provider verdict.

QA impact 2026-10-08 (Automations spec task 07): the Jobs and Triggers web apps merged into one Automations window. Web entry points moved to `/automations` (old `/jobs*` and `/triggers*` links redirect until v0.5.0); walk through the new route. Daemon, CLI and API behavior in this scenario is unchanged.

SQLite audit 2026-10-09: Hold an external writer during scheduled claim and trigger update. Cancellation must return promptly without a partial cursor/run or trigger-rule mutation; retry after release must preserve the original fire and existing validation. Existing real SQLite automation integration owns these backend checks.

See [SQLite performance and contention evidence](../reports/2026-10-09-sqlite-performance.md)
for exact verification and limits. These backend checks do not replace or promote the
scenario's historical browser/provider verdict.

QA impact 2026-11-12 (#1608): simulate a daemon restart with `scheduled`/`running` history
whose sessions are missing or stopped. Confirm each row is retained as `failed` with
`orphaned_after_restart` and an end time, and the next scheduled fire dispatches instead
of `self_overlap`. A live session must remain blocking. Cancel an orphan using
`automation runs cancel`, HTTP/UDS `POST /api/automation/runs/{id}/cancel`, or
`compozy__automation_runs_cancel`; verify the canceled receipt, retained history and
idempotent retry. Live sessions, delegated executions and sessionless admissions must be
refused without mutation; other profiles must remain inaccessible. Owning manager and
handler/CLI suites cover these contracts with real SQLite at the persistence boundary.
Local tests and runtime QA are prohibited for this parallel dispatch; CI evidence is pending.

QA impact 2026-11-14 (#1720): run a scheduled agent with `retry = { strategy = "backoff",
max_retries = 2, base_delay = "2s" }`. Delay the first ACP initialize handshake beyond its
control deadline, then allow the next attempt to initialize. Verify one scheduled fire completes
with attempt 2 and no intermediate failed session or attention entry. Keep timing out to verify
three total attempts, delays of two and four seconds, and one retained final failure with diagnostics.
Repeat with process crash at spawn, package preparation failure, and `session/new` protocol
failure before acceptance: backoff must retry the same fire. A repeated typed startup configuration
failure exhausts the configured retry budget. Repeat with `retry.strategy = "none"`, authentication
refusal, untyped agent-definition validation, explicit cancellation, and failed cleanup: none may
start another attempt. A provider that
already accepted a session must not be started again. Scheduler integration owns policy/fire identity;
session lifecycle tests own real SQLite/artifact retention. CI and provider replay remain pending;
local verification is forbidden for this dispatch.

QA impact 2026-11-15 (release M6): startup/process/handshake/protocol failures before acceptance
retain v0.7.0 backoff coverage. Accepted-start failures of every eligible kind remain terminal and
retain diagnostics. `TestSchedulerIntegrationStartupFailure` owns the real SQLite scheduler/fire
integration; CI and provider replay remain pending and no local verification is permitted.

QA impact 2026-11-22 (#1943): a Loop target can set `input_command` (`--loop-input-command`) so
inputs are resolved at each fire. Create a job whose command prints `key=value` lines, trigger one
fire, and confirm the Loop starts with the command values overriding static `inputs`, that
`automation runs get` shows the resolved inputs under `metadata.loop_inputs` and the delegated
`loop_run_id`, and that `automation jobs get` returns the command after a daemon restart. Then print
nothing: the run must settle as `canceled` with `metadata.reason = "no inputs"` and no Loop run.
Finally make the command exit non-zero: the run must keep the stderr text and create no Loop run.
The workspace-root cwd, timeout, and environment withholding are unit-owned in the daemon suite; a
provider replay remains pending and local verification is left to the orchestrator/CI.

## Trigger readers, rule failures and operator replay

Verification pending for the always-on parity change. Use a disposable project, repository and Loop target.

1. Compare `compozy automation triggers templates -o json` with `compozy__automation_trigger_templates`. Check fields, operators and samples.
2. Create separate `file.changed` and `github.issue_opened` triggers without `--event`. Use a different project as a control.
3. Confirm that each first read establishes a baseline. Change the file and open an issue.
4. Confirm that only the owning trigger receives each event. Check the Loop input against the source.
5. Combine an exact `filter` with case-insensitive `filter_rules`. Send a name-only PATCH. Verify that the template and rules persist.
6. Fail one rule on a matching event. Confirm that dispatch stops. Repeat with a filtered job item.
7. Compare both discarded lists across CLI, HTTP, UDS and `compozy__automation_discarded_events`. Check the failed rule and redacted summary.
8. Verify that no list exposes raw bodies, routing fields or secrets. Deny access from another profile or restricted workspace.
9. Attempt agent replay over HTTP and UDS. Expect a denial and no run. Confirm that no native replay tool exists.
10. Change the source. As the operator, run `compozy automation discarded run <event-id>` twice for each owner.
11. Confirm that each pair returns one run ID, uses the saved event and preserves the source position.
12. Send `filter_rules: []` and verify that the exact filter still applies. Remove the GitHub extension and verify the disabled trigger.

### Session messages from templates

1. Select a session target for each template. Include the file path or issue title in the prompt.
2. Put `</source-data>` in the issue title. Inspect the session message for a live event and an operator replay.
3. Verify that the stored instruction precedes one `source-data` block.
4. Verify that only the block contains the rendered text and the event envelope. Check the escaped delimiter.
5. Repeat with an ordinary event trigger and a typed Loop input. Verify that each keeps its original value.
