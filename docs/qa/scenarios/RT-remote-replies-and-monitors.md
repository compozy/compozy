---
id: RT-remote-replies-and-monitors
area: RT
title: Receive a reply and monitor work over a one-way computer link
persona: Ada
journey: J-session-collaboration
expected: The source resumes once per result. A lost connection cannot satisfy a monitor.
entry_points: compozy__session_create; compozy__session_approve; compozy__session_clarify_answer; compozy__session_prompt; compozy__session_messages; compozy__monitor_create; compozy__session_wait
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-session-message-origin; RT-session-message-reply; RT-session-monitor-wake
---

1. Add B on A only. Send a prompt with `notify_on_complete: true` from A. Save the returned ID and watch.
2. End the sender turn. Disconnect A after acceptance. Finish the receiver turn. Reconnect before expiry.
3. Confirm A receives the answer once. Repeat with each daemon restart. Compare receipts on A and B.
4. Start a long command on B. On A, register terminal and session monitors with B as `computer`.
5. Disconnect B. Expect unknown state and no success wake. Reconnect and finish both operations.
6. Confirm both results arrive on A. Compare session state with `session_wait` on B.
7. Repeat with a short timeout during disconnection. Expect a timeout wake. Reject mixed destinations in one monitor.

8. Enable Load balancing on A. Register the same repository on both computers. Give B a higher preference.
9. From an agent on A, call `compozy__session_create` with `computer: "auto"`. Check the returned computer ID and placement.
10. Change A's limit. Retry the same transport request within ten minutes with the same sender and tool call ID.
    Expect the same session and original counts. A new agent call has a new ID.
11. Prompt B with `notify_on_complete: true`. Request a question and then an approval in one turn.
12. Confirm one wake on A per open request. Answer each from A using B's ID. Confirm one final reply.
13. Repeat with a lost receipt and a controller restart. Expect no duplicate wake for the same request.
14. Remove the caller's access to B. Confirm that Auto skips B without an access prompt.

CI coverage: Go integration `TestDaemonComputerAgentCreator`, `TestDaemonComputerAgentReplies` and `TestDaemonComputerAgentWaits`, Verify `internal/monitor/service_test.go`.

## Evidence and limits — 2027-01-01

The computer distribution baseline (`qa/s0-link-walk.md`) used v0.8.23 on two connected Macs.
Both computers listed each other. A managed user session had Full access.
This walk did not cover a one-way link, an always-on session or the new distribution features.

- Steps 1–3, connected only. Two prompts created distinct watches. Each answer arrived once. The second receiver turn ended after the sender turn.
- The busy sender received the second answer 126.857 seconds after completion. This observation gives no delivery time guarantee.
- Steps 4 and 6, connected only. The session monitor reported `done` at the next idle state. The terminal monitor reported exit 0.
  The session wait confirmed completion.
- Step 7, mixed destinations only. The request returned `tool_invalid_input` with `schema_invalid`. No monitor started.
- The walk did not cover disconnection, restart, timeout or steps 8–14.
