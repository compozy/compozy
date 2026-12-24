# BUG-20261224-browser-open-waits-load: A new tab does not open when one part of the page never answers

- **Status:** fixed, not retested (PR #2539)
- **Impact (user-side):** Blocks-Completion
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Marina
- **Journey Step:** J-integrated-browser, open a page from Start
- **Scenarios:** BR-browser-take-control
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

The operator types an address on Start. The page has one image that never answers. Browser shows no page for 30 seconds and then discards the tab. An agent that opens the same page gets an error. The same address works when the operator types it in a page that is already open.

## Reproduction

- **Charter:** CH-integrated-browser-marina
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Serve a page with text and one image that never answers.
2. Open **New tab** and type the address of the page on Start.
3. Wait 35 seconds.
4. Type the same address in a page that is already open.
5. Repeat steps 2 to 4 with a server that accepts the connection and never sends a response.
6. Open that address on **This computer** through the API. Look at the window after the error.

**Expected:** The page is visible at once. After 10 seconds the toolbar shows **Still loading** and **Stop**.
**Actual:** Start shows only a small spinner. After 30 seconds it shows **Could not open this page. Check the address and try again.** No tab exists. 5 of 5: Start, API, agent and native page. The API returns 504 `browser_timeout`. An image that takes 6 seconds delays the tab by 6.3 seconds. In a page that is already open, the page is visible and accepts clicks at once. A server that never responds gives the same error after 30.2 seconds, on Start and through the API. In a page that is already open, it shows **Still loading** after 10 seconds, and **Stop** returns to the previous page. After the failed open on **This computer**, the window stays on an empty page with **Connecting…** and no tab in the strip, 2 of 2. The operator must select a different tab.

## Evidence

- `.compozy/tasks/browser-quality/qa/walk-20261224/slow-from-start.png`: Start after 5 seconds.
- `.compozy/tasks/browser-quality/qa/walk-20261224/slow-from-start-failed.png`: the error after 30 seconds.
- `.compozy/tasks/browser-quality/qa/walk-20261224/still-loading-stream.png`: the same page in a tab that was open.
- `.compozy/tasks/browser-quality/qa/walk-20261224/native-open-orphan.png`: **Connecting…** after the failed open.

## Fix

- **Root cause:** From the code: `openDocument` navigates without a readiness value, so the open waits for the `load` event. `openReserved` publishes the tab only after that. A navigation from the viewer uses `readinessNone`. v0.8.16 has the same wait in `internal/browser/service_open.go`.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
