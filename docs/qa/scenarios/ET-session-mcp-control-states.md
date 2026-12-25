---
id: ET-session-mcp-control-states
area: ET
title: The session composer MCP control shows ready, sign-in, approval and limited-by-parent states
persona: Nia
journey:
expected: The composer's icon-only "MCP servers" control sits last in the tool group, names the usable count, attention and pending change in its accessible name and tooltip, shows a top dot on attention and an independent bottom dot on pending change, and its popover shows CompozyOS rows (Ready · N tools, Needs sign-in + Sign in, Waiting for approval + Allow, Couldn't connect), the runtime section read-only with Manage in Settings, and a collapsed "Not available in this session" group in a narrowed child session.
entry_points: session composer MCP control (mcpControl slot); GET /api/workspaces/{ws}/sessions/{id}/mcp; session.mcp_changed
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-mcp-signin-from-session-control; ET-mcp-project-server-approval
---

Covers E2E-009 (US-010; `_uiux.md` S3/S4). Depends on S8 (composer control and transcript line).

Lab: `eng-qa-bootstrap` isolated lab (unique `COMPOZY_HOME`, ports and socket), built from the
integrated `feat/mcp-hot-activation` head, default `tools.policy.external_default = "disabled"`, real
provider CLIs signed in through the lab's provider homes. Echo fixture: a Streamable HTTP or stdio MCP
server exposing an `echo` tool (for example `npx -y @modelcontextprotocol/server-everything`).
Capture every command with timestamp and output, plus a screenshot of each Web state named below.

Backend regression prerequisite: in the default profile, both a User session and a project session
must expose their MCP inventory. `GET /api/workspaces/{ws}/sessions/{id}` returns 200 with
`mcp_summary` for the project session; reading MCP state must not request the reserved default profile
as a profile-scoped Settings overlay. The canonical real-daemon check is
`TestDaemonSessionMCPReadSurfaces`; `TestSessionMCPReadModel` covers both scope selectors.

Repeat the session-detail and `/mcp` reads with a custom ACP provider (the isolated `acpmock`
provider is the automated fixture), with a configured CompozyOS MCP source, before and after its
first prompt. Both return 200, session detail
includes `mcp_summary`, and the MCP runtime section has an empty server list with the provider ID as
its display name. Unsupported or empty session provider identity must not scan another runtime's
native files. Explicit unknown runtime filters on the Settings inventory route still fail validation.
The custom-provider branch of `TestDaemonSessionMCPReadSurfaces` verifies the HTTP behavior with a
real daemon and ACP process; `TestRuntimeMCPStartup` and `TestMCPReadSnapshotCatalogChanges` cover the
empty identity and configured native-runtime alias boundaries.

For a known native runtime, compare its session inventory with Settings and copy one native server
from the session popover. Restart the isolated daemon with the same `COMPOZY_HOME`: the definition
digest must stay equal to the listed source, copying must still succeed, and the unchanged native
configuration must not acquire a pending-reload marker. Session managers consume the daemon's keyed
inventory; missing inventory wiring must fail instead of generating a new identity. The keyed
identity boundary is covered by `TestRuntimeMCPStartup`.

Steps:

1. Session with: echo (ready), an OAuth server not signed in, the waiting `sentry` project fixture,
   and a broken stdio server. Open the control with Enter; Tab reaches every row action.
   Screenshot each state: Ready · N tools; Needs sign-in; Waiting for approval; Couldn't connect.
2. Add a server: the trigger shows the pending dot and the header "Applies on your next message"
   without reopening (driven by `session.mcp_changed`). Send a message to apply the change; after its
   terminal output, immediately send another. Both messages complete normally, the reload outcome
   remains in the durable session log, and the second message is not refused as already in progress.
   Make the coding agent fail to start at the next message's reload (the transcript shows "Couldn't
   start … with the new MCP servers") without ever opening the popover: the closed trigger shows the
   top dot and its name and tooltip include "couldn't start with the new servers". Remove the cause
   and send again; once the reload applies, the closed trigger drops the dot and that phrase without
   opening the popover.
