---
id: RT-mcp-hot-activation-next-message
area: RT
title: An MCP server added in Settings is callable in an open Claude session on the next message
persona: Théo
journey: J-offer-runnable-capabilities
expected: With the default policy, a personal echo server added in Settings while a Claude session is idle shows `applies_next_message`, then the next message calls `echo` in that turn; the transcript shows at most one "MCP servers updated" line and `compozy session mcp` reports `echo` Ready afterwards. Removing the server withdraws the tool on the next call.
entry_points: web Settings → MCP servers → Add MCP server; session composer MCP control; compozy session mcp <id>; GET /api/workspaces/{ws}/sessions/{id}/mcp
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-mcp-hot-activation-pi-bridge; ET-extension-hot-activation-next-message
---

Covers E2E-001 (US-001).

Lab: `eng-qa-bootstrap` isolated lab (unique `COMPOZY_HOME`, ports and socket), built from the
integrated `feat/mcp-hot-activation` head, default `tools.policy.external_default = "disabled"`, real
provider CLIs signed in through the lab's provider homes. Echo fixture: a Streamable HTTP or stdio MCP
server exposing an `echo` tool (for example `npx -y @modelcontextprotocol/server-everything`).
Capture every command with timestamp and output, plus a screenshot of each Web state named below.

Steps:

1. Create a Claude session in the lab workspace and send one message so it binds. Wait until idle.
2. `compozy session mcp <id> -o json`: record `usable` and that no `echo` row exists.
3. Settings → MCP servers → Personal → Add MCP server: add the echo fixture as `echo`. Toast reads
   "Open sessions use it from their next message."
4. `compozy session mcp <id>`: `echo` reads "Applies on your next message"; the composer MCP control
   shows the pending dot. Screenshot.
5. Send "call echo with E2E-001". The agent calls `mcp__…echo` in that turn with the text echoed back.
6. Transcript: zero or one "MCP servers updated · echo added" line (Claude may refresh through
   `tools/list_changed` without a reload). `session_events` contains at most one `session.mcp_reloaded`.
7. `compozy session mcp <id> -o json`: `echo` state `ready`, `pending_reload: false`.
8. Delete `echo` in Settings; send "call echo again". The call fails or the tool is absent; the error
   names `echo was removed from CompozyOS` when the agent calls a cached name.

Pass: steps 5–8 hold without stopping, resuming, forking or recreating the session.

src: .compozy/tasks/mcp-extension-hot-activation/_tests.md

