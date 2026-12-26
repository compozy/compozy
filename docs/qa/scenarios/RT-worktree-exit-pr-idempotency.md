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

## Compare a fork with its parent

1. Use a fork as `origin`. Configure the parent as `source` with a Git `insteadOf` alias.
2. Fetch only the fork. Publish the feature branch. Set `origin/main` to the same feature commit.
3. Give the fork and parent different PR templates. Keep the parent one commit behind.
   Prepare the plan without `source/main`. Verify that Open PR reports an unavailable comparison.
   Verify that the plan omits the fork template. Fetch `source/main`.
4. Prepare the exit plan. Verify that Open PR is available and uses the template from `source/main`.
   Update the template on the parent and fetch the new commit. Verify the next plan shows the revised template.
5. Track `source/release` without a recorded merge base. Verify the plan targets `release` and reads its template.
6. Make a commit and push. Verify only the fork receives it and the tracked base remains `source/release`.
7. Override the base. Verify the PR uses the specified parent branch and its template.
8. Select `origin` as the GitHub CLI base. Verify the plan compares against the fork.
9. Inspect the provider requests. Verify remote URLs contain no credentials, query values or fragments.
10. Replace the GitHub provider process between capability selection and the PR call in the local fixture.
    Verify that status and creation use the parent repository and the fork owner's branch.
11. Select the same PR action again. Verify that the fixture receives only one creation request.
12. Return a PR URL for the fork or a different number. Verify that the operation fails.
13. Change the selected parent after the plan. Verify that the provider receives no creation request.
