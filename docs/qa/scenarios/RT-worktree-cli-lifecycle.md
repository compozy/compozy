---
id: RT-worktree-cli-lifecycle
area: RT
title: Manage a worktree lifecycle through structured CLI output
persona: Ada
journey: J-worktree-management
expected: Creating, cancelling, adopting, listing, inspecting, refreshing status, executing or cancelling an assisted exit, refusing an unsafe removal, forcing removal, and dismissing through `compozy worktree` never falls back to the workspace root; every `<ref>` verb behaves the same for a name or ID, returns truthful structured output and deterministic exit codes, and remove → dismiss makes the old name reusable without losing ID-addressed history.
entry_points: compozy worktree list|create|cancel|adopt|inspect|status|exit|commit|push|pr|exit-cancel|remove|dismiss -o json|jsonl
qa_status: untested
bug_ids: BUG-20260814-worktree-mutation-output-loses-identity
fix_status: fixed
retest_status: pass
fix_commits: working-tree
evidence: /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/cli-worktree-create.jsonl; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/cli-worktree-dirty-exit-remove.jsonl; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/cli-worktree-force-remove.json; internal/daemon/daemon_worktree_e2e_integration_test.go; /Users/pedronauck/dev/qa-labs/compozy-worktree-lifecycle-fixes-20260815-004729-655016-lab/qa-artifacts/qa/logs/cli-retest-status-by-name.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-lifecycle-fixes-20260815-004729-655016-lab/qa-artifacts/qa/logs/cli-retest-remove-by-name.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-lifecycle-fixes-20260815-004729-655016-lab/qa-artifacts/qa/logs/cli-retest-dismiss-by-name.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-lifecycle-fixes-20260815-004729-655016-lab/qa-artifacts/qa/logs/cli-retest-recreate-same-name.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-lifecycle-fixes-20260815-004729-655016-lab/qa-artifacts/qa/logs/cli-retest-old-id-tombstone.json
last_report: docs/qa/reports/2026-08-14-worktree-lifecycle-fixes.md
overlaps: RT-worktree-api-surface-parity
---

QA impact: Task 02 adds the public worktree CLI lifecycle. The Phase C walk must cover an empty
list, pending-to-ready creation, cached and refreshed status, the dirty two-step removal refusal,
creation cancellation, adoption retry, forced removal, tombstone dismissal, and structured not-found behavior.

QA impact: Task 05 adds assisted exit verbs. The Phase C walk must verify the suggested action,
blocked reasons, operation id, cancellation, and exactly one successful completion action.

2026-08-14 lifecycle fix flag: cross a name through inspect, status, create cancel, exit actions,
exit cancel, remove, and dismiss; then recreate the dismissed name and confirm the old row remains
readable by ID.

2026-08-14 targeted walk and governed replay: status, remove, and dismiss accepted the name and
returned the canonical row identity. The catalog name was reused with the intentionally retained
Git branch, producing a distinct ready row while the dismissed predecessor remained readable by ID.

2026-10-19 #813 impact: `remove` and `dismiss` accept `--delete-branch` (and `dismiss` accepts
`--force` for unmerged branches). Receipts gain a `branch` object only when the flag is used; plain
calls are unchanged. Isolated-lab walk on 2026-10-19 verified a plain removal receipt without
`branch`, a `root_checkout_branch` refusal, a branch-only retry on the already-removed record, and a
`not_fully_merged` refusal followed by `--force` deletion. Evidence is in the PR description.

2026-10-19 merge-train branch-safety follow-up: force must keep branches when a remote exists
without a known `origin/HEAD`; a replacement registration at a dismissed record's old path must
remain unchanged, with the old branch kept. Git read failure/cancellation must preserve the
original error instead of claiming `branch_absent`, and a subsequent valid retry must acquire the
released usage/repository locks. The existing real-Git lifecycle integration suite passes these
cases with race detection, including default `trunk`, replacement branch and failed-read retries.

2026-10-20 discovered-removal impact: `remove --path <listed path>` removes a discovered checkout
without adoption. Isolated-lab walk on 2026-10-20: a prunable entry cleared; a dirty checkout
refused with `worktree_dirty_requires_force` (exit 65, file kept) and `--force` removed it while its
branch survived; `<ref>` plus `--path` and `--path` plus `--delete-branch` fail as usage errors.

2026-10-24 #953 impact: a checkout whose `.git` link is gone while Git lists it as prunable (an
interrupted removal) must refuse `remove <ref>` and `remove --path <listed path>` with
`worktree_checkout_orphaned` (exit 65, folder kept, `risk.leftover_files` > 0, a detached HEAD's
unique commits in `risk.unpushed_commits`), never a 500 `worktree_removal_failed`. `--force` deletes
the folder and clears only that Git entry; the record becomes removed and the path leaves
`git worktree list`. Text output names the reason after the code. A record left `removing` by a
daemon stop returns to `ready` on boot without failing startup.

For an interrupted extension child, use the pending reservation checks in `RT-worktree-reconcile-branch-safety`.
In a disposable workspace, keep one ignored file in a child checkout with the `initializing` lock.
Restart the daemon. Run `compozy worktree cancel <name> --workspace .`. Expect refusal.
Inspect the original ID. Verify the pending reservation, path, branch, lock and ignored file.
Preserve the ignored file outside the checkout. Verify clean status. Cancel by ID and verify the reservation and checkout disappear.
Verify that the saved file remains intact.

