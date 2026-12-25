---
id: RT-worktree-web-merged-cleanup
area: RT
title: Read cleanup evidence before removing a finished worktree
persona: Ada
journey: J-worktree-management
expected: Cleanup evidence states its source and verdict: a forge-merged request, local safe-to-clean evidence, or the number of commits that are not pushed yet. A blocker suppresses the Clean up action entirely rather than disabling it, and a merged indicator flips rather than disappearing when a request closes without merging.
entry_points: S14 Worktree context -> cleanup evidence row
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: web/e2e/__tests__/worktrees.spec.ts; internal/daemon/daemon_worktree_e2e_integration_test.go
last_report: docs/qa/reports/2026-08-13-worktree-support.md
overlaps: RT-worktree-exit-merged-cleanup
---

QA impact: Task 07 adds the merged/cleanup evidence row and its suppression rule.

At 320 px in a right-to-left pane, read a stale merge result. Check that the timestamp is separate from the result, that the blocker starts with its count and ends with its period, and that cleanup stays unavailable.

2026-12-24 impact: the daemon no longer reports a downgraded verdict. Push a branch, then make two
more local commits. Verify that the row says `2 commits are not pushed yet.` and that **Clean up** does
not show, although a remote branch with the same name exists. With one commit, verify
`1 commit is not pushed yet.` Push again and verify that the row says that the branch has no unique
commits.
