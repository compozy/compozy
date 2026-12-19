---
id: BR-browser-resolve-login
area: BR
title: Return one login outcome to the waiting session
persona: Bruno
journey: J-integrated-browser
expected: The session receives one outcome and the resolved request leaves Needs you.
entry_points: Needs you; compozy__browser_request_login
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S9 · US-014 · E2E-009 · IT-014

1. Have an agent request login at a fixture challenge. Check that **Needs you** identifies the reason.
2. Request login again on the same tab. Expect `browser_login_request_pending`.
3. Open the request and complete the challenge as the operator. Select **Done signing in**.
4. Verify control returns and the session receives one `completed` outcome.
5. Repeat with **Cancel**, then with a daemon restart during a pending request.
6. Confirm the respective outcomes are `canceled` and `interrupted`. Check for stale requests or duplicate wakes.
7. Compare the session card and the tab. Check the host, reason and remaining time.
   Keep the annotation panel closed. Verify that the sign-in banner names the session that requested access.
8. Select **Done signing in** twice. Confirm that the agent receives only one outcome.
9. Close the window during sign-in. Reopen the tab from Browser and complete the same request.

2026-12-19 · Local scope. The fixture accepted a synthetic account. TestLoginHandoff covered outcomes. No live agent waited for Needs you.
