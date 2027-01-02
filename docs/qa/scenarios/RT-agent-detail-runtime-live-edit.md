---
id: RT-agent-detail-runtime-live-edit
area: RT
title: Agent detail live runtime selector mutation
persona: Bruno
journey: J-31
expected: The agent detail Overview Runtime card and settings runtime selectors render workspace-scoped effective provider·model·reasoning with inherited provenance while authored fields stay blank; an explicit selection submits a version-aware agent override, “Use project defaults” clears every authored runtime axis, and conflicts keep server truth recoverable.
entry_points: web /agents/$name?tab=overview; PUT /api/agents/:name
qa_status: blocked-verify
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/agent-after-runtime.txt; docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/agent-after-instructions.txt; /Users/pedronauck/dev/qa-labs/compozy-qa-rt-current-source-20260730-20260730-061631-252740-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-09-29-session-continue-fork-r1-rewalk.md
overlaps: RT-076; RT-078
---

Added by agent-details remediation 2026-07-12 for the new live runtime control on the detail header.

QA impact 2026-07-22: inherited project defaults are now visible in detail and settings before any agent override is authored. Status remains untested.

QA impact 2026-07-22: the live runtime selector moved from the agent-detail topbar into the Overview Runtime card as the Model category above Command. Status remains untested; next QA cycle owns live retesting.

QA impact 2026-07-22: extension-provided agents now persist live runtime selections through their effective authored definition, refresh the catalog immediately, and retain the selection after daemon restart. The bundled spec-cycle agents also appear under the Compozy category. Status remains untested.

QA impact 2026-09-28 (session-continue-fork review round 1, W3): Web settings saves and live runtime edits are full replacements, and they now carry the agent's authored `fallback_chain` (read-only `command_fingerprint` dropped) instead of erasing it. Regressions: `agent-detail-settings-search.test.ts` "Should carry the authored fallback chain through an unrelated settings edit" and `agent-runtime-control.test.tsx` "Should keep the authored fallback chain when the runtime changes". Real round trip against an isolated daemon built from the working tree: `agent create --fallback-route …` (two routes, one with `command=SEAT=2 codex --acp`), web draft code reads `GET /api/agents/rt-agent` and `PUT`s a prompt edit, and both the read and `AGENT.md` keep both routes with every field. Status remains untested for the browser walk.

QA re-walk 2026-09-29 (session-continue-fork review round 1, fallback-chain leg only) — PASS. Lab `…-r1-rewalk-…`, agent `route-agent` with two authored routes (the second `QA_SEAT=2 …`). (1) Overview Runtime select → Composer 2.5 (cursor): the `PUT` body carries both routes (no `command_fingerprint`). `GET /api/agents/route-agent` then shows provider cursor, model composer-2.5, two routes with fingerprints `sha256:1569c25b…`/`sha256:220ff472…`, and `AGENT.md` keeps both routes. (2) Settings → Instructions prompt edit ("Keep answers short.") → Save: both routes remain in the read and in `AGENT.md`. The rest of this scenario (inherited provenance, "Use project defaults", conflicts) was not walked and keeps its status. Observation: a provider switch keeps the agent's `command` override (the acpmock command stays under provider cursor); this is pre-existing and not filed. Evidence: `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/agent-after-runtime.txt`, `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/agent-after-instructions.txt`.

QA impact 2026-11-01 (B1 identity contract): create an agent with display name, description, always_on kind,
and appearance, then perform a runtime-only PUT omitting all four identity fields. GET and the authored file
must retain them. Repeat with a future appearance version and unknown nested fields. A kind change must return
409 agent_kind_immutable without writing; duplication with on_demand must succeed. Catalog label search and
`group=agent` must retain distinct digests and page without losing grouped definitions. Focused Go suites own
parser/file round trips and handler preservation; the enclosing integration QA owns the browser re-walk.

QA impact 2026-11-01 (B2 instance lifecycle): deleting an agent with a starting, active, or paused instance
must return 409 with code `agent_has_instances` and preserve its authored definition. After archiving all
instances, deletion succeeds. Repeat with the blocking instance beyond the first 100 list rows. Wrapped
instance errors must retain canonical machine codes. Focused handler tests exercise real SQLite and authored
files; a browser deletion re-walk remains pending in the enclosing integration QA.

QA impact 2026-11-17 (#1794, daemon CPU hot paths):
Daemon policy reads may retain an authored agent snapshot for at most one second. Explicit mutation invalidation remains immediate and `skills.poll_interval` retains its configured cadence. The targeted walk confirms an independent agent detail read after a hosted `deny_tools` withdrawal; it does not cover the runtime-selector browser flow.
See [targeted runtime evidence](../reports/2026-11-17-daemon-cpu-hot-paths.md).

QA impact 2027-01-01 (always-on parity, reserve models): **Setup** has a **Reserve models** list under **Model**. Add, reorder
and remove a route. After each change, compare `AGENT.md` and `GET /api/agents/{name}`: each other field and each route
`command` and `session_env` must stay. Change the model and the list within one second and confirm both values. Edit the file
outside the app during a save and confirm the conflict text with server truth. An extension agent and a list from
`config.toml` must show the routes and the reason without controls. Status remains untested for this walk.
