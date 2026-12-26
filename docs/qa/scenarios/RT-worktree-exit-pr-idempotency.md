---
id: RT-worktree-exit-pr-idempotency
area: RT
title: Open or reuse the worktree pull request
persona: Ada
journey: J-worktree-management
expected: Assisted exit chooses the correct base, prefills an unambiguous base-tree pull-request template, creates at most one GitHub pull request, and reuses an existing open pull request on repetition.
entry_points: compozy worktree status --forge; compozy worktree exit|pr -o json; GET .../exit; POST .../exit/actions
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/cli-worktree-commit-forge.jsonl; internal/daemon/daemon_worktree_e2e_integration_test.go
last_report: docs/qa/reports/2026-08-13-worktree-support.md
overlaps: RT-worktree-exit-push-publish; RT-worktree-exit-browser-fallback
---

QA impact: Task 05 adds the `forge.provider` GitHub pull-request path and idempotent create contract.

2026-12-24 impact: open the plan from worktrees that start at `main`, `origin/main`, a tag and a commit.
Verify that `base` is always a branch name of the remote, without `origin/`. A tag or a commit gives the
default branch. With an old local `main`, verify that the commit count and the template come from
`origin/main`. Then request a base that does not exist on GitHub. Verify that the error includes the
reason of GitHub and no credential.

Use a base tree whose root listing exceeds 1 MiB. Put the only template at `.github/PULL_REQUEST_TEMPLATE/nested/review.md`.
Confirm that the PR dialog contains its text. Add a second template beside the nested directory.
Confirm that the dialog leaves the body empty.
Use `.github/team/PULL_REQUEST_TEMPLATE/review.md` as the only template. Verify that the dialog uses it.
Add another template at `teams/design/Pull_Request_Template/nested/review.txt`. Expect an empty body unless the provider selects one explicitly.
Live walk pending.
