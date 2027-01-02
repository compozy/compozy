## 0.8.24 - 2027-01-02

### Bug Fixes

- Publish CompozyOS packages after the Windows install check
- Start Antigravity through the CompozyOS provider proxy and read its full quota (#2718)
- Settle sessions interrupted before their agent process was recorded (#2711)
- Keep raw ConPTY terminal input visible on Windows (#2719)

### Features

- Group the CompozyOS Pinned and Always-on shelves like Archived (#2713)
- Bring the CompozyOS phone sessions in line with the desktop (#2722)
- Share files between CompozyOS worktrees with copy-on-write checkouts (#2729)

### Testing

- Close the Sessions dialog before the always-on shelf test narrows scope (#2723)

### Release Notes

#### Features

##### New worktrees share unchanged files with a checkout you already have

Every new worktree can now share the disk blocks of unchanged files with an existing checkout of the same repository.
Before, only Swarm members with their own working copy did this. Each other worktree added a full copy of the tracked files to the disk.

- **Where it applies.** Worktrees from the CLI, the app, native tools, sessions, forks, runs, isolated subagents and moved sessions.
  Existing and adopted worktrees do not change.
- **Where it works.** macOS with APFS, and Linux with btrfs or XFS with reflink. Linux sharing was not measured. Other systems keep the plain
  Git checkout.
- **What you get.** The same paths, content and file modes as a plain Git checkout. Sharing never brings uncommitted changes,
  untracked files or ignored files from the other checkout. `copy_list` can still copy ignored files from the workspace root.
- **Builds.** All shared files get the start time of the new checkout, not the time of the other checkout.
- **Disk use.** `du` and Finder count the full size of each worktree. Compare the free space of the volume instead.
- **Off switch.** Run `compozy config set worktrees.clone_checkouts false --scope user`. The key applies live to later creations only.

**Migration notes**

- **The config key has a new name.** `worktrees.clone_checkouts` replaces `worktrees.clone_child_checkouts` and controls every new worktree.
  If you saved the older key as `false`, no new worktree shares files.
  - A saved `config.toml` can keep the older key. No release removes it.
  - `compozy config get`, `set` and `unset` and the native config tools accept the older name until v0.10.0. Change your scripts before that release.
- **The log event has a new name.** `worktree checkout ready` replaces `worktree child checkout ready`. Each creation writes one event with the
  `method` and, for plain Git, the `reason`.
- **A Git `post-checkout` hook can receive `GIT_DIR`.** `git worktree add` does not set it. If your hook runs Git in another repository, unset
  `GIT_DIR` first.

**Before a downgrade:** an older daemon rejects a config file that contains `worktrees.clone_checkouts`. Unset the key in each file that has it.
If you need the value, write it down first. Run the workspace command in each workspace that has the key.

```bash
compozy config unset worktrees.clone_checkouts --scope user
compozy config unset worktrees.clone_checkouts --scope workspace
# For each named profile that has the key:
compozy --profile <name> config unset worktrees.clone_checkouts --scope profile
```

No command writes the profile file inside a workspace. If you added the key there, remove it in an editor.
After the downgrade, you can set `worktrees.clone_child_checkouts` in v0.8.15 or later. CompozyOS never adds either key by itself.

See [Share unchanged files between worktrees](https://compozy.com/docs/worktrees/configuration#share-unchanged-files-between-worktrees).
