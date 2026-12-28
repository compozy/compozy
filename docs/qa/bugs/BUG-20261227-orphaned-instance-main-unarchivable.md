# BUG-20261227-orphaned-instance-main-unarchivable: the doctor names an action the operator cannot take

- **Status:** fixed
- **Impact (user-side):** Blocks-Completion
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Ada
- **Journey Step:** J-15-operate-session-via-cli-api, steps 3 and 5
- **Scenarios:** ET-session-orphaned-catalog-row
- **Found:** 2026-12-27 · **Report:** `docs/qa/reports/2026-12-27-pr-2223-orphaned-session-catalog-row-retest.md`

## Summary

Ada's daemon kept a session row whose folder was gone because an always-on agent
instance still owned it. The doctor told her the fix: "Rotate or archive the instance
before removing it." Archiving the instance failed with `session must be stopped before
archiving`. The row stayed in the catalog forever and the instance could not be
rotated, so the guidance the product gave was the one thing she could not do.

## Reproduction

- **Charter:** ET-session-orphaned-catalog-row · **Tour:** Runtime & lifecycle
- **Environment:** isolated lab daemon over HTTP + UDS, `en-US`, headless operator

1. Create an always-on agent and its instance in a registered workspace; the instance
   owns a main session.
2. Stop the daemon and remove the main session's directory from disk.
3. Start the daemon again and run `compozy doctor`.
4. Run `compozy agent instance archive <agent> --workspace <workspace>`.

**Expected:** the doctor reports the retained row with the `instance_main` reason, and the
archive it names succeeds, releasing the row for the next sweep.
**Actual:** the doctor reports the row and the archive fails with
`store: archive instance wake transaction: store: execute sqlite write callback: store:
session must be stopped before archiving: sess-7d1b6a354db12cbe`. The row stays listed
and the instance stays active.

## Evidence

- `docs/qa/reports/2026-12-27-pr-2223-orphaned-session-catalog-row-retest.md` — the walk
  that found it, with the doctor output and the archive error.
- Independent read path: the same row answered **200** over HTTP and UDS with
  `state: "orphaned"` and the `session_directory_missing` diagnostic, and
  `DELETE /api/workspaces/{ws}/sessions/{id}` answered **409** `session_is_instance_main`.

## Fix

- **Root cause:** the `orphaned` catalog-only state is terminal, but the archive path kept
  its own narrower definition of terminal. The store's Go guards, the `ArchiveInstanceMain`
  query and the schema's `trg_sessions_archive_update_guard` trigger accepted only
  `stopped`, so the state the product creates had no way out through the operator's
  recovery.
- **Fix commit:** `e3c8ad8e7`
- **Regression test:** `internal/store/globaldb/global_db_instance_orphan_archive_test.go` —
  `TestArchiveInstanceWithOrphanedMainSession` fails before the fix and passes after.

## Verification

- **Retested:** 2026-12-27, same persona/journey · **Report:**
  `docs/qa/reports/2026-12-27-pr-2223-orphaned-session-catalog-row-retest.md`
- **Result:** the instance archives with its orphaned main session, the doctor then reports
  the row as `sweep_pending` ("cleanup pending"), and the row leaves the catalog on the
  next sweep.
