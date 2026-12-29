---
id: RT-worktree-web-removal-two-step
area: RT
title: Remove a worktree through the two-step safety flow
persona: Ada
journey: J-worktree-management
expected: A clean worktree removes after one confirm that quotes the record label and states the branch is not deleted. A dirty or unpushed worktree refuses with quantified risk rows (changed files, ± lines, unpushed commits) and offers the assisted exit as the primary; force is a ghost-danger doorway after Cancel that leads to a second confirm re-stating the quantities. The idle session count explains that history stays available and that users must select the project folder to continue. A session mid-turn blocks removal. A branch that also exists on a remote downgrades to an informational note and single-step removal.
entry_points: S15 Workspaces overview → worktree nest → Remove
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/cli-worktree-dirty-exit-remove.jsonl; web/e2e/__tests__/worktrees.spec.ts
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: RT-worktree-cli-lifecycle
---

In a right-to-left pane, inspect the single and batch confirmations without submitting. Check the path from its leading slash, the order of signed counts and punctuation in the risk and branch explanations. Repeat with a missing checkout.

QA impact: Task 06 adds the `WorktreeRemoveDialog` set. The Phase C walk must confirm the refusal
never becomes a confirm on its own, that the force step names the same numbers the refusal did, and
that removal leaves the branch and the run history intact.

2026-08-14 layout: the Path fact truncates with a tooltip when the absolute checkout is longer
than the confirm dialog. Removal stages and copy are unchanged.


2026-09-16 bulk-removal impact: both menubar and overview expose bounded selection and individual
missing-record resolution. Verify mixed and missing-only selections, Escape/Shift/select-all,
active/foreign/archived/discovered exclusions, immutable targets during live updates, per-item
partial results and failed-only retry. Metadata dismissal preserves replacements and history;
repeated dismissal and refresh/restart stay clean. No force or session stop is implicit.
Current run: `docs/qa/reports/2026-09-16-worktree-bulk-delete.md` (targeted rendered and API evidence recorded; final CI pending).

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

