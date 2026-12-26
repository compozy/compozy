---
id: ET-web-side-chat
area: ET
title: Ask side questions in parallel while the main session works
persona: Rafa
journey: J-15-operate-session-via-cli-api
expected: Parallel side chats use frozen main context without interrupting main work or adding messages to its transcript. Each side chat keeps its own draft, agent, runtime, files, and status. Lifecycle (stop, close, reopen, delete, promote), subagent drill-in, and main ↔ side bridges work from the one-row side panel header, and side history, attention, and profile ownership stay attached to the source until promotion.
entry_points: Web More session actions → Side chats; side panel switcher, `+`, `…` menu, Closed side chats popover; /side <question>; /btw <question>; main transcript selection → Ask in side chat; side reply → Send to main; session.side.toggle; POST/GET /api/workspaces/{workspace_id}/sessions/{session_id}/sides; POST .../sessions/{session_id}/promote; DELETE .../sessions/{session_id}/sides/{side_id}; compozy session side open|list|promote|delete; compozy__session_side_open|list|promote|delete
qa_status: planned
bug_ids:
fix_status:
retest_status: unrun
fix_commits:
evidence:
last_report:
overlaps: RT-session-derive-native-fork; RT-session-derive-retry; ET-cli-session-continue
---

Planned 2026-11-19 for the side-chat spec and rewritten 2026-12-18 for Side Chat v2
(`.compozy/tasks/side-chat-v2/`, test IDs E2E-001–E2E-006). The backend and docs slices ran no
scenario walk; the integrated walk runs once after S4–S6 land.

Setup: in an isolated QA lab, start a real Claude session with work that takes several minutes. Make
sure a second agent definition (for example `reviewer`) and one MCP server are available. Record the
main transcript and pending interactions before each step. The main transcript must never gain a
`/side` or `/btw` message, a queue entry, or an interruption.

## E2E-001 — Parallel side chats, switcher, status, and rename (US-001, US-002)

1. Open **More session actions**. Check the count and mark next to **Side chats**. Select **Side
   chats** to open the panel.
2. Send `/side what is it doing right now?` in the main composer. Then select `+` twice and send a
   different question from each draft. Three side chats now answer while main keeps working.
3. Confirm the header is one row: switcher title with status mark, `…`, `+`, the icon-only **Closed
   side chats** button, and **Hide side chats**. There is no tab strip and no main status chip.
4. Open the switcher. It lists every open side chat with status mark, title, and agent, plus
   **New side chat** at the bottom. Open more side chats until the switcher has seven entries and
   confirm **Filter by title or agent…** appears and filters.
5. While one side chat works, select another. Confirm **Working** on the first. When it finishes
   unseen, confirm **Unread reply**; selecting it clears the mark. A reply you read while it arrives
   never shows unread later. Renaming a side chat or stopping a turn with no output does not add
   **Unread reply**.
6. Type text in two drafts, switch between them, and confirm each keeps its own text.
7. Press F2 on the switcher title (or double-click it, or choose **Rename** in `…`). Enter saves.
   Escape cancels without hiding the panel. A blank title or one over 64 characters is refused in place.
8. Hide the panel with Command+Option+S or Control+Alt+S, then reopen it. The selected side chat and
   drafts stay. Open the same main session in a second window and verify side list updates arrive.

## E2E-002 — Stop, close, reopen, and delete (US-003)

1. On a working side chat, choose **Stop** in `…`. The side chat stays open, its mark becomes
   **Stopped**, and the toast reads "Side chat stopped". Sending a message resumes it.
2. Choose **Close** on a running side chat. Confirm "Stop this side chat and close it?" and close it.
3. Open **Closed side chats**. The closed side chat is listed with its agent and subagent count.
   Select **Reopen** and confirm it returns to the switcher.
4. In a side chat that owns subagents (one archived), choose **Delete**. The dialog lists only the
   losses that apply: active turn, "{n} deleted" subagents with its `(?)` help, unsent draft, and
   history. The count matches `owned_subagent_count` from `compozy session side list --json`.
5. With the dialog open, delegate one more subagent from that side chat (through the agent or the
   API). Confirm the dialog. The server refuses with `session_side_family_changed`; the dialog stays
   open, shows the amber note "1 new subagent started. Confirm to delete all {N}.", and the action
   reads **Confirm delete**. Confirm again and verify the side chat, its predecessors, and every
   owned subagent are gone. The toast reads "Side chat permanently deleted".
6. Open a Delete dialog, then promote that side chat through the CLI. Confirm the dialog closes
   without deleting anything and the lists refresh (`session_not_side`).

## E2E-003 — Draft and active composer parity (US-004, US-005, US-006)

1. In a new draft, choose agent `reviewer`, a different model and reasoning effort, attach a file,
   and open the MCP control. Confirm the composer has no worktree selector and no context meter, and
   its placeholder reads "Ask a side question. The session keeps working.".
2. Send the question. At once it reads as a sent message with its file, the status line reads
   "Thinking…", and the composer is empty, focused, and ready to type. The question shows one time.
   Type the next message before the answer starts; it stays in the composer of the opened side chat,
   and nothing moves when the transcript arrives.
