---
id: RT-session-message-reload
area: RT
title: Authored session messages survive reconciliation and reload
persona: Théo
journey: J-11
expected: Live updates and a cold reload preserve authored text, mark counts, message order and recorded replies without duplication.
entry_points: Web session transcript; messages drawer; POST session prompt; transcript REST and SSE
qa_status: partial
bug_ids: BUG-20260713-session-user-message-reorders-or-disappears; BUG-20260801-web-prompt-missing-message-id
fix_status: fixed
retest_status: pending
fix_commits: 8eeb8a38; a73b6587
evidence: docs/qa/reports/2026-12-30-agent-messages.md
last_report: docs/qa/reports/2026-12-30-agent-messages.md
overlaps: RT-045; RT-058; TA-089; ET-web-session-message-card; RT-session-message-reply
---

## Overlapping deliveries

1. Send an ordinary operator prompt and a structured slash command. Record the exact text and server sequence for each.
2. Have the agent send a watched question and receive a progress note and a final answer.
   Record the parties, text, links and outcomes. Insert another message between the question and answer.
3. Reconnect the event stream with an overlapping cursor. Check the mark counts against the original records.
   Open each mark. Check one drawer entry per message, including a send split across two assistant messages.
4. Repeat identical assistant text in a separate turn. Check that both answers remain visible.
5. Reload the permalink without cached data. Check each operator input once, before the work it started.
   Check the same marks and record order. Select the quoted question. Verify the original text, destination and outcome.
6. Open an earlier release's transcript. Check marks without any change to the stored messages.

## Older history and live updates

1. Open a long transcript with several marks and older pages available. Start the loaded page with an agent message.
   Check that this message belongs to a mark until the actual start of the session loads.
2. Open a mark near the top. Record the visible message and its position.
   Select **Load older messages** in the drawer. Check that both views gain the older history without moving the visible message.
3. Repeat when older messages extend the first mark. Check that the same message stays visible.
   Load the actual start. If another agent opened the session, check its card and the first drawer entry.
   Exclude the opening message from all mark counts.
4. Scroll through the drawer. Check that the transcript indicates the mark for the messages in view.
   Use **Previous mark** and **Next mark**. Check that each button disables at its own boundary.
   Check that all loaded pages remain available while the drawer stays open.
5. End the transcript with a mark. Scroll both views at least 200 px above the end.
   Have another agent send a live message before the current session writes more text.
   Check that neither the transcript nor the drawer moves. Check that the last mark grows without moving existing faces.
6. Return to the end. Send another message. Check that the drawer follows it once.
   Reconcile a steer receipt with its stored message. Expect one entry in the same position.
7. Rewind past the selected message. Check that the drawer selects the nearest remaining message.
   Clear the test session. Check that the marks disappear and the drawer closes.

## Earlier evidence

The [prompt identity report](../reports/2026-07-31-session-prompt-idempotency-post-review.md) and
[permission and reload report](../reports/2026-08-03-pr-291-remediation.md) cover earlier builds.
The marks and messages drawer still require a new walk.

story: As a returning user I can trust that every message I authored remains in its original place when live agent output arrives and when I reload the session later.

The 2026-07-13 live replay first reproduced duplicate/reordered ordinary prompts and a `/goal` command that disappeared after reload. The same-persona post-fix replay used a fresh Cursor/Grok 4.5 session, completed two ordinary turns plus a two-turn approved Goal, then reloaded the exact permalink. All three authored inputs remained present exactly once and in strict request/response chronology.

2026-07-14 explicit retest after the final daemon rebuild: the same permalink reloaded in 874 ms. Both ordinary prompts and the exact `/goal` input remained present exactly once and kept their original order (`orderPreserved=true`, `allExactlyOnce=true`).

QA impact 2026-07-14: the Automation + Hermes rebase combined client message identity with typed ACP event payloads. Historical evidence is retained, but live reconciliation and cold reload must be replayed from the final worktree.

2026-07-14 final-worktree control: the exact authored message remained in fresh transcript/history reads before deletion. The complete Web E2E gate independently passed session reload chronology. Retest promoted to pass.

QA impact 2026-07-31: prompt admission now preserves Assistant UI's authored `message_id` as the durable transcript row id, reconciles only by exact id, suppresses provider-authored echo chunks, and returns exact retries without a second stream or effect. Historical evidence remains valid for the prior fix, but live settlement and a cold permalink reload must be walked again from this worktree before restoring `pass`.

2026-08-01 isolated retest: a real Codex session rendered the authored prompt and `QA-OK` exactly once after live settlement. Reloading the canonical permalink produced one matching user row and one matching assistant row. The independent CLI history read retained one durable `user_message` with the original Assistant UI `message_id`, sequence 3, ahead of the only agent response at sequence 6.

2026-08-01 post-review first attempt: the daemon served its embedded release Web bundle instead of the current repository build, so the current API rejected the stale client's request before provider dispatch. The environment finding is invalid; live settlement and reload remain untested pending a fresh lab using `COMPOZY_WEB_DIST_DIR`.

2026-08-01 post-review production-parity retest: current `web/dist` rendered the Web-authored prompt and `ONE-ROW-OK` once after live settlement. The same canonical permalink was cold-reloaded after an independent structured prompt and exact retry. DOM counts remained exactly one for both authored prompts and both assistant responses, and the durable history retained the Web message at sequence 3 and the CLI message at sequence 13 under distinct stable turn ids.

QA impact 2026-08-03: settled assistant text on both sides of a permission decision now remains
visible as transcript content; only reasoning and tool work fold. Reset for a fresh live permission
flow and cold permalink reload from the current build.

2026-08-03 isolated retest: a real Codex session rendered assistant text at
sequence 8, an interactive permission request and `allow-once` decision at sequences 37–38, and
the completion text at sequence 48 before ending at sequence 52. A cold reload of the canonical
permalink retained both text segments around the permission boundary. Independent structured CLI
history returned the same single user message, two agent messages, two permission events, and one
terminal event in order.
