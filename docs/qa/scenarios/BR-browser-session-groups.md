---
id: BR-browser-session-groups
area: BR
title: Manage tabs from two subagents in one session Browser
persona: Bruno
journey: J-integrated-browser
expected: Groups keep their creators and colors when tabs move, sleep or return, and closing one group leaves the other intact.
entry_points: Session Browser button; Browser tab strip; compozy browser list
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: BR-browser-subagent-background;BR-browser-restore-window
---

Browser UX · S4 · S5 · S7 · US-005 · US-007 · US-009–US-012 · E2E-004 · E2E-006

## Group and recover pages

1. Start two subagents in the same project and parent session. Give them different names.
2. Have each open two persistent fixture pages. Open **Browser** in the parent session.
3. Open another page as the operator in that Browser. Verify that your unlabeled tab precedes the two agent groups.
4. Compare each group name, color and count. Record tab IDs, group keys, positions and colors.
5. Rename one subagent. Verify that its group changes name and keeps its color.
6. Collapse one group. Verify that its tabs disappear from the strip and remain in the session tab list.
7. Expand the group. Move one tab within it. Pin one of your own tabs and verify that it comes first.
   Verify that the menu of an agent's tab has no **Pin** action.
8. Take control of an agent page and return control. Verify that the tab keeps its group.
9. Select **Close group** on the first group. Check that the other group and the operator tab remain.
10. Press Cmd+Shift+T twice. Match both recovered IDs, addresses and group positions. Verify that the group color returns.
11. Check `compozy browser list --session "$PARENT_ID" --json` against the strip. Restart and compare the same IDs and colors.
12. Open the workspace Browser from the dock. Verify that the session tabs remain separate.

## Sleep and restore a group

1. In the test workspace, set `finished_tab_timeout = "5s"` and keep `idle_tab_timeout = "30m"`. Record the previous values.
2. Have a subagent open two fresh persistent pages. Keep one visible and the other hidden. Release control of both.
3. Let the subagent finish. Wait for the first cleanup cycle after five seconds.
   Run `compozy browser list --session "$PARENT_ID" --state asleep --json`.
4. Verify that only the hidden page of this pair sleeps. Select it and compare its ID, address and group.
5. Repeat with a new task in the same subagent before the delay expires. Verify that the old timer cannot suspend it.
6. Archive the parent session. Check that its Browser window closes and its tabs disappear from the workspace list.
7. Restore the session. Check the list before viewing a page. Verify that its persistent tabs return asleep with the same IDs.
8. Restore the original timeout values and close the test tabs.
