---
id: RT-web-case-path
area: RT
title: Find the case of an alert and read what happened
persona: Ada
journey: J-15
expected: From an alert URL or key, the operator finds one case, reads the path that worked, sees that a failure happened without expanding anything, and reaches the session of each step.
entry_points: web Activity → Cases; `/cases`; `/cases/{id}`; session inspector Case section; always-on agent page
qa_status: partial
retest_status: pending
overlaps: RT-case-history; RT-case-lanes; RT-web-case-outcomes
last_report: docs/qa/reports/2026-12-24-case-tracking.md
---

Use synthetic source items and isolated sessions. Accept a proposal, delegate an investigation and an
implementation, make the first implementation fail, retry it, and open a pull request from the retry.

In Activity, choose Cases. Search by signal key, by URL and by part of the title. Filter by state, source, agent,
project and period, clear the filters, and confirm that a signal with no work is counted below the list and appears
with the count's Show action. Confirm that a case that needs you comes first. With an empty home, confirm the first
use text.

Open the case. Confirm the state, the result and who stated it, the On the way counts and "Main path". The failed
attempt is inside a collapsed group that shows its count and worst outcome. Expand it and read the error. Open the
session of a step and return: the case shows the same place. The session opens at the session, not at the turn.

Read the request, the reply and who asked in the detail of an attempt. While a reply is open, the detail says for how
long. A missing text reads "Not recorded". Use "Show what is missing" and confirm that it goes to the missing record,
beside the attempt that it belongs to.

Change to All events. Filter by kind, confirm the hidden count, fold and unfold repeated signals and messages, and
confirm that a failure is never folded. Select an attempt, change views and confirm the selection stays. Copy the
address and open it in another window: view and kinds are kept, group and noise choices are not.

Delete a session of the case: its place shows a missing record and the counts do not drop. Open a case whose origin
is in a project you cannot access: it reads "Origin not accessible". Open the case from the session inspector and
from the always-on agent page.

With cases in two profiles, switch the profile: the list, its counts and an open case follow it, and the change of a
case in the active profile arrives without a reload. In All profiles each row names its profile, and the Profile filter
keeps one. The cases link of an agent opened from All profiles opens the list at the profile of the agent. Read the same cases
with `compozy case list --profile <name>` and `--all-profiles`. Repeat the main steps at 360 px and in pt-BR.

2026-12-24 isolated-lab walk (synthetic provider): every step except the first use text of an empty home, the
project and period filters, and an origin that is not accessible. See `docs/qa/reports/2026-12-24-case-tracking.md`.
