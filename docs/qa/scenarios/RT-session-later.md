---
id: RT-session-later
area: RT
title: Park a session tree in Later and bring it back by date, prompt, or Back from Later
persona: Théo
journey: J-archive-session-without-deleting
expected: Move to Later stops the session, its child sessions, monitors, pending wakes, processes, and terminals, then parks the tree without deleting history; parked sessions leave the default list, board, and counts and appear in Later with reason, return date, parked time, and pending messages; a return date fires once, survives daemon restart, and lands the session in Needs you with a notification; an operator prompt resumes it; an agent message queues with disposition later and does not resume it. The Later shelf shows sessions and counts from the responding computers in scope.
entry_points: Web Move to Later dialog (Markdown reason editor, date picker), session list Later view and Kanban Later bar; CLI session later/resume-later/list --later; HTTP+UDS later routes; native tools session_later/session_resume_later/session_prompt
qa_status: untested
bug_ids:
fix_status:
retest_status: pending
fix_commits:
evidence:
last_report: docs/qa/reports/2026-10-31-issue-1076-session-later.md
overlaps: RT-session-archive-catalog; ET-web-sessions-board-paging-archive; ET-web-sessions-by-computer-list
---

Later is not archive: it parks work you mean to return to. It must never delete or rewrite session
history, transcript, attachments, or the worktree binding. Forks and continues of the session are
not children and are not parked with it.

## Park a tree

1. Start a session, spawn a child session from it, register a monitor timer on it, and open a
   terminal that runs a long command from it.
2. Move the session to Later with a reason and a return date one hour out (web dialog,
   `compozy session later <id> --reason ... --return-at ...`, or `compozy__session_later`).
3. Expect: the session and child are `stopped` and parked; the monitor is canceled; the terminal
   and its process are gone; the child carries no reason or date of its own.
4. Expect: both leave the default session list, the Kanban columns, and the project counts; the
   sidebar Later toggle shows the count and the Later view lists the session with its reason,
   return date, and parked time; the board Later bar lists it per project and in All projects.
5. Search for the parked session outside the Later view. Check the Later note and the spoken reason.

## Keep browsing the Later and Archived views (#1706)

1. With several sessions in Later, switch a session window's rail to the Later view and open one
   of them. Expect the session opens and the rail stays on Later; open another Later session and
   the rail still shows Later.
2. Switch the rail to the Archived view and repeat. Expect the rail stays on Archived across each
   open; choosing the active list again returns to the normal sessions.
3. Expect the view is per window: a second session window keeps its own view, a new window starts
   on the normal list, and a page reload returns every window to the normal list.
4. With a window's rail on Later, open the Sessions dialog. Expect it opens on Later; choosing
   Archived there switches that window's rail to Archived too.

## Dialog: Markdown reason and date picker (#1086)

1. Open Move to Later from a session row. Expect focus in the Reason editor; Bold, Italic,
   Strikethrough, Inline code, lists, and Link format the note; Escape closes the dialog.
2. Open "Remind me on". Expect a calendar with past days disabled, a time list with past times
   disabled today, and suggestions (In 3 hours, Tomorrow, Next Monday, In 2 weeks). Pick one;
   the trigger shows the date and a Clear date button clears it.
3. Write a multi-line note with a bold word and a list, then press Cmd/Ctrl+Enter. Expect the
   session parks and `compozy session list --later -o json` shows the reason as Markdown.
4. Expect the Later row shows the reason as one plain line ("a · b") with the lines in its hover
   title; a reason over 1,000 characters keeps Move to Later disabled with "Use 1000 characters
   or fewer."; a plain one-line reason from before still reads unchanged.
5. A session title carrying Markdown (`**Notice:** …`) is quoted as plain text in the dialog.

## Messages and resume

1. From another session, `compozy__session_prompt` the parked session. Expect disposition `later`,
   the session stays parked and stopped, and its Later card shows one pending message.
2. `compozy__session_status` resume attempts by agents and wakes do not start it.
3. Send a prompt from the web composer or `compozy session prompt`. Expect the session leaves
   Later, resumes, and the queued agent message is delivered in the resumed session.

## Return date

1. Park a session with a return date a minute out, then restart the lab daemon before it passes.
2. Expect: after restart it is still parked; when the date passes it leaves Later, appears in
   Needs you as "Back from Later", and a notification arrives. Children stay parked.
3. Park a session with a return date in the past. Expect it comes back at once.

## Back from Later and archive

1. `compozy session resume-later <id>` returns it stopped to the normal list; children stay parked
   unless `--with-children` is passed.
2. Archiving a parked session succeeds and clears Later.

## Sessions by computer

1. Park one session on this computer and one on a remote computer.
2. Open **Later** under **Separate**. Compare the rows and counts with each computer's Later catalog.
3. Choose **Together** and confirm both rows remain in scope.
4. Scope the window to the remote computer. Confirm the shelf shows that computer's row and count.
5. Resume it from Later. Confirm the remote catalog updates.

## Session labels

Label a root with Priority High, park it and search Later for High. Return it to active
work and compare its assignment revision. Parking and returning must preserve the selection.
A child matching a separate shelf keeps the original root as context. A parked pin must
stop carrying active rows until it returns.

## Typed reason

QA impact 2026-12-24 (web sweep): a press outside the Move to Later dialog keeps the reason and the
date. Write a reason, pick a date and press the area around the dialog: the dialog stays open with
both. Escape and Cancel still close it.

QA impact 2026-12-24 (web sweep): a session leaves the list or the board at once on Move to Later and
on Back from Later, with its child sessions. Hold the daemon's answer and check both views. Refuse
the change: the thread returns to its place and the error toast says why. Move to Later offers no
Undo, because Back from Later is the way back. Automated owners: `use-session-actions.test.tsx` and
`session-list.test.tsx`. Live walk pending.

## First use

1. Open a parked session with a Markdown note. Confirm that the note remains readable until the parser loads.
2. Confirm that the visible and spoken labels both use the parsed plain text.
