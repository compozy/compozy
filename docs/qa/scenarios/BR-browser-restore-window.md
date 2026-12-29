---
id: BR-browser-restore-window
area: BR
title: Return to a workspace page after a restart
persona: Bruno
journey: J-integrated-browser
expected: The same workspace page returns with its viewport, zoom and appearance while sibling tabs remain independent.
entry_points: Browser dock item; session header
qa_status: untested
bug_ids: BUG-20261219-browser-global-restart;BUG-20261219-browser-display;BUG-20261224-browser-back-first-page;BUG-20261224-browser-cookie-window
fix_status: fixed
retest_status: pending
fix_commits: d2261b1a0;328e9537e;07214a251;bd2e0e282;fe5e7edb4
evidence: evidence/2026-12-19-integrated-browser/restored-dark.png;evidence/2026-12-19-integrated-browser/finalRestore.json;evidence/2026-12-19-integrated-browser/finalSibling.json;evidence/2026-12-19-integrated-browser/long-title.png;evidence/2026-12-19-integrated-browser/electron-browser.png;evidence/2026-12-19-integrated-browser/navigation-recovery.json;evidence/2026-12-19-integrated-browser/fixed-collision.png
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Browser UX · S5 · US-005 · US-026 · E2E-011

## Upgrade a saved layout

1. In v0.8.14, save five Browser windows on one desktop. Use two ordinary windows for the same Browser.
2. Pin the third window, put the fourth in a split and open Journal in the fifth.
3. Record page IDs and addresses. Activate the first ordinary window. Save the layout and upgrade.
4. Confirm the active window remains. Check both ordinary pages in its tab strip.
   Use Back to reach the other page.
5. Check the pinned window, split and Journal. Verify that each keeps its position.
6. Repeat with neither ordinary window active. Expect the window with the most recently used page.
7. Repeat with another desktop. Confirm that each desktop retains its own Browser window.
8. Verify that session pages appear in their creator groups. Open the workspace Browser and compare its tabs.
9. Leave the unused persistent pages hidden past `idle_tab_timeout`. Verify that they remain listed as **Asleep**.
10. Restart again. Check the same tab IDs, groups and window count. Select one sleeping tab and verify its address.
11. Use Back, Undo and Reopen window on saved history entries. Verify each Browser opens in its original workspace.
12. Unpin the pinned window and remove the split. Restart again. Confirm that both windows remain.

## Restore a page and its display settings

1. Open Browser from the dock. Inspect recent addresses and the workspace tabs.
2. Open **Browser** from a session. Load the local fixture in the split and search with Cmd+F or Ctrl+F.
3. Set a viewport, dark appearance and zoom. Open another tab in the same workspace.
4. Try an unreachable URL and a blocked scheme there. Return to the fixture after each error.
5. Restart the daemon and focus the original window. Compare its URL and display settings.
6. Select **×** on the sibling tab. Verify that only that page closes and the first page still responds.
7. Repeat from All projects with a project tab and a separate Browser start window.
8. Restart with both windows open. Confirm the original project tab still responds.
9. Hover over a truncated page title. Read its full text in the tooltip.
10. Check that the address row follows the tab strip. Select **Close window** in the window header.
    Verify that the window closes. Open **Browser** again from the session. Check that all tabs keep their IDs.
11. At 566 pixels, check both controls before you click or scroll.
    **More** must fit in the toolbar. **Close window** must fit in the window header.
12. Click the center of More. The menu must open and the page must remain visible.
13. In the desktop app, select Auto and open a visible page with a new browser profile.
14. Enter unsaved text. Record the tab ID, runtime, scroll position and `performance.timeOrigin`.
15. Switch tabs, move the pane into a split, and move it to another window.
16. Confirm that the recorded values and unsaved text remain unchanged.
17. Restart the desktop app with the page selected. Expect the page to respond or **Tab unavailable** with **Retry**.
    If the page is unavailable, select **Retry**. Confirm that the same tab responds.
    Verify that the restored page uses the desktop runtime and the same browser profile.
18. Repeat with a remote viewer. Confirm that the remote viewer cannot activate a desktop guest on its own.
   - Restart with a saved desktop tab. Connect the desktop relay before a local viewer opens the tab.
   - Request the tab remotely with browser read access. Expect HTTP 403 and no new desktop guest.
   - Open a headless tab in the same profile. Confirm that the remote request can use it.
   - Close the last headless tab. Immediately open the saved tab in the local desktop app.
   - Verify the same tab ID opens on desktop after the headless driver stops. Restart and check the runtime again.
