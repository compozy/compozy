---
id: RT-case-lanes
area: RT
title: Read when each agent of a case worked
persona: Ada
journey: J-15
expected: The Lanes view draws one lane for each agent from stored times, folds the stretches that the case read marks, and keeps the selection of the other views.
entry_points: /cases/{id}?view=lanes; compozy case show -o json; GET /api/cases/{id}
qa_status: untested
retest_status: pending
---

Use synthetic source items and isolated sessions. Build a case with two agents, parallel attempts,
one failed attempt, one attempt that waits for the operator and a pause of more than 15 minutes.

Open Lanes. Confirm one lane for each agent and role, the origin first and the result last. A closed
lane shows its attempts and what went wrong, and opens into one lane for each attempt. A live bar
reaches now. Delete a session whose end was not recorded: its bar is a short open stub and the band
beside it claims no duration. Confirm `idle` in the JSON output matches the bands.

Select a bar, change to Path and All events and back: the selection stays. Walk the lanes with the
arrow keys, open a lane with Right, leave it with Left and close the detail with Esc. Repeat in a
window narrower than 480 px (labels above bars, no connectors, no horizontal scroll), with 200% text
size and in pt-BR. In a step with more than 20 attempts, confirm the lane says how many are shown and
loads the rest.

Execution is pending integrated CI and the conductor's scenario run. This slice does not claim a
local walkthrough or a passing test run.
