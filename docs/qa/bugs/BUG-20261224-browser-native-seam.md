# BUG-20261224-browser-native-seam: The split line beside a page on This computer does not move from its visible center

- **Status:** fixed, not retested (PR #2539)
- **Impact (user-side):** Friction
- **Severity:** Low · **Priority:** P3
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, resize a Browser split
- **Scenarios:** BR-browser-move-between-displays
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

A person drags the line between two Browser panes. When the pane on the right shows a page on **This computer**, a drag from the visible line does nothing.

## Reproduction

- **Charter:** CH-integrated-browser-bruno
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Split the Browser window. Show a page on **This computer** in one of the panes.
2. Drag the center of the line between the panes, at the height of the page.
3. Drag again from the free side of the line, and then from the line at the height of the window head.

**Expected:** The line follows the pointer from each point of its 12-pixel target.
**Actual:** The drag from the center moves the line 0 pixels. The native page covers 6 to 7 pixels of the target. A drag from the free side or from the window head moves it 60 pixels. The arrow keys also move it.

## Evidence

- Measured element bounds of the page and of the line in the lab.

## Fix

- **Root cause:** Not confirmed. The bounds of the native page overlap the target of the line.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
