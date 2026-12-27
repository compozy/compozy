---
id: BR-browser-close-tab
area: BR
title: Close a browser page with one action and reopen it
persona: Marina
journey: J-integrated-browser
expected: One action closes a page for good, with no question. A close that fails returns the page and offers Retry. The reopen shortcut returns the same page.
entry_points: Browser window, tab strip, Browser Start, keyboard
qa_status: pending
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: BR-browser-restore-window
---

Integrated Browser · US-007, US-009, US-010 · E2E-004, E2E-005

**Close**

1. Open three pages in one Browser. Record the tab IDs. Enter text in the form of the second page.
2. Close the first page with Command+W or Control+W. Verify that it closes at once, with no dialog and no toast.
3. Verify that the window shows the next page and that the second page keeps its form text.
4. Open Browser Start. Close a page with **Close tab** in its row. Verify the same result.
5. Close a page twice in quick succession. Verify one close and no error.
6. Repeat step 2 on each of these pages. Verify that each page closes at once:
   - a page that an agent controls
   - a page that a monitor watches
   - a page with a pending sign-in
   - a page that is asleep
   - a page that loads or changes its runtime
   - a page with a "leave site?" handler. On **This computer**, select **Leave** in its question.
     Repeat with DevTools open and edited text. Verify that DevTools closes and the question appears.
     Select **Stay**. Verify that the text remains and DevTools stays closed.
   - the last page of a persistent profile. Open DevTools and sign in to a site that uses a session cookie.
     Close the page with DevTools open. Open the same site in the streamed browser with that profile.
     Verify that the site still shows the signed-in account.
7. Verify that the next agent call returns `browser_tab_not_found` with the reason `closed_by_user`.
8. Verify that the monitor ends with `browser_closed` and that the sign-in request ends with `tab_closed`.
9. Select **Close idle tabs** on Start. Verify that only the pages that are asleep close.
10. Select **Close all** on Start. Verify that all pages close with no question.
11. Close the last page of a Browser with the keyboard. Verify that its window closes too.
12. Open two personal pages. Close the outer desktop tab and open Browser again. Confirm that both pages left the strip.
    Repeat with one pinned page and one agent page. Confirm that both stay open.
    Repeat with two views in a split. Close one view. Confirm that the other view keeps both pages.
    Reject the window close. Confirm that both pages remain and the client sends no page close request.
    Delay the first page's prompt for more than two seconds. Verify that no other page receives a close request.
    Select **Stay** in the restored window. Verify that all pages remain open.
    Disconnect the client before the prompt. Verify that the other pages remain open.
    Reconnect and repeat with a delayed prompt.
    Pin the page when the delayed prompt appears. Select **Leave**. Verify that the original document remains open.
    Repeat without a prompt. Verify that the tab leaves the catalog only after the late acknowledgment.
    Use a desktop guest without dialog support. Verify that closing the window keeps its live page.
    Add a leave handler to the first page. Close the window. Select **Stay**. Confirm that both pages remain.
    Repeat with **Leave**. Verify that both pages close.
    Drop the Leave reply after the first close commits. Verify that the second page stays open.
    Press Reopen. Verify that the first page returns if the closed list confirms its ID and lifetime.
    Fail the journal write after a close. Verify that the client warns once and does not repeat the close.
    Open another view during the prompt. Select **Leave**. Verify that the second page stays open.
    Open the same Browser from another client before the prompt window appears.
    Confirm that the prompt uses that window. Select **Leave**. Verify that the second page stays open.
    Pin the second page during the prompt and repeat.
    Verify that the pinned page stays open. Repeat with a hidden window and pin the page from another client.
    Close a window before the last part of the list loads. Verify that all eligible pages close.
    Interrupt the list request. Verify that all pages remain open and that Browser shows one error.
    Delay the list for a hidden window. Open and close another view of the same Browser before the response.
    Verify that both pages stay open. Repeat on a different computer. Verify that the original close continues.
    Delay the first page close. Open and close another view of the same Browser.
    Release the first response. Verify that the second page stays open.
    Delay the list beyond one second. Verify that a second window can close and that the original pages remain open.
    Pin the page with the prompt. Select **Leave**. Verify that the original page and its unsaved form text remain.
    Pin a popup that shares its opener's driver. Close the window. Verify that the popup and its opener remain.
    Pin a page after the list response. Verify that the daemon keeps that page and closes the other personal pages.
    Reopen before the request finishes. Verify that the window shows the pinned page and no older page returns.
    Open Browser again while the close is pending. Open a new page. Verify that the previous close keeps the new page.
    Use a computer without window close support. Verify that its pages stay open.
13. Open a read-only view. Verify that the keyboard shortcut sends no close request.

**Close from another place**

14. Close the visible page from an agent. Verify that the window stays open and shows the next page, or Start.
15. Open a link to that closed page. Verify that the window gives the close reason. Select **Reopen** and verify the same tab ID.
    With a second client on the same window, the page opens in the client where you selected **Reopen**.
    The other client shows **This page is in another window**.
16. Archive a session that has its own Browser. Verify that its window closes.
17. Open three pages. From the middle page, open a pop-up that closes itself. Stay on the pop-up until it closes.
    Verify that Browser selects the opener without a closure notice. Check the original order of all three tabs.
    Repeat with a pop-up that stays open. Close it with ×, then repeat with Command+W or Control+W.
    Repeat after closing the opener first. Verify that Browser selects the neighboring tab when the pop-up closes.
18. Block a pop-up navigation with a guard. Verify that Browser returns to the opener and shows the blocked address.
    Open the direct link to the closed pop-up. Verify that Browser explains the closure.

**Failure**

