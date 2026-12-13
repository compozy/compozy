# QA Run Report — 2026-12-12 — PR #2223 Orphaned session catalog row

- **Scope:** Operator walk of `ET-session-orphaned-catalog-row` on the pushed head of PR #2223 (`c7bea3fc3`, branch `spec/orphaned-session`). Covers the five scenario steps: boot sweep of a safe orphaned row, retention of a row with an unresolved token receipt, the orphaned detail read over HTTP/UDS, removal after ownership is reconciled, and the instance-main retention/rotation case.
- **Cadence tier:** targeted (lab-allocated profile; required surfaces `cli,api,runtime,web`)
- **Build:** `c7bea3fc3` (`./bin/compozy`, `vcs.revision=c7bea3fc30f680e44740f19fd8b4aab85c470b4c`) · **Environment:** isolated lab — `COMPOZY_HOME=/tmp/compozyqa-b65b4bcb83cb/runtime`, HTTP `http://127.0.0.1:37537`, UDS `/tmp/compozyqa-b65b4bcb83cb/runtime/compozyd.sock`
- **Started:** 2026-12-12T22:05:00Z · **Status:** closed
- **Prior art:** `docs/qa/reports/2026-12-11-pr-2223-orphaned-session-catalog-row.md` recorded the gap (no walk). This run closes it for the CLI/API/runtime legs; the browser leg stays blocked (see Human Verifications Needed).
- **Final verdict: FAIL** — the walk passes on every leg the scenario states except step 2, where the `budget_unresolved` retention the scenario asks for cannot be produced by any product path.

## Personas

| Persona | Base | Device / Network / Locale | Sessions |
|---|---|---|---|
| Ada | An operator who removes residual session rows and inspects what the daemon kept | Desktop operator, isolated lab daemon over HTTP + UDS, `en-US` | J-15 |

## Flows in Scope

- `J-15-operate-session-via-cli-api` — operate a session via CLI / API, with CLI ↔ HTTP ↔ UDS parity (`../journeys/J-15-operate-session-via-cli-api.md`)

## Session Matrix & Results

| # | Charter | Journey / Scenario | Persona | Tour | Status | Issue | Fix commit |
|---|---|---|---|---|---|---|---|
| 1 | ET-session-orphaned-catalog-row | J-15 / step 1 — safe orphaned row: sweep removes it, child dirs survive, subagent result exported to the audit ledger | Ada | Runtime & lifecycle | Pass | | |
| 2 | ET-session-orphaned-catalog-row | J-15 / step 2 — row with an unresolved token receipt: sweep retains it, `compozy doctor` reports `budget_unresolved` | Ada | Runtime & lifecycle | Fail | `BUG-20260712-budget-unresolved-unreachable` | |
| 3 | ET-session-orphaned-catalog-row | J-15 / step 3 — retained row detail: `state: orphaned`, diagnostic `session_directory_missing`, `GET /api/sessions/ID` answers 200 (not 404), removal refused until ownership reconciled | Ada | Cross-surface parity | Pass | | |
| 4 | ET-session-orphaned-catalog-row | J-15 / step 4 — after ownership is reconciled, `compozy session remove ID` exits 0 and the row disappears | Ada | Cross-surface parity | Pass | | |
| 5 | ET-session-orphaned-catalog-row | J-15 / step 5 — instance main row stays listed, `compozy doctor` reports `instance_main`, rotate/archive the instance before removing | Ada | Runtime & lifecycle | Pass | | |
| 6 | ET-session-orphaned-catalog-row | J-15 / web detail view — the rendered browser detail shows `orphaned` plus `session_directory_missing` | Ada | Web | Blocked (needs human verify) | `BROWSER_MODE=blocked` | |

Status legend: `Pending | Pass | Fixed | Skipped | Blocked (needs human verify) | Blocked (human decision)`

## Session Debriefs

### ET-session-orphaned-catalog-row — Ada

