---
id: RT-web-quiet-heartbeats
area: RT
title: Know why a quiet day was quiet, and see a failed source
persona: Dora
journey: J-31
expected: Quiet heartbeats are grouped by agent and reason, a failed source stands apart, and no screen or command says that all was quiet while a source failed or a result was not recorded.
entry_points: web Activity → Quiet heartbeats; `/quiet-heartbeats`; agent Heartbeat page; compozy agent instance quiet; GET /api/agent-instances/quiet-check-ins
qa_status: partial
retest_status: pending
overlaps: MS-always-on-check-in-sources; RT-case-native-reads
last_report: docs/qa/reports/2026-12-24-case-tracking.md
---

Use an always-on agent with two synthetic sources. Run heartbeats where both return nothing, where the result does not
change, where one falls outside active hours, and where one source fails. Run one more where a source fails and the
other one brings an item, so a model runs.

Open Activity → Quiet heartbeats. Confirm each group and its count against `compozy agent instance quiet --since 24h`,
with "Source failed" first. The warning lists the failed source, also for the heartbeat that called a model, and no
text says that all was quiet. Open a group and its heartbeats, and change the period between Today, Last 24 hours and
Last 7 days.

Confirm that a signal opened a case only from the run that returned an item. Pause the agent and turn Heartbeat off:
the page says so for the present only. With an upgraded home, confirm that old heartbeats are not counted as quiet.
Repeat at 360 px and in pt-BR.

2026-12-24 isolated-lab walk (synthetic provider): groups, failed source, counts against the CLI, periods, 360 px
and pt-BR. Not walked: a paused agent and an upgraded home. See `docs/qa/reports/2026-12-24-case-tracking.md`.
