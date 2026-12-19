# BUG-20261219-browser-repeat-clear — A second profile cleanup leaves the test account signed in

- **Status:** verified
- **Impact (user-side):** Trust-Damage
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Vera
- **Journey Step:** J-integrated-browser, choose a browser profile
- **Scenarios:** BR-browser-isolate-accounts
- **Found:** 2026-12-19 · **Report:** [Integrated Browser](../reports/2026-12-19-integrated-browser.md)

## Summary

The second clear returns HTTP 409. The headless profile retains the login.

## Reproduction

- **Charter:** CH-integrated-browser-vera · **Tour:** Multi-Tab Tour
- **Environment:** macOS, Apple silicon, isolated local daemon, en-US

1. Disconnect the desktop. Sign in to a synthetic account in a named headless profile.
2. Clear the profile, open it again and sign in.
3. Clear it again before the desktop acknowledges the first purge.
4. Open a new tab with the same profile.

**Expected:** The page shows Guest. The desktop partition remains inaccessible until the purge completes.

**Actual:** The second clear returns HTTP 409. The headless profile retains the login.

## Evidence

- `docs/qa/evidence/2026-12-19-integrated-browser/berryDrop.err`
- `docs/qa/evidence/2026-12-19-integrated-browser/repeatclear.json`
- `docs/qa/evidence/2026-12-19-integrated-browser/resetagain.json`
- `docs/qa/evidence/2026-12-19-integrated-browser/lastagaincheck.json`
- `docs/qa/evidence/2026-12-19-integrated-browser/clearedtab.err`
- `docs/qa/evidence/2026-12-19-integrated-browser/neverattach.err`

## Fix

Profile cleanup required permission to attach the pending desktop partition.
Read the profile record independently and retain one pending desktop purge.

## Verification

Commit `d2261b1a0`. Two further clear operations succeeded. A new tab showed Guest. The old tab returned HTTP 404 and desktop attachment remained blocked.
