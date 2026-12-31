---
id: RT-worktree-web-create-adopt
area: RT
title: Create and adopt worktrees through the desktop shell
persona: Ada
journey: J-worktree-management
expected: Creation is name-first with the generated name in the placeholder only, a live `branch → path` preview, and field-level name-collision, branch-held, and base-ref refusals; after acceptance, Close dismisses the dialog while Cancel creation stays live until the exact row reaches ready, then the Web selects it and closes the dialog. A failed setup still completes as ready, while cancellation or materialization failure stays distinct. Selecting a discovered row confirms adoption, validates the linked checkout, refuses the main checkout without touching it, and does not re-run bootstrap.
entry_points: S4 Workspace menu → New worktree; S1|S3 nest → discovered row; S2 overview menu → discovered row Adopt / New worktree footer row; S5 Worktree row/status
qa_status: skipped
bug_ids: BUG-20260813-pending-worktree-marked-missing; BUG-20260813-base-ref-accepted-before-validation
fix_status: fixed
retest_status: pass
fix_commits: b6eb94d0; 0d54b6fe
evidence: /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/browser-worktree-create-missing.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/browser-worktree-stream-proof.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/browser-worktree-stream-proof.png; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/browser-worktree-cancel-complete.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/browser-worktree-adopt.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/base-ref-refusal-fixed.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/browser-base-ref-refusal-fixed.png; /Users/pedronauck/dev/qa-labs/compozy-worktree-scroll-area-20260814-184457-553088-lab/qa-artifacts/qa/web-worktree-scroll-after.png; /Users/pedronauck/dev/qa-labs/compozy-worktree-scroll-area-20260814-184457-553088-lab/qa-artifacts/qa/cli-adopt-worktrees.jsonl; /Users/pedronauck/dev/qa-labs/compozy-worktree-lifecycle-fixes-20260815-004729-655016-lab/qa-artifacts/qa/screenshots/web-create-selected.png; /Users/pedronauck/dev/qa-labs/compozy-pr-410-review-evidence-20260815-055849-475301-lab/qa-artifacts/qa/screenshots/new-worktree-dialog.png; /Users/pedronauck/dev/qa-labs/compozy-pr-410-review-evidence-20260815-055849-475301-lab/qa-artifacts/qa/screenshots/workspaces-current-worktree.png; /Users/pedronauck/dev/qa-labs/compozy-pr-410-review-evidence-20260815-055849-475301-lab/qa-artifacts/qa/screenshots/adopt-worktree-confirmation.png; /Users/pedronauck/dev/qa-labs/compozy-pr-410-review-evidence-20260815-055849-475301-lab/qa-artifacts/qa/screenshots/create-terminal-failure-story.png
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: RT-worktree-web-nested-navigation
---

In a right-to-left pane, review adoption with a mixed-language checkout path. Confirm that the leading slash stays first in both the path and its tooltip. Read the question mark after the title and the period after the explanation. Check the same dialog in a left-to-right pane.

QA impact: Task 06 adds `WorktreeCreateDialog` (wired to create + create-cancel) and
`WorktreeAdoptDialog`. The Phase C walk must confirm the preview omits the path when the placement
root cannot be derived rather than guessing it, that a refusal clears when its field is edited, and
that adoption leaves an adopted external at its original foreign path.

2026-08-15 S2 redesign (reset to untested): the Workspaces overview is now the Command-Tab
switcher — its worktree nest is an always-visible vertical menu; discovered rows adopt via the
revealed Adopt affordance or ↵, and New worktree is the footer row after the hairline (lone dashed
button when the git workspace has zero worktrees). Dialogs and the S1/S3/S4 legs are unchanged.

2026-08-13 fix replay: the first live create exposed a catalog race that changed the accepted
`pending` row to `missing` before checkout materialization. After restricting missing-path
reconciliation to stable `ready` rows, a clean browser replay reached `ready`, removed the pending
affordance through the catalog stream, and appeared in `git worktree list`. A configured slow setup
proved cancellation removes the pending checkout and branch. A real externally-created linked
worktree was discovered and adopted in place without bootstrap. Missing-base submission initially
exposed acceptance before validation; the fixed replay returned `base_ref_not_found` to the Base
ref field and created no row. Branch-holder and main-checkout adoption refusals remain in this
charter.

