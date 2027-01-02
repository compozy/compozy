---
id: MS-worktree-config-bootstrap
area: MS
title: Configure future worktree creation without moving existing checkouts
persona: Dora
journey: J-worktree-management
expected: Worktree defaults, parent-workspace overlays, personal-profile and workspace-profile destination layers, copy and setup bootstrap, timeouts, discovery caching, and the default task mode apply live only to future operations; invalid values name the exact config key, adoption skips bootstrap, setup failure leaves a truthful ready-but-flagged worktree, and existing paths never move after a live config edit. A new worktree shares unchanged files with an existing checkout where the filesystem supports it, and its content equals a plain Git checkout.
entry_points: config.toml [worktrees].root|run_branch_namespace|copy_list|setup_command|setup_timeout|teardown_command|teardown_timeout|checkout_timeout|clone_checkouts|discovery_cache_ttl; [task.orchestration.profile].default_worktree_mode; active `--profile <name>` config context; compozy config show|list|get; compozy config set|unset --scope user|profile|workspace -o json; workspace named-profile config layer
qa_status: untested
bug_ids: BUG-20260813-default-home-global-config-reclassified; BUG-20260813-worktree-config-paths-not-mutable
fix_status: fixed
retest_status: pass
fix_commits: 2e741d9d; a216668f
evidence: /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-081758-371939-lab/qa-artifacts/qa/bootstrap-manifest.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/daemon-status-fixed.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/config-operator-home-list-fixed.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/config-worktree-slow-setup-fixed.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/browser-worktree-cancel-complete.json
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: RT-worktree-cli-lifecycle; TA-task-per-run-worktree-isolation
---

QA impact 2026-08-22: profile config layers add a writable personal-profile target and hard-cut the
user scope name. Reset for the Task 13 layered-write walk; historical worktree-bootstrap evidence is
still useful but does not settle the new destination matrix.

Walk: set one worktree value at each supported user, personal-profile, workspace, and
workspace-profile destination, then create a future worktree and verify the winning source and
destination in CLI, Settings, HTTP, UDS, and native config output. Existing checkout paths must stay
unchanged when the active profile or layer changes.

QA impact: Task 01 adds the worktree configuration lifecycle and bootstrap contract; Tasks 04 and
08 expose the default task mode and public documentation. The walk must compare defaults with a
workspace overlay, reject each invalid shape as `worktree_config_invalid`, and prove the minimal
setup environment contains no daemon secret or inherited `GIT_*` value.

2026-08-13 fix replay: a fresh isolated daemon retained the native operator home, registered it as
the default workspace, and exposed a running public status without reclassifying the operator's
global config. Public config mutation then applied and removed `worktrees.setup_command` live; a
browser creation reached pending setup and cancellation removed both its checkout and branch. The
remaining invalid-value, copy, failure, timeout, cache, and default-policy matrix continues in the
Task 10 charter.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

## Teardown removal walk

In an isolated lab, set `worktrees.teardown_command` and `worktrees.teardown_timeout` through
`compozy config set` and verify read-back plus `live` apply history. Verify user/profile/workspace
precedence, an explicit empty command disabling the inherited command, and rejection of zero timeout.

Create a worktree whose setup creates a marker. Teardown must read that marker in the checkout,
write an external cleanup marker using `COMPOZY_WORKSPACE_ROOT`, and emit stdout/stderr. Remove it
and verify cleanup happened before checkout deletion. Observe `worktree.teardown_output` on the
worktree event stream; secret-shaped output must be redacted. Repeat with exit 7 and a command
exceeding its timeout: one `worktree.teardown_failed` diagnostic appears and removal completes.

A denying `worktree.pre_remove` hook must leave both checkout and cleanup marker untouched, even
with force. Unset teardown, repeated removal and missing-checkout reconciliation must not run it.
Dismiss a failed/missing record with an existing path: dismissal must remain metadata-only.

Validation ownership: focused real-Git lifecycle integration and canonical removal/config suites;
public CLI/HTTP/SSE lab walk remains CI-owned under the issue's local machine constraint.

Repeat removal for a worktree owned by a named profile with a different teardown command and
shorter timeout. Confirm the owner profile wins over user/workspace defaults; an explicit empty
profile command disables inherited cleanup. Print a registered multiline secret across separate
writes to stdout and stderr: after completion, neither output event exposes either secret line.
Have teardown create a new unpushed commit and confirm normal removal refuses and retains the
checkout; explicit force follows the existing removal risk policy. Output and failure events for
per-run worktrees retain their run attribution.

## Large copy list

QA impact 2026-12-24: the copy of ignored files reads the complete Git list and no longer stops at 1 MiB of names.

