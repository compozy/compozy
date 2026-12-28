# QA Run Report — 2026-12-28 — PR #2223 Orphaned session current-head retest

- **Scope:** Walk of `ET-session-orphaned-catalog-row` against the current head of PR #2223 (`spec/orphaned-session`), including the new side-chat retention, durable subagent export, removal after ownership is reconciled, instance-main retention/rotation, and the previously blocked rendered web detail leg.
- **Cadence tier:** targeted (lab-allocated profile; required surfaces `cli,api,runtime,web`)
- **Build:** `eb5fbcd02` (`./bin/compozy`, `vcs.revision=eb5fbcd02…`) · **Environment:** isolated lab — `COMPOZY_HOME=/home/carlos/.cache/tmp/compozyqa-e551f127e702/runtime`, HTTP `http://127.0.0.1:55769`, UDS `/home/carlos/.cache/tmp/compozyqa-e551f127e702/runtime/compozyd.sock`, web dev server `http://127.0.0.1:3000`
- **Started:** 2026-12-28T12:48:11Z · **Status:** closed
- **Lab artifacts:** `/home/carlos/dev/qa-labs/compozy-pr-2223-orphaned-session-current-head-20261228-124811-326593-lab/qa-artifacts/qa/`
- **Prior art:** `docs/qa/reports/2026-12-12-pr-2223-orphaned-session-catalog-row.md`; `docs/qa/reports/2026-12-27-pr-2223-orphaned-session-catalog-row-retest.md`
- **Final verdict: PASS** — the orphaned-session paths and the rendered web diagnostics hold on the shipped head. One open bug remains out of reach of operator action (`BUG-20260712-budget-unresolved-unreachable`); one observation about side-chat stop state is recorded as a paper cut.

## Personas

| Persona | Base | Device / Network / Locale | Sessions |
|---|---|---|---|
| Ada | An operator who removes residual session rows and inspects what the daemon kept | Desktop operator, isolated lab daemon over HTTP + UDS, browser `agent-browser`, `pt-BR` rendered UI (`en-US` lab locale), `en-US` CLI/API | J-15 |

## Flows in Scope

- `J-15-operate-session-via-cli-api` — operate a session via CLI / API, with CLI ↔ HTTP ↔ UDS parity (`../journeys/J-15-operate-session-via-cli-api.md`)

## Session Matrix & Results

| # | Charter | Journey / Scenario | Persona | Tour | Status | Issue | Fix commit |
|---|---|---|---|---|---|---|---|
| 1 | ET-session-orphaned-catalog-row | J-15 / step 1 — safe orphaned row: the boot sweep removes it, preserves the child directory, and exports the subagent result | Ada | Runtime & lifecycle | Pass | | |
| 2 | ET-session-orphaned-catalog-row | J-15 / step 2 — row with an unresolved token receipt: the sweep retains it and `compozy doctor` reports `budget_unresolved` | Ada | Runtime & lifecycle | Skipped | `BUG-20260712-budget-unresolved-unreachable` | |
| 3 | ET-session-orphaned-catalog-row | J-15 / step 3 — retained row detail: `state: orphaned`, diagnostic `session_directory_missing`, HTTP 200 (not 404) | Ada | Cross-surface parity | Pass | | |
| 4 | ET-session-orphaned-catalog-row | J-15 / step 4 — after ownership is reconciled, `compozy session remove ID` exits 0 and the row disappears | Ada | Cross-surface parity | Pass | | |
| 5 | ET-session-orphaned-catalog-row | J-15 / step 5 — instance main row stays listed, the doctor reports `instance_main`, remove is refused until the instance is archived | Ada | Runtime & lifecycle | Pass | | |
| 6 | ET-session-orphaned-catalog-row | J-15 / side-chat retention — a missing parent with a healthy side chat is retained, `compozy doctor` reports `side_chats`, the side chat stays reachable through the side-list routes | Ada | Runtime & lifecycle | Pass | | |
| 7 | ET-session-orphaned-catalog-row | J-15 / web detail view — the rendered browser detail shows the missing-folder diagnostic in the selected locale | Ada | Web | Pass | | |

Status legend: `Pending | Pass | Fixed | Skipped | Blocked (needs human verify) | Blocked (human decision)`

## Session Debriefs

### ET-session-orphaned-catalog-row — Ada

