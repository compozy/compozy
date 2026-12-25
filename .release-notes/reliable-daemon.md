---
title: A daemon that starts and keeps its work
type: fix
---

- One damaged session, project, agent, Loop or attachment no longer stops the daemon start. CompozyOS holds the item back, and `compozy doctor` names it with the next step.
- An archived profile with an unfinished Loop run no longer stops the next start. The run stays frozen.
- A pasted image stays in the conversation. The limit of the attachment store changes from 200 to 5,000 files.
- A command of an agent no longer stops when the terminal limit is full. A limit refuses new terminals only. The defaults are now 32 terminals for each project and 128 in total.
- Commit, push, pull request and update commands no longer stop after 30 seconds. A new worktree starts from the current default branch of the remote, and **Changes** no longer lists the commits of other people.
- An MCP tool call can run for 5 minutes by default. Set `mcp.tool_call_timeout` to change the limit.
- A message that the daemon accepted is not lost when the window or the phone app closes the connection.
- The daemon starts faster, opens long sessions with less data, and writes much less telemetry to disk.
- A headless browser writes its last cookie changes before it stops. Earlier releases could leave a login that you imported in the cookie file on disk.
