---
id: ET-mcp-oauth-refresh-ended-grant
area: ET
title: MCP OAuth renewal stops when the provider ends the sign-in and says why
persona: Bruno
journey: J-mcp-authorize-repair
expected: A refresh rejected with a non-transient 4xx stops retrying (immediately for invalid_grant/revoked/invalid_client/unauthorized_client, after 8 consecutive rejections for any other 4xx OAuth error code; a 4xx without an OAuth code keeps retrying) and reports needs_login. CLI status, compozy__mcp_auth_status, Settings → MCP servers and the extension diagnostic show the HTTP status and OAuth code of the last failure; 5xx/408/429/temporarily_unavailable/server_error keep retrying with status expired and the same record; no token or error_description reaches logs or status.
entry_points: compozy mcp auth status; compozy__mcp_auth_status; web `/settings/mcp`; extension diagnostics; daemon log `mcp.auth.refresh_failed`
qa_status: untested
bug_ids: 2127
fix_status: fixed
retest_status: pending
fix_commits: pending
evidence: pending
last_report: none
overlaps: ET-web-mcp-authorize; ET-cli-mcp-authorize; ET-web-mcp-status-matrix; ET-api-mcp-oauth-endpoints
---

story: As a builder whose remote MCP provider caps a sign-in at a fixed lifetime, I see that the provider ended it and that a new sign-in is needed, instead of a daemon that retries forever behind "Sign-in expired".

## Setup

1. Isolated QA lab (`eng-qa-bootstrap`) with a fake OAuth issuer whose token endpoint can switch between: success with rotating refresh tokens and `expires_in: 60`; `400 {"error":"token_inactive","error_description":"<secret text>"}`; `503 {"error":"server_error"}`; `403` with an HTML body.
2. A pre-registered OAuth HTTP MCP server pointing at that issuer, signed in through `compozy mcp auth login`.

## Steps and expected results

1. Switch the token endpoint to `503 server_error`, wait past expiry. `compozy mcp auth status <server> -o json` reports `expired`, `token_present=true`, `last_refresh_failure.http_status=503`, `oauth_error=server_error`, `grant_rejected=false`, and growing `attempts`. The diagnostic reads `renewal failed (HTTP 503 server_error); retrying`. The daemon keeps retrying past 8 attempts.
2. Switch back to success. The next renewal clears `last_refresh_failure` and status returns to `authenticated`.
3. Switch to `400 token_inactive`. After 8 consecutive failures (about two minutes), status is `needs_login`, `token_present=false`, `last_refresh_failure.grant_rejected=true`, diagnostic `the provider ended this sign-in (HTTP 400 token_inactive); sign in again`. Retries stop: the issuer receives no further refresh requests.
4. `compozy__mcp_auth_status` from a session returns the same `last_refresh_failure`.
5. Settings → MCP servers row reads **Sign-in ended** with "The provider ended this sign-in (HTTP 400 token_inactive). Sign in again." and a **Reauthorize** action. Reauthorize completes and clears the record.
6. For an extension-owned server, the extension diagnostics show `extension_mcp_server_unhealthy` naming the same status and code after a tool call or discovery.
7. Repeat step 3 with the HTML `403` (a proxy or captive-portal page): class `invalid_response`, `http_status=403`, no `oauth_error`, `grant_rejected=false`. The grant does not end after 8 or more failures; the token stays and retries continue. Switching back to success renews normally.
8. Return `400 invalid_grant`: the grant ends on the first failure.
9. Search the daemon log for `mcp.auth.refresh_failed`: entries carry `cause_class`, `http_status`, `oauth_error`, `grant_rejected` and `attempt`, never token material or `<secret text>`.

## Notes

The record lives in daemon memory; after a daemon restart status still reads `needs_login` but without `last_refresh_failure`. A proactive notification on the transition is not part of this change (no session-independent operator notification surface exists).
