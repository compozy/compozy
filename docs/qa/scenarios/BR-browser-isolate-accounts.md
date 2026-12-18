---
id: BR-browser-isolate-accounts
area: BR
title: Keep browser accounts separate across workspaces and profiles
persona: Vera
journey: J-integrated-browser
expected: Only the original profile and workspace retain the test account until the operator clears it.
entry_points: Settings → Browser; Browser profile selector
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps:
---

Integrated Browser · S5 · US-005 · E2E-004

1. Create a named browser profile and sign in to the fixture.
2. Switch CompozyOS profiles in the same workspace. Confirm the fixture requests login.
3. Return to the original profile and change workspaces. Confirm the account remains absent.
4. Open an incognito tab. Confirm screenshot saves and journal exports return `browser_incognito_persistence_denied`.
5. Close the incognito tab. Check that its URL appears in neither recent URLs nor the journal.
6. Return to the named browser profile. Select **Clear cookies & cache** and verify logout after reload.
