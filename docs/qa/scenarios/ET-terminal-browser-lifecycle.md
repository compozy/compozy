---
id: ET-terminal-browser-lifecycle
area: ET
title: Use persistent terminals from the browser
persona: Marina
journey: J-operate-integrated-terminal
expected: Reload preserves terminal tabs and their processes. Window Close ends a verified idle shell without a warning. Active or unverified work needs confirmation. Cancel keeps all affected windows and processes. Stop keeps the exit screen. An exited or missing terminal closes directly. A stale idle revision keeps the window open. Saved history follows its normal retention policy. Under All projects the dock's Terminal item, with no Terminal window open, opens the Terminal launcher dialog instead of a window: New terminal rows for every project, each with its ready managed worktrees owned by the acting profile (read once from `/api/worktrees?all_workspaces=true`) folded under it on the branched tree connector until the fold control, → / ←, or a search matching one of them unfolds it, plus User (the remembered project preselected, so Enter opens it) and a Running group read from `/api/terminals?all_workspaces=true` with project badges, kept live by the selection-bound aggregate stream; exited terminals are not listed. Opening a row lands in a Terminal window bound to that terminal's scope (a worktree row starts the shell in that worktree's checkout, bound to its project), and an unbound Terminal window (dock menu placement, restored layout) shows the same launcher in place and binds itself on open; a bound window keeps its binding across terminal switches. A transcript terminal row's Open terminal action opens its window bound to the session's project: a live terminal attaches, and an exited or reaped one shows "This terminal isn't here". An unbound window asked for a terminal the aggregate does not list (a restored layout, a link without its project) shows the same state, with Open a new terminal revealing the launcher in place (no action in an all-profiles read). A Terminal window can always be closed: an unbound one whose terminal never resolved closes view-only without a toast, except while its launcher is still creating a terminal. The dock live mark and bell terminal rows follow the same breadth.
entry_points: Web dock Terminal app; /terminal; /terminal/{terminal_id}
qa_status: untested
bug_ids: BUG-20260906-hidden-terminal-pane-minimum-vote
fix_status: none
retest_status: untested
fix_commits:
evidence: .compozy/tasks/sessions-stability/memory/terminal-retention-ci.md; /Users/pedronauck/dev/qa-labs/compozy-integrated-terminal-review-r2-20260902-020216-937662-lab/qa-artifacts/qa/screenshots/bruno-two-terminals-after-reload.png; /Users/pedronauck/dev/qa-labs/compozy-terminal-shared-control-20260904-204013-041114-lab/qa-artifacts/window-canary-after-reload.png; docs/qa/reports/2026-09-04-terminal-shared-control.md
last_report: docs/qa/reports/2026-09-04-terminal-shared-control.md
overlaps:
---

## Hide and reopen a terminal

1. Run `cat` in a Terminal window. Record its ID and enter a line of text.
2. Select **Hide terminal** (−). Expect the window to disappear without a close dialog.
3. Check `compozy terminal list`. The same terminal must still run `cat`.
4. Press ⌘⇧T on macOS or Ctrl+Shift+T on Windows and Linux. Check the ID, output and response to a second line.
5. Repeat with an idle shell. Check that the shell keeps its working directory.
6. Select **Close window** (×) during `cat`. Expect confirmation. Cancel and check that the command continues.
7. Hide the window again. Select the running terminal from the launcher, then use **Reopen closed tab**.
8. Verify that both windows show the same terminal ID. Hide one and check that the other still accepts input.

## Recover a missing terminal

1. Start with an empty desktop under **All projects**. Restore an unbound window with a missing terminal ID.
2. Select **Open a new terminal**. The launcher must omit **Hide terminal**, including during creation.
3. Create a terminal. Check that **Hide terminal** appears only when the window shows the new terminal.
4. Hide the window. Check that the desktop has no tabs.
5. Open another app from the dock. Right-click its desktop tab and select **Reopen closed tab**.
6. Check that the original window ID and the new terminal ID return.

## Continue after a restart

1. Run a command that prints recognizable lines. Restart CompozyOS and reload the browser.
2. Expect the same window with the saved lines as text, no cursor, "Ended by a restart", the time and **Run again**.
   Confirm that the browser sends no attach ticket for this terminal.
3. Select **Run again**. Expect "Starting again…", then the new output in the same window. The earlier output stays
   above the divider "Started again at …" until the new run ends. `compozy terminal list` shows the same ID with run 2.
4. Open the ended window in two clients and select **Run again** in both at the same time. Expect one new process, and
   both clients on the new run.
5. Fill the project to its terminal limit. Select **Run again**. Expect the limit dialog. Close one terminal there and retry.
6. Repeat step 1 with a long output, with saved output turned off, after a crash, with a command that contains a
   secret, and with an idle shell. Expect the clipped note, the two explanations without output, no **Run again** for
   the secret, and **New shell here** for the shell. With saved output turned off, select **Open Terminal settings**.
   Expect **Settings → Terminal** with **Save output when a restart ends a terminal** turned off. Turn it on, save and
   repeat step 1. Expect the saved lines.
7. Close the window with **Close**, with the tab ×, and with the keyboard. Expect no confirmation. Expect the record to
   be absent from `compozy terminal list` and from the session list.
8. Run the steps against a daemon of an earlier release on a linked computer. Expect the earlier behavior and no error.
9. Repeat steps 1 to 3 in light and dark, at 390 px, with reduced motion, and in Brazilian Portuguese.

## A marked command starts again

1. Ask an agent to start a dev server with `restartable` and `ready.port`. Expect **Starts again after a restart** in
   the head of its terminal. At 390 px the head omits it.
2. Restart CompozyOS. Expect the same window and ID, the earlier output, the divider "Started again after the restart,
   …" and the server on the same port. Expect no agent turn.
3. Repeat with each cause and compare the bar: another process on the port, a server that listens late, a server that
   fails three times, a process from before the restart that may still run, and permissions that now need approval.
   Expect the port and the process name, "Running, not confirmed ready" without actions, the exit code with "CompozyOS
   tried 3 times.", and "Needs your approval". **Run again** is available in each ended case.
4. Turn off **Settings → Terminal → Start commands again after a restart**. Save, reload and restart. Expect "Ended by a
   restart" with **Run again** and no new process. Turn it on again.
5. Run `compozy daemon stop`, then start CompozyOS. Expect "Ended by a restart" and no new process.
6. Repeat steps 1 to 3 in light and dark, at 390 px, and in Brazilian Portuguese. No raw reason code may appear.

## Close only the observed idle prompt (PR #2394)

1. Keep a second viewer attached. Leave Bash, Zsh, or Fish idle after navigation, a focus change, or Ctrl+L.
2. Close the window. Expect no prompt and the same exit in both viewers.
3. Submit two commands together. Make the second one wait for input.
4. Try Close between commands. The first prompt must not authorize closing the second command.
5. In a mixed tab, start a command or resize an idle member before confirmation.
6. Check for a conflict. No client may retry without the idle revision.
7. Interrupt the activity read with a timeout or 503. Expect a warning for unverified work.
8. Restore the connection. Confirm that live activity updates resume without reloading the window.
9. Refuse the read with 401 or 403. Expect no termination request.
10. Check the header after switching tabs. The current command can appear while busy. The idle shell has no busy mark.
11. Run `cat`. Send two lines, press Ctrl+D, and close at the next prompt without confirmation.
12. Repeat with a multiline `if` command and with `read answer`. Answer the prompt before closing.
13. After several 503 responses, allow one activity read. The next transient failure must retry after five seconds.

The live command indicator supersedes the October 30 expectation about a running command. Preserve the exit-state checks below.

QA impact 2026-12-01: re-walk same-origin terminal attachment and cross-origin rejection after
native TCP admission changed. Integration also needs an authenticated native write attachment without
browser metadata, including the Android emulator alias when an emulator is available. The alias must
reach the loopback listener without exposing the API on a non-loopback bind.

QA impact 2026-09-04: the Terminal app removed controller badges/actions and now accepts input as soon
as its interactive stream connects. Reset for a focused window lifecycle and shared-input re-walk.

qa-impact: 2026-09-01 deep-review round 2 changed terminal route retargeting, reconnect settlement,
window close handling, and browser recovery ownership. Reset for a focused public-surface re-walk.

2026-09-01 re-walk: passed. Bruno opened two browser terminals, executed a real shell command,
reloaded with both tabs intact, closed the window without ending either process, reopened the newest
running terminal from the dock, and closed an already-ended terminal without an error notification.
Independent `compozy terminal get|list` reads matched the rendered state throughout.

Flagged by integrated-terminal task 06; reset 2026-08-31 by the window-native
UX rework (internal tab strip removed; id-less route resolves itself; close is
idempotent). The prior pass predates that surface.

Walk:

1. Click the Terminal dock item in a project with no terminals; a working terminal opens with no launcher or empty-state click in between.
2. Use the head's New terminal; a second terminal opens as a new tab on the desktop tab bar; switch between both tabs and reload the browser.
3. Close a fresh Bash, Zsh, or Fish prompt. Expect no confirmation. Repeat after an empty Enter, arrow keys, and Ctrl+L.
   Change directories and check the live working directory in the activity response. Prompt markers must stay out of the journal.
4. Run `cat`. Close the window and cancel. Check the same process through CLI and reload. Confirm Close on a second attempt.
   Verify the process exits and the window disappears. Inspect the retained journal and recordings.
   Repeat with a background child, a shell builtin that waits for input, a pending input request, and a recording.
   Disable shell integration. Verify Close requests confirmation when it cannot verify the prompt.
5. Stop a running terminal from its header. Verify the exit screen stays visible. Close the window without a warning.
   Repeat with a background process that the daemon must stop and with the cleanup failure fixture.
   Verify that the Web client accepts each exit and keeps the terminal readable after a catalog refresh.
   Confirm that the wait result retains the matching cleanup flag. Repeat with a daemon that omits both flags.
   Confirm each create and close sends one request. Check for `include_cleanup=true` on both catalog streams.
   Connect the previous Web client to the current daemon. Repeat wait, close and catalog refresh with a cleanup failure.
   Check that the previous client accepts each result without either cleanup flag.
6. Split an idle terminal, a busy terminal, and another app into one tab. Close the tab.
   Check the total count and the single busy row. Verify the reason and the Cancel focus in English and Brazilian Portuguese.
   Start recording the idle terminal before confirming. Confirm and verify both terminals remain open.
   Stop recording and retry. Check that other tabs remain intact.
   Race a new command against a conditional close. Expect HTTP 409 and `terminal_activity_changed`. Verify no unconditional retry.
7. Exercise the keyboard/window menu and close-other/right gestures. Pinned tabs remain protected by their existing scope rules.
8. Lose the connection while closing; verify visible failure feedback, a retained window, and a successful fresh retry after reconnect.
9. Confirm the route, title, dock badge, and another attached viewer remain truthful throughout.
   Under All projects, create and attach in a project and in User, run a command, then open a
   second tab from each bound window. Run `cat` in one tab. Cancel and confirm group close without switching desktops.
   verify the target processes through the public terminal API. A bound window referencing a
   missing terminal closes without an error or confirmation. Repeat the User desktop canary.
10. Hold a terminal creation response, switch workspace or profile, and release it. The original
    owner's catalog retains the terminal; the destination desktop is not retargeted. Returning to
    the original scope must not revive the obsolete navigation. Its initiating tab offers
    **Open terminal**; activating it shows the process already created without adding another
    terminal. A creation without a scope change still opens its terminal normally.

QA impact 2026-09-10: issue #594 intentionally replaces the old operator view-only close behavior. Historical passes below describe the previous contract; this round is tracked in `docs/qa/reports/2026-09-10-issue-594-terminal-close.md`.

2026-09-04 targeted re-walk: passed. The Terminal app opened a second terminal, switched between OS
window tabs, survived minimize and reload with both instances restored, and closed one window without
ending the original terminal. A new browser session reattached to the running terminal with shared input.

QA re-walk 2026-09-10: PASS for the changed close contract. Production-bundle E2Es cover running cancel/confirm, grouped reload/history, disconnect feedback, Stop, and exited close. Manual isolated-browser checks cover keyboard/window-menu close, mixed-app groups, close-other/right targeting, shared viewers, and unchanged native view-only close. Scope and evidence: `docs/qa/reports/2026-09-10-issue-594-terminal-close.md`. Unchanged steps retain their earlier evidence.

Post-merge creation-scope verification is recorded in
`docs/qa/reports/2026-09-10-merged-pr-ci-review-remediation.md`; earlier browser evidence
does not independently prove the newly added pending-response step.

All-projects AW4 (2026-10-21): reset to untested. Walk with terminals in two projects and User under All projects: list with badges; open one in place (chrome badge, no project switch); New terminal in another project; close a terminal and see the list update live; switch profile and see the list re-read. PR screenshots: aggregate terminal list; New terminal project picker.


Issue #1034 bound-window walk (2026-10-29): run an isolated PTY that prints a
recognizable line and exits. Reopen its bound window while retention is active.
The retained output and exit outcome must remain readable, with zero attach-ticket
requests. A terminal that exits after a running catalog observation still uses
the protocol's existing 409 race handling. Verify a running terminal still
attaches normally. This does not change the launcher or aggregate catalog.
See the [gone-resource report](../reports/2026-10-29-gone-resource-requests.md).

Targeted re-walk 2026-10-29: PASS for the #1034 request-lifecycle steps above.
The broader historical scenario is not re-certified by this bounded walk.

Issue #1034 review regression: catalog exit may arrive before final stream frames.
Keep the existing attachment until its own exit; final bytes must remain visible.
Reconnect on a streamed exited pane must not fetch an unused retained snapshot.
The delayed-real-frame browser canary and canonical window suite cover this path.

2026-10-29 qa-impact (#1025): the All projects list window became the Terminal launcher. Walk:
with running terminals in a project and User plus one exited terminal, click the dock Terminal item
with no Terminal window open; confirm a dialog (not a window) opens with the remembered project
preselected, the Running group lists only the running terminals with badges, and the exited one is
absent. Type part of a project name and press Enter; confirm a bound window opens on a new
terminal. Reopen the launcher, arrow to a Running row, press Enter; confirm it re-attaches without
creating a terminal. Use the dock menu's Open in new window; confirm the window shows the launcher
in place. Choose a project whose folder was removed; confirm the toast names the missing folder
(typed `invalid_cwd`) instead of "Internal Server Error". Project desktops keep the direct open.
Isolated-lab evidence for this walk is linked from the PR.

2026-10-30 qa-impact (#1026): the launcher lists each project's ready managed worktrees and opens
a terminal in one. Walk: in a git project with one ready worktree of the acting profile, one pending
or removed worktree, and one owned by another profile, open the launcher under All projects;
confirm only the ready same-profile worktree appears under its project, select it, and confirm the
new terminal's `pwd` and `compozy terminal get` cwd are the worktree path while the window binds to
the project. Then `compozy terminal open --worktree <id> --detach -o json` and native
`compozy__terminal_open {"worktree": "<id>"}` start in the same checkout; the same id against another
workspace fails with typed `worktree_not_found`, the pending one with `worktree_not_ready`. While
the worktree terminal runs, `compozy worktree remove` refuses with `worktree_operation_in_progress`;
after the terminal exits the removal succeeds.

2026-11-12 qa-impact (#1598): the launcher folds each project's worktrees under it. Walk: under All
projects, with one project holding three ready worktrees of the acting profile and another holding
one, open the launcher; confirm both projects show folded (no worktree rows), the remembered project
is selected, and Enter on a project row still opens a terminal at the project root. Click a
project's fold control; confirm its worktrees hang from the same branched connector the session list
uses for child sessions and a click on the control opens no terminal. With the search empty, select a
project and press →, ↓ onto a worktree, then ← twice; confirm → unfolds, the first ← returns the
selection to the project, and the second folds it. Type part of one worktree's name; confirm only the
projects holding a match show, unfolded to the matching worktrees, with a project that does not match
itself dimmed as context and the matching worktree selected so Enter opens that checkout; combine a
worktree word with its project's name and confirm the worktree still matches; clearing the search
folds them again. Open a terminal from an unfolded worktree row and confirm it starts in that checkout.

2026-10-30 qa-impact (#1071): an open terminal's title carries no live-state mark. Walk: open a
terminal from the dock (and one from `compozy terminal open --detach` so a non-UI origin is
covered); in light and dark themes confirm the window head shows the Terminal app glyph and the
terminal's title with no spinner or running mark while the shell idles at its prompt and while a
command runs, and the deck tab shows only its glyph and title. Then end three terminals: `exit 0`
shows the done check, `exit 1` the neutral idle mark, and Stop (signal) the stopped mark in the
head. Session windows in the same deck keep their state glyphs.

QA impact 2026-11-02 (responsiveness audit): catalog reconciliation now releases local pane state
for terminals removed from the current workspace/profile catalog. Panes still present keep their
connection state; late events cannot recreate a removed pane, and foreign-scope reconciliation is
ignored. Emulator ownership and the existing close/reload contract remain unchanged.

Focused evidence: [terminal performance audit](../reports/2026-11-01-performance/terminal-terminal.md).
The root-Turborepo run passed `terminal-window-app.test.tsx` (44 tests) and
`terminal-store.test.ts` (6 tests). The new canonical cases are
`Should release removed pane state while preserving a live connection in the same scope` and
`Should ignore a catalog from an old scope`. The isolated store measurement retained one live pane
after 1,000 catalog rotations instead of keeping all 1,000; this is not a browser heap measurement.

Existing current-head CI targets, identified here but not executed by this note:

- `web/e2e/__tests__/terminal.spec.ts`: `E2E-002: browser restores terminal tabs and confirms group termination`
  exercises tab switching, reload, a still-writable process, canceled close and confirmed group close.
- The same file: `E2E-020: terminal window close preserves Stop and retries after disconnect`
  exercises failure recovery, reload, Stop and closing the exited window.
- `web/e2e/__tests__/terminal-agent.spec.ts`: `E2E-020: profile switches isolate terminals and aggregate journal owners`
  covers the adjacent profile-isolation journey; it is not a substitute for the new catalog-state test.

No new browser verdict is recorded. The existing `untested` status and historical receipts above
are preserved; root owns the fresh isolated-browser/CI receipt and any broader launcher re-walk.

qa-impact: 2026-11-13 window-tabs-split S10. Window groups and per-pane tab decks are retired; a tab holds one window or a split. Expected and steps 2 and 6 rewritten: New terminal opens a new desktop tab, and the grouped close is now Close tab on a tab whose split holds two terminals and an unrelated app. Walk steps 2 and 6 (also Close other tabs with a running terminal in another tab). The deck wording inside the dated notes above is history. Status already untested.

2026-11-14 qa-impact (#1712): opening a terminal from a session transcript under All projects. Walk:
on the All projects desktop, open a session whose transcript has a terminal tool row for a terminal
that has since exited and been reaped (a run before a daemon restart works). Click the row's
**Open terminal** (↗) action; confirm the window opens bound to the session's project (chrome badge)
and shows "This terminal isn't here" rather than the launcher, then close it with the tab ×; confirm
it closes at once, with no "Could not close terminal" toast and no terminal created. Open the same
row again and choose **Open a new terminal**; confirm a new terminal starts in that project in the
same window. Then run a fresh `compozy__terminal_open` in a session, open its row under All projects,
and confirm the window attaches to the live terminal bound to that project; closing it confirms
termination as in step 3. Separately, check the unbound path: under All projects, open
`/terminal/<reaped id>` with no `workspace` binding (a restored layout or a hand-edited route);
confirm "This terminal isn't here", that **Open a new terminal** reveals the launcher in place, and
that the window closes with the tab × without a toast. Pick a project in that launcher and close the
window while the terminal is still being created; confirm the close waits ("The terminal is still
opening") instead of leaving a terminal without its window. Under All profiles the same state offers
no **Open a new terminal**. Status stays untested; the PR waived local UI evidence under the
shared-machine no-local-runs rule.

2026-11-29 qa-impact (#1606): a single project offers the same start places as the Files root
picker. Walk: open one project that has a ready managed worktree owned by the acting profile, close
every Terminal window, and click the Terminal dock item; confirm the Terminal launcher opens with
only that project (preselected, so Enter opens it at the root) and its worktrees folded under it,
with no other project, no User row, and only that project's running terminals. Unfold the project,
choose the worktree, and run `pwd`; confirm it prints the worktree checkout path. In that terminal
window, click **New terminal**; confirm a menu lists **Project root** and each ready worktree, and
that choosing the worktree opens the next tab with a shell whose `pwd` is the worktree path, and that its head shows a worktree chip with the worktree name (a root terminal shows none). Choose
**Project root**; confirm `pwd` is the project root. Then open a project with no ready worktree (or
only a pending one, or one owned by another profile); confirm the dock Terminal item opens a
terminal directly and **New terminal** opens the next tab at once, with no launcher or menu. Status
stays untested.

2026-12-23 qa-impact (terminal UX): this note supersedes the dock and launcher order in the dated notes above. The
dock item is marked only while a Terminal window is open. The launcher lists terminals that wait for an answer first
and selects the first one. The new terminals follow. Running terminals are below them, grouped by session. Idle terminals are folded under one row. A
terminal opens beside its session when that session is on screen. The owning walk is
[ET-session-terminals-beside-chat](ET-session-terminals-beside-chat.md), sections Dock and Idle shells. In the #1025 and #1606
walks, open the idle fold before you look for an idle terminal. Status stays untested.
