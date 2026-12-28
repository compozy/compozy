---
title: Restart a Swarm member without losing its work
type: feature
---

A Swarm member can now start again with a fresh context. It keeps its name, working copy, branch, commits
and uncommitted files. The lead writes a new brief, and `ext__swarm__restart` opens a new session for the member.

- The lead restarts a member for an unrelated task, or when the member repeats small variants without a result.
  Swarm never restarts a member without a call.
- The earlier session stays archived and readable. Open the member in the panel to see **Earlier sessions**.
- The token totals and the spend limit include all sessions of the member.
- If CompozyOS stops during a restart, Swarm completes or cancels it after the next start. The files stay.
- An extension can pass `worktree_id` to `sessions/children/create` to start a child on a checkout that it created.

The upgrade changes the Swarm database, and an older release cannot open it.
Make a [backup](https://compozy.com/docs/operations/backup-and-restore/) before you upgrade.
See the [Swarm guide](https://compozy.com/docs/extensions/swarm/#restart-a-member).
