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

- The original CLI refusal appears in the [Browser quality report](../reports/2026-12-24-browser-quality.md).

## Fix

[Commit c8c21fe53f](https://github.com/compozy/compozy/commit/c8c21fe53f9c7f628dbff44452436436591a8d86) corrected the [remote viewer walk](../scenarios/BR-browser-reconnect-remote-viewer.md) and the two local CLI settings.
The [Browser settings guide](../../../packages/site/content/docs/browser/settings.mdx) distinguishes local and remote limits.
Use `compozy config set --scope user` for `browser.stream_max_fps` and `browser.render_density`.
On the linked computer, edit `max_fps` under `[browser.remote]` in the user `config.toml`. Run `compozy config reload`.

## Verification

- **Retested:** not retested
- **Result:** none

### Automated evidence on 2026-12-25

[Go tests on v0.8.19](https://github.com/compozy/compozy/actions/runs/51833142555/job/160246549992) passed the [user-scope stream settings case](../../../internal/cli/config_test.go).
`TestConfigCommandsMutateValidateAndInspectTempHome` writes both local settings and checks the refusal of `browser.remote.max_fps`.
The linked viewer still needs a live walk. Repeat steps 44–47 and verify the effective rates after each reconnect.
