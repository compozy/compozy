---
id: ET-session-orphaned-catalog-row
area: ET
title: Inspect and remove a session whose directory is gone
persona: Ada
journey: J-15-operate-session-via-cli-api
expected: "A catalog row whose session directory is gone opens in the session detail view with state `orphaned` and the diagnostic `session_directory_missing` instead of a 404; the operator can remove it through the row action, `compozy session remove`, or the DELETE route, and the row and its cascades disappear. Rows retained for unresolved budget ownership or because they are an instance main stay listed and are reported by `compozy doctor`."
entry_points: web session detail; compozy session get/remove; compozy doctor; HTTP/UDS GET /api/sessions/{id} and DELETE /api/workspaces/{workspace_id}/sessions/{session_id}
qa_status: pending
bug_ids: []
fix_status: fixed
retest_status: pending
fix_commits:
evidence: docs/qa/reports/2026-12-11-pr-2223-orphaned-session-catalog-row.md
last_report: docs/qa/reports/2026-12-11-pr-2223-orphaned-session-catalog-row.md
overlaps: RT-session-clarification-roundtrip; ET-session-move-to-profile
---

## Evidence status

No lab walk has been captured for this scenario yet (`qa_status: pending`). This PR does
not add evidence: the operator-facing walk requires an isolated lab with a real daemon,
web session detail, `compozy doctor`, and `compozy session remove`, which was not run
here. Unit and integration coverage for the daemon sweep, boot tolerance, subagent
export, and API detail lives in `internal/session/orphaned_sweep_test.go`,
`internal/daemon/boot_orphan_sessions_test.go`, `internal/daemon/daemon_integration_test.go`,
and `internal/api/core/session_detail_orphaned_test.go`; that coverage does not replace
the end-to-end walk.

The gap and the reason it was not walked are recorded in
`docs/qa/reports/2026-12-11-pr-2223-orphaned-session-catalog-row.md`. That report lists
the steps the automated suites do not cover: the rendered web detail view, `compozy
doctor` as an operator command, `compozy session remove` against a row whose directory
was removed while the daemon was stopped, and the removal of a row that owns an
unresolved token receipt. The delivery of this PR stays open on that point until an
operator walks it or records a waiver.

Walk (isolated lab, one workspace):

1. Create and stop a session with a completed subagent delegation. Stop the daemon, remove its
   directory in the isolated lab, and restart. The sweep removes the safe row, preserves child
   directories and exports the subagent result to the audit ledger.
2. Repeat with a row that owns an unresolved token receipt. The sweep retains it and
   `compozy doctor` reports reason `budget_unresolved`.
3. Open the retained row from the list: detail shows state `orphaned` and the diagnostic
   `session_directory_missing`; `GET /api/sessions/<id>` returns 200, not 404. Removal is refused
   until ownership is reconciled.
4. After resolving ownership, run `compozy session remove <id>`: it exits 0 and the row disappears.
5. Repeat with an instance main row: it stays listed and `compozy doctor` reports reason
   `instance_main`; rotate the instance before removing it.

The daemon-level sweep, idempotency, corruption tolerance, and cascade export are covered by
`internal/session/orphaned_sweep_test.go`, `internal/daemon/boot_orphan_sessions_test.go`, and
`internal/api/core/session_detail_orphaned_test.go`.
