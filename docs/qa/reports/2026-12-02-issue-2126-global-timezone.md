# QA Run Report — 2026-12-02 — issue-2126-global-timezone

- **Scope:** PR #2128 (#2126). Covers the global `defaults.timezone`, inherited and overridden `automation.timezone`, the agent situation `clock` block, Settings › General Time zone, Settings › Automation inherit/override, and CLI scope/validation rules. Walks the `TA-web-automations-shell-entry` "Schedule time zone regression" section plus the issue's acceptance journeys.
- **Cadence tier:** targeted
- **Build:** 7e0c3a3f5 (`make build-go` lab binary; Web from `make web-dev` on this branch) · **Environment:** isolated lab (unique home, port and socket), host zone America/Sao_Paulo
- **Started:** 2026-12-02T13:10:00Z · **Status:** closed

## Personas

| Persona | Base | Device / Network / Locale | Sessions |
|---|---|---|---|
| Cora | operator who schedules daily automations | Linux desktop / local / pt-BR, host zone America/Sao_Paulo | CH-tz-cli, CH-tz-web, CH-tz-agent |

## Flows in Scope

- `J-09` — reach and configure Automations from Settings (`TA-web-automations-shell-entry`, Schedule time zone regression)

## Session Matrix & Results

| # | Charter | Journey / Scenario | Persona | Tour | Status | Issue | Fix commit |
|---|---|---|---|---|---|---|---|
| 1 | CH-tz-cli | Fresh home writes `defaults.timezone`, not `automation.timezone` | Cora | Landmark | Pass |  |  |
| 2 | CH-tz-cli | Neither key: schedules UTC, `config get automation.timezone` = UTC | Cora | Back-alley | Pass |  |  |
| 3 | CH-tz-agent | Neither key: agent clock shows host zone | Cora | Landmark | Pass |  |  |
| 4 | CH-tz-cli | Only `automation.timezone`: schedules keep it, agents receive it | Cora | Back-alley | Pass |  |  |
| 5 | CH-tz-cli | Inherited zone: `30 8 * * *` fires 08:30 local | Cora | Landmark | Pass |  |  |
| 6 | CH-tz-cli | Invalid IANA rejected for both keys | Cora | Saboteur | Pass |  |  |
| 7 | CH-tz-cli | `defaults.timezone` refused at profile/workspace scope | Cora | Saboteur | Pass |  |  |
| 8 | CH-tz-web | Settings › General Time zone row | Cora | Landmark | Pass |  |  |
| 9 | CH-tz-web | Settings › Automation inherited/override, search, host shortcut | Cora | Landmark | Fixed | BUG-20261202-automation-timezone-save-bar-stays-dirty | PR #2128 fix commit |
| 10 | CH-tz-cli | Settings API old-client round trip keeps inheritance | Cora | Back-alley | Pass |  |  |
| 11 | CH-tz-web | Canary: Automation editor sentence uses the schedule zone | Cora | Supermodel | Pass |  |  |

Status legend: `Pending | Pass | Fixed | Skipped | Blocked (needs human verify) | Blocked (human decision)`

## Session Debriefs

### CH-tz-cli — Cora

- **Ran:** 2026-12-02T13:08Z → 13:14Z (box respected: yes)
- **Findings:** none. Every CLI and API leg matched the contract:
  - A fresh home writes `defaults.timezone` (the host zone, or `UTC` when detection fails) and no `automation.timezone`.
  - With neither key, `config get automation.timezone` returns `UTC`, and the 08:30 cron runs at `08:30Z`.
  - With only `automation.timezone = Asia/Tokyo`, the job runs at `23:30Z`.
  - With the zone inherited from `defaults.timezone = America/Sao_Paulo`, the job runs at `11:30Z`.
  - Invalid zones are rejected for both keys through the CLI and the Settings API, and the file stays byte-identical.
  - `defaults.timezone` is refused at workspace scope, profile scope and under an active profile.
  - In the Settings API old-client round trip, an unchanged zone keeps inheriting, a different zone writes an override, and `timezone_inherited: true` clears it.