- **Ran:** 2026-12-28T12:48:11Z → 2026-12-28T13:12:00Z (box respected: yes)
- **Findings:**
  - Step 1 **Pass.** A real codex-backed parent session (`sess-0a906f7c07bfc28a`) delegated a subagent through the `compozy__subagent_delegate` native tool on this head (`subagent_id: sub-7042132c59c47c86`, child `sess-64ef611ffdddd05a`, result `CHILD-RESULT-22`). With the daemon stopped and the parent directory removed, the boot sweep removed the row (`removed_sessions: 1`), the child directory survived (the daemon reconciled its metadata and events when reopening it), and the audit ledger received the global `session.subagents.exported` event before the cascade: event `sum_subagents_export_b3eb38327acd3e11805b909d339352dd4ecb62d1146406c432c346cc09f7fb0d`, seq 96, content `{"session_id":"sess-0a906f7c07bfc28a","subagents":[{"id":"sub-7042132c59c47c86","child_session_id":"sess-64ef611ffdddd05a","status":"completed","result":"CHILD-RESULT-22"}]}`. Evidence: `qa/step1-parent-turn.json`, `qa/step1-subagents-before.json`, `qa/step1-daemon-stop.json`, `qa/step1-daemon-start.json`, `qa/step1-sessions-after.json`, `qa/step1-export-event.json`, `qa/step1-child-hashes-before.txt`.
  - Step 2 **Skipped.** Still unreachable through ordinary operator action, as recorded by `BUG-20260712-budget-unresolved-unreachable`. This retest did not prepare a raw database state for it.
  - Step 3 **Pass.** An orphaned parent with a live side chat (`sess-297258eb29d011e3`) answers **200** on `GET /api/sessions/{id}` with state `orphaned`, badge `stopped`, and the `session_directory_missing` diagnostic, and remains listed in `compozy session list`. The CLI reports `state: "orphaned"`. Evidence: `qa/step6b-sessions-after.json`, `qa/step6b-doctor.json`, `qa/step6b-http-side-list.json`; earlier retained-parent detail payload in `qa/step6-http-detail.json`.
  - Step 4 **Pass.** After the side chat (`sess-ebac13de506bf231`) was deleted, the parent row's ownership was resolved: `compozy session remove sess-297258eb29d011e3 --yes` exited **0**, the row left the catalog, and `GET /api/sessions/sess-297258eb29d011e3` answered **404**. Evidence: `qa/step4-side-delete.json`, `qa/step4-parent-remove.json`, `qa/step4-http-after.json`, `qa/step4-sessions-after.json`.
  - Step 5 **Pass.** A fresh always-on instance (`ainst-b8a9f2711a545831`, main session `sess-2348cc3f3e28e1df`) whose directory was removed stayed listed as `orphaned`; the boot sweep logged `retained_instance_main_sessions: 1`; `compozy doctor` reported `reason: "instance_main"` with the title "Orphaned instance main session retained". Both `compozy session remove` (exit **65**, `session_is_instance_main`) and `DELETE /api/workspaces/ws_df4009def6c7617d/sessions/sess-2348cc3f3e28e1df` (HTTP **409**, `session_is_instance_main`) refused removal. After `compozy agent instance archive ainst-b8a9f2711a545831 --workspace qa-workspace` exited 0, the doctor changed to `reason: "sweep_pending"`, `compozy session remove` exited **0**, the row disappeared, and the HTTP detail answered **404**. Evidence: `qa/step5-agent-create.json`, `qa/step5-instance-create.json`, `qa/step5-doctor-retained.json`, `qa/step5-remove-refused.json`, `qa/step5-http-delete-refused.json`, `qa/step5-instance-archive.json`, `qa/step5-doctor-after-archive.json`, `qa/step5-remove-after-archive.json`, `qa/step5-http-after-remove.json`, `qa/step5-sessions-after-remove.json`.
  - Step 6 **Pass.** With a missing parent directory and a healthy completed side chat (`sess-ebac13de506bf231`, name `qa-healthy-side2`), the boot sweep kept the parent catalog row (`removed_sessions: 0`), `compozy doctor` reported `runtime.orphaned_sessions:sess-297258eb29d011e3` with title "Orphaned parent retained for side chats" and `reason: "side_chats"`, and the side chat remained reachable through both `compozy session side list sess-297258eb29d011e3` and `GET /api/workspaces/ws_df4009def6c7617d/sessions/sess-297258eb29d011e3/sides` (HTTP **200**). Evidence: `qa/step6b-parent-turn.json`, `qa/step6b-side-open.json`, `qa/step6b-side-list-before.json`, `qa/step6b-daemon-stop.json`, `qa/step6b-daemon-start.json`, `qa/step6b-sessions-after.json`, `qa/step6b-doctor.json`, `qa/step6b-side-list-after.json`, `qa/step6b-http-side-list.json`.
  - Web detail **Pass.** Against the Vite dev server proxying the lab daemon, opening `/session/sess-297258eb29d011e3` redirected to `/agents/general/sessions/sess-297258eb29d011e3?workspace=ws_df4009def6c7617d` and rendered the session window with the live diagnostics notice "A pasta da sessão não existe" and the localized explanation "O registro da sessão existe, mas a pasta dela sumiu. Você pode inspecionar ou remover a sessão." (PT-BR selected locale; the session status label is "Parada" because `orphaned` is a lifecycle state, not a badge token). Evidence: `qa/step6-web-session-detail.txt`, `qa/screenshots/step6-web-session-detail.png`, `qa/step6b-sessions-after.json`.
