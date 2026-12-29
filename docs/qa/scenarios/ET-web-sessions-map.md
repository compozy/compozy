---
id: ET-web-sessions-map
area: ET
title: Follow agents and answer a remote request on the map
persona: Bruno
journey: J-operate-remote-computers
expected: Each style shows the same sessions. The remote daemon records the answer.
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
3. Wait for the message line to expire. Confirm that the family line shows between the leader and its child.
4. Select Offices, City and Islands. In each style, pan, zoom, fit and open a session with Enter.
5. Press Escape. Check focus returns to the character. Filter the parent from view and inspect the child.
6. Request an approval on B. Use the attention counter and select Allow once. Verify B clears the request.
7. Answer a second request on B first. Confirm the map clears it without a duplicate answer.
8. Disconnect B. Confirm A remains usable. Reconnect B and verify its sessions return.
9. Repeat in English and Brazilian Portuguese, light and dark, at 390 and 2084 px. Check reduced motion.
10. Give B a long name and disconnect it. At 320 px, page to B. Confirm that the state, the last contact and Reconnect show in full.
11. Reconnect B. At 320 px, confirm that every count shows and that only the name is shorter.
12. Link a computer with an older daemon. Confirm that the map and the pager show the icon of its platform.

No manual walk for this change. CI coverage: E2E web `remote-computers.spec.ts` E2E-001/002 and `sessions-board.spec.ts` agent-reach E2E-003. Verify covers `build-snapshot.test.ts` and `place-label.test.tsx`.
