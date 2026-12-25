# BUG-20261219-browser-dialog — A click times out when the page asks for confirmation

- **Status:** verified
- **Impact (user-side):** Blocks-Completion
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, exercise page
- **Scenarios:** BR-browser-use-page-files
- **Found:** 2026-12-19 · **Report:** [Integrated Browser](../reports/2026-12-19-integrated-browser.md)

## Summary

The click returns HTTP 504 while the confirmation dialog waits for an answer.

## Reproduction

- **Charter:** CH-integrated-browser-bruno · **Tour:** Multi-Tab Tour
- **Environment:** macOS, Apple silicon, isolated local daemon, en-US

1. Open the checkout in headless Chromium.
2. Click a button that calls `window.confirm` through Browser automation.
3. Read the pending dialog and answer it.
4. Repeat with a confirmation on mouse down and key down. Count the release events.

**Expected:** The caller can identify an interrupted action and answer the dialog. Each press has one matching release.

**Actual:** The click returns HTTP 504 while the confirmation dialog waits for an answer.

## Evidence

- `docs/qa/evidence/2026-12-19-integrated-browser/dialogopen.err`
- `docs/qa/evidence/2026-12-19-integrated-browser/modalread.json`
- `docs/qa/evidence/2026-12-19-integrated-browser/modalaccept.json`
- `docs/qa/evidence/2026-12-19-integrated-browser/finalClick.json`
- `docs/qa/evidence/2026-12-19-integrated-browser/finalAnswer.json`
- `docs/qa/evidence/2026-12-19-integrated-browser/modalSequence.json`
- `docs/qa/evidence/2026-12-19-integrated-browser/paused-action.json`

## Fix

The input command waited for the page to resume. The answer needed the same input queue.
Release the pending input when its session opens a dialog. Keep the control epoch checks.
If the dialog interrupts a press, send its release after a successful answer in the same control epoch.

## Verification

Commit `d2261b1a0`. `TestBrowserMediaChromium` passed. The checkout accepted a confirmation. A second run dismissed the dialog after restart.

Greptile identified the missing release during review. Before `65e229c31`, Chromium recorded zero releases for both press events.
After the fix, the three Chromium cases passed three times. The local CLI replay also recorded one release per press.

Before `07214a251`, a streamed key release during a dialog never reached the page. Chromium reported `[true,0]`.
The same sequence now reports `[true,1]`. Five Chromium cases passed four times each.
The CLI reported `ok: false` and `dialog_pending: true` for an interrupted double-click. The answer succeeded without a second click.

Before `0bf891ec4`, only Enter reached the page after a confirmation with multiple held inputs.
Chromium now receives Enter, the mouse button and Shift in order. The duplicate Enter release has no effect.
A bounded cleanup completes the release if the caller disconnects. A driver failure drains the affected control epoch.
Both failure tests reproduced the original behavior and passed after repair.
