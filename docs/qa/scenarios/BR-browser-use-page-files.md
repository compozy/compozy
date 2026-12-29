---
id: BR-browser-use-page-files
area: BR
title: Complete a form and inspect its download on a streamed page
persona: Bruno
journey: J-integrated-browser
expected: The rotated page accepts an authorized upload and displays its PDF without exposing other files.
entry_points: Browser → Device Toolbar; file chooser
qa_status: untested
bug_ids: BUG-20261219-browser-dialog;BUG-20261219-browser-pdf
fix_status: fixed
retest_status: pass
fix_commits: d2261b1a0;65e229c31;65d385164;bd2e0e282;07214a251;0bf891ec4;fe5e7edb4
evidence: evidence/2026-12-19-integrated-browser/modalread.json;evidence/2026-12-19-integrated-browser/finalClick.json;evidence/2026-12-19-integrated-browser/finalAnswer.json;evidence/2026-12-19-integrated-browser/modalSequence.json;evidence/2026-12-19-integrated-browser/pdf-840-dark.png;evidence/2026-12-19-integrated-browser/pdf-downloads.txt;evidence/2026-12-19-integrated-browser/paused-action.json;evidence/2026-12-19-integrated-browser/pdf-reveal-light.png;evidence/2026-12-19-integrated-browser/pdf-reveal-dark.png
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S8 · US-006 · E2E-005 · UT-045
Browser UX · S9 · US-019 · E2E-009, E2E-014, E2E-015
Browser Quality · S8 · US-017, US-020 · E2E-009, E2E-012

1. Select the iPhone 14 Pro Max preset, rotate it and accept the fixture confirmation dialog.
2. Choose a 5 MiB test file. Verify the fixture reports its expected name and size.
3. Try a file above 50 MiB and a batch above 256 MiB. Check that neither reaches the fixture.
4. Have an agent reuse an expired chooser ID. Expect `browser_no_file_chooser`.
5. Download the fixture result and open its PDF in the streamed tab. Confirm the expected document appears.
6. Repeat the upload on a Remote Computer with permission to operate.
7. Trigger a confirmation with a Browser click. Check for `ok: false` and `dialog_pending: true` before the answer.
8. Dismiss the pending dialog. Verify that the next page action succeeds.
9. Open a confirmation on mouse down or key down. After an answer, verify one matching release.
10. Change the PDF zoom. Select **Download** and check the bytes. Select **Close PDF** and download a separate attachment.
11. Send key up before the answer. Check for one release after the answer.
12. Trigger a confirmation on the first click of a double-click. Verify that the second click does not run.
13. Release Enter, the mouse button and Shift during a dialog. Check the release order after the answer.

14. Open a PDF link. Verify that the document opens in the page area with no notice.
15. Select **Close PDF**, then reconnect the tab. Verify that the page stays visible.
16. Open the PDF again and navigate. Check that the PDF closes with its page.
17. Click a download link. Verify that the file saves once on your computer and that **Downloads** shows it.
    - Open the Browser beside a session. Wait for the page to fill its pane. Click the download link once.
      Verify one request for the file and one saved copy. Let the agent request the same file.
      Select **Save** for that file. Verify the second copy and exactly two requests to the site.
    - Reconnect the tab. Verify that the file does not save again.
    - On a streamed page, select links to a `.zip`, a `.docx` and a `.csv` file. Use a server that sends no `Content-Disposition` header.
      Verify that each file saves and that the page stays visible.
    - Start a slow download and select five more links. Open **Downloads**. Verify a progress bar for the first file
      and **Waiting to download** for the others. Reconnect the tab. Verify the same list.
    - Keep a file in transfer for 30 minutes with slow, continuous data. Check that it fails and the next file starts.
    - On Desktop, check the 30-minute limit message. Change the language and check the same row again.
      Close the tab during another transfer.
      Verify the notification gives the same reason in English and Brazilian Portuguese.
    - Stop the server during a download. Wait one minute. Verify the reason in the row and that the next file starts.
    - Use a test home with retained downloads near 20 GiB. Start two transfers in different projects.
      Verify that the total stays within the limit. Verify the storage error in English and Brazilian Portuguese.
    - Dismiss the rows and restart the daemon. Verify that the retained files still count.
      After the files expire and cleanup finishes, verify that another download succeeds.
    - Let an agent download two files. Verify that nothing saves until you select **Save**.
    - Check the toolbar count, file names and sizes. Save one and select **Clear list**.
