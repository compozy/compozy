---
id: ET-web-session-continue
area: ET
title: Continue a session with another agent from the web
persona: Bruno
journey: J-14
expected: A user session's row menu (sessions modal, window sidebar, agent detail) and its window overflow offer "Continue with another agent…" (in the row menu under "New from this ▸") (absent for archived, spawned, coordinator, and system rows). The dialog ("Continue with another agent", eyebrow "Operate · Session") preselects the first agent that is not the source's, shows the daemon-measured context line ("Carries over N messages · X KiB", or "Carries over K of N messages · X KiB" plus "M earlier messages omitted to fit the context budget.", "A turn is still in progress; it will not be carried over." for a running source), keeps Continue disabled while measuring (bounded: past 15 s the line reads "Measuring this session's context took too long."), and after a failed or slow measurement ("Couldn't measure this session's context.") shows "The conversation still carries over." with "Try again" and keeps Continue available, shows a Route select ("Default" + "Route n · provider · model", with an account suffix when two routes collide) only for agents that declare fallback routes and then hides Runtime (route XOR runtime), accepts an optional first message, and defaults Open in to New window. Continue shows "Starting the new session…" with Cancel and the close button still available (they stop waiting; a child the daemon already created stays in the list); a submit that outlives 60 s reads "Starting the new session took too long. Try again; if it was created, it opens." and Continue replays the same idempotency key. Continue creates exactly one child, and opens it in a new window (This window retargets the current window instead; lists outside a session window always open a new window). The child's status line shows the neutral pill "Continued from {source agent}" linking to the source; its transcript starts with the hairline divider "Continued from {source title}" (alone above "Nothing said here yet" before the first message); the inspector shows Origin "continue · from {agent}" and Seed "replay". The source window and transcript are unchanged. A rate-limited or unauthenticated turn whose next step is handoff shows "Continue this session with another agent or route." with a "Continue with another agent…" button that opens the same dialog for that session; nothing is created until Continue. The dead-runtime banner reads "Restart in a new session" and creates a recovery child. No surface in this feature is danger-toned except refusal text.
entry_points: web session window overflow (continue-menu-item); composer agent picker (session-composer-agent-select, session-composer-agent-switch-note); session row overflow (session-row-continue-{id}) in the sessions modal, window sidebar, and agent detail; provider-error marker (provider-error-continue); SessionContinueDialog (session-continue-dialog, session-derive-preview, session-continue-route-select, session-derive-placement, session-continue-submit); SessionOriginPill (session-origin-pill); SessionContinueDivider (session-origin-divider); inspector Origin section (ledger-origin, ledger-seed); dead-runtime banner; GET …/derive/preview; POST …/continue
qa_status: untested
bug_ids: BUG-20260928-agent-resource-drops-fallback-chain; BUG-20260928-derive-budget-ignores-workspace-overlay; BUG-20260928-derive-retry-creates-second-child; BUG-20260928-derived-child-empty-state-hidden; BUG-20260929-derive-refusal-below-fold; BUG-20261006-derived-child-runtime-not-selected; BUG-20261006-derived-child-nested-under-source
fix_status: fixed
retest_status: pending
fix_commits: uncommitted (review round 1 QA re-walk)
evidence: docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-reopen-measuring.png; docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-committed-child-after-fix.png; docs/qa/evidence/2026-09-28-session-continue-fork-b2/journey-log.jsonl; docs/qa/evidence/2026-09-28-session-continue-fork-b2/continue-route-child-window.png; docs/qa/evidence/2026-09-28-session-continue-fork-b2/dead-runtime-banner.png; .compozy/tasks/session-continue-fork/evidence/visual/task_04/
last_report: docs/qa/reports/2026-11-09-issue-1424-continue-preflight.md
overlaps: ET-cli-session-continue; RT-session-derive-retry; RT-provider-error-handoff; ET-web-session-sidebar-threads; ET-web-sessions-catalog-modal; ET-web-session-context-sidebar
---

