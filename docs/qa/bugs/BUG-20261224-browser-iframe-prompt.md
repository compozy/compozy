# BUG-20261224-browser-iframe-prompt: A page on This computer that asks for text from a frame stops with an error

- **Status:** fixed, not retested (PR #2539)
- **Impact (user-side):** Friction
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, answer a page dialog
- **Scenarios:** BR-browser-use-page-files
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

A page on **This computer** calls `prompt()` from a frame of its own site. No dialog opens, and the action of the page stops. The same page works on a streamed tab.

## Reproduction

- **Charter:** CH-integrated-browser-bruno
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. On **This computer**, open a page with a same-origin `<iframe>` that has a button.
2. In the frame, the button calls `prompt('Frame city?', 'Porto')`.
3. Click the button.

**Expected:** A CompozyOS dialog opens and the frame receives the answer, as step 38 of the scenario says.
**Actual:** The frame throws `Uncaught Error: prompt() is not supported.` in 3 of 3 clicks, with `src` and with `srcdoc` frames. `prompt()` in the main page works.

## Evidence

- The error event of the frame, read in the page.
- A streamed tab with the same page opens the dialog and returns the answer in 3 of 3 clicks.

## Fix

- **Root cause:** Probable, from the code: `desktop/src/browser/pick-preload.ts:86` restores `prompt`, but the preload script does not run in frames. The desktop code does not set `nodeIntegrationInSubFrames`. `page-prompt.ts` is new after v0.8.16, so this is a gap in a new function and not a regression.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
