---
id: ET-web-session-sidebar-threads
area: ET
title: In-window sessions sidebar with provenance threads and in-place switch
persona: Bruno
journey: J-14
expected: A session window's topbar shows a List-icon sessions toggle before the goal action; the sidebar starts open as a 360px left rail on the recessed `sunken` surface (a persisted close wins over the default); a `Resize sessions sidebar` separator on its right edge resizes it by drag or arrow keys between 200 and 480 px (never past half the window), double-click resets it to 360 px, dragging past the floor closes it, and the width is one operator preference shared by every session window hosting the shared sessions list (filter, Recent ⇄ All panes, agent groups). Sessions whose lineage.parent_session_id is loaded nest under their root (except `lineage.kind` `fork` and continuations of top-level sessions, which are top-level rows; a continuation whose chain began from a child nests under that child's parent via `tree_parent_session_id`, including repeated continuations), each hanging off the root's rail by a tree elbow that ends at the last child; an open child list leads with its active children (needs you, failed, stuck or running, each part in list order) and shows every one of them even past the cap, fills up to 6 rows with the rest in list order, then "Show N more" reveals the rest and "Show less" folds back, while a child past the cap that is open or selected stays in its place among the shown rows (keyboard cycles, selection ranges and select-all still reach every child and show the ones they land on, which stay shown until "Show less"); the parent shows child counts beside the location, or beside the runtime when the location is absent. Running work has one column, the leading 16px mark column: a thread root draws the running glyph there while any child session or subagent below it runs, whatever its own state (done, idle, stopped, waiting on sessions, monitoring), and a child row does so for its own live subagents (accessible name adds ", working below"; the badge token and the line-2 state word stay its own), except that its own needs-you, failed or stuck glyph keeps its tone and wins; a collapsed project group, session folder or project folder shows one aggregate glyph in its chevron's place with the rows' precedence, needs you (attention glyph) over running, for groups and project folders, running only for session folders (a collapsed paged session folder takes it from the daemon's `page.working` count) (the chevron returns on hover or keyboard focus; on a device without hover, such as a phone, the chevron stays and the glyph sits right beside it; accessible name "N sessions working", "N need you", or both, e.g. "1 needs you, 4 sessions working"), with the count and the always-on avatars staying on the right and no needs-you dot there. The current session row shares the selected-row tint and carries no accent left bar. Clicking another session switches this window to it in place (URL follows, one history entry); if that session already has its own window, that window is focused instead and no duplicate opens. The footer New session action opens the create flow. Open preference, rail width, and per-thread collapse persist across reloads (localStorage compozy:session:sidebar:v1). Subagent sessions (spawn_role subagent) never appear as rows or roots: the sidebar requests subagents=exclude unless a search is active; the parent shows child counts beside its location if available. Otherwise they share the runtime line with subagent counts when space permits. The controls share one branch. Press either count to show its list, or press the active count again to fold it. The shared chevron folds the open branch or opens the children. A failed child keeps a failure mark. Live subagents show live/total, and settled subagents show the total. Subagent lists start closed and read nothing until opened; an open list shows 8 rows per page, active work first (waiting for you → working → failed → queued → settled, newest first within each; the daemon orders before it cuts each page and a live roster sorts the same way), shows every active row even past 8 (reading on while a page holds only active rows), then "Show 8 more" pages the list route; each row leads with the session StateGlyph in its mark column and ends with the status word (`Working` with a ticking elapsed, `Done` with a frozen faint elapsed, otherwise the word alone: Queued, Waiting on subagents, Waiting for you, Idle, Failed, Canceled, Interrupted), dims the title of a done/idle/canceled/interrupted row, and opens that subagent's session; the subagent list choice persists like thread folds; viewing a subagent reveals only it under its parent row; search includes matching subagents nested under their parent; plain spawn, provenance, and recovery children keep their nesting. The title shares its line with the time or actions. The next line shows the available project path, computer and child activity. Omit that line when empty. The last line shows the profile, agent, provider, model and subagent count when available. The agent and profile labels yield to icons in narrow rows. A request for input has priority over the model when space is limited. The row's accessible name and the mark's tooltip read `Provider · Model` in the runtime catalog's display names (e.g. `Codex · GPT-6.1 Sol`, wire ids only where the catalog has no name, neutral fallback glyph for an unknown provider); the glyph is decorative and adds no tab stop, and the tooltip opens on the glyph's hover or the row's keyboard focus (Escape dismisses it); a session without a runtime uses the unknown mark, and the mark follows a runtime change (continue, fork, process replacement) on the next catalog re-read without a per-row request.
entry_points: web session window topbar (session-sidebar-toggle, List icon); SessionSidebar; sessions modal (shared threads); localStorage key compozy:session:sidebar:v1; session-list branch toggle (SessionListBranchToggle) and subagent branch; session inspector Subagents section; GET /api/workspaces/{workspace_id}/sessions?subagents=exclude; docs/design/opendesign/subagents/subagents-navigation.html (VC-01…03)
qa_status: untested
bug_ids: compozy/compozy#416; BUG-20261009-subagent-routes-unavailable
fix_status: fixed
retest_status: pass
fix_commits: ea021855; 49601716; c5105724d
evidence: .compozy/tasks/subagents/orchestration/screens/pr/
last_report: docs/qa/reports/2026-10-09-subagents-r2.md
overlaps: ET-web-sessions-catalog-modal; ET-web-session-thread-full-bleed; ET-web-session-inspector-toggle; ET-web-subagent-card; ET-web-native-subagent
---