- **Ran:** 2026-12-12T22:05:00Z → 2026-12-13T00:40:00Z (box respected: yes)
- **Findings:**
  - Step 1 **Pass.** A real codex-backed parent session (`sess-f0561c836dcc4425`) delegated a subagent through the `compozy__subagent_delegate` native tool; the child settled `completed` with a result. With the daemon stopped and the parent's directory removed, the boot sweep removed the row (`removed_sessions: 1` in `daemon: orphaned session sweep complete`), the child's directory survived untouched, and the subagent result was exported to the audit ledger as `session.subagents.exported` (`sum-f4097c7deae8bc84`) **before** the catalog cascade — the exported content carries the child's verbatim result.
  - Step 3 **Pass.** `GET /api/sessions/ID` answers **200** (not 404) for the retained orphaned row, with `state: "orphaned"`, `lifecycle_state: "orphaned"` on the CLI, and the diagnostic `session_directory_missing` ("Session folder is missing" / "The session record exists but its folder is gone. You can inspect or remove the session."). The UDS read answers 200 as well, `?include_health=true` answers 200 with a derived `detached` health and `eligible_for_wake: false`, and the workspace-scoped route answers 200. Removal is refused while the row's ownership is unresolved, and the row stays listed after the refusal.
  - Step 4 **Pass.** After the ownership is reconciled (the owning instance is archived, which releases the main session), the doctor's reason for the row changes from `instance_main` to `sweep_pending`, and `compozy session remove` **exits 0**, the row disappears from the catalog, and `GET /api/sessions/ID` then answers 404.
  - Step 5 **Pass.** An always-on instance's main session whose directory was removed out from under the daemon stays listed with `state: "orphaned"`; `compozy doctor` reports `runtime.orphaned_sessions` with `reason: "instance_main"` ("Orphaned instance main session retained"). Both `compozy session remove` (exit 65, `session_is_instance_main`) and `DELETE /api/workspaces/WS/sessions/ID` (HTTP 409, `{"error":"session_is_instance_main"}`) refuse the removal while the instance still owns the row. After the instance is rotated (archived), the removal exits 0, the row disappears, the doctor's orphaned probe returns to `ok`, and the removed id answers 404.
  - Step 2 **Fail (product defect, reported not fixed).** The sweep's `budget_unresolved` retention could not be produced by any product path. See "Runtime Errors Observed" and the filed bug.
