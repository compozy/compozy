# BUG-20261224-browser-wake-stop-blank: Stop during the wake of a desktop page loses the saved address

- **Status:** fixed, not retested (PR #2548)
- **Impact (user-side):** Data-Loss
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, open a sleeping tab
- **Scenarios:** BR-browser-restore-window
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

A sleeping page of **This computer** wakes and its server does not reply. The operator selects **Stop**. The tab then shows `about:blank`, and **Reload** loads `about:blank`. The saved address is no longer in the address field.

## Reproduction

- **Charter:** CH-integrated-browser-bruno
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Open a page on **This computer** and restart the app, or let the page sleep.
2. Make the server accept the connection and never reply.
3. Select the tab. Select **Stop**.
4. Select **Reload**.

**Expected:** Loading ends. The tab keeps its address, so that **Reload** can try it again.
**Actual:** Loading ends, but the address becomes `about:blank`. 3 of 3. **Reload** sends no request to the server.

## Evidence

- `.compozy/tasks/browser-quality/qa/walk-20261224/native-wake-stop.png`: the tab after **Stop**.

## Fix

- **Root cause:** Probable: `RestorePage` of the guest has not committed a document when Browser sends `Page.stopLoading`. The tab then takes the address of the empty guest document. The restore of the page position is new after v0.8.16. The walk did not test that version.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
