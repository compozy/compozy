---
id: RT-case-native-reads
area: RT
title: Read a case and quiet heartbeats from an agent
persona: Ada
journey: J-15
expected: The native tools return the same cases and quiet groups as HTTP, UDS and the CLI, limited to what the calling session may read.
entry_points: compozy__case_list; compozy__case_get; compozy__case_events; compozy__agent_instance_quiet_check_ins
qa_status: partial
retest_status: pending
last_report: docs/qa/reports/2026-12-24-case-tracking.md
---

Use synthetic source items and isolated sessions. From an agent session, search an alert by signal
key, by URL and by part of the title, and read the case. Compare `result_view: "full"` with
`compozy case show -o json`. The compact view has the same state, main path, counts and gaps and no
asked or returned text.

Read the attempts of a step with more than 20 attempts to the last cursor, and the newest events
with `from: "end"`. Ask for a case of a workspace that the session cannot read and for an unknown ID:
both answer `case_not_found`. Revoke access between two reads and confirm the second read hides it.

Put instructions, markup and bidirectional characters in a signal title. Each result is marked as
untrusted model data, and each signal has `untrusted: true`.

Read quiet heartbeats with a failed source and compare groups, failures and totals with
`compozy agent instance quiet -o json`, also for one `workspace`. Reads start no session and call no model, also with a paused
agent and an offline provider.

2026-12-24 isolated-lab walk (synthetic provider): search by key and URL, compact and full view, newest events, an
unknown case. Not walked: revoked access, hostile text and a paused agent. See
`docs/qa/reports/2026-12-24-case-tracking.md`.
