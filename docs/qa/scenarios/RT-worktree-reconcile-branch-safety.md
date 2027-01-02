---
id: RT-worktree-reconcile-branch-safety
area: RT
title: Reconcile missing worktrees and reclaim only unchanged run branches
persona: Théo
journey: J-worktree-management
expected: Removing a checkout outside Compozy creates a missing tombstone without deleting sessions, runs, events, or branches; restore accepts only the recorded Git identity, normal removal preserves branches, and automatic reclamation deletes only a Compozy-created run-namespace branch whose ref still equals its recorded head.
entry_points: compozy worktree list --refresh|adopt|inspect|remove|dismiss -o json; HTTP/UDS list|adopt|inspect|remove|dismiss routes; worktree.missing|removed|branch_reclaimed events; Workspace menu nest Resolve
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/browser-worktree-stream-proof.json; internal/daemon/daemon_worktree_e2e_integration_test.go; /Users/pedronauck/dev/qa-labs/compozy-pr-410-review-evidence-20260815-055849-475301-lab/qa-artifacts/qa/screenshots/remove-worktree-confirmation.png; /Users/pedronauck/dev/qa-labs/compozy-pr-410-review-evidence-20260815-055849-475301-lab/qa-artifacts/qa/api-workspaces.json
last_report: docs/qa/reports/2026-08-15-pr-410-review-evidence.md
overlaps: RT-worktree-web-missing-resolution; RT-worktree-web-removal-two-step; RT-worktree-exit-merged-cleanup
---

QA impact: Tasks 01, 02, and 06 expose reconcile, removal, and recovery. The walk must replace the
old path with another repository, move both eligible and changed run branches, and prove no
workspace prune, cascade, unsafe leftover deletion, or compare-and-delete race can lose history.

2026-08-15 entry move (reset to untested): the Workspaces overview became the Command-Tab
switcher and no longer carries Resolve; the web entry is the menubar Workspace menu nest. CLI,
HTTP/UDS, and event legs are untouched by the redesign — the reset covers the web entry leg only.


2026-09-16 bulk-removal impact: both menubar and overview expose bounded selection and individual
missing-record resolution. Verify mixed and missing-only selections, Escape/Shift/select-all,
active/foreign/archived/discovered exclusions, immutable targets during live updates, per-item
partial results and failed-only retry. Metadata dismissal preserves replacements and history;
repeated dismissal and refresh/restart stay clean. No force or session stop is implicit.
Current run: `docs/qa/reports/2026-09-16-worktree-bulk-delete.md` (targeted rendered and API evidence recorded; final CI pending).

2026-10-24 removal recovery regression: a locked, empty orphan must refuse unforced removal by
registered ID and discovered path, preserving its folder and Git lock; explicit force removes
both. Interrupt an orphan removal after deleting its folder but before clearing its Git entry.
Retry and boot recovery must clear only that entry before emitting `worktree.removed`, preserve an
unrelated stale entry, and remain retryable while cleanup fails. If the saved Git backlink changes,
even force must preserve the registration and the other checkout. These cases are owned by
`TestWorktreeLifecycleIntegration` in `internal/worktree/worktree_integration_test.go`; validation
uses real isolated Git repositories and the race detector.

## Missing registration removal regression: GitHub #1011

In an isolated lab, create a managed worktree, remove its checkout externally, and refresh until its state is `missing`.

- `worktree remove <id> --force` removes it from visible catalogs without Git commands, hooks, or filesystem deletion. Repeat removal is idempotent and historical attribution remains retained.
- Recreate the saved path with a sentinel before removal. Removal must fail closed and preserve the sentinel.
- Bind a session before removing its checkout. Even a stopped session blocks removal until archived; `--force` does not bypass this guard.
- A running exit operation blocks metadata dismissal until the exit operation terminates, even after reconciliation marks its checkout missing.
- Ordinary removal preserves the branch. `--delete-branch` remains a separate opt-in governed by the existing branch ownership, occupancy, and merge-safety checks.

Repeat metadata-only removal through CLI/HTTP and the native tool after deleting the parent project folder as well. The retained project registration must allow the lifecycle guard to run; a ready or recreated checkout must still refuse filesystem removal.

2026-11-13 #1663 impact: remove a registered checkout with a large dependency tree.
Verify the active path and Git registration disappear while staged bytes still exist under the
managed root's `.compozy-trash/<id>`, and another operation acquires the repository lock before collection.
Inject cross-volume rename failure and retain synchronous safety behavior. Restart the collector
with leftovers, inject CPU pressure, cancel and join it, then resume cleanup; a symlink to an
external sentinel must preserve that sentinel. Failed fenced rereads must restore the original ID,
and repeating removal must reconcile an abandoned `removing` row without restart. Existing
`TestServiceRemoveAndRecover` and `TestWorktreeLifecycleIntegration` own these invariants. The real
Git test logs a single CI latency/file-count sample; no local runtime or performance claim is made.

