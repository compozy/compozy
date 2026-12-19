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
2. Move the pointer, click and type during the drag. Verify the agent retains control and the page receives no operator input.
3. Select **Take control**. Verify the drag stops and the agent receives `browser_control_lost`.
   Verify a second session can read the page but cannot send input.
4. Select **Hand back**. Confirm the owner becomes unclaimed.
5. Have the agent obtain fresh references and perform one new action. Verify only that action reaches the page.
6. Open a free page. Move the pointer, then press once. Only the press can take control.
7. Repeat with **Take control** while an agent drives. Verify the page receives keyboard focus.
8. Connect a viewer with read access. Verify that clicks and shortcuts cannot change the page.
9. Use both themes and two split panes. Check shortcut routing and focus after Escape.
10. Fail one tab refresh. Verify that the page, scroll position and address draft survive recovery.
11. Take control of a free page. Select **More**, then **Release control**. Verify that the tab has no driver.
12. Open DevTools on an unclaimed native tab. Close DevTools and verify that the same page accepts input.
13. On a free page, search with **Find**. Move between matches. Close the bar and verify the highlight disappears.
14. Verify the tab remains unclaimed and the search creates no journal entry.

2026-12-19 · Local scope. The operator took and released control. TestFenceTakeover covered stale input. No concurrent agent drag.