18. Reconnect the tab. Verify that neither file returns and inline images do not appear as downloads.
19. Repeat the dialog and chooser steps on this computer. Submit twice and check for one result.
20. Widen the window around a fixed viewport. Open the fixture selector. Verify that the list stays beside the field.
21. Check the current and disabled options. Select another option in one click. Verify one change on the page.
    - On a streamed page, open the list again and let the page navigate. Verify that the list closes.
      Wait for the new page. Verify that the old list does not return.
22. Click a link that opens a new tab. Verify that Browser shows the new page without a question.
    - Use steps 40–43 for modified clicks and the middle mouse button on streamed pages.
    - With the current app and daemon, test a streamed page and **This computer**.
      Let each page request a pop-up without a click. Verify that the address field shows the blocked pop-up.
      Open the blocked address from the menu. Verify that one tab opens without a question.
    - With an older daemon that lacks `page_open`, check both prompts.
      - Request two streamed pop-ups. Start the first at `about:blank`. Select **Allow**.
        Verify the first child retains its tab ID and `window.opener`. Check for duplicates.
        Change only the opener's URL fragment. Select **Block** for the second pop-up. Verify only the second child closes.
      - On **This computer**, select **Block** for one pop-up and **Allow** for another.
        Verify that the opener stays open and one tab opens.
23. Transfer control during a prompt. Regain control and retry the same prompt. Verify that only one answer reaches the page.
24. Replace the document before you answer a second prompt. Verify that the old answer cannot reach the new page.
25. Open the file chooser on **This computer**. Verify one dialog and one file input.
26. Trigger a prompt while an agent drives. Select **Take control**. Verify **OK** appears only after the transfer.
27. Repeat with **Cancel** and Escape on both runtimes. Verify one response per prompt and no visible session ID.
28. Trigger an alert. Check for **OK** only. Trigger a navigation warning. Test **Stay** and **Leave** separately.
29. Request HTTP authentication from another host. Check that the sign-in title names the host that requested credentials.
    - Sign in as `staging` on `staging.example.org`. Reopen the tab and verify the exact address.
30. Repeat step 29 on **This computer**. Verify that the credentials form opens above the page.
    - Verify that you can see and click each control of the form, and that the form dims its window only.
    - Put the window in a split and resize it with the form open. Verify that the form stays on its window.
    - Select another tab of the desktop. Verify that the form hides with its window and returns with it.
    - Select **Reload** with the keyboard and send an incorrect password. Verify that an empty form opens and holds the focus.
      Press Tab and type the correct username and password. Verify that all the text goes into the form.
      Send it. Verify that the focus returns to the **Reload** button.
    - Select **Cancel**, then select **Reload** with the pointer. Enter an incorrect password and click **Sign in** one time.
      Verify that the server receives the credentials and that an empty form opens.
      With the form open, click and scroll on the page below it. Verify that the page gets no input.
    - Have an agent open the page. Select **Take control** with the form open. Verify that control changes at once.
    - Enter a wrong password. Verify that an empty form opens again.
    - Enter the correct password. Verify that the page loads in the same tab.
      Search the daemon logs and the tab events for the username and the password. Expect no result.
    - Open the find bar, then select **Leave** for a page with a leave question. Verify that you can see
      the find bar and the notice above the page, and that the page accepts a click beside them.
    - Request the page again without the saved credentials and select **Cancel**. Verify the 401 content of the site.
    - Let the form expire after five minutes. Reload and sign in. Verify that the expired answer cannot affect the new form.
    - Navigate away during sign-in. Return to the site and verify that a new form opens.
    - Close the tab with the form open. Verify that the tab closes.
    - Edit a form on a page with a `beforeunload` handler. Submit it and select **Leave**.
      Verify that the server receives nothing and that the notice asks you to repeat the action.
      Submit it again within 30 seconds. Verify one request with the original method and body, and no second question.
    - Repeat with a typed address, **Back** and **Reload**. Verify that **Leave** continues each one without a notice.
    - On **This computer**, select **Reload** on a page. Verify that only the page loads again. The windows and the other tabs of CompozyOS stay as they are.
    - On **This computer**, submit a form with `POST` and select **Reload** on the result. Verify that the server receives one `GET` for that address and no second `POST`.
    - On **This computer**, edit the form and close the tab with ×. Expect the tab to return with the **Leave this page?** question.
      Select **Stay**. Verify that the tab keeps your text. Close it again and select **Leave**.
      Verify that the tab closes one time and that **Reopen closed tab** finds it.
    - Close the tab of a page without a `beforeunload` handler. Verify that it closes at once, without a question.
    - Repeat the edit and select **Close all** on Start. Verify that the tab closes without a question.
    - Accept the **Leave** question of the form and of the reload with the HTTP API. Expect `leave: "repeat_action"` for the form and `leave: "continued"` for the reload.
