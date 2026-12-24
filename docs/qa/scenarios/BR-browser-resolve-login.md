---
id: BR-browser-resolve-login
area: BR
title: Return one login outcome to the waiting session
persona: Bruno
journey: J-integrated-browser
expected: The session receives one outcome. The request of a subagent shows in its parent session, and an answered request leaves every surface.
entry_points: Needs you; session conversation; session panel; compozy__browser_request_login
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: reports/2026-12-19-integrated-browser.md
overlaps: BR-browser-import-chrome-logins
---

Browser UX · S6 · S8 · US-016 · IT-010 · E2E-008

## Resolve a subagent request

1. Start two subagents in one session. Have each request sign-in on a different fixture tab.
2. Compare the two requests in the parent session. Check the subagent name, host and reason on each card.
   Open **Needs you**. Check that each subagent has one row with its name and "Sign in to the browser".
3. Select **Open tab** on the first request. Confirm that the session Browser shows the correct tab.
4. Wait past `human_control_timeout`. Verify that the sign-in keeps control with the operator.
5. Complete the fixture challenge and select **Done signing in**. Verify that only the first request disappears.
6. Check that only the first subagent receives `completed`. Select **Decline** on the other request.
7. Verify that the second subagent receives `canceled` once. Check that both requests have left the parent and **Needs you**.
8. Repeat with the parent out of view. Check that each notification has the subagent name and "Sign in to the browser".
   Open one notification. Check that it opens the parent session. Check the requesting subagent and page.
9. Repeat on a workspace Browser tab. Open the request from the parent and verify the tab stays in its original Browser.
10. Close that tab during sign-in. Expect one `tab_closed` result with `close_reason: "closed_by_user"`.
11. Reopen the tab. Confirm that the old request stays resolved. Let a new request expire and verify `timed_out`.

## Check a single request and restart recovery

1. Have an agent request login at a fixture challenge. Check that **Needs you** shows the session name and "Sign in to the browser".
2. Request login again on the same tab. Expect `browser_login_request_pending`.
3. Open the request and complete the challenge as the operator. Select **Done signing in**.
4. Verify control returns and the session receives one `completed` outcome.
5. Repeat with **Decline**, then with a daemon restart during a pending request.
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
9. Close only the window during sign-in. Open **Browser** from the session and complete the same request.
10. Request login on a project tab. Select **All projects** with **User** as the previous focus.
11. Open `/browser/<tab-id>` without a project in the URL. Verify that the cached tab opens in its own project.
12. Repeat with an empty cache. Confirm that Browser asks for the project and sends no tab request to `@user`.
13. Choose a different project. Verify that Browser keeps the picker open and does not report a closed tab.
14. Choose the correct project. Verify the sign-in request appears and **All projects** remains selected.
15. Repeat on a remote computer. Verify that Browser uses only that computer and the current profile.

## Request of a subagent

1. Open a parent session. Have two of its subagents request sign-in at the same time.
2. Verify that the parent conversation shows two cards. Check the subagent name, host, reason and remaining time of each card.
3. Verify that the **Browser** button of the parent shows the attention mark. Its accessible name must give the two names.
4. Select **Open tab** on one card. Verify that the session Browser opens beside the conversation on that page.
5. Complete the sign-in and select **Done signing in**. Verify that the card leaves the conversation at once, with no notice.
6. Select **Decline** on the other card. Verify that it leaves at once and that the agent receives `canceled`.
7. Return 500 for **Decline**. Verify that the card returns with an error message.
8. Answer a request from another window of the application. Verify that the conversation keeps a notice until you select **Dismiss**.
9. Let a request expire, then close the page of another request. Verify one notice for each.
10. Repeat steps 1 to 6 on a Remote Computer that runs the previous release. Only the requests of the session itself show.

## Answer a request with a Chrome login

Browser login import · US-004 · IT-004 · E2E-004

Use a synthetic Chrome folder and fixture sites. Follow the safety rules of **BR-browser-import-chrome-logins**.

1. With no earlier import, have an agent request sign-in on a fixture site. Verify **Decline**, **Import from Chrome** and **Open tab**.
   Check the site, the destinations, the sentence about agents and **Keep in sync** before any click.
2. Select **Import from Chrome**. Verify "{agent} continues with your Chrome login".
   Verify that the page reloads and that the agent receives `completed` once.
3. Verify that **Default** and **Agents** have only the login of that site.
4. Request sign-in on a site that has no login in the folder. Select **Import from Chrome**.
   Verify "Chrome has no login for" with the site. Verify that the request stays open and that **Open tab** works.
5. Request sign-in again on an imported site. Verify that the card offers no import.
6. Move the page to a different site while the import runs. Verify that the request stays open.
7. Select **Decline** while the import runs. Verify `canceled` once. Verify that the import still finishes.
8. Request sign-in in an Incognito tab. Verify that the card offers no import.
9. Request sign-in in a named browser profile. Import, then verify that **Default** and **Agents** did not change.
10. Import a site, then sign in by hand on a new request and select **Done signing in**. Change that login in the folder.
    Verify that this browser profile keeps the account of the operator.
11. Import from a request, and stop the fixture site before the page loads again. Verify that the request stays open.
    Verify "Your Chrome login is imported, but the page did not load" on the card, with no second import.
    Start the site, select **Open tab**, load the page and select **Done signing in**. Verify `completed` once.
    Change that login in the folder. Verify that the sync still brings the change to this browser profile.
12. Request sign-in again on the site of step 11. Verify that the card does not show the text about the page.

## Profile and All Projects coverage

- Create pending requests in two projects and User. Include more tabs than one page can display.
- Compare Needs you and the dock total in All Projects. Resolve one request and confirm only its owner changes.

## Previous evidence

2026-12-19 · Local scope. The fixture accepted a synthetic account. TestLoginHandoff covered outcomes. No live agent waited for Needs you.
