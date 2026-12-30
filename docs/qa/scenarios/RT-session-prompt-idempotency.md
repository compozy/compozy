---
id: RT-session-prompt-idempotency
area: RT
title: Retry one session prompt without repeating its effect
persona: Théo
journey: J-11
expected: Repeating the same prompt or steer with the original message_id and idempotency_key returns the stored result without a second stream, queue entry, hook chain, provider call, Goal mutation, or authored transcript row; changing either bound request returns a structured conflict, and an uncertain dispatch is never resent automatically.
entry_points: Web session thread; HTTP and UDS prompt/steer routes; compozy session prompt CLI; compozy__session_prompt; Extension Host sessions/prompt
qa_status: untested
bug_ids: BUG-20260713-session-user-message-reorders-or-disappears; BUG-20260801-web-prompt-missing-message-id
fix_status: fixed
retest_status: pending
fix_commits: a73b6587; b9da1778
evidence: /Users/pedronauck/dev/qa-labs/compozy-session-prompt-idempotency-current-web-20260801-081126-391752-lab/qa-artifacts/qa/structured-replay.json; /Users/pedronauck/dev/qa-labs/compozy-session-prompt-idempotency-current-web-20260801-081126-391752-lab/qa-artifacts/qa/identity-conflicts.json; /Users/pedronauck/dev/qa-labs/compozy-session-prompt-idempotency-current-web-20260801-081126-391752-lab/qa-artifacts/qa/goal-http-replay.json; /Users/pedronauck/dev/qa-labs/compozy-session-prompt-idempotency-coderabbit-20260801-093002-740482-lab/qa-artifacts/qa/goal-replay-coderabbit.json; /Users/pedronauck/dev/qa-labs/compozy-session-prompt-idempotency-coderabbit-20260801-093002-740482-lab/qa-artifacts/qa/screenshots/coderabbit-goal-replay-clean.png; /Users/pedronauck/dev/qa-labs/compozy-session-extension-boundary-20260801-140242-564687-lab/qa-artifacts/qa/boundary-verification.json
last_report: docs/qa/reports/2026-08-01-session-extension-boundary.md
overlaps: RT-session-message-reload; RT-session-lifecycle-affordances
---

## Recover before the first prompt

1. Create two sessions in an isolated lab. Send no prompts.
2. Verify that both sessions are active and unbound. Record both session IDs.
3. Send `SIGKILL` only to the lab daemon. Restart it with the same home.
4. From an extension, send the first session a prompt through `sessions/prompt`.
5. Repeat the request with the same `message_id` and `idempotency_key`.
6. Verify that the retry returns the original turn ID. Verify one ACP start and one provider turn.
7. From the same extension, stop the second session through `sessions/stop`.
8. Verify that the session stopped without an ACP start. Check that `stopped_by` identifies the extension.
9. Archive the second session. Verify that it appears in the archive.
10. Repeat steps 1 to 6 with `mode: "queue"` in the first prompt.
11. Register a `session.pre_stop` hook that changes the name of the session. Repeat steps 1 to 3, and stop the session.
    Verify the new name in the session list. Archive the session and verify the new name in the archive.

### Result 2026-12-28

The walk used an isolated lab, the mock ACP provider and a development extension with `sessions/prompt`.

| Step | `3f38d95ca8` | `90529b4338` | `e31441b392` | Evidence |
| --- | --- | --- | --- | --- |
| 1 to 6 | pass | pass | pass | The repeat gave the original turn ID with `replayed: true`. The log had one ACP start, and the transcript had one user message and one completed turn. |
| 7 to 9 | pass | pass | pass | The session stopped without an ACP start. `stopped_by` named the extension, and the archive listed the session. |
| 10 | - | pass | pass | The result was the same as in steps 1 to 6. |
| 11 | - | - | pass | The list, the archive and the stored metadata had the new name. The log had no ACP start. |

## Upgrade with an unacknowledged extension notice

Start with a completed background Swarm admission from the previous release whose batch still
awaits acknowledgement. Upgrade and retry the original request. Verify one durable admission,
one delivery and no change to historical metadata. A new batch must still progress. Reuse the
new batch's identity from a different extension, then change its body. Both attempts must
conflict without an extra queue entry or provider call.

