---
id: ET-web-session-permission-dock
area: ET
title: Permission and clarification decisions dock on the composer
persona: Théo
journey: J-answer-agent-requests
expected: A pending permission docks above the composer (fused corners) with buttons only for the decisions the runtime offers; keys 1–4 map to allow-once / allow-always / reject-once / reject-always, key 4 firing even while the reject split menu is closed; digit shortcuts ignore focused inputs; resolving leaves a one-line receipt in the transcript for BOTH outcomes (allowed and rejected). A pending clarification docks with 30px choice rows on keys 1–9, and, when free text is allowed, a “Something else…” row that opens the free-text form; questions without choices show the form directly (Enter submits, Shift+Enter breaks); the deadline hint is static, sans with tabular figures, and never ticks; submitting/retryable errors render as quiet dock status lines; multiple pending decisions queue with a sans tabular "1/N" counter, permissions first. No text in the dock family renders below 11px or in mono except the choice keycaps. A held action survives restart. The first decision fixes the version. An uncertain send has one question and no automatic retry.
entry_points: web session window composer zone; POST session approve; session clarifications REST; Needs you; compozy approvals show; agent instance operations
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-qa-et-current-source-20260730-061655-910372-lab/qa-artifacts/qa; docs/qa/reports/2026-08-20-ui-normies-retry.md; docs/qa/reports/artifacts/2026-11-03-stays-on-hardening-qa/ (2026-11-03 always-on QA walk)
last_report: docs/qa/reports/2026-11-03-stays-on-hardening-qa.md
overlaps: RT-session-clarification-roundtrip
---

2026-08-20 retry: skipped by explicit user instruction. No permission or clarification decision was submitted.

story: As a person steering an agent I decide permissions and answer questions right at the composer without chasing a sticky card through the transcript, and the transcript keeps a truthful one-line record of every decision.

errors:

inventory: Needs QA — introduced by the session transcript redesign (composer decision dock, 2026-07-29).

