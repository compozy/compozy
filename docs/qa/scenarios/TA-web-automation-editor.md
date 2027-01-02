---
id: TA-web-automation-editor
area: TA
title: One automation editor creates and edits any automation
persona: Dora
journey: J-24
expected: "One dialog (Automation / New automation, \"Choose when it starts and what it does. You can turn it off any time.\") orders Name → Starts → Only if (events and links only) → Does → Options. Starts = On a schedule creates a job; When something happens or When another app calls a link creates a trigger. The schedule builder offers Repeats (quick picks, days, time, Edit expression with the min · hour · day · month · weekday hint) · Every… · Once with live readouts and the past-time and malformed-expression warnings. Time zone starts at the inherited zone, and each readout and next run uses the zone of the schedule. Event cards: A session starts · A session stops · A hook finishes (hook name field) · An extension sends an event; retired `memory.consolidated`, `task.*`, and `coordinator.*` events are never offered. The link start shows the User notice, Link name, Webhook ID and a write-only Signing secret. Only if rows are field, operator and value with the friendly name and path, Add a value or remove this condition for empty values, and a sample event that says Would start or Would not start. A saved exact condition has the operator is exactly until the person changes it. Does = Ask an agent (searchable agent picker, Sent as written for schedules, detail chips for events), Start a Loop (inputs, Fill Loop inputs from the event details. for events, Loop start-availability warning), or Tell an always-on agent (events and links only); Create a task was removed in v0.9.0. Options folds with a mono summary and opens itself in edit mode, with retries on, or when Off. The sentence bar (aria-live) reads Ready or Needs a fix with dashed missing parts and disables Create automation. Show preview swaps the body (next runs, or sample event with matches this sample / won't start on this sample) and Back to form keeps every value; the footer keeps the destination statement, Cancel and the primary in both views, and a blocking target issue is stated in the form view. Create toasts Created <name>. and opens the detail; a name conflict keeps the dialog open with the field error. Edit reads Edit automation · Changes apply from the next run. with Starts and Does locked and their reasons. Deep links `?create=1&start=…` and `?create=loop&start=…&loop=<name>` open preselected and leave the URL on close."
entry_points: web Automations New automation; empty-state starts; palette New scheduled automation / New automation on an event; Loop page Automate ▾; detail Edit and Set up retries
qa_status: partial
bug_ids: Q1-F1 fixed (round 3); Q1-F3 pre-existing on main, out of scope; BUG-20261103-link-trigger-stays-on-scope
fix_status: fixed
retest_status: pending (BUG-20261103-link-trigger-stays-on-scope); Q1-F1 pass
fix_commits: 1d03efe86; b0339e65e; 4893cc12e1
evidence: .compozy/tasks/automations/screens/; .compozy/tasks/automations/reports/q1-qa-walk.md (Round 3); docs/qa/reports/artifacts/2026-11-03-stays-on-hardening-qa/ (2026-11-03 always-on QA walk)
last_report: docs/qa/reports/2026-11-03-stays-on-hardening-qa.md
overlaps: TA-web-automations-first-run; TA-web-automations-shell-entry; TA-automation-crud-loop-target; MS-web-entity-modal-shell; LP-017; LP-047
---

Replaces `TA-web-automation-preview-toggle` (Automations spec task 07; US-019–US-027). The job and trigger forms merged into one editor; the footer preview toggle, the form-view target issue and the shared agent picker carry over. Predecessor history lives in `docs/qa/reports/2026-10-02-untested.md`.

Regression obligations carried over: preview and recovery directions name the available footer action (BUG-20261004-automation-preview-stale-directions); a locked or incompatible saved Loop target explains its repair (BUG-20261004-automation-locked-target-repair-copy); rejected mapping examples and hidden server validation errors stay visible (BUG-20261003-loop-mapping-example-rejected); a workspace Loop-target submit is never inert (BUG-20260713-workspace-trigger-loop-submit-inert). The unsaved-changes confirm applies on close and pointer-outside does not dismiss. Visual contract: `docs/design/opendesign/automations/automations-editor.html` (editor VC-01…05).