Planning 2026-09-28 (session-continue-fork task_04): new behavior. Walk against a lab daemon with two
agents (acpmock `multi_agent_fixture.json` alpha/beta, or real Codex + Claude) and, for the route
row, an agent whose `fallback_chain` declares two routes on the same provider/model with different
commands:

1. Prompt a session on the first agent. Open its window → overflow → "Continue with another agent…".
   The dialog preselects the other agent; the context line reads "Measuring…" then
   "Carries over N messages · X KiB"; Continue enables only then.
2. Choose the routed agent: the Route select lists "Default" and "Route 1/2 · provider · model",
   the colliding route carrying "· abcd…"; choosing a route hides Runtime.
3. Continue with a first message and New window: a second window opens on the child; the pill reads
   "Continued from {source agent}" and opens the source; the divider sits above the child's first
   message; the source window still shows its turns and `GET …/transcript` on it reports the same
   `max_sequence` as before.
4. Continue again with This window: the current window retargets to the new child; no extra window.
5. Continue without a message: the child shows the divider alone above "Nothing said here yet".
6. From the sessions modal row menu and agent detail row menu: the item is present for user rows,
   absent for archived and spawned rows; the child always opens in its own window.
7. Rate-limit a user session's turn (RT-provider-error-handoff): the marker offers
   "Continue with another agent…"; the dialog opens for that session; `GET /api/sessions` lists no new
   session until Continue.
8. A dead runtime shows "Restart in a new session"; it creates a child with lineage kind `recovery`.
9. Stop a continued child and open its inspector: Origin "continue · from {agent}", Seed "replay".
10. Continue a Codex session on the same agent with Runtime → a Claude model: the child's composer
    shows that Claude model before any message (`runtime.selected` on the child, revision 1), and its
    first prompt binds Claude. With Runtime left at the agent default, the composer shows the default.
11. Every session list (window sidebar, sessions modal, agent detail) shows the continued child as a
    top-level row: the source row has no thread count for it and the child is not indented. Its
    origin stays on the pill, the divider, and the inspector.
12. Hold the source's preview response (lab proxy or a busy daemon): after 15 s the line reads
    "Measuring this session's context took too long." with "Try again"; Continue stays available and
    creates the child. Try again reads "Measuring…" and then the measured line.
13. Hold the continue response: "Starting the new session…" with Cancel enabled; Cancel closes the
    dialog at once. Reopen and hold past 60 s: the timeout sentence appears; Continue again opens the
    child the first request created (same `idempotency_key`, `replayed: true`), never a second one.
14. The child's window opens on its transcript without the loading skeleton (the by-id read is
    seeded). Make the daemon fail a by-id read with a 5xx: the window reads "Couldn't load this
    session" with "Try again", never "Couldn't find this session".
