---
id: RT-hosted-tools-over-http
area: RT
title: Discover and revoke hosted tools over HTTP
persona: Runtime Operator
journey: J-offer-runnable-capabilities
expected: Eligible launches discover the scoped catalog without a helper. Revocation blocks new calls and cancels active calls.
entry_points: Claude and Codex sessions, compozy session mcp, compozy doctor
qa_status: untested
overlaps: RT-mcp-hot-activation-next-message, RT-mcp-reload-failure-recovery, RT-mcp-stdio-session-reuse
---

## Discovery and identity

1. Start an isolated lab with the locked adapter and CLI versions. Record those versions.
2. Start Claude and Codex without custom wrappers, proxy variables or a tool list threshold.
3. Check the next `runtime.memory` sample. Expect two HTTP sessions and no hosted helper for either session.
4. Compare the list with the tools authorized for each session. Repeat with a narrower profile.
5. Run a successful call, a refusal, an approved call, an image and a large result on each transport.
6. Compare results, approval identities and transcript order. Check that tool output stays within the configured limit.
7. Use two clients with the same JSON-RPC ID. Verify that two different delegation calls have separate identities.
8. Discard one reply after dispatch. Record whether the adapter sends the POST again.
9. Repeat the call with an explicit idempotency key. Confirm that the daemon creates only one child for that key.

## Confinement and shutdown

1. Use a synthetic canary. Search descendant arguments, isolated files and logs. Record only counts and pass or failure.
2. Send a request with a different session's token. Verify that no tool runs.
3. Keep one call active for more than 60 seconds with progress. Verify that another client can still list tools.
4. Cancel the call. Confirm that the tool receives cancellation.
5. Stop the session during a second call. Verify that the stop waits for handler exit.
6. Repeat with process exit, runtime replacement and daemon shutdown. No old endpoint can start a new call.
7. Repeat the [mixed-server journey](RT-mcp-hot-activation-next-message.md) and the [readiness failure](RT-mcp-reload-failure-recovery.md).
8. Check the final session and helper counts. Close the lab and verify cleanup.
