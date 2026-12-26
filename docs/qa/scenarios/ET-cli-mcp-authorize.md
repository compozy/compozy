---
id: ET-cli-mcp-authorize
area: ET
title: Authorize a remote MCP server through the daemon
persona: Ada
journey: J-mcp-authorize-repair
expected: `compozy mcp auth login <name>` prints a live copyable URL, waits for a credential change, and exits successfully only when redacted status is `authenticated` with `token_present=true`; scope and workspace selectors target one exact server definition.
entry_points: compozy mcp auth login <name>; compozy mcp auth login <name> --scope workspace --workspace <id>
qa_status: fail
bug_ids: BUG-20260729-mcp-cli-json-parity; BUG-20260914-mcp-secret-replacement-owner; BUG-20260914-mcp-invalid-definition-repair
fix_status: fixed
retest_status: blocked-decision
fix_commits: 7f3fb64152; 2422a5793; 71fb14665
evidence: /Users/pedronauck/dev/qa-labs/compozy-marketplace-task11-final-20260715-20260716-011529-818379-lab/qa-artifacts/qa/notes/marketplace-agent-parity-final.json; /Users/pedronauck/dev/qa-labs/compozy-marketplace-task11-final-20260715-20260716-011529-818379-lab/qa-artifacts/qa/notes/mcp-oauth-name-segment.json; /Users/pedronauck/dev/qa-labs/compozy-northstar-pay-20260729-021949-664736-lab/qa-artifacts/qa/evidence/023-mcp-catalog-install
last_report: docs/qa/reports/2026-07-30-mcp-2026-catalog-v2.md
overlaps: ET-047; ET-cli-mcp-auth-manual-exchange; ET-cli-mcp-install
---

Planning note: end-to-end authorization timeout semantics remain pending; no bug fix is associated with this scenario.

Added by marketplace Task 04. QA should cover global and two workspace targets with the same
server name, an already-authenticated baseline that must change before success, and a false-success
status with `token_present=false` that must exit non-zero.

QA impact 2026-07-16: the authorization timeout now starts before status/begin and bounds automatic
polling, manual input, and manual exchange; the daemon session expiry may only shorten it.

QA impact 2026-07-17: automatic authorization sends `mode=automatic`; `--manual` sends
`mode=manual`. Confirm the two modes create distinct sessions and preserve scoped targeting.

QA result 2026-07-29: automatic and manual S256 flows, the login alias, confirmed credential change,
bounded timeout, three-scope isolation, presence-only status, targeted logout, durable redaction, and
cleanup passed. Workspace JSON added the CLI-only `resolution_source` field; the scenario remains
failed while the required structural writer TechSpec is pending.

PR636 review retest: use manual and extension MCPs with the same server name across user,
profile, workspace and workspace-profile scopes. A configured secret owned by another cell, or
an access/refresh/DCR/registration token ref, must fail before resolution or authorization begins.
Own configured client secrets, explicit shared refs and environment refs remain usable. Verify
released manual user client-secret refs still resolve their persisted values without exposing them.
Focused auth and real Settings/Vault tests passed; the targeted public retest is recorded below.

PR636 recovery follow-up: BUG-20260914-mcp-invalid-definition-repair is verified on 71fb14665. Steps 145–153 replace the previously invalid credential, read Settings and CLI auth status, restart and read again. Steps 155–161 accept shared/environment refs without deleting shared metadata. These are configuration/ownership observations, not completed external OAuth.

PR636 targeted owner-reference retest passed: rejected foreign/managed replacements preserve the existing secret; invalid definitions remain repairable; own/shared/environment references are accepted. Both 2026-09-14 bugs are verified. The historical qa_status and JSON-parity blocker remain unchanged because the full authorization journey was not rerun.