2026-08-14 behavior change: discovered rows are now labeled with the branch-derived name adoption
would mint (detached checkouts carry `detached-<short-sha>`) instead of the directory basename
(BR-4) — an external checkout whose directory happens to be named like the workspace no longer
reads as the workspace itself. Covered by the discovery merge suite (discovery_test.go); labels
flow to web, CLI, and native-tool listings from the same daemon field.

2026-08-14 behavior change (S2 side submenu): reaching New worktree and discovered rows from the
menubar now goes through the workspace row's hover side submenu instead of a click-expanded inline
nest. Selecting a discovered row still opens the adoption confirm, and the menu closes when the
dialog opens. E2E helpers updated: openWorkspaceNest hovers the workspace row and waits for the
submenu container before touching nest entries.

2026-08-14 layout: New worktree is compact (`sm` 560). Checkout paths truncate with a tooltip.
Adopt refusal uses the unframed ruled confirm chrome. Verbs and refusals are unchanged.

2026-08-14 focused rewalk (large catalog): the public CLI adopted 18 real linked worktrees and
returned all 18 through the structured list. In the Web overview, New worktree stayed visible
outside the scrolling catalog, opened the existing creation dialog, and Cancel returned cleanly.
The prior end-to-end create/adopt evidence remains valid because this change only moved the shared
entry point into the bounded submenu.

2026-08-14 lifecycle fix flag: re-walk accepted creation through its authoritative `ready` row,
including automatic selection/dialog close, pending cancellation, asynchronous rollback, and the
`ready` plus failed-setup outcome.

2026-08-14 targeted walk: `feature-analytics` reached ready, the dialog closed, the new worktree
became the selected scope, and the selected identity survived a browser refresh.

2026-08-20 qa-impact: New worktree name helper "Leave empty to accept {generatedName}" moved from a
visible hint to a HelpTip beside the Name label. Reset to untested.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

2026-10-30 release validation: cancelling New worktree after opening it from the overview
returns keyboard focus to the persistent workspace menubar button. Reopen the overview
with a normal pointer click and continue mixed worktree selection. The canonical worktrees
E2E covers this handoff at a narrow viewport; no forced clicks or timeout changes are allowed.

2026-10-31 #1078 impact: a materialization failure now leaves the accepted row listed as `failed`
with `create_error`; the dialog must show that cause (not the generic rolled-back copy) and the row
must stay in the list as "creation failed" until dismissed. Covered by the dialog hook suite; the
cause-bearing row was verified through CLI/HTTP in the isolated lab walk recorded in
`RT-worktree-cli-lifecycle`.

## Creation feedback and destination

1. Open New worktree with All profiles selected. Verify the empty name field explains the suggested value. Make the window narrow and confirm the destination profile remains visible below the branch and path.
2. Trigger a branch refusal, then close Advanced. The refusal stays visible. Expand Advanced again. Verify the failing branch control is marked invalid and announces its error. Repeat with a missing base ref.
3. While a creation is pending, verify that Close dismisses the dialog and leaves creation running. In a separate attempt, use Cancel creation and verify that the accepted operation is canceled.
4. In a right-to-left window, expand Advanced and select an existing branch. Its name starts at the leading edge of the picker and stays clear of the toggle icon.

### Adoption in a narrow dialog

Inspect a discovered worktree with a long name, branch and path at 320px. Identify the full target without hovering. For a refused adoption, read the reason and tab to Close in a short window.

2026-12-24 impact: create a worktree with the name `Correção de frete`. The preview and the created
worktree must both use `correcao-de-frete` for the branch and the path. In a project with a submodule, open
the details of a new worktree in English and in Brazilian Portuguese. A notice must name the empty
submodule folder and offer the command with a copy button. Run the command in the worktree, reload
the window and open the details again. The notice must be gone. Read the notice at 320px: the command must wrap inside the dialog.

## Check suggested names

Open **New worktree** several times. Check that the suggestions vary and avoid existing names and branches.
Change a field in one dialog. Verify that its suggested name stays the same.

## Slow worktree list (2026-12-30)

In a project whose worktree list takes seconds to read, create a worktree. The dialog closes when the
daemon answers and the new row is in the list. Delete or archive a project in the same state. The
project leaves at once and does not come back. Close the window during a project delete and open it
again: the project is gone. Owners: `use-worktrees.test.tsx` and `use-workspaces.test.tsx`. Not walked.
