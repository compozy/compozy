# BUG-20261224-browser-back-first-page: Back is available on the first page of a streamed tab and opens an empty page

- **Status:** fixed, not retested, issue #2547
- **Impact (user-side):** Friction
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, go back in a tab
- **Scenarios:** BR-browser-restore-window
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

A new streamed tab has **Back** available on its first page. **Back** opens an empty page with the title **Untitled page**.

## Reproduction

- **Charter:** CH-integrated-browser-bruno
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Open an address in a new streamed tab, from Start or through the API.
2. Look at **Back** in the toolbar.
3. Select **Back**.

**Expected:** **Back** is not available on the first page.
**Actual:** **Back** is available in 10 of 10 new tabs: 4 from Start and 6 from the API. It opens `about:blank`. On **This computer**, **Back** is not available. After a restart of the daemon, the restored tab is correct.

## Evidence

- `.compozy/tasks/browser-quality/qa/walk-20261224/back-at-first.png`: the empty page after **Back**.

## Fix

- **Root cause:** Browser removed the initial Chromium blank page only during restore. New streamed tabs counted that page as a Back destination.
- **Fix commit:** `fix: omit the initial blank page from streamed tab history`
- **Regression test:** `TestSavedPagePosition` covers new tabs, popups, restored tabs and intentional blank pages. `TestPagePositionChromium` checks Back and the database before and after sleep.

## Verification

- **Retested:** not retested
- **Result:** none
