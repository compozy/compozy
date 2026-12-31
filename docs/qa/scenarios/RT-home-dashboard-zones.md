---
id: RT-home-dashboard-zones
area: RT
title: Home dashboard renders seven truthful zones
persona: Cora
journey: J-operate-home-dashboard
expected: On a workspace that has recorded any work, Home window (`/`) renders pagemeta → Needs you → KPI strip → Working now → Pulse → Outcomes | Usage & cost → Agents | Activity → System, each backed by `GET /api/observe/overview`, `GET /api/loop-executions/summary`, `GET /api/sessions/finished-summary`, `GET /api/loop-nodes?attention=true`, and existing status/sessions/agents/logs reads (Tasks dashboard and Task runs were removed in v0.9.0); empty windows show honest empty states (no invented metrics); insights with no data are omitted; a workspace with no recorded work at all renders the zero-inventory start instead of the seven zones (`RT-home-zero-inventory-first-run` owns that read); the head carries glyph + Live pill + one primary New session action and the body renders no H1. Zone queries follow the menubar destination: under All projects the header reads "All projects", the overview reads the explicit aggregate (`all_workspaces=true`) and Working now lists every project's live sessions and Loop executions (`all_workspaces=true`) with a project badge on each card ("User" for work outside a project) that opens the item in place on the All projects desktop; User reads `@user`; a project uses that workspace id. Toggling All projects does not invent a home row in the workspace menu.
entry_points: web `/` (dashboard OS window); `GET /api/observe/overview` (HTTP+UDS)
qa_status: untested
bug_ids: BUG-20260813-retry-leaves-blank-route
fix_status: fixed
retest_status:
fix_commits: a97e07f
evidence: /Users/pedronauck/dev/qa-labs/compozy-pr-368-coderabbit-20260813-051821-831054-lab/qa-artifacts/qa/screenshots/home-project-normal.png; /Users/pedronauck/dev/qa-labs/compozy-pr-368-coderabbit-20260813-051821-831054-lab/qa-artifacts/qa/screenshots/home-daemon-unavailable.png; /Users/pedronauck/dev/qa-labs/compozy-pr-368-coderabbit-20260813-051821-831054-lab/qa-artifacts/qa/screenshots/home-retry-recovered.png; docs/qa/reports/2026-08-20-ui-normies-retry.md
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: RT-home-zero-inventory-first-run
---

story: As an end user I open Home and see what agents did, what needs me, and what it costs — all from persisted daemon data.

