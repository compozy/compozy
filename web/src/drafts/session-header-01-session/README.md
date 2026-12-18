# Session header

Operators switch sessions while agents work, pull requests change, and remote computers reconnect.
The draft uses a single split header. Each gallery state shows the same design with different session data.

## Placement

| Information                           | Placement                                                                                                                    |
| ------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| List, Kanban, computer filter         | Above the session list. A collapsed list uses the view menu. Phones show these controls inside the list.                     |
| Project, state, title                 | Above the transcript. Hide the project before shortening the title. Session details keeps the full title and project.        |
| Forked, Continued, Switched           | Show a short label beside the title. Hover or focus to read the source. Select the label to open an available source.        |
| Pull request or branch                | Show the PR number or branch name with one status mark. Show a count for multiple links. Phones use Session details.         |
| Remote computer                       | Show a healthy computer when space permits. Origin and connection notices take priority. Session details keeps the computer. |
| Worktree                              | Show the name in the work menu and Session details. Keep worktree warnings visible.                                          |
| Security, transport, transfer         | Keep Unrestricted, connection warnings and move actions visible. On phones these appear immediately below the title.         |
| More session actions                  | Changes comes first when the session has a readable file root. Side chats, details and remote tools follow.                  |
| Stop or Unarchive                     | Stop session comes last in More session actions. Archived sessions keep Unarchive in the header.                             |
| Extension panels                      | The puzzle icon opens the list of panels for this session. Sessions without panels omit the icon.                            |
| Attention                             | Mark the puzzle icon and the panel that needs attention. Mark the session menu for session notices.                          |
| Always-on                             | Show the agent avatar, name and status. The menu groups agent controls.                                                      |
| Earlier session after an agent switch | Offer Context in the menu and a direct link to the active conversation.                                                      |

## Gallery review

- **Forked from another session** opens the original session from the header or the transcript.
- **Continued** shows the branch name. Long names keep the first and last characters. Hover or focus to read the full name.
- **Open PR** shows the check count in the PR menu. Select **Worktree details** to see the full branch name.
- **Reconnecting** keeps the connection warning beside the PR failure icon. The PR menu lists the failed checks.
- **Open PR** lets you switch between **Swarm** and **Checks** in **Extension panels**. Select the active panel again to close it.
- **Forked from another session** marks **Swarm** for attention. **Checks** is unavailable. Opening **Swarm** clears its mark.
- **Session actions** starts with the menu open. **Changes** opens the file tree. **Stop session** asks what to do with the running process.
- **Switched agents** provides the **Spec** panel. **Local session** has no extension panels.
- **Switched agents** leads to the earlier conversation. **Continued** keeps the source conversation available.
- **Multiple linked PRs** opens pending, failing, merged and closed work together.
- **Move to another computer** supports review, deferral, cancellation and the final read-only copy.
- **Missing worktree**, **Offline computer** and **Archived session** expose recovery controls.
- **Always-on agent** includes Mark as seen, Pause, Resume, Heartbeat and Archive.
- **User session** omits file actions. **Local session** omits remote tools. The viewer role cannot stop a session or open a terminal.

The session list contains additional combinations. Search for **Replay the last webhook** for a disconnected fork with an unavailable source.
**Resolve schema conflicts** shows a child session. **Verify the release candidate** combines Unrestricted with a PR ready to merge.
The list also includes moving, waiting, connecting, catching up, paused, worktree and PR lookup states.

## Scope

The draft composes the app shell and production session components with local fixtures.
The sources for the header inventory are `systems/session/hooks/use-session-topbar-slot.tsx` and `systems/session/hooks/session-topbar-actions.tsx`.
The preview simulates operations, panels and messages. It does not move sessions, modify files, change a remote computer or publish a PR.
The original state IDs remain valid for existing review links.
