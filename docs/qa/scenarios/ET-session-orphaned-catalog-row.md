---
id: ET-session-orphaned-catalog-row
area: ET
title: Inspect and remove a session whose directory is gone
persona: Ada
journey: J-15-operate-session-via-cli-api
expected: "A catalog row whose session directory is gone opens in the session detail view with state `orphaned` and the diagnostic `session_directory_missing` instead of a 404; the operator can remove it through the row action, `compozy session remove`, or the DELETE route, and the row and its cascades disappear. Rows retained for unresolved budget ownership or because they are an instance main stay listed and are reported by `compozy doctor`."
entry_points: web session detail; compozy session status/remove; compozy doctor; HTTP/UDS GET /api/sessions/{id} and DELETE /api/workspaces/{workspace_id}/sessions/{session_id}
qa_status: fail
bug_ids: [BUG-20260712-budget-unresolved-unreachable]
fix_status: fixed
retest_status: fail
fix_commits: 42046cfc3
evidence: docs/qa/reports/2026-12-12-pr-2223-orphaned-session-catalog-row.md
last_report: docs/qa/reports/2026-12-12-pr-2223-orphaned-session-catalog-row.md
overlaps: RT-session-clarification-roundtrip; ET-session-move-to-profile
---

## Evidence status

The operator walk was run in an isolated lab against the pushed head `c7bea3fc3` on
2026-12-12; the report is `docs/qa/reports/2026-12-12-pr-2223-orphaned-session-catalog-row.md`
and the lab artifacts are under that run's `qa-artifacts/qa/` tree. The previous gap
record (`docs/qa/reports/2026-12-11-pr-2223-orphaned-session-catalog-row.md`) is kept as
history.

Verdict per step:

| Step | Verdict | What the walk observed |
| --- | --- | --- |
| 1 — safe row swept, child directories preserved, subagent result exported | **Pass** | A real codex-backed parent delegated a subagent through the `compozy__subagent_delegate` native tool; the child settled `completed`. With the daemon stopped and the parent's directory removed, the boot sweep removed the row (`removed_sessions: 1`), the child's directory survived, and the result was exported to the audit ledger as `session.subagents.exported` before the cascade. |
| 2 — row with an unresolved token receipt retained, doctor reports `budget_unresolved` | **Fail** | No product path produces this state: the flag behind the reason (`token_usage_receipts.ownership_unresolved`) is written only at receipt insert time and never recomputed, and the ancestry shape it needs cannot be created because the create routes refuse a parent outside the mutating profile. The retention that does happen is reported as `sweep_pending`. Filed as `BUG-20260712-budget-unresolved-unreachable`. |
| 3 — detail shows `orphaned` plus `session_directory_missing`, `GET /api/sessions/{id}` answers 200, removal refused until ownership is reconciled | **Pass** | HTTP, UDS, `?include_health=true` and the workspace-scoped route all answer 200 with `state: "orphaned"` and the `session_directory_missing` diagnostic; the CLI reports `lifecycle_state: "orphaned"`; removal is refused and the row stays listed. |
| 4 — after resolving ownership, `compozy session remove` exits 0 and the row disappears | **Pass** | After the owning instance is archived, the doctor's reason changes from `instance_main` to `sweep_pending`, `compozy session remove` exits 0, the row leaves the catalog and the removed id answers 404. |
| 5 — instance main row stays listed, doctor reports `instance_main`, rotate before removing | **Pass** | The row stays listed as `orphaned`; the doctor reports `reason: "instance_main"`; `compozy session remove` (exit 65) and the DELETE route (HTTP 409) refuse it while the instance owns it; after the instance is rotated the removal exits 0 and the doctor probe returns to `ok`. |
| web detail view — the rendered panel shows `orphaned` plus `session_directory_missing` | **Fail (fixed on the branch)** | A browser walk against the pushed head found that the orphaned row never opened the detail: `GET /api/sessions/{id}/owner` answered `404` because the owner projection read the session's `meta.json` from disk, and a directory that is gone has no metadata. The web route proves a session through that projection before it opens the detail, so it treated the row as absent and redirected to the agent page. The owner projection now resolves an orphaned row from the durable catalog (read-only), and the session list carries the same `session_directory_missing` diagnostic the detail reports. The row's badge stays `stopped`: `orphaned` is a lifecycle state, not a badge token. Covered by `internal/session/manager_session_owner_test.go` and `internal/api/core/session_owner_orphaned_test.go`. |

The walk's own strict evidence auditor passed with 0 blockers and 0 warnings. The delivery gate
is PR #2223's CI: on the walked head `c7bea3fc3` every required check passed, but on the head that
carries this report the `Go (format, lint)` check failed on the PR's own code with
`internal/session/orphaned_sweep.go:286:2: rangeValCopy: each iteration copies 512 bytes`. The same
line is present at the previously-green head and the QA commit changed no file under `internal/`,
so the earlier green run was served by a warm `vxlint` cache entry. The product code was not changed
by this walk; the finding was reported and the branch closed it with `340e424f0`
(*fix: index the subagent rows instead of copying them*).

The daemon-level sweep, idempotency, corruption tolerance, and cascade export remain covered by
`internal/session/orphaned_sweep_test.go`, `internal/daemon/boot_orphan_sessions_test.go`, and
`internal/api/core/session_detail_orphaned_test.go`.

Walk (isolated lab, one workspace):

1. Create and stop a session with a completed subagent delegation. Stop the daemon, remove its
   directory in the isolated lab, and restart. The sweep removes the safe row, preserves child
   directories and exports the subagent result to the audit ledger. **Walked: pass.**
2. Repeat with a row that owns an unresolved token receipt. The sweep retains it and
   `compozy doctor` reports reason `budget_unresolved`. **Walked: fail — the state is not
   reachable through the product; see `BUG-20260712-budget-unresolved-unreachable`.**
3. Open the retained row from the list: detail shows state `orphaned` and the diagnostic
   `session_directory_missing`; `GET /api/sessions/{id}` returns 200, not 404. Removal is refused
   until ownership is reconciled. **Walked: pass (CLI, HTTP, UDS; the rendered web panel is
   blocked on a missing browser driver).**
4. After resolving ownership, run `compozy session remove <id>`: it exits 0 and the row disappears.
   **Walked: pass.**
5. Repeat with an instance main row: it stays listed and `compozy doctor` reports reason
   `instance_main`; rotate the instance before removing it. **Walked: pass.**
