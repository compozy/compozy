---
id: BR-browser-keyboard-shortcuts
area: BR
title: Use CompozyOS and page shortcuts while a page has the focus
persona: Marina
journey: J-integrated-browser
expected: Tab, window and desktop shortcuts work from a page. Other shortcuts go to the page first and to CompozyOS only when the page does not use them. Editing keys always reach the page. Command+R never reloads CompozyOS.
entry_points: Browser window, This computer, streamed page, Browser Start, Settings › Shortcuts, keyboard
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: BR-browser-close-tab
---

Browser UX · S10 · US-020 · UT-023, E2E-010

Run the scenario on a streamed page and on **This computer** in the current desktop app.
Use Control in place of Command on Windows and Linux. Some web browsers keep Control+T, Control+W and Control+Tab for themselves.
Verify that such a key does nothing new.

**Shortcuts of CompozyOS**

1. Open two pages in one Browser. Select a text field in the first page.
2. Press Command+T. Verify that Start opens in the same Browser and the desktop tab count stays the same.
   - Type `orders` without a click. Verify that the address field contains `orders`.
   - Verify that the previous page received no text.
   - Return to the page. Click in an iframe from another site and repeat this step.
3. Press Command+T again on Start. Verify that the address field keeps the focus and its text.
4. Return to the page and click it. Press Command+W, then Command+Shift+T. Verify that the page closes and returns.
5. On a Mac, press Option+Command+Right and Option+Command+Left. Verify the next and the previous page, also from Start.
   - Open one page in a project and one in **User**. Open Browser from the dock in **All projects**.
   - On Start, press Option+Command+Right. Verify that the first tab opens in the Browser of its project or **User**.
   - Return to Start in **All projects**. Press Option+Command+Left. Verify the same behavior for the last tab.
   - Verify that neither shortcut asks you to select the owner.
6. Press Command+1 and Control+Tab. Verify that they select desktop tabs, not pages.

**Page first**

7. Open a page that does not use Command+K. Click it and press Command+K. Verify that the command palette opens one time.
8. Open a page with its own Command+K. Click it and press Command+K. Verify that only the page reacts.
9. Repeat steps 7 and 8 with a text field in an iframe from another site.
   Verify that the first click puts the cursor in the field.
   Verify that the palette opens once only when the frame does not use Command+K.
   Select another page and return. Verify that the frame responds to the pointer and to the first click.
10. Press Command+K and navigate the page at once. Verify that no command runs on the new page.
11. Show the same streamed page in a second client. Check for **This page is in another window**.
    Press Command+K in the first one. Verify that the palette opens only there.

**First click from a web client**

- Open a page with two buttons in **This computer**. Open the same page in a smaller web client.
- When the web client shows the page and accepts input, click the second button once.
- Verify that only the second button responds. Verify that the desktop page keeps its size.

**Editing keys**

12. In a text field of the page, use copy, cut, paste, undo and select all. Verify that each one changes only the field.
    On a streamed page, repeat copy, cut, paste, select all, undo and redo. On a Mac, also use Option+Left, Command+Left and Option+Delete.
    Verify that each one does the action of your system, also when the page runs on a computer with another system.
    Copy 20 KiB with a site button. Verify that the local clipboard contains the full text.
    Copy more than 64 KiB. Verify that a size notice appears and the previous clipboard text stays intact.
    Hold an arrow key. Verify that the cursor continues to move until you release the key.
    Type with the numeric keypad and with the right Shift key. Verify that the page receives the correct text.
13. In a rich text editor of the page, press Command+B. Verify that the text becomes bold and that the sidebar does not change.

**Reload**

14. Press Command+R on a live page. Verify that the page loads again.
15. Press Command+R on Start, on a page that is asleep and on an error view. Verify that CompozyOS does not reload.

**Changed shortcut**

16. In Settings › Shortcuts, change **Command palette** to Command+J. Do not reload. Click the page of step 7.
17. Press Command+J and verify the palette. Press Command+K and verify that only the page receives it.
18. Restore the default shortcut.

## Return to the page after Find

- Focus a text field on a page. Open Find with Command+F or Control+F and press Escape.
- Type a character. Verify that it appears in the original text field.
- Open Find from the toolbar. Close it and verify that focus returns to the toolbar.
