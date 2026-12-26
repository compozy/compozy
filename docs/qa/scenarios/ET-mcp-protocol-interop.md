---
id: ET-mcp-protocol-interop
area: ET
title: Interoperate with MCP 2026 peers without transport leakage
persona: Ada
journey: J-mcp-protocol-interop
expected: An unmodified official-SDK client uses Compozy over stdio or Streamable HTTP at 2026-07-28, negotiates 2025-11-25 only through the SDK, sees cacheScope=private and ttlMs on tool discovery, and receives typed errors for unsupported capabilities without SSE or cross-target authorization/cache leakage.
entry_points: official-SDK MCP stdio client spawning compozy mcp serve; official-SDK Streamable HTTP client; MCP status read
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: docs/qa/reports/2026-07-30-mcp-2026-catalog-v2.md
last_report: docs/qa/reports/2026-07-30-mcp-2026-catalog-v2.md
overlaps: ET-workspace-host-api-mcp; ET-compozy-native-tool-invocation
---

Skipped in the 2026-07-30 MCP 2026/catalog-v2 closeout: modern and SDK-negotiated legacy transports were observed, but cache isolation and unsupported-capability probes were not retained.

MCP 2026/catalog v2 planning flag. The future isolated walk must use the shared official-SDK
fixture profiles for modern, negotiated legacy, stateless HTTP, and unsupported-capability paths;
it must not use a compatibility shim or an SSE fallback.