Use one real provider session and preserve the original identities for every retry. Prove the first admission and its exact replay from Web plus at least one structured agent-manageable surface. Compare receipt fields, provider-visible effects, durable event ids, queue state, and the cold-reloaded transcript. Reuse of an idempotency key with changed text/runtime/mode and reuse of a message id with a different key must return their distinct 409 diagnostics. Force or inspect a dispatch-committed receipt without retrying it; the only acceptable automated behavior is `prompt_dispatch_indeterminate`.

Planning impact 2026-07-31: new cross-surface at-most-once admission and exact message reconciliation require a fresh isolated walk before completion.

2026-08-01 isolated walk: Web admitted `message_id=we0Y9M6vnuXWdXhv` with `idempotency_key=386891c0-fb0b-4531-bb46-54c148617984` and completed turn `turn-f93e70b2d3d9ee2d`. Identical retries through HTTP and CLI returned the stored turn with `replayed=true` and no stream. Divergent idempotency-key and message-identity reuse returned their distinct `409` diagnostics. The independent transcript read still contained one authored event and one provider response, and a cold browser reload still rendered one row for each.

2026-08-01 post-review first attempt: the daemon served its embedded release Web bundle instead of the current repository build, so the new API correctly rejected the stale client's request with `message_id is required`. `BUG-20260801-web-prompt-missing-message-id` is invalid as a product finding. The scenario remains untested pending a fresh lab using the supported `COMPOZY_WEB_DIST_DIR` override.

2026-08-01 post-review production-parity retest: fresh Web assets admitted `message_id=PbuNvwcsgcxqtLXo` and completed `turn-3157dac135eba00d` exactly once. A separate CLI prompt using explicit durable identities completed `turn-ae0a591ae48f3fef`; its exact retry returned `replayed=true` and the same turn without another stream. Conflicting key and message reuse returned `prompt_idempotency_conflict` and `prompt_message_identity_conflict`. A Goal error returned HTTP 404 on both first admission and replay while changing only `replayed=false` to `true`, and a successful Goal replay preserved its run and CLI identity fields.

2026-08-01 CodeRabbit remediation reset: replayed non-OK Goal responses now remain on the failure-rendering path, explicit Web identity pairs reject partial/blank values, and transport recreation retains the shared idempotency map without reading refs during render. A fresh isolated walk is required before completion.

2026-08-01 CodeRabbit remediation retest: an exact Goal retry preserved the original identities and `goal_not_active` HTTP 404 while changing only `replayed=false` to `replayed=true`. The current compiled Web transport rendered one `/goal status` row and the actionable failure guidance, with no synthetic success. The deterministic screenshot passed visual inspection, and teardown stopped both registered processes with `clean=true` and no survivors.

2026-08-01 boundary retest: after a logical session's first provider bind, the exact CLI retry preserved
`msg-qa-sandbox-first-bind-1` and `turn-abd6e5c31301aee8` with `replayed=true`; an independent HTTP
transcript read still contained one authored message and one provider response.

QA impact 2026-10-19 (GH-815): a dispatch that fails after the at-most-once boundary still answers `prompt_dispatch_indeterminate` and is never resent. It now also records a `transcript_marker.prompt_dropped` marker (evidence `code=prompt_dispatch_indeterminate`, `message_id`, `operation`) and a daemon WARN log line, so the refusal is visible even when the HTTP answer is lost. Skill invocations admitted before a registry reload keep expanding at dispatch, because skill command identity no longer embeds the registry generation. Walked in `RT-session-first-prompt-refusal-recovery`.

QA impact 2026-12-24 (prompt intake): a refusal before the dispatch commit keeps the admission reserved. `409 command_unavailable` and `409 provider_start_failed` therefore accept the exact retry with the same `message_id` and `idempotency_key`, and the agent receives the message once. A failure after the commit still answers `prompt_dispatch_indeterminate`. Its transcript marker now says whether the message reached the agent, and the evidence key `reason` holds the cause. Re-walk both sides of the commit.

## Check queue notices for an always-on session

1. Pause an idle instance and send a message from another session.
2. Repeat the message with the same identifiers. Check for one queue entry and no busy notice.
3. Fill the queue. Confirm that the sender receives a queue error and the transcript contains no rejection notice.
4. Repeat with an active turn. Check for one queue notice per new entry and one rejection notice per overflow.
5. Check the daemon logs for both cases. No queue notice should cause a transcript marker warning.
