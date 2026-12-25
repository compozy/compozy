---
id: RT-session-prompt-runtime-transitions
area: RT
title: Transition runtime at a prompt boundary
persona: Théo
journey: J-13
expected: A prompt captures provider, logical model, Reasoning, Fast, and typed ACP options; Compozy applies or compiles them in deterministic order, replaces a launch-bound process when required before dispatch, persists the public logical selection, and restores the prior runtime if the transition fails. A released runtime's session/load or session/resume gets a 90-second control budget; if a load timeout and its transcript-replay fallback both fail, HTTP returns retryable 504 `session_rebind_timeout`, the web keeps the draft and suggests retry or Continue/Fork.
entry_points: web session composer; POST /api/sessions/:sid/prompt over HTTP+UDS; CLI compozy session prompt
qa_status: untested
bug_ids: BUG-20260827-cursor-launch-model-negotiation; BUG-20260827-unbound-session-fast-inheritance
fix_status: fixed-pending-commit
retest_status: pending
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-issue-389-cursor-model-final-20260813-222525-271707-lab/qa-artifacts/qa/cursor-alias-prompt.json;/Users/pedronauck/dev/qa-labs/compozy-issue-389-cursor-model-final-20260813-222525-271707-lab/qa-artifacts/qa/cursor-exact-retry.json;docs/qa/reports/2026-08-13-issue-389-cursor-model.md;/Users/pedronauck/dev/qa-labs/compozy-acp-runtime-catalog-20260828-004625-083662-lab/qa-artifacts/qa/evidence/cursor-grok-runtime-after-fix.json;/Users/pedronauck/dev/qa-labs/compozy-acp-runtime-catalog-20260828-004625-083662-lab/qa-artifacts/qa/evidence/web-session-first-prompt-grok45-fast-pass.png
last_report: docs/qa/reports/2026-08-27-acp-runtime-catalog.md
overlaps: RT-018; RT-019; RT-061; RT-062
---

The canonical prompt runtime-transition scenario. It covers the runtime snapshot at dispatch, live reconfiguration versus process replacement, and rollback; RT-018 owns ordinary streaming, RT-019 owns busy-input modes, RT-061 owns reasoning order, and RT-062 owns rejected selections.

### Provider availability in the composer

Open ComposerToolbar → LongAvailabilityError at 320 and 390 CSS pixels. With a draft in
the editor, focus the runtime availability error. Use Home and End, then a touch swipe,
to read the entire response including the request ID and recovery guidance. Confirm that
the message scrolls vertically without moving Retry or Send. Tab from the message to
Retry and activate it. Confirm the draft survives the retry and Send remains reachable.
Repeat with a working provider response and confirm the error clears.

QA impact 2026-08-13: Cursor prompt binding rejects a non-advertised model before the at-most-once
dispatch commit and accepts the same identity when retried with the exact live ACP value. Reset for
the direct and Goal command paths.

QA impact 2026-08-27: prompt snapshots now include typed ACP options. Cursor changes resolve private
launch aliases and replace the process atomically; standard ACPs refresh and revalidate after every
option response. Reset for direct, durable-selection, queue, Goal, and replacement paths.

QA 2026-08-28: pass. Focused transition, busy-input, snapshot, Goal, and provider-adapter suites
passed; fresh Grok 4.5/High/Fast and Grok 4.6/xhigh/Fast binds preserved logical public state.

SQLite audit 2026-10-09: Persist prompt activity and health while other SQLite mutations are active. Preserve activity/presence timestamps, wake eligibility, transition hooks, and durable success acknowledgement; canceled writes must not leak partial transactions through pooled connections. Existing session health/lifecycle integration and shared write suites own these backend checks.

Stop a session while an independent reader retains an earlier snapshot. Close must succeed without waiting for that reader, preserve its snapshot, and retain later committed events after reopen. The existing session database close lifecycle suite owns this real-SQLite check.

See [SQLite performance and contention evidence](../reports/2026-10-09-sqlite-performance.md)
for exact verification and limits. These backend checks do not replace or promote the
scenario's historical browser/provider verdict.

QA impact #914 (2026-10-23): run Codex with max/normal, select ultra/Fast via the native runtime
setter, prompt without overrides, then stop and prompt the same logical session. Compare selected
intent, effective runtime, and ACP readback after each turn. Stopping after a provider disables Fast
must preserve requested-speed metadata and succeed without claiming Fast is applied. Focused
replacement/recovery suites also assert exact ultra/Fast forwarding. See
[the scoped report](../reports/2026-10-23-issue-914-fast-reasoning.md); no new browser verdict is claimed.

Review re-walk #914: repeat Claude max/Fast after account revocation with no `runtime.selected`.
Both completed turns retain requested max/Fast and report max/normal/rejected; generation remains 1.
The focused composer suite also refetches reduced observations and checks the next send snapshot.
A separate session transition regression counts one attempt per explicit retry and no process starts
for a permanent configuration refusal, while a wrapped transport failure retains recovery.

QA follow-up #914 (2026-10-23): if a provider accepts a new model, rejects its effort, and also
refuses restoring the prior model, keep the original requested selection and the full diagnostic.
The runtime becomes unbound and the altered process must exit before another prompt can bind.
A failed stop blocks dispatch until exit is verified; the next prompt binds the original model.
The canonical session transition and verified-release suites cover both stop outcomes.

QA idle-release follow-up #914 (2026-10-23): revoke Fast and reduce confirmed effort before the
automatic idle timeout. After release, readback must retain the latest normal/rejected speed and
reduced effort, while durable intent remains unchanged. The supervision suite owns this regression.

QA impact 2026-11-26 (#2021): released-session load timeouts now get a 90-second control budget, and a
failed transcript-replay fallback returns a retryable 504 with Continue/Fork guidance instead of a
generic server error. Re-walk the provider-backed idle-release and retained-draft flow; this change's
automated regressions do not verify the live provider scenario. Repeat the timeout through
`compozy__session_prompt` and verify its structured error has the same code and retry guidance.
Close the session while a prompt is awaiting its answer. If a gateway sends 504 headers and
stalls the body, the session should keep the prompt as an unconfirmed row with **Retry** and
**Discard**. The composer stays empty, because a returned draft would leave as a second message.

Repeat for a dropped connection and for a 5xx answer. Leave the session, wait for the notice, and
return: the row is there. Leave and return again: the row is still there. **Retry** sends the
original message identity, and the daemon answers once. Repeat on the phone layout of a hosted
computer (below 1024 px): the same row appears there.

QA impact 2026-12-24 (prompt intake): select a provider whose command fails at its start, then send a message. HTTP and UDS must return `409 provider_start_failed` with `retryable: true`, and `compozy__session_prompt` must return the same code. The prior runtime binding and the transcript stay unchanged. Select a working provider and send the same message. It must reach the agent once. Walk pending.
