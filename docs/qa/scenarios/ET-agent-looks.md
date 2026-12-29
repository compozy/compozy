---
id: ET-agent-looks
area: ET
title: Choose an agent head and body
persona: Cora
journey: J-31
expected: Lists and phones show the saved head. The map also shows the body of each always-on agent.
entry_points: Agents → Create; agent identity editor; Sessions → Map; mobile sessions
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: MS-web-agent-create-simple-advanced; ET-web-sessions-map
---

1. Create an always-on agent. Choose a character, body and colors. Start its main session.
2. Compare the preview, agent list, session list and map after reload. Only the preview and map show the body.
3. Change the head with the keyboard. Cancel and verify the previous look remains. Repeat and save.
4. Try a generated face, icon and emoji. Confirm the chosen body remains available.
5. Create an on-demand agent. Verify the chooser omits the body.
6. Compare both themes on a real iPhone and Android phone. Check the head and the fallback for an unknown character.
7. Reload the web app on a slow network. Each character first shows a plain head in its color, then its drawing. The size and the row do not change.

No manual walk for this change. CI coverage: E2E web `agents.spec.ts` agent-reach E2E-004 and Verify `agent-identity-editor.test.tsx` and mobile `marks.test.tsx`.
