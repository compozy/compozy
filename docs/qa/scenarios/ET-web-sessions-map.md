---
id: ET-web-sessions-map
area: ET
title: Follow agents and answer a remote request on the map
persona: Bruno
journey: J-operate-remote-computers
expected: Each style shows one place for each team, and the room of a team shows all its sessions. The remote daemon records the answer.
entry_points: Sessions → Map; Needs you; Settings → Computers
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-web-sessions-board-toggle; RT-agent-reach-two-computers
---

1. Link two computers. On A, create a session on B and message a different session on B.
2. Open All projects → Map within one minute. Check both places and the message line.
3. Wait for the message line to expire. Confirm that the family line shows between the leader on A and its child on B.
4. Select Offices, City and Islands. In each style, pan, zoom, fit and open a session with Enter.
5. Press Escape. Check focus returns to the character. Filter the parent from view and inspect the child.
   Start a leader with 20 children, a child that leads two sessions, and a child on B. Confirm that the leader and
   its team have one place in each style, with a count for each state. Select the leader. Confirm that its room
   shows every child, also the one on B, and that the child that leads is one team. Enter that team. Press Escape
   two times. Confirm that the map returns through the room of the first leader, with its earlier zoom.
   Do this again with one computer in focus after you move the map. In a room, make the window 320 px wide.
   Confirm that the path of the room and the attention button do not cover each other.
   Make one child ask and four children fail. Confirm that the one that asks and two that failed stand beside the
   leader. Open a session in the room and select Next session. Confirm that it stays in the room.
   Start three more children on B. Confirm that B shows them in one place with the name of the leader, and that a
   press opens the room of the whole team. Archive the leader. Confirm that no place moves on A or on B.
   Finish two teams. Confirm that they keep their places for 10 minutes and then join the finished group.
   Confirm that two always-on agents without work are one group. Open each group and return to the map.
6. Request an approval on B. Use the attention counter and select Allow once. Verify B clears the request.
   Compare the action on the card with the action in the session. They are the same, with each parameter.
   Repeat with an action that has `env`, and with a command longer than five lines of the card. The card
   names the hidden field or says to open the session. It offers only **Open session** and the rejection.
   Repeat with a form, and with a question that takes a choice or free text. The card opens the session.
7. Answer a second request on B first. Confirm the map clears it without a duplicate answer.
8. Disconnect B. Confirm A remains usable. Reconnect B and verify its sessions return.
9. In List, search for a word and set the Agent, Model and Type filters. Change to Kanban and to Map. Confirm the same sessions, the search chip and the filter chips in each view. Confirm that an always-on agent without a session obeys them too. Clear the search in Map and confirm it is empty in List.
10. On B, archive one of more than 2,000 finished sessions and finish an open one. Confirm that no other session leaves the map and that the count of finished sessions is right.
11. Give B a long name and disconnect it. At 320 px, page to B. Confirm that the state, the last contact and Reconnect show in full.
12. Reconnect B. At 320 px, confirm that every count shows and that only the name is shorter.
13. Link a computer with an older daemon. Confirm that the map and the pager show the icon of its platform.
14. Repeat in English and Brazilian Portuguese, light and dark, at 390 and 2084 px. Check reduced motion.

No manual walk for this change. CI coverage: E2E web `remote-computers.spec.ts` E2E-001/002 and `sessions-board.spec.ts` agent-reach E2E-003. Verify covers `layout.test.ts`, `build-snapshot.test.ts`, `query-options.test.ts` (whole catalog), `use-session-catalog-streams.test.tsx` (linked computers), `session-map-body.test.tsx` and `place-label.test.tsx`.
