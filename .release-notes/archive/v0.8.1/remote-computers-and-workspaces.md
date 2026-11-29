---
title: Remote computers reconnect on their only route, Windows projects on other drives, and Additional Dirs in worktrees
type: fix
---

- **Reconnect with a single route.** Two connection drops within ten minutes could hold a remote
  computer's only working route for five minutes. CompozyOS still prefers other routes. When none
  connects, it now retries the held route five seconds after the last drop. When a second route
  works, the five-minute hold still protects against switching back and forth. The controller log
  now records why an active route dropped.
- **Projects on another Windows drive.** On Windows, adding a project on a different drive from the
  CompozyOS home failed with a server error. Desktop onboarding, **Add project**, and
  `compozy workspace add` now accept it.
- **Additional Dirs in worktree sessions.** A session bound to a worktree ignored the project's
  Additional Dirs, so the agent could not read files there, even with `approve-all`. Worktree
  sessions now get the same Additional Dirs as sessions in the main checkout. This applies when you
  create or resume a session and to the first prompt of a fork or continuation. The session's
  permission mode applies to every directory.
