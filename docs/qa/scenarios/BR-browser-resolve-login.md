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
   - Defer session recovery until sign-in. Simulate a failed resume. Confirm the interrupted receipt stays pending after the next sweep.
   - Repeat with an unavailable checkpoint journal. Confirm the daemon retains the receipt until a successful recovery.
   - Restart with two pending logins in separate sessions. Block recovery for only the first session.
   - Verify the second session receives its result. Confirm the first receipt stays pending.
   - Resume the first session. Verify it receives its original result once. Repeat with an individual resume failure.
   - Repeat with a canceled session in the blocked checkout. Confirm the daemon acknowledges the receipt without a wake.
   - Delete a blocked session after the first sweep. Confirm the next sweep acknowledges its receipt without a wake.
7. Compare the session card and the tab. Check the host, reason and remaining time.
   Keep the annotation panel closed. Verify that the sign-in banner names the session that requested access.
8. Select **Done signing in** twice. Confirm that the agent receives only one outcome.
9. Close the window during sign-in. Reopen the tab from Browser and complete the same request.
10. Request login on a project tab. Select **All projects** with **User** as the previous focus.
11. Open `/browser/<tab-id>` without a project in the URL. Verify that the cached tab opens in its own project.
12. Repeat with an empty cache. Confirm that Browser asks for the project and sends no tab request to `@user`.
13. Choose a different project. Verify that Browser keeps the picker open and does not report a closed tab.
14. Choose the correct project. Verify the sign-in request appears and **All projects** remains selected.
15. Repeat on a remote computer. Verify that Browser uses only that computer and the current profile.

## Profile and All Projects coverage

- Create pending requests in two projects and User. Include more tabs than one page can display.
- Compare Needs you and the dock total in All Projects. Resolve one request and confirm only its owner changes.

## Previous evidence

2026-12-19 · Local scope. The fixture accepted a synthetic account. TestLoginHandoff covered outcomes. No live agent waited for Needs you.
