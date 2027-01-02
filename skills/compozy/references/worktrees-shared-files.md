# Shared Files In New Worktrees

Every worktree that CompozyOS creates can share the disk blocks of unchanged files with an existing
checkout of the repository. This includes the CLI, Web, native tools, sessions, forks, runs, isolated
subagents, child sessions and moved sessions. Adoption writes no files. Both checkouts must be on one volume.
Sharing works on macOS with APFS, and on Linux with btrfs or XFS with reflink (not measured on Linux).
Paths, content and modes equal a plain Git checkout. Sharing never brings uncommitted changes,
untracked files or ignored files from the other checkout. After the checkout, `copy_list` can still copy
ignored files from the workspace root, except in child checkouts that an extension creates. Each worktree
keeps its files when the other checkout is removed.

## Selection Of The Checkout

CompozyOS selects the checkout with the fewest changed files among at most 8 commits with the nearest
dates. The search has a limit of 5 seconds. A child with base `caller_head`, such as an `own` Swarm member,
uses the caller's checkout without a search. `du` and Finder count the full size of each worktree. Compare
the free space of the volume to measure the real use.

## Git Hook

With sharing on, a Git `post-checkout` hook can receive `GIT_DIR`. A hook that runs Git in another
repository must unset it first.

## Log Event

Each creation logs `worktree checkout ready` at INFO in `$COMPOZY_HOME/logs/compozy.log`, with
`worktree_id`, `duration_ms` and `method`:

- `method: clone` adds `donor` (`nearest` or `caller`), `cloned_files` and `git_files`. With `nearest`, it
  also adds `donor_changed_files`, the paths that differ between the two commits.
- `method: git` adds `reason`. Git wrote every file, and the checkout is complete. A reason is not a failure.

| Reason                                                              | Cause                                                              |
| ------------------------------------------------------------------- | ------------------------------------------------------------------ |
| `disabled`                                                          | `worktrees.clone_checkouts` is `false`                             |
| `donor_distant`                                                     | Each remaining checkout differs in more than half of the files     |
| `donor_unavailable`                                                 | No checkout can be used, or the search failed or reached its limit |
| `branch_moved`                                                      | The branch of the new worktree moved after the search              |
| `unsupported_platform`, `unsupported_filesystem`                    | The system or the two paths cannot share blocks                    |
| `sparse_checkout`, `object_format`, `line_endings`, `index_version` | The repository or index format is not supported                    |
| `path_collision`                                                    | Two paths differ only in case or Unicode form                      |
| `clone_failed`                                                      | No file was shared                                                 |

## Turn Sharing Off

To turn sharing off, set `worktrees.clone_checkouts` to `false`. Read `references/configuration.md` for
scopes, the older key name and the downgrade steps.
