---
id: RT-web-attention-bell-jump
area: RT
title: Open the correct session from the attention bell
persona: Cora
journey: J-respond-to-agent-attention
expected: The bell separates Needs you from Finished, counts unread rows after grouping automation failures across all workspaces and source profiles (sessions, Loop requests/quarantined nodes, automation failures, and retired `task.run.pre_claim` safety notices which Clear all skips until individually dismissed), preserves honest quiet or disconnected states, and activation opens the named Loop/automation or focuses the named session after any required workspace switch.
entry_points: web OS shell attention bell; Loop request / quarantined node row; session needs-you or finished row; retired hook safety notice row
qa_status: untested
bug_ids: BUG-20260729-session-window-cross-tab-focus
fix_status: fixed
retest_status: pass
fix_commits:
evidence: docs/qa/reports/2026-08-16-herdr-parity.md; /Users/pedronauck/dev/qa-labs/compozy-northstar-pay-20260816-141901-835450-lab/qa-artifacts/qa/screenshots/herdr-cross-workspace-needs-you-fixed.png; /Users/pedronauck/dev/qa-labs/compozy-northstar-pay-20260816-141901-835450-lab/qa-artifacts/qa/screenshots/herdr-attention-all-quiet-cleared.png; .compozy/tasks/herdr-parity/evidence/visual/task_03; docs/qa/reports/2026-11-18-attention-pr1820.md
last_report: docs/qa/reports/2026-11-18-attention-pr1820.md
overlaps: RT-session-attention-catalog; ET-web-session-cross-workspace-confirm
---

Walk populated, quiet, stale, muted, 100-plus-row, same-workspace, and foreign-workspace states. Keep
one pending task approval beside the new session rows and prove its row, count, and task landing did
not regress.

Close the UI before a scheduled job in a project and an event trigger in User fail. Reopen the
shell in a different profile and confirm both failures appear under Needs you with names and
scopes. Repeat in All profiles. Select each row and confirm it opens the corresponding automation. Mark one read, reload,
and verify only the other is unread. Clear all and verify both failures remain in run history.
With all catalog clients closed, send an operator notice from a User session. Reopen the shell and
verify its bell row opens the sender session and can be marked read independently of a run failure.

Confirm a stale or already-resolved row still lands honestly. Each row offers Mark as read; Clear all acknowledges the frozen full population, including rows beyond the display cap. Finished arrivals can also be acknowledged without opening the session.

QA impact 2026-08-16: Task 03 added the web bell and shared cross-workspace jump. Flag only; Task 08
owns the real-user walk and evidence.

QA 2026-08-16 Herdr parity: The isolated browser journey, focused attention Playwright lane, and full Web E2E exercised cross-workspace landing, permission resolution, counts, channel suppression, task canary, catalog scope/order, finished presence clearing, and honest quiet/stale states. The lab browser exposed its real notification capability; deterministic granted and denied branches ran in the canonical browser suite.


2026-09-10 issue 606: verify individual acknowledgement, Clear all, reload/reconnect persistence,
profile receipt isolation, cross-workspace landing, failed writes, and events arriving after the
snapshot. Source sessions/tasks/Loops/terminal requests must remain unchanged and reachable.
The canonical attention browser suite adds durable acknowledgement and clear/title reconciliation.
Local rendered QA is deferred by explicit user instruction; CI owns the new browser evidence.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

Dependency-release CI follow-up: the disconnected-bell E2E must interrupt
`/api/notifications/attention`, the bell's notification ledger, and observe that
request failing before checking the warning. Interrupting the session catalog stream
does not disconnect the ledger and can only pass accidentally during initial loading.
The canonical `web/e2e/__tests__/attention.spec.ts` assertion and timeout remain intact.

QA impact 2026-11-08 (#1388): a session row in the bell names an automation run by its job (for example
`issue-triage`), and an always-on agent's untitled main by its agent. Before, it read "New session" when the
job and its agent shared a name. `GET /api/notifications/attention` session items now also carry the additive
optional fields `session_type` and `instance_id`. Owners: `TestAttentionNotificationReceipts` (daemon payload)
and `use-os-attention.test.tsx` (bell title). Not walked.

QA 2026-11-18, PR #1820: targeted real-daemon CLI and Chromium journeys passed. Confirmed a failed User job in the bell, job-detail navigation, acknowledgement across refresh with retained run history, and the existing cross-project session-navigation and disconnected-source canaries. Coverage, fixture-provider use and limits are recorded in docs/qa/reports/2026-11-18-attention-pr1820.md.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): Task-approval bell rows were removed; Needs you now surfaces Loop requests, quarantined Loop nodes, session/automation attention, and retired `task.run.pre_claim` safety notices (skipped by Clear all until individually dismissed). Reset to `untested`.

Check a long request title and workspace in a narrow bell. Read the reason and expiry, tab through the actions and verify the focus outline stays inside the scroll area. Check the same delivery in the toast stack.

Switch an open bell between English and Brazilian Portuguese. Check finished sessions, returns from Later, failed runs, and layout and hook notices.
Keep agent questions and user text unchanged. Confirm the session state uses its translated label.
Inspect a month-old row. Its compact age has an absolute timestamp on hover.
Confirm that loading and empty states omit Clear all.

## Repeated automation failures

1. Create 101 distinct notifications. Include an older Loop request.
2. Fail one automation 105 times in one project. Fail it once in another project.
3. Open the bell. Verify one row per project, the latest run, and the unread failure count.
4. Select Older. Verify the Loop request remains accessible. Select Newer.
5. Trigger another failure after the bell read. Dismiss the original group before the next refresh.
6. Verify that the new failure and the other project remain unread.
7. Verify that all runs remain available in the automation history.

## Devices to confirm

1. Start the setup of a second approval device. Open the bell on the computer that runs the agents.
2. Check the device name and the code above the other rows. Check that the bell badge counts the device.
3. Select **Codes match**. Check that the card leaves the bell and that the other rows stay unchanged.
4. On a MacBook that approves for a second computer, start the setup of a new device for that computer.
5. Open the bell on the MacBook. Check that the card names the second computer. Confirm with the system check.
