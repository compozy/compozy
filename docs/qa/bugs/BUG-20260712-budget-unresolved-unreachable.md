# BUG-20260712-budget-unresolved-unreachable: The doctor reason `budget_unresolved` names a retention no operator action can produce

- **Status:** open
- **Impact (user-side):** Trust-Damage
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Ada
- **Journey Step:** J-15-operate-session-via-cli-api, step 2
- **Scenarios:** ET-session-orphaned-catalog-row
- **Found:** 2026-12-12 · **Report:** docs/qa/reports/2026-12-12-pr-2223-orphaned-session-catalog-row.md

## Summary

Ada is told that when a session row survives because its spend cannot be attributed, `compozy doctor`
will say so: the retained row appears with the reason `budget_unresolved` ("Orphaned session retained
for budget reconciliation") and the runbook tells her to "Reconcile the daily budget ledger before
removing the row". She cannot get into that state. Every operator action she tries either never
produces the row or produces a different reason, so the documented instruction has no exit: the
retention she is told to reconcile cannot be reconciled, because she can never create it.

The same walk found the neighbouring half of the story: a row that *is* retained for budget reasons
is reported by `compozy doctor` as `sweep_pending` ("Retry the daemon boot or remove the session
explicitly"), and the boot sweep it points at fails on the very ledger that caused the retention.

## Reproduction

- **Charter:** ET-session-orphaned-catalog-row · **Tour:** Runtime & lifecycle
- **Environment:** isolated lab daemon, `COMPOZY_HOME=/tmp/compozyqa-b65b4bcb83cb/runtime`, HTTP `127.0.0.1:37537`, UDS `compozyd.sock`; operator CLI + HTTP; `en-US`

1. Read the scenario's step 2 and the runbook's retained-reason table: a row with a token receipt
   whose ownership is unresolved is retained by the boot sweep and reported by `compozy doctor` with
   the reason `budget_unresolved`.
2. Create a session, let it earn a token receipt, then remove the session so the sweep has an
   orphaned row to consider.
3. Observe `compozy doctor`: the row is reported as `sweep_pending`, never `budget_unresolved`.
4. Try to create the state the reason describes — a `spawn`/`recovery` session whose parent edge is
   missing while a token receipt exists — with `compozy session new --lineage-kind recovery` under a
   parent in another profile. The create route refuses it:
   `error: api: workspace-scoped resource not found`.
5. Try the product's other routes to a cross-profile child: `compozy session move-to-profile`
   (produces a `fork` child, whose ancestry walk stops at the fork and therefore resolves),
   `compozy session cleanup` (deletes children before their parents, so the deleted parent's edge is
   preserved by the `preserve_deleted_session_budget_lineage` trigger and the ancestry still
   resolves), `compozy workspace remove` (deletes the parent's sessions in bulk, same preservation),
   `compozy agent instance archive/adopt` (the archive leaves the row, the adoption stamps an
   instance id that resolves the owner).
6. Observe that no route yields a row the sweep retains with the reason `budget_unresolved`.

**Expected:** an operator can reach the documented state, or the documentation and the doctor
reason describe a state the product actually produces, with a named action that resolves it.
**Actual:** `budget_unresolved` is unreachable; the retention that does happen is reported as
`sweep_pending` with a boot-retry instruction that cannot succeed.

## Evidence

- `qa/evidence/step4n-reachability-conclusion.txt` — the reachability analysis, with the SQL
  predicate for `ownership_unresolved` and the routes walked.
- `qa/evidence/step2f-cross-profile-recovery.txt` — the create route refuses a parent outside the
  mutating profile (`api: workspace-scoped resource not found`).
- `qa/evidence/step2i-cross-profile-child.txt` — the same refusal over the HTTP route.
- `qa/evidence/step4q-current-state.txt` — the doctor reports the retained row as `sweep_pending`,
  not `budget_unresolved`.
- `qa/evidence/step4a-remove-attempt-before-reconcile.txt` — the actual retention refusal the
  operator meets: `session: budget ledger is not safe to delete: observe: refusing deletion until
  budget receipt is durable: local budget ledger unreadable`.
- Independent read path: the lab's own `token_usage_receipts` table holds **zero** rows with
  `ownership_unresolved = 1` after the whole walk, and the schema has no `UPDATE` that sets the
  flag — it is written only at receipt insert time, from the owner query.

## Fix

<!-- filled when status moves to fixed -->
- **Root cause:** *Symptom:* the doctor reason `budget_unresolved` and the runbook row are
  unreachable. *Cause:* the flag behind the reason (`token_usage_receipts.ownership_unresolved`) is
  computed once, when the receipt is inserted, from the ancestry at that moment; nothing recomputes
  it, and the ancestry shape it needs (a `spawn`/`recovery` leaf whose parent edge is absent from
  both `sessions` and `deleted_session_budget_lineage`, in a profile that owns an agent instance)
  cannot be produced through the product's create routes, which refuse a parent outside the
  mutating profile.
- **Fix commit:** _(not fixed in this run — reported with evidence)_
- **Regression test:** _(not added in this run)_

## Verification

<!-- filled when status moves to verified -->
- **Retested:** _(pending)_
- **Result:** _(pending)_
