# BUG-20261224-browser-cert-empty-card: The certificate card of another host shows empty fields and the year 1

- **Status:** fixed, not retested (PR #2548)
- **Impact (user-side):** Visual
- **Severity:** Low · **Priority:** P3
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, open a site with an untrusted certificate
- **Scenarios:** BR-browser-open-worktree-server
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

A streamed tab opens a site on another host with an untrusted certificate. The card shows **Site**, **Issuer** and **Fingerprint** without a value, and **Expires** with "Dec 31, 1".

## Reproduction

- **Charter:** CH-integrated-browser-bruno
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Open a streamed tab.
2. Open an HTTPS address that is not `localhost` and has a self-signed certificate.

**Expected:** The card shows the values of the certificate, or it does not show the rows.
**Actual:** The rows have no value and the date is "Dec 31, 1", 1 of 1. The card correctly has no **Trust and open**. On **This computer**, the same site shows all the values.

## Evidence

- `.compozy/tasks/browser-quality/qa/walk-20261224/cert-other-host-stream.png`: the streamed card.
- `.compozy/tasks/browser-quality/qa/walk-20261224/cert-other-host-native.png`: the same site on **This computer**.

## Fix

- **Root cause:** From the code: `inspectCertificate` in `internal/browser/service_certificate.go` reads the certificate only for a loopback host. For other hosts it stores an empty `CertificateDetails`, and the card shows it. The card is new after v0.8.16.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
