---
id: ET-extension-session-read
area: ET
title: Read one bounded, redacted session conversation from an extension
persona: Ada
journey: J-extension-distribution
expected: An extension granted sessions/read receives a redacted excerpt of the requested session in its workspace and profile, with the full retained message count and bounded conversation text.
entry_points: extension manifest permissions.requires, extension Host API sessions/read, TypeScript SDK host.sessions.read, message.start and message.end hooks
qa_status: pending
---

1. Create a session with more than 12 user and assistant entries. Give it a
   credential-shaped title and include a credential-shaped value in a long message,
   another in a tool result, and text inside a nested tool call. Have the provider
   emit a registered fixture credential across separate assistant text batches.
2. Call `sessions/read` with the session ID from an extension that declares the
   method and holds `session.read`. Use the same workspace and profile. Repeat
   after stopping the session.
3. Verify the ID and timestamps, the full count of retained entries with visible
   conversation text, and `has_older: true`. Verify that the returned excerpts
   come from the latest 12 such entries in transcript order. Verify that the
   title and excerpts are redacted and within their byte limits, and that tool
   payloads and nested tool text are absent. The split credential must be redacted
   after the session stops and releases its credential registration.
4. Verify that an empty session ID yields invalid params, an ID in a different
   workspace or profile yields not found, and a caller without the grant is denied.
5. Subscribe to `message.start` and `message.end`. Have the provider send a usage
   update between two text deltas. Verify one start and one end for the same
   message ID, with the full redacted text in `message.end`.

## Immediate turn observer (#1813)

Subscribe to `sessions/changed` for an annotated session. Read the session on each notification without a delay.
Hold a prompt until the subscriber receives `working` and the running turn ID. Complete the prompt.
Verify that the subscriber receives `idle` and the same turn ID with state `completed`. Do not send another prompt.
