# BUG-20261219-browser-inspector — The Browser cannot open its desktop inspector

- **Status:** verified
- **Impact (user-side):** Blocks-Completion
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, inspect the desktop page
- **Scenarios:** BR-browser-switch-runtime
- **Found:** 2026-12-19 · **Report:** [Integrated Browser](../reports/2026-12-19-integrated-browser.md)

## Summary

The page stays active. Electron blocks its own inspector before the pause event.

## Reproduction

- **Charter:** CH-integrated-browser-bruno · **Tour:** Multi-Tab Tour
- **Environment:** macOS, Apple silicon, isolated local daemon, en-US

1. Open a local checkout in the packaged desktop.
2. Select More and Open DevTools.
3. Check the inspector and the browser control status.

**Expected:** The inspector opens. Automation pauses until the inspector closes.

**Actual:** The page stays active. Electron blocks its own inspector before the pause event.

## Evidence

- `docs/qa/evidence/2026-12-19-integrated-browser/inspector-rejected.log`
- `docs/qa/evidence/2026-12-19-integrated-browser/devtools-paused.png`
- `docs/qa/evidence/2026-12-19-integrated-browser/inspector-verified.log`

## Fix

Electron loads its inspector in a separate WebContents. The page policy rejected the inspector URL. Allow only the bundled inspector and theme in an active partition. Keep guest navigation checks intact.

## Verification

Commit `04030535a`. The API reported a pause and a resume. The page returned a new snapshot after the inspector closed.
