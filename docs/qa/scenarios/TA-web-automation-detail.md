---
id: TA-web-automation-detail
area: TA
title: One automation detail page for schedules, events and links
persona: Bruno
journey: J-24
expected: "`/automations/jobs/$jobId` and `/automations/triggers/$triggerId` render one page grammar: crumb Automations / <name>, the sentence as head with a labeled On switch opposite (Turning on…/Turning off… until the daemon answers, previous state + toast on failure, pause line when Off), and a subhead (On a schedule · Project · Next run in X / No next run, or On an event · … · Last ran X). How it works shows Starts / Only if / Does: next 3 runs for schedules (every and at variants), conditions as friendly name + path joined by and, agent message clamped to 3 lines with Show full prompt (event templates as chips), Loop inputs with ← from the event / = always, and the webhook POST path with copy and Show example request (retired pre-v0.9.0 `job.task` definitions render disabled/read-only with their history intact). Runs lists the last 10 newest first with the shared labels (Scheduled · Running · Handed off · Completed · Failed · Canceled · Skipped · Missed) and StateGlyph (Handed off = delegated), one drawer open at a time, danger text only inside a failed run's drawer with Set up retries opening the editor at Options, Open session / Open loop run only when the id exists, and No runs yet otherwise. Run now exists only for schedules (works while Off, Starting… then a Queued run toast; disabled when automations are unavailable; a daemon refusal toasts with no row added). The topbar ⋯ is the listing row's menu (Run now, Edit or a disabled Edit in config.toml, Inspect, Copy automation ID — behind Copy ▸ with Copy link, the published public address, for a webhook whose public link is live — and Delete automation… for dynamic). The rail is one card (Details, Schedule or Public link + Security, Reliability, Identity) with Inspect and the CLI hint; Inspect says This is a job/trigger in the daemon's terms and shows Scheduler state or Sample event; the signing secret reads only Set / Not set. config/package sources show the lockbar naming `config.toml` (entry name) or the package, no Edit/Delete, switch and Run now intact. Delete requires the exact name, toasts Deleted <name>. and replaces to `/automations`. Unknown id, other-project and loading states have a way back. Under All projects each run row names the project it was attributed to (a project, User, or a muted Unknown project for unattributable history), keeping the recorded project after the definition is retargeted or deleted; in project and User modes the run rows carry no badge. A definition without a project reads User (never Global) in the subhead, rail and editor note."
entry_points: web `/automations/jobs/$jobId`; web `/automations/triggers/$triggerId` (row click or deep link)
qa_status: untested
bug_ids: Q1-F10 fixed; Q1-F11 fixed
fix_status: none
retest_status: untested
fix_commits: bac722759
evidence: .compozy/tasks/automations/screens/; .compozy/tasks/automations/reports/q1-qa-walk.md (Round 2)
last_report: .compozy/tasks/automations/reports/q1-qa-walk.md
overlaps: TA-web-automations-listing; TA-web-automation-editor; TA-automation-crud-loop-target
---

Replaces `ET-web-trigger-detail-rule-page` (Automations spec task 07; US-010–US-018). The trigger rule page became the one detail grammar for both kinds; the job detail page and its At a glance metrics were removed (next run moved to the subhead and rail, scheduler internals to Inspect). Predecessor history lives in `docs/qa/reports/2026-10-02-untested.md` and `docs/qa/reports/2026-08-15-triggers-ui.md`.

Regression obligations carried over: Delete and Inspect overlays keep distinct identities (BUG-20260815-trigger-detail-duplicate-key); the failed-detail state keeps its return action (BUG-20261003-trigger-error-hides-return); the webhook sample JSON stays valid (BUG-20261003-webhook-sample-invalid-json). Walk Back from detail to confirm the listing restores its previous `start`, query, filters and display mode, plus compact viewport, keyboard/Escape and 200% zoom as the predecessor did. Visual contract: `docs/design/opendesign/automations/automations-detail.html` (detail VC-01…09).

All-projects AW4 (2026-10-21): reset to untested. Walk a job whose history spans a retarget plus a backfilled `unknown` run under All projects: the run list shows the recorded project, then Unknown project for the unattributable run. PR screenshot: run list with project and Unknown project badges.

