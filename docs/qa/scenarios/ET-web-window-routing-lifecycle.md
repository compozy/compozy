---
id: ET-web-window-routing-lifecycle
area: ET
title: Operate window lifecycle with URL and semantic topology parity
persona: Bruno
journey: J-operate-desktop-shell
expected: Dock, palette, pointer, and keyboard activation open or focus one window instance; tab drag and reorder, split resize, Move to new tab, Move to desktop, and close preserve return anchors and successor focus; the focused window owns the URL with one history write per user cause; task/detail/search route intent survives reload and daemon restart, layout undo does not rewind it, and browser, CLI, native tool, and peer-browser changes converge by revision.
entry_points: web desktop dock and windows; browser history; compozy window; compozy__window_manager
qa_status: untested
bug_ids: BUG-20260830-terminal-retarget-duplicate-window; BUG-20260902-background-window-stream-starvation
fix_status: fixed
retest_status:
fix_commits: pending-remediation-batch
evidence: /Users/pedronauck/dev/qa-labs/compozy-integrated-terminal-review-r2-20260902-020216-937662-lab/qa-artifacts/qa/screenshots/theo-routing4-home-restored.png; docs/qa/reports/2026-09-01-integrated-terminal-review-r2.md
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-web-desktop-shell-lifecycle; ET-window-manager-public-parity; ET-window-manager-layout-gestures; ET-web-route-chrome-topbar
---

Open Tasks from the dock and navigate to a task detail. Race a palette activation with restoration of that deep link and verify one window, one route owner, and one history entry. Drag its tab to a new position, split it with another app and resize the split, use Move to new tab, close and Reopen closed tab, undo layout, reload, and restart the daemon; task route intent and focus must survive each supported transition.


2026-09-27 scope update: current coverage follows the surviving product surfaces; a fresh walk is required.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

qa-impact: 2026-11-13 window-tabs-split S10. Zoom, minimize and restore are retired; a window only opens or closes, and moves between tabs, splits and desktops. Expected and the walk rewritten to the tab/split transitions (tab drag, split resize, Move to new tab, Move to desktop, close and Reopen closed tab). Walk the paragraph above with the task-detail deep link; confirm one window, one route owner and one history entry after each transition. Reset for the current build.

qa-impact: 2026-11-13 #1655. Open-or-focus (dock, palette, Go menu) writes one entry even when the stream shows the new focus first. Walk: Tasks focused → dock Files with no Files window, Back once → Tasks; dock Files again (window open), Back once → Tasks; repeat from the palette and the Go menu. The keyboard follows a focus change you make: two windows in a split, caret in the left composer, focus-right chord, type → the text lands in the right window; chord back → the caret is in the left composer again; Back to an earlier window's entry → that window holds the keyboard. Kept behavior: after a project switch, Back opens the entry's page in the current project (the URL names no project).

### Browser history and delayed window replies (#2255)

Use Back twice to reach a missing page that keeps the desktop open. A remote focus change
and the previous load finishing must leave the second destination intact while it loads.
Once the missing page settles, use the CLI to focus a different window in this browser.
Its URL must replace the current entry once. Forward must still reach the next entry.

`routing-coordinator.test.ts` uses TanStack Router with in-memory history to go Back from
Settings through a loading Vault to `/vault/missing`. Focusing Vault while the missing
page loads must leave the URL intact. Once the page settles, focusing Terminal must
replace that entry exactly once. Forward must return to the original Vault entry and
focus Vault. A separate test covers a stale entry key because the router can cancel the
first navigation without reporting a resolution for it.

The live walk remains pending. Confirm the desktop stays open and the “Page not found”
toast appears in the browser. A slow navigation can show the shell skeleton. A root
loader error removes the desktop and exercises a different path.

From session A on the board, select B. Hold the reply and the event until B appears
in the same tab. Click that selected tab again, then release the reply and event.
Back must return to A in one step and Forward must reach B. Repeat with a switch
to a different tab while the reply is pending. The chosen tab must keep focus and
its URL. Both live walks are pending.

With the drawer closed, select the current session's card. Pause the navigation
request before it reaches the daemon and click the active tab again. Send the
request and hold the reply until the snapshot opens the drawer. Go Back once,
then release the reply. When navigation settles, the drawer must be closed.
Forward must reopen it on the same session. This live walk is pending.

In a project, open a drawer whose window route has only `drawer=open`. Place
the board between Vault and Settings in browser history and go Back to the board.
Hold the reply to Close after the daemon applies it. From a second client, use
the window manager to reopen the same drawer with `drawer=open` and the owning
`workspace` ID in the search. Let the first browser read that newer snapshot
directly, skipping the closed state. Release the older reply. The URL must show
both search values and the drawer must stay open. Forward must still reach Settings.
Back must return to the updated board, then to Vault. This live walk is pending.

In All projects, open Vault, launch a Terminal in a project, then open Settings. Go Back.
Once Terminal has focus, delay the focus reply and use the window manager to reopen the
same terminal by ID in the same window without specifying a project. When the terminal
reappears, release the focus reply. Let the Terminal catalog identify the project and
hold the daemon's reply to the binding request. Target this browser with each remote
focus command.

- Keep the terminal in the cached catalog. Wait for its bound view to appear while
  the first reply is held. Use a second client to restore the same Terminal to its
  unbound route. Wait for the newer snapshot in the first browser. Set up the browser
  to pause the next binding request before sending it, then release the older success
  reply. That reply must leave the Terminal URL unbound and preserve Forward to Settings.
  The cached catalog can immediately resolve the project again. With this new request
  paused, use Forward. Once the URL shows Settings, release the request. Focus and
  the URL must settle on the original Settings entry.
- Repeat and let the new automatic binding succeed before using Forward. This fresh
  command pushes the bound Terminal URL and removes Settings from Forward history.
  In another run, have the second client supply a different project binding instead
  of clearing it. The new project URL must replace the Terminal entry and preserve
  Forward to Settings. These live walks are pending. The coordinator suite drives
  the two requests directly and checks both orders with browser history in memory.
- In a development browser with React Strict Mode, keep the terminal in the cached catalog
  so the mount effect requests its project binding twice. Hold the first response. The
  browser must send only one binding command while that request is pending. Focus
  Settings remotely and release the reply. Settings must replace Terminal without
  another focus event. Forward must still reach the original Settings entry. Repeat
  without changing focus. Set up the browser to pause any new binding request before
  rejecting the first one. The rejection must preserve the Terminal entry and Forward
  to Settings. Use Forward before releasing any new request. The coordinator suite
  drives the repeated binding directly. Live walks remain pending.
- Focus Settings remotely, use Forward to reach the already focused Settings window, then
  focus Vault remotely. The URL must stay on Settings until the binding reply arrives,
  then show Vault without another focus event. Back must reach the same Terminal with
  its original project binding. Forward must return to Vault. Live walk pending.
- Repeat with Vault and Settings already open in the project and Settings focused there.
  While the All projects binding reply is pending, turn off All projects. Use
  `compozy window focus` with the project's ID and this browser's client ID to focus Vault.
  Its URL must appear immediately. Click the Settings tab, then release the binding reply.
  Delay the Settings reply until Settings has focus. The URL must stay on Vault until that
  reply arrives, then show Settings without another focus event. Back must reach Vault and
  Forward must return to Settings. Repeat with the binding reply delivered just before the
  Settings click. Both live walks are pending.
