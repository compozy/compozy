---
id: BR-browser-take-control
area: BR
title: Interrupt an agent action and return control
persona: Marina
journey: J-integrated-browser
expected: The operator can inspect a page without interrupting the agent and let control expire after taking it.
entry_points: Browser window; agent session
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Browser UX · S8 · US-014 · US-015 · E2E-007

## Inspect the page and interrupt input

1. Open a streamed fixture. Watch an agent move the cursor and start a drag.
   Keep the annotation panel closed. Verify that the toolbar and cursor show the same session title.
   Repeat with a session without a title, and have its agent request a sign-in. Verify that the toolbar, the tab group
   and the sign-in strip show the agent name during a call and between calls.
2. Click during the drag. Verify that **Take control** appears at the pointer. Type a character.
   Check that the agent still controls the page. The fixture must receive neither the click nor the character.
3. Select **Take control**. Verify the drag stops and the agent receives `browser_control_lost`.
   Check that the toolbar shows **You have control** and **Return to agent**.
   Record the size and position of the page before step 1. Verify that they are the same after steps 1, 3, 4 and 11.
   Repeat at display densities 1 and 2. Check that text stays sharp and the page origin stays fixed.
   Verify a second session can read the page but cannot send input.
4. Select **Return to agent**. Confirm the owner becomes unclaimed.
5. Have the agent obtain fresh references and perform one new action. Verify only that action reaches the page.
6. Open a free page. Move the pointer, then press once. Only the press can take control.
7. Repeat with **Take control** while an agent drives. Verify the page receives keyboard focus.
8. Connect a viewer with read access. Verify that clicks and shortcuts cannot change the page.
   Select **All profiles** while the agent moves the cursor. Verify that the cursor still shows the session title.
   Verify that Browser reads no session catalog. Return to the original profile.
9. Use both themes and two split panes. Check shortcut routing and focus after Escape.
10. Fail one tab refresh. Verify that the page, scroll position and address draft survive recovery.
11. Take control of a free page. Select **More**, then **Release control**. Verify that control is unclaimed.
12. Open DevTools on an unclaimed native tab. Close DevTools and verify that the same page accepts input.
13. On a free page, search with **Find**. Move between matches. Close the bar and verify the highlight disappears.
14. Verify the tab remains unclaimed and the search creates no journal entry.
15. While the agent controls a streamed page, scroll with the wheel, use Find, change zoom and copy selected text.
    Verify that each action works. Check that the agent retains control and its next action succeeds.
16. Open a streamed fixture with a text field and a button that blocks on `mousedown` for 1.5 seconds.
    Enter text without saving it. Connect a second viewer with read access.
    Have the agent press the button. Select **Take control** during the press.
    Record the owner and epoch before the request, during the wait and after the reply from Chromium.
    Check that `draining` returns to `false` in the transfer epoch. Use an operator click to read the unsaved text.
    Verify that both viewers stay connected and show the operator in control when the page responds.
    Check that the page keeps its text without a reload. Verify one release and no later agent input.
    Verify that the operator gets the full idle period after recovery. Repeat with 250 ms and with no delay.

## Let an agent work in a hidden page of the desktop app

1. Open a page on **This computer** with a button, a text field and a frame of another site.
   Let an agent click the button 5 times. Record the time of each click.
2. Select a different tab of Browser, so that the page is hidden. Have the agent click the button 10 times.
   Verify that each click succeeds. Verify that a click takes about the same time as in step 1.
3. Have the agent take a screenshot of the hidden page. Verify that it gets an image of the page.
4. Have the agent type a long text. Stop its turn during the input. Have a second agent take control immediately.
   Verify that the second agent gets control in less than 3 seconds and that no error reports a failed release.
5. Show the page again. Verify that it has no pressed key or button and that it accepts your input.
   Click in the frame of another site. Verify that the frame gets the click.

Run this scenario on Linux and on macOS. The desktop E2E test
`lets an agent work at full speed in a hidden page, and keeps the pointer of its frame` also checks
that the hidden page draws at a low rate when no agent uses it.

## Follow the agent pointer

1. Open a streamed page. Have the agent hover, click, drag and scroll at specific points.
2. Check the session title and position at each point, including the end of the drag.
3. Capture an agent screenshot. Verify that only the viewer shows the pointer and title.
4. Take control and click. Verify that the agent pointer disappears and stays hidden.
5. Repeat with reduced motion and on **This computer**. Close the tab and check that the pointer disappears.

