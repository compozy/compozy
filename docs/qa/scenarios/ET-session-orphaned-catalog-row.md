---
id: ET-session-orphaned-catalog-row
area: ET
title: Inspect and remove a session whose directory is gone
persona: Ada
journey: J-recover-session-state
expected: "A catalog row whose session directory is gone opens in the session detail view with state `orphaned` and the diagnostic `session_directory_missing` instead of a 404; the operator can remove it through the row action, `compozy session remove`, or the DELETE route, and the row and its cascades disappear. Rows retained for unresolved budget ownership or because they are an instance main stay listed and are reported by `compozy doctor`."
entry_points: web session detail; compozy session get/remove; compozy doctor; HTTP/UDS GET /api/sessions/{id} and DELETE /api/workspaces/{workspace_id}/sessions/{session_id}
qa_status: pending
bug_ids: []
fix_status: fixed
retest_status: pending
fix_commits:
evidence:
last_report:
overlaps: RT-session-clarification-roundtrip; ET-session-move-to-profile
---

Walk (isolated lab, one workspace):

1. Create and stop a session with a completed subagent delegation.
2. Stop the daemon, remove `~/.compozy/sessions/<session-id>/`, and start the daemon.
3. Open the session from the list: the detail view loads with state `orphaned` and the
   "Session folder is missing" diagnostic; `GET /api/sessions/<id>` returns 200, not 404.
4. Run `compozy session remove <id>`: it exits 0; the list no longer shows the row; the child
   session directories remain on disk, and `compozy doctor` reports no
   `session_directory_missing` item for it.
5. Repeat with a row that owns an unresolved token receipt: the sweep and `compozy session
   remove` keep it and `compozy doctor` reports reason `budget_unresolved`.
6. Repeat with an instance main row: it stays listed and `compozy doctor` reports reason
   `instance_main`; rotate the instance before removing it.

The daemon-level sweep, idempotency, corruption tolerance, and cascade export are covered by
`internal/session/orphaned_sweep_test.go`, `internal/daemon/boot_orphan_sessions_test.go`, and
`internal/api/core/session_detail_orphaned_test.go`.
