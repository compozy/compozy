---
id: RT-session-mark-seen
area: RT
title: Mark a session's Needs you as seen and see it come back on the next occurrence
persona: Théo
journey: J-15
expected: Each mark clears one occurrence. Blockers require explicit acknowledgement. Pending requests stay answerable. New occurrences restore Needs you without a creator wake on acknowledgement.
entry_points: Web row, card and header, CLI session mark-seen, HTTP and UDS POST /api/workspaces/{workspace_id}/sessions/{session_id}/mark-seen and POST /api/sessions/mark-seen, native session_mark_seen and session_mark_seen_batch
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-session-attention-catalog; RT-session-later; ET-web-sessions-board-card-actions-group-sort
---

Show **Mark seen** when `attention_dismissible` or `attention_acknowledgeable` is true.
An acknowledged blocker keeps `attention_acknowledged` true while it remains pending.

## Dismissible sources

1. Stop a session so it fails (kill its agent process) and confirm it reads Failed in Needs you,
   counts in the Needs you facet, and sits in the Kanban Needs you column.
2. From the row `…` menu choose "Mark seen". The row reads Stopped, leaves Needs you and the
   column, and the Needs you count drops. Reload the web app and restart the daemon: it stays seen.
3. Resume the session and fail it again: Failed and Needs you return.
4. Repeat from the Kanban card menu and the session header button with a child session whose turn
   ended without a pull request ("Stopped before delivering") and with a session back from Later.
   For the child, confirm the reason in the row, card and header tooltips. If the daemon reports
   both an early stop and a Later return, the tooltips explain both. The next early stop or the
   next return from Later raises Needs you again.
5. End a turn of a live session with a provider error while nobody views it. The row and card read
   **Turn failed**. Mark the session as seen and verify that it reads Idle. Repeat, but open the session
   instead. Verify the same result.
6. Repeat the child's turn while its creator has a session monitor that watches for settlement.
   The unseen turn reads Done and the row, card and header offer no **Mark seen** action.

7. Repeat step 2 on a project with many sessions, where the list takes seconds to read. The verb, the
   mark and the Needs you row leave as soon as the daemon answers, in the list, the Kanban and the
   header. They do not come back while the list reads again.
8. Open the menu of a parent when no session below it needs you. It has no **Mark all seen** verb.
   Let one child need you. The verb appears, and it leaves after you use it. Repeat with the header
   of a Swarm.

## Failed delegations with healthy children

1. Let a delegation fail while the child session stays idle. Check the failure mark on the collapsed parent row.
2. Use **Mark seen** in the subagent roster. Check that the mark clears and the transcript still shows the failure.
3. Repeat with a stopped child that has no runtime failure. Call the single HTTP or UDS route with the child ID.
4. Repeat with a nested subagent. Mark the root and its family. Confirm that the nested alert clears.
5. Preview an explicit batch of child IDs. Check that the preview counts the alert and leaves it visible.
6. Apply the batch. Check one mark per unseen failure. Repeat and check that the marked count is zero.

## Pending requests and blockers

1. Leave two permission requests pending. Check the badge, decision dock, bell and phone.
2. Call the single route without a body. Expect HTTP 409 and `attention_requires_action`.
3. Repeat with `{"acknowledge_blockers":true}`. Check that Needs you clears and both requests remain answerable.
4. Answer one request. Check that the other remains open without a badge or reminder.
5. Restart the daemon. Create another request. Verify that Needs you returns.
6. Repeat with a blocking clarification, credential request, provider sign-in failure and provider authentication recovery.
7. Repeat with an unverified stop. Verify that archive, delete, resume and worktree removal remain unavailable.
8. Keep the process alive for two background checks. Verify that the acknowledged stop stays quiet.
9. Request another stop that fails verification. Verify that Needs you returns. End the process and wait for automatic settlement.
10. Acknowledge an unavailable supervision source. Repeat inspection with identical sources, then change one source. Only the change restores attention.
11. Replace an occurrence during the write. Expect HTTP 409 and `attention_changed`. Check that the new occurrence remains visible.
12. Repeat a successful mark. Expect HTTP 200 without another event.

## Batch scope and profiles

1. Create a family with a nested subagent, a folded swarm member and an unrelated session.
2. Preview `compozy session mark-seen --root <id> --acknowledge-blockers --dry-run`. Check counts without writes.
3. Remove `--dry-run`. Verify that only the root and descendants change. Check the subagent summary on the parent.
4. Repeat through HTTP, UDS and `compozy__session_mark_seen_batch`. Select IDs, one workspace and all workspaces separately.
5. Reject mixed scopes, empty ID lists and more than 500 IDs. Verify the first 100 failures and full skip counts.
6. On a phone, read the roster with `limit` and `cursor`. Refuse subagent mutations.
7. Select a foreign profile root and then all workspaces. Verify that both preserve every session outside the current profile.
8. Reject `all_profiles` in the phone query and body. Check that a restricted native caller cannot widen workspace access.

## Side effects

The dismissal publishes one attention edge (catalog, hooks) and never wakes the creator session.

## QA 2026-11-03 (issue #1202, isolated targeted lab)

Walked in an isolated lab (own home, port, and socket; acpmock agent, no provider) built from the
branch. A killed agent process (Failed), a past Later return date (Back from Later), and a pending
permission put three sessions in Needs you. CLI and HTTP refused the permission session (exit 65,
409 `attention_requires_action`, "answer its permission request"); HTTP and CLI cleared the failed
and Back-from-Later sessions (200, badge `stopped`, column out of Needs you, summary 3 → 1); UDS
repeated the call idempotently. After a daemon restart the seen failure stayed out of Needs you,
and a second Later return raised Needs you again. In the web app the row and Kanban card menus
offered Mark seen only on dismissible sessions, never on the permission session, and the header
button cleared the open failed session (footer 3 → 2 → 1). Screenshots are in the PR. Not walked:
re-failing the same session after a resume (a killed runtime cannot be resumed from the CLI); the
`trg_sessions_failure_seen_reset` store test owns that re-raise. Lab teardown was clean.

QA impact 2026-11-10 (dismissal response read failure): let the initial Status and fenced
dismissal succeed, then fail the final Status read. Require the canonical SQLite projection
to be cleared and exactly one truthful clearing catalog event and attention hook before retry.
Repeat mark-seen and require no duplicate event/hook or creator wake, including a child with
notify_creator enabled and a return from Later. The existing Manager dismissal/ordering suite
executes these SQLite schedules with an injected store read failure. The response still reports
the read error; CI owns the broader transport/extension journey.

## Always-on agents (2026-12-30)

1. Leave a proposal without an answer, or pause an always-on agent. Its avatar and hover card do not
   offer **Mark seen**, because their mark does not clear these causes.
2. Open the menu of the row of the same agent. It offers **Mark seen** while the operator did not see
   the cause. The mark moves the row out of **Needs you**, and the proposal still waits for an answer.
3. Make a check-in fail. **Mark seen** on the avatar clears the failure at once on the avatar, the
   second line, the count and the board card.
4. On the board, mark a card in **Needs you** as seen. The card moves to its new column at once, and
   the counts of both columns change with it.
5. Archive a session that has a child in **Needs you**. The menu of the archived session does not
   offer **Mark all seen**.

Automated owner: `internal/store/globaldb/global_db_instances_test.go`. Not walked.
