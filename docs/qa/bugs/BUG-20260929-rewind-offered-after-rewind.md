# BUG-20260929-rewind-offered-after-rewind: "Rewind to here" is offered on messages the daemon will refuse after an earlier rewind

- **Status:** fixed
- **Fix:** `19e434715` (session checkpoint rewind). CI evidence and Théo's re-walk are pending.
- **Impact (user-side):** Friction
- **Severity:** Low · **Priority:** P3
- **Persona Affected:** Théo
- **Journey Step:** J-rewind-conversation: a second rewind after a rewind followed by new turns
- **Scenarios:** RT-conversation-rewind
- **Found:** 2026-09-29 · **Report:** docs/qa/reports/2026-09-29-session-continue-fork-r1-rewalk.md

## Summary

After one rewind and two new turns, the Web offered **Rewind to here** on both new messages.
The daemon returned `400 store: conversation rewind target is invalid`. Refreshing did not help.
The CLI returned the same refusal.

## Root cause

`conversationRewindTarget` rejected any message with an archived event before it.
That rule excluded active user messages sent after a successful rewind.

## Resolution

Commit `19e434715` removed the archived-prefix restriction in
`internal/store/sessiondb/session_conversation_rewind.go`. A new active user message and an earlier
surviving message can both serve as targets. An archived message remains ineligible.

The regression case `testRepeatedRewind` in `internal/store/sessiondb/session_rewind_test.go`
rewinds to prompt 3, then to new prompt 5, then to earlier prompt 2.
The [scenario](../scenarios/RT-conversation-rewind.md) requires the same steps in the Web.
Keep this issue at `fixed` until CI and the original journey confirm the result.

## Evidence

Lab session `sess-3e0e7af6f096ae49` (epoch 1). The CLI and HTTP both refused `msg-6bd22c10765c3ebb` and `msg-9e58379f79d9252a`.
