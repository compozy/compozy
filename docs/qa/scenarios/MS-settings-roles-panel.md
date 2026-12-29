---
id: MS-settings-roles-panel
area: MS
title: Configure background roles in Settings
persona: Dora
journey: J-route-background-work
expected: Settings → Roles renders the three roles (`Auto title`, `Action review`, `Background work`) with truthful builtin, inherit, off, provenance, fallback, and diagnostic states; a valid edit applies Live, survives reload, and never exposes reserved builtins in the Agents fleet.
entry_points: Web /settings/roles; GET/PATCH /api/settings/roles; GET /api/roles
qa_status: untested
bug_ids: BUG-20260724-inherited-role-provider-resolution
fix_status: fixed
retest_status: pass
fix_commits: a9a8fcad63f4354505e4c9a0701a6d0f559cc991
evidence: /Users/pedronauck/dev/qa-labs/compozy-agent-roles-devtool-oss-launch-20260724-094737-758561-lab/qa-artifacts/qa/screenshots/settings-roles-loaded.png; /Users/pedronauck/dev/qa-labs/compozy-agent-roles-devtool-oss-launch-20260724-094737-758561-lab/qa-artifacts/qa/screenshots/settings-roles-ghost-diagnostic.png; /Users/pedronauck/dev/qa-labs/compozy-agent-roles-devtool-oss-launch-20260724-094737-758561-lab/qa-artifacts/qa/screenshots/settings-roles-compact.png; /Users/pedronauck/dev/qa-labs/compozy-agent-roles-devtool-oss-launch-20260724-094737-758561-lab/qa-artifacts/qa/ui-settings-roles-after-save.json; /Users/pedronauck/dev/qa-labs/compozy-agent-roles-devtool-oss-launch-20260724-094737-758561-lab/qa-artifacts/qa/inherit-provider-fix-parent-after-title.json;/Users/pedronauck/dev/qa-labs/compozy-ms-wave2-current-20260730-061842-796290-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-07-28-untested-full.md
overlaps: MS-background-role-routing; MS-inspect-background-role-routing; RT-reserved-builtin-agent-names
---

QA impact 2026-07-23: the Roles settings surface is new. Planning flag only; the next QA cycle owns
desktop and compact viewport behavior, accessibility, validation recovery, Live save/reload, and
truthful catalog separation.

Planning 2026-07-24 (Task 05): persona reconciled Bruno → Dora (Settings pages are Dora's secondary
surface; the panel is runtime administration). Session charter: CH-settings-roles-live-truth.

QA 2026-07-24: the real panel rendered six roles in product order with truthful states/provenance, applied and reloaded a model plus fallback live, discarded a dirty draft on navigation, retained/focused invalid fallback input, cleared a repaired ghost diagnostic, hid builtins from the fleet, and survived a 900x700 viewport without horizontal overflow. The saved model-only inherited route initially exposed BUG-20260724-inherited-role-provider-resolution; its rebuilt-daemon retest generated the title on the primary route with no fallback.

QA impact 2026-07-24 (final review remediation): incomplete role rosters now fail closed and invalid
numeric fields receive focus when they block save. The next QA cycle owns these corrected error and
recovery states.

QA impact 2026-07-25 (Roles panel redesign): the panel is now a collapsed accordion — one disclosure
row per role carrying name, resolution line, projected route chip, BUILTIN/INHERIT pill and the
enabled switch (the OFF pill is gone; the switch carries that state). Provider, model and reasoning
effort are one `RuntimeSelector` with a Clear override action instead of three free-text/select
fields, the agent is picked through `AgentCommandSelect` with a "Role default" entry, and a row
force-opens on a daemon diagnostic or a save-blocking validation error. Fallback routes are one
selector per entry with a single "Choose a provider and model." error. The next QA cycle owns
expand/collapse behavior, keyboard reach across rows, runtime-selector commit inside the settings
scroll container, out-of-catalog agent display, and Live save/reload through the new controls.

QA impact 2026-07-25 (deep-review remediation): role validation now reports invalid fields against
the owning role consistently. Flag only; the next QA cycle owns save-blocking focus and recovery.

QA impact 2026-09-28 (normie pass): the BUILTIN/INHERIT pills are gone from the collapsed row; the resolution line carries that state ("Built in · <agent>", "Uses your default agent."). The routing field is labelled "Model" and an unresolved route reads "Decided when the role runs.". Flag only; the next QA cycle owns the re-walk.

QA impact 2026-10-07 (memory removal): the roster is now `coordinator` and `auto_title` only — the Dream, Checkpoint summary, Memory extractor, and Memory controller rows are gone, and no role carries a timeout input (the auto-title deadline is a 60s constant). `PATCH /api/settings/roles` rejects the removed role keys with the strict-JSON unknown-field error. Stale verdict reset to untested; historical evidence preserved; no QA session ran. The next QA cycle owns the two-panel render, Live save/reload, and the strict rejection of a removed role key.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): The `Coordinator` role row was removed from Settings → Roles, leaving `Auto title` as the sole active background role; `PATCH /api/settings/roles` rejects retired role keys while saved `[roles.coordinator]` blocks in `config.toml` stay tolerated and ignored without file rewrite. Status stays `untested`.

### Narrow role routing

At 320px and desktop width, check a role with an explicit model route and a warning. Read the entire route while collapsed and reach the independent switch. Open the role, use the Model help button via keyboard and touch, then inspect the fallback error and reach Clear override and the model picker. Under reduced motion the disclosure changes state without rotation animation.

### Always-on agents

1. Open **Settings → Roles**. Compare **Action review** and **Background work** with the effective models from `GET /api/roles`.
2. Choose a model for **Action review**. Save and reload. Check that **Background work** kept its model.
3. Choose **Automatic** and save. Check the current model and any diagnostics.
4. Open **Settings → Automation**. Change the shared monthly limits, the held action timeout, delivery checks and routine suggestions.
5. Save the group. Restart the daemon if requested. Compare the values with `GET /api/settings/always-on`.
6. Open **Settings → Terminal**. Check that the built-in commands have no edit controls.
7. Add `make -n file*`. Check that the field rejects the pattern and prevents saving.
8. Replace it with `make -n *`. Save and reload. Check the value in `config.toml`.
