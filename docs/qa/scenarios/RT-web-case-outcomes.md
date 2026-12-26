---
id: RT-web-case-outcomes
area: RT
title: State, undo and withdraw how a case ended on the screen
persona: Ada
journey: J-15
expected: The control states one result, names its author, stops no work, and Undo never takes back a newer statement.
entry_points: /cases/{id}; State result; Withdraw result; the Undo action of the toast
qa_status: partial
retest_status: pending
last_report: docs/qa/reports/2026-12-24-case-tracking.md
---

Use synthetic source items. Open a case with a working session and state "Resolved" with a note. Confirm that
the popover names the live work, that a double click records one statement, that the header reads "Stated by
you", that the focus returns to the button, and that All events shows the note as plain text.

Select Undo. Open All events while the withdrawal notice remains visible. Confirm that the log keeps both facts.
State a result, then state another from the CLI. Select Undo on the first toast. Both statements must stay.
Withdraw later with "Withdraw result". Stop the
daemon before confirming and check that the note stays and the popover says the result was not saved. Open a
case whose origin you cannot access and confirm there is no control. In All profiles, state and undo a result on a case
of another profile: both writes go to the profile of the case.

2026-12-24 isolated-lab walk (synthetic provider): every step except an origin that is not accessible. A refused
connection stood for the stopped daemon. See `docs/qa/reports/2026-12-24-case-tracking.md`.