## Find text on a streamed page

1. Open a scrollable streamed page with `apple banana apple`. Select **More**, then **Find on page**.
2. Enter `apple`. Check that the first match has a visible highlight at **1/2**.
3. Press Enter. Verify that only the second match has a highlight at **2/2**.
   Press Command+G, then Command+Shift+G (Control off macOS). Verify **1/2**, then **2/2**.
   Verify that the browser that shows CompozyOS does not open its own find bar.
4. Scroll, zoom and resize the pane. Verify that the highlight stays on the same word after each change.
5. Change the query to `banana`. Verify that the previous highlight disappears immediately.
6. Close Find. Check that the highlight disappears. Repeat the search and navigate to another document.
7. Check that the new document has no highlight. Repeat on **This computer** to verify the native highlight.

## Read the control state in the toolbar

1. Let an agent take control. Move the pointer over its name in the toolbar.
   Verify that the tooltip says **You can scroll, find, zoom and copy.**
2. Make the window narrow. Verify that the name becomes shorter, then an icon. **Take control** keeps its label.
   At 390 px, verify that the address takes the space of Back, Forward and Reload while the agent has control.
   Take control and verify that Back and Reload come back and that Forward is in the **More** menu.
3. Take control while a second agent waits. Verify that the toolbar shows the number of agents that wait.
4. Connect a viewer with read access. Verify that it shows **You can view this page only** and no action.
5. Start a sign-in request, then open DevTools. Verify that each one shows a strip above the page.
6. With a screen reader, change control one time. Verify that it reads the change one time.

## Load a slow page and search from the address field

1. Open a page with an image that never answers. Verify that the page is visible and accepts clicks.
2. After 10 seconds, verify that the toolbar shows **Still loading** with the host and **Stop**. The page must not move.
   Verify that a thin progress line is visible at the top edge of the page. Repeat this check on **This computer**.
3. Select **Stop**. Verify that the page keeps its content and that the bar goes away.
   Select **Reload** in the menu of the tab and wait 35 seconds. Verify that no error message appears.
4. Load a page that answers in less than 200 ms. Verify that no bar appears.
5. Open a tab with the title "React docs". In a different tab, type `react` and press Enter. Verify that the browser searches.
6. Visit `github.com`. Type `git`. Verify that the field shows the rest of the host as selected text.
   Press Backspace. Verify that the search is the first suggestion.
7. Type with an IME. Press Enter to end the composition. Verify that no page opens.

### Open a new tab before the first byte

1. Open a new tab for a server that accepts the connection but sends no data.
2. Verify that the address appears immediately. After 10 seconds, check **Still loading** and select **Stop**.
3. Repeat with `compozy browser open "$URL" --readiness none -o json`. Check the URL, `loading: true` and a nonzero `navigation_id`.
4. Repeat without the flag. After 30 seconds, verify that the command returns the loading tab without HTTP 504.
5. Release the response. Verify one tab, one history entry and one open operation in the journal.
6. Repeat with a page that sends the document but never completes an image. Verify that the page accepts clicks.
   Click before the loading notice. Click again 35 seconds after the document starts. Verify that the same tab responds.
7. Cancel a new desktop tab while the window shows **Connecting…**. Verify that **This tab closed** replaces the message.
8. Select **Browser**. Verify that the canceled tab is absent. If a saved tab fails to wake, verify that it stays asleep.

## Wait for control

1. Take control. Have the agent try to interact. Expect `browser_control_human` with `release_after_seconds: 30` at the default setting.
2. From the agent session, run `compozy browser wait "$TAB_ID" --control-available --timeout-ms 60000`.
3. Move the pointer and scroll with the wheel. After 30 seconds without other input, expect `matched: true`.
4. Check `condition: "control_available"`. Take a new snapshot and confirm that the agent can act.
5. Repeat with a one-second wait while you retain control. Expect `matched: false`.
6. Repeat with two waiting agents. Return control. Both waits must succeed. Let one agent act first.
7. Verify that the other agent receives `browser_control_agent_conflict` when it tries to act.
8. Take control again with another viewer present. Select a different tab in your client. Verify that control expires immediately.
9. Take control with a sign-in, dialog, file chooser, annotation and DevTools, one at a time.
   For the dialog, have the agent trigger an alert. Check both marks before you take control.
   - The tab says **Needs you to answer a dialog**.
   - The session's Browser button says **A tab needs you to answer a dialog**.
   On **This computer**, type immediately after each prompt opens. Verify that the page behind it receives no character.
