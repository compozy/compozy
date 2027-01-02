---
id: RT-provider-error-handoff
area: RT
title: Rate-limited user turns offer handoff while native auth failures retain login recovery
persona: Rafa
journey: J-15-operate-session-via-cli-api
expected: When a user session without automatic continuation receives a rate_limited refusal, the persisted error event carries provider_error.next_action "handoff" with guidance "continue this session with another agent or route: compozy session continue <id> --agent <name>", the transcript marker is recorded, the session stays active, and nothing is created automatically; the same failures on spawned, coordinator, or system sessions keep retry/login, native CLI auth failures retain login guidance and waiting-for-auth recovery in the same session; pre-acceptance refusals keep use_fallback.
entry_points: compozy session prompt <id> "…"; compozy session events <id> --type error -o json; GET /api/workspaces/{workspace_id}/sessions/{session_id}/events; compozy session continue <id> --agent <name>; compozy session list -o json
qa_status: pass
bug_ids: BUG-20260928-handoff-stream-error-says-retry; BUG-20260928-provider-error-notice-live-duplicate
fix_status: fixed
retest_status: pass
fix_commits: uncommitted (task_08 part B1)
evidence: docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-handoff-live.png; docs/qa/evidence/2026-09-28-session-continue-fork-b1/handoff-p2.txt; docs/qa/evidence/2026-09-28-session-continue-fork-b1/handoff-p3.txt; docs/qa/evidence/2026-09-28-session-continue-fork-b1/handoff-error-events.json; docs/qa/evidence/2026-09-28-session-continue-fork-b1/handoff-continue.txt; docs/qa/evidence/2026-09-28-session-continue-fork-b1/spawned-p2.txt; docs/qa/evidence/2026-09-28-session-continue-fork-b1/spawned-error-events.json; docs/qa/evidence/2026-09-28-session-continue-fork-b2/live-duplicate-provider-notice.png; .compozy/tasks/session-continue-fork/evidence/visual/task_04/VC-22/
last_report: docs/qa/reports/2026-09-29-session-continue-fork-r1-rewalk.md
overlaps: ET-cli-session-continue; RT-session-fallback-chain; RT-provider-proxy
---

Planning 2026-09-28 (session-continue-fork task_03): new behavior. Walk with an acpmock provider scripted
to rate-limit `session/prompt` (or a real provider out of quota):

1. Create a user session and prompt it until the provider rate-limits the turn.
2. `compozy session events <id> --type error -o json`: the error's `provider_error` has
   `code: provider_rate_limited`, `next_action: handoff`, and guidance naming
   `compozy session continue <id> --agent <name>`.
3. The session stays `active`; `compozy session list` shows no new session.
4. Follow the guidance: `compozy session continue <id> --agent <other>` works as in
   `ET-cli-session-continue`.
5. Repeat step 1 with a spawned child session: `next_action` stays `retry` (or `login` for
   `provider_auth_required`).

Automated evidence at authoring time: the session-owner decoration unit cases and the prompt contract
case for a user session. task_07/08 own the walk.

Planning 2026-09-28 (session-continue-fork task_07): task_08 adds an acpmock step that fails
`session/prompt` with a JSON-RPC error whose text the classifier maps to `rate_limited` (for example
"429 rate limit exceeded") and a second variant for `not_authenticated`, then un-fixmes E2E-004 in
`web/e2e/__tests__/session-derive.spec.ts` and walks steps 1–5 against that fixture. Step 5's
spawned-child leg uses the same fixture agent under a spawning parent. Plan: `docs/qa/reports/2026-09-28-session-continue-fork-plan.md`.

Automated evidence 2026-09-28 (session-continue-fork task_08, part A; not a walk verdict): acpmock
gained the `fail_prompt` driver_control action (`error_message`, optional `error_code`, default
-32603). `internal/testutil/acpmock/testdata/provider_error_fixture.json` agent `handoff-agent` answers
`rate limit this turn` with "429 rate limit exceeded" and `auth lapse this turn` with "401
unauthorized: authentication required". `internal/acp/client_prompt_contract_test.go::TestPromptErrorPreservesRequestErrorData` now owns
the authentication/rate-limit classification and same-process recovery checks through the real ACP driver, and
web E2E-004 proves the user-session marker carries `data-provider-next-action="handoff"`. Use this
agent for steps 1–5 of the walk.

## 2026-09-28 walk (task_08 part B1, CLI/API leg) — FIXED

