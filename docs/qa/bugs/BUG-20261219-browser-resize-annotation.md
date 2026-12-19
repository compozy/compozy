# BUG-20261219-browser-resize-annotation — Automatic resize interrupts annotation startup

- **Status:** verified
- **Impact (user-side):** Friction
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Marina
- **Journey Step:** J-integrated-browser, open the annotation panel
- **Scenarios:** BR-browser-review-style-preview
- **Found:** 2026-12-19 · **Report:** [Integrated Browser](../reports/2026-12-19-integrated-browser.md)

## Summary

The page opened the panel and displayed an automation error. The resize returned HTTP 409.

## Reproduction

- **Charter:** CH-integrated-browser-marina · **Tour:** Interrupt Tour
- **Environment:** macOS, Apple silicon, isolated local daemon, en-US

1. Take control of a page in Fill mode.
2. Resize the window and immediately select Annotate.
3. Delay delivery of the resize until the daemon accepts the annotation.
4. Press Escape and check the final page size.

**Expected:** The Browser waits for the current resize. It applies later size changes when the annotation ends.

**Actual:** The page opened the panel and displayed an automation error. The resize returned HTTP 409.

## Evidence

- `docs/qa/evidence/2026-12-19-integrated-browser/race-409.png`
- `docs/qa/evidence/2026-12-19-integrated-browser/race-open-after.png`
- `docs/qa/evidence/2026-12-19-integrated-browser/race-after.txt`

## Fix

The timer ran while the start request was pending. Lock the viewport during startup and serialize both operations per tab.

## Verification

Commit `77d563e7a`. The hook regression passed. The delayed request replay showed no conflict. After Escape, the resize returned HTTP 200.
