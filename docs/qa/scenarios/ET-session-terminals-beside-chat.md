---
id: ET-session-terminals-beside-chat
area: ET
title: Supervise the terminals of a session beside its chat
persona: Marina
journey: J-supervise-agent-terminal
expected: The session header shows the live terminals of the session and its subagents, and opens or hides one beside the chat without ending its process. A program that waits for a password asks in the conversation, and the bell, the notification and the session mark lead to that question. The answer never appears in the transcript, the journal, a toast or an agent tool result. Idle shells that an agent left open close by themselves. A running program is never closed by that rule.
entry_points: Session header Terminal button; session.terminal.toggle; terminal question above the composer; bell; system notification; Web dock Terminal app; compozy terminal open --session; compozy terminal list; [terminal].agent_idle_ttl
qa_status: untested
bug_ids:
fix_status: none
retest_status: untested
fix_commits:
evidence:
last_report:
overlaps: ET-terminal-browser-lifecycle; ET-terminal-redaction-boundaries; ET-terminal-session-block-handoff
---

## Session button

1. Open a session without terminals. Select Terminal in the header. Expect one new terminal beside the chat, in the
   folder or the worktree of the session.
2. Select the button again. Expect the terminal to leave the screen and the caret to return to the composer. Confirm
   with `compozy terminal list` that the process still runs.
3. Press the shortcut. Expect the same terminal, with its previous output.
   Select **Hide terminal** in the Terminal header. Check that the chat stays visible and the terminal count stays at one.
   Select Terminal in the session header. Check the same terminal ID and output beside the chat.
4. Ask the agent to open two more terminals, one from a subagent. Expect the count 3 and a list on select. The row of
   the subagent shows its name.
5. Choose another row. Expect the terminal in the same split, not in a new tab that hides the chat.
6. Open the menu of a row that runs `sleep 600` and select Stop. Expect the program to end and the shell to stay. Repeat with a program that
   ignores INT. Expect the terminal to close after about two seconds.
7. Select Close idle. Expect only verified idle shells to close.
8. With one live terminal, right-click the button. Expect the list with New terminal.
9. Repeat steps 1 to 4 in light and dark, in English and Brazilian Portuguese, in an archived session, in All
   profiles, and on a remote computer. A view that cannot operate terminals offers no row menu and no New terminal.

## Terminals that a restart ended

1. Leave a test command, an idle shell and a second command open in one session. Restart CompozyOS from Settings.
2. Select Terminal in the session header. Expect the list, with a section **Ended** under the live terminals. Each
   ended row says "Ended by a restart" and shows the time. The count on the button includes only live terminals.
3. Open the menu of an ended command and select **Run again**. Expect the same terminal beside the chat with its new run.
4. Open the menu of an ended terminal and select **Remove from the list**. Expect its window and its row to go. Reload
   and confirm that it does not return.
5. End more than four terminals with restarts. Expect three ended rows and **Show N more**. Use the keyboard to
   unfold, to remove a row and to fold. The focus stays in the list.
6. At the terminal limit of the project, select **Run again**. Expect the reason in a message and no new process.
7. Leave one test command open and restart while the agent is idle. Expect one row at the end of the conversation with
   the command, the time, **Open output** and **Run again**. The session stays idle. Send a message. Expect the row to
   stay, without the sentence about the next message. Select **Run again**. Expect the row to go.
8. Repeat with two or more terminals. Expect one row with their names. **Show terminals** opens the list.
9. Repeat steps 2 to 5 in light and dark, at 390 px, in English and Brazilian Portuguese. An archived session offers
   only Open.

## Commands that start again

1. Ask the agent to start a dev server with `restartable`. Open the list. Expect "Starts again after a restart" on its
   row, and **Start again after a restart** with a check mark in its menu. No other row has this item.
2. Turn it off. Expect "Ends at the next restart" in the row, and no mark in the head of the terminal. Reload. Expect the
   same choice. Turn it on again, then off.
3. Restart CompozyOS. Expect the row under **Ended** with **Run again**, and no new process.
4. Put another process on the port of a marked server and restart. Expect the attention mark on the button, its tooltip
   with the name of the command, and "Did not start again: port … is in use" under **Ended**.
5. Restart the server in one client while the menu is open in a second client. Change the choice in the second client.
   Expect a message, the present value, and no second request.
6. Repeat in light and dark, at 390 px, and in Brazilian Portuguese.

## Password in the conversation

1. Ask the agent to run `sudo -k; sudo true` in a visible terminal. Type nothing. Expect the question above the composer in
   about two seconds, with the caret in its field when the composer is empty.
2. Type a draft in the composer before the prompt appears. Expect the caret to stay in the draft.
3. Send a wrong password. Expect a second question. Send the correct one. Expect a quiet line, then no card.
4. Search the transcript, the journal, the browser console and the agent tool results for the password. Expect no
   match.
5. Repeat from another project. Use the bell, then the system notification. Each one opens the session with the caret
   in the question.
6. Open the session in two clients. Answer in one. Expect "Already answered" in the other.
7. Create three questions. Expect one card and a row that shows the others.
8. Select Stop command. Expect Ctrl-C in the program and no new question until it prints again.
9. While the program waits, call `compozy__terminal_read`. Expect `input_pending: true` and no hidden text.
10. Ask the agent to run `bash -c 'read -rst 20 -p "First: " a; echo; read -rs -p "Second: " b'`. Do not answer the
    first question. Expect its card to close after 20 seconds, and a new card for the second question.
11. In a session on a remote computer, block its WebSocket connection. Repeat step 1. Expect the question in about
    five seconds more.

## Idle shells

1. Set `[terminal].agent_idle_ttl = "1m"`. Leave one agent shell idle, one agent shell with `sleep 600`, and one shell that you
   opened. Close each window.
2. Wait two minutes. Expect only the idle agent shell to close, with the reason `agent_idle`.
3. Stop the session. Then archive another session. Expect the idle agent shells to close and the busy one to stay.
4. Set the value to `0s`. Repeat step 1. Expect no close.

## Dock

1. Close each Terminal window while a terminal runs in the background. Expect no open mark on the dock item.
2. Open the launcher with one waiting, three running and ten idle terminals. Expect the waiting one first and selected,
   then the new terminals, then groups by session, and one folded row for the idle ones.
3. Choose a terminal whose session is on screen. Expect it beside that session.
