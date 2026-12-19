# BUG-20261219-browser-pdf — A streamed PDF blocks page navigation

- **Status:** verified
- **Impact (user-side):** Blocks-Completion
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, read a checkout receipt
- **Scenarios:** BR-browser-use-page-files
- **Found:** 2026-12-19 · **Report:** [Integrated Browser](../reports/2026-12-19-integrated-browser.md)

## Summary

Chromium waited for the intercepted response until the operation timed out. The operator could not read the receipt.

## Reproduction

- **Charter:** CH-integrated-browser-bruno · **Tour:** Multi-Tab Tour
- **Environment:** macOS, Apple silicon, isolated local daemon, en-US

1. Open the local checkout in a headless tab and take control.
2. Navigate to a receipt with an inline PDF response.
3. Select Open. Check the order number, save the file and press Escape.
4. Download a separate text attachment and compare both files with the originals.
5. Repeat the PDF request. Select Settings before you select Open on the notification.

**Expected:** The tab displays the receipt, preserves its bytes and accepts another navigation.

**Actual:** Chromium waited for the intercepted response until the operation timed out. The operator could not read the receipt.

## Evidence

- `docs/qa/evidence/2026-12-19-integrated-browser/pdf-downloaded-error.png`
- `docs/qa/evidence/2026-12-19-integrated-browser/pdf-840-dark.png`
- `docs/qa/evidence/2026-12-19-integrated-browser/pdf-1861-light.png`
- `docs/qa/evidence/2026-12-19-integrated-browser/pdf-downloads.txt`
- `docs/qa/evidence/2026-12-19-integrated-browser/pdf-reveal-light.png`
- `docs/qa/evidence/2026-12-19-integrated-browser/pdf-reveal-dark.png`

## Fix

The daemon now identifies the main frame before navigation. It closes the consumed response with an explicit empty body.
Only the matching loader can complete a captured navigation after Chromium reports an abort.
The Browser offers the existing Files viewer for inline PDFs. Attachments keep the direct Save action.

## Verification

Commit `65d385164` and `bd2e0e282`. The Chromium integration test verified an unrelated abort and the next navigation. The viewer displayed order 817 at both widths in both themes. Both downloads matched.

Commit `fe5e7edb4` focuses the original Browser window before it displays the PDF.
Both the light and dark replays showed receipt 817 after a tab switch. Both saved files matched the source bytes.
