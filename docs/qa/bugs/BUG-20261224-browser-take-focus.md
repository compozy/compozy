# BUG-20261224-browser-take-focus: The dialog that opens after Take control does not get the focus on This computer

- **Status:** fixed, not retested (PR #2539)
- **Impact (user-side):** Friction
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, take control of an agent page
- **Scenarios:** BR-browser-use-page-files;BR-browser-take-control
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

An agent uses a page on **This computer**, and the page asks for a sign-in or shows a dialog. The operator selects **Take control** and the dialog opens. The focus stays in the page behind the dialog, so a person who types does not reach the form.

## Reproduction

- **Charter:** CH-integrated-browser-bruno
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Let an agent control a page on **This computer**.
2. Let the agent open an address that asks for HTTP authentication, or click a button that calls `confirm()`.
3. Select **Take control**.
4. Read the element that has the focus.

**Expected:** The dialog holds the focus, as it does after **Reload** and on a streamed page.
**Actual:** The active element is the `webview` behind the dialog in 7 of 7 tries: 4 with the sign-in form, 2 with `confirm()` and 1 with `prompt()`. It stays there for 2 seconds. On a streamed page, the dialog has the focus.

## Evidence

- `document.activeElement` of the app window, read 150 ms, 750 ms and 1950 ms after the transfer.
- The lab window did not have the system focus. A person must confirm the effect with real keys.

## Fix

- **Root cause:** Not confirmed. `web/src/systems/browser/lib/desktop-keyboard.ts` lends the keyboard to the page for each agent action. A dialog can interrupt that action before the loan ends.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
