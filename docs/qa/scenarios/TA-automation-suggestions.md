---
id: TA-automation-suggestions
area: TA
title: Review and resolve consent-first automation suggestions
persona: Bruno
journey: J-24
expected: A fresh workspace lists 3–5 workspace-owned pending Job proposals up to the positive configured cap; Create job accepts exactly one proposal through normal Job validation and the lifecycle-command guard, persists a schedulable dynamic Job, and removes the proposal; Dismiss durably latches another proposal across reload; no suggestion crosses workspace boundaries. A usage suggestion includes evidence from distinct conversations. Only an operator can accept it or edit a proposed job.
entry_points: Web `/jobs`; `*/workspaces/{workspace_id}/automation/suggestions*`; CLI `automation suggestions`; native `compozy__automation_suggestions_*`; config `automation.suggestions.pending_cap`
qa_status: blocked-verify
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: `internal/automation/suggestion_catalog.go`; `internal/automation/manager_suggestion.go`; `internal/store/globaldb/global_db_automation_suggestions.go`; `web/src/systems/automation`;/Users/pedronauck/dev/qa-labs/compozy-qa-ta-replay-20260730-062156-531636-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-07-28-untested-full.md
overlaps: TA-052, RT-always-on-day-away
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

## Routine from a first task

1. Complete a text task. Select **Make it a routine** twice. Expect the same pending suggestion and no scheduled job.
2. Check the task, project and schedule in the editor. Confirm that the suggestion excludes the pasted text.
3. Verify `person_only: true`. Attempt acceptance from an agent. Expect refusal and no job.
4. Change the schedule as the operator and accept once. Verify exactly one job with the edited schedule.
5. Try a failed, canceled and interrupted run. Verify that none can create a suggestion.
6. Complete a text task with `--workspace @user`. Run `compozy first-task routine <run-id> --workspace @user` twice.
7. Expect one pending global suggestion in that profile. Check that it requests fresh text and contains no pasted text.

## Missing project folder

QA impact 2026-12-24 (unverified): the list and Dismiss need only the registration of the workspace.

1. List the suggestions of a project so that the starters exist. Then move the project folder away.
2. List them again on HTTP, UDS and the CLI. Expect the stored suggestions and no new ones.
3. Dismiss one. Expect that the next list does not contain it.
4. Accept another one. Expect status `410` with the code `workspace_root_missing`, no Job, and a suggestion that stays
   pending.
5. Put the folder back and accept the same suggestion. Expect one Job.

## Routine suggestions from use

Use a controlled clock and a registered project named `site`. Record the profile, project and session IDs.
Keep room under the pending cap. Use a fresh prompt for each independent case.

1. Ask for “Prepare the weekly inventory report” twice in the same conversation. Run the next daily scan.
   Expect no usage suggestion. Repeat across two projects or profiles. Expect no combined suggestion.
2. Ask again in a second conversation in the original project within 30 days. Let the daily scan finish.
   Expect one `usage` suggestion. Confirm the count includes all three requests and the links open the two cited conversations.
3. Compare the proposed schedule and original instruction with the source messages. Confirm no job exists.
   Delete one cited conversation in a separate case. Expect a deleted-conversation label without a broken link.
4. Open **Review and create**. Expect the original project, agent, instruction, frequency and **Do the work**.
   Change the weekday. Cancel. Reopen and verify the original suggestion remains pending.
5. Use agent credentials to accept the usage suggestion through HTTP and UDS. Expect `403 person_only`.
   Try an edited catalog suggestion as that agent. Expect the same refusal. Preserve the existing unedited catalog flow.
6. As the operator, submit an invalid schedule. Confirm no job exists and the suggestion remains pending.
   Then save a valid edited weekday. Restart. Compare the accepted payload and the single job with the edited values.
7. Repeat with two clients on another suggestion. Submit distinct weekdays concurrently.
   One client must succeed. The other must see a conflict. Only the winning weekday can reach the scheduler.
8. For the CLI case, set `id` to a fresh suggestion ID. Set `edited_job` to a complete job request in JSON.

   ```sh
   compozy automation suggestions --workspace site -o json
   compozy automation suggestions accept "$id" --workspace site --job "$edited_job"
   compozy automation suggestions --workspace site --status accepted -o json
   ```

9. Run another scan with a matching schedule. Vary the job name, case and whitespace in the prompt.
   Expect no duplicate. A request older than 30 days cannot supply the second conversation.
10. Dismiss a different usage suggestion. Repeat its request in two fresh conversations near the end of the hold.
    Before 30 days, expect no suggestion. After 30 days, expect one reopened suggestion with fresh evidence.
    Check the catalog dismissal again. It remains permanent.
11. Supply four eligible groups with five free slots. Expect at most three new suggestions in a scan.
    Fill all five pending slots and scan again. Expect no sixth suggestion. Repeat with a lower configured cap.
12. Disable `agents.always_on.routine_suggestions`. Submit a new pair of requests and scan again.
    Expect no new usage suggestion. Existing jobs and pending suggestions remain unchanged. Restore the setting.

## Act and Check schedules

Use the job from the edited suggestion and an existing Check job. Give each an isolated fixture source.
Record the mode before and after restart. Keep the initial approved check-in policy for comparison.

1. In Web and chat, create a schedule for an always-on agent. Expect **Do the work** by default.
   Confirm an empty instruction blocks creation. Keep existing `check` and `report_always` jobs in their original modes.
2. Set the Act instruction to “Read inventory.csv and write the total to reports/inventory.md”.
   Select **Run now** during an operator turn. Expect the operator turn to finish first.
3. Confirm one queued prompt with kind `automation_act` and ID `job:<run_id>`. Check that triage receives no event.
   The run stays open until the turn ends. Compare the actual file total with the source and companion activity.
4. Repeat with a restart before queue insertion, after insertion and after dispatch. Include a stopped session with a waiting prompt.
   For each case, expect one run, one turn and one file update. Compare the queue receipt and run ID.
5. Pause the agent after admission and before dispatch. Repeat with an exhausted budget, expiry and a missing required read.
   Confirm no write in each case. Check the recorded reason. Repeat while the agent is already paused at admission.
6. Author an Act job from a less privileged agent with narrower project access. Expect a child session with both restrictions.
   Approve a held step. Confirm the retry stays in that child. The main session gets the result and keeps its level.
7. Select **Check quietly**. Approve one fixture write and one automatic action in the check-in policy.
   Run the schedule. Expect the required read, one approved write and one automatic action with evidence.
8. Revoke that approval. Repeat. Confirm no write or automatic action. Inspect the report for the reason.
   Repeat in **Always send a report** and **Preview read**. Both retain their write restrictions.
9. Try Act on webhook and event triggers through Web and the API. Expect a reason and no saved Act trigger.
10. Change a schedule with **Verified clean** to **Do the work**. Use a fixture that fails the next run.
    Check **Last run failed** in Check-ins and the companion panel.
    Confirm that the Automations list, rule summary and schedule details omit **Verified clean**.
    For a new Act schedule without a run, expect **No runs yet** in Check-ins.
11. Record job and run IDs, before and after values, redacted effects and source evidence.
    Continue the held-send case in [A day away](RT-always-on-day-away.md).
