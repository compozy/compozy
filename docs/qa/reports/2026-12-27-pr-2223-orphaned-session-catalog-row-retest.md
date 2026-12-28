# QA Run Report — 2026-12-27 — PR #2223 Orphaned session retest after the rebase

- **Scope:** Retest of `ET-session-orphaned-catalog-row` against the rebased head of PR #2223. The rebase changed the doctor's `sweep_pending` message and the monitor's orphaned-target read, so the previous walk's evidence no longer covered the shipped code. This run walks the operator path the rebase touched and the steps whose evidence was invalidated.
- **Cadence tier:** targeted (lab-allocated profile; required surfaces `cli,api,runtime`)
- **Build:** `e3c8ad8e7` (`./bin/compozy`, `vcs.revision=e3c8ad8e7…`) · **Environment:** isolated lab — `COMPOZY_HOME=/home/carlos/.cache/tmp/compozyqa-9ddae35052aa/runtime`, HTTP `http://127.0.0.1:58285`, UDS `/home/carlos/.cache/tmp/compozyqa-9ddae35052aa/runtime/compozyd.sock`
- **Started:** 2026-12-27T20:45:00Z · **Status:** closed
- **Prior art:** `docs/qa/reports/2026-12-12-pr-2223-orphaned-session-catalog-row.md` (the walk that closed the CLI/API/runtime legs; the browser leg stays blocked there and here)
- **Final verdict: PASS with one defect found and fixed** — every step the rebase touched holds on the shipped head, and the walk found a defect the earlier walk never reached: the instance-main retention told the operator to archive an instance that could not be archived.

## Personas

| Persona | Base | Device / Network / Locale | Sessions |
|---|---|---|---|
| Ada | An operator who removes residual session rows and inspects what the daemon kept | Desktop operator, isolated lab daemon over HTTP + UDS, `en-US` | J-15 |

## Flows in Scope

- `J-15-operate-session-via-cli-api` — operate a session via CLI / API, with CLI ↔ HTTP ↔ UDS parity (`../journeys/J-15-operate-session-via-cli-api.md`)

## Session Matrix & Results

| # | Charter | Journey / Scenario | Persona | Tour | Status | Issue | Fix commit |
|---|---|---|---|---|---|---|---|
| 1 | ET-session-orphaned-catalog-row | J-15 / step 1 — safe orphaned row: the boot sweep removes it and the row leaves the catalog | Ada | Runtime & lifecycle | Pass | | |
| 2 | ET-session-orphaned-catalog-row | J-15 / step 3 — retained row detail: `state: orphaned`, diagnostic `session_directory_missing`, HTTP 200 (not 404), removal refused while the instance owns it | Ada | Cross-surface parity | Fixed | `BUG-20261227-orphaned-instance-main-unarchivable` | `e3c8ad8e7` |
| 3 | ET-session-orphaned-catalog-row | J-15 / step 5 — instance main row stays listed, the doctor reports `instance_main`, and the instance archives with it | Ada | Runtime & lifecycle | Fixed | `BUG-20261227-orphaned-instance-main-unarchivable` | `e3c8ad8e7` |
| 4 | ET-session-orphaned-catalog-row | J-15 / step 2 — row with an unresolved token receipt: the sweep retains it and `compozy doctor` reports `budget_unresolved` | Ada | Runtime & lifecycle | Skipped | `BUG-20260712-budget-unresolved-unreachable` | |
| 5 | ET-session-orphaned-catalog-row | J-15 / web detail view — the rendered browser detail shows `orphaned` plus `session_directory_missing` | Ada | Web | Blocked (needs human verify) | `BROWSER_MODE=blocked` | |

Status legend: `Pending | Pass | Fixed | Skipped | Blocked (needs human verify) | Blocked (human decision)`

## Session Debriefs

### ET-session-orphaned-catalog-row — Ada

