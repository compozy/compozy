# Orphaned session catalog row

An **orphaned session** is a row in the global session catalog (`sessions`) whose session
directory under `~/.compozy/sessions/<id>/` is gone. The row survives while `meta.json` and
`events.db` do not, so the catalog list shows it but filesystem-backed reads cannot open it.

## What changed

- `orphaned` is a declared session state, not an ad-hoc string. It is catalog-only: a
  `meta.json` with `state: orphaned` is refused. Filesystem-backed execution cannot open a
  missing directory.
- `GET /api/sessions/{id}` returns `200` with `state: "orphaned"` and the diagnostic
  `session_directory_missing` instead of `404 session_not_found`.
- `compozy session remove <id>` and `DELETE /api/workspaces/{ws}/sessions/{id}` delete the
  row and its cascades.
- Boot reconciliation marks missing directories `orphaned` (as before) and a following sweep
  removes the safe rows.

## Inspect

```bash
compozy session list --all
compozy session get <session-id> -o json
compozy doctor --json | jq '.items[] | select(.code == "session_directory_missing")'
```

A retained row appears in `compozy doctor` with one of these reasons:

| Reason | Meaning |
| --- | --- |
| `budget_unresolved` | A `token_usage_receipts` row still has `ownership_unresolved = 1`. Reconcile the daily budget ledger before removing it. |
| `instance_main` | The row is the main session of a live agent instance. Rotate or archive the instance first. |
| `sweep_pending` | The boot sweep has not removed it yet (deletion failed); retry boot or remove explicitly. |

## Remove

```bash
compozy session remove <session-id>
```

The removal cascades `session_subagents`, `session_health`, `token_stats`, prompt admissions,
input queue, pending interactions, work links, placements, and permission log rows. It keeps
`deleted_session_budget_lineage`, the telemetry `event_summaries` audit log, and every child
session directory. Subagent results are written to the audit ledger as
`session.subagents.exported` before the cascade.
If that export fails, deletion of either an orphaned or ordinary session fails until the audit
ledger is writable, so its subagent results are retained.

If the CLI reports `session_is_instance_main`, the row cannot be removed while the instance
still points at it.

## Corrupt `events.db`

A confirmed corrupt `events.db` (for a session whose directory still exists) is still refused
by the integrity guard. Boot now logs `daemon: session database corrupt; retained for diagnosis`
and continues instead of aborting. Do not delete the directory: retain it for recovery. The
telemetry `event_summaries` remains the audit-log safety net for the missing history.

## Verification

- `internal/session/orphaned_sweep_test.go` covers `CatalogStatus`, delete, the sweep and its
  idempotency, instance-main and budget retention, and subagent export.
- `internal/api/core/session_detail_orphaned_test.go` covers the `200` + diagnostic detail read.
- `internal/daemon/boot_orphan_sessions_test.go` covers the non-fatal sweep and corruption
  classification; `internal/daemon/daemon_integration_test.go` covers boot with a real corrupt
  `events.db`.
