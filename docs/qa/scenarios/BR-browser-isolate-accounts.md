---
id: BR-browser-isolate-accounts
area: BR
title: Share browser accounts across projects within one CompozyOS profile
persona: Vera
journey: J-integrated-browser
expected: Projects and User share the account only within one CompozyOS profile and computer until the operator clears it.
entry_points: Settings → Browser; Browser profile selector
qa_status: pending
bug_ids: BUG-20261219-browser-repeat-clear
fix_status: fixed
retest_status: pass
fix_commits: d2261b1a0
evidence: evidence/2026-12-19-integrated-browser/lastagaincheck.json;evidence/2026-12-19-integrated-browser/browser-private-history.png
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S5 · US-005 · E2E-004

1. Create a named browser profile and sign in to the fixture.
2. Switch CompozyOS profiles in the same workspace. Confirm the fixture requests login.
3. Return to the original profile and change workspaces. Confirm the account remains available in that browser profile.
4. Open an incognito tab. Confirm screenshot saves and journal exports return `browser_incognito_persistence_denied`.
5. Close the incognito tab. Check that its URL appears in neither recent URLs nor the journal.
6. Open two tabs in the named profile and one in another profile.
7. Preview **Clear cookies and cache**. Expect two affected tabs. Cancel and confirm all three tabs remain open.
8. Start a login request. Check the blocker in the preview. Complete the request.
9. Confirm the clear operation. Verify logout and two closed tabs. Check the other profile still has its account.
10. Disconnect the desktop. Sign in again and clear the same headless profile before the desktop acknowledges the first purge.
11. Confirm a new headless tab shows Guest. Check that the desktop partition remains unavailable until acknowledgment.

12. Force a desktop purge failure. Verify the partial result and the number of closed tabs.
13. Restore a profile with a dormant tab that has no window. Verify the preview counts it. Cancel the operation.
14. Connect to a computer without preview support. Verify the update message, disabled **Clear data** button and unchanged cookies.
15. Inspect the preview request. Verify one `GET` to `/browser-profiles/{id}/clear-preview` and no `POST` before confirmation.

## Profile and All Projects coverage

- Upgrade two workspaces with the same slug, different names and different synthetic accounts. Expect the latest name and empty jars.
- Restart twice. Confirm one purge per old partition. Verify the old grants and headless data disappear.
- Remove a project. Open the same profile under User and confirm the account and recent addresses remain.
- Migrate 25 distinct names. Confirm all remain available. Verify the creation limit applies until fewer than 24 remain.

## Previous evidence

2026-12-19 · Local scope. A workspace, an OS profile and an incognito tab each retained isolation. Repeated clearing removed the account without a desktop.
