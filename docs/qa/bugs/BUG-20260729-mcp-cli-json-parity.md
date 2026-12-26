# BUG-20260729-mcp-cli-json-parity: Workspace MCP CLI JSON diverged from daemon payloads

- **Status:** fixed
- **Impact (user-side):** Trust-Damage
- **Severity:** High · **Priority:** P1
- **Persona Affected:** Ada
- **Journey Step:** Install and authorize one workspace-scoped MCP server through structured planes
- **Scenarios:** ET-cli-mcp-install; ET-cli-mcp-authorize
- **Found:** 2026-07-29 · **Report:** docs/qa/reports/2026-07-28-untested-full.md
- **Origin:** Fresh isolated CLI/HTTP/UDS install and OAuth replay

## Summary

Workspace-scoped `mcp install`, `mcp authorize`, `mcp auth status`, and `mcp auth logout` JSON added
a CLI-only `resolution_source` field. The daemon's HTTP and UDS payloads did not contain that field,
so agents could not reuse one exact structured contract across planes.

## Reproduction

1. Install a curated MCP entry with `--scope workspace --workspace <id> -o json`.
2. Authorize an OAuth MCP definition in the same scope and read or revoke its status as JSON.
3. Compare each complete CLI response with the corresponding daemon-authored contract.

**Expected:** Structured CLI JSON preserves the daemon payload exactly; workspace-discovery
diagnostics are available only through an explicit contract.
**Actual:** Each workspace-resolving command added top-level `resolution_source: "flag"`.

## Evidence

- Install, automatic/manual OAuth, timeout, scope-isolation, redaction, and cleanup assertions:
  `/Users/pedronauck/dev/qa-labs/compozy-northstar-pay-20260729-021949-664736-lab/qa-artifacts/qa/evidence/023-mcp-catalog-install`.

## Fix

- **Root cause:** `writeCommandOutput` routes structured output through `writeJSON`, which augments
  every payload whenever workspace resolution was recorded on the Cobra command. MCP bundles do not
  opt into that field and expose daemon response types as their JSON contract.
- **Original decision on 2026-07-29:** pending structural design. This is the third command family hit by the same generic
  writer behavior in this workstream, so the two-touch rule requires a TechSpec instead of another
  command-local `writeJSONWithoutWorkspaceResolution` patch.
- **Fix commit:** `7f3fb64152`
- **Regression owner:** `internal/cli`; the structural suite must cover MCP install and auth plus the
  existing overview and Marketplace contract-preservation cases.

## Verification

- The July 29 run passed installation, OAuth, scope isolation, timeout, logout, Vault lifecycle and redaction checks.
- The JSON parity fix and the structural TechSpec decision were pending at that time.

### Code and coverage review on 2026-12-26

Commit `7f3fb64152` selected the shared JSON writer that preserves daemon records for MCP installation and authentication.
Commit `7285bf3cd8` removed the `mcp authorize` alias. Commit `d56f88967b` removed the catalog installer.
The supported command is `compozy mcp auth login <name> --scope workspace --workspace <id> -o json`.

The CLI suite in `internal/cli/mcp_auth_test.go` compares the complete login and logout objects and the status array against the daemon records.
It also checks rejection of the retired commands.
The original lab evidence remains above. This review did not repeat the CLI, HTTP and UDS journey.
