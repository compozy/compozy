# BUG-20261219-browser-user-settings — Browser settings cannot load in User scope

- **Status:** verified
- **Impact (user-side):** Blocks-Completion
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Dora
- **Journey Step:** J-integrated-browser, engine and access
- **Scenarios:** BR-browser-bind-import-consent
- **Found:** 2026-12-19 · **Report:** [Integrated Browser](../reports/2026-12-19-integrated-browser.md)

## Summary

The API returns HTTP 400. The page repeats the origin policy request.

## Reproduction

- **Charter:** CH-integrated-browser-dora · **Tour:** Feature Tour
- **Environment:** macOS, Apple silicon, isolated local daemon, en-US

1. Select User and open Settings > Browser.
2. Inspect the engine, profile and origin policy requests.
3. Return a temporary error for the policy list.

**Expected:** The page loads. A failed query waits for an explicit retry.

**Actual:** The API returns HTTP 400. The page repeats the origin policy request.

## Evidence

- `docs/qa/evidence/2026-12-19-integrated-browser/import-unavailable-error.txt`
- `docs/qa/evidence/2026-12-19-integrated-browser/settings-user.txt`
- `docs/qa/evidence/2026-12-19-integrated-browser/settings-lt.png`

## Fix

The workspace guard excluded Browser routes. The policy panel also remounted a failed query.
Allow the Browser route segments in User scope. Render the parent query result once.

## Verification

Commit `d2261b1a0`. The page made one successful request per section. The Settings regression test also covers a single retry after HTTP 503.
