---
id: RT-case-history
area: RT
title: Follow case messages, turns and missing history
persona: Ada
journey: J-15
expected: HTTP, UDS and CLI expose the same scoped attempts and chronological events, without attributing unrelated main-session work to the case.
entry_points: compozy case show; compozy case attempts; compozy case events; GET /api/cases/{id}/attempts; GET /api/cases/{id}/events; GET /api/cases/stream
qa_status: partial
retest_status: pending
last_report: docs/qa/reports/2026-12-24-case-tracking.md
---

Use synthetic source items and isolated sessions. Accept a proposal, send work to an existing
session, reply to wake the caller, and delegate from that reply turn. Confirm all three reads
retain the recorded turn membership. After the picked turn ends, start unrelated work in the
main session. Request a password during that work, at least one second after the picked turn ends.
After the summary refresh, check that the earlier case stays settled and keeps its update time.
Confirm that the `needs_operator` filter excludes it.

Request a password in a picked turn. After the summary refresh, find the case with `compozy case list --state needs_operator`.
End the turn before the decision. Check that only the current attempt waits and keeps its result and end time.
Deny the request without sending a message. After the next refresh, check that the case leaves the filtered list.
Repeat with a session stop instead of a denial.
Kill the daemon during a picked turn and restart it. Request a password in a later unrelated turn, and check that the earlier case does not wait.
Repeat with a second message in the same case before the decision. After that turn ends, only the latest attempt shows the wait.

Create concurrent attempts, an explicit retry, a refusal without a child session, and a stalled
session resumed by an outside sender. Confirm separate, retry and resumed relations, one
historical stall, and no active stall after the resumed attempt settles. A cycle of messages
must visit each session once on the reading path.

Create 128 attempts in a step. Select attempt 47 in the first detail and attempts pages, then
read every cursor. The selected, chosen and operator-waiting extras occur once; totals cover
all 128 attempts. Unknown and inaccessible selection IDs have the same response as no selection.

Read filtered events from both ends. Confirm filtered and unfiltered totals, stable order,
untimed events next to their cause, and explicit interrupted, canceled and prompted kinds.
Listen to the stream during a change: each frame contains only the accessible case ID and its
revision. Revoke workspace access and confirm subsequent frames do not disclose that case.

Clear a journal and delete a session. Preserve its attempt, last recorded status and explicit
history gaps. Inject a message ledger write failure, restart, and confirm repair from admission
rows without replaying the message. Inject a stall/refusal/turn-end failure and confirm the
unrecoverable gap remains. Delete a parent while a delegation write is pending repair; repair
runs before deletion, and a failed repair never prevents deletion.

Read the same case with `compozy case show`, `case attempts` and `case events` without `-o json`: the path has a
number for each step, and a missing record names its step. Send a source item with an invalid `case_key` and one with a
conflicting key: `compozy doctor` names the agent and the source.

2026-12-24 isolated-lab walk (synthetic provider): the attempt pages of a step with 150 attempts, the event filter,
and a deleted session. The injected failures, stalls and repairs ran in the integration suite only. See
`docs/qa/reports/2026-12-24-case-tracking.md`.

## Recover the ledger during concurrent writes

1. Seed an isolated database with closed repair gaps and a recoverable backlog.
2. Run case maintenance while a session saves a monitor. Verify that the monitor saves before its deadline.
3. Interrupt maintenance between row commits. Reopen the database and run maintenance again.
4. Verify that completed rows stay complete, a failing row leaves its gap, and later rows still recover.
5. Run maintenance with all gaps closed. Verify that gap discovery does not acquire the writer.


## Refresh a large case

1. Seed a case with 3,400 attempts and 7,200 recent admissions, including unrelated messages.
2. Complete the backfill. Confirm that the recorded admissions need no recovery.
3. Refresh the summary. Verify the attempt count, state, history gaps and chronological events.
4. Simulate a missing message write. Run maintenance and confirm that it restores the missing attempt.
5. Run maintenance again. Confirm that the repaired message needs no recovery.
