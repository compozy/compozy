# BUG-20261219-browser-hooks — Browser hooks lose events after the request completes

- **Status:** verified
- **Impact (user-side):** Trust-Damage
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Vera
- **Journey Step:** J-integrated-browser, observe page events
- **Scenarios:** BR-browser-guard-navigation
- **Found:** 2026-12-19 · **Report:** [Integrated Browser](../reports/2026-12-19-integrated-browser.md)

## Summary

The caller canceled queued observations before the worker could deliver them. The Browser payload also lacked an event timestamp.

## Reproduction

- **Charter:** CH-integrated-browser-vera · **Tour:** Multi-Tab Tour
- **Environment:** macOS, Apple silicon, isolated local daemon, en-US

1. Register asynchronous navigation, console error and control hooks in an isolated workspace.
2. Open a local page with a synthetic query value and a console error.
3. Take control. Inspect the event records and their timestamps.

**Expected:** Each observer receives the correct workspace, tab and timestamp. The payload excludes query values and console text.

**Actual:** The caller canceled queued observations before the worker could deliver them. The Browser payload also lacked an event timestamp.

## Evidence

- `docs/qa/evidence/2026-12-19-integrated-browser/browser-observers-before.json`
- `docs/qa/evidence/2026-12-19-integrated-browser/browser-observers-after.json`

## Fix

The hook worker now owns its deadline and shutdown. The daemon records the event time before dispatch.

## Verification

Commit `33ce93bfa`. All six cases delivered navigation and console events. The control case also delivered the takeover. The payloads excluded both synthetic values.
