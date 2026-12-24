---
id: MS-web-stays-on-placement
area: MS
title: Always-on agents render inline in the Session List and Sessions Kanban Board
persona: Dora
journey: J-31
expected: Always-on agent main sessions participate inline in the Session List and Sessions Kanban Board alongside regular sessions (zero legacy horizontal avatar strips above the list, under project headers, or in Kanban lane headers). Each always-on row uses the standard session row frame with a vertically centered 24px AgentMark carrying the live status dot, a plain-language status line (such as "2 need you", "1 skill review", "Paused · daily budget", "Checking…", "Next check 08:00", or "Archived · read-only", never raw provider/model at rest; provider, model, budget, and next check live in the hover card), sibling SessionLabelMarks (omitting the active grouping label group when grouped by Label), and catalog-visible child sessions nested beneath it (side chats stay excluded). Active always-on rows offer Pin/Unpin, Labels, folders/order Move, Check now, Preview read, Pause/Resume, New side chat, Open agent settings, Clear conversation, and Archive agent… (confirmation dialog) — never raw Stop, Fork, Move to Later, Archive session, or Delete session. Group by: Project always places User first across local, Separate, and Together views and preserves projects that contain only an always-on agent. The Archive shelf renders archived always-on agents muted/read-only with an inline Restore action (and Restore agent menu verb) calling POST /api/agent-instances/{id}/unarchive and surfacing 409 agent_instance_conflict errors. When an active/paused non-archived instance has no main session in scope, a conditional recovery bar offers Start main session (POST /api/agent-instances/{id}/ensure-main). On the Sessions Kanban Board, always-on agents render as native cards with a stretched underlay button, sibling z-20 SessionLabelMarks (zero nested buttons), scope label, concise status pill, 24px AgentMark, 1-line status body, active watch count, pending attention badge, and compact relative time across both Status and Label columns. The Filter popover includes Type: Always-on (kind=always_on).
entry_points: web Sessions window (list and Kanban); project `+`; list toolbar `+`; always-on row and context menu; Archive shelf Restore; missing-main recovery bar; Kanban card
qa_status: pass
bug_ids: BUG-20261103-resume-all-rate-limited
fix_status: fixed
retest_status: verified
fix_commits: f7a8bbf3d, 4a6fef558, 2e2487068, 11e90692f, 2f917de93, 9d9147a9f, 10183640d, 301b10320, f5d9906aa, 1300ed91f, 1a9b61852, 7fc9e2389, 6b13d0dec, e53e4593a, 11042786b, b280406e0, a64b1c981, 4056dbcc2
evidence: docs/qa/reports/2026-11-01-stays-on-agents.md; .compozy/tasks/always-on-agent/qa/pr-evidence.md; docs/qa/reports/artifacts/2026-11-03-stays-on-hardening-qa/ (2026-11-03 always-on QA walk)
last_report: docs/qa/reports/2026-11-03-vocabulary-alignment-qa.md
overlaps: MS-web-agent-create-simple-advanced
---

Needs the instance routes from the always-on backend slices. Create an always-on agent in a project and
one Global, then walk the row, its card and menu, the picker, Kanban and the collapsed signal. Pause
and resume from the menu, archive and confirm the session returns to history, and watch
`agent_instance.updated` move a pose without a reload.

