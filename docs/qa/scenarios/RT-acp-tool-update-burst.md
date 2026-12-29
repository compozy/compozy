---
id: RT-acp-tool-update-burst
area: RT
title: Complete a prompt through a repeated ACP tool update burst
persona: Ada
journey: J-15
expected: More than 1,024 repeated in-progress updates for one tool produce one canonical tool call, preserve meaningful enrichments, emit the terminal result before prompt completion, and keep the provider connected.
entry_points: compozy session prompt -o jsonl; UDS session prompt; session raw event stream
qa_status: pass
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /home/francisross/dev/qa-labs/compozy-acp-tool-update-burst-20260820-130528-159317-lab/qa-artifacts/qa/logs/session-events-summary.json
last_report: docs/qa/reports/2026-08-20-acp-tool-update-burst.md
overlaps: RT-acp-stream-disconnect-recovery
---

Issue #439 exposed queue pressure caused by repeated nonterminal ACP updates for one tool call. This
scenario owns the successful burst path; the linked recovery scenario owns behavior after a provider
has already disconnected.

## ACP schema 1.39.1 and transport

1. Send 1,025 tool updates before a permission request. Delay the consumer until the queue fills.
2. Resume consumption. Confirm that the permission request sees all earlier updates.
3. Send a tool input with an integer above 2^53. Reverse the object keys in the next update.
4. Confirm that both forms identify one tool. Change the integer by one and verify the new input.
5. Send a large result with duplicate image data. Confirm that its final status precedes prompt completion.
6. Send a short message on the same connection. Verify the session ID and exact text.
7. Repeat with a blocked peer and cancellation. Verify bounded shutdown and the original error cause.