Added by the session sidebar + parent provenance feature (2026-08-06), implementing
docs/design/opendesign/session/session-sidebar.html. Flag only — walk in the next QA cycle.

2026-08-06 walked live in lab compozy-session-sidebar-parent-20260806-212647: closed default, PanelLeft toggle, 264px rail, provenance thread (chip=5) nested behind connector, aria-current accent row, chip collapse/expand, in-place switch (URL changed, one window), dedup focus onto the session's existing window (no duplicate), persistence across reload, New session footer, modal shares the same threads. Evidence: journey-log.jsonl + session-sidebar-open-threads.png. Verdict: pass.

2026-08-06 post-walk adjustment: the sidebar toggle icon changed from PanelLeft to the dock's sessions icon (SquareTerminal) so the topbar doesn't show two near-identical panel glyphs. Toggle behavior, testid, and aria are unchanged (component suite re-run green); icon rendering re-verified in the live shell.

2026-08-06 PR 327 CodeRabbit impact: retargeting an already-open session now reconciles its requested route; cyclic lineage remains visible; filtered descendants retain their full ancestor path; collapsed thread and agent bodies are inert. Reset for a targeted live re-walk.

2026-08-06 PR 327 completion: a live root → child → grandchild thread retained its full ancestry under a grandchild-only filter. The thread toggle stayed keyboard-reachable while collapsed children left the accessibility tree, open/collapse preferences survived reload, and selecting an already-open root focused it with two windows still present. The exact differing-route branch and malformed multi-session cycle are public-state edge cases owned by the canonical regression suites. Verdict: pass.

2026-08-06 operator adjustment: the window-level sidebar toggle now uses Lucide List. The dock keeps its own Sessions icon; the topbar control now describes the list it reveals without implying a terminal. Re-verified live with the sidebar open: the List glyph rendered while `aria-pressed` and the accessible label remained truthful.

2026-08-16 issue #416 impact: Loop Goal system sessions now receive informational lineage from the session that started the Loop. Reset for an isolated re-walk that proves the Goal nests under a loaded origin, becomes a visible root when the origin is absent, and keeps neutral child-session copy without changing safe-spawn governance.

2026-08-17 isolated completion walk: the real Sessions list rendered a missing-origin Goal as a
root and its later spawned child beneath the thread connector. The count toggle reported one child
and remained expanded in the accessibility tree. Verdict: pass.

2026-09-11 bulk-actions impact: the shared workspace list now supports checkbox,
modifier/range, and keyboard selection, replacing its toolbar while selection is
active. Thread controls and in-place navigation at rest retain their behavior.
All-workspaces groups remain navigation-only. The new
`ET-web-session-list-bulk-actions` scenario owns selection, catalog membership,
sequential actions, confirmation, and retry; prior thread evidence above is retained.

2026-09-15 quiet-context pass: the current session row dropped its accent left bar; `bg-row-selected` alone marks it, the same tint as multi-selection. Expected updated; the owning unit suite re-verified, no live re-walk.

