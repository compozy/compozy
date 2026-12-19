# BUG-20261219-browser-display — Reload discards the tab zoom and appearance

- **Status:** verified
- **Impact (user-side):** Friction
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, inspect page
- **Scenarios:** BR-browser-restore-window
- **Found:** 2026-12-19 · **Report:** [Integrated Browser](../reports/2026-12-19-integrated-browser.md)

## Summary

The original tab returns to 100% and System after reload.

## Reproduction

- **Charter:** CH-integrated-browser-bruno · **Tour:** Multi-Tab Tour
- **Environment:** macOS, Apple silicon, isolated local daemon, en-US

1. Choose 110% zoom and Dark appearance in a project tab.
2. Leave a sibling tab at the default settings.
3. Reload the desktop and restart the daemon.

**Expected:** Each tab retains its own display settings.

**Actual:** The original tab returns to 100% and System after reload.

## Evidence

- `docs/qa/evidence/2026-12-19-integrated-browser/zoom.txt`
- `docs/qa/evidence/2026-12-19-integrated-browser/rezoom.txt`
- `docs/qa/evidence/2026-12-19-integrated-browser/finalRestore.json`
- `docs/qa/evidence/2026-12-19-integrated-browser/finalPage.json`
- `docs/qa/evidence/2026-12-19-integrated-browser/finalSibling.json`

## Fix

The renderer stored the choices locally. Persistence wrote constant values.
Store the choices in the existing workspace columns. Restore the page media preference before navigation.

## Verification

Commit `d2261b1a0`. The original tab retained 110% and Dark. The page reported a dark media query. The sibling retained 100% and System.
