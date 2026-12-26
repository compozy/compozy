---
id: RT-worktree-exit-commit-scope
area: RT
title: Commit whole-worktree or explicitly reviewed file scopes
persona: Ada
journey: J-worktree-management
expected: The assisted commit preview names untracked files, excludes ignored files, reports the bounded change summary, and commits exactly the full visible worktree state with the supplied or deterministic default message.
entry_points: compozy worktree exit|commit -o json; GET .../exit; POST .../exit/actions
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/cli-worktree-dirty-exit-remove.jsonl; internal/daemon/daemon_worktree_e2e_integration_test.go
last_report: docs/qa/reports/2026-08-13-worktree-support.md
overlaps: RT-worktree-cli-lifecycle; RT-worktree-api-surface-parity
---

QA impact: Task 05 adds the named-untracked stage-all commit contract and streamed step results.

2026-09-29 selective scope: use repeated `exit --include` and pass its fingerprint with the same
`commit --include` set and `--expected-scope`. Verify that only those files enter the commit,
that an unignored `.compozy/tasks/private.md` remains local, and that unrelated pre-staged file
contents remain staged unchanged even if their working copy differs. Repeat with more than 200
untracked files and select a name beyond the bounded default preview. Change a selected file after
review and confirm refusal before staging; traversal and symlink includes must also refuse.
Domain real-Git rewalk: `TestWorktreeLifecycleIntegration/Should_commit_only_reviewed_files_while_preserving_private_and_pre-staged_work`.
CLI/API public transport rewalk remains required by the delivery report.

## Managed delivery continuation

With a real managed session bound to the checkout, read the scoped exit plan and submit `worktree deliver` with a stable delivery ID, the reviewed HEAD, selected paths, and returned scope fingerprint. Verify the command returns an operation ID, Compozy stops only the caller, and the resulting remote branch and draft PR contain only the selected commit. Unrelated files and pre-staged changes remain local. While delivery owns the checkout, another start or resume on it is refused; unrelated checkout sessions remain usable.

Repeat the same admitted intent after an interrupted commit, push, or ambiguous forge response. Verify the daemon reconciles the exact branch/base/HEAD and reuses the intended draft PR without duplicate commits or PRs. Change the base, selected content, remote, or HEAD and verify recovery refuses publication. Configure a different push URL and verify managed delivery refuses it before pushing.

Disconnect the network after the commit and before the push. Verify the operation fails, names the
Git command and asks for the same delivery ID. Connect the network and submit the same delivery ID.
Verify the delivery pushes the existing commit once and opens one draft PR. Repeat with a daemon
restart instead of the second submit. Then decline the push with a server hook and with a local
pre-push hook. Verify the delivery ends and the same delivery ID is refused.

PR #686 review regression: after admission, restage a selected file with different contents and
restore its reviewed working bytes. Delivery must refuse before overwriting that staged version;
repeat through recovery. Recover the daemon's recorded authorized staging, but refuse a legacy
ambiguous post-staging state. A deterministic safety refusal remains terminal after caller resume
and daemon restart. Completion observers must see the session fence released. Corrupt or unknown
journals remain unchanged, sibling recovery continues, and an interrupted deliver receipt without
a readable journal fails without stopping a session or performing Git/forge effects. Existing
`TestWorktreeManagedDeliveryIntegration` and `TestExitActions` own these regressions in CI;
historical native delivery receipts do not certify the new remediation bytes.

If the journal directory exists but cannot be listed, preserve running receipts and journal
bytes without execution effects. Once the inventory becomes readable, recover the same receipt.
This differs from an absent directory, which establishes missing journals for orphan handling.
Restore access after daemon boot and verify automatic recovery without restarting or submitting
another action. If receipt repair encounters temporary SQLite BUSY/LOCKED after access returns,
keep the same receipt and retry until one terminal event is persisted. A readable journal with
SQLite contention during initial boot must likewise defer recovery instead of aborting startup. While inventory or SQLite
is temporarily unavailable, retries back off; recovery stops polling after
success and cancels/joins on shutdown or a later boot failure. A concurrent live delivery retains
its receipt and completes once, without recovery releasing its fence or duplicating publication.

2026-12-24 impact: set `status.showUntrackedFiles=no` in the repository and create a new file. Verify
that the status counts it, that the plan names it in `untracked_files`, and that the commit includes it.
Install a `pre-commit` hook that needs more than 30 seconds. Verify that the commit completes and that
the hook output arrives while the hook runs.

Place two untracked files in one new directory. Alternate a status refresh and an exit plan read.
Verify that the cached file count stays at two and that the plan lists both paths. Live walk pending.

In a disposable checkout, create a directory with enough untracked paths for more than 1 MiB of Git status output.
Refresh status, read the cache and open the exit plan. Verify matching totals and 200 preview paths.
Preview removal and verify the dirty-file refusal reports the full count. Force removal and verify the checkout is gone.