The following case covers a CLI creation that returns a failure while the daemon runs.

2026-10-31 #1078 impact: a creation whose branch or checkout phase fails must stay listed as
`failed` with `pending_phase` and a redacted `create_error`, never vanish as `worktree_not_found`.
Rollback removes the linked checkout and its Git admin entry first — including the locked,
half-written checkout a killed `git worktree add` leaves — and deletes the branch only when the
creation minted it and the checkout is gone; an incomplete rollback keeps the branch and says
`rollback incomplete`, and the next daemon start retries that rollback only for the checkout and
branch Git still attributes to the record (never force-removing a replacement checkout or a moved
branch), then keeps only the original cause. Isolated-lab walk on 2026-10-31 (30,000-file repo,
`worktrees.checkout_timeout = "150ms"`): `create` returned `pending`; `inspect` showed `failed`,
`pending_phase: checkout` and the `checkout exceeded worktrees.checkout_timeout` cause, with a
"Creation Failure" section in text output; `git worktree list` listed only the main checkout, with
no `.git/worktrees` entry and no `big-one` branch; the daemon log held a WARN
`worktree creation failed and was rolled back`; `logs --type worktree.creation_failed` returned the
event with phase and cause; `session new --worktree big-one` refused with `worktree_not_ready` and the
cause; `dismiss` released the name, and after raising the timeout to `15m` the same name reached
`ready`. Evidence is in the PR description.

2026-11-03 #1165 impact: a worktree whose recorded base ref was deleted (a merged integration branch)
must follow the normal removal policy instead of failing with `worktree_safety_check_failed`.
Isolated-lab walk on 2026-11-03 with two worktrees based on `feat/integration`, one merged into
`main`, then `feat/integration` deleted: the base build refused both, even with `--force`, with
`worktree_safety_check_failed` (exit 65). The fixed build refused the unmerged one with
`worktree_unpushed_requires_force` (exit 65, `risk.unpushed_commits` 1, file kept), `--force`
removed it, and the merged one removed without `--force`. Evidence is in the PR description.

2026-11-13 #1663 impact: preview a clean, dirty and unknown target together with
`remove clean dirty unknown --dry-run -o json`; verify ordered per-item risk/refusals and unchanged
files, state and hook counts. Omit `--dry-run` and confirm one refusal does not stop clean removal,
partial failure exits nonzero, and singular JSON receipts remain unchanged. Repeat a failed
`removing` target by ID without restarting. The existing CLI and real-Git lifecycle suites own
coverage; this revision uses CI only under the operator's local-verification prohibition.

2026-12-24 impact: with `status.showUntrackedFiles=no` in the Git configuration and one new file in the
checkout, `remove <ref>` and `remove --path <listed path>` must refuse with
`worktree_dirty_requires_force` and keep the file. Cancel a creation while its setup command holds a
lock file. The setup command gets time to delete the file before it stops. Start the daemon without Git
on the PATH, install Git, and verify that worktree commands work without a daemon restart.

2026-12-24 impact: the default base of a new worktree is the newest default branch. In a repository with
a remote, fetch new commits and keep the local `main` old. `create <name>` without `--base` must start at
the tip of `origin/main`, record `base_ref: origin/main` and leave the local `main` in place. Add one
commit to the local `main` and create again. The new worktree must start from the local `main`. Repeat the
first case in a repository whose only remote is `upstream`. After a merge of `origin/main` into the branch,
`status` must count only the commits of the branch in `ahead_of_base`.

2026-12-24 impact: submodules. In a project with two submodules, empty one of them in the project folder.
`create` and wait for `ready`. `inspect -o json` and `list -o json` must name only the submodule in use in
`empty_submodules`. The text output of `inspect` must show an Empty Submodules section with the folder and
the command. Run the command in the worktree. The section and the field must disappear. `remove` must then
fail without `--force` and must succeed with it.

### Check default names, setup and review

1. Create two worktrees without names. Verify distinct directory names and branches.
   In the fixture, reserve the generated names as local Git branches without registered worktrees.
   Repeat creation without a name. Verify that the new branch has a suffix. Select an existing branch explicitly and verify its reuse.
2. Run setup and teardown with a test CA path. Verify the CA path and the absence of unrelated environment variables.
3. On Windows, leave `SHELL` unset. Confirm that both commands run in PowerShell.
4. Commit a file in a worktree. Remove its temporary base branch in the fixture repository.
5. In Changes, confirm that Branch still shows the file against the recorded starting commit.

### Check checkout limits across repositories

1. Use three disposable repositories in one daemon. Hold the first two `git worktree add` commands.
2. Request a third worktree in the other repository. Confirm that its checkout waits.
3. Cancel the third creation. Verify that its branch disappears and Git never starts that checkout.
4. Repeat the request. Create a directory at the destination while the checkout waits.
5. Release the first two checkouts. Confirm that the third creation fails with `worktree_path_exists` and preserves the directory.
6. Create another worktree at a free destination. Verify that it reaches `ready`.
