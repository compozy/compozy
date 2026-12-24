# BUG-20261224-browser-reload-post: Reload sends a form again on a streamed page, without a question

- **Status:** fixed, not retested, issue #2540
- **Impact (user-side):** Trust-Damage
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, reload the result of a form
- **Scenarios:** BR-browser-guard-navigation
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

A person submits a form on a streamed page, for example an order, and then selects **Reload** on the result. Browser sends the form again and does not ask. The site can create a second order.

## Reproduction

- **Charter:** CH-integrated-browser-bruno
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Open a page with a `POST` form on a streamed tab.
2. Submit the form. The result has the address of the `POST`.
3. Select **Reload** in the toolbar.

**Expected:** Browser loads the address with `GET`, as on **This computer**.
**Actual:** The server receives a second `POST` with the same body in 4 of 4 tries. No question appears. On **This computer**, the server receives one `GET`.

## Evidence

- Request log of the fixture server: `POST /saved note=Buy+milk` two times.
- The run notes of Browser Quality record this as known and unchanged from `main`.

## Fix

- **Root cause:** The streamed driver sent `Page.reload` for every document. Chromium repeated the POST for a form result.
- **Fix commit:** `fix: reload streamed form results with GET`
- **Regression test:** `TestNavigationQueue` covers redirects, frames, pending requests, popups and cached documents. `TestPagePositionChromium` counts requests and checks scroll and history.

## Verification

- **Retested:** not retested
- **Result:** none
