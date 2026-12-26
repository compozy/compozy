---
id: RT-worktree-web-session-environment
area: RT
title: Choose the environment when creating a session
persona: Ada
journey: J-worktree-management
expected: Session create shows an environment control under Workspace with only ready worktrees offered. When the acting scope has a ready worktree selected, the dialog opens in Advanced with that worktree preselected as the environment (US-011 AC-1); otherwise the workspace root is selected. The control is absent entirely on a workspace git cannot back. Changing workspace resets the choice, a selection whose worktree stops being ready blocks Start with a named reason, and picking New worktree materializes through the worktree API with its real phases before the session is created bound to the ready id.
entry_points: S7 Session create dialog (Advanced) -> Environment
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/browser-worktree-bound-context.png; web/e2e/__tests__/worktrees.spec.ts
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: RT-worktree-web-create-adopt
---

QA impact: Task 07 adds the session-create environment control and the materialize-then-bind create path.

For #1963, open Advanced in the New session dialog and select a ready worktree. Verify that
Environment shows the selected worktree and a single up/down chevron at the right edge.

2026-08-14 behavior change: opening session create while a worktree is the acting scope now seeds
the environment with that worktree and opens Advanced so the preselection is visible; the root
default applies only when no worktree is scoped. Covered by use-session-create.test.tsx; reset for
a scenario re-walk in the branch QA tail.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

2026-10-27 (#992) QA impact: existing-session bind/rebind/unbind is additive. Verify idle-only
admission, unchanged session/transcript/window identity, next-turn cwd and file access, previous
process exit, and restart recovery with Claude and Codex. A missing binding still refuses resume;
explicit unbind returns to the workspace root. Session creation and conversation/worktree fork
retain their existing contracts. New worktree creation must reach ready before an existing
session can bind. Targeted runtime evidence is recorded in [the binding report](../reports/2026-10-28-issue-992-session-binding.md);
current-head browser/CI results and review dispositions are recorded in [PR #1002](https://github.com/compozy/compozy/pull/1002).
Historical passes do not validate the added path.

## Project labels

Check **Project root** in session creation and **Use project root** in the composer. In Brazilian Portuguese, check **Raiz do projeto** and **Usar raiz do projeto**.