- **Bugs filed/updated:** none new; `BUG-20260712-budget-unresolved-unreachable` remains open and unchanged.
- **Scenarios settled:** `ET-session-orphaned-catalog-row` → steps 1, 3, 4, 5, 6 and the rendered web detail leg are settled on this head; step 2 remains unreachable by operator action under the open bug.
- **Paper cuts:**
  - A side chat that completed cleanly before a daemon stop (`has_failure: false`) comes back after the restart as `stopped` with `has_failure: true`; its transcript records `session.stop_escalated` / "Session interrupted by operator." The parent stays retained and the side chat stays discoverable, so retention works, but the side-list pays a failure badge for an operator-requested stop. Sharpness: dull-to-sharp (the failure flag misrepresents a healthy side chat).
  - The orphaned detail payload still carries `worktree_binding.unavailable_reason: "session: session not found: …"` beside a successful 200 detail read. Sharpness: dull (a derived read of a row whose directory is gone).
- **Surprises:**
  - The global `session.subagents.exported` event is written with an empty `session_id` on the ledger row and carries the parent/child ids inside `content_json`; the export still reached the global audit ledger before the cascade as intended.
  - The rendered web detail loads the diagnostics notice immediately even though the transcript pane shows its expected "Não foi possível carregar esta conversa" recovery alert for the missing directory.

## What Was Fixed

No new product fix was required in this walk. The previous retest's `BUG-20261227-orphaned-instance-main-unarchivable` fix is present on this head and was re-walked in step 5; the head also carries the durable side-chat retention and report retry fixes verified above.

## Paper Cuts

| Persona | Where (journey/step) | Felt | Sharpness | Outcome |
|---|---|---|---|---|
| Ada | J-15 step 6 — side chat after daemon stop | "The side chat was healthy before the restart, now the side list marks it failed even though the parent was retained correctly." | dull-to-sharp | watching |
| Ada | J-15 step 3 — the orphaned detail payload | "The detail says the folder is gone and shows me `session not found` in the same answer." | dull | watching |

## Runtime Errors Observed

- None blocking. The side chat's `session.stop_escalated` marker is the recorded escalation during daemon shutdown described under Paper Cuts.

## Human Verifications Needed

- None for this scenario on this head. The web detail leg that was blocked on 2026-12-27 was walked with `agent-browser` in this run.

## Decisions for a Human

None.

## Learnings

- The browser driver gap was environmental: installing `agent-browser` unlocked the web leg, and the rendered diagnostics notice reads in the selected UI locale.
- A missing session directory makes the transcript pane show its recovery alert by design; the operator-facing diagnostic notice is what communicates the missing folder, so the scenario should keep treating the notice as the web acceptance surface.

## Limitations

- The export retry/idempotency path (saved export outside the first page and redaction-changing results) was not forced in the lab because the sweep exposes no operator failure-injection point; it remains covered by the branch's Go tests and CI shards on this head.
- Step 2 stays a database-prepared state under `BUG-20260712-budget-unresolved-unreachable`.

## Final Status

- **QA outcome:** PASS on the walked scenario paths for head `eb5fbcd02`.
- **Coverage:** CLI, HTTP API, UDS/runtime, and rendered web detail against the same isolated lab daemon and built branch binary.
- **Final verification evidence:** `qa/evidence/ci-verification.md` (commit check-runs `65 total`, `0 failures`, `0 pending`; unskipped required checks green on `eb5fbcd02`).
- **Lab teardown:** `qa/teardown.json` reports `"clean": true` with no survivors.
- **Ready for merge on this scenario:** yes; merge/close is a human decision.