19. Open a streamed tab in Fill mode. Take control and enter unsaved text.
20. Open the same tab in a second window as the same operator. Keep both windows visible.
21. Confirm the second window shows **This page is in another window** and **Show here**. Switch focus twice.
22. Wait past `human_control_timeout`. Confirm that control expires without a reconnect or another ticket request.
    Take control in the first window again. Verify that it accepts input.
23. Resize the second window and select **Show here**. Confirm the page fits once and retains the text and control.
24. Confirm the first window shows the same message and button. Focus it and verify that the stream stays put.
25. Select **Show here** in the first window. Confirm the same page returns without a reload.

## Profile and All Projects coverage

- Focus a project. Switch to All Projects and open Browser from the dock. Expect Start without a workspace parameter.
- Restore a global layout with old workspace pins on Start and Journal. Confirm both pins disappear.
- Enter an address in Start. Check that the same window shows the User page without a split or a second desktop tab.
  Close the outer tab. Open Browser again. Confirm that the personal page left the list.
- Select a project page from All Projects. Check that the window retains its ID and the route names the project.
  Repeat with an existing project window. Confirm that Browser selects that window without a duplicate.
- Close All Projects Start without a selection. Confirm that the pages keep their owners and remain open.
  Repeat with an explicit split. Confirm that each view keeps its selected page.
- Compare project badges, dev servers and Journal entries with both projects and User. Test a second page and an unavailable store.

## Previous evidence

2026-12-19 · Local scope. All projects and project windows survived restart. The sibling retained its defaults. The same tab recovered after a connection refusal and a blocked scheme. No linked session split.

## Check the first page of a streamed tab

1. Open a fixture address in a new streamed tab from Start. Verify that **Back** is unavailable.
2. Repeat with the HTTP API, `compozy browser open` and `compozy__browser_open`. Use a new tab each time.
3. Open a popup with a destination URL. Verify that **Back** is unavailable on its first page.
4. Visit a second page in the original tab. Select **Back**. Verify that the first address returns and **Back** becomes unavailable.
   Repeat with a second page that loads an image indefinitely. Select **Stop** before **Back**.
5. Restart the daemon. Verify that **Forward** opens the second page and **Back** returns only to the first address.
6. Open `about:blank` explicitly in a new streamed tab. Visit the fixture. Verify that **Back** returns to `about:blank`.

## Restore a page position

1. Visit three addresses. Verify that **Back** is unavailable at the first address.
   Submit a form on the second page. Record the request count.
2. Scroll 800 pixels. Let the tab sleep. Open it again.
3. Check the scroll position within five pixels. Confirm that the form request count did not change.
4. Select **Back** twice, then **Forward** twice. Continue as soon as each address appears.
   Verify that the pages appear in order 2, 1, 2, 3. Check for extra blank pages and repeated form submissions.
5. Select **Back** once. Restart the daemon. Verify that both directions still work.
6. Visit another address. Confirm that **Forward** is unavailable.
7. Let the tab sleep. Change the content of the page on the server. Open the tab again.
   Verify that the page shows the new content.
8. Repeat with an Incognito tab. Verify that it closes at the idle limit and stays closed after restart.
9. Repeat steps 1 to 7 in the desktop app with a page on **This computer**. Restart the app and the daemon in step 5.

## Restore a native session

1. Start the app with an empty cookie jar and a saved session cookie. Wake a protected tab.
2. Confirm that the first request includes the session cookie.
3. Open a new page that requires HTTP authentication. Answer the prompt while the page loads.
4. Restart the app. Wake that page with an empty authentication cache. Cancel the prompt and check the 401 response.
5. Wake a saved page whose server never replies. Select **Stop**. Verify that loading ends.
6. Wake that page again. Enter another address before the server replies. Verify that the new page opens and stays.
7. Wake that page again and close its tab. Verify that the tab closes.
8. Open DevTools for one page and keep it open. Wake a second saved page. Verify that the second page opens.

## Remove a workspace

1. Open a persistent tab in a temporary workspace. Remove that workspace while the page is open.
2. Confirm that the driver closes. Open a page in another workspace with the same profile. Verify that its login remains available.

## Quit immediately after sign-in

1. On **This computer**, use a test site that reports whether the request has the latest session cookie.
2. Sign in again. Quit the app within one second. Stop the daemon.
3. Restart both. Verify that the first request has the latest cookie. Do not record cookie values.
4. Repeat with the daemon first. Repeat with a close of the last tab.
5. Repeat with an unresponsive guest. Verify that the app quits after a bounded wait.
