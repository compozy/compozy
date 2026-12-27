---
id: ET-credential-delivery-terminal
area: ET
title: Deliver an approved 1Password field to a command or hidden prompt
persona: Dora
journey: J-supervise-agent-terminal
expected: Only the approved process receives the field. Terminal output and saved evidence omit the complete value.
entry_points: Vault → 1Password, Terminal, compozy terminal exec, compozy terminal respond
qa_status: untested
overlaps: ET-terminal-redaction-boundaries, ET-credential-setup-1password
---

## Deliver fields in a disposable workspace (QA-003)

Use the isolated account and vault from `ET-credential-setup-1password`. Record only outcomes and sanitized IDs.

1. Start an agent session. Request one command with an environment binding and one field through stdin.
2. Reject command permission. Confirm that no process starts. Repeat with permission and approve the exact credential use.
3. Confirm that the program reads one line and EOF. Check the result after the first yield and after exit.
4. Use the test AWS account for a read-only identity query. Confirm the expected account without saving any field values.
5. Deliver 30 consecutive one-time codes to the test verifier. Include window changes. Record acceptance counts only.
6. Start a disposable account's `sudo` authentication prompt. Wait for Terminal to detect hidden input.
7. Ask the agent to request the field for this terminal. Approve **Once**. Answer with `compozy terminal respond <terminal-id> --credential <reference> --request <request-id>`,
   where the request ID is the ID of the prompt. Confirm successful authentication.
8. Repeat authentication with a new prompt ID. Confirm that the previous approval fails.
9. Approve session access for a command. Confirm that the same field works at a new hidden prompt in that session.
10. Try a visible question, an explicit input request and a second session. Confirm that each receives zero credential bytes.
11. Repeat with a remote target and an older daemon. Verify refusal before delivery. Check that the CLI leaves stdin intact.
12. On a Windows PC, deliver one field through the environment and one through stdin. Check that CompozyOS detects no hidden prompt there and sends no field to it.
13. Follow `ET-terminal-redaction-boundaries` before and after terminal removal. Revoke session access and remove the disposable resources.

## Resume the agent after approval

1. Register observers for `credential.requested`, `credential.decided` and `credential.used` in the disposable workspace. Make one observer fail.
2. List fields and read credential status from the agent session. Confirm that neither operation creates a request.
3. Request one command, record the request ID and end the turn. Restart the daemon before approval.
4. Approve once. Confirm one wake in the original session. Check its scope and expiry. Confirm the same command succeeds once.
5. Check the three hook results. Confirm they omit values, command text and purpose. The failed observer must not block delivery.
6. Repeat with a pending request and disconnect the test source. Confirm one cancellation wake with the reason and no command.
7. Reconnect the test source. Stop a session with a pending request. Confirm cancellation without a wake and without a `credential.decided` event. Remove the observers.
