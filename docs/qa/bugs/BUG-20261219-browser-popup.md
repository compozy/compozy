# BUG-20261219-browser-popup — A popup prevents the original tab from loading another page

- **Status:** verified
- **Impact (user-side):** Blocks-Completion
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Vera
- **Journey Step:** J-integrated-browser, exercise the page
- **Scenarios:** BR-browser-guard-navigation
- **Found:** 2026-12-19 · **Report:** [Integrated Browser](../reports/2026-12-19-integrated-browser.md)

## Summary

The popup never reached the hook. The next navigation in the original tab timed out.

## Reproduction

- **Charter:** CH-integrated-browser-vera · **Tour:** Multi-Tab Tour
- **Environment:** macOS, Apple silicon, isolated local daemon, en-US

1. Install a required navigation hook that denies a local checkout destination.
2. Open the destination from a link with `target="_blank"`.
3. Navigate the original tab to a permitted page.

**Expected:** The guard checks the popup once. The destination receives no request. The original tab loads the permitted page.

**Actual:** The popup never reached the hook. The next navigation in the original tab timed out.

## Evidence

- `docs/qa/evidence/2026-12-19-integrated-browser/browser-observers-after.json`
- `docs/qa/evidence/2026-12-19-integrated-browser/guard-timeouts.json`

## Fix

Chromium waited for a response to the first request. The event loop waited for Chromium to resume.
The daemon now installs interception before it resumes the popup in a separate worker.

## Verification

Commit `33ce93bfa`. The Chromium regression passed four consecutive runs. The fixture recorded one guard call, no denied request and HTTP 200 on recovery.
