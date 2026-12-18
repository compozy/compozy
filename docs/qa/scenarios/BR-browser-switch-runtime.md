---
id: BR-browser-switch-runtime
area: BR
title: Move a shared browser profile to headless Chromium
persona: Bruno
journey: J-integrated-browser
expected: Both tabs retain their IDs and the operator sees the storage warning before continuing.
entry_points: Electron Browser window; compozy browser runtime
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps:
---

Integrated Browser · S4 · US-002 · US-021 · E2E-002

1. Open two visible tabs with the same browser profile. Check the command palette appears above the page.
2. Open desktop DevTools. Confirm automation pauses and the navigation guard still blocks the denied fixture.
3. Close DevTools and confirm automation resumes.
4. Request a conflicting runtime for one tab. Expect `browser_profile_runtime_conflict`.
5. Switch to headless with `--scope profile`. Check both tab IDs and the local storage and IndexedDB warning.
6. Reconnect to the stream and confirm the test account remains available through cookies.
