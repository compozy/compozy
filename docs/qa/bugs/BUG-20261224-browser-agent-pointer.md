# BUG-20261224-browser-agent-pointer: Browser never shows the pointer of the agent

- **Status:** open, issue #2543
- **Impact (user-side):** Friction
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Marina
- **Journey Step:** J-integrated-browser, watch an agent
- **Scenarios:** BR-browser-take-control
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

The operator cannot see where an agent acts. The design has a pointer with the session name on the page, but it never appears.

## Reproduction

- **Charter:** CH-integrated-browser-marina
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Open a streamed page and let an agent take control.
2. Let the agent hover, click and drag.
3. Repeat on a page of **This computer**.

**Expected:** A pointer with the title of the session moves to each action of the agent.
**Actual:** No pointer appears on either runtime. A check each 150 ms during one action found no pointer element in 12 of 12 samples. Captures after a hover, a click and a press show none.

## Evidence

- `.compozy/tasks/browser-quality/qa/walk-20261224/agent-cursor.png`: after a hover of the agent.
- `.compozy/tasks/browser-quality/qa/walk-20261224/native-agent-control.png`: the same on **This computer**.

## Fix

- **Root cause:** From the code: no production code calls `NotifyPointer`. Only the interface, the two drivers and the popup wrapper contain it. v0.8.16 is the same.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
