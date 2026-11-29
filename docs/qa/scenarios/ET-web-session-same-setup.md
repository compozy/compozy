---
id: ET-web-session-same-setup
area: ET
title: Start a new, empty session with the current session's setup from the web
persona: Bruno
journey: J-14
expected: A local user session's row menu (sessions modal, window sidebar, Kanban card, agent detail) shows "New session with same setup" under "New from this ▸", after "Continue with another agent…" and "Fork session…" and a separator. It is absent for archived, spawned, coordinator, system and remote rows. With a session window focused, the command palette shows the same entry in the group "This session" when the query matches it (for example "same setup", "new", "clean"). Either entry opens no dialog. It creates exactly one new top-level session with the source's project (or User), worktree, agent, folder and profile, and no parent, lineage or carried conversation. The source's runtime (saved selection, else requested, else effective) becomes the new session's next-prompt runtime (provider, model, reasoning effort, speed). The new session opens in this window, replacing the source there; a list outside any session window opens it in its own window. A failed runtime save still opens the session and the toast reads "The new session started, but it uses the agent's default model.". A failed create opens nothing and shows the daemon message.
entry_points: session row overflow (session-row-same-setup-{id}) and right-click (session-row-menu-same-setup-{id}); palette row (os-palette-session-same-setup); POST /api/sessions; PUT /api/workspaces/{workspace_id}/sessions/{session_id}/runtime
qa_status: pending
bug_ids:
fix_status:
retest_status: pending
fix_commits:
evidence:
last_report:
overlaps: ET-web-session-fork-from-here; ET-web-session-continue; ET-palette-direct-entity-routes
---

Planning 2026-11-29 (#1769): new behavior. Walk against a lab daemon with one project, one ready
worktree, one session folder and two agents.

1. Start a session for the second agent in the worktree, inside the folder. Pick a non-default model,
   a reasoning effort and Fast in the composer. Send one prompt.
2. Open the row menu → "New from this ▸": "New session with same setup" sits after "Fork session…".
   Click it. No dialog opens. The same window now shows an empty session: no transcript, the same
   agent, the worktree chip, and the composer shows the same model, effort and speed.
3. The session list shows the new session in the same folder, top-level (not nested under the source).
   `GET /api/sessions/{id}` reports the same `worktree_id`, `folder_id`, `profile_name` and no
   `parent_session_id`; `runtime.selected` matches the runtime the source composer showed.
4. Focus the source window, open the palette and type "same setup": "New session with same setup"
   shows under "This session". Select it: the palette closes and the window opens a second new session.
   Move the source to another folder from the list, focus its window again and repeat from the palette:
   the new session lands in the folder the source is in now.
   Focus an archived session, a subagent session or a remote session: the palette offers no entry.
5. Archive a session and open its row menu: the entry is absent. Open a subagent row: absent.
6. Remove the worktree from the CLI, then run the action on a session that used it: no session opens
   and the daemon's error shows in a toast.

Automated evidence at authoring time: `use-session-actions.test.tsx` (create request, current folder,
runtime save, landing, one session per request, failures), `handlers_test.go` (`TestSessionDetailFolder`:
both detail reads carry `folder_id`, omit it at the root and fail when the placement is unknown), `sessions-modal.test.tsx` (menu placement and handoff), `use-os-palette-root.test.tsx`
(palette entry and request).
