---
id: ET-swarm-spend
area: ET
title: Pause and resume a swarm at its token spend limit
persona: Ada
journey: J-extension-distribution
expected: Known usage includes the lead and members. Reaching the spend limit pauses the swarm and holds its wakes until the limit is raised or removed and the operator resumes it.
entry_points: Swarm in a session header; Swarm tools status, limits, read, and resume
qa_status: untested
---

1. Start a swarm and add a member. Run turns that report tokens and keep one
   member without a usage report. Check `status` for the known total, the partial
   flag, and the name of the member with missing usage. Open **Overview**.
   Verify that the **Tokens** tile reports the same known total and marks usage as
   partial. Open the tile and verify the name of the member without a report.
   Set a limit above that total in **Limits**. Compare the displayed usage
   and limit with the tool result at 360, 560 and 1,180 px. Verify that no
   view shows an amount of money.
2. Queue a swarm wake behind a running member turn. Set `spend_tokens` equal to
   or below the known total. Confirm that `status` reports a paused swarm,
   `pause_cause: "spend_limit"`, operator attention, and a held wake. Read the feed
   and verify that it contains one system message for the pause. Check the
   pause reason and **Raise the limit** in **Needs you**.
   If a running turn finishes above the limit, verify the usage text shows
   the full reported total while the meter stops at its maximum.
3. Verify that the panel offers no **Resume the swarm** action. Try to resume through the
   tool with the same limit and verify the swarm stays paused. Raise the
   limit above current usage with **Raise the limit**, then resume. Verify the swarm
   opens and the held wake is delivered. Check that the pause notice clears.
   Trigger a second pause and choose **Remove spend limit**. Verify usage
   remains visible without a meter, then resume and check that `status`
   reports an open swarm without a spend limit.
