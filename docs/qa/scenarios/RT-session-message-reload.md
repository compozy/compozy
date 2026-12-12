---
id: RT-session-message-reload
area: RT
title: Authored session messages survive reconciliation and reload
persona: Théo
journey: J-11
expected: Ordinary prompts and structured slash commands render exactly once in authoritative server chronology before the work they initiate; live SSE reconciliation and a cold permalink reload preserve the exact authored text without duplication, movement, or loss.
entry_points: web session thread; POST session prompt; transcript REST and SSE
qa_status: untested
bug_ids: BUG-20260713-session-user-message-reorders-or-disappears; BUG-20260801-web-prompt-missing-message-id
fix_status: fixed
retest_status: pending
fix_commits: 8eeb8a38; a73b6587
evidence: /Users/pedronauck/dev/qa-labs/compozy-session-prompt-idempotency-current-web-20260801-081126-391752-lab/qa-artifacts/qa/session-prompt-reloaded-centered.png; /Users/pedronauck/dev/qa-labs/compozy-session-prompt-idempotency-current-web-20260801-081126-391752-lab/qa-artifacts/qa/session-prompt-reloaded-deterministic.png; /Users/pedronauck/dev/qa-labs/compozy-session-prompt-idempotency-current-web-20260801-081126-391752-lab/qa-artifacts/qa/cold-reload-dom-counts.json; docs/qa/evidence/2026-08-03-pr-291-remediation/CH-session-prompt-identity-permission.png; docs/qa/evidence/2026-08-03-pr-291-remediation/CH-session-prompt-identity-complete.png; docs/qa/evidence/2026-08-03-pr-291-remediation/CH-session-prompt-identity-reload.png; docs/qa/evidence/2026-08-03-pr-291-remediation/session-thread-folded-turns.png
last_report: docs/qa/reports/2026-08-03-pr-291-remediation.md
overlaps: RT-045; RT-058; TA-089
---

## Overlapping deliveries

Record the transcript entry sequences while an agent sends a message, receives a progress note
and gets a watched reply. Reconnect with an overlapping cursor and reload. Verify one row per
entry and one sent card per turn and call, with the same parties, full text, links and outcomes.
Repeat an identical assistant response in a separate turn. Both answers must remain visible.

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

2026-08-03 isolated retest: real Codex session `sess-349f0185279f8457` rendered assistant text at
sequence 8, an interactive permission request and `allow-once` decision at sequences 37–38, and
the completion text at sequence 48 before ending at sequence 52. A cold reload of the canonical
permalink retained both text segments around the permission boundary. Independent structured CLI
history returned the same single user message, two agent messages, two permission events, and one
terminal event in order.