Théo, Interrupt Tour, isolated lab `compozy-session-continue-fork-b1-20260929-010817-219689-lab`, acpmock `handoff-agent`. 1–2. `rate limit this turn` on a user session: the persisted error has
`provider_error.code provider_rate_limited`, `next_action handoff`, guidance `… compozy session continue <id> --agent <name>`, and a
`provider_failure` transcript marker — but the CLI stream line said `next_action=retry; guidance=retry after the provider recovers`
(BUG-20260928-handoff-stream-error-says-retry, fixed; re-walk prints the handoff guidance for both rate limit and auth lapse).
3. The session stays `idle`/`active`; no session was created. 4. `session continue <id> --agent beta --message "hello beta"` → one
continue child (Golden Path block). 5. A child spawned by a real Claude session through `compozy__session_spawn` (`type spawned`,
`lineage spawn`): rate limit → `retry`; auth lapse → `inspect` (the classifier's action for an acpmock provider without a login
command; the scenario's `login` applies to providers that declare one). Handoff is never prescribed for it.

QA walk 2026-09-28 (task_08 part B2, web leg): "rate limit this turn" sent from the `handoff-agent` window composer produced a marker with `data-provider-next-action="handoff"`, reading "acpmock is rate limited — … Continue this session with another agent or route." plus "Continue with another agent…". The button opens the Continue dialog for that session ("From Quota-limited review · handoff-agent"). `GET /api/sessions` count is unchanged until Continue; Continue to beta then created `sess-f927b39e60b038be` (`lineage.kind: continue`) and the source stays active. Cosmetic, pre-existing: while the stream is live the notice renders twice until reload (BUG-20260928-provider-error-notice-live-duplicate, open). Web verdict: pass. Report: `docs/qa/reports/2026-09-28-session-continue-fork-exec-b2.md`.

Review round 1 2026-09-28 (W3, web): BUG-20260928-provider-error-notice-live-duplicate fixed in the live/durable merge (`session-thread-read-model.ts`): a live stream message holding only a provider failure the durable transcript already records for that turn is not appended. Unit regression in `session-chat-runtime-provider.test.tsx`. The web leg owes a retest: send "rate limit this turn" with the window open and confirm one notice while the stream is live (E2E-004 triggers the failure before opening the page, so it does not cover this).

## 2026-09-29 web retest (review round 1) — PASS

Bruno, lab `…-r1-rewalk-…`, acpmock `handoff-agent`. With the window open, "rate limit this turn" was sent from the composer. There is exactly one notice while the stream is live (10 samples over 4 s), `data-provider-next-action="handoff"`, and one after reload. The marker's "Continue with another agent…" opens the dialog "From Quota-limited review · handoff-agent", and the session count is unchanged (20 → 20) until Continue. BUG-20260928-provider-error-notice-live-duplicate retest passes. VC-22 was recaptured on the live state. Evidence: `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-handoff-live.png`, `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/VC-22-implementation.png`.

Planning 2026-11-03 (#1216): an `auth lapse this turn` prompt no longer fails at once. The daemon first
waits out `session.auth_recovery.window` (see `RT-provider-auth-recovery`), and only then persists the
`provider_auth_required` error with the `handoff` guidance above. Walk the not_authenticated leg with
`session.auth_recovery.enabled = false`, or with a short window, to keep it under a minute. The rate-limit
leg is unchanged.

Auth-leg verification 2026-11-03 (#1216): after six attempts in the isolated mock-provider lab,
one terminal error retained `provider_auth_required` and `handoff`; subsequent prompts failed
immediately until a successful turn re-armed recovery. This delta is recorded in
`docs/qa/reports/2026-11-03-issue-1216-auth-recovery.md`; prior rate-limit evidence above is unchanged.

Native-login recovery (#1481) is owned and re-walked by `RT-provider-auth-recovery`; auth errors no longer force a user-session handoff. Rate-limit handoff behavior is unchanged.

## Direct provider with a reserve (IT-016, pending)

1. Set a direct provider and an enabled reserve. Refuse a turn with `retry_at` 15 minutes ahead.
2. Confirm one automatic continuation in the same session. Confirm no extra session or duplicated work.
3. Repeat without a reset time. Confirm that the original handoff guidance remains available.

## Provider limits with a reset time (planned, not walked)

1. Script the mock provider to refuse `session/prompt` with the ACP code `-32003`, the message "You've
   hit your usage limit" and `data.resetsAt` three hours from now. Prompt a user session.
2. The error event has `code: provider_rate_limited`, `next_action: handoff` and `retry_at` with the
   same time. The notice in the session shows the time in the locale of the reader. Repeat in `pt-BR`.
3. Repeat with the text "session limit reached, resets 8pm (America/Sao_Paulo)" and no structured
   data. `retry_at` is the next 8 PM in that zone.
4. Refuse a turn with `data.codexErrorInfo: "modelNotFound"`, then with `"cyberPolicy"`. The session
   shows one plain sentence for each cause. It shows no JSON and no `provider_failure_kind` text.
5. Refuse a turn with the message "Internal error" and the cause in `data.details`. The session shows
   the cause under **This turn failed**, and the next prompt works.
6. The daemon log has one `session.prompt.failed` record for each refused turn, with the provider, the
   model, the code and `retry_at`. It has none for a completed turn.
7. Give an automation the policy `backoff:3:2s` and let the provider refuse it with the reset time of
   step 1. The run fails after one attempt. Without a reset time, the policy starts all its attempts.

## Provider proxy: a refusal that waits (spec `provider-proxy`, 2026-12-30)

Not walked. The behavior above stays the same for a provider on its direct sign-in. Use a controlled proxy server.

1. Refuse a turn with one account still available in the pool. The session does not enter the quota wait. The error and the handoff stay
   as above.
2. Refuse a turn with every account of the pool at its limit. The session has `waiting_on: "provider_quota"` and `quota_wait`. It stays
   active and is not marked as failed. The operator can still continue with another agent.
3. Repeat step 2 with `provider_proxy.resume_sessions = false`. The limit is visible, and the session does not continue by itself.
4. Repeat step 2 on a Goal, a Loop and an automation with a retry policy. Each one keeps its own retry rule.
5. Repeat step 2 on a delegated subagent. `compozy__subagent_status` returns `waiting_for_quota: true`, and the parent gets no failure wake.
   Return an account. The parent gets the answer of the turn that runs after the wait.

In the web, step 2 shows the notice **Waiting for quota** in place of the error, with **Continue with another agent…** and **Don't continue**.
Step 3 shows **Automatic resume is off**, with **Continue with another agent…** only.
`RT-provider-proxy` owns the order of the release, the five attempts and the restart.
