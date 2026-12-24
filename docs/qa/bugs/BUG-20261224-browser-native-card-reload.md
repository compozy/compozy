# BUG-20261224-browser-native-card-reload: A reload of the CompozyOS window removes the error card of a desktop page

- **Status:** fixed, not retested, issue #2549
- **Impact (user-side):** Functional
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Vera
- **Journey Step:** J-integrated-browser, reload CompozyOS with an error in a page
- **Scenarios:** BR-browser-guard-navigation
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

A page of **This computer** shows an error card, for example **A rule blocked this page**. The operator reloads the CompozyOS window. The card is gone, the previous page loads again and the address that failed is lost.

## Reproduction

- **Charter:** CH-integrated-browser-vera
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Open two permitted pages in sequence on **This computer**.
2. Select a link to an address that a hook denies. The card shows.
3. Reload the CompozyOS window.

**Expected:** The same card returns, as step 6 of the scenario requires.
**Actual:** The second page loads again without an error, 4 of 4. `compozy__browser_get` has no `load_error`. An unknown name gives the same result, 1 of 1: the address field goes back to the previous page. On a streamed page, the card returns, 1 of 1.

## Evidence

- The replies are in the report, block 9.

## Fix

- **Root cause:** The recovery request kept the last document and its history. It lost the error and the private retry address. The replacement guest then loaded the document.
- **Fix commit:** `fix: preserve browser load errors across desktop guest replacement`
- **Regression test:** `TestDesktopFailureRecovery` checks the error, address privacy and history. `operator-browser.spec.ts` covers a denied link and an unknown host across reloads.

## Verification

- **Retested:** not retested
- **Result:** none
