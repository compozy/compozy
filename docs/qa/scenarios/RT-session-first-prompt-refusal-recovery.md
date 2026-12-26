---
id: RT-session-first-prompt-refusal-recovery
area: RT
title: A first prompt with a skill and attachments survives a mid-bind reload, and a refused send is never silent
persona: Théo
journey: J-session-attachments
expected: A first prompt that invokes a skill and carries attachments is admitted even when a registry reload (such as a profile-selection change) lands during the runtime bind. A skill that shares its name with a command of the provider reaches the agent. A prompt whose skill left the session, or whose provider does not start, is refused with `409 command_unavailable` or `409 provider_start_failed` before the agent receives it, and the same identities work again. A prompt that fails after the dispatch commit leaves a `prompt_dropped` transcript marker (code `prompt_dispatch_indeterminate`) and a daemon WARN log line. The web shows "Message not sent: {reason}. Your draft was kept." and returns the exact text and files to that session's composer, even after the session window closed mid-request. Enter, like the disabled Send control, is held while a file is still saving and answers with the blocker reason.
entry_points: web session composer; HTTP prompt route; PUT /api/profiles/selection; compozy logs; session events
qa_status: untested
bug_ids: GH-815
fix_status: fixed
retest_status: pass
fix_commits: current-pr-head
evidence: https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-815/02-refusal-toast-after-window-closed.png; https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-815/03-draft-and-attachment-restored.png; https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/issue-815/04-enter-held-while-saving.png
last_report: GH-815
overlaps: RT-session-prompt-idempotency; ET-session-composer-skill-chip; ET-session-attachment-picker
---

Use an isolated lab with a workspace skill under `.agents/skills/`. Create a session on one provider and select another provider with `PUT …/runtime`, so the first prompt has to bind a runtime. Send the first prompt with a `/skill` token and an image, with a `message_id` and `idempotency_key`. About 0.7 s into the bind, send `PUT /api/profiles/selection` (`scope=global`). The prompt must answer 200. The persisted `user_message` must carry `skill_invocations`, and the agent must follow the skill. The command catalog's `source.key` for the skill must stay identical before and after the profile switch.

For a skill refusal, delete the skill directory right after sending, so expansion legitimately fails after admission. While the request is in flight, close the session window. The response must be `409 command_unavailable`. The web must show the refusal toast with the reason in the selected language. Reopening the session from the sessions list, without a page reload, must show the original text, the skill chip and the attachment tile in the composer. Session events must contain no user message and no `transcript_marker.prompt_dropped` for the attempt. Restore the directory and send the same text with the same `message_id` and `idempotency_key`. The agent must receive the message once.

For a name collision, give the workspace skill the name of a command that the provider announces at its start. Send the first prompt of a new session with that skill inline. The prompt must answer 200, and the agent must follow the skill.

For a provider refusal, make the provider command fail at its start (for example with an acpmock fixture that ends before `initialize`). The response must be `409 provider_start_failed` with `retryable: true`, `provider_error` and the provider name in `details`. The toast must name the provider and the next action. Clear the fault and send again with the same identities. The agent must receive the message once.

For a client that leaves, close the HTTP connection while the first prompt starts its runtime. The turn must start and complete, and the transcript must hold one user message.

For Enter, delay the attachment upload, type text, attach a file and press Enter while the tile still reads "Saving…". A "Saving {file}" warning must appear, the composer text must stay, and no prompt POST may leave.

2026-10-19 isolated walk (daemon and Web built from the fix branch, served through `COMPOZY_WEB_DIST_DIR`):

- Before the fix, on a v0.3.0 build, the prompt plus profile switch returned `409 prompt_dispatch_indeterminate … expand invoked skills: command: unavailable: /lab-orchestrate` in 2.4 s. Only `hook.dispatch.*` events were persisted, and there was no log line. The catalog key moved from `…@generation:6` to `…@generation:7`.
- After the fix, three runs of the same race each returned 200. The key stayed `root_<digest>` before and after the switch, and the agent replied `ORCHESTRATED`, as only the skill instructs.
- The refusal walk produced the toast and restored the draft and attachment (screenshots above). Session events held the `prompt_dropped` marker, and the daemon log held the WARN line with `message_id` and `turn_id`.
- The Enter walk showed "Saving screenshot-attachment.png" with zero prompt POSTs.

Review remediation 2026-10-19 (PR #822): a refused draft now returns whole, with its own text and files, and only into an empty composer. While the operator is writing a newer draft, or a previous refused draft is being restored, it waits instead of losing its text or merging its files into another message. Recovery keeps each restored draft until a composer confirms the restore, so closing the composer mid-restore hands the draft to the next one. Every outcome settles only its own `message_id`. Covered in `session-chat-runtime-provider.test.tsx` and `session-prompt-recovery.test.ts`. A re-walk is optional because the daemon contract is unchanged.

QA impact 2026-12-24 (prompt intake): skill expansion now runs before the at-most-once dispatch commit, so a missing skill no longer produces `prompt_dispatch_indeterminate` or a `prompt_dropped` marker. The refusal walk of 2026-10-19 above is history. Provider start failures have their own code. The name collision, provider refusal and disconnected client walks are new. All four walks are pending.

## Queued message failures

1. Queue a message for a fixed provider and make that provider refuse the next turn.
2. Inspect the transcript on web and mobile. Check the unsent text and the localized cause.
3. Confirm that synthetic wake text stays private. A message without a fixed provider must remain queued after a startup failure.
4. Allow a turn to start and interrupt the receipt write. Confirm one provider delivery and no false failure notice.
5. Reject a queued input before the request has a turn ID. Check for one persisted failure marker.
6. Repeat with a queued turn ID. Verify that the marker keeps it and omits private agent text.
7. Repeat with an operator message from an extension. Copy the unsent message and confirm that automated extension messages stay private.
