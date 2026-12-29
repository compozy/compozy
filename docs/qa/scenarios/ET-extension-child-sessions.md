---
id: ET-extension-child-sessions
area: ET
title: Create and recover an extension-owned child session
persona: Ada
journey: J-extension-distribution
depends_on: [ET-extension-host-api-grant-continuity]
expected: An extension can create and recover an annotated provenance child from an active tool invocation in its workspace and profile. It can start a new child on a checkout that it created, with the current branch and the local files.
entry_points: Extension Host API `sessions/children/create`, `sessions/annotate`, `sessions/list`, and `sessions/usage/summary`
qa_status: partial
evidence: docs/qa/reports/2026-12-28-spec-cycle-on-swarm.md
last_report: docs/qa/reports/2026-12-28-spec-cycle-on-swarm.md
---

1. In a Git-backed workspace, put the parent session on a feature branch with a commit absent
   from the default branch. Modify one tracked file and add one untracked file.
2. From an extension tool invocation, create an annotated child with a caller-assigned worktree
   ID, branch, and `base: "caller_head"`. Check the returned parent ID, branch, base commit, and
   uncommitted-file count. Open the child and verify the two dirty changes are absent.
3. Retry the same call and verify that the session ID and worktree are preserved and `created`
   is false. Repeat with a different worktree ID and verify `annotation_conflict`.
4. Create another child with the same group key and a different name, then stop and archive it.
   Use a one-row page size and `archive: "include"` to verify the annotated list reaches both
   children and reports completion on the last page.
5. Try child creation from a coordinator and from a sessionless invocation. Verify
   `parent_policy_restricted` and `parent_required` respectively and check that neither request
   creates a session or worktree.
6. Record token usage for one child and leave the other without a usage report. Call
   `sessions/usage/summary` for their annotation group. Confirm both rows are present,
   including the archived child, and that `complete` is false. Compare the reported
   child's row with `sessions/usage` for that session.

## Use an existing child checkout

1. In the first child's checkout, change the branch to `topic`. Save a file without a commit.
2. Call `sessions/children/create` with a new annotation name and the first checkout's `worktree_id`. Omit `worktree`.
3. Verify a new session ID, the original path and base commit, branch `topic`, and the file contents.
4. Detach HEAD. Repeat the same request. Verify the same session ID, branch `topic`, and `created: false`.
5. Use another annotation name. Verify an empty branch and the same file contents.
6. Send both `worktree` and `worktree_id`. Expect invalid parameters.
7. Try a manual checkout and another extension's ID. Expect `worktree_not_found` without checkout details.
8. Move the test checkout directory temporarily. Use a new annotation name. Expect `checkout_unavailable` with `data.reason`.
9. Return the directory to its original path. Verify the local file and detached HEAD.
10. Refuse a new child with the pre-create hook. Send the same `worktree_id` and a new annotation name. Verify the error.
    Verify that the checkout, its branch and the local file stay. Allow the request and verify one new child.
11. Use the ID from another profile and from another workspace. Expect `worktree_not_found` without checkout details.
12. Put a directory of another repository at the path of a test checkout. Expect `checkout_unavailable` with
    `data.reason`. Verify that the directory does not change.

### Result 2026-12-28

The walk ran at head `a7c5ca9ef7` in an isolated lab. Two development extensions called the Host API from the turns of a mock
ACP agent. The front matter stays `pending`, because the other sections have no new result.

| Step | Result | Evidence |
| --- | --- | --- |
| 1 to 5 | pass | The child got the path, the base commit, `topic` and the local file. The repeat gave the same session with `created: false`. A detached HEAD gave an empty branch. |
| 6 | pass | Error -32602: "specify either worktree or worktree_id". |
| 7, 11 | pass | A manual checkout, another extension, another workspace and another profile gave `worktree_not_found` without details. |
| 8, 9 | pass | `checkout_unavailable` had the reason `worktree_missing`. The file and the detached HEAD stayed. |
| 10 | pass | The error had the reason of the hook. The checkout stayed, and the permitted retry made one child. |
| 12 | pass | `checkout_unavailable` had the reason `adoption_foreign_repository`. The directory did not change. |

## Retry an interrupted child checkout

1. Interrupt a child checkout after the daemon reserves its ID. Record the first base commit.
2. Move the parent branch. Refuse the retry with the pre-create hook. Restart the daemon.
3. Allow the same request. Verify the child uses its first base commit and the same ID.
4. Repeat with a failed rollback. Save a local file in the locked checkout.
5. Verify both retry and guarded discard refuse removal. Check that the file and branch remain unchanged.
6. Repeat with a tracked edit, an ignored file and unreadable Git metadata. Verify the same protection.
7. Request an explicit Git ref. Interrupt creation after checkout and before the first session receipt.
8. Retry with a different ref and the same ID. Verify `worktree_name_taken` and no new child session.
9. Retry with the original ref. Verify that the child uses the original commit and checkout path.
10. Reserve a child with an explicit full SHA equal to the parent HEAD. Stop before the first session receipt.
11. Retry with `caller_head` before and after a parent commit. Expect `worktree_name_taken` and no child session.
12. Retry with the original SHA. Verify the original checkout and commit.
13. Reserve another child with `caller_head`. Retry with the same explicit SHA. Expect `worktree_name_taken`.
14. Upgrade a reservation without a stored base mode. Verify that only an exact base match can reuse it.
15. Interrupt another checkout while Git holds the `initializing` lock. Verify Git reports a tracked deletion and an untracked file.
16. Save a local note in the checkout. Restart the daemon and run `compozy worktree cancel <id> --workspace .`.
    Expect refusal. Repeat the original child request.
17. Verify the worktree stays `pending` with the same ID, path, branch and commit. Expect no child session.
18. Verify guarded discard refuses removal. Check the note, Git files and initialization lock.
19. Preserve the files and Git metadata separately. Reconcile the lab checkout with the recorded commit.
20. Verify clean status. Retry the original request and check the ID, commit and saved note.

## Managed integration checkout

1. Start Swarm from a provenance child in the workspace root. Supply a ready managed worktree with a different HEAD.
2. Check that a direct `own` member starts at that HEAD. Verify that a `shared` member uses the integration path.
3. Check that retirement retains an unmerged branch. Merge another member into integration alone and verify guarded removal.
4. Repeat with another workspace, another profile and an extension-owned checkout. Verify refusal before dispatch.
5. Omit the landing ID. Verify the original caller checkout rules.