15. Inherited conversation (#1885 C): above the divider the child shows a collapsed row
    "Earlier conversation · {n} messages" and requests nothing until it is expanded. Expanded, it
    reads the source through the derive cut, newest 50 rows first, with "Show earlier messages"
    paging older rows; the rows have no Edit message or Fork from here and do not appear in the
    child's find, outline or message totals. The panel reads "The agent gets the last {k} of {n}
    messages." (or "all {n} messages") from the child's derivation. Delete, archive or rewind the
    source, then expand on a fresh window: "The source conversation is no longer available. The
    agent's carried context is unaffected."; the child still sends and answers normally.

16. Composer agent picker (issue: switch agents from the composer): in a local user session window
    the composer row starts with the agent picker showing the session's agent; the list has no
    always-on agents. Choose another agent: "Send continues in a new session" replaces the model
    picker. Send "Implement the spec": exactly one `POST …/continue` with that `agent_name` and
    `message`, the window retargets to the child (pill "Continued from {source agent}"), the
    child's first turn is that message, and the source transcript is unchanged. Choose the own agent
    again before sending, or select Cancel beside the note: the model picker returns and the send
    prompts the source. `/side why?`
    with a switch armed opens a side chat and creates no session. A send with an attached file,
    with or without text, keeps the draft and shows "Files can't go to another agent yet. Send the
    message alone." A staged terminal excerpt goes into the child's first message and its chip
    clears. A refusal after the child was created shows "The new session was already created."
    with "Open new session", which opens the child in this window. If the switch stops being offered while an agent is chosen
    (for example, a failed always-on instances read), the row shows "Agent switch unavailable"
    with Cancel, and a send is refused with "Can't switch agents right now. Try again, or cancel
    the switch." It never prompts the source session. An always-on main has no picker.

17. Join a remote computer. Start a session in a non-default profile with an on-demand agent
    that exists only on that computer. Open the remote session while a local project is active.
    - Confirm the composer lists the remote profile's on-demand agents. Choose another agent.
    - Stage a terminal excerpt. Attach a file and try to send. Confirm the draft stays in the composer.
    - Remove the file and send. Confirm the child opens in the same window on the remote computer.
    - Confirm the child's first message includes the excerpt. Confirm the source transcript stays unchanged.
    - Open **Continue with another agent** from the remote session's menu. Confirm the agent list and preview use the remote profile.
    - Choose **New window** and continue. Confirm the child opens on the active desktop with the remote computer selected.
    - Open a remote session from the sessions modal or a notification while a local project is active.
    - Confirm the open waits for the active desktop to load. Confirm the local project stays selected.
    - Repeat from a remote User session. Confirm the same profile owns the child.
    - Open Continue in both scopes. Confirm the runtime selector uses the source profile's providers.
    - Use a device with `sessions:operate` and without `settings:write`. Confirm the composer and dialog show the refused catalog read.
    - Check that an always-on main, an archived session, and a spawned session have no picker.

Automated evidence for the remote cases: `use-session-window-agent-switch.test.tsx`,
`session-continue-dialog.test.tsx`, `sessions-modal.test.tsx`, `use-attention-jump.test.tsx`,
`use-os-palette-root.test.tsx`, and the workspace detail suite in `workspace_handlers_test.go`.

Automated evidence at authoring time: `session-continue-dialog.test.tsx`, `use-session-derive.test.ts`,
`runtime-activity-notice.test.tsx`, `session-status-line.test.tsx`, `session-thread.test.tsx`,
`session-inspector.test.tsx`, `sessions-modal.test.tsx`, `use-session-topbar-slot.test.tsx`,
`session-window-content.test.tsx`. Web E2E `web/e2e/__tests__/session-derive.spec.ts` (E2E-001 written,
E2E-004 `fixme` until acpmock can rate-limit a prompt) — not run by task_04. task_08 owns the walk,
the E2E run, and the visual-contract bundles (VC-01..03, VC-06..10, VC-16, VC-18..22).

Automated evidence 2026-09-28 (session-continue-fork task_08, part A; not a walk verdict): E2E-001 and
E2E-004 in `web/e2e/__tests__/session-derive.spec.ts` pass against the daemon-served e2e fixture
(focused Playwright run with the lane's `COMPOZY_TEST_DAEMON_BIN`/`COMPOZY_TEST_ACPMOCK_DRIVER_BIN`/
`COMPOZY_WEB_DIST_DIR`). E2E-004 is no longer `fixme`: it uses `handoff-agent` from
`internal/testutil/acpmock/testdata/provider_error_fixture.json`, whose `fail_prompt` driver_control
step fails the second prompt with "429 rate limit exceeded". Storybook: every
`session-continue-dialog.stories.tsx` and `session-origin.stories.tsx` story renders from a static
build with no page error. The walk (steps 1–9) remains with task_08.

QA walk 2026-09-28 (task_08 part B2, lab daemon + headless Chromium, acpmock): steps 1–9 walked. Step 1: overflow → dialog, beta preselected, preview measured, Continue enabled. Step 2: route-agent Route 1/2 with `· 541a…`/`· 4dc4…` suffixes; choosing a route hides Runtime. Before the fix, submitting any route failed with `route_not_found` (BUG-20260928-agent-resource-drops-fallback-chain). Step 3: New window + first message → child `sess-b946f53737c279ea`, pill "Continued from alpha" focuses the source, divider above the first message, source `max_sequence` 6 unchanged. Step 4: This window retargets the window in place. Step 5: no message → divider + "Nothing said here yet" (only after BUG-20260928-derived-child-empty-state-hidden). Step 6: sessions modal and agent-detail row menus offer both verbs on user rows, the archived row has neither, Open in is hidden, and the child opens in its own window. Step 7: see RT-provider-error-handoff. Step 8: "Restart in a new session" → `lineage.kind: recovery`. Step 9: inspector Origin/Seed read correctly. Found and fixed along the way: the workspace overlay budget was ignored (BUG-20260928-derive-budget-ignores-workspace-overlay), and a retry after a post-commit 422 duplicated the child (BUG-20260928-derive-retry-creates-second-child). Visual bundles VC-01..03, 06..10, 16, 18..22 PASS. Verdict: pass (after fixes). Report: `docs/qa/reports/2026-09-28-session-continue-fork-exec-b2.md`.

Review round 1 2026-09-28 (W3, web; retest owed on the next walk):
- Runtime speed is always explicit on the wire: a fast-default agent switched to normal in the Runtime picker submits `runtime.speed: "normal"` (before, `normal` was omitted and the daemon restored fast). Walk: choose an agent whose default speed is fast, turn Fast off, Continue, and confirm the child's runtime speed is normal. Regression: `session-continue-dialog.test.tsx` "Should send normal speed when a fast-default agent is switched to normal".
- A reopened dialog reads "Measuring…" with Continue disabled until its own preview answers; the previous open's size is never shown (`useSessionDerivePreview` accepts only an answer fetched after this mount). Regression in `session-fork-dialog.test.tsx` (the Continue dialog shares the hook).
- A plain fresh session whose transcript holds only hook status events now shows the generic empty state "Send {agent} a message to get started." (the report's Decision for a Human, option 1); the derived child's step 5 behavior is unchanged.

## 2026-09-29 re-walk (review round 1) — PASS (after fix)

Bruno, lab `…-r1-rewalk-…` (web served from `COMPOZY_WEB_DIST_DIR`, headless Chromium 1440×900).
- Explicit normal speed: agent `fast-cursor` (`--speed fast`, cursor `composer-2.5`, whose catalog advertises fast). In Continue the Runtime trigger read "Composer 2.5, fast speed requested", with the speed switch `aria-checked=true`. After it was switched off, the POST body was `runtime: {provider: cursor, model: composer-2.5, speed: "normal"}`, and the child's persisted meta has `speed: normal`. No message was sent, so the child never bound (no provider cost). Paper cut: an unbound child's public reads show `Speed --`, so the requested speed can be seen only after bind.
- Reopened dialog: measured "Carries over 2 messages · 331 B", then closed; the source was prompted from the CLI and the dialog reopened with the preview response held. It read `Measuring…` (`data-state=measuring`) with Continue disabled. After release it read "Carries over 4 messages · 661 B", enabled.
- Committed child (`bad-model` + first message → post-commit 422): the refusal, "The new session was already created." and **Open new session** rendered below the fold of the 604 px window, so nothing visible changed after Continue (BUG-20260929-derive-refusal-below-fold, fixed: the outcome scrolls into view). After the fix it is visible without scrolling, and **Open new session** opens the child window with the pill "Continued from alpha".
Evidence: `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-fast-switched-normal.png`, `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-reopen-measuring.png`, `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-committed-child.png`, `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-committed-child-after-fix.png`, `docs/qa/evidence/2026-09-29-session-continue-fork-r1-rewalk/w-committed-child-opened.png`.

qa-impact: 2026-09-30 shell-rail polish P6 — with the new default `new_window_policy = tab`, Open in › New window now asks for a split explicitly so the child still opens in its own window beside the source (unchanged from the walked behavior; session-derive E2E-001 covers it). Flag only.

Fix 2026-10-06 (desktop v0.3.0 report): a child continued with Runtime → Fable 5 from a Codex source
opened with GPT-6.1-Sol in the composer and nested under its source in the sidebar
(BUG-20261006-derived-child-runtime-not-selected: the derive set the child's runtime fields but no selected runtime, and an
unbound session publishes no effective runtime, so the composer fell back to the agent default and
its first prompt sent it; BUG-20261006-derived-child-nested-under-source: the sidebar nested every `parent_session_id`,
ignoring `lineage.kind`). Steps 10–11 cover the fix; reset to untested for the next QA cycle.
Regressions: `TestContinueSession` "Should select the chosen runtime on the unbound child and bind
it", `use-session-prompt-runtime.test.tsx` "Should prefer an unbound session's selected runtime over
the agent default", `session-hierarchy.test.ts` "Should keep continued and forked sessions top-level
while spawned children nest".

## Displayed runtime selection regression

From a Claude conversation, open Continue and choose a Codex agent whose displayed runtime is
GPT-6-Astra / High / Normal. Keep the displayed defaults untouched, submit, and confirm the
request contains all four runtime fields. Repeat by editing the runtime picker, including Fast
when the provider advertises it, and with/without a first message. The new composer's choice and
each user event's `prompt_runtime` must agree with the confirmed selection. A target with a
failing command and a working Claude fallback must show the committed child's launch error
instead of running Claude. See the [targeted report](../reports/2026-11-09-issue-1414-continue-runtime.md).
With an inherited ACP permission mode, changing only Fast or reasoning must not send that mode
as an explicit override. Advanced controls must show inherited values even if the catalog's defaults
differ; editing an advanced switch submits that difference without copying unchanged inherited values.
If a model advertises selectable levels and the agent's effort is absent from those choices,
Continue must explain the refusal and allow choosing a supported effort. A missing model or an
unobserved level set must preserve the chosen effort and let the daemon validate it.
If a model advertises only `none` while the agent carries a reasoning level, Continue refuses
before creating a child and directs the user to choose another model or agent. Choosing a model
that supports that level then allows submission.
Cursor's advertised effort/speed pairs are checked together; unknown pair metadata is left to
the daemon. Correcting an invalid runtime clears its local refusal without clearing an unrelated
daemon submission error.
For Cursor models, an omitted effort is checked against the model's advertised default while the
request keeps it omitted, and an advertised thinking requirement is refused until the Thinking
control satisfies it. A message-only edit keeps a local refusal visible.
Provider default on an inherited advanced option launches the displayed advertised default as an
explicit value; with no advertised default, Continue asks for a value. An inherited unrestricted
option listed in `effective_runtime.policy_excluded_acp_options` shows the policy-effective value
and is never submitted. An explicit advanced choice removed by a catalog refresh is refused with
its name until the model is reselected; a model with no observed descriptors stays daemon-validated.

## Deleted root ancestor regression

1. Create and prompt session A, fork A into B, then fork B into C.
2. Delete A while keeping B and C.
3. On C, choose **Continue with another agent** and submit (choose a different agent for Continue).
4. Confirm the child opens successfully and carries C's conversation. Its lineage parent and root
   both identify C; its kind matches the operation and its historical depth is C's depth plus one.
5. Confirm C's stored lineage and transcript remain unchanged. Repeat after restarting the isolated
   lab daemon to cover persisted sources.

The session-manager regression is `TestDeriveLineageReadModel/Should_derive_*_after_the_root_ancestor_was_deleted`.
The inherited-root workspace rejection remains owned by `TestCreateUserSessionRecordsProvenanceLineage`.
The deleted-root UI walk and restart persistence checks passed on 2026-10-21; see
[the targeted QA report](../reports/2026-10-21-issue-883-deleted-root.md).