Hosted-provider late discovery regression (#1120): after a managed provider has completed its first
`tools/list`, finish discovery of a trusted MCP source. Require the hosted server to advertise
`tools.listChanged`, emit `notifications/tools/list_changed`, and return the late tools on the next
list. Call a late tool through the provider. Cover the provider's `2025-06-18` protocol as well as
modern subscribed clients; cache hints alone cannot refresh legacy clients. Replay identical
projection snapshots across fallback refreshes and require no additional change notifications.
Keep the provider connected and preserve session/workspace policy filtering.

Budgeted variant (#1869): on the Claude provider's negotiated stdio protocol, capture the initial
and refreshed `tools/list` payloads around search, list, and info calls. Verify each newly registered
tool triggers `notifications/tools/list_changed` and retains its real name, schema, and annotations.
Confirm Claude can load the selected schema with its ToolSearch after the refresh and call the tool
against the upstream server in the same turn. With the threshold set to zero, compare the list bytes
with the full-list baseline.

Repeat with a discovery result retained as an artifact and with a discovery ahead of the next
projection. Confirm the callable names become usable once the refreshed list is delivered. Delay
the last page of a refresh past the discovery wait and confirm the result reports that the catalog
is refreshing. Complete the page sequence and call the tool by its real name.

Targeted verification 2026-11-01: the existing hosted proxy suite exercises real MCP protocol pipes,
checks notification delivery and refreshed discovery for modern and provider legacy clients, and
checks silence on repeated snapshots (including a new digest with identical descriptors).
The prior broader interoperability scenario remains skipped; these focused checks do not establish
its HTTP isolation or unsupported-capability outcomes.

For a large hosted projection, configure two read-only MCP sources with 35 and 79 tools and delay
upstream discovery. Require complete operator and session projections with discovery work bounded
by the number of sources, rather than multiplied by the tool count. Withdraw one source's auth
and require its tools to disappear from hosted discovery on the next refresh. Availability batching
is request-local: it must not retain authorization or descriptors across refreshes or workspaces.

A direct Claude ACP adapter 0.99.1 probe completed the early tool call, then discovered and called
a tool registered only after that first call, returning `LATE_TOOL_REACHED`. The probe used the
production hosted proxy over stdio and a synthetic daemon-client boundary; it does not reproduce
the reporter's remote services or establish that their original environment is repaired.

The delayed-server race probe returned all 114 tools in 0.76 s for the operator and 0.73 s for the
session; failing the 79-tool source retained all 35 healthy tools. Before batching, the same
operator list took 36.04 s. These synthetic upstreams establish the repeated-discovery defect;
they do not identify the cause in the reporter's original services.

Issue #1334 targeted coverage also owns the configuration-to-provider seam: user and profile
`mcp.json` declarations must reach the runtime catalog in their declaring scope. Ready sources
must be present on the first provider list, and an OAuth transition must update an already-open
session. Test subscribed modern clients and provider legacy clients. For Codex versions that do
not re-list on notifications, require a turn-boundary reload only after the old native writer has
exited; the logical session and native history remain usable. Do not count a new logical session
or a registry-only tool-info response as proof of provider access.

The #1334 turn-boundary adapter also covers hosted providers other than the Claude bridge and
direct stdio sidecars with hosted MCP disabled. Edit the sidecar command, then remove its
configuration; verify the next turn receives the new payload and retains the logical/native
session identity. Verify that delegated direct sidecars are filtered by the child's server
allowlist. Remote HTTP/OAuth use hosted mode; direct ACP mode currently supports stdio only.
Include authored root ceilings and explicit native-only child tool overrides: config refresh
must preserve those restrictions. Edit and delete personal-profile and workspace-profile files
outside Settings and verify catalog publication changes without a daemon restart.

### Remote tool names outside the canonical ID grammar

For #1839, add a pre-registered OAuth Streamable HTTP peer that negotiates `2025-06-18`. Require
the same bound bearer credential on initialize and `tools/list`, verify the negotiated version in
`compozy mcp check <name> -o json`, and call a discovered read-only tool. The inbound CompozyOS
contract still advertises `2026-07-28` and `2025-11-25`.

In an isolated daemon, point a manual Streamable HTTP definition at a local fake that lists
`_dd_gff`, `dd_gff`, `echo`, an over-length name, and two legacy aliases such as
`Search.Read` and `search_read`. Check the server through `compozy mcp check <name> -o json`.
Require a ready probe with three unambiguous tools and a diagnostic for skipped entries.
Search for the canonical IDs and invoke the encoded and ordinary tools by ID. Require the fake
server to receive each original name in `tools/call`. The two legacy aliases must remain
unavailable through their shared ID.

Then add `" spaced_tool "` to the fixture. On legacy Streamable HTTP, require the padded name to
round-trip unchanged and the ready probe to count it. On Streamable HTTP 2026-07-28, require the
probe to skip it with a diagnostic mentioning the `Mcp-Name` header and keep the other tools usable.

### Failure isolation across providers (#2002)

In an isolated daemon with two healthy MCP servers, add a third manual Streamable HTTP fake that
publishes a tool whose input schema uses an unsupported `type`. Require that server alone to report
failed in `compozy mcp list` and the session MCP panel, while `compozy tool invoke` of
`compozy__tool_info`, `compozy__mcp_list` and `compozy__logs` succeeds, new sessions start with a
generated title, and both healthy servers' tools stay callable from a session. Repeat with the fake
returning a transport error, and with an extension provider whose listing fails. Then fix the fake
and require its tools to return on the next refresh, without a daemon restart.

### Boolean subschemas and tuples (#2001)

In an isolated daemon, point a manual Streamable HTTP definition at a local fake whose tool input
schema uses JSON Schema boolean subschemas: `"items": true` inside a nested `anyOf` branch and a
property declared as `false`. Require `compozy mcp check <name> -o json` to report a ready probe
that counts the tool. Invoke it with arbitrary array items, then with the `false` property set, and
require `tool_invalid_input` / `schema_invalid` only for the second call. Add a Zod tuple argument
(`prefixItems` with `items: false`, as `z.toJSONSchema` emits it) and its draft-07 form (`items`
array with `additionalItems: false`). Require a matching two-element tuple to pass and an extra
element or a wrong positional type to fail.

### Large tools/list responses

In an isolated daemon, point a manual Streamable HTTP definition at a local fake whose single
`tools/list` page is larger than 1 MiB, for example 300 tools with 5 KB descriptions. Require
`compozy mcp check <name> -o json` to report a ready probe that counts every tool. Require the
session MCP panel to show the server as ready with that tool count. Invoke one of its tools by ID.
OAuth metadata and token responses keep their separate 1 MiB cap.

### Remote server state between two calls

QA impact 2026-12-24 (MCP calls): new section, not walked. In an isolated daemon, declare a local Streamable HTTP
fixture that negotiates `2025-11-25`, gives an `Mcp-Session-Id` and counts the calls of each MCP session. Call its
tool two times from one CompozyOS session. Require the counts 1 and 2. Call it from a second CompozyOS session and
require 1. Restart the fixture and call it again from the first session: require one successful result with count
1, and one tool run in the fixture log. Stop the first session and require one `DELETE` for its MCP session.

### Local tools and schema choices

Connect a stdio server for each protocol version `2025-06-18`, `2025-03-26`, and `2024-11-05`.
List its tools and call one tool for each version. Require an error for an unknown version.
Keep the inbound protocol list unchanged.

Use a tool with two local `$ref` branches under `oneOf`.
Give each branch a different `const` for the same required field.
Check that both choices reach the server. Check that an unknown choice fails before dispatch.