- **Bugs filed/updated:** `BUG-20260712-budget-unresolved-unreachable`
- **Scenarios settled:** `ET-session-orphaned-catalog-row` → steps 1, 3, 4, 5 pass; step 2 fails; the web detail leg is blocked.
- **Paper cuts:**
  - The doctor reason for a retained row that the sweep could not delete reads `"sweep_pending"` ("The session folder is gone and the row could not be swept yet (sweep_pending). Retry the daemon boot or remove the session explicitly."). A row that is retained because of an **unreadable budget ledger** is reported as "cleanup pending" and points the operator at "Retry the daemon boot", which cannot succeed: the boot sweep fails on the same ledger. The actionable reason is in the refusal text of `compozy session remove`, not in `compozy doctor`. Sharpness: dull-to-sharp (it misroutes the operator's next action on a retained row).
  - `compozy session get` does not exist in this build (the verb set has `status`, `health`, `inspect`, `subagents`; `describe` is absent too); the scenario's runbook lists `compozy session get` as the inspection command. The operator reaches the same detail through `compozy session status` (which reports `lifecycle_state: "orphaned"`) and through the API. Sharpness: dull (documentation drift; `docs/runbooks/orphaned-session.md` names a verb that does not exist).
- **Surprises:**
  - The scenario's step 2 assumes a `budget_unresolved` row is reachable by ordinary operator action. It is not: the predicate behind the reason requires a `token_usage_receipts` row with `ownership_unresolved = 1`, and that flag is written **only at receipt insert time** — there is no UPDATE anywhere in the schema that sets it later. The observer computes it from `GetTokenUsageReceiptSessionOwner`, whose `ownership_unresolved` expression is 1 only when a `spawn`/`recovery` leaf's parent edge is missing from **both** `sessions` and `deleted_session_budget_lineage` **and** the leaf's own profile holds at least one agent instance. The `preserve_deleted_session_budget_lineage` trigger preserves a deleted parent's edge for a same-profile `spawn`/`recovery` child, and the product's create paths cannot produce a cross-profile `spawn`/`recovery` child (the API refuses a parent outside the mutation profile with `api: workspace-scoped resource not found`; `session move-to-profile` produces a `fork` child, and `fork` is root-ish, so the ancestry walk stops there and the owner resolves).
  - `DELETE /api/workspaces/WS/sessions/ID` answers **404** (not 409) when the deletion is refused because the budget ledger is unreadable. The refusal is a `session: budget ledger is not safe to delete` error that does not wrap `store.ErrDailyBudgetRecoveryPending`, so `statusForSessionAvailabilityError` (which maps that sentinel to 503) never fires and the error falls through to the session-not-found mapping. This is **pre-existing** (introduced with the daily-spend guardrails in #1849, in `internal/session/manager_delete.go` `reconcileBudgetSessionBeforeDeletion`), not by PR #2223, so it is filed as a separate observation rather than as a defect of this PR.
- **Suggested next charter:** the web detail leg, once a browser driver is available on the host.

## What Was Fixed

Nothing: this is a QA walk. The one defect it found (step 2) is reported with evidence, not fixed — the PR stays open on that finding.

## Paper Cuts

| Persona | Where (journey/step) | Felt | Sharpness | Outcome |
|---|---|---|---|---|
| Ada | J-15 step 3/5 — `compozy doctor` on a retained row | "The row is gone but the doctor says 'cleanup pending … Retry the daemon boot' — and the boot sweep fails on the very ledger it names." | sharp | deferred (reported in this report) |
| Ada | J-15 inspection — the runbook's `compozy session get` | "The runbook tells me to run a command that does not exist." | dull | deferred (runbook drift, separate from this PR) |

## Runtime Errors Observed

- `session: budget ledger is not safe to delete: observe: refusing deletion until budget receipt is durable: local budget ledger unreadable: open budget recovery ledger "ID": … no such file or directory` — the refusal that keeps a budget-owned orphaned row undeletable. It is the intended guard, not a crash, but it is also the error `compozy doctor` does **not** surface as a reason. Evidence: `qa/evidence/step5d-detail-cli.txt`, `qa/evidence/step4a-remove-attempt-before-reconcile.txt`.
- `DELETE /api/workspaces/WS/sessions/ID` answers HTTP **404** with the body `{"error":"session: budget ledger is not safe to delete: …"}` — a refusal reported as "not found". Pre-existing (#1849), not from PR #2223. Evidence: `qa/evidence/step5d-detail-cli.txt`.
- `api: workspace-scoped resource not found` — every attempt to create a `spawn`/`recovery` session under a parent outside the mutating profile is refused by the create route. This is what makes the step-2 fixture unreachable through the product. Evidence: `qa/evidence/step2f-cross-profile-recovery.txt`, `qa/evidence/step2i-cross-profile-child.txt`.
- `internal/session/orphaned_sweep.go:286:2: rangeValCopy: each iteration copies 512 bytes (consider pointers or indexing)` — the `Go (format, lint)` check failed on the PR's own code (see the delivery gate above). The loop ranges over `[]store.SessionSubagent` by value; the fix is to range by index or over pointers. This walk reported it; the branch closed it with `340e424f0`. Evidence: `qa/evidence/make-verify.log`.

## Human Verifications Needed

- [ ] **Web session detail view (matrix row 6).** Open the Compozy web app against the lab daemon (`COMPOZY_WEB_API_PROXY_TARGET=http://127.0.0.1:37537`), navigate to the session list, open the orphaned row `sess-395833ebc00793c8`, and confirm the detail panel renders the `orphaned` state and the `session_directory_missing` diagnostic ("Session folder is missing") rather than a blank or error panel. The observable that confirms it: the panel shows the orphaned badge/state and the diagnostic entry. **Why it could not be walked here:** this host has no browser driver — `browser-use` and `agent-browser` are both absent from `PATH`, the mise installs carry no browser package, and the lab manifest records `BROWSER_MODE=blocked` with `BROWSER_BLOCKER="Neither browser-use nor agent-browser CLI is available"`. Evidence: `qa/evidence/step7a-browser-blocked.txt`. The API legs behind this view were walked and pass (row 3), so only the rendered panel is unverified.

## Decisions for a Human

### `Go (format, lint)` fails on the PR's own code — `rangeValCopy` at `internal/session/orphaned_sweep.go:286` — **closed by `340e424f0`**
- **What's broken:** the delivery gate was red on the head that carries this report. `vxlint` reported `internal/session/orphaned_sweep.go:286:2: rangeValCopy: each iteration copies 512 bytes (consider pointers or indexing)`; `make go-lint` exited 1. The loop was `for _, row := range rows` over `[]store.SessionSubagent`, whose element type is 512 bytes.
- **Why it is not this run's change:** the line is present, identical, at the previously-green head `c7bea3fc3`, and the docs-only commit under this report changed nothing under `internal/`. The earlier green run was served by a warm `vxlint` cache entry (`files=8698 … cached=8558`); the new run id did not reuse it, so the file was linted fresh (`cached=0`) and the violation surfaced.
- **Why it was not fixed here:** this run is scoped to the QA walk, and the instruction for this pass is to report a product defect with evidence rather than change product code.
- **Options:** 1. range by index (`for i := range rows { row := &rows[i] }`) — the analyzer's own suggestion, no behavior change. 2. range over `[]*store.SessionSubagent` — requires changing the reader's return type. 3. leave it and accept a red gate (not an option: the PR cannot be delivered red).
- **Recommendation:** option 1 — a one-line change in the PR's own file, with no behavior or contract impact.
- **Resolution:** option 1 was applied on the branch as `340e424f0` — *fix: index the subagent rows instead of copying them* — after this report was published. The finding is closed by that commit.

### `budget_unresolved` retention is unreachable through the product (BUG-20260712-budget-unresolved-unreachable)
- **What's broken:** the scenario's step 2 (and the `compozy doctor` reason `budget_unresolved`) describe a state no operator action can produce. The sweep's budget-retention branch, the doctor's `budget_unresolved` reason, and the runbook's instruction to "Reconcile the daily budget ledger before removing it" describe a path with no product entry point.
- **Why it was not fixed here:** the walk was scoped to report product defects, not to change product behavior; the fix would need a product decision about how a budget ownership is reconciled (a command, a reconciliation job, or a documented manual step).
- **Options:**
  1. **Add an operator reconciliation command** (for example `compozy observe reconcile-budget`) that re-resolves a receipt's owner and rewrites `ownership_unresolved`; the sweep's retention then has a documented exit. Trade-off: new public surface, needs its own contract, versioning and QA.
  2. **Re-derive the flag at read time** instead of freezing it at insert time: make `SessionHasUnresolvedTokenOwnership` evaluate the current ancestry rather than the persisted flag, so a row whose ancestry breaks after the receipt was written is retained. Trade-off: changes the meaning of a persisted receipt and the recovery semantics around `agent_instance_daily_budget_uncertain_days`.
  3. **Correct the documentation and the scenario** to describe the state that actually exists: the unreadable-ledger refusal (`session: budget ledger is not safe to delete`) with its `sweep_pending` doctor reason, and drop the `budget_unresolved` row from the runbook table and the scenario step. Trade-off: narrows the promised behavior; the retention branch in the sweep stays uncovered by a real operator path.
- **Recommendation:** option 2 for the retention semantics (the persisted flag is the fragile part — it is computed once and never revisited) **plus** option 3 for the runbook wording, because the doctor's `sweep_pending` message must not point at a boot retry that cannot succeed. Option 1 is the most complete but is the largest change and should not ride along with a QA-gap fix.

### The doctor's retained-row reason misroutes the operator (paper cut)
- **What's broken:** a row retained because its budget ledger is unreadable is reported as `sweep_pending` with the message "Retry the daemon boot or remove the session explicitly", but the boot sweep fails on the same ledger and the removal is refused by the same guard.
- **Why not auto-fixed:** it is a copy/behavior change in `internal/doctor/orphaned_sessions_probe.go` and the sweep's outcome reporting; it needs the same product decision as the bug above about how an unreadable-ledger row is surfaced.
- **Options:** 1. report the refusal reason (for example `budget_ledger_unreadable`) alongside `sweep_pending`. 2. keep `sweep_pending` but change the message to name the actual blocker and the reconciliation action. 3. leave as is and rely on the removal refusal's text.
- **Recommendation:** option 2 — the message is the operator's only routing hint on that row.

## Learnings

- The scenario's step 2 is written as if a `budget_unresolved` row is a routine operator outcome. The predicate behind it (`token_usage_receipts.ownership_unresolved = 1`) is written **only at receipt insert time** and is never recomputed, so the state depends on the ancestry being broken at the moment the receipt is written — not on anything the operator does afterwards. A QA scenario that wants this state must name the write path, not the retention path.
- The `preserve_deleted_session_budget_lineage` trigger's `child.profile_id = OLD.profile_id` condition is the hinge: a deleted parent's edge survives for a same-profile `spawn`/`recovery` child and is lost for a cross-profile one. Because the create routes refuse a parent outside the mutation profile, the cross-profile shape is not creatable.
- `compozy doctor` reports a retained row's reason from the *sweep's* perspective, not from the *refusal's* perspective; a row the sweep failed to delete for a substantive reason is reported as "cleanup pending".

## Final Status

- **Exit gate (strict evidence auditor):** `python3 .agents/skills/eng/eng-real-scenario-qa/scripts/audit-qa-evidence.py --qa-output-path "$QA_OUTPUT_PATH" --final-report "docs/qa/reports/2026-12-12-pr-2223-orphaned-session-catalog-row.md" --strict` → verdict **PASS**, 0 blockers, 0 warnings (`qa/qa-audit-report.json` in the lab artifacts; exit code 0).
- **Delivery gate (CI on the walked head):** PR #2223 at head `c7bea3fc30f680e44740f19fd8b4aab85c470b4c` — every required check passed (Go format/lint, Go build/boundaries, all Go race-test shards, Go integration, Frontend lint/web/site-sdk/shards, Desktop, E2E combined lane, CodeRabbit, Greptile). Evidence: `qa/evidence/make-verify.log`. The repository's own test suite was not run locally (CI validates it).
- **Delivery gate (CI after the docs-only commit `e6e1b2bfb`):** `Go (format, lint)` **failed** with `internal/session/orphaned_sweep.go:286:2: rangeValCopy: each iteration copies 512 bytes (consider pointers or indexing)`. This was **a pre-existing defect in the PR's own Go code**, not in the QA documentation: the same line is present at the previously-green head `c7bea3fc3`, and the docs-only commit changed no file under `internal/` (`git diff --stat c7bea3fc3..HEAD -- internal/` is empty). The earlier green run was served by a warm `vxlint` cache entry for that file, which the new run id did not reuse (`files=8698 … cached=0`, one file linted fresh). The loop was introduced by the PR's first commit `42046cfc3` and ranges over `[]store.SessionSubagent`, a 512-byte value type. Reported, not fixed here; the PR stayed open on it. **Resolution:** the branch now carries `340e424f0` — *fix: index the subagent rows instead of copying them* — which takes the row by address, exactly the remedy this report recommended (option 1 below). On the published head `c9fd20b5b`, `Go (format, lint)` is **success** and no check fails. Evidence: `qa/evidence/make-verify.log`.
- **Issues by user impact:** Blocks-Completion 0 (the `Go (format, lint)` failure this walk surfaced was closed by `340e424f0` after the report was published) · Data-Loss 0 · Trust-Damage 1 (a documented retention path and its operator guidance do not correspond to any reachable product state) · Friction 2 (doctor's `sweep_pending` message misroutes the operator; the runbook names `compozy session get`, a verb that does not exist) · Cosmetic 0
- **Coverage:** J-15 / `ET-session-orphaned-catalog-row` — 4 of 6 matrix rows walked to a terminal verdict (steps 1, 3, 4, 5 → **Pass**), 1 row **Fail** (step 2, `budget_unresolved` unreachable), 1 row **Blocked (needs human verify)** (the rendered web detail; the browser driver is absent on this host). All CLI, HTTP and UDS legs of the scenario were walked against the pushed head `c7bea3fc3` in an isolated lab; the repository's own test suite was not run (CI validates it).
- **Verdict: not ready** — the operator walk passes on every leg the scenario states except step 2, where the retention the scenario asks for cannot be produced by any product path; the PR stays open on that finding. (The `Go (format, lint)` failure this walk surfaced in the PR's own `internal/session/orphaned_sweep.go` was closed on the branch by `340e424f0` after this report was published.) The web detail leg remains blocked on a missing browser driver.