QA impact 2026-11-03 (always-on hardening S10): with Starts = When something happens or a link, Does offers Tell an always-on agent (locked for schedules: Only events and links can reach an always-on agent). Its inset says the agent reads the event at its next check and proposes, and points to Ask an agent for unattended work. Pick an agent with an instance and Where it runs; choosing an instance moves the trigger to that scope. A link start that tells an always-on agent keeps that project (served at `/api/webhooks/workspaces/{workspace_id}/…`, the same rule as the CLI); every other link stays in User (BUG-20261103-link-trigger-stays-on-scope). Verify the inline error when the agent has no instance in the trigger's scope, the paused note (events wait until resume), and the no-check note when check-ins are off. The saved trigger carries `target_kind: agent_instance`; `target_instance_scope` rides in the request until the generated trigger DTOs carry it. Owner: `automation-always-on-target.test.ts` (UT-061). Not walked.

QA verification 2026-11-03 (always-on hardening S10, soh/qa 583415ef5): Partial. With Starts = When something happens, Does offers Tell an always-on agent with "Its next check reads the event and proposes what to do". The inset reads "…It doesn't act on its own. For work that should run unattended, choose Ask an agent." (`10-s10-trigger-target.png`). On a schedule the option is locked: "Only events and links can reach an always-on agent" (`10b-s10-trigger-target-locked.png`). Not confirmed: in the automated browser walk, picking an agent did not stick, so the scope picker was not reached. Paper cuts: the picker lists agent names (`inbox`) rather than labels, and "Link automations always live in User" sits beside Where it runs for an always-on target.

Re-walk 2026-11-03 on 4056dbcc2 (S10): the agent picker lists labels (Inbox, Ops Lead…), and the selection sticks (`select.value = inbox`). With When something happens, Where it runs offers Northstar Pay Launch HQ, and choosing it clears the instance error (`https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/stays-on-hardening/4056dbcc2/10-s10-trigger-target.png`). Fail with When another app calls a link: after picking Inbox, Where it runs reads "inbox isn't running in Global. Start it there, or pick where it runs.", but both of its options are disabled, so the automation can't be completed (`https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/stays-on-hardening/4056dbcc2/10c-s10-link-scope-disabled.png`, BUG-20261103-link-trigger-stays-on-scope).