2026-10-22 qa-impact (#900 shell UI polish): project badges show the name only; Unknown project
keeps its muted ink without the `?` mark. Expected text only; status stays `untested`.

## 2026-11-13 qa-impact (grouped automation menu)

The topbar ⋯ now matches the listing row's `…`: it adds Run now, Edit and, for a webhook whose
public link is live, Copy link (the published public address shown in the rail), moving Copy
automation ID behind Copy ▸ beside it. Run now and Edit stay as topbar buttons too. Status stays
`untested`.

Follow-up regression walk (#1741): open an uncached automation in a new window and focus a
background automation window. While its live-data lease is disabled, detail remains loading and never
flashes the unavailable message. A completed 404 still shows the unavailable state. CI owns hook and
browser validation; manual walk pending.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): Removed `Open task` action and Task detail block; saved pre-v0.9.0 `job.task` definitions render disabled/read-only with retained run history.

### Next runs

QA impact 2026-12-24 (automation times): the next runs use the zone of the schedule. Not walked.

Open a cron automation that inherits a zone other than UTC, and one with its own zone. Starts lists three next runs in the zone of its sentence. The first one is the `next_run` of `compozy automation jobs get <id> -o json`.

### Run history in split windows

Show the same schedule with recorded runs in two windows. Make one Runs panel narrower than 512 px. Check that duration and relative time stay beside the status, with the result on the next line. Use the keyboard to expand a completed run. Its full recorded output ID must be readable and selectable even when the summary is truncated. Its trigger must control only its own window's drawer. Open a failure and check the complete error, any retry action and the single-open behavior. The other window must stay unchanged.

### Tiled automation detail

Compare a narrow window and a maximized one for an event that starts a Loop. Use long names,
mapped paths and fixed inputs. Check that each input retains its source, value and label, and
that the Loop link and CLI text are readable. Open a run with reduced motion. In a webhook
automation, compare the full displayed POST path with the copied path.

QA impact 2026-12-24: not walked. At 390px and in Portuguese, the facts under the sentence can wrap.
No line starts or ends with a dot. The Runs count is a plain number beside its title, as in the other
sections. The loading sections point their chevron down, because the loaded sections open.

QA impact 2026-12-25: not walked. At 390px a webhook automation keeps its address, its example request and
its runs inside the window, and only the example scrolls sideways. At 1024px each run stays on one line,
its time does not wrap, and the results of all rows start at the same position. The values of the Loop
inputs start at the same position too.

### Failure limit

QA impact 2026-12-25: the rail shows Pauses (After 5 failed runs in a row, or Never). When a failed run
paused the job, the pause line below the head gives the count and tells the operator to correct the cause.
The On switch removes the line. In the editor, Options shows Pause after failed runs with 5 for a new
job, and an older job shows 0. Check both locales and a compact window.

### Checks, quiet runs and discarded events

QA impact 2027-01-01 (always-on parity S27): not walked.

1. Open a schedule with a check. How it works shows Check first with the kind and what it reads. Test
   now shows the result there and adds no run.
   An address shows its path. A query shows only as `?…`, because it can hold a key.
2. Let the check find nothing several times. Runs shows one line, Checked N times since a date, with
   nothing to open. The next real run starts a new line.
3. Use Run now on the same schedule. It starts without the check.
4. Open a File changed trigger with a condition and add a file that does not match. Discarded events
   shows the time, the file and the condition that did not match. Run anyway starts one run, then the
   row links to it. In a second window, the same row opens the same run.
5. Starts names File changed or New GitHub issue with its source and interval, never Extension event.
6. Turn off the GitHub extension while an issue trigger is on. The trigger turns off, and the page
   says why and links to the Marketplace.
7. Remove the last condition of a trigger that has discarded events. The section and Run anyway stay.
   A trigger without a condition and without discarded events has no Discarded events section.

### Linked action

QA impact 2027-01-01 (always-on parity S27): not walked.

1. Open a schedule with an action. How it works shows Then run after Does, with the title of the action.
2. Let the check find something. Open its run: the details say that the action was sent to the agent.
   The action runs one time for this run.
3. Withdraw the approval before the next turn of the agent. The run says that the action needs
   permission, and Then run says that the schedule only reports.
4. Rename the action in HEARTBEAT.md. The next run says Action not found, and Then run opens HEARTBEAT.md.
5. Let the check find nothing. The run says that the check did not ask for the action.
6. A schedule without an action has no Then run row.
