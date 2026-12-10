---
id: ET-retired-product-surfaces-absent
area: ET
title: Keep retired products absent across public surfaces
persona: Ada
journey: J-validate-compozy-hard-cut
expected: Network, Bridges, Sandbox, agent memory, Dream, the Knowledge app, CompozyOS-side session compaction, Remote Gateway, and user-facing Tasks, Coordinator, and Autonomy surfaces have no active command, route, native tool, toolset, config key, hook event, trigger event, settings section, app entry, docs navigation, or example, while sessions, Loops (on `loop_executions`), Goal, Automations (agent/Loop/always-on targets), Remote Computers, ACP, SOUL.md, and HEARTBEAT.md remain usable; a home upgraded from a pre-v0.9.0 release preserves saved config, agents, hooks, `job.task`, and windows cleanly without rewriting files.
entry_points: CLI help and command catalog (`compozy task` hidden stub exit 1); HTTP and UDS route catalogs (`410 task_surface_removed` on `/api/tasks*`); native tool catalog; hooks introspection; settings; Web dock and palette (`/tasks` redirects to `/sessions`); public docs and Marketplace; compozy status -o json; compozy config set; Web /knowledge and /settings/memory
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: docs/qa/evidence/2026-09-27-pkgs-cleanup-real-runtime; /Users/pedronauck/dev/qa-labs/compozy-pkgs-cleanup-hardcut-20260927-223700-515958-lab/qa-artifacts/qa/journey-log.jsonl
last_report: docs/qa/reports/2026-09-27-pkgs-cleanup-real-runtime.md
overlaps: ET-web-catalog-navigation; RT-authored-context-lifecycle; RT-observe-overview-cli; MS-037; RT-computers-webhook-ingress; RT-computers-upgrade; RT-upgrade-memory-removal-home; RT-pressure-context-compaction
---

In an isolated fresh home, inspect the public catalogs and attempt representative retired commands,
routes, tool ids, and settings mutations. Refusal must occur before mutation, with no alias, hidden
activation, or stale navigation entry. Extension manifests with `network_participation` must be
refused in both TOML and JSON with Remote Computers migration guidance. Repeat after
restarting the daemon and reloading the Web.

Upgrade a disposable copy of state containing retired tables, config, and persisted windows. Verify
that migration removes retired projections according to the recorded retirement decision while
preserving unrelated Task, session, Loop, Goal, provider, workspace, and authored-context state.
The memory-removal upgrade leg is owned by `RT-upgrade-memory-removal-home` (see below).

Complete one Loop run and execution inspection (`compozy loop run` + `compozy loop executions`), one
session start/stop, an authored-context cycle, and a webhook ingress inspection using the surviving
public surfaces. Verify `compozy task list` exits 1 with migration guidance, `GET /api/tasks`
returns `410 task_surface_removed`, `compozy__task_*` and toolsets `compozy__tasks`/`compozy__autonomy`
are absent, and `/tasks` redirects to `/sessions`. These are bounded preservation and retirement
canaries; the full v0.9.0 real-home upgrade walk belongs to `RT-upgrade-loop-substrate-retirement`.

Keep generic transport networking, browser Network tooling, ACP/provider bridges, Herdr integration,
and operating-system sandbox terminology distinct from the removed products. A text match alone is
not a product-residue finding. The 2026-09-27 bounded walkthrough verified public retirement and local preservation; the full scenario was deliberately skipped for this cycle as recorded below.

## 2026-09-27 bounded real runtime walk

The two local charters passed through a real isolated daemon, production Web, CLI, HTTP, and UDS.
The full scenario remains skipped in this provider-free cycle; the linked report lists exact observed
steps, retained receipts, and excluded upgrade/provider/runtime legs. This is partial scenario coverage,
not a full-scenario pass.

## PR 681 manifest rejection recheck

The current real CLI rejected both TOML and JSON legacy `network_participation` manifests in
an isolated temporary home, with explicit `[gateway]` rebuild and digest-confirmation guidance.
Receipt: `.cache/pkgs-cleanup/gateway-manifest-cli.json`. Canonical manifest-boundary and exact-digest
registry tests passed with race detection. This adds the manifest-refusal leg only; the broader
scenario exclusions above remain unchanged.

## Memory, Dream, Knowledge, and CompozyOS-side compaction (2026-10-07)

Same canary, same method: an isolated fresh home, representative attempts, refusal before mutation, no alias
or hidden activation, repeated after a daemon restart and a Web reload. The runtime E2E lane
(`make test-e2e-runtime`) owns the CLI, HTTP, and status checks; the Web checks ride the Playwright shell and
settings specs.

Absent surfaces:

- CLI: `compozy memory list` (and any `compozy memory …` verb) exits 1 with `error: unknown command "memory" for "compozy"`;
  `compozy extension init --template memory-backend-ts` fails with `extension: unknown scaffold template "memory-backend-ts"`;
  the command catalog and `compozy help` list no `memory`.
- HTTP and UDS: `GET /api/memory`, `/api/settings/memory`, and `/api/workspaces/{id}/memory/**` return 404, the same
  response as any unknown API path, on both transports; the OpenAPI catalog has no memory operation;
  `component=memory` is an invalid event filter (`invalid event summary component "memory"`); `type=dream` is an
  invalid session type (CLI: `session: list query is invalid: unsupported type "dream"`);
  `PATCH /api/settings/roles` rejects a removed role key with the strict-JSON unknown-field error
  (HTTP 400, `settings validation error: decode roles settings request: unknown_field: dream`);
  `GET /api/roles/dream` returns 404 with `diagnostic.code` `role_unknown`.
