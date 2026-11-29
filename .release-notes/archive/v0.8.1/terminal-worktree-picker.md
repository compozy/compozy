---
title: Choose a worktree when you open a terminal
type: feature
---

In a single project, you can now choose where a new terminal starts. Before, the Terminal app always
started in the project root, unless you switched to **All projects**.

- **Dock.** When the project has a ready worktree, the Terminal item opens the terminal launcher for
  that project. It lists the project root, its worktrees, and the project's running terminals. The
  root is selected, so Enter still opens a terminal there.
- **New in a Terminal window.** When the project has ready worktrees, **New** opens a menu with
  **Project root** and each worktree. If a worktree is no longer available, the next terminal from
  that window starts in the project root.
- **Worktree label.** A terminal that runs in a worktree shows the worktree name in its head, so you
  can tell terminals apart.

Projects without worktrees work as before.