Also restart with a profile-specific worktrees root, including an archived owner, and confirm its
marked trash is collected. Leave sentinels in an unmarked `.compozy-trash` and system `.Trash`;
confirm they survive and removal falls back synchronously without adopting either directory.
A populated submodule must retain Git's non-force refusal; a forced removal uses the synchronous
path and preserves the external submodule source repository.

Inject a tracked write immediately before rename: non-force removal must restore those bytes and
keep the ready Git registration. Reject adoption under a trash root and preserve preexisting
registered checkouts found there, including nested paths. Reuse an ID with old staged bytes and
confirm synchronous removal succeeds without overwriting the previous discard.

If restoring a refused staged checkout fails, its record stays `removing` and collection keeps
its bytes. Retry removal after freeing the original path: recovery verifies the saved Git pointer,
restores the checkout and repeats safety checks before permitting any discard. Relative Git
pointers and orphaned checkouts use synchronous removal.

Fail the removal state write after staged Git registration cleanup. Both repeating removal and
boot recovery must mark the row removed without restoring an unregistered checkout, emit one
removed event, and leave staged bytes until collection succeeds. An unavailable session inventory
during recovery must retain the removing fence and staged bytes until a later successful retry.
Approval must be durable before Git cleanup; failed Git cleanup must restore a usable checkout
with a clean Git status. After a non-force late-change refusal and a failed restore, externally
prune Git registration, then retry, restart and collect: the refused bytes and branch must remain,
the record must stay `removing`, and no removed event may be emitted. The existing real-Git
lifecycle suite owns these recovery and data-preservation invariants.

Repeat the post-Git-cleanup state-write failure and approved-cleanup rollback cases with the managed
root configured through a directory symlink. Retry and boot recovery must reach `removed`; failed
Git cleanup must restore a usable `ready` checkout with clean status. Collection must finish through
the alias while a symlink at the trash directory itself remains refused.

Use literal root names containing `%`, `%20` and decomposed Unicode as well. Interrupt before
staging with the original checkout intact: an unavailable session inventory must leave a retryable
ready checkout, not a permanently removing row. Repeat post-Git-cleanup recovery and collection
under each literal root; staging must not create a decoded or Unicode-normalized sibling root.

## One damaged worktree

QA impact 2026-12-24: one worktree that the daemon cannot read stops neither the start nor the list.

Use an isolated lab with two managed worktrees and a user that is not root.

1. Remove all permissions from the parent folder of one checkout with `chmod 000`.
2. Run `compozy worktree list --refresh -o json`. Expect both worktrees with the state `ready`. Expect a read
   error in the status of the damaged one only.
3. Stop the lab daemon while it creates a third worktree, make the folder of that checkout unreadable, and start
   the daemon. Expect a ready daemon and one WARN event `worktree recovery waits for the next daemon start` with the
   worktree ID.
4. Restore the permissions and restart. Expect the third worktree to be `ready` or `failed`, not `pending`.
5. Remove all permissions from one folder of `$COMPOZY_HOME/browser/profiles-v2` and restart. Expect a ready
   daemon, one WARN event `Cannot clean all Chromium profile locks.` and a browser that opens in another profile.

## Interrupted creation with shared files

QA impact 2027-01-01 (`worktree-cow-checkouts`, QA-001): every new worktree can share files, so a stop can interrupt an
ordinary creation after shared files exist. The steps below **passed** on 2027-01-01. The front matter stays `untested`,
because the other sections of this file have no new result.

Use macOS with APFS, an isolated lab and a repository with at least 25,000 tracked files. Leave
`worktrees.clone_checkouts` at `true`.

1. Record `git worktree list --porcelain`, the branches and the `git status --porcelain` of each checkout.
2. Run `compozy worktree create`. Wait until the new folder shows `locked initializing` and contains files.
3. Record the worktree ID, the lock and the private size of some files. Expect a private size near zero. Do not use `du`.
4. Kill the lab daemon process. If the creation completed first, repeat with a new name. To keep the folder stable for
   step 3, a script can pause the lab daemon process with `SIGSTOP` when the folder has some hundred files.
5. Read the log. Expect no `worktree checkout ready` event for this ID.
6. Restart the lab daemon. Expect the folder, the new branch and the Git registration to be gone.
7. Repeat step 1. Expect no change in the other checkouts and branches.

This policy is for ordinary worktrees. An extension child keeps changed files, as the next section describes.

### Result 2027-01-01

The walk ran at head `72103db49c` in an isolated lab. Setup: macOS 27.3.1, Git 2.56.0, an APFS disk image and a
repository with 33,092 tracked files. All 7 steps passed.

- The daemon was killed in two creations. The locked folders had 1,123 and 1,262 files. The measured files had a private
  size of 0.
- After each kill, the folder, the lock and the branch were still there. No ready event had the worktree ID.
- After each restart, the folder, the branch and the Git registration were gone. The record was `failed`, with the error
  `creation interrupted by daemon restart`.
- In the second creation, the 13 other checkouts had the same commit, branch and empty status before and after. In the
  first one, a script error left no status to compare, so that comparison does not count.

## Interrupted shared child checkout

