---
id: RT-session-worktree-resume-refusal
area: RT
title: Refuse resume after a bound worktree disappears
persona: Théo
journey: J-worktree-management
expected: Resuming a session whose checkout was removed outside Compozy returns the deterministic missing-worktree refusal, preserves its binding and transcript, starts no process, and never falls back to the parent workspace root.
entry_points: compozy session resume; POST /api/sessions/:session_id/resume; session permalink
qa_status: pass
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: web/e2e/__tests__/worktrees.spec.ts; internal/daemon/daemon_worktree_e2e_integration_test.go
last_report: docs/qa/reports/2026-08-13-worktree-support.md
overlaps: RT-session-worktree-lifecycle
---

QA impact: Task 03 re-resolves the durable binding before every resume and launch. The Phase C walk
must remove the checkout out of band, attempt resume through a public surface, and confirm that the
stored session metadata and readable history remain unchanged after the refusal.

2026-10-27 (#992) QA impact: existing-session bind/rebind/unbind is additive. Verify idle-only
admission, unchanged session/transcript/window identity, next-turn cwd and file access, previous
process exit, and restart recovery with Claude and Codex. A missing binding still refuses resume;
explicit unbind returns to the workspace root. Session creation and conversation/worktree fork
retain their existing contracts. New worktree creation must reach ready before an existing
session can bind. Targeted runtime evidence is recorded in [the binding report](../reports/2026-10-28-issue-992-session-binding.md);
current-head browser/CI results and review dispositions are recorded in [PR #1002](https://github.com/compozy/compozy/pull/1002).
Historical passes do not validate the added path.

### Return to the project after removal

1. Remove the worktree of a stopped, unarchived session. Repeat with a checkout deleted outside CompozyOS.
2. Read session detail. Confirm `worktree_missing`, the original binding and the registered name. Check that an unrelated lookup failure sets no missing flag.
3. On Web, attempt send, resume and fork separately. Verify that each refusal preserves history and shows no internal error.
4. Select the missing worktree in the session header. Cancel and check that the binding remains.
5. Confirm **Use project root**. Repeat the original operation. Check the project directory, the session identity and the transcript.
6. With Claude and Codex, record native resume or bounded replay separately from transcript continuity. Check the directory change notice.

QA impact 2026-12-26 (#2595). Not walked.
