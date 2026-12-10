---
title: Switch agents in place, also on remote computers
type: feat
---

The composer agent picker and **Continue with another agent…** now work for sessions on remote computers. The agent list, the new session and its window use the session's computer and profile.

Switching agents no longer leaves two sessions in the list. The new session takes the old one's place: same title, worktree, folder, pin and position, in the same window. The earlier conversation stays visible, also after several switches. The old session stops and is hidden from lists. It is not archived. It stays readable by id as read-only history, with a link to the current session.

- A switch waits while the session has a running monitor, messages waiting to send, a pending reply or running child sessions. The composer names what blocks it.
- Deleting the current session brings back the previous one.
- API, CLI and native tools: `continue` accepts the optional `replace_source` flag (`--replace-source`). Without it, Continue works as before. Agents that send a prompt to a replaced session receive `session_replaced` with the current session id.
- A remote computer on an older CompozyOS version receives a plain Continue, without the replacement.
- A remote device needs `settings:write` to read the agent list.

The daemon applies a new database migration at startup. Existing sessions are unchanged.
