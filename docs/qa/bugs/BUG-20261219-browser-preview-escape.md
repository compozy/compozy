# BUG-20261219-browser-preview-escape — Escape leaves the style preview on the page

- **Status:** verified
- **Impact (user-side):** Friction
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Marina
- **Journey Step:** J-integrated-browser, review a live style change
- **Scenarios:** BR-browser-review-style-preview
- **Found:** 2026-12-19 · **Report:** [Integrated Browser](../reports/2026-12-19-integrated-browser.md)

## Summary

The heading keeps the preview color. The editor stays open.

## Reproduction

- **Charter:** CH-integrated-browser-marina · **Tour:** Interrupt Tour
- **Environment:** macOS, Apple silicon, isolated local daemon, en-US

1. Open Annotate on the checkout.
2. Draw two marks, erase one and select the heading.
3. Open Live styles. Change Text color and press Enter.
4. Press Escape without another click.

**Expected:** The editor closes and the heading returns to its original color.

**Actual:** The heading keeps the preview color. The editor stays open.

## Evidence

- `docs/qa/evidence/2026-12-19-integrated-browser/preview-before.png`
- `docs/qa/evidence/2026-12-19-integrated-browser/preview-mark.png`
- `docs/qa/evidence/2026-12-19-integrated-browser/preview-reset.png`

## Fix

Enter blurred the field and left keyboard focus outside the panel. Return focus to the panel when the field applies its value.

## Verification

Commit `059d8cd6f`. The keyboard regression passed. The streamed checkout showed the new color. Escape closed the editor and removed that color from the next frame.
