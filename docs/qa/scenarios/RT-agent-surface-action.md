---
id: RT-agent-surface-action
area: RT
title: Act on a durable agent surface
persona: Théo
journey: J-act-on-agent-surface
expected: A person edits and submits a surface action once, sees truthful queue or error state, and finds the current surface and result after reload.
entry_points: Web session timeline; compozy__ui
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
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