2026-10-19 #813 impact: row cleanup now follows the row owner instead of the active profile, so a
missing row owned by another profile keeps **Clean up missing record…** enabled (it acts with that
owner's selector). A refused cleanup (archived or unknown owner, active session) stays visible as a
disabled item naming the reason. Missing rows join ready rows in selection mode. Single remove, the
missing-record dialog and the bulk confirmation offer an unchecked **Also delete local branch(es)**
opt-in; the daemon keeps the root checkout's HEAD branch, the default branch and unmerged branches
(reported per row; single cleanup offers **Delete anyway** for unmerged). Targeted isolated-lab walk
on 2026-10-19 (headless Chromium against a disposable daemon and throwaway repository): cross-owner
missing dismissal with branch deletion, archived-owner disabled reason, single removal with an
unmerged refusal then forced retry, and a mixed ready+missing bulk batch with per-row branch outcomes
all passed; Git state was verified after each step and the lab teardown was clean. Evidence is in
the PR description.

2026-10-19 merge-train review follow-up: when the post-cleanup branch read fails and the
response has `reason: delete_failed` without a branch name, single and bulk cleanup must report
that branch deletion failed and its result is unconfirmed. It must never report that the worktree
had no branch. The lifecycle notification regression passes in the existing `use-worktrees` suite;
full integration validation remains owned by current-head PR CI.

2026-10-20 #861 impact: reproduce a mixed batch containing clean, dirty, unpushed and
active-session targets. The first attempt is non-force. Quantified dirty/unpushed refusals offer
**Force remove…**; the second confirmation repeats only eligible targets and their risks.
The second confirmation opens with the focus on Cancel, and Cancel returns the focus to the batch dialog.
Cancel must send no mutation. Confirm must retry only those targets with `force=true`, preserve
successful receipts, and retain other refusals. With branch deletion selected, verify the force
warning explicitly includes unmerged branch deletion. A plain **Retry failed** stays non-force.
Validate a clean no-upstream checkout whose commit was cherry-picked into the base or a remote ref:
it removes without force; adding a unique commit still refuses with the correct unique count.
Owning evidence: `TestWorktreeLifecycleIntegration` and the `use-worktrees` lifecycle suite;
rendered bulk confirmation in `WorktreeLifecycleDialogs`. Full journey status above is historical.

Targeted #861 verification: the Git integration regression reproduced the old false refusals and
passes for base and remote patch-equivalent landings, a mixed preserved/unique history, and a
pre-remove hook that introduces a unique commit. The lifecycle Web suite verifies cancel and
confirmed force against a mixed success/dirty/unpushed/active-session batch. The interactive
Storybook confirmation was inspected at 1440×900 and 320×800, including branch-deletion consent.
This is scoped evidence, not a claim that the older full journey was re-walked.

2026-10-20 discovered-removal impact: discovered rows offer **Delete worktree…** (stale:
**Remove stale entry…**) and join **Select worktrees…**; single delete opens the batch dialog.
Walked on the menubar workspace submenu against an isolated daemon with Vite: a stale row cleared
("Stale Git entry cleared. Branch kept."); select-all counted registered + discovered rows; the
batch removed two and refused a detached unique commit with its risk row; **Force remove… (1)**
completed it (3 succeeded). Evidence screenshots are linked from the PR.

2026-10-21 redesign impact: nest rows lost the colored `discovered` chip and profile pill (neutral
state word + owner glyph + path; Git's reason replaces the path on stale rows); selection mode marks
rows with a leading circle-check and a footer of **N selected · Select all · Cancel** plus
**Remove N worktrees…**; the batch and force dialogs share one ruled target list (status glyph,
name, path or receipt), the description becomes the live tally ("2 of 3 done · 1 failed"), and the
footer carries one destructive action (**Remove N worktrees**, then **Force remove…** beside
**Retry failed**). Re-walked the same six menubar states on the isolated daemon with Vite.

2026-10-24 #953 impact: a half-removed checkout (folder present, `.git` link gone, Git entry
prunable) in a batch must fail with a readable reason ("Its Git metadata (.git) is missing, so this
folder is left over from an interrupted removal. Nothing was removed.") and a leftover-files risk
row, never the bare `worktree_removal_failed` code. **Force remove…** lists it with its leftover
files (and a detached HEAD's unique commits); confirming deletes the folder and clears the Git entry
("Leftover files deleted and stale Git entry cleared. Branch kept." for discovered rows). The single
removal dialog shows the "lost its Git metadata" refusal with **Force remove…** as its primary. A
genuine 500 shows "Git could not remove this worktree. The CompozyOS log has the details." and the
daemon log records the cause.

## Bounded removal (#1464)

Select about ten worktrees and confirm removal. Up to three singular lifecycle requests may be
in flight; the daemon still serializes Git mutations by canonical repository, including across
profiles. Verify every row settles, a refused row does not stop its neighbors, and retry preserves
successful receipts. Compare elapsed time against sequential requests, recording same-repository
serialization separately from independent-repository concurrency. Repeat with discovered, missing
and registered rows and with the confirmed branch-deletion option.

Issue #1464 evidence (2026-11-10): see
[the targeted validation report](../reports/2026-11-10-issue-1464.md). The report distinguishes
rendered session-menu/lifecycle checks, real API/Git timings, deterministic partial-failure
coverage, and the public screenshot-upload blocker. This does not replace unrelated journeys
in this scenario.

### Review full targets

At 320px, compare two targets with the same path prefix. Check each owner, operation and risk count, including a long error in a partially failed batch. Verify the delete-branch checkbox announces its own hint. Reach Cancel, Retry failed and Force remove when available. Do not confirm removal during visual review.

In MissingResolution at 320 × 480, scroll to the final choices in both reading directions. Read the entire dismissal consequence and the requirement that the same repository be found at the expected path. Leave both actions untouched.

2026-12-24 impact: set `status.showUntrackedFiles=no` in the repository, create a new file in a worktree,
and select **Remove**. Verify that the dialog refuses with one changed file and that the file stays on
disk. Repeat with a discovered worktree. **Force remove…** still deletes it after the second confirm.

QA impact 2026-12-25: not walked. Only a primary that removes something is red. **Commit & push first**
and **Open session** use the default color and an icon that fits the action. The checkbox of **Also delete
local branch** sits on the first line of its label. A detached worktree shows no **Branch** row, also in the
missing-checkout dialog, and its removal text names no branch.

## Confirm clean submodules

1. Initialize a submodule in a clean registered worktree.
2. Select **Remove** and verify that CompozyOS requests confirmation before it deletes any files.
3. Check the late-write warning. Verify that **Force remove** stays disabled until you accept the risk.
4. Create an untracked file in the submodule and stop all writes to that checkout.
5. Select **I stopped all writes and accept this risk.** Select **Force remove**. Verify that the file remains.
6. Save the file elsewhere. Remove it from the submodule and repeat the confirmation.
7. Inspect the DELETE request. Expect `force=false` and `confirm_submodules=true`. Verify that it omits `delete_branch`.
8. Verify that the checkout disappears. Check that the original repository and your branch remain.
9. Repeat in Brazilian Portuguese with **Parei as gravações e aceito esse risco.** and **Forçar remoção**.
10. Initialize a nested submodule. Set its parent to ignore submodule changes. Add a draft in the nested checkout.
11. Confirm removal. Check that the draft and the registered worktree remain.
12. In a clean submodule, create a local branch with an unpublished commit. Return to the original commit.
13. Confirm removal. Verify that the private branch still points to the unpublished commit.
14. Initialize a second clean submodule. Deinitialize the first submodule in the linked worktree.
15. Repeat confirmation. Verify the first submodule's private branch remains in the linked worktree's Git directory.
16. Repeat with a private branch only in the main checkout. Confirm removal of the linked worktree.
17. Verify the main checkout still has its private branch.
18. Populate a tracked Git link that has no entry in `.gitmodules`. Verify the same confirmation protects removal.
19. Replace that link with tracked files. Keep its old declaration. Verify ordinary removal needs no submodule confirmation.

20. Detach `HEAD` in the worktree. Create a private commit. Record its ID.
21. Interrupt the daemon after it records the submodule request and before it checks the checkout.
22. Restart the daemon with no populated submodules. Verify that the checkout returns to `ready` with the same commit.
23. Submit the submodule request again. Expect `worktree_unpushed_requires_force` and one unpublished commit.
24. Repeat with an attached branch. Verify that the branch and checkout still contain your private commit.
25. Stop a session that uses a clean checkout with a populated submodule. Leave the session unarchived.
26. Confirm submodule removal. Expect HTTP 409 with `worktree_session_bound`. Verify that the checkout remains ready.
27. Archive the session. Repeat the confirmation. Verify that Git removes the checkout and keeps its branch.
28. Create another worktree with a nested submodule. Add an ignored `.env` file to the nested checkout.
29. Use `git check-ignore .env` there. Verify that Git reports `.env`.
30. Confirm submodule removal. Verify the file contents and the `ready` state. Save the file elsewhere.
31. Repeat with the ignored file in the parent submodule, then in the worktree root.
32. Remove the saved copies from the worktree. Confirm that CompozyOS can now remove the clean worktree.

The nested, retained, private-branch and restart cases await a live walk.

QA impact 2026-12-26 (#2595). Not walked.

Open the removal dialog with one stopped session, then with two. Check the existing count in English and Brazilian Portuguese.
Verify that the warning explains how to continue in the project folder and that history stays available.
