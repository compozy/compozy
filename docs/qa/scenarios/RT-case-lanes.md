---
id: RT-case-lanes
area: RT
title: Read when each agent of a case worked
persona: Ada
journey: J-15
expected: The Lanes view draws one lane for each agent from stored times, folds the stretches that the case read marks, and keeps the selection of the other views.
entry_points: /cases/{id}?view=lanes; compozy case show -o json; GET /api/cases/{id}
qa_status: partial
retest_status: pending
last_report: docs/qa/reports/2026-12-24-case-tracking.md
---

Use synthetic source items and isolated sessions. Build a case with two agents, parallel attempts,
one failed attempt, one attempt that waits for the operator, one whose permission request you answered and a
pause of more than 15 minutes.

Open Lanes. Confirm one lane for each agent and role, the origin first and the result last. A closed
lane shows its attempts and what went wrong, and opens into one lane for each attempt. A live bar
reaches now. Delete a session whose end was not recorded: its bar is a short open stub and the band
beside it claims no duration. Confirm `idle` in the JSON output matches the bands.

The answered request leaves a mark where the wait began. The mark names the length of the wait, and a click on it
selects the attempt.

Select a bar, change to Path and All events and back: the selection stays. Walk the lanes with the
arrow keys, open a lane with Right, leave it with Left and close the detail with Esc. Repeat in a
window narrower than 480 px (labels above bars, no connectors, no horizontal scroll), with 200% text
size and in pt-BR. In a step with more than 20 attempts, confirm the lane says how many are shown and
loads the rest.

2026-12-24 isolated-lab walk (synthetic provider): lanes, failed and waiting attempts, keyboard, selection, more
than 20 attempts, 360 px, pt-BR and 200% text. Not walked: a pause of more than 15 minutes and an attempt with no
recorded end. See `docs/qa/reports/2026-12-24-case-tracking.md`.
