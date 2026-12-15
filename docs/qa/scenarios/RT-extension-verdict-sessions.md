---
id: RT-extension-verdict-sessions
area: RT
title: Run an isolated verdict session from an extension and read its usage
persona: Ada
journey: J-15-operate-session-via-cli-api
expected: An extension holding session.verdict and session.read runs sessions/verdict to completion and gets the concatenated agent text, reported tokens with tokens_reported, status completed, stop_reason completed and duration_ms, while the created session is session type system in verdict-only runtime mode with deny-all permissions, no native tools and no hosted MCP, and is stopped and archived before the call returns; a failed stop or archive returns status completed_degraded with the text plus stop_error/archive_error instead of discarding the verdict; a call whose per-call max_tokens is reached cancels during the turn and returns status budget_exceeded with stop_reason budget and the marked partial text; caller cancellation and timeout_ms expiry fail with the distinct canceled and deadline_exceeded codes; a third concurrent call from one extension fails immediately with resource_exhausted instead of queueing; an unknown or foreign invocation_id is refused with not_found before any session is created, a valid one becomes the session's provenance parent and its invocation id is persisted in lineage, and an absent one leaves extension provenance; a requested runtime outside the agent/workspace policy is refused before creation with invalid params while the verdict envelope stays deny-all; sessions/usage returns the aggregate for a workspace session (and for a user-scope session without workspace_id) with absent metrics left absent rather than zero, refuses a workspace session without its binding and a session from another workspace/profile, and requires session.read; an extension without session.verdict is refused with the unauthorized code, a marketplace-sourced extension cannot obtain it, and the method is not published through the MCP serve projection.
entry_points: extension Host API sessions/verdict and sessions/usage; extension manifest permissions.requires; consent area session.verdict; CLI compozy session list --archived; HTTP GET /api/workspaces/{workspace_id}/sessions/{session_id}/usage; boot reaper for interrupted verdict-only sessions
qa_status: untested
bug_ids:
fix_status: fixed
retest_status: pending
fix_commits:
evidence:
last_report:
overlaps: RT-subagent-delegate; RT-session-clarification-roundtrip
---

Spec: operator-authored `runtime-pin` sibling specification for extension verdict sessions. Walk on an
isolated lab with a scripted ACP driver or a real provider; the automated owners are the extension
dispatch tests for both methods, the shared runner tests, the boot reaper test, and the daemon Goal
E2E that proves judge sessions stay stopped and visible.

Repeat the Loop agent-judge leg with a Claude judge configured for approve-all. The temporary
judge launches with deny-all permissions, applies compatible ACP options from the criterion,
and produces a verdict without selecting the agent's default `bypassPermissions` mode.

1. **Consent.** With an extension that declares only `session.read`, call `sessions/verdict`. Expect
   the unauthorized code and no session created. Grant `session.verdict` and repeat: the call is
   admitted.
2. **Creation shape.** After a successful call, list sessions including archived ones and inspect the
   verdict session: type `system`, verdict-only runtime mode, permissions deny-all, no hosted MCP
   entry, and archived. Confirm no native tool call appears in its transcript.
3. **Result.** Confirm the returned text concatenates the agent messages, `tokens` matches the last
   reported usage, `tokens_reported` is true only when usage was reported, `status` and `stop_reason`
   are `completed`, and `duration_ms` is present.
4. **Budget.** Call with a `max_tokens` equal to or below the reported usage. Expect
   `status=budget_exceeded`, `stop_reason=budget`, the partial text marked but not treated as a
   verdict, and the session stopped and archived. Inspect its stop cause and confirm it is not
   recorded as a clean completion.
5. **Cancellation and timeout.** Cancel the caller mid-turn, and separately call with a small
   `timeout_ms`. Expect the distinct `canceled` and `deadline_exceeded` codes, the session stopped
   with cause user-requested and timeout respectively, and archived.
6. **Concurrency.** Fire three concurrent calls from one extension. Expect two admitted and the third
   refused immediately with `resource_exhausted` (code and reason), not queued.
7. **Provenance.** Call with an `invocation_id` that belongs to another extension and with an unknown
   one: both refused with `not_found` before any session exists. Repeat with a valid invocation id and
   confirm the session records it as the provenance parent and keeps the invocation id in lineage.
   Call without the field and confirm the call still succeeds with the extension as provenance.
8. **Usage.** Call `sessions/usage` for the author session and confirm the aggregate sums its rows,
   absent metrics stay absent, `turn_count` is present, and the cost fields pass through. Repeat for
   a user-scope session without `workspace_id` and confirm it succeeds only for the caller's profile.
   A workspace session without its binding and a session from another workspace or profile are
   refused.
9. **Runtime policy.** Request a provider/model outside the agent or workspace policy. Expect invalid
   params before any session is created, and confirm an admitted request still runs verdict-only with
   deny-all permissions.
10. **MCP serve.** Project the extension's tools through the MCP serve facade and confirm
    `sessions/verdict` is not published, while `sessions/usage` is.
11. **Restart.** Interrupt the daemon with a verdict session active. On boot, confirm the session is
    stopped with a failure cause and archived, a host-visible verdict whose archive failed is retried,
    and stopped Loop judge sessions from Goal runs are left visible.
12. **Degraded teardown.** Force stop and archive failures and confirm the response keeps the text,
    reports `completed_degraded` with `stop_error`/`archive_error`, and does not surface a successful
    verdict.
