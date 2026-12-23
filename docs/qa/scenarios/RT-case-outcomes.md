---
id: RT-case-outcomes
area: RT
title: State and withdraw how a case ended
persona: Ada
journey: J-15
expected: The operator and an agent state results through their own doors, the case names who stated each one, and no statement stops work.
entry_points: compozy case conclude; POST /api/cases/{id}/outcome; DELETE /api/cases/{id}/outcome; compozy__case_conclude
qa_status: untested
retest_status: pending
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

Execution is pending integrated CI and the conductor's scenario run. This slice does not claim a local
walkthrough or a passing test run.
