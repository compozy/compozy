# BUG-20261224-browser-agent-name-flip: The toolbar changes the name of the agent to New session

- **Status:** fixed, not retested (PR #2539)
- **Impact (user-side):** Cosmetic
- **Severity:** Low · **Priority:** P3
- **Persona Affected:** Marina
- **Journey Step:** J-integrated-browser, read who controls the page
- **Scenarios:** BR-browser-take-control
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

For a session without a title, the toolbar shows the agent name only during a call. Between calls it shows **New session**. The tab group always shows the agent name. The button also changes its width, so the address field moves.

## Reproduction

- **Charter:** CH-integrated-browser-marina
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Start a session with an agent and do not give it a title.
2. Let the agent take control of a page and click.
3. Read the name in the toolbar during the click and three seconds later.

**Expected:** The toolbar, the sign-in strip and the tab group show the same name all the time.
**Actual:** The toolbar shows `qa-c` during the call and **New session** after it. The tab group shows `qa-c`. The sign-in strip shows **New session needs you to sign in**. Seen in each try. A session with a title was not tested.

## Evidence

- `.compozy/tasks/browser-quality/qa/walk-20261224/chip-700.png`: both names in one window.
- `.compozy/tasks/browser-quality/qa/walk-20261224/control-tooltip.png`: the name during a call.

## Fix

- **Root cause:** From the code: `agentLabel` in `web/src/systems/browser/lib/browser-agent-use.ts` reads `tab.use`, which is empty between calls. The fallback is the title from the session list.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