- Status: `compozy status -o json | jq 'has("memory")'` → `false` (HTTP and UDS payloads agree); `schema_version`
  is `2026-10-07`; `daemon.schema_streams` lists the single global stream.
- Agent plane: the native tool catalog, toolset list, and hosted MCP surface offer no `compozy__memory_*` tool, no
  `compozy__memory` or `compozy__memory_admin` toolset, and no `compozy_host__memory__*` tool; the builtin
  `dreaming-curator` agent does not exist; a Host API call to `memory/*` from a running extension returns
  JSON-RPC `-32601`.
- Config: `compozy config set memory.enabled true` (any `memory.*`) exits 1 with
  `error: cli: config path "memory.enabled" is not supported by config set` and writes nothing; the retired
  `session.compaction.*` and `roles.dream|checkpoint_summary|memory_extractor|memory_controller` paths get the same
  message with their own path (`config set` has no separate "retired" wording: every path outside its writable
  table, such as `foo.bar`, is refused identically), and `compozy config get roles.dream.enabled` exits 1 with
  `error: cli: config path "roles.dream.enabled" not found`. The native `compozy__config_set` refuses the same paths
  deterministically with a `tool_denied` tool error whose reason code is `config_path_forbidden`. `compozy roles show
  dream` exits 71 (`error: Role operation failed` / `role_unknown: dream`), and `compozy roles list` lists only
  `coordinator` and `auto_title`.
- Automation: creating a trigger with `event = "memory.consolidated"` fails the existing trigger-event validation on
  CLI, HTTP, and the native tool (CLI: `automation validation error: trigger.event "memory.consolidated" has no
  activation producer; supported events are session.created, session.stopped, hook.<hook_name>.completed, webhook,
  and ext.*`); the trigger event catalog does not list it.
- Web: the dock, Go menu, and command palette show no Knowledge; `/knowledge` renders the standard not-found
  route; `/settings/memory` renders not-found (inside a restored Settings window it lands on the overview);
  Settings lists 18 sections with no Memory; Settings → Roles shows two panels (Coordinator, Auto title);
  Home shows 5 system tiles with no Memory tile; the session context meter has no threshold warning.
- Starting in v0.6.1, SOUL memory_policy, `SKILL.md` and extension hook matcher keys,
  extension manifest memory entries and memory.consolidated automation resources fail validation
  without rewriting files, for that one file or package only. Policies no longer filter retired
  atoms. Retired `config.toml` settings and `AGENT.md` hook matcher keys never block a start: they
  are archived or ignored again until v0.7.0 (#1618, owned by `RT-upgrade-memory-removal-home`).
- Prompts and compaction: a new session's first prompt carries no memory startup content and no
  `<workspace-knowledge-snapshot>` block even when `<workspace>/knowledge/` exists; usage at 0.95 of the window
  creates no child session and archives nothing (owned in depth by `RT-pressure-context-compaction`). The surviving
  compaction surfaces are the experimental, agent-owned ones: `compozy session compact`, `POST …/compact`,
  `compozy__session_compact` (risk `mutating`), the `context.pre_compact` / `context.post_compact` hooks, and the
  Web Compact now button in the context rail meter section (owned by `ET-session-compact-now`).

Upgrade leg: run a disposable old home through v0.6.0 to archive config, then remove SOUL,
skill-hook, manifest and automation leftovers. Confirm migrated state and memory files
remain intact, exact retired tool IDs remain inert and retired toolsets fail catalog validation.
Walk it through `RT-upgrade-memory-removal-home`; do not duplicate it here.

Not residue: `daemon.memory_report_interval`, the `runtime.memory` doctor probe and `MS-daemon-memory-reporting`
(process memory), in-memory stores, approval memory (`CH-approval-grant-memory`), and spec-cycle workflow memory
(`cy-workflow-memory`). Markdown memory files and `<workspace>/knowledge/` directories may remain on disk after an
upgrade; nothing in CompozyOS reads them. A text match alone is not a product-residue finding.

QA impact 2026-10-07 (memory removal): the canary now also covers the memory, Dream, Knowledge, and compaction
retirement; stale skipped verdict reset to untested so the next cycle walks the added legs. The 2026-09-27 and
PR 681 receipts above still cover the Network, Bridges, and Sandbox legs.

## Remote Gateway removal (v0.8.0)

Confirm CLI help omits Gateway, Pair, Device, Connect, and `--confirm-gateway-requirement`. During
0.8.0 each invocation exits 2 with the Computers replacement, including before sign-in. The old
`/api/gateway/*` routes return the unknown-route response on HTTP and UDS, and the native tool
catalog no longer exposes `compozy__gateway`. Extension manifests declaring
`connectivity.provider` fail with `extension_kind_removed` and the scaffolds are absent. The
bundled Tailscale extension is no longer enrolled. Open the old `/settings/gateway` URL and check
that it resolves to Computers. See `RT-computers-upgrade` for persisted state and `RT-computers-webhook-ingress`
for delivery.