QA impact 2026-11-17 (#1785): repeat the open-session flow with an OAuth echo fixture. Cross access
token expiry with a usable refresh token; the hosted catalog digest and proxy tools stay present,
and the next call renews and succeeds without reloading or signing in. A temporary renewal failure
keeps the catalog present while the call reports temporary unavailability. A definitive refresh
rejection withdraws the tools from that same proxy; sign-in restores them. Expiry without a refresh
token, missing credentials, revoked consent and session-budget exclusions must remain hidden.

QA impact 2026-11-17 (#1794, daemon CPU hot paths):
Unchanged MCP listings share a three-second discovery floor; explicit checks bypass it. Project approval still invalidates hosted projections immediately and next-message activation remains required. The targeted real-transport walk covers pending-to-approved tool visibility without restart.
See [targeted runtime evidence](../reports/2026-11-17-daemon-cpu-hot-paths.md).

QA impact 2026-11-18 ([#1850](https://github.com/compozy/compozy/issues/1850))

Bind 18 sessions to a five-server catalog of about 1,300 tools. Change one fixture and send
tools/list_changed. Verify its catalog is listed once and delivered to the sessions, while the
other upstream list counters remain unchanged.

Repeat with a fixture that has no live subscription and advertises a short `ttlMs`. Keep the
sessions idle and check that the fixture gets one shared refresh per interval of at least 60 seconds.
Use a longer `ttlMs` and verify that the refresh waits at least that long. An unchanged listing
keeps the existing tool projection. Release the last authorized bind and verify that periodic
refresh stops. An explicit check still contacts the fixture immediately.

For #1850, open one session with two ready fixtures and send a message. Turn one server off,
keep that session open, and send the next message. The off fixture contributes zero tools and the
other fixture remains usable. Turn the same server on and send another message in that session.
Its tools return using the same definition and approval, with no delete or re-import.
See the [off-switch walk](../reports/2026-11-18-mcp-server-off-switch.md).

Budgeted variant (#1869): open a Claude session with a small fixture and a fixture above the
threshold. Search for a deferred tool and call it in that same prompt. Refresh the large fixture's
catalog and verify the activated tool stays listed. Turn the large fixture off and verify its tools
are removed before the next call. Turn it back on and verify search can activate its tools again.
The full projected catalog drives Ready and pending status throughout the walk.

Release the idle provider and resume the same logical session. Its transcript should still show
the earlier tool call. The replacement bind starts with the initial budget and can rediscover
and call the deferred tool in the resumed turn.

### Direct HTTP and mixed servers

1. Start local Claude and Codex with a stdio server and a Streamable HTTP server.
2. Confirm that the two user servers keep their order and that each echo tool works.
3. Verify that the hosted server uses direct HTTP without a helper process. Check `hosted_sessions_http` in the next doctor sample.
4. Connect two MCP clients to one hosted endpoint. Change the list during a turn.
5. Confirm that both clients see the change on their next `tools/list`. The agent refreshes at the next turn.
6. Close the first client. Call a tool from the second client and verify that the session count stays constant.
7. Repeat with explicit `stdio`. Check `hosted_sessions_stdio` and verify that existing HTTP sessions still work.

### Codex proxy replacement (#2625)

Select `stdio` for hosted tools. Direct HTTP uses one daemon bind for all clients.

1. Use an isolated, authenticated Codex home with an empty `config.toml`.
2. Start `spec_conductor` and send a prompt that requests `compozy__workspace_info`.
3. Repeat with the first assignment of a `swarm-member` session.
4. Resume each session and repeat the call. Then reload MCP and repeat the call.
5. Repeat the sequence with Claude. Verify tool discovery and successful calls after each transition.
6. Correlate the Codex `refreshing MCP runtime` reasons with proxy PIDs, list receipts, bind outcomes and process exits.
7. Record whether Codex still uses the first proxy when the second starts. Omit nonces and private paths.
8. After five minutes, use `/mcp reconnect`. Repeat the hosted call.
9. With native Codex subagents enabled, alternate calls between the main thread and two children.
10. End one child. Repeat the call from each surviving thread.
11. Delay the first projection. Start another proxy from the same Codex parent before the initial deadline.
12. Confirm the second proxy first. Finish the first projection. List and call tools through each proxy.
13. Repeat on Windows. Verify that the daemon rejects a proxy from another parent, even after the original proxy exits.

Each proxy from the same Codex process can list and call tools until its own connection ends.
The first confirmed proxy supplies readiness, the initial digest and the served receipt until it exits.
A sibling's `tools/list` updates only its own receipt. After the owner exits, the oldest remaining confirmed proxy supplies all three.

### First Codex prompt with a late hosted bind (#2666)

1. Create a Codex session with permission to manage session labels.
2. Let the provider return from `session/new` before the hosted proxy binds.
3. Send the first prompt without a tool change.
4. Verify one `acp.start`, no `session/load` and no `session.mcp_reload` for this session.
5. Repeat with a delegated Codex subagent. Count only the starts for that subagent.
6. Repeat with a confined session. Verify that its catalog omits `compozy__session_label_manage`.
7. In a new eligible session, claim a Goal before the first prompt.
8. Verify one `native_fingerprint` reload and access to `compozy__goal_report`. Verify that Codex never loads the unused thread.
