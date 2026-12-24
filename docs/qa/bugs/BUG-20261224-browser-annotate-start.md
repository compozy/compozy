# BUG-20261224-browser-annotate-start: Annotate sometimes does not start or ends at once on a page that did not change

- **Status:** fixed, not retested (PR #2539 and #2548)
- **Impact (user-side):** Friction
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Iris
- **Journey Step:** J-integrated-browser, annotate a page
- **Scenarios:** BR-browser-reconnect-remote-viewer
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

A person clicks **Annotate** on a page that they control. Sometimes the panel does not open. On a slow link, the panel can open and close at once and report that the page changed. The page did not change.

## Reproduction

- **Charter:** CH-integrated-browser-iris
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Open a static page on a streamed browser. Take control.
2. Move the pointer over the page and click **Annotate**.
3. Do it again on a link with 120 ms round trip and 20 Mbit/s.

**Expected:** The annotation panel opens and stays open.
**Actual:** Local link: `POST /annotations/start` returned 409 `browser_control_lost` in 2 of 7 tries, while the owner was the operator. Slow link: the panel closed after about 100 ms with "The page changed. Start another annotation to use your comment." in 2 of 3 tries.

## Evidence

- `.compozy/tasks/browser-quality/qa/walk-20261224/slow-link-annotate.png` shows a try that worked on the slow link.
- The control state named the operator as the owner before and after each 409.

## Fix

- **Root cause:** Probable for the 409, from the code: `internal/browser/annotations.go:145` returns `browser_control_lost` also when the input queue is not empty. A pointer move just before the click can fill the queue. The cause of the early end on the slow link is not known. v0.8.16 has the same start code.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
