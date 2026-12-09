---
id: MS-background-role-routing
area: MS
title: Route background work by global and workspace role
persona: Dora
journey: J-route-background-work
expected: New `auto_title` background work resolves the most-specific configured identity and model across user, personal-profile, workspace, and workspace-profile layers without changing role policy or leaking across workspaces; each shadowed read exposes its winning source, and saved `[roles.coordinator]` blocks load ignored without rewriting `config.toml`.
entry_points: config.toml; active `--profile <name>` config context; compozy config set roles.<role>.<key> <value>; compozy config set roles '<table-json>'; compozy config set --scope profile roles '<table-json>'; compozy config set --scope workspace --workspace <root> roles '<table-json>'; workspace named-profile config layer; compozy__config_list|get|set|unset over exact roles.* leaves or the structured roles table (compozy__config_path proves the selected scope target only); docs runtime/core/configuration/config-toml [roles]
qa_status: untested
bug_ids: BUG-20260724-coordinator-config-list-path;BUG-20260724-inherited-role-provider-resolution
fix_status: fixed
retest_status: pass
fix_commits: 69b2099f3cada66395ced4c8ae862b21b5ebc996;a9a8fcad63f4354505e4c9a0701a6d0f559cc991
evidence: /Users/pedronauck/dev/qa-labs/compozy-agent-roles-devtool-oss-launch-20260724-094737-758561-lab/qa-artifacts/qa/config-list-coordinator-after-fix.json; /Users/pedronauck/dev/qa-labs/compozy-agent-roles-devtool-oss-launch-20260724-094737-758561-lab/qa-artifacts/qa/config-get-coordinator-enabled-after-fix.json; /Users/pedronauck/dev/qa-labs/compozy-agent-roles-devtool-oss-launch-20260724-094737-758561-lab/qa-artifacts/qa/native-tools-session-2-history.json; /Users/pedronauck/dev/qa-labs/compozy-agent-roles-devtool-oss-launch-20260724-094737-758561-lab/qa-artifacts/qa/inherit-provider-fix-auto-title-child.json;/Users/pedronauck/dev/qa-labs/compozy-ms-wave2-current-20260730-061842-796290-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: RT-033; RT-session-auto-title
---

QA impact 2026-08-22: role routing now participates in personal and repository named-profile config
layers. Reset for the Task 13 precedence and provenance walk.

Walk: write distinct role values at the user, personal-profile, workspace, and matching
workspace-profile layers. Read the effective role through CLI, HTTP, UDS, Web, and native config
surfaces; verify the most-specific value wins, each shadowed value names its source, and switching
profiles or workspaces cannot reuse another layer's identity.

QA impact 2026-07-23: the six daemon-owned background roles moved to the live `[roles]` routing model with global defaults, workspace overlays, builtin identities, and strict rejection of the deleted role-bearing keys. Planning update only; the next QA cycle owns the real-user walk.

Planning 2026-07-24 (Task 05): persona reconciled Bruno → Dora — role routing is runtime administration (config keys, daemon ownership), which is Dora's definition. Entry points widened to the full write plane: workspace-scoped `compozy config set`, the native `compozy__config_list|get|set|unset` tools over exact `roles.*` leaves (removed paths must reject deterministically; `compozy__config_path` only proves the selected global/workspace config file target and scope), and the docs config reference as the entry origin real users start from. Session charter: CH-background-role-routing-scopes.

QA 2026-07-24: global/workspace overlays, strict removed-key rejection, bounded validation, native config lifecycle, ghost diagnostics, hidden builtin sessions, and live invocation all passed. Two contained defects were fixed and retested: the flattened coordinator config path and model-only inherited-provider resolution.

QA impact 2026-07-24 (final review remediation): CLI and native config mutation now accept the
complete structured `[roles]` table at global and workspace scope, including fallback chains. The
next QA cycle owns this broader agent-manageable write path.

QA impact 2026-07-25 (Roles panel redesign): routing is still configured through
`PATCH /api/settings/roles`, but the Web path now writes provider, model and reasoning effort
together from one `RuntimeSelector` (a model pick pins both provider and model) with a Clear
override action for inherit. Split provider-only / model-only overrides remain expressible through
`config.toml`, the CLI, and the API. The next QA cycle owns Web-versus-CLI parity for those partial
routes.

QA impact 2026-07-25 (deep-review remediation): disabled roles now return a disabled routing
decision before catalog or provider resolution, structured JSON config writes preserve integer
values, and direct ACP roles accept an empty model. Flag only; the next QA cycle owns live
global/workspace and CLI/native-tool parity retesting.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

QA impact 2026-10-07 (memory removal): the routable roles are now `coordinator` and `auto_title` only. `[roles.dream]`, `[roles.checkpoint_summary]`, `[roles.memory_extractor]`, and `[roles.memory_controller]` tables found in any config layer (global, profile, workspace) are archived on load into a commented block and never route work; `compozy config set roles.dream.*` is refused as an unknown path. The 2026-10-05 skip was specific to that cycle; the scenario is reset to untested so the next cycle re-walks the two-role precedence and provenance matrix.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): `coordinator` was retired from active role routing (`auto_title` is the sole active role); saved `[roles.coordinator]` sections remain recognized and ignored without rewriting `config.toml`. Status stays `untested`.
