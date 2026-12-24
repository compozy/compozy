# BUG-20261224-browser-custom-socket: Pages on This computer are not available when the daemon has a custom socket

- **Status:** fixed, not retested, issue #2537
- **Impact (user-side):** Blocks-Completion
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, open a page on This computer
- **Scenarios:** BR-browser-switch-runtime
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

A person sets `[daemon] socket` in `config.toml`. The app works, but **This computer** is not available for pages. No message gives the reason.

## Reproduction

- **Charter:** CH-integrated-browser-bruno
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Set `[daemon] socket` to a path that is not `<COMPOZY_HOME>/daemon.sock`.
2. Start the app.
3. Read the browser status.

**Expected:** The app connects to the configured socket, or it reports why **This computer** is not available.
**Actual:** `desktop_bridge` stays `false` in 4 of 4 starts. It is `true` in each start with the default socket.

## Evidence

- `desktop/src/browser/uds-transport.ts:283` always uses `<home>/daemon.sock`.

## Fix

- **Root cause:** The app always used the default socket. The discovery record omitted the resolved path. Browser did not show the connection state.
- **Fix commit:** `fix: connect the desktop browser to the daemon socket from discovery`
- **Regression test:** `TestBootRemovesStaleSocketAndCleansOrphans` checks discovery. `uds-transport.test.ts` checks both paths. `browser-start-view.test.tsx` checks the notice and recovery.

## Verification

- **Retested:** not retested
- **Result:** none