2026-09-28 session-continue-fork task_04 impact: continue children (lineage kind `continue`) nest under their source like any loaded child; their row subtitle is unchanged, and the session window status line of a continued child adds the neutral origin pill "Continued from {agent}" (fork pill lands with task_06). Reset to `untested` for a re-walk that proves a continued child nests under its source in the rail and the modal, and that selecting it in place shows the pill. Owner of the walk: session-continue-fork task_08.

QA walk 2026-09-28 (task_08 part B2): continued and forked children nest under their source in the window rail (count toggle "7" on the alpha source, "1" on the fork source) and in the catalog modal. Selecting the unopened continued child `sess-3540e32ceffb49f3` switched this window in place (URL followed, window count unchanged) and showed "Continued from alpha". Selecting a child that already has its own window focused it instead. Verdict: pass. Report: `docs/qa/reports/2026-09-28-session-continue-fork-exec-b2.md`.

2026-09-30 shell-rail polish impact (P5): the sessions rail now opens by default in every session window; an operator's persisted toggle (`compozy:session:sidebar:v1`) still wins across reloads. The rail sits on the `sunken` surface with 13.5px row titles and 12px meta, and the pressed topbar toggle reads as the `surface-2` plate (no ring). Pinned by `use-session-sidebar-state.test.ts`. Reset for a live re-walk: open a fresh session window (rail open), close it, reload (rail stays closed).

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

qa-impact: 2026-10-06 (BUG-20261006-derived-child-nested-under-source) — continued and forked sessions no longer nest: they render as
top-level rows while spawned, provenance, and recovery children keep nesting. Flag only.

qa-impact: 2026-10-08 (subagents, ADR-005) — subagent sessions leave the sidebar list; the parent row
gains a subagent chip and the session inspector gains a Subagents roster. Reset from `skipped` to
`untested` for a walk that proves (E2E-009, nav VC-01…03): a parent that delegated 10 subagents shows
one row with chip `10/10` and no subagent rows, and the page of 100 sessions is not consumed by
subagents; hovering the chip lists 5 subagents and `+5 more`; clicking it opens the inspector
Subagents section with 6 rows and `Show N more`, failed rows pinned on top and settled ones under
`Previous subagents (N)`, and `Stop subagent` on a live row (toast `Could not stop subagent` on
failure); after all settle without failure the chip hides; opening one subagent reveals only it under
the parent; a search that matches a subagent shows it nested under its parent; a plain spawned child of
another session still nests with its count toggle; archiving the parent archives its subagents, and a
subagent session offers no archive action. Automated owners: UT-053, UT-W17…UT-W19, IT-029, IT-030,
IT-032.

QA walk 2026-10-09 (subagent parts): on a QA-local patched build subagent sessions stay out of the rail, the chip shows live/total and the failed glyph, hover lists subagents, and click opens the inspector roster; on the stock build no chip renders because `subagent_summary` is missing. Verdict: fail. Report: `docs/qa/reports/2026-10-09-subagents.md`.

Re-walk 2026-10-09 (stock 980d51fbe, subagent parts): subagent sessions stay out of the rail; chip `3/3`, `1/1`, failed glyph with aria `2 subagents, 1 failed`; hover lists subagents; click opens the inspector roster with `Stop subagent` on a hovered live row. Verdict: pass. Report: `docs/qa/reports/2026-10-09-subagents-r2.md`.

