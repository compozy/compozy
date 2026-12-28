---
id: RT-session-runtime-selection-continuity
area: RT
title: Preserve the session runtime selection through stop and restart
persona: Théo
journey: J-17
expected: Choosing provider, logical model, Reasoning, Fast, or typed ACP options persists immediately for that session; stop, reopen, refresh, and daemon restart restore the same selected values and revision, and the next prompt uses them without changing earlier turns or the agent default.
entry_points: web session composer; CLI session runtime set|clear; HTTP+UDS session runtime route
qa_status: blocked-verify
bug_ids: BUG-20260828-session-runtime-restart-projection
fix_status: fixed-pending-commit
retest_status: blocked
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-issue-389-cursor-model-final-20260813-222525-271707-lab/qa-artifacts/qa/cursor-alias-prompt.json;/Users/pedronauck/dev/qa-labs/compozy-issue-389-cursor-model-final-20260813-222525-271707-lab/qa-artifacts/qa/cursor-exact-retry.json;docs/qa/reports/2026-08-13-issue-389-cursor-model.md;/Users/pedronauck/dev/qa-labs/compozy-acp-runtime-catalog-20260828-004625-083662-lab/qa-artifacts/qa/evidence/session-runtime-restart-projection.json
last_report: docs/qa/reports/2026-09-16-claude-fable-reasoning.md
overlaps: RT-072; ET-web-runtime-selector-minimal-slider
---

Added by the 2026-08-04 durable ACP session fix. The selected runtime is session-scoped preference state; the effective runtime remains evidence of what the current or last ACP process actually used.

QA 2026-08-04: Claude Fable 5 with Max reasoning survived manual stop, permalink reopen, browser reload, and daemon restart. HTTP readback and UDS CLI both addressed the same session and the next live prompt used the retained selection.

QA impact 2026-08-13: a Cursor selection now persists only when its model is an exact live ACP value.
Reset for a public selection readback and next-prompt continuity walk.

QA impact 2026-08-27: durable selection now preserves typed ACP options and public logical model IDs.
Reset for store, HTTP/UDS/CLI/native, restart, and next-prompt continuity.

QA 2026-08-28: pass after repair. A real stop and daemon restart initially exposed a projection gap;
after the fix, public list/read state retained Grok 4.6, xhigh, Fast, revision 2, and generation 1.
Canonical store, reconciliation, query, resume, and runtime suites pass with `-race`.


QA impact 2026-09-16, issue #655 (verification pending): use the installed Claude adapter in an
isolated daemon and select the exact Fable 5.1 identity from the full list and an existing recent or
favorite row. Compare cold discovery, persisted rows and a resumed session. Record the advertised
model-specific thought levels, choose an effort, submit a real prompt and confirm the effective
runtime plus ACP current value. Switch models while preserving a valid effort and clearing an invalid
one; exercise rapid selection, reload and queued-prompt snapshots. A model with unconfirmed metadata
must not claim provider-managed effort. Failed discovery must preserve prior rows and recover after
refresh. Keep distinct exact model versions and account/profile/workspace scope unchanged.

QA 2026-09-16, issue #655: Selected Low survived browser reload and lab-daemon restart; later Max survived reload and public readback. The next successful applied prompt and queued-prompt execution remain blocked. The installed adapter independently confirmed the account Fable usage limit; a later application attempt also reported native authentication resolution failure. No selected intent was reported as applied. See the current report for public rendered evidence and the remaining recovery steps.

QA impact #2178

1. Open a User-scope session in a named profile. Confirm the API response omits `workspace_id`.
2. Open the model picker and confirm it offers models from the session profile's provider inventory.
3. Select an available model. Confirm the save succeeds through the `@user` route in that profile.
4. Reopen the session and confirm the picker shows the saved model.
5. If the provider inventory fails to load, restore it and select Retry. Confirm the picker recovers.

QA coverage for issue #2599

1. Create an active session without sending a prompt. Save a runtime and record its revision.
2. Inject one metadata write failure. Try to save a different runtime and check that the save returns an error.
3. Check that the active selection, revision, and runtime failure match the previous values.
4. Send the first prompt without a runtime override. Check that the driver starts with the saved model.
5. Retry the save with the recorded revision. Check that the revision increases by one.
6. Repeat with the phone runtime route and the shared runtime route.

The session manager suite covers both runtime setters and Clear with an injected write failure.
