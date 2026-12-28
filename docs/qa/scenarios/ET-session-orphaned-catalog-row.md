---
id: ET-session-orphaned-catalog-row
area: ET
title: Inspect and remove a session whose directory is gone
persona: Ada
journey: J-15-operate-session-via-cli-api
expected: "A catalog row whose session directory is gone opens in the session detail view with state `orphaned` and the diagnostic `session_directory_missing` instead of a 404; the operator can remove it through the row action, `compozy session remove`, or the DELETE route, and the row and its cascades disappear. Rows retained for unresolved budget ownership, instance-main ownership, or referenced side chats stay listed and are reported by `compozy doctor`; retained side chats remain discoverable from their orphaned parent."
entry_points: web session detail; compozy session status/remove; compozy doctor; HTTP/UDS GET /api/sessions/{id} and DELETE /api/workspaces/{workspace_id}/sessions/{session_id}
qa_status: fail
bug_ids: [BUG-20260712-budget-unresolved-unreachable, BUG-20261227-orphaned-instance-main-unarchivable]
fix_status: fixed
retest_status: pass
fix_commits: 8befb906e; 2346c578c; b2c61fee1; 7a57fe715; 4c1dbc515; 9deae88f0; e3c8ad8e7
evidence: docs/qa/reports/2026-12-12-pr-2223-orphaned-session-catalog-row.md; docs/qa/reports/2026-12-27-pr-2223-orphaned-session-catalog-row-retest.md; docs/qa/reports/2026-12-28-pr-2223-orphaned-session-current-head.md
last_report: docs/qa/reports/2026-12-28-pr-2223-orphaned-session-current-head.md
overlaps: RT-session-clarification-roundtrip; ET-session-move-to-profile
---

## Evidence status

The operator walk was run in an isolated lab against the pushed head `c7bea3fc3` on
2026-12-12; the report is `docs/qa/reports/2026-12-12-pr-2223-orphaned-session-catalog-row.md`
and the lab artifacts are under that run's `qa-artifacts/qa/` tree. The previous gap
record (`docs/qa/reports/2026-12-11-pr-2223-orphaned-session-catalog-row.md`) is kept as
history.

The walk covered every step the operator path reaches. Step 2 stays unwalked: the state it
needs is not reachable through ordinary operator action, and `BUG-20260712-budget-unresolved-unreachable`
records it as a database state a lab must prepare directly.

The retest after the branch was rebased onto the current `main` ran on 2026-12-27 against the
head `e3c8ad8e7`; its report is
`docs/qa/reports/2026-12-27-pr-2223-orphaned-session-catalog-row-retest.md`. It re-walked the
paths the rebase touched — the doctor's `sweep_pending` message and the orphaned-target read —
and confirmed steps 1, 3 and 5 on the shipped binary. It also found a defect the first walk
never reached: the doctor told the operator to archive an instance whose orphaned main
session the archive path refused, so the row had no way out. `BUG-20261227-orphaned-instance-main-unarchivable`
records it, and `e3c8ad8e7` closes it. The web detail leg stayed blocked because the lab had no
browser driver on that host.

The current-head walk ran on 2026-12-28 against head `eb5fbcd02`; its report is
`docs/qa/reports/2026-12-28-pr-2223-orphaned-session-current-head.md`. It re-walked the safe
sweep/export, retained detail, removal after ownership reconciliation, instance-main
retention/rotation, side-chat retention/discovery (step 6), and the rendered web detail leg
with `agent-browser`. Step 2 remains unreachable through ordinary operator action under
`BUG-20260712-budget-unresolved-unreachable`.

Verdict per step:

