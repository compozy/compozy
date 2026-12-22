---
title: Swarm members share unchanged files with the lead's checkout
type: feature
---

A Swarm member with its own working copy can now share the disk blocks of unchanged files with the
checkout of the session that added it. Before, each member added a full copy of the tracked files to
the disk.

- **Where it works.** macOS with APFS, and Linux with btrfs or XFS with reflink. Linux sharing was not
  measured. Other systems keep the plain Git checkout.
- **What the member gets.** The same content as a normal checkout of the commit. Uncommitted changes
  and untracked files of the caller never reach the member. Other worktrees do not change.
- **Disk use.** `du` still counts the full size of each checkout, because it does not detect shared
  blocks.
- **Off switch.** Set `worktrees.clone_child_checkouts` to `false`. The key applies live to later
  creations only.
- **Diagnosis.** The log event `worktree child checkout ready` gives the `method` and, for plain Git,
  the `reason`.

**Before a downgrade:** an older daemon rejects a config file that contains
`worktrees.clone_child_checkouts`. If you set the key, run
`compozy config unset worktrees.clone_child_checkouts` for each scope that contains it.