3. Spawn a child narrowed to `compozy` only; its control lists echo/sentry under "Not available in
   this session" with "Limited by the parent session", collapsed by default.
4. Runtime section: "Loaded by Claude Code" rows and "Manage in Settings"; with runtime_mcp off,
   "Off in CompozyOS sessions".
5. Light and dark screenshots compared with draft `web/src/drafts/session-mcp-control/`.

Pass: every listed state renders with its text label (never color alone).

src: .compozy/tasks/mcp-extension-hot-activation/_tests.md

## MCP redesign check coverage

After integrating the backend and composer slices, inspect a waiting row's command/args or URL,
`source.kind` and `source.path`, and `approval.reason`/`approval.definition_digest`. Confirm the
approval request uses the row's scope, workspace and profile. Preview URL userinfo must be absent,
all query values masked, and secret-bearing arguments redacted. Ready, failed, sign-in and restricted
rows omit command/args/URL/source.path; app-token reads omit previews in every state.
Include arguments `--token opaque-credential` and `--password "two words"`: both values must be
redacted without changing the other argument boundaries.
No discovery may occur while waiting or while sign-in is required.
For an inherited signed-out server, sign-in must target its declaring scope.

Break one admitted server, trigger failure, then restore it and run
`compozy session mcp check <id> <name> --owner <owner> -o json` (or the row's Check again action).
Only that owner-qualified server is discovered, including while its breaker is marked dead.
A failed check retains last-known-good descriptors and records failure. A caller-canceled check
retains the last working availability without recording a source failure; a successful check
must perform tools/list even with a warm cache. Hold an older discovery open, complete a check, then
release the older discovery: its result must not replace the newer check or its executor cache.
Also start the check first, finish an ordinary discovery while it is pending, then finish the check:
the explicit check must own the final tools and projection. Changed summaries publish
`session.mcp_changed` so the composer dot updates without a reload.
Repeat via `compozy mcp check <name> --scope workspace --workspace <ws> -o json`; check a non-default
profile and verify only that profile's breaker state changes.
The response refreshes its tools; pending activation stays `applies_next_message` until the next
message. The agent runtime is not restarted by Check again. Repeat with a restricted server and
confirm no discovery, and with an unknown owner and confirm 404 without discovery.

Backend focused coverage: `TestSessionMCPReadModel`, `TestSessionMCPDetailAndScope`,
`TestSessionMCPCommand`, and `TestServicePermanentFailureRecovery`. Integrated Web walk remains
pending until the frontend slices are integrated.

QA impact 2026-11-16 (MCP redesign S5): the popover is redesigned. Header: faint plug icon,
"MCP servers", "Updates on your next message" (info dot) while a change is pending and the last
reload did not fail, "May be out of date" after a failed reread, and a gear that opens Settings ›
MCP servers (replaces the "Manage in Settings" footer). No "CompozyOS" section label: server rows
sit under the header, rows that need you first. Vocabulary: ready rows show "N tools";
`applies_next_message` shows an info dot and "Next message"; `needs_sign_in` → "Sign in";
`waiting_approval` → "Review" (opens the "Allow <server>?" panel beside the row);
`failed` → "Not working ›" (opens "<server> isn't working" with suggestions, "What the server
said", "Open in Settings" and "Check again"); a narrowed child session folds its rows under
"Off in this session (N)", each reading "Off". The runtime section is a closed-by-default row with
the provider logo, "<runtime>'s own servers" and a count (or "Off"); opened, it lists rows plus
"<runtime> loads these by itself. Change them in <runtime>." or, with `runtime_mcp` off, "Turned
off for CompozyOS sessions. Turn them on in Settings." A failed reload shows the warning alert and
no "Updates on your next message". Compare screenshots with draft
`web/src/drafts/mcp-composer-redesign/` (states proposed, runtime-open, issue, allow, limited,
runtime-off, reload-failed, stale, loading). Check again from the composer posts the session check
route and the row/panel update in place; a server that still fails keeps the panel open with
"Still not working after the check." Every way into Settings (the gear, a panel's "Open in
Settings", an Allow or Sign in that cannot resolve its definition) closes the popover first: after
Settings opens, no MCP popover remains on screen, detached at the top-left corner or anywhere else.

QA impact 2026-11-17 (#1794, daemon CPU hot paths):
Session details reuse a current MCP summary. Declarations, approvals, auth revisions, runtime identity and pending reloads invalidate or refresh it within the existing poll bound; triage/instance inputs without complete revisions remain synchronous. The targeted Settings-to-hosted-MCP probe covers approval publication without restart.
See [targeted runtime evidence](../reports/2026-11-17-daemon-cpu-hot-paths.md).

QA impact 2026-11-18 ([#1850](https://github.com/compozy/compozy/issues/1850))

For providers that reload their tool list, send the next message after background discovery
finds callable tools. Compare the HTTP, native tool and CLI lists after that activation.

Start a session with four ready fixture servers and one server held during discovery. Confirm the
prompt is accepted, the pending or failed row names the held server, and the ready tools remain
available. Release it and confirm the catalog updates.

For #1850, turn one of two ready fixture servers off in Settings. In the same open session, the
MCP list keeps both rows. The off row shows **Off** and **Turned off in CompozyOS**, has zero tools,
and offers no repair action. The other row stays usable. An explicit session check returns the off
row without any requests to its fixture.
See the [off-switch walk](../reports/2026-11-18-mcp-server-off-switch.md).

## OAuth access token renewal (#2092)

Use an authorized remote OAuth fixture with callable tools. Expire its access token and keep its
refresh token. Hold the OAuth response and open the composer MCP control. The read completes while
the response is pending. The row keeps its tool count and offers no **Sign in** action.

Release the response. Confirm the next status read reports `authenticated` and the fixture received
one refresh grant. Repeat with an expired token that has no refresh token. The row shows **Sign in**.

## Bare HTTP OAuth sign-in projection

Configure a bare HTTP MCP server in `~/.compozy/mcp.json` (no `auth` block, no headers, and no row
in `mcp_auth_tokens`) whose remote answers HTTP `401` requiring OAuth. Confirm `compozy__session_mcp_list`,
`GET /api/workspaces/{ws}/sessions/{id}/mcp`, and the composer MCP popover project the row as
`needs_sign_in` with the warning dot and **Sign in** action opening the sign-in panel (never a red
dot, **Not working**, or `<server> isn't working` with `"Tool discovery failed"`).

Repeat with a static-header HTTP server returning HTTP `401` (bad API key) and an unreachable or
broken server: both remain `failed` (**Not working** opening `<server> isn't working`).

In a narrow composer, check stale and pending server changes. Read the full update timing note and reach Manage and the final server row in a short window.

### Recovery advice in the composer

1. Keep a server authenticated. Make its tool list exceed the response size limit.
2. Open Not working. Check that the panel recommends fewer tools per page and omits key advice.
3. Check again with an unreachable server. Verify that the advice changes with the current failure.
4. Reject a static key. Check that only the authentication failure shows key advice.
5. Let a tool call time out. Verify timeout advice when you open its status from the composer.

## First read after restart

1. Suppress an unreachable HTTP server and a server that rejected authentication without OAuth.
2. Restart the daemon before the next probe. Open the session MCP panel.
3. Confirm that the first row shows network advice. Confirm that the second row still reports rejected authentication.
4. Confirm that no discovery request occurred during the read. Restore credentials and verify that recovery can start.

## Rereads during a long turn

QA impact 2026-12-24: the control rereads the server list once for each MCP change. It does not
reread the list for each update of the reply.

1. Start a turn that streams for more than one minute. Open the browser network panel.
2. Change one MCP server of the session during the turn. The control shows the pending change, and
   the panel records one read of `/mcp` for this change.
3. Let the reply continue. The panel records no canceled read of `/mcp`.
4. Change the server again in the same turn. The panel records one more read, and the control shows
   the new state.

Not walked yet. Automated: `use-session-live-tail.test.tsx`.
