---
id: BR-browser-take-control
area: BR
title: Interrupt an agent action and return control
persona: Marina
journey: J-integrated-browser
expected: The operator can interrupt agent input and the agent can resume only after release.
entry_points: Browser window; agent session
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S3 · US-011 · E2E-007

1. Watch an agent move the cursor and start a drag on the fixture.
   Keep the annotation panel closed. Verify that the control strip and cursor show the same session title.
2. Move the pointer, click and type during the drag. Verify the agent retains control and the page receives no operator input.
3. Select **Take control**. Verify the drag stops and the agent receives `browser_control_lost`.
   Check that the control strip names the paused session.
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
11. Take control of a free page. Select **More**, then **Release control**. Verify that the tab has no driver.
12. Open DevTools on an unclaimed native tab. Close DevTools and verify that the same page accepts input.
13. On a free page, search with **Find**. Move between matches. Close the bar and verify the highlight disappears.
14. Verify the tab remains unclaimed and the search creates no journal entry.
15. Open the scrollable fixture on **This computer**. Verify the native tab has a paused, read-only viewer.
16. Focus a text field. Let the agent take control and hold it. Verify the page loses keyboard focus.
17. Record the field value, scroll position and event counts for pointer movement, presses, scrolling and keystrokes.
18. Move the pointer over a button, press it, scroll and type. Verify the agent retains control throughout.
19. Verify the page stays unfocused. Confirm the field value, scroll position and event counts remain unchanged.
20. Select **Take control**. Verify the operator owns the tab and the page regains keyboard focus.
21. Verify the page receives no queued events. Type one character in the field and verify it appears exactly once.
22. Select **Return to agent**. Verify the tab remains unclaimed as the pointer moves.
23. Press the button once. Verify the operator gains control and the page registers exactly one press.
24. Select **More**, then **Release control**. Verify the tab has no owner and the paused viewer received no image frames.
25. Record the owner, `can_drive` and `driving`. Switch to another tab and verify the hidden tab's viewer disconnects.
26. Return to the native tab. Verify the paused viewer reconnects without changing the owner, `can_drive` or `driving`.
27. Leave the unpinned tab visible past the idle timeout. Verify it stays open.
28. Hide the tab with no other viewers attached. Verify the idle sweep closes it with reason `idle`.
29. On a free native tab, press a key as the agent claims control, before its first command.
30. When the agent wins, verify that its next action succeeds without a reload or another control request.
31. With an empty session cache, delay the driver's session response. Select **Take control** before the response arrives.
32. Deliver the response. Verify that the paused banner shows the session title without a second request.
33. Repeat and select **Return to agent** before the response arrives. Verify that the paused banner stays hidden.

2026-12-19 · Local scope. The operator took and released control. TestFenceTakeover covered stale input. No concurrent agent drag.