- **Ran:** 2026-12-27T20:45:00Z → 2026-12-27T21:52:00Z (box respected: yes)
- **Findings:**
  - Step 1 **Pass.** A stopped session whose directory was removed out from under the daemon was swept at the next boot (`daemon: orphaned session sweep complete`, `removed_sessions: 1`). The row left the catalog: `compozy session list` shows no row, and `GET /api/sessions/{id}` answers **404** with `session_not_found`.
  - Step 3 **Pass after the fix.** The retained row answers **200** over HTTP and over UDS, with `state: "orphaned"`, `badge: "stopped"` and the `session_directory_missing` diagnostic ("Session folder is missing" / "The session record exists but its folder is gone. You can inspect or remove the session."). The CLI reports `lifecycle_state: "orphaned"`. The `DELETE /api/workspaces/{ws}/sessions/{id}` route refuses the removal with **409** `session_is_instance_main` while the instance owns the row.
  - Step 5 **Fixed.** The doctor reports the retained row with `reason: "instance_main"` and the guidance "Rotate or archive the instance before removing it." The archive it names **failed**: `store: archive instance wake transaction: … session must be stopped before archiving: sess-7d1b6a354db12cbe`. The row is `orphaned`, and the archive guards — the store's Go guards, the `ArchiveInstanceMain` query and the schema's `trg_sessions_archive_update_guard` trigger — accepted only `stopped`. The doctor told the operator to take an action no operator could take. The fix accepts the terminal `orphaned` state on the archive path (the Go guards, the query and the trigger, with the trigger keeping its second rule: an already-archived row never changes state). After the fix the instance archives, the doctor reports the row as `sweep_pending` ("cleanup pending"), and the row leaves the catalog on the next sweep.
  - The doctor's `sweep_pending` text now reads as pending cleanup rather than a refusal — "The session folder is gone and the row is still waiting for the daemon boot sweep to remove it (sweep_pending). The sweep owns the removal, so restarting the daemon retries it; remove the session explicitly if the row must go before the next boot." That is the rebased text the earlier walk could not check.
  - Step 2 **Skipped.** The `budget_unresolved` retention is not reachable through ordinary operator action, exactly as `BUG-20260712-budget-unresolved-unreachable` records. The state is a *database* state, so a lab must prepare it directly; this retest did not prepare it, because the rebase did not touch that path.
- **Bugs filed/updated:** `BUG-20261227-orphaned-instance-main-unarchivable` (new), `BUG-20260712-budget-unresolved-unreachable` (unchanged, still open)
- **Scenarios settled:** `ET-session-orphaned-catalog-row` → steps 1, 3, 5 settled on this head; step 2 remains unreachable by operator action; the web detail leg stays blocked (no browser driver on this host).
- **Paper cuts:**
  - `compozy session remove` prints its "ran without a confirmation" warning **after** it has already removed the row. A second `session remove` then answers "session not found", which reads like a failure of a removal that in fact succeeded. Sharpness: dull-to-sharp (it misreports the outcome of a successful removal).
  - The `worktree_binding` block of the orphaned detail answers `unavailable_reason: "session: session not found"` beside a detail that answers 200. The two disagree in the same payload. Sharpness: dull (a derived read of a row whose directory is gone).
- **Surprises:**
  - The orphaned main session's `session stop` answers `state: orphaned`, `verified: false` — the PR's own change, confirmed on the shipped binary.
  - The instance main row survives the boot sweep with `retained_instance_main_sessions: 1` and the observer reports `orphaned_sessions: 1`, so the retention is visible in two independent logs.
- **Suggested next charter:** the web detail leg, once a browser driver is available on the host.

## What Was Fixed

