---
id: BR-browser-isolate-accounts
area: BR
title: Keep browser accounts separate across workspaces and profiles
persona: Vera
journey: J-integrated-browser
expected: Only the original profile and workspace retain the test account until the operator clears it.
entry_points: Settings → Browser; Browser profile selector
qa_status: pass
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
3. Return to the original profile and change workspaces. Confirm the account remains absent.
4. Open an incognito tab. Confirm screenshot saves and journal exports return `browser_incognito_persistence_denied`.
5. Close the incognito tab. Check that its URL appears in neither recent URLs nor the journal.
6. Return to the named browser profile. Select **Clear cookies & cache** and verify logout after reload.
7. Disconnect the desktop. Sign in again and clear the same headless profile before the desktop acknowledges the first purge.
8. Confirm a new headless tab shows Guest. Check that the desktop partition remains unavailable until acknowledgment.

2026-12-19 · Local scope. A workspace, an OS profile and an incognito tab each retained isolation. Repeated clearing removed the account without a desktop.
