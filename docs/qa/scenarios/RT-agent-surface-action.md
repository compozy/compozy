---
id: RT-agent-surface-action
area: RT
title: Act on a durable agent surface
persona: Théo
journey: J-act-on-agent-surface
expected: A person edits and submits a surface action once, sees truthful queue or error state, and finds the current surface and result after reload.
entry_points: Web session timeline; compozy__ui
qa_status: partial
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: targeted lab compozy-a2ui-surface-action-head-20261211-161231-20261211-191231-639755 (qa-artifacts/qa/evidence/journey-summary.md, journey-log.jsonl); 21 host-owned checks walked on the head binary against an isolated COMPOZY_HOME
last_report:
overlaps:
---

Walk the action with keyboard and at a narrow viewport. Check cancellation of a queued action,
stale revision, duplicate submission, deletion and reload. Confirm model text is treated as data,
secrets are redacted, and another workspace or app token cannot submit the action. Include an
adjacent plain-text session as a regression canary. Publish a surface from a hosted subagent and
confirm the parent shows a reference card that opens the child without copying its content; confirm
a provider-native subagent's surface appears inline in the parent. Cross-device continuity is not
promised.

## What the targeted lab walked (2026-12-11)

The host-owned half of the journey ran end to end against the head binary in an isolated lab:
publish a surface, read it back from the operator inventory, submit an action, resubmit the same
idempotency key, and find the surface and the action history after a daemon restart and after a
conversation rewind. Every refusal carried its named reason and path, and the surface survived
the restart and the rewind at the right revision.

The browser half did not run: the lab has neither `browser-use` nor `agent-browser`, so the
pointer's own edit-and-activate step, the keyboard and narrow-viewport walk, the queued-action
cancellation, the cross-workspace and app-token refusals, the hosted-subagent reference card, and
the provider-native inline surface stay unwalked. The renderer behavior the pointer drives is
covered by `web/src/components/assistant-ui/a2ui/__tests__/` instead.

The UDS transport of the three surface operations is covered by the route-parity suites in
`internal/api/udsapi/` and `internal/api/core/`, which assert that the daemon serves over UDS
exactly the surface operations the public contract publishes. That is a host-level check, not a
browser walk, and it does not close the browser half above.

