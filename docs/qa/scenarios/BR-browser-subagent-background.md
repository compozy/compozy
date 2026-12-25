---
id: BR-browser-subagent-background
area: BR
title: Keep the composer focused while a subagent opens pages
persona: Bruno
journey: J-integrated-browser
expected: The operator keeps every character in the composer and can find the subagent pages in the parent Browser.
entry_points: Session composer; compozy__browser_open; compozy__window_open
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: BR-browser-session-groups
---

Browser UX · S3 · S6 · US-001 · US-002 · US-003 · US-004 · E2E-001 · E2E-002 · E2E-003 · E2E-013

## Work in the background

1. Open a new session in a test project. Use a separate browser profile with the headless runtime.
2. Close all Browser windows. Record the active desktop, window order and keyboard focus.
3. Start a subagent in the same project. Type a known sequence in the parent composer without sending it.
4. Have the subagent open three fixture pages with `compozy__browser_open`. Omit `reveal`. Record all three tab IDs.
5. Have it select a field, enter a different sequence and verify the field with a fresh snapshot.
6. Compare both sequences exactly. Check that the original window order, active desktop and composer focus remain unchanged.
7. Run `compozy browser list --session "$PARENT_ID" --json`. Match the three IDs and the subagent's creator group.
8. Select **Browser** in the parent session. Verify that one tab strip contains the three pages.
9. In another session, open **Browser**. Verify that it has none of those tabs.

## Work with the desktop app connected

1. Connect the local desktop app. Start a new session. Close all Browser windows and record the desktop tabs.
2. Repeat steps 3–6 of **Work in the background**. Omit `browser_profile`, `runtime` and `reveal` on all three opens.
3. Check all three IDs. Each tab must show `runtime: "headless"` and `browser_profile: "compozy_agents"`. Verify no new desktop tab.
4. Verify that the parent **Browser** button shows 3. Select it once. Check the three pages in the subagent's group.
5. Close one page with one click. Verify the two remaining IDs and the count of 2.
6. Repeat the three agent opens with the app covered, then minimized. Keep the Browser window closed.
   - Have the subagent click a button and type in a field on each page.
   - Check the text and a running counter in two successive snapshots and screenshots. Verify the counter advances.
   - Confirm the app stays covered or minimized. Restore it and compare the desktop tabs and the three page IDs.
7. Repeat the three opens with the v0.8.14 app and the new daemon. Check the same runtime, profile and composer text.

## Request a page beside the conversation

1. Start a new turn with the parent visible and its Browser closed. Keep the composer focused.
2. Have the subagent open another page with `reveal: true`. Verify that the page appears beside the conversation.
   With the desktop app connected, omit `browser_profile`. Check that the page still uses `headless` and `compozy_agents`.
3. Continue typing. Verify that the next characters reach the composer.
4. Take control of the displayed page. Request another reveal. Verify that the controlled page stays visible.
5. Release control. Focus the Browser address field. Repeat the request and verify that the address draft remains intact.
6. Close the Browser window. Repeat the request in the same turn. Verify that the window stays closed.
7. Start another turn on a different desktop with the parent hidden. Repeat the request and check the active desktop.
8. Return to the parent and reconnect. Verify that the missed request does not open a window.
9. Open the session Browser manually. Verify the new pages and close the test tabs.

## Open a Browser link from an agent

1. Start the test daemon with `window_manager.new_window_policy = "beside_focus"`. Close all Browser windows.
2. Focus the composer. Record the active desktop tab, its window sizes and the focused window.
3. Have the agent open a page with `compozy__browser_open`. Omit `reveal`.
4. Have the agent read the current revision with `compozy__window_list`.
   Have the agent call `compozy__window_open` with that `expected_revision`, `app: "browser"` and the route of that page.
5. Verify that one new desktop tab contains the Browser. The original tab, window sizes and keyboard focus must stay unchanged.
6. Close the Browser window. Repeat steps 4–5 with `insert_tiled: true` and `insert_edge: "bottom"`.