10. Wait past the timeout. Verify that control stays with you. For `browser_control_human`, check `held_by`.
    Keep the alert open. Connect a second viewer and check that it receives the control state and the alert.
    Verify that both streams stay connected. The second viewer must wait for its first image.
    Answer the alert. Verify that the dialog marks disappear from the tab and the session's Browser button.
    Check that both viewers receive a fresh image without a reconnect.
11. Close a test tab while the agent waits. Expect `browser_tab_not_found` with `reason: "closed_by_user"`.

## Inspect a visible desktop page

1. Open the scrollable fixture on **This computer**. Verify the native tab has a paused viewer.
2. Focus a text field. Let the agent take control and hold it. Verify the page loses keyboard focus.
3. Record the field value, scroll position and event counts for pointer movement, presses, scrolling and keystrokes.
4. Move the pointer over a button, press it, scroll and type. Verify the agent retains control throughout.
   Verify that you can see the agent pointer and the control strip above the page.
5. Verify that scrolling works. Check that the field value, pointer presses and keystroke counts stay unchanged.
   Use Find, zoom and copy. Check that the agent retains control after each action.
6. Select **Take control**. Verify the operator owns the tab and the page regains keyboard focus.
7. Verify the page receives no queued events. Type one character in the field and verify it appears exactly once.
8. Select **Return to agent**. Verify the tab remains unclaimed as the pointer moves.
9. Press the button once. Verify the operator gains control and the page registers exactly one press.
10. Select **More**, then **Release control**. Verify the tab has no owner and the paused viewer received no image frames.
11. Record the owner, `can_drive` and `driving`. Switch to another tab and verify the hidden tab's viewer disconnects.
12. Return to the native tab. Verify the paused viewer reconnects without changing the owner, `can_drive` or `driving`.
13. Load a fresh persistent page. Leave it visible past `idle_tab_timeout`. Verify that it stays awake.
14. Hide the page with no other viewers. After the timeout, check `compozy browser list --state asleep --json`.
    Verify that the same ID remains. Select it again and confirm that the page loads.
15. On a free native tab, press a key as the agent claims control, before its first command.
16. When the agent wins, verify that the key does not transfer control back to the operator.
17. With an empty session cache, delay the agent name response. Take control before the response arrives.
18. Deliver the response. Verify that the toolbar still shows the correct owner.
19. Repeat and select **Return to agent** before the response arrives. Verify that the late response cannot change ownership.
20. Have the agent press a button that opens an alert as the button goes down. Leave the alert open.
    Select **Take control** and verify that you own the tab. Answer the alert.
    Verify that the page receives one release of the button and that no button stays pressed.
21. Take control and stop. When the time ends, have the agent press the button on the visible page.
    Verify that the page registers exactly one press and that the agent keeps control.
22. On a native page, have the agent press a button whose `mousedown` handler blocks the page for five seconds.
    Give the action a time limit of two seconds. Move the pointer after the action ends.
    Verify that the page receives one release, that nothing is dragged and that the shell has the keyboard.
23. On a native page, have the agent open a sign-in prompt while the machine is under load. Select **Take control**.
    If the app reports that it could not change control, wait for the page to answer.
    Verify that **Transferring control…** goes away and the prompt opens without a reload.
24. Open the same tab in a second window as the control changes in the first. Verify the same result in both windows.

## Check the previous desktop app with the new daemon

1. Open a visible desktop page in the v0.8.14 app. Take control and wait past `human_control_timeout`.
2. Verify that control stays with you. Release it manually, then repeat and leave the tab.
3. Check that both actions release control. Repeat with the current app and verify that its timeout also works.

## Previous evidence

2026-12-19 · Local scope. The operator took and released control. TestFenceTakeover covered stale input. No concurrent agent drag.

## Capture a background page

- Open two pages on **This computer**. Let an agent take control of the first while you use the second.
- Ask the agent to include an image in a snapshot. Verify that the image shows the first page.
- Give each page a different background. Verify that the image has the first page's color across the frame.
- Check that the second page stays selected and receives your keyboard and pointer input.
