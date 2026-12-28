# QA Run Report — 2026-12-28 — PR #2223 orphaned catalog row current-head retest

- **Scope:** Retest the user-visible orphaned-session paths touched by PR #2223 on the pushed current head, especially durable subagent-result export retries and side-chat retention/discovery.
- **Cadence tier:** targeted (`cli,api,runtime,web`)
- **Build:** no current-head binary available · **Environment:** isolated QA lab; manifest `/home/carlos/dev/qa-labs/compozy-pr-2223-orphaned-session-final-20261228-051043-140263-lab/qa-artifacts/qa/bootstrap-manifest.json`; HTTP `http://127.0.0.1:60237`
- **Started:** 2026-12-28T05:10:43Z · **Status:** blocked
- **Reused evidence:** Steps 2, 3, and 5 from `2026-12-27-pr-2223-orphaned-session-catalog-row-retest.md`; budget state remains intentionally unreachable through operator actions, and the browser tool is unavailable in this environment.

## Personas

| Persona | Base | Device / Network / Locale | Sessions |
|---|---|---|---|
| Ada | Operator inspecting and removing retained session rows | Desktop operator, isolated local daemon, `en-US` | `ET-session-orphaned-catalog-row` |

## Flows in Scope

- `J-15-operate-session-via-cli-api` — inspect and recover an orphaned session through CLI/API and verify the durable catalog outcome (`../journeys/J-15-operate-session-via-cli-api.md`).

## Session Matrix & Results

| # | Charter | Journey / Scenario | Persona | Tour | Status | Issue | Fix commit |
|---|---|---|---|---|---|---|---|
| 1 | `ET-session-orphaned-catalog-row` | J-15 / step 1 — safe orphaned parent with a completed subagent result is swept without losing the result | Ada | Runtime & lifecycle | Blocked (needs human verify) | No production-parity binary built from current head; local build checks are prohibited by repository policy | |
| 2 | `ET-session-orphaned-catalog-row` | J-15 / step 4 — CLI removal removes both the orphaned folder and catalog row | Ada | Cross-surface parity | Blocked (needs human verify) | No production-parity binary built from current head; local build checks are prohibited by repository policy | |
| 3 | `ET-session-orphaned-catalog-row` | J-15 / step 6 — parent stays discoverable while a side chat is retained | Ada | Runtime & lifecycle | Blocked (needs human verify) | No production-parity binary built from current head; local build checks are prohibited by repository policy | |
| 4 | `ET-session-orphaned-catalog-row` | J-15 / web detail — rendered orphan diagnostics | Ada | Web | Blocked (needs human verify) | Browser driver unavailable: `BROWSER_MODE=blocked` | |

Status legend: `Pending | Pass | Fixed | Skipped | Blocked (needs human verify) | Blocked (human decision)`

## Session Debriefs

No session was walked. The bootstrap allocated an isolated lab but did not provide a binary, and the existing worktree binary predates the current head. Running it would not verify the pushed code. Repository policy prohibits building locally; therefore no CLI/API/runtime command was issued and no product outcome is claimed.

## What Was Fixed

### Export retry retention — deterministic export ID, fresh retention timestamp
- **Symptom:** A successful export followed by a failed/canceled delete made a retry hit a unique-ID conflict; old child-result timestamps could also make a new export immediately eligible for telemetry retention.
- **Root cause:** The event ledger uses a unique insert, while retries reuse a payload-derived ID; the export timestamp had been derived from the older result rows.
- **Fix:** `f564f0b91` uses the deletion-attempt time and treats an already-persisted event as success only after verifying its payload and scope.
- **Regression test:** `internal/session/orphaned_sweep_test.go` — the real telemetry store is exercised through two calls to `exportSubagentResultsBeforeDelete`, followed by parent telemetry purge and an independent event read.
- **Retested:** not walked in this run; the current-head binary precondition is unmet.

## Paper Cuts

| Persona | Where (journey/step) | Felt | Sharpness | Outcome |
|---|---|---|---|---|

## Runtime Errors Observed

Pending.

## Human Verifications Needed

- [ ] With a binary built from `f564f0b918eaa2fab09e530c6d4f141dfa21daf0`, execute rows #1–#3 through the documented CLI/API journey and capture outputs; the current-head binary is not available in this lab.
- [ ] Open an orphaned session in the rendered Web detail and confirm it shows `orphaned` plus `session_directory_missing`; this lab has no `browser-use` or `agent-browser` executable. (row #4)

## Decisions for a Human

None currently.

## Learnings

- The report/manifest contract is targeted to CLI, API, runtime, and Web. Both current-head binary availability and browser tooling are missing, so no in-persona product interaction was attempted.

## Final Status

The walk is blocked before interaction: the lab has no binary for current head `f564f0b9`, and browser tooling is unavailable. Zero sessions passed; three CLI/API/runtime rows and one browser row need human verification. The retry/export invariant has owning-store regression coverage in the code, but that is not a substitute for the requested persona walk. No user-impact findings were observed in this run. PR readiness remains blocked on the current-head walk, current CI, and current review criterion.
