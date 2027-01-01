---
id: ET-swarm-spend
area: ET
title: Pause and resume a swarm at its token spend limit
persona: Ada
journey: J-extension-distribution
expected: Known usage includes the lead, the members and the earlier sessions of a restarted member. Reaching the spend limit pauses the swarm and holds its wakes until the limit is raised or removed and the operator resumes it.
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

## Count the tokens of a restarted member

QA impact 2026-12-28 (`swarm-member-restart`): this section is new. Steps 1 to 7 passed on 2026-12-28 at head
`a7c5ca9ef7`. Steps 1 to 5 and 7 used provider `claude` with a lead on `claude-sonnet-5-6` and `stream` on
`claude-haiku-5-5`. Step 6 used the mock ACP provider without usage data. The three sessions of `stream` had 3,610,914 tokens and the
lead had 2,381,880. The status and the panel showed the sum, 5,992,794. The front matter stays `untested`, because the
other sections have no new result.

Step 8 is new and **failed** at head `262a1ca2f5` with the mock ACP provider. The total was 17,350 before `finish` and 14,200 after it,
with `complete: true`. The 3,150 tokens of the last turn of the earlier session were not in the final total.

Commit `3a7a958e37` repairs step 8. The walk used the mock ACP provider, and each total agreed with the reports of the sessions:

| Case | Result | Evidence |
| --- | --- | --- |
| Step 8 | pass | The total was 17,350 before and after `finish`. The final record had two turns and 6,300 tokens for the earlier session. No turn was **Not assigned to a turn**. |
| One normal restart and `finish` | pass | The total was 12,620 before and after `finish`, and it counted each turn one time. The recorded end of the earlier session was the archive time of the host. |
| Step 9 | pass | The host archived the earlier session at 13:04:00. The daemon was down from 13:04:45 to 13:06:07. The panel showed 13:04. The total was 17,030 before and after `finish`. |

Immediately after `finish`, `complete` was false. It became true at the next check of the usage, 14 seconds after `finish` in step 9.
Commit `572c766468` also passed step 8 and the normal restart.

1. Start a swarm and add `stream`. Let it finish one turn that reports tokens. Record `usage.total_tokens` from
   `ext__swarm__status` and the tokens of `stream` in **Activity → Tokens** and in **Details** of the member view.
   **Team** and **Overview** show no token number for one member. Read `tokens` of its row in these two tabs with
   `compozy session panel read <lead session> ext.swarm.swarm --tab <tab> -o json`.
2. Start a longer turn of `stream`. While it runs, let the lead call `ext__swarm__restart` for it.
   Verify that the total never decreases, and that it includes the turn that the restart stopped.
3. Let the new session finish one turn. Read the usage of the two sessions with `compozy__session_status`.
   Verify that the number of `stream` is their sum since `stream` joined, in the four places of step 1.
   Verify that the total of the swarm agrees with `ext__swarm__status`.
4. Open **Activity**. Verify that the turns before and after the restart are on one lane of `stream`.
5. Set `spend_tokens` above the tokens of the new session and below the full total. Verify that the swarm pauses
   with `pause_cause: "spend_limit"`. Remove the limit and resume.
6. Restart a member of a provider that gives no usage data. Verify that `usage.complete` is false and that
   `usage.missing_members` has its name one time.
7. Finish the swarm. Verify the same final total in the status and in the panel. Use the lead session for
   other work and verify that the total of the swarm does not change.
8. Repeat steps 1 to 3 and 7, but hold the restart after the roster has the new session. Let the earlier session finish one
   more turn, and then release the restart. Verify that the total includes this turn before and after the finish.
9. Stop the lab daemon with SIGKILL after the host archived the earlier session and before Swarm records it. A trigger in the
   lab store can refuse step 5 of the restart. Remove it, wait 1 minute and start the daemon. Verify that the panel shows
   the time of the archive as the end of the earlier session. Finish the swarm and verify a correct and complete total.

## Compare an agent-led Swarm with an ordinary Swarm

1. Set `default_spend_tokens` to one. Start a Swarm from the active main session of an always-on agent.
2. Exceed one token. Verify the panel shows usage and no separate token limit. Attempt to set that limit.
3. Restart the daemon. Verify reconciliation and the next wake leave the team open below the agent limit.
4. Start an ordinary Swarm. Verify the same default pauses it when usage reaches one token.