Working now (#2011): open Home with a running turn, a session waiting on an armed monitor,
and an idle parent whose child finished its turn and remains open. The cards and KPI include the
running and waiting sessions alongside live task runs. The parent and child stay out once their work
settles. Repeat with a detached session whose ACP processes are still visible in process inspection.
Those processes do not make the session live work.

New behavior shipped 2026-07-23 (dashboard redesign): zones replace the old daemon-status + 4-metric home. Verify zone order, truthful empties (no runs → axis-free empty chart; no attention → quiet "Nothing needs you right now"), pulse insights omission when the window is empty, and that magnitude charts stay neutral-ink while outcome bars alone use success/danger.

QA completion 2026-07-29: the isolated Home window rendered all seven zones in order from a fresh
`observe-overview/v1` read. No-attention, no-live-work, and no-outcome states were truthful; usage
showed retained tokens without inventing unavailable cost; System exposed the degraded daemon status.
The window head kept its glyph, live connection indicator, and one primary New session action, while
the dashboard body contained no H1. HTTP and UDS normalized to the same overview payload.

2026-08-12 qa-impact: Home scope follows the menubar Global switch (store `scope`), not home-dir detection. Reset to untested.

2026-08-12 walk: blocked-verify. This implementation cycle captured Storybook visual-contract evidence (`.compozy/tasks/global-workspace-menubar/evidence/visual/menubar-toggle/VC-01`–`VC-04`) and unit/typecheck coverage. An isolated QA lab with a live daemon (`COMPOZY_HOME`, production-parity web) was not started, so a persona walk through public entry points could not meet the qa-execution evidence standard.

2026-08-13 re-walk: Home rendered all seven truthful zones for project `tmp`, then exposed a recoverable workspace error while the daemon was stopped. After the daemon returned, Retry left the route blank; filed `BUG-20260813-retry-leaves-blank-route`.

2026-08-13 fix re-walk: after `a97e07f`, the same daemon interruption retained a visible recovery boundary and Retry rendered the complete project-scoped Home dashboard after restart. The route no longer entered a blank pending shell.

2026-08-20 retry: skipped by explicit user instruction. No current behavioral verdict is claimed.

2026-08-13 Global runtime-binding re-walk: reset after the Agents zone was found to query an empty
project id while Global was active. The canonical daemon-served Home E2E now proves the overview and
all six agent rows read from the hidden operator-home runtime binding while the menubar remains
Global. `web/e2e/__tests__/dashboard.spec.ts` passed against a production Web build.

2026-08-20 qa-impact: reset by the normie-friendly UI foundation pass. The seven zones are now
conditional — `home-dashboard.tsx` routes to `HomeFirstRun` when `hasNoRecordedWork(overview)` holds,
so this file's contract gained a precondition and `RT-home-zero-inventory-first-run` took the zero
read. The zone error copy also changed ("Unable to load the home overview" / "The daemon did not
return the overview" → "Couldn't load the overview" / "Try again in a moment"), and the System zone's
`Daemon` label is now `Runtime`. Re-walk the populated path on a workspace with real work; the
`BUG-20260813-retry-leaves-blank-route` fix fields are retained history, not a fresh claim.


2026-09-10 issue 606: Needs you shows unread notifications for the selected workspace/global and
profile lens. Mark as read removes one occurrence without Retry/Approve/Reject/Open. Clear all
includes every current occurrence, even beyond the 12-row display and inbox page limits. Verify
bell/Home receipt consistency, exact counts, reload, failed acknowledgement, and a new failed run
reappearing. Source task decisions remain available in Open inbox. Local QA is deferred by explicit
user instruction; the existing SQLite/overview tests and CI own validation for this change.

2026-09-27 scope update: retired product surfaces were removed from this active scenario. Historical evidence remains in the dated reports; this revised contract requires a fresh walk.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

QA impact 2026-10-07 (memory removal): the System zone renders five tiles (daemon, providers, scheduler, hooks, retention); the Memory tile and `status.memory` were removed, and Activity no longer folds `memory.*` events as quiet (historical `memory.*` rows still within retention render as ordinary rows). The skip above still stands; the next cycle that walks this scenario should expect five tiles.

2026-10-21 qa-impact (all-projects AW2, Tasks + Home): **reset to `untested`**. Under All projects
Home now asks for the aggregates explicitly — `GET /api/observe/overview?all_workspaces=true` and
`GET /api/observe/tasks/dashboard?all_workspaces=true` — instead of the omission that only read User
tasks. Walk with two projects plus User work: the header reads "All projects", the KPI strip and
Needs you count every project, Working now badges each session and task-run card with its project (or
User), and opening a card keeps All projects on and shows the project badge in the window chrome.
Repeat in project mode (no badges, that project only) and with User focused (`@user`). The Needs you
items carry no project in the overview payload, so their Open lands unbound on the All projects desktop.

QA impact 2026-11-01 (responsiveness audit): while Home observes task lifecycle activity,
exercise a burst with aggregate responses still pending. The first event must start a read
immediately; later events must produce one trailing read after it settles, with final attention,
outcome, task-dashboard and inbox data matching the latest event. A failed leading response must
not discard that trailing read. Switch profiles away and back while reads are pending, then close
Home; old stream callbacks must not change the replacement view and queued aggregate changes
must be reconciled after the leading read settles. Repeat closure with disabled observers and
without initial query data; disabled data must remain invalidated until re-enabled. A pending
old scope must settle through its original QueryClient without consuming a replacement scope's
trailing refresh. Connectivity-only reads use runtime identity; System still reads full status.
Focused evidence: dashboard stream/model suites and the reproducible QueryClient benchmark in
`web/e2e/scripts/benchmark-home-live.ts`; these do not substitute for the isolated browser/daemon
walk. See `../reports/2026-11-01-performance/usage-dashboard.md` for current verification status.

2026-11-02 live-refresh review follow-up: suspend one overview response after Home
has cached data, let task-dashboard, inbox and another overview window finish,
then deliver another lifecycle event. Each settled query must refresh immediately;
the suspended query must not hold a shared aggregate gate. An accepted pending
change on an active cached query must recover using Home's existing 30-second live
interval instead of waiting forever. Initial, disabled and static reads retain
their settle-then-invalidate behavior. Closing or switching Home blocks old stream
frames but preserves already accepted reconciliation through its original client.
Repeat the 100-event burst: three leading and three trailing reads, zero cancellations
when reads finish normally, and revision 100 in all three caches. The focused hook
suite and shared coordinator suite own these boundaries; the broader browser/daemon
scenario retains its existing verdict until a separate walk is recorded.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): Home no longer queries `/api/observe/tasks/dashboard` or renders Task runs/approvals. Outcomes reads `GET /api/loop-executions/summary`, Finished today reads `GET /api/sessions/finished-summary`, Working now surfaces live sessions and Loop executions, and Needs you includes quarantined Loop nodes (`GET /api/loop-nodes?attention=true`) plus retired `task.run.pre_claim` safety notices (preserved across Clear all until individually dismissed). Status stays `untested`.

QA impact 2026-12-24 (telemetry reads): each zone waits for its own read. Use a lab with a large event
ledger, or hold the response of `GET /api/observe/overview`, then open Home on a workspace with work:

1. Needs you, Working now, Agents and Activity show their data while the overview is still out. The KPI
   strip, the pulse, the usage chart and the System row keep their loading shapes and claim no figure.
2. Release the response. The four waiting zones fill in place, and the other zones do not move.
3. Fail the response. One error stands in place of the KPI strip. The pulse, the usage chart and the
   System row are absent, and the other zones stay.
4. Keep the daemon running across a local midnight and across a retention cleanup. "Today" restarts
   from zero, the pulse drops its oldest day, and Home still answers at once.
5. Restart the daemon and wait for the count that it runs in the background. The first Home after that
   count answers at once.

CI owns regression verification. No local runtime walk was run.

QA impact 2026-12-25: not walked. Stop the live-work reads. The **Working now** tile shows a dash and
"Couldn't load live work", never "0, no live work". The section shows no count and offers **Retry**,
which reads the sessions and the Loop runs again. When only one source fails, the tile counts the other
one and names the gap ("2 sessions · Loops unavailable"). One event reads "1 event". Token totals from
one billion use **B** (**bi** in Portuguese). Home and Agents show their dock icons in the window head and
in the first-run state.

### Narrow Home windows

With a populated Home window on a wide desktop, resize only the window through 1024, 640 and 360 px of content width. Compare loading and loaded layouts. Paired sections should stack before data collides. Usage keeps the time range above the value and sparkline. With four tiles in a 768 px grid and 1,234,567,890 tokens, confirm that 1.2B is visible, that its line is level with the other three figures, and that the daily series can move below it. Check that Active and Runtime stay labeled when the Agents panel drops secondary columns. In Needs you, find an expiring request and confirm its deadline and action remain visible. Tab through the linked metrics and row actions, checking that the focus indicator stays visible.

Use a long session title, a long attention reason and a narrow System summary. Confirm that the
text wraps without obscuring times or actions. Expand the quieter Activity events and System with
the keyboard. Both chevrons should change direction immediately with reduced motion enabled.

With a point selected by keyboard in a stacked outcomes chart, narrow the chart from 300 to 260 px
without moving the pointer. The tooltip should keep the same value and stay inside the chart.
Repeat with the LongHeatmap story and a long series label. Press Escape and verify the tooltip
closes, then reopen it on a different cell.

### Chart announcements

1. Load daily outcomes and check that the idle chart exposes no status region.
2. Hover a column, then move the pointer away. Only the active column announces its values.
3. Focus the chart. Use the arrow keys to inspect a day. Press Escape to end the announcement.
4. Reload each chart. Press End first on a trend, sparkline, or stacked chart. Use ArrowLeft on a heatmap.
5. Verify that the existing polite region announces only the selected point. Blur the plot and verify the region is empty.

QA impact 2026-12-24: the System zone counts only providers that are enabled and set up.

1. Sign in to one provider and leave the other built-in providers without a key. Verify "1 of 1 ready" and
   "All systems normal".
2. Remove the key of a provider that an agent uses. Verify the warning and the name of the provider in the tile.
3. Switch that provider off. Verify that the warning goes away.
4. Set the app to Portuguese on a computer that uses English. Verify the 24-hour time of the next automation.

QA impact 2026-12-30: an action in **Needs you** does not wait for the session lists. In a project
whose list takes seconds to read, mark a notification as seen. The row leaves when the daemon
answers, and the other rows accept an action at once. Not walked.
