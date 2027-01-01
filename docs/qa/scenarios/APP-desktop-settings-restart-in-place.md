---
id: APP-desktop-settings-restart-in-place
area: APP
title: Restarting CompozyOS from Settings keeps the desktop window open
persona: Dora
journey: J-desktop-attach-daily
expected: With the desktop app open, saving a restart-required setting and choosing Restart CompozyOS keeps the product window open on the same route. The settings notice stays on "Restarting…" while the daemon is down, the window reconnects to the replacement daemon (new pid and start time) and shows "Restarted". This holds whether the app owns the runtime or attached to one started from the CLI, and for restarts that take longer than the shell's ~6 s health threshold. A runtime that never returns hands off to the boot window, which resolves the runtime again and offers Retry on failure; the app never exits silently.
entry_points: Settings → General → Privacy → "Hide passwords and keys in logs" → Save → Restart CompozyOS; `compozy daemon stop` against the attached home for the lost-runtime branch
qa_status: pass
bug_ids: GH-1336
fix_status: fixed
retest_status: pass
fix_commits:
evidence: PR for #1336 (window screenshots, timelines, and the baseline quit log)
last_report:
overlaps: APP-attach-running-daemon; APP-start-installed-daemon; APP-runtime-update-app-owned; APP-quit-contract
---

QA impact 2026-11-07 (#1336): the shell's runtime health monitor closed the product window after
three failed identity probes (~6 s) while the boot window had already been destroyed, so a restart
that outlasted the threshold left zero windows and `window-all-closed` quit the app cleanly. The
monitor now keeps the product window through the outage, reloads its route when the runtime
answers again, and only after a 45 s reconnect window reopens the boot window before closing the
product and running bootstrap again.

Walk, in an isolated home (never the operator's default home or port):

1. Launch the desktop app (dev build with `COMPOZY_DESKTOP_BUNDLE_ROOT`, or packaged), complete
   onboarding, open Settings → General, toggle "Hide passwords and keys in logs" and save.
2. Choose Restart CompozyOS, then **Restart now** in the dialog. To exercise the slow branch, hold the lab's `compozy daemon relaunch`
   helper with `SIGSTOP` for 15 s, then `SIGCONT`. Never signal a process outside the lab home.
3. Expect one product window on `/settings/general` throughout, "Restarting…" while
   `/api/status/identity` is unreachable, `runtime unreachable; awaiting reconnect` and
   `runtime reconnected; reloading product window` in `logs/desktop.log`, then "Restarted" with a
   new daemon pid.
4. Repeat with the daemon started from the CLI before the app opens (`app.json` shows
   `owned: false`).
5. Lost runtime: `compozy daemon stop` with the app open. After ~50 s the boot window appears,
   bootstrap starts the runtime again, and the product window returns.

A session started from a daemon that a restart helper launched inherits
`COMPOZY_INTERNAL_RESTART_OPERATION_ID`; unset it before starting a lab daemon from such a shell,
or the lab daemon exits with `restart operation not found`.

## Issue 1614 requirement 7: liveness-based wait and soft reconnect

QA impact 2026-11-12 (#1614): this section replaces the 45 s cutoff and the reload described
above. Validation for this change is CI-only; the walk has not been run.

- The 45 s reconnect window no longer abandons a runtime by itself. After it, the shell keeps
  the product window for as long as a runtime process is alive: the pid it was connected to, the
  pid recorded in `daemon.lock`, or the owner recorded in `update.lock` (the restart or update in
  progress). It hands off to the boot window only when none is alive, or after 10 minutes.
- On reconnect the shell keeps the loaded page when the answering runtime has the same version,
  the page is loaded, and the runtime reports `daemon.readiness`; the page then refreshes its own
  data. `logs/desktop.log` reads `runtime reconnected; product window refreshes its data`.
  Otherwise the window reloads and the log reads `runtime reconnected; reloading product window`:
  a runtime update that changed the version, a page that failed to load during the outage, or a
  runtime without lifecycle phases.

Walk:

1. Step 2 of the walk above with the slow branch held for 90 s (past the 45 s window). Expect
   one product window throughout, no boot window, and the soft-reconnect log line. Text typed in
   an open composer before the restart is still there after it.
2. While the replacement daemon is in its serving phase, expect the desktop notice "Resuming
   interrupted sessions" (or the current step); it clears when the daemon is ready.
3. Lost runtime: `compozy daemon stop` with the app open. With no runtime process left, the boot
   window appears after about 50 s, as before.
4. Runtime update that changes the version: expect the reload log line and the new web bundle.

QA impact 2026-12-24 (a window always shows the product or an action, walk pending):

1. With the app open, run `compozy daemon stop`, then select View > Reload before the boot window
   appears. The window shows an error page. Run `compozy daemon start`. The product must return in the
   same window without another action.
2. Update only the runtime to another version, so the window reloads once. Restart the daemon again on
   that version. The page must stay, with its drafts, and `logs/desktop.log` must read `runtime
   reconnected; product window refreshes its data`.
3. End the page process four times in one minute. The app must open a new window three times. Then a
   dialog must offer **Reopen window**, **Open logs** and **Quit CompozyOS**. **Open logs** opens the
   folder and asks again. **Reopen window** opens the same page. After a daemon restart the page must
   reload at most once.
4. Stop the page process with `SIGSTOP`, click in the window and wait. A dialog must offer **Wait** and
   **Reload**. Send `SIGCONT`. The dialog must close by itself, and the text in the composer must stay.
5. Repeat the dialogs in Portuguese.

`shell.spec.ts`, `runtime-health-monitor.test.ts`, `shell-routes.test.ts` and
`crash-recovery-policy.test.ts` own the automated checks. The real sheets need a packaged app.

## Idle sleep

- Select a non-default profile. Run `compozy config set --scope user daemon.keep_awake working` with the daemon stopped.
- Check that the home config contains the new preference and that the profile config stays unchanged.
- Set **Keep computer awake** to **While agents work** in **General → Advanced**. Restart the daemon.
- Start two agent turns. Check `compozy daemon status -o json` for `keep_awake_active: true`.
- Stop one turn. Verify that the assertion remains active. End the other. Verify release after 15 seconds.
- Repeat with **Allow sleep**, then **While the daemon runs**. Check inactive and active status respectively.
- On Linux without inhibitor permission, verify that the daemon stays available and reports no active assertion.
