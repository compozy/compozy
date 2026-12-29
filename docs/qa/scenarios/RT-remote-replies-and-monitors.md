---
id: RT-remote-replies-and-monitors
area: RT
title: Receive a reply and monitor work over a one-way computer link
persona: Ada
journey: J-session-collaboration
expected: The source resumes once per result. A lost connection cannot satisfy a monitor.
entry_points: compozy__session_prompt; compozy__session_messages; compozy__monitor_create; compozy__session_wait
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

No manual walk for this change. CI coverage: Go integration `TestDaemonComputerAgentReplies` and `TestDaemonComputerAgentWaits`, Verify `internal/monitor/service_test.go`.
