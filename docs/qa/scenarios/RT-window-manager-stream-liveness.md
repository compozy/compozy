---
id: RT-window-manager-stream-liveness
area: RT
title: Keep the live desktop stream alive without a reload
persona: Bruno
journey: J-operate-desktop-shell
expected: The window-manager WebSocket carries a heartbeat frame after every daemon ping and the shell treats silence past two heartbeats as a dead socket, reconnecting and refetching the snapshot by itself; returning to a hidden tab or regaining the network verifies the stream immediately instead of waiting for a timer; a daemon restart reconnects, re-registers the client, and refences without a page reload; a stale expected revision (409) rolls the gesture back, refreshes the snapshot, and reopens the surface for commands within a second instead of leaving every later command a silent no-op; a refused structural drop shows a short notice that clears on its own; a pointer release that lands after the layout moved carries a rebase proof and still applies when its source and target units are unchanged.
entry_points: web desktop shell; desktop app; window-manager WebSocket stream; sleep/wake; network toggle; compozy daemon restart; second browser client
qa_status: untested
bug_ids:
fix_status: fixed
retest_status: pass
fix_commits: a1baedd3a
evidence: /Users/pedronauck/dev/qa-labs/compozy-window-manager-hardening-20260901-200758-934379-lab/qa-artifacts/qa/test-cases/walk-window-manager-stream-results.json; /Users/pedronauck/dev/qa-labs/compozy-window-manager-hardening-20260901-200758-934379-lab/qa-artifacts/qa/screenshots/05-stall-watchdog-reconnected.png; /Users/pedronauck/dev/qa-labs/compozy-window-manager-hardening-20260901-200758-934379-lab/qa-artifacts/qa/screenshots/08-daemon-restart-reconnected.png; /Users/pedronauck/dev/qa-labs/compozy-window-manager-hardening-20260901-200758-934379-lab/qa-artifacts/qa/qa-audit-report.json; /Users/pedronauck/dev/qa-labs/compozy-window-manager-hardening-20260901-200758-934379-lab/qa-artifacts/qa/teardown.json
last_report: docs/qa/reports/2026-09-01-window-manager-hardening.md
overlaps: ET-web-desktop-shell-lifecycle; ET-window-manager-multi-client; RT-computers-revoke
---

story: As a person who leaves the desktop app open for days, I never have to reload it because the
live layout stopped updating or because every window command silently stopped working.

qa-impact: 2026-09-01 hardening pass — server `heartbeat` frames (30s, carry the latest revision),
client stall watchdog (75s), `online`/`visibilitychange` wake verification, jittered reconnect backoff,
409 conflicts self-heal (refresh + reopen, transient notice), refused commands surface a notice that
expires, and gesture commits carry `rebase` guards instead of cancelling on `stale-layout`. Walk:
observe heartbeat frames in the network inspector; block the daemon port for 90s and confirm the shell
reconnects on its own once unblocked; put the laptop to sleep for five minutes and confirm the layout is
live on wake; restart the daemon and confirm windows render without reload; from a second client
rearrange the desktop and immediately drop a window in the first client → the drop applies or rolls
back with a notice, and the next drag still works; from the CLI advance the revision twice during a
drag → the release still applies when the dragged unit is untouched.

qa-impact: 2026-09-01 walked B1–B7 on the final binary: heartbeat, 409 self-heal, heartbeat-driven refetch, online wake, stall watchdog, drop after a peer revision advance, daemon restart re-render. A reconnect fence at the same revision is now authoritative too (migration at load persists under the next revision).

qa-impact: 2026-11-13 #1655. A daemon restart re-registration now asks for the desktop the client was showing (`active_desktop_id`) and refocuses the window it had focused when both still exist; a refused desktop falls back to the default without an error. Walk: desktop 2 with W focused → restart the daemon → desktop 2, W focused, no history entry added.

For the next walk, delay a layout command response until its fallback snapshot request fails.
Release the successful command response. Confirm the error clears and a second layout command
works without a reload. Its matching event and prompt reply should need no extra snapshot read.

Delay the snapshot read from an older heartbeat and move a window from another client. Release
the two reads in either order. The newest arrangement must appear without another heartbeat.
Repeat after a daemon restart with a lower revision. Confirm the shell accepts the reset and
shows the move made while the reset snapshot was in flight.

Delay the heartbeat read again. Move a window locally and let the command response arrive
before its socket event. Release the older read or let it fail. The window must stay where
you moved it, the connection must stay live, and the next gesture must work immediately.
If the delayed read contains a still newer layout, confirm that layout appears instead.

QA impact 2026-12-24 (catalog streams): the document-wide event streams (sessions, worktrees, cases,
computers, account, profiles, provider usage) now carry a `: heartbeat` comment after each daemon
ping. The browser drops a stream that stayed silent for 75 s and reconnects from its last event.
Walk: observe the comment in the network inspector. Block the daemon port for 90 s, change a session
from the CLI, and unblock the port. The sidebar must show the change without a reload. Put the
computer to sleep for five minutes and confirm the same on wake. Open the page of an older daemon,
which sends no heartbeat, and confirm that its quiet streams stay open.

## Live connections

1. Connect two sessions with live cards and panels over HTTP/1.1. Confirm that each stream upgrades and an approval still completes.
2. Disconnect one bridged stream. Confirm that it resumes from its cursor without duplicate rows.
