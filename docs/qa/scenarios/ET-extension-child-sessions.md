---
id: ET-extension-child-sessions
area: ET
title: Create and recover an extension-owned child session
persona: Ada
journey: J-extension-distribution
depends_on: [ET-extension-host-api-grant-continuity]
expected: An extension can create and recover an annotated provenance child from an active tool invocation in its workspace and profile.
entry_points: Extension Host API `sessions/children/create`, `sessions/annotate`, `sessions/list`, and `sessions/usage/summary`
qa_status: pending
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