3. Make the open fail (for example, go offline). Confirm "Couldn't open the side chat." below the
   question with **Edit** and **Retry**, also after switching to another side chat and back. Fix the
   cause and select **Retry**; exactly one side chat opens with the file delivered. Repeat and select
   **Edit**: the text and the file are in the composer again.
4. Open a side chat on an agent that cannot start. The open answers before the agent starts. Then
   the question stays with "The agent didn't get this question.", the cause, and **Send again**.
   Reload the window: the same question and notice show. Fix the agent and select **Send again**;
   the agent gets the question and its file one time.
5. Open a side chat and select **Stop** before its agent starts. The question stays with the same
   notice. Restart the daemon: the question is not sent. Repeat, but restart the daemon while the
   agent starts and do not stop the side chat: the question is sent one time after the restart.
6. Send a draft that has only a file and no text. Confirm it opens.
7. In an active side chat, use the agent control to switch to another agent. The side chat stays in
   place in the switcher, keeps its main session, and keeps the permission ceiling. The MCP and
   subagent controls work; worktree and context controls stay absent.
8. Discard a draft that holds an uploaded file. Confirm the upload still exists in the main session
   attachment scope (no DELETE request).

## E2E-004 — Subagents inside a side chat (US-007)

1. In a side chat, ask the agent to delegate a subagent that needs an approval. Confirm the side
   chat's mark reads **Needs you** and **More session actions** shows attention. The main session has
   no new attention and its subagent lists do not show the side subagent.
2. Open the subagent inside the panel. The one-row header shows **Back to {side title}**, the
   subagent status, **Stop subagent**, and **Open subagent as session**. Approve the request in place.
   The side chat's attention clears and the main session is untouched.
3. Open a provider-native subagent of a side chat. Confirm **Read-only**, and no Stop, Open, or
   decision controls.
4. Press Escape (or **Back to**) to return to the side chat. Let the side turn end before the
   subagent settles, and confirm the result wakes only the side chat.
5. Ask the side chat to start a Loop. It refuses with "Start Loops from the main session."
   (`session_side_loop_unsupported`) and no run is created.

## E2E-005 — Bridges and `/btw` (US-008, US-009, US-011)

1. Select text in the main transcript and choose **Ask in side chat**. A new draft opens with the
   selection quoted (2,000 characters at most) and the heading "Ask about your selection". Send it.
2. On the side chat answer, choose **Send to main**. The reply is added to the main composer draft
   with the toast "Added to main composer". Nothing is sent to the main session.
3. Confirm **Ask in side chat** does not appear for a selection inside the side panel, and **Send to
   main** is absent when the main session is archived.
4. In the main composer, attach a file and send `/btw why did this migration lock?`. A side chat
   opens with the file delivered, and the main transcript is unchanged. Repeat with a bare `/btw`
   and a file only. The main composer is empty and usable at once, before the side chat answers. A
   `/btw` that the daemon refuses (for example, in a session without messages) puts its text and files
   in the side chat draft, ready to edit. Close the session window before a slow open fails, and open
   it again: the side panel shows the failed question with its files, and **Retry** opens one side chat.
5. Inside a side chat, `/side` and `/btw` show "Side chats can't open side chats." in the command list.

## E2E-006 — Promote to session (US-010)

1. Choose **Promote to session** on an active side chat. It leaves the switcher, and the notice reads
   "Promoted to session · {title}" with **Open session**.
2. Select **Open session**. The session appears in the main session list with the same ID and
   history. Its worktree and Goal controls are available, and it can open its own side chats.
3. Archive a different side chat and try to promote it with `compozy session side promote`. The CLI
   refuses with `session_archived`.
4. Delete the former main session. The promoted session and its subagents survive.

## Lifecycle and ownership regressions

1. Trigger a permission or clarification in a side chat. It stays absent from session lists, boards,
   attention summaries, subagent trees, and history-cleanup selection.
2. Close one side chat. Archive and restore the main session: open side chats return, while the side
   chat closed earlier stays closed. Stop the main session with a running side chat and confirm both
   stop without losing history.
3. Move a source with one open and one closed side chat to a second profile. Both remain archived
   with the original; the new profile copy lists no side chats. Restore the original and confirm only
   its formerly open side chat returns. Record source, copy, and side IDs with profile ownership.
4. Delete a source with an archived side chat and verify all its side chats disappear.
5. In a workspace with a legacy non-derived child of a side chat, delete the side chat by itself.
   Verify the workspace list and catalog still load and omit the child. Open the child by its ID and
   confirm its runtime is still active.

## Narrow pane

In a 340 px pane, send a long question containing an unbroken path. Check the sent, failed, and
answering states, including **Edit** and **Retry** after a failure. Only the switcher title truncates, and its
accessible name ("All open side chats · {title}") includes the full title. The header stays one row:
the icon-only actions stay visible without horizontal scrolling. Tab from the switcher through `…`,
`+`, **Closed side chats**, and **Hide side chats**. Open the switcher and verify long titles stay
readable while each status mark stays visible.

Record API responses, screenshots, provider versions, and the integrated commit in the QA report.

## Live connections

1. Hide a tab during a side chat. Confirm that the transcript socket closes.
2. Return to the tab. Confirm that the missing replies appear once.
