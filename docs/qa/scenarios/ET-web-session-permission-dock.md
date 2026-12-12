---
id: ET-web-session-permission-dock
area: ET
title: Permission and clarification decisions dock on the composer
persona: Théo
journey: J-answer-agent-requests
expected: A pending permission docks above the composer (fused corners) with buttons only for the decisions the runtime offers; keys 1–4 map to allow-once / allow-always / reject-once / reject-always, key 4 firing even while the reject split menu is closed; digit shortcuts ignore focused inputs; resolving leaves a one-line receipt in the transcript for BOTH outcomes (allowed and rejected). A pending clarification docks with 30px choice rows on keys 1–9, and, when free text is allowed, a “Something else…” row that opens the free-text form; questions without choices show the form directly (Enter submits, Shift+Enter breaks); the deadline hint is static, sans with tabular figures, and never ticks; submitting/retryable errors render as quiet dock status lines; multiple pending decisions queue with a sans tabular "1/N" counter, permissions first. No text in the dock family renders below 11px or in mono except the choice keycaps.
entry_points: web session window composer zone; POST session approve; session clarifications REST
qa_status: partial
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

2026-09-05 qa-impact (sessions-stability task_02, Web slice, receipt attribution): the transcript's
decided-permission receipt now names who decided only from the daemon's resolved interaction row
(`GET …/sessions/{id}/interactions?status=resolved`, field `resolved_by`); the transcript part carries
the decision but no actor, so the previous hardcoded "Not allowed by you" is gone. Leads by actor:
`operator`/`operator:*` → `Not allowed by you · <subject>` (allows keep the bare `Allowed <subject>
once`); `timeout` → `Timed out before anyone answered · <command> did not run` (generic tools:
`Timed out before anyone answered · <tool> — <subject>`); `provider`/`system` → `Allowed by the
runtime · …` / `Not allowed by the runtime · …` (never asserts whether a question was shown:
`provider` is also the daemon's fallback actor); `agent_session:<id>` → `Allowed by another
agent · …` / `Not allowed by another agent · …`; no row or an unknown actor → neutral `Not allowed ·
<subject>` and the bare `Allowed …`. The receipt exposes `data-actor` (`you` | `agent` | `timeout` |
`runtime` | `unknown`) next to `data-decision`. The Web reads `?status=resolved` while a decided
receipt is on screen and once more per newly decided ask (no polling), so a decision made in the dock
attributes itself on the next render after the daemon's transcript event. Re-walk: (1) decide an
ask in the dock → receipt reads "Not allowed by you" / "Allowed … once", `data-actor="you"`, and
`GET …/interactions?status=resolved` shows `resolved_by: "operator"`; (2) let an ask sit past
`permission_timeout` → receipt reads "Timed out before anyone answered · <command> did not run",
`data-actor="timeout"`, the row says `resolved_by: "timeout"`, and neither "by you" nor "provider"
appears; (3) an agent with `permissions.mode = approve-all` → allowed receipts read "Allowed by the
runtime", `data-actor="runtime"`; (4) reload the window → the same attributions render from the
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

2026-12-12 follow-up to #1155. Approve a native command between completed calls with a
different provider call ID. The dock clears and the calls share one summary. Expand it and
check that the receipt appears once in transcript order as a separate step. An exact ID
match still places the receipt under its call. Repeat with a rejection, cancellation and
timeout. Each must stay outside the group. An isolated approval remains readable.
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