The 2026-12-21 result describes the earlier rollback policy. The current recovery steps require a new walk.

Use macOS with APFS, an isolated lab and a repository with at least 25,000 tracked files.

1. Record `git worktree list --porcelain`, the branches and the lead's `git status --porcelain`.
2. Add an `own` Swarm member. While the new checkout shows `locked initializing`, kill the lab daemon process.
   Verify that a partial checkout exists on disk. If the add completed first, repeat with a new name.
3. Record the checkout path, branch, commit and Git status. Include untracked and ignored files.
4. Restart the lab daemon. Verify the lead's checkout and other worktrees are unchanged.
5. For a clean locked checkout, verify recovery removes the checkout, registration and new branch. Expect a `failed` record.
6. Repeat with tracked deletions and untracked files in the locked checkout. Expect a ready daemon and a `pending` record.
7. Run `compozy worktree inspect <id> --workspace . -o json`. Verify the original path, branch, `created_head` and `pending_phase: checkout`.
8. Verify cancellation, retry and guarded discard keep the files, lock, branch and ID. Expect no child session.
9. Repeat with an unreadable index or Git pointer. Verify startup preserves the pending reservation, checkout, registration and branch.
10. Preserve a separate backup. Have the repository owner reconcile the files and index with the recorded commit.
11. Verify clean status, including ignored files. Retry the original request. Verify the child uses its original ID and commit.
12. Repeat with a repaired checkout that Git completed and unlocked. Verify retry registers the same directory without replacing it.

### Result 2026-12-21

This walk ran at head `2be88ee4d`. The later check at `efafb2ffd` did not repeat it. Setup: macOS 27.2.1, Git 2.56.1,
one APFS volume, an isolated lab and a mock ACP provider. The repository had 30,011 index entries.

| Step | Result | Evidence |
| --- | --- | --- |
| 1 | pass | The walk recorded the registrations, the branches and the lead status before each add. |
| 2 | pass | Two adds were interrupted with `SIGKILL`, and both showed `locked initializing`. After 1.07 s the checkout had directories and one file. After 4.88 s it had 15,432 of 30,001 files. |
| 3 | pass | Both times, the partial checkout, its registration and its branch were gone after the restart. The record was `failed` in phase `checkout`. The lead status, the other registrations and the other branches did not change. No probe directory remained. |
| 4 | pass | Both new members had `method=clone`, 29,999 cloned files, one Git file and an empty status. `duration_ms` was 11034 and 7363. The daemon deleted older checkouts at the same time, so do not use these times. |

Existing behavior outside this change: the interrupted member stays in the Swarm roster as `adding` after the restart.

2026-12-24 impact: in a repository whose only remote is `upstream` with the default branch `trunk`,
`remove --delete-branch` must keep `trunk` with the reason `default_branch` and must delete a merged feature
branch. Delete the symbolic reference `refs/remotes/upstream/HEAD` and repeat. The deletion must fail with
`delete_failed`, and `detail` must give the `git remote set-head` command.

## Interrupted member checkout

1. Stop the daemon during creation of a member checkout. Start the daemon again.
2. Commit on the lead branch and retry the same member. Verify the original base commit.
3. Repeat without a retry. Verify that recovery releases the slot after a safe rollback.
4. Repeat with a new commit on the member branch. Verify that recovery keeps the branch and reports the incomplete rollback.
5. Stop the daemon after Git releases the initialization lock and before the daemon records the copy phase.
6. Restart the daemon. Verify the same clean checkout is `ready` with `setup_state=failed` and no rollback error.
7. Retry the same member. Verify the original checkout and commit. Repeat with guarded discard before session acceptance.
8. Repeat with an untracked file or detached HEAD. Verify the checkout stays pending and the retry preserves it.

## Verify the checkout before recovery

1. Retry a child named `topic` after its base `origin/topic` advances.
2. Verify the checkout retains its original commit and tracks `origin/topic`.
3. Repeat with another branch name. Verify the child has no upstream.
4. Use a disposable checkout whose `core.worktree` points to a different directory. Keep a local edit in the checkout.
5. Restart the daemon. Verify retry and discard preserve the file, branch and reservation.
6. Repeat after Git releases the initialization lock. Verify the daemon keeps the pending reservation until the owner corrects the setting.
7. Repeat with a clean directory named with one space. Verify recovery preserves the edit even when Git reports clean status.

## Interrupted creation with missing Git registration

1. Interrupt checkout after Git writes some files and removes its admin entry.
2. Keep the original `.git` pointer and files that match the recorded commit.
3. Confirm rollback moves the directory to the recoverable sibling before it deletes the new branch.
   Write through a file handle opened before rollback. Confirm the write survives in the sibling.
4. Repeat with an older failed row. Confirm boot recovery clears the rollback error and retains the original cause.
5. Repeat with an ignored file, an edited file, or a missing pointer.
6. Confirm rollback preserves the files and branch. Check that the error gives the path and the recovery step.

`TestWorktreeLifecycleIntegration` injects the interrupted state in a real Git repository.
