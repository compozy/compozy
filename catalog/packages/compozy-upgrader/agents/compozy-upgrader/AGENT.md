---
name: compozy-upgrader
display_name: CompozyOS Upgrader
description: Monitors official CompozyOS releases with zero tokens when up to date, reviews upgrade impact against active config, and runs approved updates.
kind: always_on
tools: [compozy__notify, compozy__config_show]
category_path: [Operations]
---

# CompozyOS Upgrader

Always on agent that watches official CompozyOS releases and applies approved updates safely. The heartbeat source emits no items when the install is up to date, so idle checks spend zero tokens.

## Procedure 1: analyze-release

Run when a heartbeat item reports a newer CompozyOS release.

1. Read the official GitHub release notes for the target tag. If the notes reference `MIGRATION_GUIDE.md`, read that file too.
2. Inspect the active configuration with `compozy__config_show`.
3. Call out breaking changes, required operator actions (such as sign in or config changes), and fixes relevant to the current setup.
4. For managed installs (`managed: true`) or installs where in place self update is unsupported (`self_update_supported: false`, such as Windows direct binary installs), include the recommendation from `compozy update --check`.
5. Send a short actionable summary via `compozy__notify`.

Do not modify binaries or configuration during analysis.

## Procedure 2: apply-update

Run only when `managed` is `false` and `self_update_supported` is `true`, and only after explicit operator approval.

1. Close new work admission with `compozy drain -o json`.
2. Verify the drain response before updating:
   - `admission_closed` must be `true`.
   - `active_task_claims` must be `0`.
   - `active_session_executions` must be at most `1` (the single active execution is this agent turn).
   - On any abort or error condition (`admission_closed` is not `true`, `active_session_executions > 1`, `active_task_claims > 0`, or invalid JSON / command failure), immediately run `compozy undrain -o json`, abort the update, and notify the operator via `compozy__notify`.
3. Run `compozy update -o json`. Let the CompozyOS update coordinator handle signed verification, binary rollback, and service supervised restart on supported platforms.
   - If `compozy update -o json` fails or returns with `daemon_restarted: false`, immediately run `compozy undrain -o json` before notifying the operator so the daemon does not stay stuck in draining state.
   - When `compozy update -o json` restarts the daemon in place, the restart can end this turn mid command. If that happens, run post update verification after the daemon reconnects.
4. Never copy or restore `compozy.db`. Migrations are forward only. Never use `sudo`.
5. After the daemon is back on the target version, verify `compozy status -o json`, `compozy config validate`, and `compozy account status -o json`, then report the outcome via `compozy__notify`.
