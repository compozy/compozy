# BUG-20261224-browser-cert-navigate-ok: Navigate reports success for a page that a certificate blocked

- **Status:** fixed, not retested (PR #2548)
- **Impact (user-side):** Functional
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, open an HTTPS server with an agent
- **Scenarios:** BR-browser-open-worktree-server
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

An agent sends `compozy__browser_navigate` to a server with an untrusted certificate. The reply has HTTP 200, an empty `load_error`, and the address and the title of the previous page. The agent has no sign that the navigation failed.

## Reproduction

- **Charter:** CH-integrated-browser-bruno
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. As an agent, open a page that loads and keep control.
2. Send `compozy__browser_navigate` with the address of an HTTPS server that has a self-signed certificate.
3. Compare the reply with `compozy__browser_get`.

**Expected:** The reply reports the failure in `load_error`, as it does for an unknown name and a refused connection.
**Actual:** The reply is `http_status: 200`, `load_error: ""` and the previous address, 4 of 4 as an agent. The operator API gives the same empty error, 1 of 1. `compozy__browser_get` has `net::ERR_CERT_AUTHORITY_INVALID`. The error of `compozy__browser_open` is correct.

## Evidence

- The replies are in the report, block 7. The walk made no capture, because this is an API reply.

## Fix

- **Root cause:** Probable, from the code: Browser cancels the request, Chromium reports `ERR_ABORTED`, and `Navigate` in `internal/browser/service_navigation_commit.go` handles an aborted navigation as a download or a 204. The certificate card is new after v0.8.16. The walk did not test that version.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
