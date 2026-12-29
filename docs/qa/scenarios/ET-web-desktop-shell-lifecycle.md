---
id: ET-web-desktop-shell-lifecycle
area: ET
title: Operate the desktop shell across workspaces and connection states
persona: Bruno
journey: J-operate-desktop-shell
expected: A fresh workspace renders one persistent desktop with the full-width topbar, the dock as a left rail, and a flat desk on an empty desktop with no tabs ("This desktop is empty", **Choose a destination**, "or press ⌘K"; #1799); local streams attach without requesting remote gateway tickets or logging product errors; workspace switching isolates complete window topologies; stream loss exposes an honest disconnected state, blocks unsafe mutations, and reconnect replaces the query cache from a new snapshot fence without regressing revision; a saved layout naming an app that is no longer registered (the retired `knowledge` window) drops that window, keeps the session window rendered with no console error, and stays stable across reload.
entry_points: web desktop root; workspace trigger; window-manager WebSocket stream
qa_status: untested
bug_ids: BUG-0017; BUG-20260813-desktop-shell-context-order; BUG-20260729-session-window-cross-tab-focus
fix_status: fixed
retest_status: pass
fix_commits: c3c50b6; 531b9f5; 538777e; a1baedd3a
evidence: /Users/pedronauck/dev/qa-labs/compozy-window-manager-hardening-20260901-200758-934379-lab/qa-artifacts/qa/test-cases/walk-window-manager-stream-results.json; /Users/pedronauck/dev/qa-labs/compozy-window-manager-hardening-20260901-200758-934379-lab/qa-artifacts/qa/test-cases/walk-parity-results.json; /Users/pedronauck/dev/qa-labs/compozy-window-manager-hardening-20260901-200758-934379-lab/qa-artifacts/qa/screenshots/08-daemon-restart-reconnected.png; /Users/pedronauck/dev/qa-labs/compozy-window-manager-hardening-20260901-200758-934379-lab/qa-artifacts/qa/screenshots/23-v3-migrated-live.png; /Users/pedronauck/dev/qa-labs/compozy-window-manager-hardening-20260901-200758-934379-lab/qa-artifacts/qa/qa-audit-report.json; /Users/pedronauck/dev/qa-labs/compozy-window-manager-hardening-20260901-200758-934379-lab/qa-artifacts/qa/teardown.json
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-window-manager-public-parity; ET-window-manager-multi-client; ET-web-window-routing-lifecycle; ET-web-menubar-menu-set
---

QA impact 2026-12-27. Close the workspace switcher and the Sessions modal.
Start a turn in another workspace of the active profile. Check that the tray shows activity.
Stop the turn. Check that the tray returns to idle when no other session works or needs attention.
Open the Sessions modal. Verify that each catalog refresh sends only one default facets request with the tray active.

qa-impact: 2026-12-18 ([#1790](https://github.com/compozy/compozy/issues/1790), desktop performance census).
On a browser with Web Locks, preload the desktop route without navigation. Verify that the browser requests no client lock.
Navigate to the desktop. Verify that one lock request starts while workspace data loads.
Delay the lock grant. The route can load, but the shell must wait for the grant before it registers the client.
Reload the tab and verify that it retains its client ID. Open a copy and verify that it gets a different ID.
Without Web Locks, verify that reload still uses the one-time handoff. Keep the eleven-tab restore limit below 500 ms.

qa-impact: 2026-11-16 CI flakiness decisions relocate E2E-023 to the nightly performance
census. Five independent, unretried eleven-tab runs retain every envelope; both the
switch and peer median must be <=50 ms. The lane runs nightly or on explicit
ci:full PRs, is informational outside merge-gating aggregators, and updates one
performance tracking issue on rejection. Each run still asserts restore <500 ms and
functional convergence. A missing/failed sample fails the census with an annotation.
The census analysis counted 24 intermittent performance failures (51–73 ms), so five
samples and the median tolerate isolated spikes while failing a majority breach;
this is not evidence of a production root cause or per-frame headroom. The ordinary
merge/release browser lanes exclude `@perf`; nightly and explicit `ci:full` PRs
exercise the dedicated census. Validation receipts belong to the delivery PR; no local E2E
walk is claimed under the overloaded-host restriction.

### Initial desktop restoration (#1790)

1. Reload a desktop with eleven tabs. Check all tab IDs and the active window.
2. Run E2E-023 five times without retries. Each restore must take less than 500 ms after the snapshot response.
3. Check the switch and peer medians. Each must stay at or below 50 ms.
4. Delay the layout settings response. The shell waits up to 200 ms before it mounts controls without the layout.
5. Release the response. Check the same desktop element and restored tabs. Repeat in both themes at 320 and 1,680 pixels.
6. Verify that setup can display the desktop immediately. Switch projects and check that open editors retain unsaved changes.

qa-impact: 2026-11-21 (#1790). On cold reload of the eleven-tab desktop, the
registered client's layout configuration read starts as soon as registration
is accepted. Restore still measures from the snapshot response to the tab
bar, with the existing 500 ms limit. The E2E-023 census verifies the reload,
switching and peer convergence in CI.

qa-impact: 2026-11-15 accepted window-manager commands retain workspace authorization and
finish their durable commit within a separate 30-second lifetime after a browser disconnect.
Pin a tab and immediately reload; its pin and leftmost position must survive. Repeat with
another layout change. Tabs-split E2E-004 remains unchanged and CI owns the real-browser check;
the shared handler suite cancels the request after body admission and reads committed state.

qa-impact: 2026-11-13 (#1660) ordinary tab/head clicks below the 5 px drag threshold must
not prepare drop geometry or publish an active drag view. Verify click activation and
head controls, then drag across the threshold (including a release without an intermediate
move), reorder, split, cancel, and converge from a second client. Retained tab trees observe
their own members and projection; sibling focus changes must preserve hidden app state, while
member updates/removal and split topology still propagate. Merging or splitting tabs must not
invalidate the desktop indicators; desktop rename, order, membership and attention still update.
E2E-023 owns real-browser acceptance
with eleven tabs, the unchanged 500 ms restore budget and both 50 ms switch/convergence bounds.
CI owns verification; local runs and screenshots are waived by the v0.6.3 release dispatch.

qa-impact: 2026-11-12 (#1543) a client-side window-manager stream failure (a frame that cannot be
parsed or applied, a throwing subscriber, a failed socket write or resync) now reconnects the
stream with backoff instead of leaving the layout degraded while heartbeats keep the socket open.
The fresh fence snapshot clears the "Can't save window layout — retrying" pill and re-enables the
dock without a reload; the pill's tooltip names the underlying error. Re-walk dock ⌥-click "Open in
split" after a forced stream failure. Flag only; the next QA cycle owns live retesting.

qa-impact: 2026-11-03 (#1180) each queued window-manager command now carries an 8 s deadline from
the click: a command still queued past it resolves unapplied and its in-flight request aborts,
instead of replaying a stalled backlog at once. Re-walk rapid activations while sessions stream.
Flag only; the next QA cycle owns live retesting.

story: As a builder, I can see the authoritative desktop state, understand when it is disconnected, and recover without mixing workspace topology or revisions.

QA impact 2026-10-05 (dependency upgrades): window bodies mount at deferred priority so
restored frames commit before content performs layout measurements. Re-walk the existing
11-window restore/drag/convergence envelope (E2E-023, 500 ms restore budget; one distinct window per registered app, no Knowledge), plus the
shell's window, menu, overlay and peer-navigation journeys. No test threshold changed.
Re-walk passed through `COMPOZY_E2E_WEB_SHARD=2/4 make test-e2e-web`: all 83
scenarios passed, including 76.1 ms restoration and the unchanged drag/convergence
assertions. See `docs/qa/reports/2026-10-05-dependency-upgrades.md`.

qa-impact: 2026-07-22 window-management hard cut replaced key-level hydration with snapshot-fenced Query reconciliation and client-scoped Zustand presentation; 2026-07-24 the win-layer reserves the Dock band (windows, fullscreen fills, and floating clamps stop above the Dock), reconciled active-desktop changes (zoom, cross-desktop focus, remote switches) synthesize the same keyframe slide as an explicit switch, and rapid commands queue behind the in-flight one instead of being silently dropped; the same-day review now remeasures work-area origin after orientation and Dock layout shifts, while queued commands reject an enqueue-time binding that no longer matches the active workspace/client; 2026-07-24 the menubar chrome became a real `role="menubar"` whose items include the Compozy mark and the workspace chip (menu set tracked in `ET-web-menubar-menu-set`), so the workspace trigger is now a menu item rather than a plain button. Flag only; the next QA cycle owns live retesting.

qa-impact: 2026-07-31 frame-based decks, semantic multi-instance lookup, and state-preserving hidden
members changed shell projection and activation. Reset for the tabbed shell.

qa-impact: 2026-08-10 local stream authorization stopped probing the remote-only ticket endpoint and
now reads the listener tier explicitly. Reset for a clean-console Web and desktop-app re-walk.

qa-impact: 2026-08-20 command-palette QA repaired shell provider order, required empty wire arrays,
and the scoped settings-cache projection after each defect blocked desktop boot or window rendering.
Reset for the Task 12 shell-adjacent re-walk under `CH-untested-068-operate-desktop-shell-bruno`.

qa-impact: 2026-08-20 the palette delivery reintroduced `useDesktop` inside `useDesktopChrome`,
above the provider that hook feeds. Restored owner-atom reads. Flag only; this scenario was
already `untested`.

Walk (Task 12 re-walk):

1. Boot the daemon-served desktop — the palette registry consumer mounts under the shell provider
   and the desktop renders instead of the root error boundary.
2. Inspect the command catalog and Window Manager client payloads — command collections, client
   collections, and `global_shortcuts` are `[]`, never JSON `null`.
3. Confirm `global_shortcuts` registers the intended map and the shell reports each chord's state.
4. Confirm settings reads use the workspace/client-scoped Query-cache envelope, not a global bare
   config, so a window renders after `/agents`.

Expected evidence: boot screenshot without the root boundary; wire excerpts showing empty arrays
and `global_shortcuts`; the scoped-settings window render after `/agents`.

Walk result (2026-08-20): PASS. The workspace-scoped settings response returned required empty
arrays and an intended global shortcut without premature registration status. Agents opened in a
real desktop window with no sync warning and remained rendered after a full page reload.

qa-impact: 2026-08-20 Knowledge route projection stopped allocating a new selector result on each
external-store read. Reset to verify that opening Knowledge does not enter a render loop or break
the desktop shell.

qa-impact: 2026-09-01 stream hardening: heartbeat frames, a client stall watchdog, wake/online
verification, jittered reconnect, and 409 self-recovery replaced the sticky read-only conflict state.
Reset to re-walk "stream loss exposes an honest disconnected state ... reconnect replaces the query
cache from a new snapshot fence" from the current build; liveness assertions live in
RT-window-manager-stream-liveness.

qa-impact: 2026-09-01 a reconnect fence replaces the cache even at an equal revision, so a daemon that migrated an arrangement at load re-renders without a reload; walked B7 and P5a on the final binary.

qa-impact: 2026-09-29 issue #679 bounds session-catalog wake reconciliation to one window every five
seconds, retains a final wake after an in-flight read, pauses catalog wakes while hidden or unfocused,
and waits thirty seconds after catalog errors. Live streams own attention-summary refresh; fallback
polling pauses when hidden and backs off on errors. Each browser load uses a distinct opaque
`X-Compozy-Client-ID`, recorded as `client_id` in HTTP request logs.

The automated soak runs in the release desktop nightly lane (`make test-e2e-desktop-nightly`).
Regression walk for #679: seed at least 300 durable sessions, keep an active Loop and the desktop
open for sixty minutes, and record `/api/sessions` requests by client and minute. With unchanged
mounted consumers, require no more than thirteen catalog wake windows per consumer per minute
and no increasing request trend. Blur/hide the window, then restore focus and verify one pending
catalog reconciliation; inject a catalog failure and verify thirty-second backoff with the visible
error retained. Count-free cursor reads (`skip_total=true`) must omit `page.total` while preserving
cursor, ordering, scope, and the bounded row count. Default requests retain exact totals. Runtime QA
owns the actual minute counts and final whole-app threshold receipt; unit timer acceleration is not
sixty-minute runtime evidence.

qa-impact: 2026-12-24 a window whose focus is in an embedded page keeps its session catalog live. In
the desktop app, click in a page of the Browser app and let a session in another window finish. The
session list and its badge must change within ten seconds, without a click on the shell. Repeat with
an HTML preview in the Files app. Then go to another application, let a session finish, and return
with one click in the embedded page. The list must also change within ten seconds.

qa-impact: 2026-09-29 final #679 catalog consumers use one count-free first page per mounted list,
metadata-only exact facets, and explicit Load more. Seed additional history beyond several pages
and verify that automatic wake requests and rich hydrated rows do not grow. Load more must preserve
ordering/completeness through `has_more`; a wake returns to the first page with Load more available.
Verify All/Needs you/Working/Finished/Idle counts against the scoped population, including active
sessions counted once and archived/profile-isolated rows excluded. Search visible title/agent,
including unnamed `New session` rows, while chip counts remain independent of the search text.
Record final bundle evidence separately from any soak started before this consumer migration.

Final scope preservation for #679: add more than100 newer quiet sessions around an older needs-you,
finished, and working session. The navigator first page must retain those bands and its ascending-ID
attention-time tie order. Dock launch must choose the most recently created unarchived session even
when an older session was updated later. Add more than100 pending terminal permissions and verify
the exact terminal dock badge, resolving one request and switching workspace/profile; historical,
archived, internal, and foreign-scope rows must not leak into that counter.

Visible search parity: verify Greek title `ΟΣ` with query `ος` and agent `İ` with query `i̇` across
durable and active rows. Search ignores case and accents: `sessao` finds `Sessão`, and `sessão`
finds `Sessao`. The result does not depend on the display language.

qa-impact: 2026-09-30 shell rail v2 (flat topbar, left dock rail, gutterless tiling, browser-tab deck, light/dark theme). The shell grid is now topbar (full width) + rail (left) + desk; the dock band, glass menubar and wallpaper hint are gone and the default desk is flat. Reset for a boot, workspace-switch and reconnect walk in both themes.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.


QA impact 2026-10-06: Verify that twelve persisted windows restore within the existing
500 ms E2E-023 budget when the desktop snapshot arrives before layout configuration.
Do not mount an empty desktop composer during that interval. Preserve final geometry,
active window, and the existing drag responsiveness assertion. Focused hook regression
and throttled browser profiling are recorded in the dependency-upgrades report; the
full official shard rerun and final CI evidence are recorded separately.

QA impact 2026-10-07 (memory removal): the daemon reconciles every loaded window-manager snapshot and `window_layout` resource: windows whose `app` is no longer registered are dropped, the topology is renormalized, `/settings/memory` window routes are rewritten to `/settings`, and the result is persisted once, after which the daemon logs `windowmanager.snapshot_reconciled` with `workspace_id`, `profile_id`, the sorted `dropped_apps` (here `knowledge`), the `rewritten_routes` count, and the new `revision`, counting the current arrangement, its history, and its closed windows (a reload logs nothing more); the web guards its descriptor lookups and skips unknown apps. Walk (E2E-008): seed the window-manager snapshot with a `knowledge` window beside a session window, including a case where Knowledge is the only window in its frame and one where it is focused, load the desktop, and confirm the session window renders, the console is clean, and a reload keeps the layout stable. The 2026-08-20 Knowledge route-projection note and the 2026-10-06 "twelve persisted windows" restore budget are historical; the budget check now uses the eleven registered apps. Stale skipped verdict reset to untested; no QA session ran.


QA impact 2026-10-23 (#941): Repeat E2E-023 with eleven retained windows in each peer.
A geometry-only authority update must converge without a peer long task above 50 ms;
keep the existing 500 ms restore and drag budgets. Retained app surfaces subscribe
to their own surface metadata, while the outer frame owns position and size. Unchanged
frames must remain outside the render path when a sibling moves. Verify
that minimize/restore, app retargeting, placement changes, and window removal still
propagate. The existing OS interaction hook suite covers metadata propagation and
geometry render isolation. CI owns the browser measurements and delivery gates.

QA impact 2026-10-25 (v0.4.1 release): app-specific loading skeletons must join the
deferred window body, after the initial frame measurements. Restore eleven saved
windows with their authoritative geometry, routes, and focus; suspended bodies must
still show their app-specific fallback. Re-walk E2E-023 without changing its 500 ms
restore or 50 ms convergence limits, plus the profile and Terminal settings journeys.
The existing OsWindow component suite owns route-aware loading and responsive decks.

Focused local profiling at 4x CPU slowdown reproduced a 565 ms restore before the
change. Three runs with deferred skeletons passed at 320.7, 345.0, and 346.7 ms,
including the unchanged drag and peer-convergence assertions. CPU samples attributed
165.1 ms to the resizable component's initial measurement before the change versus
12.0–14.3 ms afterward. Temporary profiler instrumentation was removed; full current-head
CI and release publication remain separate delivery gates. This is focused evidence,
not a re-walk of the complete lifecycle scenario.
The unmodified browser scenarios then passed (7 tests): restoration took 75.2 ms, and
profile switching, profile settings, Terminal settings, appearance, floating geometry,
and alternate-screen reflow retained their existing assertions.

QA impact 2026-10-27 (session responsiveness): authoritative geometry now subscribes
inside the live window layer. Shell chrome observes window membership, appearance,
and desktop attention; a closed desktops overview suspends its window projection.
Open the overview after peer moves, renames, and removals and confirm it shows current
state immediately, then continues updating while open. Keep retained windows, routes,
focus, compact layout, and attention indicators correct. Re-run the unchanged E2E-023
11-window envelope and the existing shell lifecycle shard, including E2E-006 visible
session streaming. The OS interaction/window/overview suites pass 99 focused checks;
the overview regression fails against the prior implementation. Current-head browser
and repeated-envelope acceptance is tracked on PR #983. See
`docs/qa/reports/2026-10-26-session-responsiveness.md` for the profile evidence and scope.

The model-catalog follow-up also stabilizes collections and mutation callbacks used
by the shell's agent dialog. Keep that dialog closed during the peer envelope, then
open it and verify the current provider list, model selection, create and duplicate
flows. The repeated envelope remains the performance acceptance owner; isolated
passes and compiler diagnostics do not establish that budget.

QA impact 2026-10-28 (TanStack data loading): boot with no open windows, sustain
pointer or keyboard intent on a closed dock app, and verify that its code and canonical
first reads start before activation without changing window topology. Brief intent must
cancel; dormant/modal/disconnected controls must not preload. Repeat Settings in the
rail footer and compact layout. Concurrent listener discovery must share one status read,
retain independent remote tickets, and recover after cancellation/failure. The targeted
real-daemon walk observed startup status reads 6→2 and Tasks data/code before the click;
focused dock/auth suites cover compact and failure boundaries. This slice does not
re-certify the complete lifecycle/peer envelope. See
`docs/qa/reports/2026-10-28-tanstack-data-loading.md`.

QA impact 2026-11-10 (#1448): an unchanged workspace-catalog poll must not re-render the
shell. Each 10 s refresh used to re-render every `useActiveWorkspace` caller (the hook
spread the whole query result), every worktree listing (it read the catalog's refresh
time), and callers that read no catalog field; on a CI peer that render landed in the
E2E-023 convergence window as a 54 ms long task. Keep the 50 ms convergence limit and
measurement unchanged. Verify that a catalog whose rows change still updates the project
rail, palette, and worktree listings, and that a listing parked on a gone root (410)
recovers on the next catalog observation even when the rows are unchanged. With the peer
CPU throttled 6x, a 20 s idle window on both peers recorded 6 and 4 long tasks of
71–130 ms before the change and none after. The workspace hook suites cover both
behaviors; repeated unmodified E2E-023 runs passed with 0 ms peer-convergence tasks.

QA impact 2026-11-14 (#1700, third pass): a retained window's live-data lease (enabled
reads, live streams such as the home activity stream, app preload) now follows focus only
after the new lease has held for 500 ms. Click quickly through several tabs and confirm the
tabs show at once with their cached content, then rest on one: within about half a second
its live data resumes (a session tab's live tail follows new turns again, the home
dashboard's activity stream reconnects) and the tab left behind pauses. A burst that only passes
through a tab must not start that tab's streams or reads. Hiding the browser document still
pauses every window immediately. The OS interaction-hook suite owns the settle and
pass-through invariants; E2E-023 keeps the 11-tab fixture and the 50 ms switch/convergence
and 500 ms restore limits.

QA impact 2026-11-14 (#1700): keep the command palette closed during the 11-tab
switch burst, then open it on a session tab. Its focused-session commands and worktree
selection must target that current window, including after another close/switch/reopen.
Closed palettes must ignore focus publications rather than rebuilding their entity and
ranking tree on each switch. The OS interaction-hook suite owns this subscription and
reopening invariant; E2E-023 retains the 50 ms switch/convergence and 500 ms restore
limits and the 11-tab fixture. Runtime identity refreshes must not wake destination-only
workspace readers or multiply their polling timers. Home-path labels and User session
roots still follow the daemon home through the dedicated home-directory hook; the
workspace hook suite owns this separation.

QA impact 2026-11-13 (window-tabs-split S9): the topbar pager was replaced by the desktop
indicators. On boot and during stream loss confirm the dots render, switching is
`aria-disabled` and the dot menu does not open until a registered client is live, and that
reconnect re-enables both without a remount of the desk.

qa-impact: 2026-11-13 window-tabs-split S10. The empty-desktop card and composer were removed: a fresh workspace's desktop shows one tab with a New tab window. Earlier walks above that mention the card or the composer are history. Walk the boot step on a fresh home and confirm the New tab window instead of a card; the rest of the expectation is unchanged.

qa-impact: 2026-11-17 #1799. A fresh workspace's desktop has no tabs and shows the empty-desktop prompt instead of a New tab window; walk the boot step once.

Duplicate a browser tab while a project desktop is open. Verify the copy
registers a different window-manager client, and that panels and terminal
controls in the original tab keep working. Reload the original and verify
its client ID is retained.

QA impact 2026-12-24 (parts of the app that do not load):

1. Open the desktop and a session with a draft in the composer. Block `/assets/*` in the browser tools, then open About. The desktop stays, and a dialog says "This dialog couldn't open" with **Close** and **Reload**.
2. Select **Close**, remove the block and open About again. It opens. A browser that keeps a failed import shows the same dialog again, and **Reload** opens it.
3. Block `/assets/*` again and open an app that was not open before. Its window shows **Reload** in place of **Retry**. Remove the block and select **Reload**. The app opens and the draft is still there.
4. Leave a tab open while the product updates to a newer build. Then open an app that was not open before. The page reloads once on the new build. With a dialog open, the page does not reload by itself.
5. Let the browser translate the page to a third language while a turn runs. The transcript and the menus keep updating, and the desktop stays.
6. Reload, then open **Rename** and **Move to Later** from a session row. Each dialog opens at once on its first use.

Not walked yet. Automated: `page-guards.test.tsx`, `os-window-error-boundary.test.tsx`, `sessions-modal.test.tsx`, `session-window-empty.test.tsx`.

## Live connections

1. Hide a tab with open live views. Confirm that the tab releases streams and stops periodic reads.
2. Return to that tab. Confirm that its data updates and only one stream opens per view.

## Background reads

1. Open Home, Terminal, Settings, Vault, Browser and Loop runs. Hide all six tabs.
2. Confirm that periodic reads and elapsed time updates stop. Return to each tab and confirm that they resume.
3. Delay a project list response. Archive a project and confirm that its row disappears before the response.
4. Confirm that the dialog closes without a settings refresh. Restore the project and repeat the check.