qa-impact: 2026-10-16 (#754) — session rows show the provider mark of their effective runtime before
the agent name, in neutral ink, with `Provider · Model` display names as accessible name and tooltip; unbound
sessions show none, and the sub line now spans under the time column. Verified by the owning
`SessionList provider marks` suite and rendered Storybook evidence (`SessionSidebar/MixedRuntimes`,
`MixedRuntimesSelection`, light and dark) in PR for #754; the live walk was not run in that delivery
(heavy QA labs delegated by maintainer instruction). Reset to `untested` for a walk that proves:
a Claude session and a Codex session in one rail show the spark and knot marks; hovering a mark
or Tab-focusing its row shows `Provider · Model` in display names, and Tab moves past the glyph; a freshly created session shows no mark until its first bind; switching a
session's runtime to another provider repaints its row within one catalog re-read; selection mode
covers only the state mark; nested children carry their own provider's mark.

Issue #767 regression (2026-10-16): switch repeatedly between already-open session tabs,
including different worktrees. Initial connection and reconnects shorter than the existing
2-second session transport grace must not show the session-list warning. Hold a real session
stream failure past that grace: the warning appears, then clears immediately when the stream
recovers. Query cancellation on a scope switch must not become a catalog failure. The owning
sidebar hook suite covers the grace boundary; the catalog hook suite covers superseded reads.
Heavy packaged-desktop/E2E execution remains CI-owned for this round.

qa-impact: 2026-10-17 (session row anatomy v2, board `docs/design/opendesign/session-list-density/`) —
line 1 belongs to the title (compact time and on-hover actions share one end slot); owner glyph,
provider mark, agent, attention words, subagent chip, and thread toggle move to line 2, 3px below;
provider marks keep their brand ink; children hang off a tree elbow and collapse to one line when
they repeat their root's agent and provider. Verified by the owning `SessionList provider marks`
suite and rendered Storybook evidence (`SessionSidebar/AllProfiles`, `LongAgentNames`,
`MixedRuntimes`, light and dark) in the PR. Reset to `untested` for a live walk that proves: titles
keep line 1 with All profiles on; hover and Tab reveal the row actions in the time slot; a child on
the root's provider renders one line while a Codex child under a Claude root keeps its mark; a
long agent name truncates before "Needs attention" and the chip/toggle stay whole.

QA impact 2026-10-19 (#825): a just-created session now lands in an existing Session window on the landing desktop (focused, else empty-state, else most recently focused; pinned and other-desktop windows skipped) instead of opening another window. The window choice is owned by ET-web-new-session-reuses-session-window; replay this scenario's create step with a Session window already open.

QA impact 2026-10-19 (issue #843): the open preference and per-thread collapse are now stored per session window (`compozy:session:sidebar:v1`, schema 3, `byScope`) instead of once for every window; a new window starts from the last-used state. Re-walk the reload step with two windows; see ET-web-session-sidebar-per-window.

2026-10-19 issue #836 impact: the rail is now a resizable panel, sized per session window like its open state. The separator
carries the hover/active line, keyboard steps, and a double-click reset; the
width persists in the same `compozy:session:sidebar:v1` blob (a blob written
before widths existed upgrades without losing open or fold state). Collapse,
reopen, and narrow or tiled windows keep the pane at least half the window.
Reset the resize legs for a live re-walk; the focused browser E2E
`Issue 836` in `web/e2e/__tests__/os-shell.spec.ts` owns the drag, clamp,
reload, keyboard, reset, collapse, and narrow-window checks.

qa-impact: 2026-10-23 (#919) — the subagent chip and its hover preview are replaced by in-list
branches: per-kind indicators with one chevron, a segmented control with a travelling pill when a row
has both kinds, slide-left/right list switching, bounded subagent lists (8 rows, "Show 8 more"),
subagent rows that open their session, and a persisted subagent-list choice. Verified by the owning
`SessionList subagents` and `useSessionSidebarState` suites and rendered Storybook evidence
(`SessionSidebar/Branches`: `BranchIndicators`, `SubagentBranchOpen`, `ManySubagents`, `SegmentedSwitch`).
Flag only — a live daemon walk was not run on this machine per operator instruction (heavy local
runs moved to CI); walk it in the next QA cycle.

QA impact 2026-10-23 (merge train): a revealed subagent keeps its own delegated-work control
outside its parent's fold. Open that control and navigate its subagents. During segment travel,
change a live count and confirm the selection plate settles on the new bounds. Disabled branch
reads must not show an indefinite first-page loading state.

QA impact 2026-10-27 (subagent status grammar): open subagent lists no longer render a bare,
same-green dot for running and completed rows. Each row's mark column carries the session
`StateGlyph` (spinning ring for Working, check for Done, attention dot, failed ring, dashed ring for
Queued, subtle dot for Idle, square for Canceled/Interrupted) and its trail the status word; settled
titles dim; rows order by urgency within the loaded page. Owning suite: `SessionList subagents`
("distinct glyphs and words, most urgent first"); fixtures in
`SessionSidebar/Branches` carry a mixed working/waiting/done/failed/idle/queued set. Walk: open a
parent with running and finished subagents and confirm a running row and a done row never share a
glyph or word, and that a waiting or failed row sits above the working ones. Live walk pending.

QA impact 2026-10-28 (#1003): plain clicks on a window sidebar subagent row open its live
read-only drawer and retain the parent's selection and draft. Delegated rows retain explicit
`Open as session` and modifier-click split navigation. Native rows show their attributed activity
in the drawer without a fabricated child session. Rows in the sidebar, transcript, composer roster,
and inspector display recorded provider, agent, model/effort, status and elapsed. Walk selection
replacement, resize and reopen, inspector coexistence, narrow overlay, Escape and focus return.

Drawer inspection steps were verified in the targeted [2026-10-28 run](../reports/2026-10-28-subagent-drawer.md). That run records its bounded coverage and does not re-certify unrelated lifecycle branches.

2026-10-29 merge-train synchronization: E2E-009 waits for the branch's grid-fold
animation to settle before clicking `Show 2 more`. In CI run 40807072482,
Playwright scrolled the still-clipped fold to reach the button; its scrollTop
changed from 19 to 2 during the pointer action, so the click did not expand the
live ten-child roster. At that revision, the test asserted eight rows before the click and
ten afterwards, with unchanged timeouts. This synchronization observes only the
fold animation, not the children's continuously spinning Working glyphs.
Focused re-walk: all three repetitions of the unchanged full E2E-009 journey
passed against the isolated daemon (including the 8-to-10 row assertion, drawer
navigation, inspector roster, and live completion). No full local E2E lane ran.
After #1732, this 8-to-10 paging expectation applies to settled subagents only;
all ten active subagents must show without expansion, as specified below.

QA impact 2026-10-29 (#1036): when a session's runtime moves to another provider, its row's provider
mark now follows the new binding in every scope, not only after a reload. Session-scoped rereads
(runtime and other session mutations, the open session's live tail, prompt completion) also cover
the All projects aggregate catalog, and an accepted prompt that binds another provider or model
rereads the catalogs when the daemon answers rather than at turn end. Changes from the CLI, a native
tool, or a daemon transition still arrive through the catalog stream. Walked in an isolated lab with
acpmock Claude and Codex providers. Composer switch with a held turn, catalog-stream wake suppressed
(window blur): before the fix the row kept the old mark for the whole turn in All projects and in a
single project; after it, the mark changed within 1s in both. `compozy session runtime set` plus
`session prompt` from the CLI, focused window: the mark changed within 1s in All projects and in a
single project. Owning suites: `session read invalidation` in `query-options.test.ts` and the
catalog-rows cases in `session-chat-runtime-provider.test.tsx`. Verdict for this leg: pass.

QA impact 2026-10-31 (#1112): the sessions sidebar reads as a tonal hierarchy. A project header's
name is primary (`fg`, medium) while its count and `+` recede to `subtle`/`faint` and keep their
hover and focus ink. In a row: title (`fg`) > a neutral status word (`fg-3`; semantic attention words
keep their colors) > agent (`fg-2`) > counts, chevron and time (`subtle`). `muted`, `subtle` and
`faint` share one value in the light theme, which is why the agent and the neutral word step above
them. The message trail moved to the transcript's right edge: ticks grow leftward, previews open
toward the content, and the gutter keeps text clear of the ticks. Rendered evidence:
`systems/session/routes/AgentSession` → `LongSidebarWithTrail`, light and dark. Walk: with two or
more sent messages, hover and keyboard through the trail with a right panel open and with the
scroll-to-bottom pill visible, and confirm nothing overlaps. Live walk pending; CI is the gate.

qa-impact: 2026-11-03 (#1191) — a session row's line 2 is the agent's face, the provider mark and one
phrase: the model with its reasoning effort ("Opus 4.1 high"), or, only while the session needs you,
the words that say why ("Needs your answer", "Needs your approval", "Needs attention", "Failed") in the
model's place. Other state words (Working, Waiting on sessions, Monitoring, Done) are left to the glyph
and stay in the row's accessible name. The agent's name is no longer written; resting the pointer on its
face for 700 ms shows it in a tooltip, and the provider mark's tooltip waits the same. Rows no longer
carry the linked-work count or the always-on creator face. Subagent rows on a parent's branch follow the
same grammar: elapsed clock at the end of line 1, face, provider mark and model on line 2, and only
"Waiting for you" or "Failed" written in the model's place. On-demand built-in agents (General and the
on-demand agents of the bundled extensions) wear a gray icon without a plate; always-on agents, bundled
or not, keep their generated face (#1259). The rail's default width is 360 px. Reset to
`untested` for a walk that proves each of these on a live rail in light and dark.

Walk 2026-11-03 (#1191, isolated `targeted` lab, branch fix/issue-1191-session-list-declutter, real daemon
with the acpmock provider): the rail opened at 360 px; spec_conductor, code_implementer, reviewer, general
and orchestrator rows wore bare gray icons and read "Opus 5.5"; two orchestrator children read "Needs
attention · Stopped before delivering" with no model; seeded agents kept their generated faces; hovering
the reviewer face showed "Reviewer" after the delay; light and dark both checked. Subagent rows and the
700 ms delay were walked in the gallery and are owned by `session-list.test.tsx`. Evidence:
https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-1191/cded6e2862aa/03-real-dark.png,
04-real-light.png and 07-real-tooltip-dark.png under the same prefix. Lab teardown clean. The rest of this
scenario was not re-walked, so it stays `untested`.

Review repair (#1215): subagent buttons announce title, provider, model, effort and agent; rows
without a navigation target also expose their state to assistive technology. A branch in All projects
uses its parent's workspace/profile agent catalog. Effort appears only with a model and is included
in session accessible names. Verify with the focused session-list and subagent-format suites; a new
live assistive-technology walk remains pending. Agent appearance writes through native tools, CLI
and HTTP now reject generated faces with a background choice; saved plate-bearing faces retain
their identity on reads without rewriting authored data. No DTO, hook, config-key or workspace
isolation changes. The official agent-definition reference already limits backgrounds to symbols.

qa-impact: 2026-11-04 (#1290) — a row whose saved runtime selection has not reached its runtime yet
(a provider switch saved during a turn, or a selection saved while the session was stopped or released)
keeps the bound or recorded runtime's mark and model and adds the selected model after an arrow on line 2
(`Opus 4.1 high → GPT-5 medium`, the arrow `faint`, the next model `muted-foreground`). The mark's tooltip
adds `Next message: Provider · Model` and the row's accessible name adds `, next message: Provider · Model`.
The row and the composer now agree on what the next message runs. A same-provider model, effort or speed
change applied live clears the marker as soon as `runtime.effective` reports it. Owning suite:
`SessionList provider marks` in `session-list.test.tsx`; rendered evidence: the `session-list-row`
prototype's `pending-switch` state, light and dark. Live walk pending.

Walk 2026-11-10 (#1474, isolated `targeted` lab, real daemon built from the branch with the acpmock
provider): a parent with 9 child sessions opened with 6 children and "Show 3 more" closing the rail;
"Show 3 more" revealed all 9 and turned into "Show less", which folded back to 6; the control was
reachable by Tab and toggled with Enter. With the 9th child open and the 8th in "Needs attention", both
stayed in place under the first 6 and the control read "Show 1 more". Ranges and select-all across
hidden children are owned by the `child session cap` cases in `session-list.test.tsx`. Evidence:
https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-1474/66b6a3741/01-capped.png, 02-expanded.png,
03-collapsed.png and 04-pinned.png under the same prefix. Lab teardown clean. The rest of this scenario
was not re-walked.

qa-impact: 2026-11-13 (#1644) — a continuation of a child session (for example one stopped by a daemon restart and continued by its orchestrator) now nests in the original parent's thread beside its predecessor, through repeated continuations; continuations of top-level sessions and forks stay top-level rows. The catalog resolves the parent server-side (`tree_parent_session_id`). Flag only.

qa-impact: 2026-11-14 — Deleted delegated children (#1708)

After a completed or failed delegated child resumes work, delete that child session. Re-read the
parent's subagent summary and urgency-ordered roster: the deleted child must not count as resumed
or show Working; a failed delegation remains counted as failed, and completed/canceled/interrupted
rows sort with settled work rather than ahead of queued work. Other children keep their activity.
Reopen a database from before the fix with stale working/idle activity and no child link; verify the
same result without losing its saved outcome. Automated owners: the globaldb subagent state and
open/upgrade suites, plus the session service's deleted-child activity case. Local scenario execution
is deferred to CI under the parallel-dispatch operator restriction.

qa-impact: 2026-11-15 — Active child sessions and subagents first (#1732)

Open a parent with more than 6 child sessions where a child past the sixth is running and another
needs you: both lead the open list without "Show more", the rest keep list order, and "Show N more"
counts only the rows still hidden. Start a hidden idle child: it moves to the front; let it settle: it
returns to its place. With more than 6 active children, every active child shows. Keyboard cycles and
selection ranges walk the same order. Open a parent's subagents with more than 8 rows where an older
subagent is working: it shows ahead of failed, queued and settled rows on the first page, through
both the paged route (`order=urgency`, rank waiting → working → failed → queued → settled) and the
live roster; more than 8 active subagents all show. A subagent `order=urgency` cursor minted before
the fix (version 1) still pages after the upgrade: it resumes under the new rank and may repeat a
failed row, but never skips an unseen one (compatibility shim, removed in v0.8.0). Automated owners: the
`child session cap` and `SessionList subagents` cases in `session-list.test.tsx`, `visibleSessionOrder`
in `session-folders.test.ts`, `subagent-format.test.ts`, and the globaldb urgency paging case. Flag
only — the live walk is deferred to CI and the next QA cycle under the parallel-dispatch operator
restriction.

qa-impact: 2026-11-15 — E2E-009 co-delivery for active-first branches (#1732, #1733)

The existing acpmock journey delegates ten real subagents and asserts all ten rows are visible
when the branch opens, with no "Show more" while they are active. Drawer navigation and the
inspector's separate six-row cap remain covered. After all ten complete, close the parent's window
and open another session in a fresh page so the parent's branch uses the HTTP list route: assert eight settled rows,
click "Show 2 more", verify a successful urgency-list request with a continuation cursor,
and assert all ten distinct rows are visible with no remaining expansion button. The fold
animation must settle before the paging click. Automated owner:
`web/e2e/__tests__/session-subagents-navigation.spec.ts` (E2E-009). This replaces the obsolete
expectation that active rows require expansion. No local run; verification belongs to main CI.

qa-impact: 2026-11-21 (#1926) — running activity moved to the leading mark column for every sidebar row
type. A parent with a running child session or live subagent leads with the running glyph unless it needs you, failed or is stuck; the
branch toggle keeps its icon, count and only attention/failed escalations; a collapsed project group shows its
state glyph where the chevron rests (needs you over running), and a collapsed session folder shows the running glyph there. Walk: a done parent with a
running child (leading glyph spins, toggle shows no glyph), a needs-you parent with live subagents
(attention glyph stays), a parent waiting on sessions with a running child (running glyph leads, "Waiting on sessions" word stays), a collapsed project group with working sessions and one needing you (attention
glyph leading, named "1 needs you, N sessions working", no dot on the right), a collapsed project folder holding that project (attention glyph leading), a collapsed folder holding a running session (running glyph leading,
chevron back on hover). A collapsed paged session folder (#1935) reads its count only; the daemon returns `page.working` with that count, so it still shows the running glyph. Owning suite: `web/src/systems/session/components/__tests__/session-list.test.tsx`.

qa-impact: 2026-12-09 (swarm S9, US-018) — annotated child sessions fold under their parent by
default. A child whose `annotation.fold` is true starts folded; the operator's open or fold is stored
per row and wins. The group head (an annotated session that does not fold itself) shows the generic
panel mark and "{n} members · {m} need you" (or "· {w} working", "{n} members", "No live members")
from the catalog's `annotated` rollup in place of the child count and the model phrase. Its leading
mark draws the attention glyph while a group session needs you ("Session badge: {badge}, needs you
below"). Unfolded, each member nests its helpers under it behind its own "+N" fold; while it is
folded, the member's leading mark shows a helper that needs you or failed. A search shows a
matching folded member and its ancestors with the lead, for a client filter and for a server
search, with the rail open or closed (cycle shortcut). Rows, keyboard cycles and selection ranges
use one fold predicate. Children without an annotation behave as before. Walk: a lead with three
members and one helper (folded, "4 members"); unfold the lead and the member; reload (both stay
open); search the helper's title (shown under its member and lead); a member that asks a question
(summary "· 1 needs you", attention glyph on the lead row). Owning coverage: `session-folders.test.ts`
(UT-042) and E2E-003 in `web/e2e/__tests__/sessions-board.spec.ts`. Walk pending in the swarm S26
integration walk.

qa-impact: 2026-12-23 (`swarm-ui` S10) — the row of a lead whose swarm ended shows the outcome and the
open left items ("Delivered · 2 left for you", "Partly delivered", "Cancelled", "Finished") in place of
"No live members". A lead without a stored outcome and without live members reads as before. Walk: finish a
swarm with two left items; mark one as handled (the row reads 1); clear the mark; start a second swarm in the
same lead (the row shows the live members); expire the finished swarm (the fact goes away); switch the
language. **Not walked.**

qa-impact: 2026-12-10 (session list Filter) — the Archived shelf reads whole threads
(`include_ancestors=true&ancestor_scope=thread`). An archived child whose parent still runs nests
under that parent. The parent is a quieter context row with no model and a "Not archived" note, and
the header count leaves it out. Threads, subagents included, start folded in the archive until the
operator opens one or picks a fold depth. Only a subagent whose parent was deleted (a parent id with
no catalog title) leads its own row as "Subagent of a deleted session". While a Filter facet applies,
the list reads threads the same way: a parent that does not match stays as a quiet context row, and
its thread opens on the matches unless the operator folded it. Owning suites: `session-list.test.tsx`
("Should show a context parent in …"), `session-hierarchy.test.ts` (orphan rule) and
`session-catalog-auto-fill.test.ts` (context rows). Not walked; verify in the next QA cycle.

QA impact for #2255. Open child 08 of eight idle children and sort the sidebar by **Name**.
Child 08 stays visible alongside the first six. Ctrl-click or Cmd-click child 01, then choose
**Select all**. Child 07 appears without pressing **Show 1 more**. Rename the parent from a
second client. Once the new name appears, press **Done**. Both children remain visible.
**Show less** hides child 07 and keeps the open child 08.

Open the parent, select all again and press **Done**. Rename the parent again while no child
is open or selected. Children 07 and 08 remain visible after the new name appears.
**Show less** restores the first six. Repeat the selection and clear it, then fold and reopen
the thread. Only the first six children should appear. E2E-009 in
`web/e2e/__tests__/session-subagents-navigation.spec.ts` covers this sequence. The child
session cap suite in `session-list.test.tsx` covers two appearances of the same parent with
different child lists, each showing its own rows. Live walk pending.

## Session list hierarchy

At phone width, open Sessions without a selection. Select **Show sessions**. Check that the sheet opens.
Check that the sheet lists the project sessions. Close it and verify that **Show sessions** appears again.

1. Open All projects and All profiles. Compare a pinned session and a regular session.
2. Check that status icons and titles align. Check the folder icon and project path below each title.
3. Use a parent with two working children, three idle children and active subagents.
4. Check the child counts beside the path. Check the subagent counts beside the runtime.
   Hide the path and computer at 360 px. Both counts must share the runtime line.
   Open the subagent list. Compare the height of a placeholder with the loaded row.
   Use Tab to reach a child. The complete focus ring stays visible.
5. Switch between the two lists. Fold the active list and confirm that the parent stays selected.
6. Resize the sidebar to 200, 297, 360 and 480 px. Check the counts and the full labels on hover.
7. At 200 px, check a parent with children and no subagents. Its model stays visible below the child counts.
8. At 260 px, compare two parents with one completed child each. A subagent count must not shorten the project name.
9. Open a child in the same project and profile. Check that neither label repeats.
10. At 360 px, use a parent with two idle children and subagents. Check the open and closed states.
    The button reads **2 child sessions** on screen and in the accessibility tree. **2 idle** appears beside it.
    The tooltip and accessible description include the idle count.
11. In a project named **northstar**, use children that need attention, are working and are idle.
    At 360 px, confirm that the project and all counts fit when folded and open. At 480 px, check the full activity text.


QA impact 2026-12-15 (session labels): Labeled root rows render inline `SessionLabelMarks` in `modelAccessory` on the third line (zero added lines, 16 px icon slots, dynamic names + `+N` and tag fallback down to 200 px) while child sessions, subagents, and context-only rows show no label marks or `Labels…` editor. Independent child-session and subagent branch toggles remain separate controls with intact counts and attention signals. Owning coverage: UT-001 (`session-list.test.tsx`), E2E-001 (`session-hardening.spec.ts`).

2026-12-25 qa-impact (complete text on hover): the tooltip of a session row starts with the complete title, then shows the
path, the computer, the date and the reason. Hover a row whose title does not fit, an always-on row, a subagent row, a
card of the sessions board and an always-on card. Each one shows its complete title. With Português (Brasil), the tooltip
of a session on a computer that is off ends the computer name with `(offline)`. Status stays `untested`.

In Brazilian Portuguese, check that the footer shows **1 ociosa** and **2 ociosas**. Switch the language without closing the list.
In English, check **1 needs you** and **2 need you**. Confirm that zero totals remain hidden.
