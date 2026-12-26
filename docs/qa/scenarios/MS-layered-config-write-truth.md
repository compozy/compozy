---
id: MS-layered-config-write-truth
area: MS
title: Write layered configuration with truthful winning-source feedback
persona: Dora
journey: J-layer-profile-resources
expected: User, personal-profile, and workspace writes reach only their selected files; effective reads follow user → profile → workspace → workspace-profile precedence; a lower-layer save names the winning layer instead of claiming it applied; and machine-only profile writes fail without residue.
entry_points: compozy config path|get|set|unset --scope user|profile|workspace -o json; Settings Persona, Hooks, and Command palette; GET/PATCH /api/settings; compozy__config_get|set|unset
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: MS-background-role-routing; MS-worktree-config-bootstrap
---

Flagged by Profiles task 08. Task 13 owns the isolated real-user walk and verdict.

Walk the default and one non-default profile across two workspaces. Prove the context-owned default
write target, every explicit scope, all four read layers, `ok_overridden` with `winning_layer`, and
fresh read parity across CLI, HTTP, UDS, Web, and the native config tools. Attempt every machine-only
root plus `window_manager.global_shortcuts` in a profile file and through `--scope profile`; require
`profile_config_key_denied`, allowed-prefix guidance, and no file or apply-record residue.

Expected evidence: before/after file hashes, structured mutation and effective-read payloads, Settings
provenance captures, apply-record rows, and denial transcripts.

2026-08-23 reconciliation (Profiles task 12): kept as the owner of the layered config write
contract; no reset needed (already `untested` and minted for this behavior). Two cross-links for
the walk: `[cmd_palette]` keys participate in these layers and their palette-side effects are owned
by `ET-agent-palette-config-parity`, and the retired `--scope global` value must be rejected rather
than accepted anywhere — `user` is its replacement.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

QA impact 2026-10-09 (Subagents tools slice): `[subagents] result_max_chars` defaults to 60000,
accepts 1000–1000000, and supports workspace overrides. `TestSubagentsConfig` verifies real file
loading and workspace isolation; an isolated CLI run verified the default, user override, and
999 rejection. The integrated finalize-time reload walk remains owned by the spec QA slice.

QA impact 2026-11-13 (#1659): project-scope window-manager writes no longer pin the whole
`[window_manager]` section. Scalars and gaps equal to the inherited value are removed from the
project file; `global_shortcuts` and `cmd_palette.aliases` are written only when the request changes
them. The keymap stays a whole-map override. Not walked yet.

QA impact 2026-11-15 (#1687): `[client] request_timeout` is machine-only, defaults to 30s,
and rejects values outside 5s–30m. `COMPOZY_CLIENT_TIMEOUT` wins before config validation.
User-scope writes apply to subsequent unary CLI requests without a daemon restart; streams remain
untimed. Profile/workspace overrides are denied. A combined timeout/log change must retain the log
restart requirement. Existing config reload/profile and CLI timeout suites own automated coverage,
including the default loader's typed rejection. Local verification and the scenario walk are
prohibited by release mode; main CI owns execution and the live scenario remains unverified.

QA impact 2026-12-24: a text editor can put a UTF-8 byte order mark at the start of a file. Save the user
`config.toml`, a project `.compozy/config.toml`, a `.mcp.json` and a `.env` with the mark. The daemon must
load each file. Change one key with `compozy config set` and add one MCP server. Both writes must succeed,
and the comments and the other keys must stay in the file.

QA impact 2026-12-24: a config change says truthfully if it is active.

1. Run `compozy config set http.port <free port> --scope user -o json`. Verify `applied: false`,
   `lifecycle: "restart-required"` and `next_action: "restart-daemon"`.
2. Do not restart. Save a live key, for example `attention.sound`, with the CLI and then in Settings.
   Verify that the key applies at once.
3. Verify that `compozy status --json` still has `config.restart_required: true` and that
   `compozy config reload -o json` still reports the pending restart. Restart and verify that it clears.
4. Edit `worktrees.setup_command` and `browser.idle_tab_timeout` in the file. Run `compozy config reload`.
   Verify that both values are active without a restart.
5. With `compozy__config_set` and `compozy__config_unset`, change `cases.retention` and
   `agents.heartbeat.max_interval`. Verify that both succeed.
6. Write a retired key, for example `task.orchestration.max_active_runs_per_workspace`, in the user file. Verify that
   `compozy__config_unset` removes it and that `compozy__config_set` refuses it.

For a socket-only host, set `http.enabled` to `false` in the user config and restart the daemon.
Verify that CLI status reports port zero. Confirm that the local TCP listener is absent.
Save an unrelated General setting with a client that omits `enabled`. Restart and verify that TCP stays off.
Set `http.enabled` to `true` and restart. Verify the configured HTTP port and the private socket.

Add a project hook, an agent hook, a skill hook, a test provider command and a more permissive mode.
Confirm that the user settings remain active and that the project hooks do not run.
Add an operator approval for each reviewed file. Reload and confirm that `project_approvals` requires a restart.
Restart the daemon. Verify the effective settings and hook catalog.
Edit one file. Restart and verify that only the unchanged approvals remain effective.
Repeat with a project profile and a second copy of the project. Verify that approvals stay local to the reviewed path.
Open the same root through a symbolic link. Verify that the original approval still applies.
Approve a skill from a configured directory outside `.compozy`. Change the file and verify that the hook stops.
Set a stricter agent permission in the project. Verify that the agent keeps any stricter level in its own file.
Declare a fallback command and a test environment reference in the project agent and role settings.
Check that the effective routes retain their models and omit both launch settings until file approval.
Edit the approved file. Verify that the daemon omits the launch settings again.
