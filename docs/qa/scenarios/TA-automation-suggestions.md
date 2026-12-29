---
id: TA-automation-suggestions
area: TA
title: Review and resolve consent-first automation suggestions
persona: Bruno
journey: J-24
expected: A fresh workspace lists 3–5 workspace-owned pending Job proposals up to the positive configured cap; Create job accepts exactly one proposal through normal Job validation and the lifecycle-command guard, persists a schedulable dynamic Job, and removes the proposal; Dismiss durably latches another proposal across reload; no suggestion crosses workspace boundaries.
entry_points: Web `/jobs`; `*/workspaces/{workspace_id}/automation/suggestions*`; CLI `automation suggestions`; native `compozy__automation_suggestions_*`; config `automation.suggestions.pending_cap`
qa_status: blocked-verify
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: `internal/automation/suggestion_catalog.go`; `internal/automation/manager_suggestion.go`; `internal/store/globaldb/global_db_automation_suggestions.go`; `web/src/systems/automation`;/Users/pedronauck/dev/qa-labs/compozy-qa-ta-replay-20260730-062156-531636-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-07-28-untested-full.md
overlaps: TA-052
---

Exercise first-list catalog seeding, one accepted Job through its first scheduler fire, one durable
dismissal across reload, configured-cap enforcement, concurrent acceptance, lifecycle-command
rejection, structured parity, and workspace isolation. This file flags the new behavior for the next
QA cycle; no QA replay has run.

Phase C planning 2026-07-19: persona normalized to Bruno; settles US-008 (A1, ADR-007; Safety
Invariant 16). The starter catalog uses the `catalog` source.

Forensic evidence contract (SD-006) — each item cites timestamp, exact command, observed output:

- Fresh-workspace seed listing (3–5 pending, workspace-scoped) and the suggestions-card screenshot.
- Accept → job row + first scheduler fire; the CAS conflict (`ErrSuggestionResolved`) under
  concurrent resolution.
- The dismissal latch proven by a re-emission attempt, the pending-cap enforcement at insert, and
  the rejected lifecycle-command prefill (nothing persisted).

## Missing project folder

QA impact 2026-12-24 (unverified): the list and Dismiss need only the registration of the workspace.

1. List the suggestions of a project so that the starters exist. Then move the project folder away.
2. List them again on HTTP, UDS and the CLI. Expect the stored suggestions and no new ones.
3. Dismiss one. Expect that the next list does not contain it.
4. Accept another one. Expect status `410` with the code `workspace_root_missing`, no Job, and a suggestion that stays
   pending.
5. Put the folder back and accept the same suggestion. Expect one Job.

## Routine suggestions

1. Request the same report in two conversations of one profile and project. Wait for the daily scan.
2. Check that one usage suggestion links both messages. Confirm that the scan created no schedule.
3. Try to accept it as an agent. Expect HTTP and UDS status 403 with `person_only`.
4. As the operator, use `automation suggestions accept <id> --job '<JSON>'` with a complete edited job and a different weekday.
5. Restart the daemon. Check that one schedule uses the new weekday and that the stored proposal matches it.
6. Dismiss another routine. Check that it stays dismissed for 30 days. The catalog dismissal remains permanent.
7. Disable `agents.always_on.routine_suggestions`. Check that the next scan creates no routine.
