# BUG-20261219-browser-desktop-attach — A desktop checkout opens in headless Chromium

- **Status:** verified
- **Impact (user-side):** Trust-Damage
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, choose a runtime
- **Scenarios:** BR-browser-switch-runtime
- **Found:** 2026-12-19 · **Report:** [Integrated Browser](../reports/2026-12-19-integrated-browser.md)

## Summary

The page falls back to headless Chromium. The renderer cannot attach to the first tab.

## Reproduction

- **Charter:** CH-integrated-browser-bruno · **Tour:** Multi-Tab Tour
- **Environment:** macOS, Apple silicon, isolated local daemon, en-US

1. Launch the packaged desktop with a new home.
2. Open Browser in All projects and select a workspace.
3. Enter the checkout URL with an available desktop bridge.
4. Inspect the guest and the tab list after navigation.

**Expected:** The page retains its visible Electron guest and desktop runtime.

**Actual:** The page falls back to headless Chromium. The renderer cannot attach to the first tab.

## Evidence

- `docs/qa/evidence/2026-12-19-integrated-browser/guest-before.log`
- `docs/qa/evidence/2026-12-19-integrated-browser/electron-start.png`
- `docs/qa/evidence/2026-12-19-integrated-browser/switch-6.log`

## Fix

The renderer requested the tab before the driver became ready. Layout reconciliation removed the new window before the first save.
Expose a read-only view during attachment. Retain the reservation in the correct workspace until the first save.

## Verification

Commit `f47e46421`. The checkout retained a desktop guest. A second tab joined the same profile. An explicit profile switch retained both IDs and the test login.
