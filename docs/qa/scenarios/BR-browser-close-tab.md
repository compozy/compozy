---
id: BR-browser-close-tab
area: BR
title: Close the last view of a browser tab
persona: Marina
journey: J-integrated-browser
expected: Personal tabs close with their last view. Shared work continues until the operator explicitly closes it.
entry_points: Browser window, window menu, keyboard
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: BR-browser-restore-window
---

1. Open two pages in one browser profile. Record both tab IDs.
2. Close one window with its tab strip button. Check Browser and request the closed tab by ID.
3. Verify that the closed tab is absent and the other page retains its form data.
4. Repeat with the window toolbar, **Close tab**, and Command+W or Control+W.
5. Open two views of one page. Close one view. Confirm that the other still accepts input.
6. Close a split group. Verify one close request per eligible page.
7. Repeat while an agent drives, during sign-in, and with a background task. Verify that each page remains available.
8. Select **Close anyway** for a page you can close. Check that only that page closes.
9. Close a read-only view. Verify that the server receives no delete request.
10. Fail a close request. Check that the window stays open. Retry after recovery.
11. Switch workspaces and profiles. Check that neither operation closes the original page.
12. Close a page from an agent. Check the reason, then select **Reopen**.
13. Repeat on a Remote Computer and with a local native tab.
14. Open a popup that closes itself. Verify that only the popup disappears, without a closure notice.
15. Block a popup navigation with a guard. Verify that Browser explains why the popup closed.
16. Restart the daemon with a saved background tab. Check the **Dormant** label on the tab and in its window.
17. Close the window. Verify that the page stays dormant. Select **Close anyway** and verify deletion without a page load.
18. Repeat with another dormant tab. Select **Reopen** and verify that the page retains its original tab ID.
19. Revoke access or remove a tab. Verify that a 403 or 404 from the initial GET permits window closure.
20. Disconnect the remote computer. Select **Close window only**. Reconnect and verify that the page remains available.
21. Close a split with one slow page. Verify concurrent requests and a progress notice until the last response.
22. Return 401 or 500 for the tab GET or DELETE. Verify that the window stays open.
23. Select **Close window only**. Verify that the window closes without another DELETE.
24. Repeat with a 409 response. Verify that the window stays open and the notice has no close action.
25. Close the last window while the tab connects or switches runtimes. Verify that the window stays open.
26. Retry when the tab is ready. Verify that the page and the window close together.
27. Start a runtime switch after the initial GET returns `ready`. Send the DELETE during the switch.
28. Verify that a 409 keeps the window open. Retry after migration and verify that the tab closes.
    Repeat the switch. Simulate a 404 from DELETE and check the next GET.
29. If the tab is switching or ready, verify the window stays open. Only an explicit retry sends another DELETE.
30. Repeat with a tab that another user closed. Verify that a second 404 from GET permits window closure.
31. Close an unclaimed native tab. Press a key during cookie export and force the export to fail.
32. Verify that the window stays open and the page receives no queued key.
33. Without a reload, run **Find** and close the search bar. Press a button on the page.
34. Verify that the search succeeds and the page registers exactly one press.
