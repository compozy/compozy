# BUG-20261224-browser-display-scroll: A page on This computer scrolls away when the window goes to a sharper display

- **Status:** fixed, not retested (PR #2539)
- **Impact (user-side):** Friction
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, move the window between displays
- **Scenarios:** BR-browser-move-between-displays
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

A person reads a long page on **This computer** and moves the app from a 1× display to a 2× display. The page shows a different part of the text.

## Reproduction

- **Charter:** CH-integrated-browser-bruno
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Open a long text page on **This computer** in a pane of about 590 × 555 CSS pixels, on the 1× display.
2. Scroll the page to 1000 CSS pixels.
3. Move the app window to the 2× display. The walk used `BrowserWindow.setBounds`.
4. Read `scrollY` in the page.

**Expected:** The page keeps its scroll position.
**Actual:** `scrollY` changes from 1000 to 540 in 4 of 4 moves, without input. A move from 2× to 1× keeps the position.

## Evidence

- `.compozy/tasks/browser-quality/qa/walk-20261224/move-between-displays.json`
- The page gets two `resize` events in the move: 295 × 278, then 590 × 555 CSS pixels. The text wraps again at the half width and the scroll position moves with it.
- The walk did not test a move by a manual drag.

## Fix

- **Root cause:** Not confirmed. The page has a viewport of half its size for a short time while the scale changes. `desktop/src/browser/guest-display.ts` is new after v0.8.16. The walk did not test v0.8.16.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