- **Bugs filed/updated:** none
- **Scenarios settled:** TA-web-automations-shell-entry (time zone CLI/API legs) → pass
- **Paper cuts:**
  - `compozy config set` without `--scope` needs a running daemon in a fresh home (it resolves the workspace through the daemon). This is pre-existing and not filed.
  - `config get defaults.timezone` reports "not found" while the key is unset, which is expected for a new key.
- **Surprises:** none
- **Suggested next charter:** a remote computer whose daemon host zone differs from the browser zone.

### CH-tz-agent — Cora

- **Ran:** 2026-12-02T13:10Z → 13:13Z (box respected: yes)
- **Findings:** none.
  - With neither key, the live Claude session reported `{"timezone":"America/Sao_Paulo","utc_offset":"-03:00",...}`, the host zone. The operator-home provider transcript independently shows the same rendered `clock` block next to the UTC `session.created_at`.
  - With only the `Asia/Tokyo` override, the clock reported `+09:00`.
  - After switching to `defaults.timezone` without a restart, the clock still reported Tokyo. After the restart it reported `America/Sao_Paulo`, matching the documented restart semantics.
- **Bugs filed/updated:** none
- **Scenarios settled:** clock legs → pass
- **Paper cuts:** none
- **Surprises:** none
- **Suggested next charter:** none

### CH-tz-web — Cora

- **Ran:** 2026-12-02T13:14Z → 13:20Z (box respected: yes)
- **Findings:**
  - Settings › Automation kept "Unsaved changes" after a successful save of **Use your CompozyOS time zone**. Picking the already-inherited zone also left an unclearable dirty bar. This is Trust-Damage: the user cannot tell whether the change was saved. It was fixed in this PR and re-walked.
  - The first-run "Set up CompozyOS" dialog covered Settings in the fresh lab. That is expected, and setup was completed in persona.
- **Bugs filed/updated:** BUG-20261202-automation-timezone-save-bar-stays-dirty
- **Scenarios settled:** Settings › General Time zone → pass. Settings › Automation inherit/override, `Etc/GMT+3` search, mismatch notice and machine shortcut → fixed and re-walked. Automation sentence zone → pass.
- **Paper cuts:** none beyond the bug
- **Surprises:** none
- **Suggested next charter:** a keyboard-only walk of the time zone picker.

## What Was Fixed

### BUG-20261202-automation-timezone-save-bar-stays-dirty: Automation settings keep "Unsaved changes" after saving a time zone choice
- **Symptom:** after a successful save, the save bar still said "Unsaved changes".
- **Root cause:** a raw JSON comparison between the draft and the server copy. The daemon omits `timezone_inherited` when false, and the draft adds the key in another order. Picking the inherited zone also sent an explicit choice that the daemon keeps inherited.
- **Fix:** canonical comparison in `useSettingsAutomationPage`, and the picker keeps inheriting when the inherited zone is picked. See PR #2128.
- **Regression test:** `web/src/systems/settings/hooks/__tests__/use-settings-automation-page.test.tsx` and `web/src/routes/_app/settings/__tests__/-automation-settings-page.test.tsx`.
- **Retested:**
  - Settings › Automation in fresh sessions: the inherited pick, saving an override and saving the inherit choice all clear the save bar.
  - Adjacent: the Settings › General Time zone save clears too.

## Paper Cuts

## Runtime Errors Observed

## Human Verifications Needed

## Decisions for a Human

## Final Status

PASS after one governed fix. 11/11 rows are settled: 10 Pass and 1 Fixed. By impact tier: 1 Trust-Damage (fixed); no Blocks-Completion, Data-Loss or Friction findings.

Evidence lives in the lab `qa-artifacts/qa/` (`j1.txt` to `j10.txt`, screenshots, journey log). The strict auditor reports only C14, local gate evidence. The repository rules forbid local gates; CI on the PR head is the verify gate.
