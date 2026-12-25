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

- **Root cause:** From the code: `stopNavigation` in `internal/browser/service_navigation_commit.go` requires `NavigationID`. The input schema in `internal/tools/builtin/browser.go` and the CLI do not have it. `skills/compozy/references/browser.md` line 165 gives the instruction. v0.8.16 has no such instruction in the skill, and its tool has no such field.
- **Fix commit:** none
- **Regression test:** none

## Verification

- **Retested:** not retested
- **Result:** none
