---
id: RT-worktree-web-exit-commit-pr
area: RT
title: Commit and open a request through the exit dialogs
persona: Ada
journey: J-worktree-management
expected: The commit dialog shows the scope it will stage with counts and untracked additions listed by name, states when that list was bounded, and offers an honest default-message placeholder with no generation promise. Nothing-to-commit replaces the scope with the daemon's reason. The PR dialog resolves its base from the plan, carries only daemon-supplied starting text, places Cancel and a SplitButton in the ruled footer (draft is a menu alternative of create), collapses to a single view action for an already-open request, and shows the browser action alone with zero credentials.
entry_points: S14 Worktree context -> Commit / Open pull request
qa_status: skipped
bug_ids: BUG-20260813-worktree-exit-menu-crash
fix_status: fixed
retest_status: pass
fix_commits: d7869a8
evidence: /Users/pedronauck/dev/qa-labs/compozy-worktree-support-terminal-rewalk-20260813-150834-409343-lab/qa-artifacts/qa/screenshots/worktree-commit-scope.png; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-terminal-rewalk-20260813-150834-409343-lab/qa-artifacts/qa/screenshots/worktree-exit-menu-fixed.png; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-terminal-rewalk-20260813-150834-409343-lab/qa-artifacts/qa/api-worktree-exit-plan.json
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: RT-worktree-exit-commit-scope; RT-worktree-exit-pr-idempotency; RT-worktree-exit-browser-fallback
---

In a right-to-left pane, inspect a long source branch and target branch. Read the source, arrow and target in order and check the outer corners of the split action. Leave the dialog without submitting.

QA impact: Task 07 adds the commit and pull-request dialogs, including the zero-credential absence contract.

2026-08-14 layout: the PR dialog uses the unframed Entity shell, FieldGroup spacing, and the
same ruled footer as commit (`SplitButton`, not body-width rows). Prefill, draft-as-menu
alternative, and zero-credential absence are unchanged.

Visible count is porcelain `changed_files`. Untracked additions are listed by name and are not added on top of that total.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

## Commit scope and prompt review

1. Open Commit at 320 × 480 with a long branch name and a bounded list of untracked paths. Scroll the dialog body from Changed files to the message field. Read every listed path and the count of shown and total additions without a second scrollbar inside the list. Use the keyboard to collapse Untracked additions and verify the count remains visible. Reopen it with Enter and confirm the paths return without submitting.
2. With a bound session, verify the agent action explains where to review the prompt. Use it and check that the prompt is staged without sending it or making a commit.
3. Repeat in a right-to-left window. Check that the change summary and the untracked count sit at the trailing edge of their respective rows. Verify the branch stays separate from the footer actions. Read each wrapped path from its first directory through the filename, with the separators in the same order as in the left-to-right window.

### Long references

At 320×480 and desktop width, inspect the commit and pull request footers with long source and target branches. Read both references, tab from Title to Description and inspect the disabled action explanation. Cancel without submitting.

On a 320px-wide screen in both reading directions, verify Cancel sits beside the split action at the trailing edge. Check that the branch icon stays beside the first line, the description scrolls into view and the full base and source names wrap within the footer. Tab from Cancel to the primary action and then its menu. Use the Committing, NothingToCommit and NoChangesBlocked fixtures to inspect pending and blocked controls without submitting.

In a right-to-left layout, read the English blocked reasons in NothingToCommit and NoChangesBlocked and the failure message in DetachedHookFailure. Check that each period follows the final word. Keep the failure message right-aligned and scroll the left-to-right hook output to its last line without moving the actions.

Compare Committing in both reading directions at 320px. The ellipsis follows the English word in both layouts. Confirm that both segments stay disabled and the menu trigger stays at the trailing edge. In SplitButton/PendingInRtl, check that the action icon stays to the right of the label.

QA impact 2026-12-24 (web sweep): a press outside the dialog keeps the typed text. Write a commit
message and press the area around the dialog: the dialog stays open with the message. Do the same
with the title and the description of a pull request. Escape, Cancel and the close button still
close each dialog.