| Step | Verdict | What the walk observed |
| --- | --- | --- |
| 1 — safe row swept, child directories preserved, subagent result exported | **Pass** | A real codex-backed parent delegated a subagent through the `compozy__subagent_delegate` native tool; the child settled `completed`. With the daemon stopped and the parent's directory removed, the boot sweep removed the row (`removed_sessions: 1`), the child's directory survived, and the result was exported to the audit ledger as `session.subagents.exported` before the cascade. |
| 2 — row with an unresolved token receipt retained, doctor reports `budget_unresolved` | **Fail** | No operator path produces this state: the reason is derived from the session's current ancestry, and the ancestry shape it needs cannot be created because the create routes refuse a parent outside the mutating profile, while the product's own delete preserves the parent edge. The retention that does happen is reported as `sweep_pending`. The defect is fixed at the read (the verdict is re-derived instead of frozen at receipt insert time), so the state is now reachable as a *database* state; it is still not reachable by operator action. Filed as `BUG-20260712-budget-unresolved-unreachable`. |
| 3 — detail shows `orphaned` plus `session_directory_missing`, `GET /api/sessions/{id}` answers 200, removal refused until ownership is reconciled | **Pass** | HTTP, UDS, `?include_health=true` and the workspace-scoped route all answer 200 with `state: "orphaned"` and the `session_directory_missing` diagnostic; the CLI reports `lifecycle_state: "orphaned"`; removal is refused and the row stays listed. Re-confirmed on the current head `eb5fbcd02`. |
| 4 — after resolving ownership, `compozy session remove` exits 0 and the row disappears | **Pass** | After the owning instance is archived, the doctor's reason changes from `instance_main` to `sweep_pending`, `compozy session remove` exits 0, the row leaves the catalog and the removed id answers 404. |
| 5 — instance main row stays listed, doctor reports `instance_main`, rotate before removing | **Pass** | The row stays listed as `orphaned`; the doctor reports `reason: "instance_main"`; `compozy session remove` (exit 65) and the DELETE route (HTTP 409) refuse it while the instance owns it; after the instance is rotated the removal exits 0 and the doctor probe returns to `ok`. |
| web detail view — the rendered panel shows `orphaned` plus `session_directory_missing` | **Pass** | A browser walk against the pushed head found that the orphaned row never opened the detail: `GET /api/sessions/{id}/owner` answered `404` because the owner projection read the session's `meta.json` from disk, and a directory that is gone has no metadata. The web route proves a session through that projection before it opens the detail, so it treated the row as absent and redirected to the agent page. The owner projection now resolves an orphaned row from the durable catalog (read-only), and the session list carries the same `session_directory_missing` diagnostic the detail reports. The row's badge stays `stopped`: `orphaned` is a lifecycle state, not a badge token. Covered by `internal/session/manager_session_owner_test.go` and `internal/api/core/session_owner_orphaned_test.go`. A second browser walk against the published head found the remaining gap: the detail panel showed "Session status: Stopped" and rendered none of the diagnostics the API already delivered. The panel now shows the daemon's findings for the session in the daemon's own words — "Session folder is missing" with its message — so the operator sees that the directory is gone. Covered by `web/src/systems/session/components/__tests__/session-diagnostics-notice.test.tsx` and the window suite `web/src/systems/os/apps/session/__tests__/session-window-content.test.tsx`. Re-confirmed on `eb5fbcd02` with `agent-browser`: the rendered PT-BR panel showed "A pasta da sessão não existe" with its localized explanation. |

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
2. Repeat with a row that owns a token receipt whose budget owner cannot be resolved from the
   session's current ancestry. The sweep retains it and `compozy doctor` reports reason
   `budget_unresolved`. **Walked: not reached — the state is not reachable through ordinary
   operator action; see `BUG-20260712-budget-unresolved-unreachable`.** The state is a *database*
   state, so a QA lab must prepare it directly rather than by an operator action: a `spawn` or
   `recovery` session whose parent edge is absent from both `sessions` and
   `deleted_session_budget_lineage`, in a profile that owns an agent instance, with a token receipt
   on the row. The product's own delete preserves the parent edge
   (`preserve_deleted_session_budget_lineage`), so preparing the state means removing the edge past
   that trigger.
3. Open the retained row from the list: detail shows state `orphaned` and the diagnostic
   `session_directory_missing`; `GET /api/sessions/{id}` returns 200, not 404. Removal is refused
   until ownership is reconciled. **Walked: pass (CLI, HTTP, UDS; the rendered web panel is
   blocked on a missing browser driver).**
4. After resolving ownership, run `compozy session remove <id>`: it exits 0 and the row disappears.
   **Walked: pass.**
5. Repeat with an instance main row: it stays listed and `compozy doctor` reports reason
   `instance_main`; rotate the instance before removing it. **Walked: pass.**
6. Repeat with a missing parent whose side chat directory is healthy: the boot sweep keeps the
   parent catalog row, `compozy doctor` reports `side_chats`, and the side chat remains reachable
   through the parent's side-list route. **Walked: pass on `eb5fbcd02`.**