### BUG-20261227-orphaned-instance-main-unarchivable: the doctor names an action no operator can take
- **Symptom:** `compozy doctor` reports an orphaned instance-main row with "Rotate or archive the instance before removing it." `compozy agent instance archive` then fails with `session must be stopped before archiving`, so the row can never leave the catalog and the instance can never be rotated. The operator is stuck with a retained row and no way out.
- **Root cause:** PR #2223 added the `orphaned` catalog-only state as a terminal state, but the archive path kept its own definition of terminal: the store's Go guards (`guardIndependentSubagentArchive`, `sessionArchiveFamilyIDs`, `archiveTreeMemberIDs`), the `ArchiveInstanceMain` query and the schema's `trg_sessions_archive_update_guard` trigger all accepted only `stopped`. The orphan state was terminal everywhere liveness is decided, except where the operator's recovery lives.
- **Fix:** `e3c8ad8e7` — the archive path accepts the terminal `orphaned` state (`internal/store/globaldb/global_db_session_archive.go`, `internal/store/globaldb/global_db_session_tree.go`, `internal/store/globaldb/queries/agent_instances.sql`), and the schema's archive trigger accepts it while keeping its second rule — an already-archived row never changes state, so a reconcile never re-labels an archived row as orphaned (`internal/store/globaldb/schema/definitions/20_sessions.sql`, migration `00279_schema.sql`).
- **Regression test:** `internal/store/globaldb/global_db_instance_orphan_archive_test.go` — `TestArchiveInstanceWithOrphanedMainSession` fails before the fix (the archive refuses the row) and passes after. `TestGlobalDBReconcileSessionsWithArchivedMissingFolder` covers the trigger's second rule and stayed green through the change.
- **Retested:** steps 3 and 5 of this scenario, in fresh sessions against the rebuilt binary: the instance archives, the doctor reports `sweep_pending`, and the row leaves the catalog.

## Paper Cuts

| Persona | Where (journey/step) | Felt | Sharpness | Outcome |
|---|---|---|---|---|
| Ada | J-15 step 4 — `compozy session remove` | "It says it needs `--yes` after it already removed the row, so the second try looks like a failure." | dull-to-sharp | watching |
| Ada | J-15 step 3 — the orphaned detail payload | "The detail says the folder is gone and shows me `session not found` in the same answer." | dull | watching |

## Runtime Errors Observed

- `store: archive instance wake transaction: store: execute sqlite write callback: store: session must be stopped before archiving: sess-7d1b6a354db12cbe` — the archive of an instance whose main session is orphaned. Fixed on this head (`e3c8ad8e7`); filed as `BUG-20261227-orphaned-instance-main-unarchivable`.

## Human Verifications Needed

- [ ] Open a session whose directory is gone in the browser and confirm the detail panel shows `orphaned` plus the `session_directory_missing` finding, and that the finding reads in the selected locale. The lab has no browser CLI on this host (`BROWSER_MODE=blocked`), so the web leg stays unwalked. (row #5)

## Decisions for a Human

None. The one defect this walk found had a bounded fix and is closed on the branch.

## Learnings

- A new terminal state must be traced through every path that decides terminality, not only the ones that decide liveness. The orphan state was terminal in twenty-odd liveness checks and non-terminal in the four archive guards — and the archive guards are the operator's only way out of the state the product creates.
- The schema's archive trigger carried two rules in one trigger ("a live row cannot be archived" and "an archived row is frozen"). Relaxing the first without splitting them let a reconcile re-label an archived row. Splitting the rules inside the trigger kept both.

## Final Status

- **QA outcome:** the operator path the rebase touched holds on the shipped head. Steps 1, 3 and 5 are settled; step 2 stays unreachable by operator action under an open bug; the web detail leg stays blocked on the browser driver.
- **Coverage:** CLI, HTTP and UDS on the same lab daemon, over the built binary of the branch head.
- **Limitations:** no browser driver on this host, so the rendered web detail is unverified; no live provider was needed, so the walk exercised the session lifecycle and the catalog, not an agent turn.
- **Ready for merge on this scenario:** yes, with the web leg blocked on the human verification above.
