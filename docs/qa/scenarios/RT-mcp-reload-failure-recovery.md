---
id: RT-mcp-reload-failure-recovery
area: RT
title: A failed native load continues from history and a failed launch returns the message to the composer
persona: Théo
journey:
expected: When the native session/load fails, the next message is delivered and the transcript shows "conversation continued from history" (outcome replayed). When an MCP reload launch fails or hosted MCP cannot establish a first or released runtime bind, the prompt is refused with 409 session_mcp_reload_failed (retryable, client message id) and the Web composer restores the draft with "Message not sent". Sending again succeeds after the fault clears.
entry_points: session prompt (Web composer, compozy session prompt, compozy__session_prompt); session.mcp_reloaded; POST prompt 409 session_mcp_reload_failed
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-mcp-hot-activation-next-message
---

Covers E2E-010 (US-001.EC-3, Rule 9). acpmock-driven, not provider-real.

Lab: `eng-qa-bootstrap` isolated lab with an acpmock agent registration (`internal/testutil/acpmock`)
whose fixture file lives in the lab, plus the echo fixture.

Steps:

1. Create an acpmock session; send one message. Set `"load_missing": true` in the agent fixture
   (session/load fails with resource-not-found).
2. Add echo in Settings. Send "call echo". The message is delivered; transcript line "MCP servers
   updated · conversation continued from history"; event outcome `replayed`.
3. Add another server, then corrupt the acpmock fixture file (launch fails before initialize).
4. Send a message from the Web composer. Response `409 session_mcp_reload_failed` with
   `retryable: true` and the same `client_message_id`; the composer shows the message again (no
   "unconfirmed" state); transcript shows "Couldn't start <runtime> with the new MCP servers · your
   message wasn't sent"; event outcome `failed`; no user message persisted.
5. Repeat 4 with `compozy session prompt` and `compozy__session_prompt`: same code.
6. Restore the fixture; send again: outcome `applied` (or `replayed`), the tool works.
7. Create a logical session and leave it unbound. In the isolated lab, prevent the hosted MCP
   proxy from completing bind before its deadline, including a proxy that arrives after the
   deadline. Repeat with a fault in the initial tools projection during bind. Verify the response
   from step 4 and confirm the transcript has no user message or MCP reload event for the attempt.
   For failed bootstrap and stream projections, check the daemon log for `cause_class` and verify
   it omits upstream error text and binding tokens.
8. Clear each fault and resend with the same client message ID and idempotency key. Verify one
   persisted user message and one provider delivery. Repeat step 7 with a runtime that was bound
   successfully and then idle-released, keeping the MCP catalog unchanged.

9. Start a session with an agent that connects its tools during the first prompt, and one with the
   `codex` provider behind a custom command. Repeat the projection fault of step 7 for both. Each
   turn runs. The transcript shows one line in the language of the interface: "CompozyOS tools did
   not load. The agent works without them until your next message." Check the Web app and the phone.
   Clear the fault and send a message. The agent has the tools, and the history is complete.
10. Delay the first projection for 25 seconds. Stop the proxy process after 5 seconds, and let the
    agent start a second one. The second proxy gets the tools, and the daemon builds them only once.
11. For one Codex launch, start a second hosted proxy under the same runtime before the first proxy
    exits. Repeat before and after the first `tools/list`. List and call an allowed tool through both proxies.
    Stop the first proxy. List and call the tool again through the second proxy.
12. Stop the last proxy while Codex stays active. Wait for one unavailable tools notice in the Web
    transcript. Repeat with a forceful exit. Restart the proxy within the grace period and delay its
    projection past the grace period. Confirm there is no notice while the bind can still finish.
    Repeat with projection blocked through the bind deadline. Confirm one notice after expiry.
13. Repeat start, resume, and MCP reload with the Spec conductor and a Swarm member in Codex.
    Repeat with Claude. List and call a hosted tool after each operation.
14. Delay the first bind of an agent with a custom Codex command. Confirm there is no notice before
    the bind deadline. Let the bind finish and call a hosted tool. Repeat with no connection.
    Confirm one notice after the bind window and loss grace expire.
15. Stop all hosted proxies of one launch. Start the replacement under the same runtime parent.
    Confirm the new proxy binds. Repeat under a different runtime parent and confirm refusal.
    Start a fresh runtime launch and confirm its proxy binds with the new nonce.

Pass: Steps 2, 4, and 6 through 15 match their expected results. Failed binds leave the previous activation fingerprint
and user message count intact.

src: .compozy/tasks/mcp-extension-hot-activation/_tests.md

## Claude hosted tools on Windows

Start Claude with the default command. Repeat with Node and the installed `@agentclientprotocol/claude-agent-acp/dist/index.js` entry point.
Verify that the local bridge binds before the first prompt. List and call a permitted hosted tool. Stop the session and check listener cleanup.
Set `session_mcp_transport = "stdio"` explicitly. Verify that a failed bind prevents prompt delivery.

## Worktree identity after a failed load

Select the Open Design profile. Create a session in a managed worktree with the ACP fixture.
Write different HTML to `docs/design/example/index.html` in each checkout. Record both SHA-256 values.
Release the idle runtime. Force the next native load to fail and let the session replay its history.
Check the worktree ID at creation, native load and replay. Each launch must use the same worktree and a new nonce.
Call `ext__open_design__lint_artifact` from the resumed session. Verify that the output contains only the worktree digest.

### Direct HTTP readiness

1. Prevent the local Codex adapter from binding its hosted HTTP endpoint before the deadline.
2. Confirm that startup fails and the daemon records one `hosted_mcp.transport_fallback` event.
3. Remove the fault. Start the same command again and verify that it uses the helper process.
4. Start Claude and verify that it still uses direct HTTP. Cancel a start before readiness.
5. Confirm that the cancellation leaves the next Claude start on HTTP.
6. Restart the daemon. Verify that Codex uses direct HTTP with a new bearer.
7. Stop and replace the runtime during a pending call. Verify cancellation and rejection of requests to the old endpoint.

### Loss after a successful Codex start (#2625)

Select `stdio` for hosted tools. Direct HTTP uses one daemon bind for all clients.

1. Confirm a hosted call. Stop only the lab proxy and prevent a replacement through the loss grace.
2. Check the Web transcript and session history for the existing tools-unavailable marker.
3. Allow the next start. Send another message and verify a successful hosted call.
4. Repeat with a replacement admitted during the loss grace. Verify that the transcript contains no loss marker.
5. Repeat after idle release, session stop, runtime replacement and daemon shutdown. Check that no delayed marker appears.
6. Set the lab bind window to one second. Interrupt the projection stream and keep the proxy alive.
7. Stop the proxy after the first second, before the three-second retry. Wait for one loss marker.
8. Repeat with a successful stream reconnect. Verify that hosted calls still work and no marker appears.
9. On Linux, let the last proxy exit. Delay the parent process wait until after the reconnect window.
10. While the proxy is a zombie, verify that readiness and the served receipt clear. Expect one loss marker.
11. Hold the transcript writer until a loss notice retries. Admit a replacement, then release the writer.
12. Keep the replacement pending until its bind expires. Expect one notice after expiry and the loss grace.

Check the daemon log for `launch_missing`, `nonce_mismatch`, `launch_unarmed` and `takeover_refused` in the corresponding negative cases.
The UDS response must keep the generic `hosted_mcp_nonce_invalid` error.

### Projection failure before activation

1. Use an ACP fixture that starts without waiting for hosted tools.
2. Fail the first hosted projection before the fixture returns its session ID.
3. Let startup finish. Verify that the session is active and its transcript contains one tools-unavailable marker.
