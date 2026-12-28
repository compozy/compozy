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

## Review project changes

1. Upgrade a home with an existing project. Verify that its declarations remain active and approved.
2. Register a clone with project, agent and skill hooks, a provider command, a role and higher permissions.
3. Run `compozy workspace approvals list --workspace <id> -o json`. Compare the waiting count with the project notice.
4. Confirm that waiting hooks have `active: false`. Other waiting declarations have `active: true` until v0.9.0.
5. Start a session. Confirm that waiting hooks do not run and that `compozy hooks list --workspace <id>` shows them.
6. Dismiss the notice. Reopen the project and reorder declarations. Expect no repeat.
7. Change one command. Follow **Review changes** to **Settings → General → Project approvals**. Check every source and exact change.
8. Change the command again before approval. Expect HTTP 409 with `project_declaration_changed` and the refreshed command.
9. Open **Settings → Hooks**. Use the keyboard to allow one hook. After approval succeeds, trigger its event once. Verify that the hook runs.
10. Select **Revoke** in General. Verify that the next event skips that hook.
11. From an agent session, try both mutations through the CLI and HTTP. Expect `project_declaration_operator_only`.
12. As operator, use `compozy workspace approvals allow <id>` and `compozy workspace approvals revoke <id>`. Verify each state immediately.
13. Save one declaration in CompozyOS. Verify that only the changed declaration gains approval. Restart and check persistence.
14. Change a different declaration in the same file. Verify that the first approval remains effective after another upgrade.
15. Repeat with a project profile and another clone. Verify that approvals stay local to the reviewed scope.
16. Open the original root through a symbolic link. Verify that its approvals still apply.
17. Approve a new skill hook outside `.compozy`. Trigger its first event. Verify that the hook runs. Change its command. Verify that the hook stops.
18. Set a stricter agent permission. Verify that the agent keeps the stricter level.
19. Declare fallback commands and test environment references on agent and role routes. Confirm the waiting values remain active.
20. Switch to Portuguese. Verify the single and plural notices, action names and the stale review message.
21. Force hook publication to fail after CompozyOS saves the approval. Verify `project_hook_publication_failed` and the saved approval.
