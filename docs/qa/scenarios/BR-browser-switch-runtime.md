---
id: BR-browser-switch-runtime
area: BR
title: Move a shared browser profile to headless Chromium
persona: Bruno
journey: J-integrated-browser
expected: Both tabs retain their IDs and the operator sees the storage warning before continuing.
entry_points: Electron Browser window; compozy browser runtime
qa_status: untested
bug_ids: BUG-20261219-browser-desktop-attach;BUG-20261219-browser-inspector
fix_status: fixed
retest_status: pending
fix_commits: f47e46421;04030535a
evidence: evidence/2026-12-19-integrated-browser/electron-start.png;evidence/2026-12-19-integrated-browser/switch-7.log;evidence/2026-12-19-integrated-browser/devtools-paused.png
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Browser UX · S3 · S4 · US-001 · US-009 · UT-011 · UT-018

1. Open two visible tabs with the same browser profile. Check the command palette appears above the page.
2. Open desktop DevTools. Confirm automation pauses and the navigation guard still blocks the denied fixture.
3. Close DevTools and confirm automation resumes.
4. Request a conflicting runtime for one tab. Expect `browser_profile_runtime_conflict`.
5. Switch to headless with `--scope profile`. Check both tab IDs and the local storage and IndexedDB warning.
6. Reconnect to the stream and confirm the test account remains available through cookies.
7. Open a fresh project tab in All projects with the desktop bridge connected.
8. Read the title and snapshot. Confirm that the Electron guest stays visible after the window manager saves its layout.
9. On a desktop tab, open DevTools, navigate, then close DevTools. Trigger a console message and a file chooser.
10. Confirm that automation receives both events. Verify that a reference from the previous document fails.
    - Repeat the DevTools cycle. Change the title and favicon. Confirm that both update without a page reload.
11. End one guest process. Confirm that only that page reconnects. Check both tab IDs and the desktop runtime.
12. Have an agent open a desktop tab in the active browser profile. Select it from the session Browser.
    Record the tab ID, session, group and position. Take control and confirm that the group stays the same.
13. Return control. Select a different page and focus the composer. Disconnect the desktop relay and restore connectivity.
    Check the active page, keyboard focus and window count. Recovery must not show the agent page or open another window.
14. Run `compozy browser get "$TAB_ID" -o json`. Compare the ID, runtime, `home_session_id`, group and position.
    Check `origin.creator_kind=agent`. Do not infer visibility from `origin.background`.
15. Close one tab. Confirm that it does not reopen after the next relay reconnect.
16. Download the same attachment twice from a desktop tab. Open **Downloads** in the toolbar. Check the progress of each file.
    - Select **Show in folder** beside a finished file. Confirm that Downloads contains the original and a numbered copy.
    - Interrupt a resumable transfer. Restore the connection. Check that the transfer completes with the same filename.
    - Interrupt a transfer that cannot resume. Check that the list shows the failure and that all saved files remain intact.
17. Open the sign-in popup. Confirm that it can send its result to the opener and cannot access protected origins.
18. Request full screen. Confirm that the app window retains its bounds.
19. On a fresh site, request clipboard access, full screen, pointer lock, camera and microphone access, and location access.
20. Check each prompt for the site origin and a plain action. Distinguish “copy text” from “read the clipboard”.
21. Open the same unused local port in separate desktop and headless profiles.
22. Run `compozy browser get "$TAB_ID" -o json` for each tab. Confirm both report `net::ERR_CONNECTION_REFUSED` in `load_error.code`.
23. Start a popup during a headless-to-desktop switch. Confirm that the switch completes and only the migrated tabs remain.
24. Interrupt a tab's event stream during a switch. Confirm that only working drivers report `ready` after rollback or commit.
25. Start another profile switch with three awake tabs and one sleeping tab. Keep the first tab open.
    As the operator, send a DELETE request for one awake sibling and the sleeping sibling during the switch.
26. Verify both requests succeed. Confirm that only the surviving tabs appear in `migrated_tabs`.
    Check the survivors' IDs and runtime. Reconnect and verify that neither closed tab returns.
    Repeat with a failed switch. Verify that the survivors keep the original runtime and both closes still hold.

## Profile and All Projects coverage

- Open a project tab and a User tab with Auto. Expect one runtime. Reject an agent switch across owners.
- Switch as the operator. Interrupt the daemon after the global commit. Restart and restore a dormant sibling.
- Confirm every sibling uses the committed runtime. Remove a project and confirm the other tab remains usable.

## Previous evidence

2026-12-19 · Local scope. DevTools paused automation. A new snapshot succeeded after the inspector closed. Two desktop guests kept their IDs and login after an explicit profile switch. The response warned about localStorage and IndexedDB.