QA impact 2026-11-03 (#1199 vocabulary, v0.5.1): Does offers Tell an always-on agent, and its lock and inset copy read always-on. Not walked; S4 walks it on the integration head.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): Create a task target and retired `task.*`/`coordinator.*` events were removed from the automation editor; creating a task-targeted job returns `automation_target_retired` while saved pre-v0.9.0 `job.task` definitions load disabled with their history preserved.

### Schedule times

QA impact 2026-12-24 (automation times): the editor uses the cron grammar and the zone of the daemon. Not walked.

1. Set the automation time zone to America/Sao_Paulo and use a browser in another zone. Create a schedule for each weekday at 09:00. The readout, the sentence, Show preview and the detail page say 09:00 America/Sao_Paulo.
2. Compare the first next run with `next_run` in `compozy automation jobs get <id> -o json`. It is the same instant.
3. Select America/New_York in Time zone. The next runs move to that zone, also for a run after a daylight saving change.
4. In Edit expression, enter `0 8 * * MON-FRI`, `0 8 1 JAN,JUL ?` and `5/15 * * * *`. Create accepts each one. `0 8 * * 7` and `0 8 * * FRI-MON` show an error, and `0 0 31 2 *` says that no date matches.
5. Create a one-time automation with `--schedule at:2027-01-15T09:00:00-03:00`. In the web app, change only its name and save. `schedule.time` and `next_run` stay the same.
6. Create an automation with `--schedule every:1h30m`. Change only its name in the web app and save. The interval stays the same.

### Narrow editor

At 360 px and desktop width, try a schedule, event and webhook. Confirm choices and paired fields
stack in the narrow pane. Add two conditions, leave a value empty and tab through field, value and
remove. Check the error remains under its row. Expand Options with reduced motion and preview a
long webhook URL. Compare the full wrapped URL with the copied value.

### Long option names

QA impact 2026-12-25 (complete text): not walked.

In Português (Brasil), open Options of a scheduled automation. Select each value of **Execuções perdidas**, such as
**Executar uma vez para compensar**. The select grows to the name and shows all of it. Repeat at 360 px: the select stays
inside its row.

QA impact 2026-12-25: not walked. Connect a second computer. A schedule numbers its steps 01 Name,
02 Where it runs, 03 Starts and 04 Does. An event numbers them 01 Name, 02 Starts, 03 Only if and
04 Does. No number shows twice. Without a second computer, a schedule has three steps.

### Check first and ready triggers

QA impact 2027-01-01 (always-on parity S27): not walked. A schedule has the step Check first between
Starts and Does, so it has four steps, or five with a second computer. An event keeps four steps.

1. Create a schedule in a project. In Check first, try Script, Web address, File and MCP tool. Each
   kind keeps its fields when you choose another kind and come back. Without a project, Script and
   File are disabled and a line says why.
2. Enter `http://example.com` as a web address. The field shows an error and the sentence bar says
   Needs a fix. An `https://` address is accepted. Test now is disabled until you create the
   automation.
3. Open Edit. Test now says what the check found. It starts no run and adds no line to Runs. Change
   the address: the result goes away and Test now asks you to save first.
4. Save an `https://` address whose name resolves to a private network, then use Test now. The line
   says that the address is in a private network.
5. Choose a script of the agent and approve it. Change the file on the disk, then open Edit again.
   The editor says that the script changed after its approval. Approve it and save. Repeat with a
   Loop, whose scripts are in `.compozy/automation/prechecks`.
6. In When something happens, choose File changed. Enter a path and an interval. Add the condition
   Change is Removed. The sample event says Would not start and marks the line that does not match.
7. Choose New GitHub issue without the GitHub extension. The editor names the extension and links to
   the Marketplace, and the automation cannot be created. Install the extension and try again.
8. Open a saved trigger that has exact conditions only. Each row has the operator is exactly. Write the
   value with another case: the sample says Would not start. Change the operator to is: the sample
   says Would start. Save, then open Edit again and check the operator.
9. At 390px and in Portuguese, the sentence bar, the kinds, the condition rows and the sample wrap
   inside the window.
10. Choose A session stops. The editor shows the sample before you add a condition. Add two
    conditions with an operator. The sample names each field that does not match, also a field that
    the event does not have.
11. Connect a second computer. In Web address or MCP tool, choose a secret and confirm that the tool
    only reads. Change Where it runs. The secret and the confirmation go away, the address and the
    other fields stay, and a line says why you must choose again. The list shows no secret of this
    computer. Choose another kind and come back: its secret is also gone.

### Then run

QA impact 2027-01-01 (always-on parity S27): not walked. A schedule that tells an always-on agent shows
Then run only in Check quietly.

1. Write two actions in the HEARTBEAT.md of the agent and approve them. In Then run, choose one. The
   sentence bar says Ready. Save, open Edit again, and the action is still chosen.
2. Choose Do the work or Always send a report and save. Then run goes away and the schedule has no
   `action_id`. Choose Check quietly again: Then run starts with No action.
3. Let an agent create the schedule with an action that has no automatic approval. Open Edit. The action
   says Needs permission and the sentence bar says Only reports. Open HEARTBEAT.md, turn on automatic
   approval and approve it. The editor then says Ready.
   Repeat without automatic approval: choose No action and save, then choose the action again and save.
   The editor says Ready, because you chose it.
4. Change HEARTBEAT.md and do not approve it. Each action says Needs permission.
5. Rename the action in HEARTBEAT.md. The editor shows the old ID with Not found and says Needs a fix.
   Choose another action or No action, then save.
   Repeat and rename the action while the editor is open. The save fails and says that the action is
   not in HEARTBEAT.md anymore. The draft stays.
6. Use an agent without actions. Then run explains what an action is and opens HEARTBEAT.md.
7. At 390px and in Portuguese, the action cards, their pills and the notices wrap inside the window.
