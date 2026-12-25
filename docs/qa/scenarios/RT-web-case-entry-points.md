---
id: RT-web-case-entry-points
area: RT
title: Reach the cases from every screen that mentions them
persona: Ada
journey: J-15
expected: Each entry point opens the right case or list, is absent when there is no case, and reads in both languages.
entry_points: command palette; Dashboard header; session header; agent page; Heartbeat page
qa_status: untested
retest_status: pending
last_report:
---

Use synthetic source items. On a new installation, confirm that the Dashboard header has "Cases" before any
session exists, and that it opens the empty list.

Open the command palette. Run "Cases" and "Quiet heartbeats". Then type a signal key, part of a title and a
whole URL: each finds the case under "Cases" and opens it. A key that no case has shows no "Cases" group.

Pick a proposal of a heartbeat. On the Heartbeat page of the agent, "Open case" follows that heartbeat and opens
the case with the picked attempt selected. A heartbeat whose proposal still waits has no link. When one heartbeat has
two picked proposals, each link names its proposal.

Open the main session of that agent. "Case" is in the header, its tooltip names the case, and it opens the
attempt of the session. A session with several cases shows the count and opens the list narrowed to it. A
session with no case shows nothing.

Open the page of an always-on agent on its first day and with activity that does not load. The link to its cases
is there when it has cases, and absent when it has none. Repeat the walk in pt-BR.