31. Refuse a streamed answer and keep the same dialog ID. Verify the error, then retry without reloading the page.
32. Select a file. Open the same chooser again and select **Cancel**. Verify that the previous file remains selected.
33. Verify that cancellation sends one `cancel` event and no `input` or `change` events to the page.
34. Accept a streamed answer. Delay the dialog event by 200 ms. Verify that no refusal appears before the dialog closes.
35. Change only the next prompt's default response. Verify the new value and no refusal.
36. Omit the dialog ID or document generation. Verify that Browser blocks answers until **Refresh** retrieves an identified request.
37. Replace a streamed sign-in request while its answer is in transit. Verify that the replacement receives no credentials.
38. On **This computer**, trigger a file chooser and a prompt separately. Verify both appear without a manual refresh.
    - Answer a `prompt()` of the page with a text, then with an empty text, then with **Cancel**.
      Verify that the page receives the text, an empty string and `null`.
    - Repeat the first answer for a `prompt()` in an iframe of the same origin.
      Click a button inside the frame. Verify that only one dialog opens and the frame receives the answer.
      Use an iframe of the HTML and one that a script adds and reads before it loads. Repeat after the iframe reloads.
39. Hide the window. Trigger another prompt and reopen the window. Verify that the prompt appears and control stays unchanged.

**Links, selection and downloads on streamed pages**

For steps 40–42, open a source tab and a second tab in the same group. Select the source tab.
Test each link in turn. Use a normal link, a link with `target="_blank" rel="noopener"` and a link inside an iframe.
After each click, verify exactly one new tab between the source and the second tab.
Check its address and confirm that the source stays selected. Close the new tab before the next click.

40. On macOS, hold Command and click each link.
41. On Windows and Linux, hold Control and click each link.
42. Click each link with the middle mouse button.
    - Repeat steps 40–42 on **This computer**. Start each step on a page that you did not click before.
    - Verify that the first click also opens a new tab and that the source stays on its page.
43. Right-click a link on the streamed page. Repeat on **This computer** with the desktop app zoom above 100%.
    - Verify that the same Browser menu opens at the pointer. Check **Copy link address** against the target URL.
    - Right-click the link again. Select **Open in new tab**. Verify the URL and confirm the source stays selected.
    - On macOS, hold Control and click a link. Verify the page menu opens without a new tab.
    - On **This computer**, open a site that handles the right-click itself. Verify that no second menu appears.
44. Open an address that calls `window.open` during load. Wait for the page to become ready.
    - Verify that the address field shows the blocked pop-up and that no child tab opened.
    - Select the blocked address from the menu and verify that the page opens.
45. Double-click a word in a paragraph. Copy the selection and verify that it contains only that word.
46. Triple-click the same paragraph. Copy the selection and verify that it contains the entire paragraph.
    - On **This computer**, right-click the selection and select **Copy**. Check the clipboard.
    - Right-click a text field and select **Paste**. Verify the text in the field.
    - On **This computer**, click a button that opens a window with an opener. Let that window copy text without a click.
      Verify that the clipboard stays unchanged. Then click the copy button in that window and check the clipboard.
47. Click a download link. Verify that the tab stops showing the loading icon and the original page stays visible.

**Agent input while you type**

48. On **This computer**, type in the app while an agent starts a fill. Verify that a refused action sends no input to the page.
49. Start to type during a fill. Verify that the app receives your first key and the page receives no more text.

2026-12-19 · Local scope. Both dialog answers worked. A 5 MiB upload succeeded. Stale and oversized uploads failed. The PDF preview and both downloads matched. No remote upload.
