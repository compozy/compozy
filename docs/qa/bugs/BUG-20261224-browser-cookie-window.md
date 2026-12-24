# BUG-20261224-browser-cookie-window: A sign-in is lost when the app closes within ten seconds

- **Status:** open, issue #2546
- **Impact (user-side):** Data-Loss
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, restart the app after a sign-in
- **Scenarios:** BR-browser-restore-window
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

A site sets a session cookie on a page of **This computer**. The operator quits the app a few seconds later. After the restart, the page sends the older cookie, or no cookie. The operator must sign in again.

## Reproduction

- **Charter:** CH-integrated-browser-bruno
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Open a page on **This computer** that sets a session cookie.
2. Quit the app one second after the cookie arrives, and stop the daemon.
3. Start both again and open the page.

**Expected:** The first request has the last session cookie.
**Actual:** The first request has the cookie of an earlier save, 3 of 3. One more try sent no cookie. With a wait of 12 to 16 seconds before the quit, the cookie is correct, 2 of 2.

## Evidence

- The request log of the lab server: `sid=v10` before the quit and `sid=v7` after it.

## Fix

- **Root cause:** From the code: `saveRuntime` in `internal/browser/service_runtime.go` saves the cookies of a profile at most one time in ten seconds. Nothing exports them when the app quits first. v0.8.16 has the same limit.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
