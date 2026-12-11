---
id: ET-swarm-spend
area: ET
title: Pause and resume a swarm at its token spend limit
persona: Ada
journey: J-extension-distribution
expected: Known usage includes the lead and members. Reaching the spend limit pauses the swarm and holds its wakes until the limit is raised or removed and the operator resumes it.
entry_points: Swarm tools status, limits, read, and resume
qa_status: pending
---

1. Start a swarm and add a member. Run turns that report tokens and keep one
   member without a usage report. Check `status` for the known total, the partial
   flag, and the name of the member with missing usage.
2. Queue a swarm wake behind a running member turn. Set `spend_tokens` equal to
   or below the known total. Confirm that `status` reports a paused swarm,
   `pause_cause: "spend_limit"`, operator attention, and a held wake. Read the feed
   and verify that it contains one system message for the pause.
3. Try to resume with the same limit. Verify the swarm stays paused. Raise the
   limit above current usage or set it to `null`, then resume. Verify the swarm
   opens and the held wake is delivered.