1. In a repository with an ignored folder of 20,000 or more files, set `worktrees.copy_list` to that folder.
2. Create a worktree. Expect the same number of files in the folder of the new checkout and of the project.
3. Read the log. Expect one INFO event `worktree bootstrap files copied` with `files`, `missing` and `duration_ms`.
4. Add a symbolic link with a missing target to the folder and create a second worktree. Expect a ready worktree,
   `missing` at 1 and no link in the checkout.
5. Register a project on an external disk, make its folder unreadable, and create a worktree in another project.
   Expect a ready worktree.

## Shared files in new worktrees

QA impact 2027-01-01 (`worktree-cow-checkouts`, QA-001): every new worktree can share files, and
`worktrees.clone_checkouts` replaces `worktrees.clone_child_checkouts`. The steps below **passed** on 2027-01-01, with the
limits in the result. The times are not conclusive. The front matter stays `untested`, because the other sections of
this file have no new result. `RT-worktree-reconcile-branch-safety` has the interrupted creation, and `ET-swarm` has the
member checkouts.

Use macOS with APFS, an isolated lab and a clone of a repository with at least 25,000 tracked files. Keep the
repository and the worktrees root on one volume. Read the events in `$COMPOZY_HOME/logs/compozy.log` and match each
one by `worktree_id`. Do not use `du` to measure sharing, because it does not detect shared blocks.

### Disk use and method

1. With no config entry, run `compozy config get worktrees.clone_checkouts`. Expect `true`.
2. Run `compozy config set worktrees.clone_checkouts false --scope workspace`. Expect a `live` apply record and no
   restart. Record the free space of the volume.
3. Create three worktrees with `compozy worktree create`. Record each time and the change in free space.
   Expect one `worktree checkout ready` event for each ID, with `method=git` and `reason=disabled`.
4. Set the key to `true`. Create three more worktrees and record the same values. Expect `method=clone`,
   `donor=nearest` and `donor_changed_files` in each event. Compare the two changes in free space.
5. In each worktree, expect an empty `git status --porcelain`. Compare the paths, bytes and modes of one worktree of
   each set at the same commit. Expect no difference.
6. Edit one file in a worktree with shared files. Expect no change in the other checkouts.

### Every origin

1. Leave the key at `true`. Create one worktree from each of these: the CLI, the Web UI, a new session, a run and an
   isolated subagent.
2. Expect one event for each ID, with `method=clone`. Expect each worktree to reach `ready`.

### Build output and the Git hook

1. In the workspace root, prepare build output that Git ignores. Add it to `worktrees.copy_list`.
2. Change one source file in the target commit, so that the output is out of date. Give that source file an older
   modification time than the output in the checkout that CompozyOS selects.
3. Create one worktree with the key at `false` and one with the key at `true`. Build in both.
   Expect both builds to rebuild the changed source file.
4. Add a Git `post-checkout` hook that appends one line to a file outside the repository. Create a worktree with
   the key at `true`. Expect exactly one new line.

### Older key name

1. Run `compozy config set worktrees.clone_child_checkouts false --scope workspace`. Do not restart. Expect a warning on
   stderr that names `worktrees.clone_checkouts` and v0.10.0. Expect only `clone_checkouts` in the file.
2. Create a worktree. Expect `method=git` and `reason=disabled`.
3. Run `compozy config get` with each name. Expect `false` for both.
4. Repeat the read, the write and the unset with `compozy__config_get`, `compozy__config_set` and
   `compozy__config_unset`. Expect the same values and scope as the CLI.
5. Write only `clone_child_checkouts = false` into the file in an editor. Restart the daemon and create a worktree.
   Expect `reason=disabled`, one `config.deprecated_key` warning after the restart and no change in the file. A daemon
   that runs during the edit can log its own warning before it stops.
6. Set the value to `"yes"` in the file. Expect a rejection that names the key. Correct the file.
7. Set `worktrees.clone_checkouts` to `true`. Create a worktree and expect `method=clone`.

### Downgrade

1. Unset the key in the user, workspace and named profile files with the commands of the Worktree configuration page.
   Remove it from the profile file inside the workspace in an editor. Verify that no file contains it.
2. Start the previous release on a copy of the home. Expect a running daemon and no config error. Stop it. A release
   build asks for a sign-in while its daemon runs, but its `config` commands read local files when no daemon answers.
   Run `compozy config validate --workspace <path>` and `compozy --profile <name> config validate`. Expect `valid`.
3. Add `clone_checkouts` to each file of the copy, one at a time. Expect the previous release to reject the file and name
   the key.

### Result 2027-01-01

