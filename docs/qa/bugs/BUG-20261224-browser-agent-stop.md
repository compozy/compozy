# BUG-20261224-browser-agent-stop: An agent cannot stop a navigation or a wait for a local server

- **Status:** fixed, not retested (PR #2548)
- **Impact (user-side):** Functional
- **Severity:** Medium · **Priority:** P2
- **Persona Affected:** Bruno
- **Journey Step:** J-integrated-browser, stop a wait with an agent
- **Scenarios:** BR-browser-open-worktree-server
- **Found:** 2026-12-24 · **Report:** docs/qa/reports/2026-12-24-browser-quality.md

## Summary

The official skill tells an agent to use Stop with the current navigation ID. The native tool and the CLI have no field for that ID, so Stop always fails.

## Reproduction

- **Charter:** CH-integrated-browser-bruno
- **Environment:** Packaged macOS E2E app of `12e07d374`, desktop, local, en-US

1. As an agent, open the address of a local server that does not run.
2. Send `compozy__browser_navigate` with `direction: "stop"`.
3. Add `navigation_id` with the ID from `compozy__browser_get`.
4. Read `compozy browser navigate --help`.

**Expected:** The agent can stop the wait and the navigation.
**Actual:** Without the ID, the tool returns `invalid_request`, 2 of 2. With the ID, it returns `schema_invalid`, 1 of 1. The CLI has no flag for the ID. The agent can only close the tab or open another address.

## Evidence

- The replies are in the report, block 7.

## Fix

The original agent instructions described a service operation. The [native tool](../../../internal/tools/builtin/browser.go) and [CLI](../../../internal/cli/browser.go) do not accept `navigation_id`.

[Commit 017e5b79a8](https://github.com/compozy/compozy/commit/017e5b79a85731243106700cce75b11df29bdc1e) corrected the [Browser instructions](../../../skills/compozy/references/browser.md#local-server-and-certificate-failures).
The operator can select **Stop**. An agent can open another address or close its tab.

## Verification

- **Retested:** not retested
- **Result:** none

### Automated evidence on 2026-12-25

[Go integration on v0.8.19](https://github.com/compozy/compozy/actions/runs/51833142555/job/160246550504) passed the [local server retry case](../../../internal/browser/service_integration_test.go).
`TestLocalServerNavigation` passes the current navigation ID directly to the Go service after the load. It verifies a single page load.

The [operator and agent walk](../scenarios/BR-browser-open-worktree-server.md) still needs a packaged app.
Test **Stop** in the operator UI. Test a new address and tab closure through the native tool.
