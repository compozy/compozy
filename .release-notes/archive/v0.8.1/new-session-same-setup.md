---
title: New session with same setup
type: feature
---

Start a clean session for the same work in one step. **New session with same setup** creates a new,
empty session with this session's project, worktree, agent, folder, and profile. It also keeps the
model, reasoning effort, and speed that the composer shows. No conversation carries over, and the
new session has no parent.

- Open a session's `…` menu or right-click it, then choose **New from this → New session with same
  setup**.
- In the command palette, with a session window focused, search for "same setup", "new", "clean", or
  "fresh" in the **This session** group.

From a session window, the new session opens in that window. From a list outside a session window,
it opens in its own window. The action is available on live local sessions. Archived, subagent, system, and remote sessions do
not offer it. If
CompozyOS cannot keep the model, the new session starts with the agent's default model and a message
tells you.