The walk ran at head `72103db49c` in an isolated lab, which was removed after the walk. Setup: macOS 27.3.1, Git 2.56.0
and a mock ACP provider. The repository had 33,092 tracked files: 33,079 regular files and 13 symlinks. It and the
worktrees root were on an APFS disk image that only the walk used. A disk image can be slower than the main volume.

| Section | Result | Evidence |
| --- | --- | --- |
| Disk use and method | pass | The default was `true`. Each change had `lifecycle: live`, `applied: true` and no restart. Each of the 6 creations had one event with the expected method. Two worktrees of one commit had equal paths, bytes and modes, and an empty status. An edit stayed in one checkout. |
| Every origin | pass | The CLI, the Web UI, a new session, a run and an isolated subagent each had one event with `method=clone`, `donor=nearest` and 33,079 shared files. All were `ready` and clean. |
| Build output and the Git hook | pass | The donor had the new source with a time before the output, and `make -q` in a copy of it reported no work. In both new worktrees, `make` rebuilt the output from the new source. The hook ran once. |
| Older key name | pass | All 7 steps gave the expected values. The native tools gave the same values and the workspace scope. |
| Downgrade | pass, with a limit | Release 0.8.23 ran on a copy of the home. It reported `valid` for the workspace and the named profile. It rejected the key by name in the user, workspace and profile files. |

Measured values, in run order. Free space is the change on the disk image.

| Key | Free space used | `duration_ms` | Time until `ready` (s) | Load, start to end |
| --- | --- | --- | --- | --- |
| `false` | 526.1 MB | 10,689 | 11.20 | 38.4 to 37.7 |
| `true` | 18.1 MB | 9,955 | 10.72 | 36.5 to 42.5 |
| `false` | 525.8 MB | 10,786 | 11.27 | 45.7 to 40.6 |
| `true` | 17.3 MB | 12,122 | 12.76 | 37.8 to 39.5 |
| `false` | 526.1 MB | 15,080 | 16.87 | 39.3 to 38.5 |
| `true` | 17.5 MB | 11,342 | 12.68 | 42.3 to 44.4 |

- The disk result is clear. File data that one worktree did not share was 4 KB with the key at `true`, and 504 MB with the
  key at `false`. The other 17 to 18 MB are the Git index (4 MB) and filesystem metadata.
- The time result is **not conclusive**. Other work kept the load above 36, and the two sets overlap.
- Downgrade limit: the walk used no account, so release 0.8.23 resolved the workspace and the profile through its
  `config` commands with its daemon stopped. No session started on that release.
- The first browser attempt typed into the dialog when it opened, and the name was lost. No worktree was created. The
  second attempt waited 1.5 seconds and succeeded. The walk did not find the cause of the first attempt.

### Result 2026-12-21

This result is for `swarm-cow-checkouts`. The step numbers refer to the steps of that date, which this file no
longer contains. It proves nothing about the steps above.

The full walk ran at head `2be88ee4d`. One short check ran at head `efafb2ffd`, which adds the check for
colliding index paths. Setup: macOS 27.2.1, Git 2.56.1, one APFS volume and an isolated lab. The sessions used a
mock ACP provider, not a live one. The repository had 30,011 index entries: 30,000 regular files, 10 symlinks and
1 gitlink, with about 1,045 MB of content.

| Step | Head | Result | Evidence |
| --- | --- | --- | --- |
| 1 | `2be88ee4d` | pass | The value was `true`. |
| 2 | `2be88ee4d`, `efafb2ffd` | pass | The event had `method=clone` at both heads. |
| 3 | `2be88ee4d` | pass | The record had `lifecycle: live`, `applied: true` and `restart_required: false`. The daemon PID and the existing checkouts did not change. |
| 4 | `2be88ee4d` | pass | The event had `method=git` and `reason=disabled`. The checkout was complete. |
| 5 | `2be88ee4d` | pass | The native tools gave the same value and the workspace scope. |
| 6 | `2be88ee4d` | pass | The error for the file named `worktrees.clone_child_checkouts`. |
| 7 | `2be88ee4d` | pass | Both worktrees were ready and clean. The count of child checkout events stayed at 31. |
| 8 | `2be88ee4d` | pass | No config file contained the key. Release 0.8.14 started on a copy of the home and reached `ready`. With the key, it refused to start and named `worktrees.clone_child_checkouts` as an unknown key. |

- In step 6, `compozy config set` with the value `yes` also fails. Its error is `parse bool value "yes"` and does not
  name the key.
- In step 6, `compozy config reload` returned `applied: true` while the workspace file was invalid. It reported only
  the user config.
- In step 8, the copy did not contain the worktrees or the checkpoint store.