Selected-state regression (#1925): with an always-on agent in a project and one Global,
open each main session, then a side chat of one and a child it spawned. In List and
Kanban, in project and flat grouping, only that agent's avatar shows the selected plate
(and `aria-current="page"`), visibly lighter than a hovered avatar in dark mode and darker
in light mode. Add agents past the row's limit and open one that lands in `+N`: the trigger
takes the selected plate and the agent's panel entry is marked. An ordinary session marks
no avatar. CI owns `always-on-row.test.tsx` and `always-on-signals.test.tsx`; not walked
under the dispatch restriction.

Session-count regression (#1897): with a quiet Global instance and no other User sessions,
open the project-grouped list and Kanban in All projects. The main adds no User session
group, total, or column count. Repeat with All projects narrowed to User, then with
a project instance and an ordinary session in that project. The project total and
column counts reflect only the ordinary session, and the instance still appears as an
avatar. With the exclusion flag set, facets report the same session counts for scoped
and aggregate reads. CI coverage lives in the catalog and instance-facets API suites.
For a granted agent reading All projects and All profiles, mains in its session
catalog scope are excluded and instance attention counts only its own instance.
The API suite also verifies that a flagged session page succeeds when instance
attention is unavailable.

2026-11-01 (D-5) provider boundary evidence: isolated live ACP triage completed
with Claude `plan`, Codex `read-only`, and OpenCode's config-only `plan`. Each
returned `NOTHING_TO_REPORT`; Claude also refused a requested scratch-file write.
See `../reports/2026-11-01-always-on-b4-remediation.md` for unavailable providers,
scope limits, and exact evidence. This does not mark the Web journey walked.

Provider-overlay regression (#1770): repeat a check-in with a second-account provider
declaring `runtime_provider = "claude"`, then with an OpenCode overlay. Both must
negotiate `plan` and accept safe mode updates while reads remain allowed and writes
remain blocked. A Codex overlay accepts `read-only`, never `plan`. An overlay with
no runtime mapping or an unsupported runtime that advertises only `plan` still fails
with `triage_unsupported`; a later unsafe mode update fences subsequent prompts.
Automation owners: `internal/acp` suites `TestTriageStartup` (subprocess negotiation)
and `TestTriagePolicy` (mode guard and tool permissions). CI owns verification for
this change; no local tests or live provider walk were run under the dispatch restriction.

QA impact 2026-11-01 (always-on F1): built against the `_dx.md` contract with typed adapters and mocks,
before those routes merged. Focused suites own the states. Not walked.

Proactive core follow-up (2026-11-01): use CLI `agent instance check --dry-run`, then a real
check with `--no-wait` and read its occurrence. Confirm one run when timer and manual check
race, and unchanged timer cadence for an early manual check. Disable checks, restart, and
verify no wake; enable and verify one-cadence scheduling. A quiet check leaves no hidden
session; a proposal produces one report and notification without a main-session turn.
Ten consecutive failures pause with `fatigue`. Keep the existing manual QA status until
these controls and notification delivery have been walked in an isolated lab.
Automated evidence owners: `TestInstanceManualCheckRace`, `TestInstanceWakeMigration`,
`TestInstanceCheckFatigue`, `TestTriageDispatcher`, `TestInstanceReportPublication`, and
`TestAgentInstanceCommands`.

B1 contract remediation: configure `agents.always_on.max_active_instances = 7` and
`agents.heartbeat.fatigue_limit = 4`. Create two instances in the same profile and
filter the instance list to one agent. The envelope must still report
`active_count: 2` and `max_active_instances: 7`. GET, PATCH, native reads and
`agent_instance.updated` must include the persisted `checks_enabled`, `last_wake_at`,
`next_wake_at`, `quiet_streak`, `failure_streak`, and configured `fatigue_limit`.
Turn checks off and refetch; both responses must show false. Empty wake timestamps
are empty strings and counters are zero before the first check. The focused
`TestAgentInstanceCheckProjection` exercises shared HTTP/UDS handlers against real
SQLite; browser/native/SSE scenario execution remains pending.

B1 grant admission: give a depth-zero agent and its definition the unrestricted
grant, then create its own Global and workspace instances through an approved
native call. Both instances must persist an empty grant ceiling. Repeat as the
operator: only the Global instance retains unrestricted. Permission intersections
remain enforced. `TestInstanceCreateAdmission` covers all four admission outcomes;
the native runtime walk remains pending.

Instance permission level: configure one always-on agent with `permissions: approve-all` and one with
`approve-reads`, with `[permissions].mode = "approve-all"`. Create both instances, then prompt a turn
that requests an edit. The first is allowed with no prompt, the second waits for the operator. A third
always-on agent with no `permissions` waits for the operator too. A session created under the `approve-reads` instance with no level of its own runs at `approve-all` and
keeps the instance's tool, skill, MCP server, and path ceilings. Hidden triage stays read-only.
`TestInstancePermissionMode` and `TestTriageSessionPermissions` own the level rules; the same walk ran
through a real daemon with a scripted ACP provider.

Always-on CompozyOS tool prompts (#1200): create the built-in Orchestrator instance (it ships
`permissions: auto`) and an always-on agent pinned to `approve-edits`, both on Claude, with
`[permissions].mode = "approve-all"`. Ask each to call `monitor_create`, `worktree_create` and
`session_create`, then `worktree_remove` on the worktree it made. Count `permission` events in
`compozy session events <main>`: the three coordination calls produce none, and `worktree_remove`
produces exactly one pending prompt, which runs once approved. Repeat on Codex (`workspace-write`).
`TestHostedToolPermissionGates`, `TestCoordinationPermissionLevels` and
`TestDaemonNativeRuntimePolicyResolver` own the gate rules.

QA verification 2026-11-03 (#1200, isolated lab, live Claude and Codex): Pass. On main the built-in
Orchestrator asked 7 times for `skill_view` x4, `monitor_create`, `worktree_create` and
`session_create`. On the fix it asked 0 times for those and once for `worktree_remove`; the
`approve-edits` agent matched. Codex at `workspace-write` runs non-destructive MCP calls without
asking and asks for destructive ones by tool call id only; the fix leaves one prompt for
`worktree_remove`. Not walked here: the Web placement journey above.

B1 resume authority: race an own-instance agent resume against an operator pause,
then against a fatigue pause. Resume must read and authorize the current pause
reason inside the same write transaction as the cap check and state transition.
The agent receives `agent_instance_forbidden` and the pause remains; an operator
can still resume it. `TestInstanceResumeAuthority` injects each pause after the
service's initial read and verifies both denial and operator recovery with SQLite.

Managed Goal pause recovery (#1315): start two child Goals, pause one directly,
then pause their always-on instance. Maintenance must retain ownership of the other
Goal's pause while its provider turn drains and until its coordinator parks the run.
Resume the instance: only its own Goal resumes; the directly paused Goal stays paused.
Repeat an immediate instance pause/resume while a Goal is draining. Managed Goal turns
do not increment the unattended counter; child lifecycle notifications are separate
autonomous inputs. Check that counter after resumed work starts and before another resume
resets it. An interrupted operation already finalized as ambiguous must not be queued again
when its pause is resumed; the Goal must still accept stop after the repeated pause/resume.
`TestInstanceManagedGoalPauseIntegration` owns the real daemon/ACP
walk, and `TestGoalTurnRuntimeLifecycleIntegration/Should_retain_an_instance_pause_until_the_coordinator_parks_the_run`
forces maintenance into the interval between Goal turn settlement and coordinator pause.

B1 approval admission: with authenticated agent credentials, POST create and DELETE
archive under approve-reads and deny-all must return `403 tool_approval_required`
with the corresponding native tool hint and leave persisted instances untouched.
Operator and approve-all callers proceed through normal definition/ownership checks.
Native create/archive/real-check must accept approve-all without a per-call receipt,
while explicit approval remains required for other agent modes. The API regression
uses real SQLite; native tests retain ownership denial after mode-based admission.

B1 archived workspace errors: attempting instance work in an archived workspace
must return HTTP/UDS 409 with code `workspace_archived` and the existing recovery
message. `TestAgentInstanceErrorResponses` owns this error mapping.

D-3 create result: first creation returns HTTP 201 and `instance.created: true`.
Repeating the same agent/profile/scope returns HTTP 200, `instance.created: false`,
and the same instance/main IDs even at the active cap. The native create tool
returns the same boolean. `TestAgentInstanceCreateResult` verifies both HTTP/UDS
responses and exactly one main session registration against SQLite.

N-21 paused checks: after pausing an instance, a real check must return HTTP/UDS
409 `agent_instance_paused`; the native call returns the same domain error. A dry
run remains available and must not mutate wake state or dispatch triage.
`TestInstanceCheckGates` owns the paused/dry-run behavior with SQLite; the existing
API error-response suite owns the 409 mapping.

D-6 workspace directories: creating an instance in a workspace with configured
additional directories preserves the root and every resolved additional directory
in its permission ceiling. `TestInstanceDefinitionPaths` resolves a persisted
workspace to verify that admission does not drop the extra paths.

D-4 root policy: start an ordinary root session with enabled skills, MCP servers
and additional workspace directories, then adopt/restart it as an instance. Its
persisted policy must retain those capabilities and launch paths. Delegated and
instance ceilings remain restrictive, including empty categories. The Session
Manager lineage suite creates a session, reads persisted policy, and resumes it
under that ceiling; provider process I/O uses the canonical test driver.

N-44 stream authority: an agent with an aggregate workspace grant still receives
`agent_instance.updated` only for its own instance. Foreign-instance events are
omitted; the operator retains all in-scope events. The canonical session catalog
stream suite exercises both identities against stored instances.

N-51 instance reads: with more instances than one page, filter by agent/state and
verify the first matching page is populated even when matching IDs lie beyond the
first unfiltered page. HTTP/UDS and native reads apply filters before the SQL
limit. Payload enrichment reads the main session by ID and one attention aggregate;
pending interactions in any retained instance session's descendant tree and pending
failure reports preserve attention without loading the entire session catalog.
The existing instance isolation/lineage suites own these SQLite invariants.

B1 N-49 contract verification: create/adopt, pause/resume, archive, checks and ensure-main
CLI output identifies the agent label and scope using the approved DX text. A completed
reported check prints its proposal count and persisted delivery state. HTTP errors retain
stable codes and actionable messages, including the configured active limit. Lifecycle
hooks expose `reason` for pauses. Existing CLI HTTP fixtures, API error and hook dispatch
suites cover these contracts; this does not claim a provider or browser walkthrough.

B1 D-24: hidden triage sessions must be absent from workspace/session projections and
extension session lists. Supplying their IDs to public HTTP/UDS, native tools, or
extension status/prompt/stop endpoints returns not found; internal triage execution
continues through the Session Manager. The existing SQLite workspace-read, handler,
native dispatch and extension host suites verify these boundaries.

D-4 follow-up: explicit root resource grants and persisted resource grants, including empty categories,
remain authoritative across startup/resume. Fresh roots without a supplied policy materialize
the complete resolved policy. Existing spawn inheritance and permission-refusal suites pass
without changing their expected grants.

B1 ASTRA-010/D-9: in approve-reads with no approval channel, own-instance pause,
ensure-main, checks-off and dry-run checks remain callable. Real checks, create and
archive still require approval. A pre-call hook changing dry-run to real or checks-off
to checks-on must trigger the stricter decision before execution. Deny-all and explicit
tool restrictions remain effective; foreign-instance access remains denied by native
authority. The registry dispatch suite owns the approval matrix and hook escalation
cases; the native instance suite verifies ownership after registry admission.

D-4 regression follow-up: root native-tool materialization also applies to fork/continue
roots with no tool budget yet. Resource grants remain preserved. Directory-only skill
entries use the existing workspace API identity rule (directory basename), including
instance ceiling filtering. Existing derive and extension host integration suites retain
their original assertions; the root policy suite additionally covers a directory-only skill.

2026-11-01 (always-on-agent D-23) QA impact: remove the filesystem root of a
registered workspace containing an instance, then read instance lists and session
facets. The unavailable definition uses its agent name/default appearance and the
registered workspace name. Other instances, session activity, and pending report
attention remain readable. Owning daemon integration: `TestInstancePayloadIntegration`.
The current browser scenario verdict remains unchanged pending its integration walk.

2026-11-01 (always-on-agent N-53) QA impact: when main recovery encounters a
stopped creation attempt, retain its archived history and create a new candidate.
Never publish that stopped session as the new main. Owning integration:
`TestInstancePayloadIntegration/Should_replace_a_stopped_main_attempt_instead_of_republishing_it`.

2026-11-01 (ASTRA-006, N-45, N-46) QA impact: archive serializes against main
creation/recovery and stops the main or registered candidate before committing
archive state. A failed stop leaves the instance visible and retryable. Repeat
archive after stop recovery and verify the instance leaves the active catalog.
Owning SQLite coverage: `TestInstanceServiceRecreation`.

2026-11-01 walk: row, hover card, context menu, picker, cap, Kanban header and Dashboard dock passed in an isolated lab. Still unwalked: `+N`, collapsed signal, flat-mode switching, the project `+` menu, live pose updates and keyboard paths.

Backend startup regression: `TestBootAgentInstances` uses real SQLite and a
registered project whose folder is absent. Starting instance services must keep
the API available, retain the manually paused instance, and log its reconciliation
error. A missing project must not prevent access to other projects.

Spend-brake configuration coverage (stays-on-hardening B1): set
`agents.always_on.unattended_turn_limit` to `2` and restart the daemon.
Two autonomous turns pause the instance with reason `unattended`; the next input
remains queued. Repeat with an explicit `0`: autonomous turns continue. A
negative value must fail configuration validation. The default is `300`.
Configuration and explicit-zero merge coverage lives in
`TestAlwaysOnTriageConfiguration`; real SQLite trip and disabled-brake coverage
lives in `TestGlobalDBInstanceUnattendedBrake`. The combined product walk remains
pending until pause side effects and public read fields are integrated.

Pause cancellation coverage: while a read-only check is running, pause the
instance. The check must stop and its occurrence must finish as `cancelled`,
without increasing failure streak or adding a failure report. A working turn
already running must finish. Backend coverage: `TestInstancePauseCancelsCheck`
uses real SQLite for manual, fatigue, unattended and definition pause reasons;
`TestInstanceUnattendedPauseDispatch` checks the queue-to-post-commit handoff and
the selected turn reaching the provider boundary. Goal/Loop coordination and
the combined public-surface walk remain pending.

Check counter coverage: reported and failed occurrences increment
`unattended_turns` once at finalization. Quiet and cancelled occurrences do not.
Replay the same finalized occurrence and verify that it adds neither a count
nor another pause effect. At the limit, the pause returned to the runtime must
be the snapshot committed by that finalization. Canonical SQLite coverage:
`TestInstanceCheckUnattendedCounter` and
`TestInstanceCheckUnattendedPauseEffects`.

Always-on hardening F1 web (S1, S4, S7): a brake pause reads "Paused after N steps
without you." in the hover card and context menu, and "Took N steps without you" on the
agent's places. The hover card shows "Wakes up next" with the wake's description or kind
and its time, and for a paused agent how many things wait for resume. With two or more
agents paused for `unattended` in one scope, the `+N` crew panel offers Resume all,
which resumes only those, one at a time; one such pause offers none. When the
`agents.always_on.max_active_instances` cap refuses some, the panel names them with the
daemon's reason ("Ops Lead and Release Watch didn't resume. You have 10 active always-on
agents. …"); a refused resume leaves the agent paused with its counter unchanged. The agent's What it cost reads
the token count with "No price available" when usage has no price, never "≈ $0.00" and
never a plan claim, since the data carries no billing basis.
Web suites: `always-on-row.test.tsx`, `agent-instance.test.ts`, `agent-team.test.ts`
and `agent-profile-home.test.tsx`.

QA verification 2026-11-03 (always-on hardening B1/F1, soh/qa 583415ef5, isolated acpmock lab): Fail on S4. Passing legs: with `unattended_turn_limit = 3`, a 5-second monitor-timer chain paused `ops-lead` with reason `unattended` after 3 steps, and the next wake was held (`held_wakes: 1`). A human prompt on a paused main ran, kept the pause and reset the counter to 0. `-1` was rejected ("must be nonnegative") with the file unchanged. An explicit `0`, after a restart, let 5 autonomous turns run with the agent active. A reported event check raised `unattended_turns` by 1. CLI and HTTP instance reads match on all 26 fields (`it008-*.json`). The hover card read "Paused after 3 steps without you. · 2 things are waiting for you to resume" (`01b-s1-hover-paused.png`) and "Wakes up next · Re-check the staging deploy, in 15m" (`07-s7-hover-next-wake.png`). What it cost read "154K tokens · No price available" (`11-s11-usage.png`; paper cut: project name clipped with no ellipsis). Fail: the +N panel showed Resume all with two `unattended` agents, but pressing it sent parallel resumes, all but one got 429, no error appeared and the rest stayed paused (`04-s4-resume-all.png`, BUG-20261103-resume-all-rate-limited). Paper cut: a paused Release Watch was ordered under Paused in the overflow rather than Needs you.

Re-walk 2026-11-03 on feat/stays-on-hardening 4056dbcc2 (S4): Pass. BUG-20261103-resume-all-rate-limited is verified fixed. With `max_active_instances = 7`, 6 active and 3 agents paused for `unattended`, Resume all resumed Alpha Watch first. The other two requests, each sent after the previous one finished, returned 429. The panel read "Beta Watch and Ops Lead didn't resume. You have 7 active always-on agents. Pause one or raise `agents.always_on.max_active_instances`." (`https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/stays-on-hardening/4056dbcc2/04-s4-resume-all.png`). With `max_active_instances = 20`, all three resumed in sequence (200, 180–214 ms; `https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/stays-on-hardening/4056dbcc2/04b-s4-resume-all-room-for-all.png`, `rewalk-s4-resume-requests.txt`). Paper cuts: the open panel keeps a resumed agent under Needs you and its count until it refetches, and the config key renders with literal backticks.

Issue #1181 (toolbar `+`): in a grouped All projects list, the toolbar `+` shows New session,
New folder and Add always-on agent. Add opens a place list (Global, then Projects) with the
preselected place checked; picking a project opens that project's agent picker, and adding
creates the instance there. A list bound to one project still adds there without asking.
Web suites: `session-list.test.tsx` and `always-on-add-menu.test.tsx`.

## Open agent from All profiles (#1183)

With All profiles selected, open an agent from the avatar menu (Open agent and Heartbeat) for
instances owned by a nondefault profile: one Global, one in a project, with definitions that exist
only in that profile's layer. The agent window must show the agent every time, never "Agent not
found", and every agent read in it must carry the instance's profile. Reload the page with the
window open and confirm it still resolves there. Web suites: `always-on-row.test.tsx`,
`agent-window-location.test.ts`, `use-profile-selection.test.tsx`.

Verified 2026-11-03 on fix/issue-1183-open-agent-all-profiles 1dd4c5745 (isolated targeted lab,
profiles default/open-design/ops, remembered profile default): Pass. Before the fix, the release
bundle read `ops_lead` and `ops_global` with `profile=default` and showed "Agent not found" on 6 of 6
opens (`https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-1183/1dd4c5745/01-before-Ops-Lead.png`).
With the fix, 60 of 60 opens across three agents and two runs resolved with `profile=ops`
(`https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-1183/1dd4c5745/02-final-Ops-Lead.png`), and
Check-ins survived 5 reloads (`https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-1183/1dd4c5745/04-after-reload.png`).

QA impact 2026-11-03 (#1199 vocabulary, v0.5.1): the row, its aria label ("Always-on agents"), the topbar pill and the add action read Always-on ("Add always-on agent"); the avatar menu item reads Heartbeat; capacity uses `agents.always_on.max_active_instances`; the v0.5.0 table name still applies through v0.5.1 with a daemon warning. Not walked; S4 walks it on the integration head.

QA impact 2026-11-05 (#1303 always-on main chrome): opening an always-on agent's main session
shows the agent identity, the Always-on pill, the agent's `…` menu and the window controls in the head.
The head no longer shows the "N linked" chip, Stop, or the sessions and context sidebar toggles; a panel
left open keeps its toggle only as the control that closes it. The transcript has no right-edge message trail, and the composer has no context meter (the daemon
rotates the main session when its context runs out). An ordinary session keeps all of these. The gate is
the instance's `main_session_id`, never the agent name. Verified on the Storybook route stories
`AgentSession/AlwaysOnMain` and `AgentSession/LinkedWorkWithTrail` in headless Chromium, by DOM probe
and screenshot before and after the change. Not walked in a live lab.

QA impact 2026-11-11 (#1487): the sessions list toggle moved to the start of every session head, before the project name, and stays there while the list is collapsed; before, an always-on main lost the toggle once the list closed and could not reopen it from the head. The main's right side now holds only the Always-on pill and the agent's `…` menu, with no divider before them; a context sidebar left open still adds its close toggle. Walked in an isolated lab (branch daemon and web bundle, acpmock provider) at 1600px and 1280px: the list toggle opened and closed the list in both states, ⌘B still toggled it, and the base bundle reproduced the missing toggle.

QA impact 2026-11-12 (#1616 instance main recovery): an always-on main whose provider thread belongs to another provider account or backend no longer loops on `session/load`. Walk: create an always-on Codex agent, let its main bind, queue an input while it is stopped, change Codex `model_provider`, and wait three maintenance wakes; expect one `load_session_failure` row, one "provider backend changed" notice, the earlier transcript intact, the queued input delivered on the new thread, and no repeated `instance maintenance failed` log lines. Operator recovery: `compozy agent instance clear-main <agent-or-instance-id>` and native `compozy__agent_instance_clear_main` (operator only) keep the instance, session ID, queued inputs and agent memory and replace the main's conversation; an agent session calling the tool gets `forbidden`, a running turn refuses the clear, and an instance without a main is told to run `ensure-main`. Automated owners: `TestInstancePausedRuntimeIntegration` (daemon, real ACP process), `TestResumeReplayFallback` (session), `TestNativeInstanceClearMain` and `TestAgentInstanceCommands`. Not walked; planning flag only.

QA impact 2026-11-23 (#1293 auto-approve, task_07): every place card on the agent profile has an "Auto-approve skills" switch, off by default. Turning it on sends `PATCH /api/agent-instances/<id> {"skill_auto_approve": true}` (only that field) and the switch reads on after the response; the switch is disabled while saving, and a failure shows an error toast and leaves it off. Owner: `agent-profile-home.test.tsx` (switch on, saving). Walk: part of E2E-003, task_09. Not walked.

QA impact 2026-12-18 (`always-on-unified` S6): Retired the legacy horizontal avatar strips (`AlwaysOnRow`, `AlwaysOnListTop`, `AlwaysOnGlobalRow`, `AlwaysOnProjectRow`, `AlwaysOnSignals`, `AlwaysOnCrewPopover`) and removed default `exclude_instance_main: true` from Web list/Kanban shelves. Always-on main sessions now render inline in `SessionListRowView` and `SessionBoardCardView` via `session.instance_summary`, with instance-safe row/card menus, `Archive` shelf `Restore` (`POST /api/agent-instances/{id}/unarchive` + `409 agent_instance_conflict`), conditional missing-main recovery (`POST /api/agent-instances/{id}/ensure-main`), `User` first in `Group by: Project`, and `Type: Always-on` filter. Automated coverage: `UT-010` (`session-list-shelf.test.ts`, `session-menu-tree.test.ts`) and `IT-006` (`session-list.test.tsx`, `sessions-board.test.tsx`). Not walked in a live lab on this slice; flagged for integration QA.

## Always-on placement: Drawer (#2471, S2)

Inline stays the default and renders exactly as above. With two ordinary sessions and two
always-on agents in one project, open View options → Always-on agents and pick Drawer:

1. The project header shows `[Bot 2 >]` after its session count and before the `+`; the
   project's rows hold only the ordinary sessions, and its total counts only them.
2. The drawer starts closed. Give one agent a needs-you request: the closed toggle shows the
   amber dot and its name reads "Always-on agents, 2, collapsed, 1 needs you". With no request and
   one agent checking, it shows the green working dot instead. Open an agent's main session or a
   side chat under it: the closed toggle shows the selected plate with `aria-current="page"`.
3. Open the drawer: the agents' rows, with their nested children, sit above the project's
   sessions and folders; the toggle shows no dot and no plate. Reload: it is still open; another
   project's drawer stays closed. Expand all and Collapse all leave every drawer as it was;
   collapsing the project group hides the block but keeps the toggle, which then reads collapsed
   and shows its dot and plate again. Clicking that toggle expands the group and opens the drawer.
   A new window starts with every drawer closed. When the agents cannot be read, the toggle (or
   strip) is replaced by "Couldn't load always-on agents" with Retry.
4. Type search text, set a Type facet, or add a label filter: no toggle renders and matching
   always-on rows show inline with their hierarchy. Clearing restores the drawer.
5. Group by None (one project in view): one "Always-on agents" drawer sits at the top of the
   list. Group by Profile: each profile group carries its own toggle.
6. A second window that never chose a placement follows `shell.sessions.always_on`
   (`compozy config set shell.sessions.always_on drawer`); a window that chose Strip keeps it.
7. Mixed versions: a remote computer whose catalog response lacks the `instance_threads` echo
   renders its agents Inline under Drawer.
8. Group by Profile with "Show empty projects" off: a profile holding only always-on agents keeps
   its group and toggle, also in the Together layout.

Web suites: `session-list.test.tsx` ("Always-on drawer (#2471)"), `use-session-list-groups.test.tsx`
("always-on placement reads"), `use-session-sidebar-state.test.ts`, `session-list-filter.test.ts`,
`always-on-scope.test.ts`. CI owns verification; not walked under the dispatch restriction.

## Always-on placement: Avatar strip (#2471, S3)

The pre-#2352 strip is back as the Avatar strip placement, without the old Global row above every
group. With ordinary sessions and always-on agents in a project and one User-scope agent, open
View options → Always-on agents and pick Avatar strip:

1. Each project group shows one avatar row under its header with one avatar per non-archived
   agent, most urgent first, each with its status dot; the project's rows and total hold only the
   ordinary sessions. The User group (always first) carries the User-scope agents' strip.
2. With more agents than the row seats, `+N` opens the crew popover: "N agents in <project>",
   the state summary, Needs you / Working / Resting / Paused bands, Find an agent from seven
   agents, and Resume all once two or more were paused by the brake.
3. Click an avatar: the agent's main session opens; an agent whose main was lost is recreated
   through ensure-main first. Open an agent's main session or a side chat under it: its avatar (or
   `+N` when it sits in the overflow, and its crew item) shows the selected plate with
   `aria-current="page"`.
4. Right-click an avatar: Mark as seen (dismissible attention only), Check now, Pause/Resume,
   Open agent, Heartbeat, Archive. On a remote computer Open agent and Heartbeat are absent; on a
   remote computer without `sessions:operate` a click opens nothing.
5. Collapse the project group: the strip hides with it.
6. Type search text, set a Type facet, or add a label filter: no strip renders and matching
   always-on rows show inline with their hierarchy. Clearing restores the strips.
7. Group by None (one project in view): one strip sits at the top of the list. Group by Profile:
   each profile group carries one strip with that profile's agents.
8. Switch to Brazilian Portuguese: the strip's name, the crew popover's title, bands, search and
   Resume all read in pt-BR.
9. Mixed versions: a remote computer whose catalog response lacks the `instance_threads` echo
   renders its agents Inline under Avatar strip.

Web suites: `always-on-row.test.tsx`, `always-on-signals.test.tsx`, `session-list.test.tsx`
("Always-on strip (#2471)"). CI owns verification; not walked under the dispatch restriction.

## Always-on placement: read notices and thread ownership (#2471)

Use Drawer and then Avatar strip, with the fixture above plus a second profile that holds one
always-on agent. Fail the agent reads at the browser network layer (for example a Playwright route
that answers `GET /api/agent-instances?…&profile=<name>` with 503):

1. Fail every profile's read under All projects: each shown project group replaces its toggle (or
   strip) with "Couldn’t load always-on agents" and Retry. A group that holds only agents (User, an
   agent-only project) hides while its agents are unknown. Scope the list to the agent-only project:
   the notice and Retry sit at the top of the list. Let the read pass and click Retry: one reread,
   and every group and toggle returns.
2. Keep every profile's read failing under All projects: above the shown groups' own notices, one
   list-level "Couldn’t load always-on agents" with Retry also shows, since the agent-only groups
   are hidden and nothing else names them. Let the read pass and click that list-level Retry: one
   reread, the list-level and group notices clear, and the agent-only groups (User, the agent-only
   project) return.
3. Under All profiles, fail one profile's read only: the agents the other profiles returned keep
   their toggles (or avatars), and each group shows the notice with Retry beside them. Hold that
   read (delay it) and click Retry twice: the loaded agents stay, and the notice stays until the
   read answers, then clears.
4. Group by Profile with that profile's read failing: the profile group that holds only its agents
   hides, and one list-level notice with Retry reports it; no shown group repeats it.
5. Switch to another profile while that Retry is pending: the new profile's list shows no notice,
   also after the held read fails.
6. Nest one always-on main under another main in the same project
   (`compozy session reparent <inner main> --parent <outer main>`): the Always-on shelf still lists
   both mains as separate flat rows, and its count includes both. Open a child of the inner main:
   the closed drawer toggle shows the selected plate; under Avatar strip the inner agent's avatar,
   not the outer one's, carries `aria-current="page"`.
7. Start a child of an always-on main in another project (`compozy spawn --agent <agent>
   --ttl-seconds 3600 --workspace <other> --inherit-permissions` from the main; this needs the main at `approve-all` and the other project
   added to the main's project with `compozy workspace edit <project> --add-dir`): the child is an
   ordinary row of the other project under Inline, Drawer and Strip, no toggle or avatar is plated
   while it is open, `instance_threads=exclude` lists it, and its detail
   `instance_thread_main_session_id` is `""`.

Web suites: `session-list.test.tsx` ("Always-on drawer (#2471)", read-notice cases),
`use-agent-instances.test.tsx`; Go: `session_catalog_test.go` (cross-project thread). Walked in QA
r3 of #2471.
