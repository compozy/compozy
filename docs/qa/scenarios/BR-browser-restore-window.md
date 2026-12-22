---
id: BR-browser-restore-window
area: BR
title: Return to a workspace page after a restart
persona: Bruno
journey: J-integrated-browser
expected: The same workspace page returns with its viewport, zoom and appearance while sibling tabs remain independent.
entry_points: Browser dock item; session header
qa_status: pending
bug_ids: BUG-20261219-browser-global-restart;BUG-20261219-browser-display
fix_status: fixed
retest_status: pending
fix_commits: d2261b1a0;328e9537e;07214a251;bd2e0e282;fe5e7edb4
evidence: evidence/2026-12-19-integrated-browser/restored-dark.png;evidence/2026-12-19-integrated-browser/finalRestore.json;evidence/2026-12-19-integrated-browser/finalSibling.json;evidence/2026-12-19-integrated-browser/long-title.png;evidence/2026-12-19-integrated-browser/electron-browser.png;evidence/2026-12-19-integrated-browser/navigation-recovery.json;evidence/2026-12-19-integrated-browser/fixed-collision.png
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S2 · US-001 · E2E-001

1. Open Browser from the dock. Inspect recent URLs and live tabs.
2. Use the session header to open a split. Load the local fixture and search with Cmd+F or Ctrl+F.
3. Set a viewport, dark appearance and zoom. Open another tab in the same workspace.
4. Try an unreachable URL and a blocked scheme there. Return to the fixture after each error.
5. Restart the daemon and focus the original window. Compare its URL and display settings.
6. Close the sibling tab. Confirm the first page still responds.
7. Repeat from All projects with a project tab and a separate Browser start window.
8. Restart with both windows open. Confirm the original project tab still responds.
9. Hover over a truncated page title. Read its full text in the tooltip.
10. Check that the address row follows the tab strip. Select Close window after More and verify the correct page closes.
11. At 566 pixels, verify that More and Close fit inside the toolbar before any click or scroll.
12. Click the center of More. The menu must open and the page must remain visible.
13. In the desktop app, select Auto and open a visible page with a new browser profile.
14. Enter unsaved text. Record the tab ID, runtime, scroll position and `performance.timeOrigin`.
15. Switch tabs, move the pane into a split, and move it to another window.
16. Confirm that the recorded values and unsaved text remain unchanged.
17. Restart the desktop app. Confirm that the restored page uses the desktop runtime and the same browser profile.
18. Repeat with a remote viewer. Confirm that the remote viewer cannot activate a desktop guest on its own.
   - Restart with a saved desktop tab. Connect the desktop relay before a local viewer opens the tab.
   - Request the tab remotely with browser read access. Expect HTTP 403 and no new desktop guest.
   - Open a headless tab in the same profile. Confirm that the remote request can use it.
19. Open a streamed tab in Fill mode. Take control and enter unsaved text.
20. Open the same tab in a second window as the same operator. Keep both windows visible.
21. Confirm the second window shows **This page is in another window** and **Show here**. Switch focus twice.
22. Wait 30 seconds. Confirm no additional ticket requests and no reconnect indicator. The first window still accepts input.
23. Resize the second window and select **Show here**. Confirm the page fits once and retains the text and control.
24. Confirm the first window shows the same message and button. Focus it and verify that the stream stays put.
25. Select **Show here** in the first window. Confirm the same page returns without a reload.

## Profile and All Projects coverage

- Focus a project. Switch to All Projects and open Browser from the dock. Expect Start without a workspace parameter.
- Restore a global layout with old workspace pins on Start and Journal. Confirm both pins disappear.
- Verify project and User tab routes retain their owners. Close each window and check the correct tab.
- Compare project badges, dev servers and Journal entries with both projects and User. Test a second page and an unavailable store.

## Previous evidence

2026-12-19 · Local scope. All projects and project windows survived restart. The sibling retained its defaults. The same tab recovered after a connection refusal and a blocked scheme. No linked session split.