19. Return 500 for one close request. Verify that the page returns to its place with its form text.
20. Verify one error message with **Try again**. Restore the daemon. Select **Try again**. Verify that the page closes.
21. Return 500 again and dismiss the message. Verify that the page stays open and the message does not return.
22. Close many pages from Start and let some fail. Verify that only those pages return, with one message that gives the count.
23. Return 500 for the last page of a Browser. Verify that its window closes and a toast offers **Retry**.
24. Close a page that another client already closed. Verify that no error appears.
25. Disconnect a Remote Computer and close one of its pages. Verify one error message. Reconnect and select **Retry**.

**Reopen**

26. Close two pages. Focus the Browser window and press Command+Shift+T or Control+Shift+T twice.
27. Verify that the newest page returns first. Compare the tab ID, address, zoom, viewport, group and position of each page.
28. Verify that the form text does not return.
29. Close the last page and its window. Press the shortcut. Verify that the window and the page return.
    - Close an ordinary page. Then open only a private page. Close it and its window.
      Press the shortcut once. Verify that the Browser window returns on Start without the private page.
    - Press Reopen while Browser still closes. Close Settings. Verify that Browser returns first and the next shortcut restores Settings.
      Press Reopen again. Verify that no duplicate Browser appears.
    - Open two personal pages. Press Reopen while the first page closes.
      Verify that the first page returns and the second page stays open.
    - Close a window with three pages. Make the second page ask before it closes.
      Select **Stay** and press the shortcut. Verify that the first page returns in the same window.
      Repeat with **Leave**. Verify that the third page returns.
      Press Reopen while the prompt window opens. Verify that the first page returns.
      Select **Leave** and press Reopen again. Verify that the prompting page returns without another window restore.
      Repeat with a failed first Reopen request. Select **Stay** and press Reopen again.
      Verify that the first page returns in the prompt window. No other window opens.
      Repeat with **Leave**. Verify that Reopen retries the first page even after the second page closes.
    - Close two pages. Fail the second close and select **Retry**. After it succeeds, verify that Reopen restores the second page.
    - Refuse the first window restore. Repeat the shortcut. Verify that the window and its original page return together.
    - Close a Browser window. On another client, close Settings. Press Reopen twice on the first client.
      Verify that Settings returns first. Then verify that the Browser returns with its original page.
      Repeat with the second client restoring the Browser between attempts. Verify that no older window opens.
    - Interrupt the request to reopen a page. Repeat the shortcut. Verify that it restores the same page and no other window.
    - Drop the response after the daemon reopens a page. Repeat the shortcut. Verify that it selects the restored page.
      Repeat after another client closes and reopens that page again. Verify that the shortcut leaves the later page alone.
    - Close the restored page from another client during the retry list read. Verify that the shortcut does not select it.
    - Retry a page in the last slot of a full batch. Insert a lower tab ID before the second read.
      Verify that Browser uses the new cursor and selects the original page in the next batch.
    - Close the last page with the keyboard on an older computer without guarded closes. Verify that only the layout returns.
      Open **All tabs**. Select the page under **Recently closed**. Verify that the correct page returns.
    - Let another client close the last page first. Verify that the shortcut restores only the window.
    - Close two pages. Make one close fail. Verify that the shortcut restores the page that closed.
    - Close a personal page on another client. Verify that Reopen still selects the page that closed with this window.
    - Delay Reopen. On another client, reopen and close the same page. Verify that the first client leaves that page closed.
    - Select another page while Reopen waits. Verify that the selected page remains on screen.
      Verify that the original page returns in the background.
    - Close the last page and its window in one project. Switch to another project.
      Press the shortcut once. Verify that the Browser from the first project stays closed.
30. Close a page and reopen it at once. Wait 10 seconds. Verify that the page stays open.
31. Close a private page and press the shortcut. Verify that the next persistent page returns.
32. Focus an open Browser that has no page to return. Press the shortcut and verify that nothing changes.
33. Repeat steps 2, 19 and 26 on a Remote Computer and with a page in the desktop app.

**Tab strip**

34. Open three pages. Close the active page with **Close tab** (×) in its tab. Verify that the next page shows at once, with no dialog.
35. Point to a tab that is not active and select its ×. Verify that the page on screen does not change.
36. Click a tab that is not active with the middle button. Verify that only that page closes.
37. Pin a page and click it with the middle button. Verify that it stays. Select **Close** in its menu and verify that it closes.
38. Let two subagents open two pages each. Collapse one group with its name. Verify that it shows its name and its number of tabs, and that it stays collapsed after a reload.
39. Select **Close group** in the menu of the collapsed group. Verify that its two pages close and that the other tabs stay.
40. Press Command+Shift+T or Control+Shift+T. Verify that the last page of that group returns to its group, in the same color.
41. Return 500 for one page of a group and close the group. Verify that only this page returns to the group. Verify the message below the address bar.
42. Close all pages from the strip. Verify that Start shows and that the address field has the focus.
43. Open a read-only view. Verify that no tab has × and that **Close group** is disabled.

QA impact 2026-12-24: not walked. Open 31 tabs in two or more groups. The start page looks as it does
with 30 tabs: a hairline between two rows, compact group heads, and space above each later group.

**Project folder away**

QA impact 2026-12-24: the pages of a project no longer need its folder.

44. Open two pages in a project. Stop the daemon, rename the project folder, and start the daemon.
45. Read the log. Verify that it has no `Cannot reconcile browser tabs` and no `Browser profile migration remains pending.`
46. Select the project with **Folder not found** and open Browser. Verify that both pages are listed. Close one page.
47. Open Browser in All projects. Verify that the other page is listed. Read the browser journal of the project.
48. Use a browser tool from a session of that project. Verify that the call returns `permission_denied`.
49. Restore the folder name. Verify that only the open page is listed and that its address did not change.
