# BUG-20261224-browser-find-highlight: Find shows no highlight on a streamed page

- **Status:** fixed, not retested, issue #2544
- **Impact (user-side):** Friction
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Marina
- **Journey Step:** J-integrated-browser, search in the page
- **Scenarios:** BR-browser-take-control
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

**Find** counts the matches on a streamed page but does not mark them. The operator cannot see where the match is.

## Reproduction

- **Charter:** CH-integrated-browser-marina
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Open a streamed page that contains `apple banana apple`.
2. Select **More**, then **Find on page**, and type `apple`.
3. Press Enter to go to the next match.
4. Scroll the page while the Find bar is open.

**Expected:** The current match has a yellow highlight, as on a page of **This computer**.
**Actual:** The bar shows 1/2 and 2/2. The page has 0 highlight pixels in 3 of 3 tries, also after 11 new frames. The same page on **This computer** has 443 highlight pixels, and 0 after the bar closes.

## Evidence

- `.compozy/tasks/browser-quality/qa/walk-20261224/find-open.png`: 2/2 with no highlight.
- `.compozy/tasks/browser-quality/qa/walk-20261224/find-no-highlight.png`: the page after a scroll with the bar open.

## Fix

- **Root cause:** Find drew only a DevTools overlay. Chromium omits that overlay from streamed pictures.
- **Fix commit:** `fix: mark the active Find match in the streamed browser viewer`
- **Regression test:** `TestBrowserInteractions` covers scroll and isolation. The streamed match case in `browser-window-skeleton.test.tsx` checks the visible SVG mark.

## Verification

- **Retested:** not retested
- **Result:** none
