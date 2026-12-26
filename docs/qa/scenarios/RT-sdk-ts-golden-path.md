---
id: RT-sdk-ts-golden-path
area: RT
title: Run an agent from the TypeScript quickstart
persona: Ana
journey: J-build-external-app
expected: The documented Node script connects, resolves its workspace, creates a session, streams a real reply, and a fresh client reads the same durable transcript.
entry_points: /docs/apps; @compozy/client; local daemon
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps:
---

Follow every command and code block in the Node quickstart against an isolated running daemon. Record the package version/source, daemon version, resolved workspace, session ID, ordered text chunks, and final transcript. Exercise an empty task list and a nonempty in-progress list through the generated resource method. Confirm the final result is about the requested workspace, not merely a successful connection. Queue a second prompt while the first runs and observe accepted status, delivery, and queue position without attempting to iterate chunks. Compare a fresh session read after the script exits.

QA impact 2026-10-17: App SDK implementation adds this user-visible journey. Authored planning only;
no live execution verdict is recorded. Execute in the assigned isolated lab and attach current-head
evidence before marking it passed.

QA impact 2026-10-18: a missing session returns status 404 with session_not_found, preserving
the daemon error message. Catalog reads choose an explicit workspace or all_workspaces=true;
app credentials cannot register a workspace or read operator diagnostics. The runtime SDK journey
checks these real HTTP boundaries as well as allowed catalog and live-stream revocation.

Run a prompt that emits no event for more than five minutes. Confirm that the first subsequent delta arrives once.
Keep the events subscription idle across 20 reconnects. Confirm that the next event arrives without a retry error.
Send a session attachment with a profile and runtime selection. Verify the profile and attachment on the resulting turn.

## Operator tool list

1. Use an operator connection for the following calls. App tokens cannot list operator tools.
2. Call `client.tools.listTools()` and read `tools[0].descriptor.input_schema` for a registered tool.
3. Add a workspace filter. Confirm that the default view and `view: "full"` still include schemas.
4. Use `view: "summary"`. Confirm that the client infers `ToolSummariesResponse` and the descriptor omits the schema.
5. Pass a variable that accepts either view. Confirm that TypeScript requires a check before schema access.
