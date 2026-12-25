# BUG-20261219-browser-global-restart — Browser prevents a daemon restart in All projects

- **Status:** verified
- **Impact (user-side):** Blocks-Completion
- **Severity:** Critical · **Priority:** P0
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, step 1
- **Scenarios:** BR-browser-restore-window
- **Found:** 2026-12-19 · **Report:** [Integrated Browser](../reports/2026-12-19-integrated-browser.md)

## Summary

The operator cannot save the global layout. A restart then prevents access to every project.

## Reproduction

- **Charter:** CH-integrated-browser-bruno · **Tour:** Multi-Tab Tour
- **Environment:** macOS, local Chromium, 1440 × 950, en-US

1. Select All projects.
2. Open Browser from the dock.
3. Reload the desktop.
4. Restart the daemon.

**Expected:** The desktop retains the Browser window. The daemon starts normally.

**Actual:** The layout request returns HTTP 503. Startup stops with `workspace_reserved`.

## Evidence

- `docs/qa/evidence/2026-12-19-integrated-browser/launch-error.png`
- `docs/qa/evidence/2026-12-19-integrated-browser/restart-error.txt`

## Fix

The repository used the global desktop identifier as a project database key.
The global desktop can contain Browser windows for different projects.

## Verification

Commit `d2261b1a0` resolves local tabs through their route workspace and current profile.
`TestWindowManagerRepositoryReconcile` rejected the global database lookup before the fix and passed after it.
The original layout opened after restart. The same tab returned in All projects.
See `docs/qa/evidence/2026-12-19-integrated-browser/restored-dark.png`.
