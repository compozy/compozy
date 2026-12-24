# BUG-20261224-browser-config-set: The scenario tells the reader to set a stream limit with a command that refuses it

- **Status:** fixed, not retested (PR #2539)
- **Impact (user-side):** Friction
- **Severity:** Low · **Priority:** P3
- **Persona Affected:** Iris
- **Journey Step:** J-integrated-browser, limit a remote stream
- **Scenarios:** BR-browser-reconnect-remote-viewer
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

A person follows the scenario and runs `compozy config set browser.remote.max_fps 12`. The command refuses the key.

## Reproduction

- **Charter:** CH-integrated-browser-iris
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. Run `compozy config set browser.remote.max_fps 12`.

**Expected:** The command sets the limit, as step 46 of the scenario says.
**Actual:** The command replies that `config set` does not support the key. It also refuses `browser.render_density` and `browser.stream_max_fps`.

## Evidence

- `internal/config/tool_surface_security.go` keeps the `browser` keys for a manual edit of `config.toml`.

## Fix

- **Root cause:** The scenario and the product do not agree. The restriction seems intentional, so the scenario text is the probable place of the correction.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
