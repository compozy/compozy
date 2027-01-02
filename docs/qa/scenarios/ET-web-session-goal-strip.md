---
id: ET-web-session-goal-strip
area: ET
title: Goal strip above the transcript with window-head lifecycle actions
persona: Bruno
journey: J-26
expected: The newest session-origin Goal renders as one quiet line pinned above the transcript scroller — state dot (accent pulse active · warning blocked/paused · success done · faint moved) + GOAL kicker + objective + "turn a/b · ctx n%" mono facts — expanding to key/value rows (Contract, Run link, Context tokens + nudge threshold, Last verdict, Node/cause mono, Session link for moved goals, Draft goal command / Draft replacement staging /goal into the composer without sending). Pending/unknown context reads "ctx —" with an honest body sentence, never an invented percentage. Exactly one state-gated goal action rides the window head: Approve (needs-approval) > Resume (paused) > Pause (active) > Clear (terminal snapshot only). Goal prompts in the transcript render as one marker line; a failed goal read renders a session-level banner, not a full-bleed tinted bar.
entry_points: web session window head + goal zone; GET session goal; POST session prompt (/goal commands)
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-eng-148-agent-session-control-20260825-014009-304323-lab/qa-artifacts/qa/journey-log.jsonl; qa/screenshots/goal-status-strip.png; qa/screenshots/goal-status-expanded.png; focused web session-goal-header/session-api tests
last_report: docs/qa/reports/2026-08-24-eng-148-agent-session-control.md
overlaps: GL-001, GL-005, GL-006, GL-008
---

story: As a person running goal work I read the goal's state at a glance in one line, reach the single relevant lifecycle action in the window head, and stage goal commands without anything auto-sending.

errors:

inventory: Needs QA — introduced by the session transcript redesign (goal strip + head actions, 2026-07-29).

Issue #756 acceptance: expand a Goal, then **Verification sessions**. The request explicitly selects `type=system` and the bound session parent, with paginated results and transcript links. Loading, failed reads/retry and empty history remain distinct. Verdict-only judges must not appear in the default sidebar/modal or produce bell/toast attention; a finished judge records completed with verified exit and no false stop escalation. Historical parentless judges remain discoverable through the explicit CLI filter.

Issue #1149 QA impact (2026-11-02): a live Goal parked on a verified monitor or delegated child
shows **Waiting**, keeps the same step count, and retains **Pause goal**. Verify the label refreshes
from the durable status stream, then changes back to Active when the wait ends. A wait inspection
failure or a wait exceeding 25 hours shows an attention state with its recorded reason. The
post-fix rendered walk is pending; the canonical strip/header/control component suites cover the
waiting label and pause affordance.

For #1149 attention outcomes, verify that the paused strip displays the wait timeout or unavailable
reason from the snapshot, with its recovery guidance, including after refresh.

At 320px, expand the goal, read the objective, contract and verdict, then open verification sessions. Tab through the run and verification links and confirm focus and the full session name remain visible.

Compare the end of the goal controls with the step count. Check that expanded and collapsed alerts share the same margins.

## Linked Goal in the main chat of an always-on agent (pending)

1. Send `/goal Write the release notes` in the main chat. Confirm the starting state, then the place: own worktree and branch.
2. Send a message in the main chat while the Goal runs. Confirm that the agent answers and the strip stays.
3. Use **Open conversation**, **Pause goal**, **Resume goal** and **Stop goal** from the main chat.
4. Send a second `/goal`. Compare **Replace** and **Keep the open Goal**. Confirm that the first keeps the old conversation.
5. Finish a Goal. Confirm one report card with its result, last verdict, open issues and branch.
6. Repeat outside Git. Confirm the shared folder text. Repeat with a paused agent and with an exhausted daily limit.
7. Select **Stop goal** and leave the question open. Replace the Goal from another window. Expect the question to close and the new Goal to continue.
   Repeat, but disconnect the event stream first and confirm the question. Expect the reason, the new Goal on the strip, and no stop.
8. Repeat at 390 px in Brazilian Portuguese with the keyboard only. Confirm that no text or control is cut.

E2E-004 in `web/e2e/__tests__/agents.spec.ts` covers steps 1 to 3 with the ACP test provider.
