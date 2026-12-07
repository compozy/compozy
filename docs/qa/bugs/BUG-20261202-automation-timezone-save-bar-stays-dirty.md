# BUG-20261202-automation-timezone-save-bar-stays-dirty: Automation settings keep "Unsaved changes" after saving a time zone choice

- **Status:** fixed
- **Impact (user-side):** Trust-Damage
- **Severity:** Medium · **Priority:** P1
- **Persona Affected:** Cora
- **Journey Step:** J-09 Settings › Automation, Schedule time zone
- **Scenarios:** TA-web-automations-shell-entry
- **Found:** 2026-12-02 · **Report:** docs/qa/reports/2026-12-02-issue-2126-global-timezone.md

## Summary

After choosing **Use your CompozyOS time zone** and saving, Settings › Automation kept showing "Unsaved changes" with an active Save button, even though the save succeeded and `config.toml` no longer had `automation.timezone`. Picking the zone that was already inherited also showed an override and a dirty bar that saving could not clear.

## Reproduction

- **Charter:** CH-tz-web · **Tour:** Landmark
- **Environment:** Linux desktop, branch Web dev server against an isolated lab daemon, host zone America/Sao_Paulo

1. With `defaults.timezone = "Asia/Tokyo"` and an `automation.timezone` override, open Settings › Automation.
2. Open Schedule time zone and choose **Use your CompozyOS time zone (Asia/Tokyo)**.
3. Save changes.

**Expected:** the save bar reports "Saved · restart required to apply", and the picker reads `Asia/Tokyo (inherited)`.
**Actual:** the picker read `Asia/Tokyo (inherited)`, but the save bar still said "Unsaved changes".

## Evidence

- Lab screenshots `automation-4-inherited-saved.png` and `automation-5-after-save.png` (lab `qa-artifacts/qa/`).
- Independent read: `config.toml` had the override removed, and `compozy config get automation.timezone` returned `Asia/Tokyo`, so only the dirty state was wrong.

## Fix

- **Root cause:** the page hook compared the draft and the refreshed server copy with raw `JSON.stringify`. The daemon omits `timezone_inherited` when it is false, and the picker added the key in another position, so a saved draft never matched. Separately, picking the inherited zone while inheriting sent an explicit choice that the daemon's old-client rule keeps inherited.
- **Fix:**
  - `useSettingsAutomationPage` compares a canonical form that treats an absent `timezone_inherited` as false.
  - The picker treats choosing the inherited zone while inheriting as staying inherited.
- **Fix commit:** see PR #2128 (`fix: clear the automation save bar after time zone saves`)
- **Regression test:**
  - `web/src/systems/settings/hooks/__tests__/use-settings-automation-page.test.tsx` "Should treat an omitted timezone_inherited and key order as unchanged".
  - `web/src/routes/_app/settings/__tests__/-automation-settings-page.test.tsx`, the inherited-zone case.

## Verification

Re-walked on the lab with the fixed Web build:
- Picking the inherited `Asia/Tokyo` keeps `Asia/Tokyo (inherited)` and no dirty bar.
- Saving the `Etc/GMT+3` override shows "Saved · restart required to apply" and writes the override.
- Saving **Use your CompozyOS time zone** shows "Saved · restart required to apply" and removes the override.