QA impact 2026-10-31 (#1072): OAuth credentials belong to the scope that declares the effective
definition (workspace profile → workspace → profile → user). With a remote OAuth server declared
only in `~/.compozy/config.toml`: `mcp auth status <name> --scope workspace --workspace <id>` must
show the user record labeled `user (inherited)` (`inherited: true` in JSON);
`mcp auth login|logout <name> --scope workspace --workspace <id>` must fail with a validation error
naming the declaring user scope and must not change the user credential; `compozy__mcp_status` and
`compozy__mcp_auth_status` from a workspace session must report the user record with
`inherited: true`, agree with a ready runtime, and point `repair_paths.login_cli` at the user login.
Declaring the same server in the workspace `.compozy/mcp.json` must switch status and login to an
own workspace record.

QA impact 2026-11-01 (#1113): with default `tools.policy.external_default = "disabled"`, install an
extension declaring a remote OAuth MCP server, enable it in a named profile, and log in once at
`--scope profile --profile <name> --owner extension:<name>`. A new session in that profile must call
the server's tool, and `compozy__mcp_status`/`compozy__mcp_auth_status` must resolve it by name
without an owner. A session started before the login goes from `auth-blocked` to a working call
without a restart. Logout blocks the tool again, and another profile stays `auth-blocked`.

Issue #1305 Gap 1: `compozy mcp auth login <bare-http-name> --manual` must reach discovery
without requiring an authored auth block. Finish against the isolated OAuth fixture and
confirm authenticated/token_present through `mcp auth status`; header-auth remotes remain
ineligible for OAuth and open remotes still work without login.

Gap 1 retest 2026-11-05: the changed bare-remote, header exclusion, header preservation,
and OAuth-toggle branches passed in the isolated daemon lab. See
`docs/qa/reports/2026-11-05-issue-1305-gap1.md`. This does not replace historical coverage or
vendor-consent blockers for unrelated branches in this scenario.

QA impact 2026-11-14 (MCP hot activation spec): `compozy mcp auth login` on a project-file server waiting for approval now refuses with `409 mcp_server_waiting_approval` before any network call. With `--digest <definition_digest>` it records the digest-bound approval first, then begins sign-in; a stale digest fails `mcp_approval_definition_changed` and makes no network request. Re-walk the workspace-scope branch with a committed `.compozy/mcp.json` server (see ET-mcp-project-server-approval).

### Pre-registered remote OAuth (#1839)

Configure the provider's required scopes as individual `auth.scopes` entries, then run
`compozy mcp auth login <name>` and finish consent. With a provider that returns comma-separated
grants, require `compozy mcp auth status <name> -o json` to show `authenticated`, `token_present: true`
and individual grants. Check `compozy mcp check <name> -o json` for `initialized: true` and a positive
`tool_count`, then call a read-only tool from a session. The Slack consent step uses the operator's account.

In an isolated fixture, return HTTP 401 for a stored bearer credential without a refresh token.
Require the check to show `auth_required` and the auth status to show `needs_login`. A new sign-in
restores authenticated status. For a refreshable credential, require `expired` after rejection and
one successful refresh on the next check, even if the stored expiry time is still in the future.
With HTTP 503 or a JSON-RPC error, require `mcp_unreachable` with the redacted upstream cause and an
unchanged authenticated status. Inspect the diagnostic for credential echoes using the fixture only.

### Workspace JSON parity on 2026-12-26

Commit `7f3fb64152` preserves the daemon status record for login, status and logout.
The [September 14 report](../reports/2026-09-14-marketplace-review-public.md) records the repairs for credential ownership and invalid definitions.
The previous journey verdict and retest record remain unchanged.

Use a controlled OAuth server. Run `compozy mcp auth login <name> --scope workspace --workspace <id> -o json`.
Repeat with `status` and `logout` in place of `login`.
Compare each complete redacted record with the corresponding daemon response. Status returns an array.
Reject extra fields such as `resolution_source`. Keep the same workspace and definition owner throughout.

## Status during tool discovery

1. Pause tool discovery for one local test server.
2. Run `compozy mcp auth status -o json` without a server name. Verify that it returns before discovery resumes.
3. Inspect the read request for `compozy mcp allow` without a digest. Verify that it requests `status=cached`.
4. Run `compozy mcp list --compozy-only -o json`. Resume discovery and verify the live tool count.
