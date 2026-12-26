---
id: RT-worktree-exit-push-publish
area: RT
title: Publish an assisted worktree branch
persona: Ada
journey: J-worktree-management
expected: Assisted exit advances from commit to push, publishes a branch without an upstream using tracked upstream setup, preserves an existing upstream, and reports one truthful completion action.
entry_points: compozy worktree exit|push -o json; GET .../exit; POST .../exit/actions; .../stream
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: internal/daemon/daemon_worktree_e2e_integration_test.go
last_report: docs/qa/reports/2026-08-13-worktree-support.md
overlaps: RT-worktree-exit-commit-scope; RT-worktree-api-surface-parity
---

QA impact: Task 05 adds durable commit-and-push and push-only exit paths with progress replay.

2026-12-24 impact: start one worktree from `main` and one from `origin/main`, and commit in each. Verify
that `push` creates `origin/<branch>` for both, sets it as the upstream, and does not change
`origin/main`. Repeat with a worktree of an earlier release that has `origin/main` as its upstream.

Install a `pre-push` hook that prints a line, waits longer than 30 seconds, and passes. Verify that the
stream shows the line while the hook runs, with `phase: push`, and that the push completes. Then cancel
an operation during the hook. Verify that no `*.lock` file stays in the Git directory and that the next
Git command works. The 15-minute limit of one Git command has unit coverage in `TestExitActions`.

## Check the publication branch

1. Prepare a push on the registered worktree branch.
2. Switch to another branch and create a local commit.
3. Request a push. Verify that the plan pauses and the daemon does not accept the operation.
4. Verify that both remote branches remain unchanged. Repeat with a fork that tracks its parent.
5. Return to the registered branch. Verify that a new plan permits publication.
6. Change HEAD during a push in a test repository. Verify that the result omits the pushed SHA.
7. Check the guidance in English and Brazilian Portuguese. Inspect the remote before another attempt.

## Check the fork destination

1. Use a local Git fixture with a fork at `origin` and a separate parent repository.
2. Set the push URL of `origin` to the parent. Verify that the plan blocks Push and Commit & push.
3. Verify that Commit remains available for local changes. Repeat with `pushInsteadOf` and multiple push URLs.
4. Set one SSH push URL for the same fork as the HTTPS fetch URL. Verify that the plan permits publication.
5. In the Git fixture, change the destination after planning. Verify that Git receives no push command.
6. Simulate a successful push with a different destination or branch in the Git report.
7. Verify that the result reports failure and omits the SHA and upstream. Check both languages.

`TestWorktreeLifecycleIntegration` reads local Git configuration. `TestExitActions` simulates publication and checks the Git report.
