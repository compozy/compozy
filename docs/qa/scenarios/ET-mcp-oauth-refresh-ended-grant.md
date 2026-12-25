---
id: ET-mcp-oauth-refresh-ended-grant
area: ET
title: MCP OAuth renewal stops when the provider ends the sign-in and says why
persona: Bruno
journey: J-mcp-authorize-repair
expected: A refresh rejected with a non-transient 4xx stops retrying (immediately for invalid_grant/revoked/invalid_client/unauthorized_client, after 8 consecutive rejections for any other 4xx OAuth error code; a 4xx without an OAuth code keeps retrying) and reports needs_login. CLI status, compozy__mcp_auth_status, Settings → MCP servers and the extension diagnostic show the HTTP status and OAuth code of the last failure; 5xx/408/429/temporarily_unavailable/server_error keep retrying with status expired and the same record; no token or error_description reaches logs or status.
entry_points: compozy mcp auth status; compozy__mcp_auth_status; web `/settings/mcp`; extension diagnostics; daemon log `mcp.auth.refresh_failed`
qa_status: partial
bug_ids: 2127
fix_status: fixed
retest_status: pass
fix_commits: 887cb29ff..6eaea6eea (PR #2140)
evidence: PR #2140 body (Settings screenshots at fork pr-evidence 140a3d5a9, 2140/6eaea6eea)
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

## Operator notice (#2141)

1. Connect the desktop with attention notifications enabled and no agent session running. Trigger a background renewal that receives `400 invalid_grant`. Expect one unread bell item under **Needs you**: title "{server} sign-in ended", line "Sign in again · HTTP 400 invalid_grant", the unplugged warning mark and its time. With the app in front, expect one toast with the same title and "The provider ended this sign-in (HTTP 400 invalid_grant). Sign in again."; an extension-owned server adds "From {extension}". With the app in the background, expect one system notification with the same words. Check that the provider's description and the token are absent from every channel.
2. Read auth status repeatedly and reconnect the desktop. Expect no second toast or system notification. Restart the daemon with the item unread. Expect the same bell item and `last_refresh_failure`, with no notification replay. Acknowledge the item with its check button and restart again. Expect it to stay read.
3. Select the bell row. Expect the bell to close and Settings → MCP servers to open with the search set to the server name and the exact row open (its detail below it), with **Reauthorize** on the row. Select the name again and expect the detail to close and stay closed. Repeat from the toast and from the system notification. Add the same server name in another scope or owner (for example a manual server beside an extension server), reject one grant, and check that the notice selects the rejected grant's owner and scope, not its sibling. For a workspace grant, expect the **Project** lane on that project. Select a different row, reject the same grant again, and open the new notice. Expect the page to return to the rejected grant's row. Reopening the same notice keeps your own selection.
4. Complete a new sign-in. Expect the previous bell item to clear. Reject the new grant and expect a new bell item and one new notification. Log out and check that the bell item and status reason clear.
5. Repeat for a muted workspace. Expect `needs_login` and the rejection reason in Settings, with no bell item, toast, sound or system notification. Repeat with `503 server_error` in an unmuted workspace and check that retries continue without a notice.

Web coverage: bell row mapping (`use-os-attention`), stream routing (`use-session-catalog-streams`), once-per-occurrence and mute policy (`attention-delivery`), row selection target (`use-menubar-attention-selection`) and Settings row selection (`-mcp-settings-page`). Stories: `AttentionBellContract/McpSignInEnded`, `AttentionToast/McpSignInEnded`, `McpServers/SignInNoticeTarget`.

## QA run 2026-12-02 (PR #2140, head 6eaea6eea)

Isolated targeted lab (CLI, API, Web) with a fake OAuth issuer and a 60 s access token; strict audit passed and teardown was clean.

- Steps 1-5 and 7-9: PASS. The grant ended on exactly the 8th consecutive `token_inactive` rejection, after earlier 503 and HTML 403 answers had not counted; ten consecutive HTML 403 answers kept the token; `invalid_grant` ended it on the first failure; recovery and Reauthorize cleared the record; 35 `mcp.auth.refresh_failed` lines carried the new fields and no token or description text.
- Step 6: PARTIAL. Runtime status on a manual server carried the executor message that feeds `extension_mcp_server_unhealthy`; an extension-owned server was not walked because it needs a built SDK extension with a pre-registered OAuth client.
- Lab notes: the bootstrap leaves `mcp.oauth.redirect_uri` at the default port 2123, so a lab login reaches the operator daemon's callback until the lab config overrides it; runtime MCP inventory reads agent config files under the operator HOME.
