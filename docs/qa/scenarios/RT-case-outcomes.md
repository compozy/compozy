---
id: RT-case-outcomes
area: RT
title: State and withdraw how a case ended
persona: Ada
journey: J-15
expected: The operator and an agent state results through their own doors, the case names who stated each one, and no statement stops work.
entry_points: compozy case conclude; POST /api/cases/{id}/outcome; DELETE /api/cases/{id}/outcome; compozy__case_conclude
qa_status: partial
retest_status: pending
last_report: docs/qa/reports/2026-12-24-case-tracking.md
---

Use synthetic source items and isolated sessions. Accept a proposal and delegate it. Confirm that the
delegated task and the picked message start with the line that names `compozy__case_conclude`, and that a
task outside a case, or a session without the tool, gets no line.

From the agent, state `rejected`, then `no_action`, then `withdraw`. Confirm one failed attempt after the
first, a result named for the agent after the second, and neither after the third, with every statement in
the events. Repeat the call and confirm one statement. With two signals, confirm the refusal that lists the
keys. Confirm `resolved` is refused, and that the HTTP and CLI operator door refuse agent credentials.

Refusal and retry: have the delegated agent state `rejected`, then delegate the same step again and let the second
attempt open a pull request. Confirm that the first attempt reads failed, the next one reads as a retry, the path goes
through the attempt that worked and the collapsed group keeps the failure.

As the operator, state `resolved` while a session still works: the case stays in progress and the CLI says
so. State it on a case whose only live work is a stuck session: the case reads resolved. Withdraw it and
confirm the stall returns. Poll the source with the item still listed, then without it, then with it again:
only the last poll makes the case come back.

2026-12-24 isolated-lab walk (synthetic provider): a stated refusal, "no action", an operator result over live work,
and withdrawal. Not walked: a batch with two signals, a stuck session, and an item that comes back. See
`docs/qa/reports/2026-12-24-case-tracking.md`.
