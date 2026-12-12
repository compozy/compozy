# QA Run Report — 2026-12-11 — PR #2223 Orphaned session catalog row

Branch run for PR #2223 at `26175a92f` plus the remediation commits on top of it.
**No operator walk was performed.** This report records that gap, its cause, and what the
automated coverage does and does not prove. It does not claim the scenario passed.

## Personas

- Ada, an operator who removes residual session rows and inspects what the daemon kept.

## Flows in Scope

- J-15, operate a session via CLI and API: scenario `ET-session-orphaned-catalog-row`.

## Session Matrix & Results

| Charter | Persona | Journey | Surface | Result |
| --- | --- | --- | --- | --- |
| Orphaned row opens in the detail view with state `orphaned` and `session_directory_missing` | Ada | J-15 | Web | Not walked |
| `GET /api/sessions/{id}` and the workspace detail route answer `200`, not `404` | Ada | J-15 | HTTP, UDS | Not walked |
| `compozy session remove <id>` and `DELETE /api/workspaces/{ws}/sessions/{id}` remove the row and its cascades | Ada | J-15 | CLI, HTTP, UDS | Not walked |
| `compozy doctor` reports the retained reasons `budget_unresolved` and `instance_main` | Ada | J-15 | CLI | Not walked |

Every row is **Not walked**: no row carries a pass, a fail, or a partial result.

## Why the walk did not run

The scenario needs an isolated lab with a real daemon, the web session detail view, `compozy doctor`,
and `compozy session remove`, plus a session directory that the operator removes out from under a
live catalog row. That lab was not provisioned for this change, and this PR does not claim it.

The gap is recorded here rather than papered over with a synthetic walk: the AGENTS.md QA rule
requires changed user-visible behavior to be verified in its affected `docs/qa/scenarios/` file
before delivery, and allows only documented external or decision blockers to remain unverified. A
missing lab is a process gap in this delivery, not an external blocker, so the scenario stays
`qa_status: pending` and `retest_status: pending` and the delivery of this PR remains open on that
point until an operator walks it or records a waiver.

## What the automated coverage proves, and what it does not

Proven by the owning suites on the pushed head:

- `internal/session/orphaned_sweep_test.go`: `CatalogStatus` resolves a residual row while
  `StoredStatus` keeps returning `ErrSessionNotFound`; a catalog read failure is reported as a
  failure rather than as a missing session; the sweep removes a safe row, retains a row with
  unresolved token ownership and a row that is an instance main, and is idempotent; a child
  finalization that runs concurrently with the parent's delete is serialized with the export
  snapshot, so no committed result is erased by the `session_subagents` cascade; a delete whose
  parent-lock wait is canceled returns the cancellation without exporting or deleting; the health
  read of a residual row derives from the catalog row and stays wake-ineligible.
- `internal/api/core/session_detail_orphaned_test.go`: both detail routes answer `200` with
  `state: "orphaned"` and the `session_directory_missing` diagnostic, including with
  `include_health=true`, and `DELETE` answers `204`.
- `internal/cli/cli_integration_test.go`: `compozy session remove` against an orphaned row exits `0`
  and the catalog row is gone afterwards.
- `internal/daemon/boot_orphan_sessions_test.go` and `internal/daemon/daemon_integration_test.go`:
  the boot sweep is non-fatal and idempotent, and a real corrupt `events.db` keeps the daemon up
  while the corruption is diagnosed.

Not proven by those suites, and still open:

- The rendered web session detail view: that the operator actually sees the `orphaned` state and the
  `session_directory_missing` diagnostic in the browser, rather than a blank or error panel.
- `compozy doctor` as an operator command: that the retained rows and their reasons are printed in
  the operator's terminal.
- The `compozy session remove` command line as an operator runs it, against a row whose directory was
  removed while the daemon was stopped.
- The end-to-end removal of a row that owns an unresolved token receipt, and the refusal to remove
  it until ownership is reconciled.

## Session Debriefs

None. No operator walk was run.

## What Was Fixed

Nothing in this walk, because no walk was run.

## Open items for the next walk

1. Provision the isolated lab (own home, HTTP port and socket; every inherited `COMPOZY_*` variable
   unset) and walk the five steps in `docs/qa/scenarios/ET-session-orphaned-catalog-row.md`.
2. Capture the web detail screenshot for the `orphaned` row, the `compozy doctor` output for both
   retained reasons, and the `compozy session remove` transcript.
3. Record the result in the scenario file and set `qa_status` and `retest_status` from the walk,
   not from this report.