Permission attribution uses `resolved_by` on the permission event when available.
Compare it with the durable permission interaction for that request. Check the following actor labels.
`operator`/`operator:*` → `Not allowed by you · <subject>` (allows keep the bare `Allowed <subject>
once`); `timeout` → `Timed out before anyone answered · <command> did not run` (generic tools:
`Timed out before anyone answered · <tool> — <subject>`); `provider`/`system` → `Allowed by the
runtime · …` / `Not allowed by the runtime · …` (never asserts whether a question was shown:
`provider` is also the daemon's fallback actor); `agent_session:<id>` → `Allowed by <agent> on
<computer> · …` / `Not allowed by <agent> on <computer> · …` from the structured `resolver`. An agent
of this computer has no computer name. An old record without `resolver`, or a hidden agent, →
`Allowed by another agent · …` / `Not allowed by another agent · …`; no row or an unknown actor → neutral `Not allowed ·
<subject>` and the bare `Allowed …`. The receipt exposes `data-actor` (`you` | `agent` | `timeout` |
`runtime` | `unknown`) next to `data-decision`. The Web reads `?status=resolved` while a decided
receipt is on screen and once more per newly decided ask (no polling), so a decision made in the dock
attributes itself on the next render after the daemon's transcript event. Re-walk: (1) decide an
ask in the dock → receipt reads "Not allowed by you" / "Allowed … once", `data-actor="you"`, and
`GET …/interactions?status=resolved` shows `resolved_by: "operator"`; (2) let an ask sit past
`permission_timeout` → receipt reads "Timed out before anyone answered · <command> did not run",
`data-actor="timeout"`, the row says `resolved_by: "timeout"`, and neither "by you" nor "provider"
appears. (3) Check the actual actor under `permissions.mode = approve-all`. A policy or rule grant
appears only in the linked inspector or turn audit. (4) Reload the window and compare attributions with the
resolved rows on first load; (5) open a second session window in another workspace whose transcript
reuses a request id → its undecided/unattributed receipt never shows the first session's actor.
Only `kind: permission` rows attribute a receipt (a resolved clarification may share the request
id). Restart-expired receipts (below) are unchanged. Not walked here.

2026-09-05 qa-impact (sessions-stability task_02, Web slice): reset for the restart-expired decision
truth. Pre-crash permission and clarification asks the daemon expires at boot (interaction status
`canceled`, resolution `failed-by-restart`, resolved by `system`) are no longer actionable in the Web:
the composer dock never docks them and the transcript renders a neutral receipt from the durable
interaction row — `Not decided · CompozyOS restarted before you answered — <command> did not run`
for permissions and `Question not answered — CompozyOS restarted before you answered · <question>`
for clarifications. The Web reads `GET …/sessions/{id}/interactions?status=canceled` only while an
undecided ask is on screen (5s control cadence), so a dock left open across a daemon restart
settles within one poll after CompozyOS returns; a window opened after the restart shows the
receipt on first load. Re-walk: pending permission → kill the daemon → restart → the dock clears,
the receipt appears, `GET …/interactions?status=canceled` agrees on the cause.

2026-08-20 qa-impact: reset by the normie-friendly UI foundation pass, which de-mono'd the dock
family — this is the surface where a non-technical person allows or refuses what an agent does, so
it was the pass's highest-value micro-type target. `dock-deadline` and `dock-count` moved from
`font-mono text-[10px]` to sans `text-badge` with `tabular-nums`; `dock-meta` and `dock-status` moved
from `text-[11px]` to `text-form-label`; `dock-key` and `choice.tsx`'s keycap moved from `text-[9px]`
and `text-[10px]` to `text-mono-id` (keycaps stay mono on purpose — they represent physical keys);
`ChoiceHint` moved to `text-form-label`. The prior `expected:` asserted "static mono" and a "mono
1/N", both now false, so the contract text was rewritten alongside the reset.

The decision semantics — which buttons render, the 1–4 and 1–9 key maps, key 4 with the split menu
closed, digit shortcuts yielding to focused inputs, one receipt per outcome, queue order — are
untouched by the pass and are the parts a re-walk should confirm still hold.

QA 2026-09-06 — sessions-stability selected scope: PASS for the adjacent selected canary: a real controlled ACP edit permission persisted across reload, the browser Allow once choice reached the driver, and the same turn finished with its receipt. A separate native clarification rendered in the dock and Staging returned choice0/fallbackfalse with the answered receipt. The integrated report names the public evidence and inspected screenshots. Evidence: docs/qa/reports/2026-09-06-sessions-stability.md.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

#1155 2026-11-02: an allowed receipt whose `tool_call_id` matches a tool in the same message and turn
now renders with that tool, behind its work group, and no longer splits the run; a call still running
shows it once it stops. Rejected, expired, pending and unmatched permissions stay standalone. At the time, native
`compozy__terminal_exec` approvals stayed standalone because they carried a synthetic id. Rendered in Chromium
through the `AllowedReceiptInGroup` story; the dock walk above remains outstanding.

For a manual native approval, check both call IDs before treating the receipt as a separate step.
Keep unmatched manual decisions visible. For automatic grants, use the inspector and turn audit checks in ET-native-tool-approval-grants.
The Chromium captures for `NativeApprovals` and `NativeApprovalsExpanded` cover the
policy decision with fixture data. The live provider walk remains unverified.

B2 hosted-tool denial follow-up (verification pending): let a hosted tool approval
expire without answering. The calling agent receives the existing
`approval_timed_out` reason and text explaining that nobody answered, elapsed
time is not approval, and it should finish unaffected work without repeating the
unchanged request. Explicit rejection retains its existing error identity and
directs the agent to finish unaffected work and report the approval need.

B2 repeat expiry extension (verification pending): expire an approval without an
answer, then request the same action again in the same session. The repeat must
be refused immediately with resolved_by=repeat_denied and no new pending dock.
Release and restore the provider process between those requests; the refusal
must survive. A later human-authored prompt clears the suppression. An agent or
monitor prompt does not clear it. Different action input follows normal policy.

QA verification 2026-11-03 (always-on hardening B2, soh/qa 583415ef5, `agents.always_on.approval_timeout = "2m"`): Partial. One acpmock turn asked twice for the same `git push --force`. The first request expired after 2 minutes with `resolved_by: timeout`. The identical second request was refused in the same second with `resolved_by: repeat_denied`, with no new pending dock (`repeat-expiry-resolutions.json`). A later human prompt for the same action on another always-on main produced a fresh pending request, so a human prompt clears the suppression. Findings: the Web labels the repeat refusal "Not allowed by you", crediting it to the operator. The expiry report reads "Nobody answered in time, so the Run git push session/request_permission request wasn't allowed." (`08-s8-expired-approval.png`), leaking the ACP method name. Not walked: the hosted-tool `approval_timed_out` text, and releasing and restoring the provider process between requests.

QA impact #1545 (CI-only verification; no local runtime walk): repeat an expired daemon-owned
native approval after replacing its provider process. Expect `approval_timed_out` and guidance to
ask for a human prompt, with `repeat_denied` in permission events and no fresh pending dock.
An explicit rejection retains its denial reason. Prompt the session as the operator and verify
that a fresh approval can be requested. Approval is never inferred from elapsed time.

QA impact 2026-12-01 — clarify-text: re-walk a question with choices and `choices_only: false`;
open “Something else…”, verify focus, Enter submission and Shift+Enter, then verify choice submission.
Repeat with `choices_only: true` and with the field absent: neither offers the free-text row.
Confirm a question without choices still accepts text. Integration QA owns this walk.

In a 320px pane with all four decisions enabled, inspect a long subject with the keyboard. Verify that the decision row wraps without clipping or changing its order. Check the irreversible terminal warning before dismissing the request.

## Complete action before an approval

1. Request `compozy__terminal_exec` with `env` that has one plain value and one secret. The dock lists the
   plain value. It names the secret variable as protected and never shows its value.
2. Request a tool with parameters other than its command or file. The dock lists each one.
3. Repeat from a session that an always-on agent started, and from a member of a swarm. Look at the dock of
   the main session and at the team panel. While the details load, the dock names the hidden fields, has no
   allow button, and keys 1, 2 and 5 do nothing. The rejection works.
4. After the details load, the same dock lists them and offers the allow decisions.

QA impact 2026-12-28: this section is new. Not walked.

## Manual decisions and tool outcomes

1. Deny an edit in the dock. Check the matching tool row for a neutral `Declined` pill and `toolOutcome: declined`.
   The path remains visible. The receipt identifies the operator once, even when the tool name equals the resource.
2. Let a second request expire. Expect a warning `Timed out` pill and `toolOutcome: timed_out`.
   A repeat with `resolved_by: repeat_denied` and `original_denial_actor: timeout` retains the timeout attribution.
   Neither denial nor timeout increases the failure count. Both clear the dock even without a tool result.
3. Approve a request manually. Match the receipt to the tool by exact `tool_call_id` or `provider_tool_call_id`.
   The work group shows one visible receipt with the call. The automatic approval audit contains no copy.
4. Repeat without a matching ID. Keep the manual receipt visible separately. Never assign it to a neighboring call.
5. Reconnect and reload in `en` and `pt-BR`. Check localized pills, receipt text and accessible names against the same decisions.

## File and command subjects

1. Request file access. Check that the dock displays the path once.
2. Request permission for a command with a separate resource. Check that both remain visible.
3. Open the decline menu from its grouped button. Check that both decline decisions remain available.

### Decisions during a prompt stream

1. Send a prompt that requests a permission and then a clarification. Keep the session visible.
2. Confirm that the permission appears when its prompt frame arrives. Answer it.
3. Check the network log. The Web requests pending clarifications once a second while the prompt streams.
4. Confirm that the dock shows the question on the next response. Answer the question.
5. Confirm that session detail and queue requests keep their three-second interval during the stream.
6. After the prompt ends, confirm that the transcript resumes and the periodic clarification requests stop.

### Password request next to other decisions

1. Open a permission, a question and a password request in one session.
2. Check that the password request stays above the subagent notice. Check that keys 1 to 4 answer only the permission.
3. Answer the permission and the question. Check that the password request stays open.

### Held decisions and child sessions

1. Queue three held requests in a main session and one permission request in a child session.
2. Approve each main request. Check that the next request appears without selecting **Close**.
3. Check that the child request appears immediately after the third result. Check each receipt in the main transcript.
4. Repeat with a single denied request. Check that its receipt briefly appears and the dock closes.
5. Repeat with a failed action and an uncertain action. Check that both receipts stay open for review.

## Edit a held email while the agent continues

Use an always-on agent at Accept edits. Use two test inboxes and a hosted tool with an editable recipient.
Keep the original live permission and restart checks above in an on-demand session.

1. Ask the agent to send the draft to Ana, then edit an unrelated workspace file.
2. Leave the action pending. Check the title, reason, recipient, body, waiting time and remaining time.
3. Check the file after the turn ends. Both inboxes must remain empty.
4. Open **Needs you** and the session. Match the single request with `compozy approvals show <approval-id>`.
5. Restart the daemon. Reload the session. Check the same ID and expiry. The default lifetime is 72 hours.
6. Select **Edit**. Change the recipient. Discard the changes and check the original address.
7. Submit an invalid recipient for a tool that validates addresses. Check the field error and retained draft.
8. Correct the address. Check that **Approve this version** applies only to the displayed edit. No permanent permission appears.
9. Approve while the other window still edits the original request. Check that submission disables duplicate decisions.
10. Check that the other window announces the winning edit and closes its controls. Its draft must never reach either inbox.
11. Open the linked turn. Compare the final recipient and result with the receipt after reload.
12. Count one message in the corrected inbox, none in the original, and one result wake.

Repeat with a denial and an optional reason. Check the reason in the wake and both empty inboxes.
Let another request expire. Compare the receipt time with `expires_at`. No message should arrive.
Repeat with a tool without editable fields. Check that **Edit** stays hidden.
At 390 and 720 pixels, check both themes and both locales. Use the keyboard to edit, discard and deny.
Check focus after discard. A new hold in an open session announces immediately. Other state changes use polite announcements.

## Resolve an uncertain send once

1. Use a test destination that accepts the email before the connection breaks. Stop the daemon before it receives the result.
2. Restart and compare the destination with `compozy agent instance operations assistant --workspace site --state uncertain`.
3. Check the recipient, content and time. The linked approval and operation count once in **Needs you**.
4. Open the session and companion panel. Find **Was this sent?** without another approval prompt.
5. Select **It was sent** in one view. Check that both views clear after refresh.
6. Check one resolution wake and one delivered message after another restart.
7. Repeat with a connection loss before delivery. Verify an empty destination before selecting **It was not sent**.
8. Confirm that neither answer sends another message. Keep an inconclusive result open.
9. Compare a read-only view. It must not offer a decision.
