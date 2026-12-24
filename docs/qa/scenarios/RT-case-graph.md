---
id: RT-case-graph
area: RT
title: See which agents worked on a case and who asked whom
persona: Ada
journey: J-15
expected: The graph view and the full case read show the same agents, requests and counts over every attempt, and name nothing that the reader cannot access.
entry_points: compozy case show -o json; GET /api/cases/{id}; web /cases/{id}?view=graph
qa_status: partial
retest_status: pending
last_report: docs/qa/reports/2026-12-24-case-tracking.md
---

Use synthetic source items and isolated sessions. Let a main session delegate to several agents,
including a request from the operator, a request from a sender outside the case and a message
back to the caller. Open the Graph view. Confirm one node per agent, role and project, the main
path positions, the evidence of each connection in words, and that the reply draws no edge.

Select an agent and a connection. Confirm the attempts under the canvas, then switch to Path and
All events and confirm the same steps stay marked. Press `Esc` and confirm focus returns to the
selected item. Create 150 attempts of one agent and confirm that the node counts all of them.

Narrow the window below 480 px: no canvas, and the list keeps every agent and connection.
Repeat in pt-BR. Revoke access to one project and confirm its attempts become one node without
agent, role, title or project name, and that no edge names anybody.

2026-12-24 isolated-lab walk (synthetic provider): nodes, evidence, selection, `Esc`, 150 attempts, 360 px and
pt-BR. Not walked: a sender outside the case, a message back to the caller, and revoked access. See
`docs/qa/reports/2026-12-24-case-tracking.md`.
