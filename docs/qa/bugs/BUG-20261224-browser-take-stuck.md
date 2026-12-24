# BUG-20261224-browser-take-stuck: Take control can lock a streamed page until you close it

- **Status:** fixed, not retested (PR #2539)
- **Impact (user-side):** Blocks-Completion
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Marina
- **Journey Step:** J-integrated-browser, take control of an agent page
- **Scenarios:** BR-browser-take-control
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

An agent clicks on a streamed page and the page is busy for more than 250 ms. The operator selects **Take control** at that moment. The page then shows **You can view this page only** and **Reconnecting…**, and nobody can use it again. The operator loses the page and all text in it.

## Reproduction

- **Charter:** CH-integrated-browser-marina
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Open a streamed page with a `mousedown` handler that keeps the page busy for 1.5 seconds.
2. Let the agent take control and click on the page.
3. Select **Take control** during that click.
4. Wait for the page to be free again.

**Expected:** The operator gets the control when the page answers, or Browser recovers the page.
**Actual:** The control request returns 409 after about 300 ms. The state stays `owner: unclaimed`, `draining: true` for minutes. 4 of 4 with 1.5 seconds, 0 of 2 with 0.25 seconds, 0 of 1 with no delay. A new take or release returns 403. The agent cannot take control or navigate. **Reload** is disabled. Only a close of the tab works.

## Evidence

- `.compozy/tasks/browser-quality/qa/walk-20261224/control-lost-after-take.json`: the state of the tab.
- `.compozy/tasks/browser-quality/qa/walk-20261224/take-stuck-draining.png`: the window.

## Fix

- **Root cause:** Probable, from the code: `transferFrom` in `internal/browser/session_control.go` waits `DrainTimeout`, 250 ms. When the wait fails, it sets `c.invalid = true` and leaves `Draining` set. The walk found no path that makes a streamed page usable again. v0.8.16 has the same code, and `fix/browser-qa-corrections` at `a497e6102` keeps it.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
