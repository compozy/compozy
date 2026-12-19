---
id: BR-browser-switch-runtime
area: BR
title: Move a shared browser profile to headless Chromium
persona: Bruno
journey: J-integrated-browser
expected: Both tabs retain their IDs and the operator sees the storage warning before continuing.
entry_points: Electron Browser window; compozy browser runtime
qa_status: pass
bug_ids: BUG-20261219-browser-desktop-attach;BUG-20261219-browser-inspector
fix_status: fixed
retest_status: pass
fix_commits: f47e46421;04030535a
evidence: evidence/2026-12-19-integrated-browser/electron-start.png;evidence/2026-12-19-integrated-browser/switch-7.log;evidence/2026-12-19-integrated-browser/devtools-paused.png
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S4 · US-002 · US-021 · E2E-002

1. Open two visible tabs with the same browser profile. Check the command palette appears above the page.
2. Open desktop DevTools. Confirm automation pauses and the navigation guard still blocks the denied fixture.
3. Close DevTools and confirm automation resumes.
4. Request a conflicting runtime for one tab. Expect `browser_profile_runtime_conflict`.
5. Switch to headless with `--scope profile`. Check both tab IDs and the local storage and IndexedDB warning.
6. Reconnect to the stream and confirm the test account remains available through cookies.
7. Open a fresh project tab in All projects with the desktop bridge connected.
8. Read the title and snapshot. Confirm that the Electron guest stays visible after the window manager saves its layout.

2026-12-19 · Local scope. DevTools paused automation. A new snapshot succeeded after the inspector closed. Two desktop guests kept their IDs and login after an explicit profile switch. The response warned about localStorage and IndexedDB.
