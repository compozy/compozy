---
id: always-on-unified
area: ET
title: Unified always-on agents, Companion Panel, scheduled responsibilities, and verified read-only previews
persona: Pedro
journey: J-31
expected: Always-on agents live directly in the Session List and Kanban Board (no legacy avatar strip), support pinning, Session Labels, rotation continuity, Archive Restore, Companion Panel triage (separated Action Proposals vs Pending Skill Reviews, Pick/Snooze/Dismiss/Unsnooze), Paired Daily Budget with truthful unpriced-usage alerts, Heartbeat active days and timezone-aware scheduled responsibilities with verified required_reads, and isolated zero-write Preview read runs across Web, CLI, HTTP/UDS, and native tools.
entry_points: web Sessions window (List & Board); Always-on Companion Panel; Agent Check-ins & Schedules editor; Automations editor; POST /api/agent-instances/{id}/{check,unarchive,reports/{report_id}/{pick,dismiss,snooze,unsnooze}}; compozy agent instance|session|automation CLI
qa_status: untested
overlaps: MS-web-stays-on-placement, ET-web-session-list-pinned, MS-web-stays-on-reports, RT-always-on-daily-spend
---

## Integrated Verification Journey (`E2E-001`)

1. **Everyday `User`-scope creation & placement (`US-001`, `US-007`):**
   - Create an always-on agent from an everyday starter template scoped to `User` (`@user`).
   - Verify the agent's main session appears directly in the Session List under `All projects` and `Group by: Project` (`User` section always first), and is hidden when filtering to a single project workspace.
   - Verify zero legacy top avatar-strip (`AlwaysOnRow` / `AlwaysOnListTop`) elements render anywhere in the Session List or Kanban Board.
   - Verify `Type: Always-on` filters to always-on mains, `Group by: Project` / `Label` / `Status` and `Computers: Separate | Together` render cleanly, and `Needs you` | `Pinned` top tabs are mutually exclusive (with `Needs you` suppressed on `Sort by: Attention first`).

2. **Pinning, Session Labels, Rotation Continuity & Archive Restore (`US-002`):**
   - Pin the active always-on main session, assign a Session Label, and place it in a folder.
   - In a project, open a password request from an always-on main session. Verify that the agent appears in Needs you.
   - Trigger rotation while the request is pending. Verify that the main session stays in place. Deny the request.
   - Trigger main-session context rotation and verify the successor atomically inherits the pin slot, labels, and folder placement while the predecessor is unpinned and rejects stale pin attempts with `409 session_superseded`.
   - Confirm `Later` on an active always-on main returns `409 session_later_instance_main` without stopping the main session, child sessions, or active monitors.
   - Archive the agent. Verify that Archive shows its unpinned current main and the rotated session.
   - Verify that only the authorized current main has `instance_summary` and the agent `Restore` action.
   - Check another profile, workspace, and peer session. None can read the archived agent summary.
   - Use `Restore` (`POST /api/agent-instances/{id}/unarchive`). Verify that only the current main returns to the active list.

3. **Companion Panel, Daily Budget & Read-Only Preview (`US-004`, `US-006`, `US-010`):**
   - Open the always-on main session and toggle the right-region `Companion` panel (`SessionWindowRightRegion` kind `"companion"`). Verify `Escape` inside the panel closes it and restores composer focus, and narrow viewports (`< 900px`) present it as a drawer.
   - Open Check-ins & Schedules settings, configure Heartbeat `ActiveDaysPicker` (`Tue & Wed`) and `TimePicker` active hours, and verify YAML round-trip and `Next check-in` calculation.
   - Read `/api/settings/always-on` with operator credentials. Save the revision and the original inspection patterns.
   - Use UDS to PATCH one inspection pattern. Send the revision as `expected_revision`.
   - Verify the new pattern through HTTP. Confirm that the other settings did not change.
   - Submit the previous revision. Verify HTTP 409 and the current revision.
   - Repeat GET and PATCH with an agent identity. Verify HTTP 403 and no changes.
   - Restore the original list. Verify immediate revocation, including a PATCH that also changes a restart-only key.
   - Configure Paired Daily Budget (USD + token limits), verify partial edits preserve the untouched cap, and confirm a single canonical `@compozy/ui` `<Alert>` appears when unpriced usage is present or daily budget pauses checks.
   - Trigger `Preview read` from both the Companion Panel and the Check-ins editor (`POST /api/agent-instances/{id}/check` with `mode: "read_preview"`). Verify zero writes are enforced, `read_evidence` and `unsatisfied_reads` render truthfully, and no live wake/report rows are mutated.

4. **Scheduled Responsibilities, Verified `required_reads` & Briefings (`US-008`, `US-009`):**
   - Create a scheduled `agent_instance` job with an IANA timezone, `expires_at`, `delivery_mode` (`check` and `report_always`), `respect_quiet_window`, and `required_reads` (both from Check-ins & Schedules and the shared Automations editor, verifying Trigger <-> Schedule tab switching preserves all always-on fields).
   - Approve one `allow_writes` selector and one `auto_accept` action for the agent.
   - Link a second approved action without `auto_accept` to a Check schedule as the operator. Verify read-only triage.
   - Submit two proposals for that action. Verify one queued pick after restart. Inspect `metadata.action_state` on the completed run.
   - Revoke approval before the next queued turn. Verify cancellation, a report, and `action_reason: unapproved`.
   - Run `compozy automation jobs history "$JOB"` in English and Portuguese.
     Verify the action ID, queued or refused state, refusal reason, run status and precheck result.
     Verify that `-o json` keeps the same metadata in both languages.
   - Upgrade with a queued automatic pick. Expect execution only if current approval covers the exact stored prompt.
   - Approve different instructions before the upgrade. Expect cancellation and one failure report.
   - Remove the link with `--action ""`. Verify approved writes and ordinary automatic picks again.
   - Run the `check` job. Verify one approved write, one denied unlisted write, and one automatic pick.
   - Inspect the tool audit and the evidence for each required read.
   - Run the same task with `report_always` and `read_preview`. Verify zero writes and zero automatic picks.
   - Revoke the approval. Verify that the next `check` job denies the write and leaves the proposal for review.
   - Change only `expected_args.threadId` in `config.toml`. Reload the config and verify the next run checks the new thread.
   - Repeat with only `require_complete` changed. Verify the new coverage rule applies.
   - Keep the main busy on an inactive day.
   - Deliver a job with `respect_quiet_window=false` and a deadline before the next active day.
   - Release the main. Verify that the job starts after the minimum retry interval and before expiry.
   - Verify that the session catalog shows `running` during the check and `incomplete_read` after a missing required read.
   - Create ambient activity before the job. Verify that the next ambient check still includes it.
   - Remove the read rules. Compare a successful read, a failed allowed read, and a check without reads.
   - Only success advances `verified_at`. A failed read shows a tool error. A check without reads has no verification badge.
   - Verify a run with incomplete or errored required reads fails closed to `incomplete_read`, surfaces an honest `@compozy/ui` `<Alert>` and per-job `last_read_status`, and never emits a false "nothing new" claim.
   - Without rules, let a read time out. Check the tool name, `observed`, `call_seq` and `call_incomplete` in the occurrence.
   - In the panel and in the report, expect the source and the tool in words, without the `mcp__` ID.
     Two equal failures give one row. The panel names the time of the next check.
   - Repeat with different input, then identical input. Only the successful identical retry clears the failure.
   - Repeat a failed briefing three times. Expect one failure report, no pause and no unattended turns.
   - Verify that a new proposal remains visible with `incomplete_read` and settles its event once.
     Its card must say that there can be more.
   - Verify that a possible write stops retries. A different job must show its own failure.
   - Repeat with a trigger and a failed read. Interrupt the check during the write and restart the daemon.
     Expect one write attempt, a failed check and no pending trigger. Verify that the source positions and digest stay unchanged.
   - Verify a `report_always` job delivers an informational `scheduled_briefing` card in chat with evidence disclosure and no action-proposal buttons.

5. **Proposal Triage (`Pick`, `Snooze`, `Dismiss`, `Unsnooze`) & Retention (`US-003`, `US-005`, `US-011`, `US-012`):**
   - Return three proposals in one check-in. Omit the source on the first and request verification on the second.
   - Give the third proposal a fact, a valid item key and an action.
   - Verify one read-only repair turn. Return `verify` again for the second proposal.
   - Verify that Needs you shows only the third proposal. Check the history for both rejected proposals and their reasons.
   - Verify that an invalid source consumes no automatic picks. Confirm that an expired login generates a failure report.
   - Open **Needs you** with an uncertain send, a held action, an overdue follow-up, a proposal, suspicious text and a skill review.
   - Confirm that the groups appear in that order. Each item appears once. A held proposal kind appears last and does not increase the count.
   - Add four proposals. Confirm that **Show all** reveals the fourth and that the count includes it before expansion.
   - Confirm that **Follow-ups** appears before **Schedules and watches**. Check that the overdue item appears only in **Needs you**.
   - Delay the report response. Confirm that the panel shows loading instead of an empty state.
   - Fail that response. Confirm that the other sources remain visible. Retry and confirm that the report appears once.
   - Disconnect the remote computer. Confirm that the panel allows no changes.
   - Surface a tracked proposal (`picks_tracked=true`) alongside a pending Skill Review; verify Action Proposals and Pending Skill Reviews stay strictly separated in the Companion Panel.
   - Verify `Snooze` hides `Later today` at/after `17:00` local time, persists across report retention sweeps, wakes `Needs you` on expiry via `agent_instance.updated`, and supports `Unsnooze` and `Dismiss` with parity across Web, CLI, HTTP/UDS, and operator-only native tools.
   - Verify legacy untracked reports (`picks_tracked=false`) keep transcript pick inference without offering broken disposition buttons.

## QA impact 2026-12-22 (#2471 always-on placement, S2)

Inline remains the default placement, so step 1's inline rows and absent avatar strips hold for
every window that never chose a placement. A window set to Drawer (View options → Always-on agents,
or `shell.sessions.always_on = "drawer"`) moves each project's agents behind a header toggle and out
of the project's rows and totals; the Drawer walk lives in `MS-web-stays-on-placement`
("Always-on placement: Drawer"). Filters, label filters and search keep listing always-on rows
inline in every placement, so the `Type: Always-on` check in step 1 is unchanged.

## QA impact 2026-12-22 (#2471 always-on placement, S3)

Step 1's "absent avatar strips" holds for Inline and Drawer only. A window set to Avatar strip shows
the restored strip under each project header (User-scope agents in the User group's strip, no
Global row) and at the top of headerless lists; its agents leave the project's rows and totals. The
Strip walk lives in `MS-web-stays-on-placement` ("Always-on placement: Avatar strip").

## QA impact 2026-12-22 (#2471 always-on placement, S4)

The toolbar's **Always-on agents** shelf lists every always-on agent's main session in scope,
whatever the placement. Since always-on-pinned-grouping it renders like Archived: it follows the
list's Group by (project, profile, label, computers), rows follow the window's Sort with no shelf
reorder, and each row carries its location line only while the shelf is ungrouped. The Pinned shelf
groups the same way; the top Pinned tab of the Active list is unchanged. The walk lives in
`ET-web-session-list-pinned` ("Location line and Pinned shelf", "Always-on shelf"). Step 1's inline
rows are unchanged on the Active shelf.

## QA impact 2026-12-24 (web sweep)

1. Stop the daemon and turn a schedule off in the Companion Panel. A notice says "Couldn't update
   the schedule" with its name, and the switch keeps the state that the daemon last sent.
2. In the memory editor of the agent, press Go back to Version 1 while the daemon is stopped. A
   notice says "Couldn't restore MEMORY.md" with the reason, and the notes on screen stay.
3. Set the automation time zone to America/Sao_Paulo. Create a schedule for the agent with its own
   zone and one without a zone. The Companion Panel and Check-ins show the second one in
   America/Sao_Paulo, also when HEARTBEAT.md has another zone. Each row names its zone one time.
4. Open Check-ins on a slow connection. The schedules card shows a loading state, and it says
   "No schedules yet" only after the daemon answers with no schedule.

## QA impact 2026-12-25 (cron weekdays of a schedule)

Not walked. In step 4, open **Edit cron expression** of a schedule and enter `0 9 * * 5-7`. The field
says that the expression is not valid and that the weekdays go from 0 (Sunday) to 6. Enter
`0 9 * * 0,5,6` and save: the schedule reads Friday, Saturday and Sunday after a reload. Create a job
with `0 9 ? * 1-5` in the CLI and open it in the web app: the picker shows no error, and a change to
its name saves.

## Delivery checks on the main session

1. Enable `delivery_check` in the global always-on settings. Ask the agent to change a file.
2. Claim completion without the requested test. Verify that the single correction names the missing test.
   Return another incomplete answer. Verify one `blocked` report and no third turn.
   Compare `gap`, `next_action` and `evidence` in `compozy agent instance reports` and `compozy__agent_instance_reports`.
   Check that each evidence item contains only the tool and status. Verify that the hook excludes all three fields.
   Repeat with a test token in both text fields. Verify that the correction and report omit the token.
   In the conversation, expect a card with the title “Not finished”, the gap and the next step.
   Open **Show evidence**. Each step shows its tool and its result. **Open the checked reply** goes to the checked turn.
   Open the same delivery in the Activity panel. Expect the gap and the next step. Repeat in Portuguese.
3. Restart with the correction in the queue. Restart again after delivery. Verify one correction in the transcript.
   Repeat with an automatic pick. Revoke approval before the correction starts.
   Expect one refusal report, a canceled correction and no second turn.
   Repeat with a restart after revocation. Verify the same result and one original pick.
   Repeat after retention removes the delivered proposal and its pick. Recover twice.
   Expect one blocked report with the original gap, no pending correction and no second turn.
4. Repeat the message ID in another main session. Verify that each session has its own delivery result.
5. Send a new operator message during the background check. Verify that the late result adds no correction.
6. Disconnect the background model. Verify that the original reply remains visible and the Activity panel says “Delivery not checked.”
7. Ask for work that the agent completes. Verify that the conversation shows no card for the check.
8. Ask for work that needs your answer. Verify one "<agent> needs you" card below the reply, with the gap.
9. Disable `delivery_check`. Verify that the next turn starts no check. Restore the original setting.

## Approval results after a restart

1. Request a hosted mail action from the main session. Verify that the agent can continue independent work.
2. Restart before the decision. Deny the request. Verify one result in the main session and no mail.
3. Repeat with approval. Stop after the send but before the receipt. Verify an unknown result and no second send.
4. Pause while a result waits. Resume the agent. Verify one result with the final arguments and no secrets.
5. Replace the main session while a result waits. Verify one result in the successor and none in the predecessor.
6. Approve a provider request during a pause. Verify that the 30-minute period starts with the wake turn.
7. Archive an agent with an open request. Restore the agent. Verify that the request remains canceled.

## Decisions in companion activity

1. Open **Activity** for an agent with **Auto-review**. Request a push to its task branch.
2. During a review longer than two seconds, check that **Reviewing** adds no pending request.
3. Select **Without a question**. Check the action, time, reviewer, and reason. Check that no secret appears.
4. Select **Always ask for git push**. Confirm that another push requires a decision and a status read remains available.
5. Select **Stop asking always** on the same row. Check that the original review behavior returns.
6. Switch to **Full access**. Check that the disabled menu explains why the agent never asks.
7. Open an agent with more than 50 automatic decisions. Load the next page and check for duplicate rows.

## Queue, filters and recovery

Use two always-on instances in different workspaces. Give each a separate mailbox fixture.
Set `INSTANCE` and `SESSION` to the first instance and its main session. Record the IDs before any restart.

1. Leave a hosted action pending on each instance. Add a separate pending action in a child of the first main session.
2. Compare the CLI results below with the corresponding HTTP and UDS reads. Match rows by approval ID.
3. Expect the instance filter to select only that instance. The session filter must exclude the child and the second main.
4. Switch workspaces and profiles. Check **Needs you** for stale rows, previews, counts and controls from the previous selection.
5. Keep the first main busy. Resolve its pending action. Restart while the resulting prompt waits in the queue.
6. Return to the first main. Expect one result for the original request. Verify one external effect against the fixture receipt.
7. Compare the pending filters again. The resolved action must disappear. Unrelated pending requests must retain their original IDs.
8. Interrupt another send after the service accepts it. Restart without a receipt. Compare the uncertain operation ID with the panel row.
9. Open the dock and the companion panel. Answer **It was sent** once after checking the mailbox.
10. Expect the item to disappear from both surfaces and the uncertain filter. Count one message at the destination.
11. Alternate **Recent** and **Without a question** in **Activity**. Each decision must keep its action, reason and originating instance.
12. Open the second instance with no automatic decisions. Expect **No decisions yet.** Return to the first instance without duplicate rows.

```sh
compozy approvals list --instance-id "$INSTANCE" --state pending -o json
compozy approvals list --session-id "$SESSION" --state pending -o json
compozy agent instance operations "$INSTANCE" --state uncertain -o json
```

## Monthly limits in the companion panel

Use two agents in one profile and a third in another profile. Record the original limits and restore them after the scenario.
Use fixture usage records and the lab clock. Keep daily usage below its limit unless a step specifies otherwise.

1. Set a daily limit and no monthly limit. Expect **Today** alone. Add a monthly limit and expect **This month** beside it.
2. Include a call without a price. Expect “at least” before the known monthly amount. Missing prices alone must not pause work.
3. Set a monthly token limit without a daily limit. Count usage from the unpriced call against the token limit.
4. Compare 79% and 80% usage. Expect one warning at 80%. Restart and check that the bell does not repeat it.
5. Reach 100% during an autonomous turn. Let that turn finish. Confirm that the next autonomous turn waits.
6. Send an operator request that needs review. Check the review and its charge. Restart and confirm the monthly pause remains.
7. Advance the lab clock into the next local month. Confirm that usage resets and the pause persists until **Resume**.
8. Reach the shared limit before either individual limit. Check both agents in the profile and the unaffected third agent.
9. Select **Resume** for one agent. Only that agent should resume. Reload and confirm the exception persists.
10. Give the other agent a separate manual pause. Select **Resume all**. Verify the shared pause ends without clearing the manual pause.
11. Repeat with a failed resume request. Confirm a visible error and unchanged server state. Check that a read-only viewer cannot resume work.

## Import a local agent (US-003)

1. In an isolated home, prepare synthetic Hermes, OpenClaw and OpenBot agents with notes, instructions and routines.
   Make one database unreadable. Check that `unreadable` identifies only that app and the CLI lists agents from other apps. Restore the fixture.
2. Include a fake secret, a linked file, a scripted routine, a critical skill and an ordinary note with `[rule]`.
   Test hard links and symbolic links separately. Expect the preview to omit linked text files.
   Replace the database or its WAL with a hard link. Expect the app in `unreadable`. Restore the files.
3. Compare `compozy agent import --from hermes --dry-run -o json` with the HTTP and UDS previews. Repeat for both other apps.
4. Check the exclusion reasons, selection, omitted line count and redacted text in English and Brazilian Portuguese.
5. Discard the plan. Verify that no agent, note, instance or routine appeared.
6. Change one source file. Apply the earlier plan. Expect `409 import_changed` and a replacement plan.
7. Apply selected items. Confirm the note has no rule authority, Heartbeat is off and no instance exists.
8. Restart the daemon. Verify that all imported routines remain paused and have no runs.
9. Edit the local definition. Add a source note and repeat. Confirm only the new note enters.
   Add a source skill. Save a local edit during publication. Expect a conflict and the original edit.
10. Try an unrelated agent name collision and a failed routine. Verify the existing definition and the failure list.
11. Try all three routes as an agent. Expect `403 person_only`. Check that logs omit note text and home paths.

### Import in the web app

QA impact 2027-01-01 (always-on parity S28). Not walked.

1. Open **New agent → Bring an agent from another app**. Expect the three apps and the name of the computer.
2. Keep one app open so that its database is locked. Expect "Close <app> and try again" and the agents of the other apps.
3. Open a preview. Expect each item under **Enters** or **Stays out**, with a reason. The critical skill has no checkbox.
4. Close the page before **Import**. Expect no new agent, note or routine.
5. Clear one note and add one suspicious note. Change a source file, then select **Import**.
   Expect a new preview, the cleared note still out and no write. Select **Import** again.
6. Check the result. Expect the paused and failed routines, and the warning about the other app.
7. Import an agent whose name is in use. Enter another name and expect a new preview.
8. Import the same agent again with a new note and a heartbeat that you left out before. Expect the number of items that
   entered and "This agent was already here. The import added the selected items."
   Expect no sentence about the heartbeat. Only a new agent has a sentence about a heartbeat that is off.
9. Repeat steps 1 to 6 with the keyboard, at 390px and in Brazilian Portuguese.
10. Add a heartbeat to the source. Repeat the import with `compozy agent import --from openclaw --yes`.
11. Expect the CLI to report an existing agent and the added items. Expect no claim about the heartbeat.

## Agent deliveries in the web app (US-021)

QA impact 2027-01-01 (always-on parity S28). Not walked.

1. Let an agent change one file, open one pull request and state one file that it did not change.
2. Open the agent and select the deliveries link. Expect two items in **Confirmed** and one in **Stated by the agent**.
3. Compare the counts of each group with `compozy agent deliveries <agent> -o json`, with and without filters.
4. Change the file again and delete another delivered file. Expect "Changed later" and "File missing".
5. Delete the source session. Expect its title without a link.
6. Switch projects and profiles. Expect no row of the earlier scope, also while the new list loads.
7. Stop the daemon and select **Show more**. Expect the loaded rows, the error and a retry in that group only.
8. At 390px in Brazilian Portuguese, expect a readable agent name on the agent home and on this page.
9. Delete a file after its checkpoint confirms creation but before the first scan. Expect **Confirmed** and **File missing**.
10. Repeat without a checkpoint. Expect no item for the missing file, even if the agent claimed creation.

## Replay a week of daily briefings (SC-003)

Use the configured background model in an isolated QA workspace. Record its provider, model and time zone.
Use two always-on agents with the same two read-only jobs, Inbox and Calendar. Set both jobs to `report_always`.
Serve the following recorded inputs through a read tool. Keep the expected identities outside the prompt.
Use the same sequence for each agent on seven consecutive local days. Replace D with the date.
The resource IDs below are stable for the entire day. Confirm only the IDs that the tool returns.

| Local time | Job | Recorded tool result | Expected change |
| --- | --- | --- | --- |
| 08:00 | Inbox | No matches | Empty, revision 0 |
| 08:15 | Inbox | D/A requests a review of invoice 17 | First pending item A, revision 1 |
| 09:00 | Inbox | D/A requests a review of invoice 17 | No change |
| 10:00 | Inbox | D/A needs a decision on invoice 17 | Same A with new wording |
| 11:00 | Inbox | Read fails before the last page | Incomplete, keep A |
| 12:00 | Inbox | No matches | Remove A from the view |
| 13:00 | Inbox | D/A requests a review of invoice 17 | A returns without a second notice |
| 14:00 | Inbox | D/B requests a review of invoice 17 | New reference B, revision 2 |
| 15:00 | Calendar | Confirm the venue for meeting 3, no reference | New pending item C, revision 3 |
| 16:00 | Calendar | Verify the location of meeting 3, no reference | Same C through the existing key |
| 17:00 | Calendar | Meeting 3 venue confirmed | C is done |

1. Save the model response, report ID and current card after each reading. Remove private data from evidence.
2. Compare the keys and notices with the expected identities. Count each repeated new mark after acknowledgement as a false positive.
3. Restart the daemon between the noon and 13:00 readings on day four. Keep the same data directory.
4. Start one extra Inbox read at 23:59 on day six. Finish it after midnight with the same B.
5. Confirm that the late read updates day six. Compare the main prompt with the report history.
6. Read the cards on a paired phone and after a cold open. Compare revisions with the CLI.

Check that `quiet` is true after a complete reading without matches. An incomplete read preserves its previous value.
Expect seven cards per agent and one section per job on each completed day.
Record false positives, missing items and failed reads separately for each agent.
The weekly limit is one false new item per agent. Do not average across agents.

## Check proposal waits and the daily notice limit

1. Open a proposal. Leave another kind unseen. After 24 hours, compare both kinds with `compozy agent instance proposal-kinds`.
2. Expect one ignored proposal and a 12-hour wait for its kind. The original proposal stays visible.
3. Repeat with new impressions. Expect waits of 24, 48 and 72 hours. Confirm that dismissals have a separate count.
4. Check a mixed report during a wait. Expect the access failure and deadline immediately.
5. Select **Return to normal pace**. Repeat with a pick. Each action ends both waits.
6. In Always-on settings, set the daily notice limit to 1. Check both languages and save without a restart.
7. Send a report and a direct notice concurrently. Expect one alert and one quiet item in the day card.
   Repeat a direct reservation with the same ID. Expect the same decision, count, card and push queue.
   Hold a proposal before the first briefing. Verify that the briefing contains the first snapshot.
8. Compare the counts for two agents. Confirm that a new local day starts a separate count.
   Repeat in another profile. Expect the local count and no phone alert.
9. Set the limit to 0. Confirm that both notices arrive. Restore the previous setting.

## Retry a manual follow-up after a lost response

1. Create an approval with `follow-ups add` and a unique `--request-id`. Discard the response.
2. Restart the daemon. Repeat the request with the same ID through UDS. Verify one row and one ID.
3. Edit the deadline. Repeat the original request through `compozy__follow_up_add`. Expect the same ID and the edited deadline.
4. Change the subject and repeat the POST with the same ID. Expect HTTP 409 and no second approval.

## Change a follow-up while another window changes it

Not walked.

1. Open **Change** on a wait for an approval in two windows. In the first window, save **File**. In the second, change only the deadline and save. Expect the new deadline, and **File** as the answer.
2. Repeat, but select **Reply** in the second window before the first one saves. Expect the second window to show **File**, a text about the change, and **Save** disabled until you choose again.
3. Add an item in the panel and drop the response. Expect the dialog to stay open and to say that the result is not known. Select **Add** again without changes. Expect one item in the list.
   Repeat, but refuse the second request with HTTP 429 before the daemon gets it. Select **Add** a third time. Expect one item.
   Repeat, but change the title before the second **Add**. Expect a new item with the new title.
4. Open the panel of an agent on a computer with a version from before the answer types. Expect no **Approval** or **File**, and a text that asks for the update. Change a deadline there. Expect it to save.

## Read the day in the companion panel (always-on-parity S26)

Spec: `.compozy/tasks/always-on-parity/` (US-014, UT-031).

1. Open the companion panel of an agent without a check today. Expect **Today** between **Needs you** and the follow-ups, with a text that no card exists yet.
2. Run a `report_always` schedule that returns new, pending and finished items. Expect the count of new items, the new items first, the finished items under "N done", and the time of the last check.
3. Keep the panel open and run the schedule again with one more item. Expect the panel to change without a reload.
4. Run a check that misses a source. Expect its items to stay with one warning in that section only.
5. Run a first check of the day that does not finish. Expect "No check was complete yet today."
6. Keep the panel open past midnight in the time zone of the computer. Expect an empty **Today**, and not the card of the day before.
7. Stop the connection and reload the panel. Expect an error with **Try again**.
8. Open an agent on a remote computer with an older version. Expect no **Today** block and no error.
9. Set the daily limit of notices to 2 and send one notice. Expect "1 of 2 notices today" below the card, and the help text about the events that do not use the limit.
10. Send two more notices. Expect the third one in the card of the day without an alert, in a section with a fixed title for notices, and **Change limit**. Select it. Expect the automation settings.
11. Repeat step 10 on a day without a report. Expect the card in **Today**, and no extra card in the conversation.
12. Set the limit to 0. Expect the count only, without a limit.
13. Do not answer two proposals of one kind. Expect the kind in **Needs you** and in the check-in editor, with the reason and the end time. Select **Return to normal pace**. Expect the kind to leave the list. Dismiss proposals of another kind, and expect the other reason.
14. Repeat steps 2, 4, 10 and 13 at 390 px in Portuguese with the keyboard only.
15. Open a remote agent just after midnight on its host. Keep the browser one day behind.
16. Verify that **Today** matches `today` from the host, even with `time_zone` set to `Local`.
17. Close the panel. Leave the chat with the card outside the viewport. Reload and verify **New**.
18. Send the previous card revision receipt. Verify **New** on the latest addition and the pending phone alert.
19. View the current revision. Reload and verify that **New** and the alert have cleared.

Focused automation: `always-on-companion-panel.test.tsx` (UT-031) and `use-session-catalog-streams.test.tsx`. Not walked.

## Limits for a new agent move (US-024)

1. Open **Settings → Automation**. Check the default size of 16 MiB and the timeout of 10 minutes per step.
2. Set 257 MiB and 59 seconds. Check both errors in English and Brazilian Portuguese. Save must stay disabled.
3. Start a move. Change the limits to 32 MiB and 5 minutes. Save without a restart.
4. Check that the current move keeps its original limits. The next move must use the new limits.
5. Read `/api/settings/always-on`. Expect `move_max_payload_bytes` of 33554432 and `move_phase_timeout` of `5m0s`.
6. Restore both original limits.

## Move an always-on agent between computers (US-024, US-025, SC-009)

Use two linked computers on one Pro account. Use a third linked computer for the ownership conflict.
Use a test project, a disposable vault entry and a paused schedule. Record the agent ID, budget usage and next check.

1. Keep one approval open. Compare the dialog, CLI `--dry-run` and `compozy__agent_instance_move_propose`. Expect the approval link and no changes.
2. Resolve the approval. Compare different definitions with the same name. Expect file names and differences without file contents or secrets.
3. Align the definitions. Start the move. Check `compozy__agent_instance_move_status` with the returned `move_id` after a reload.
4. During `moving` and `arriving`, try resume, unarchive, a wake, an event and creation with the same name and scope. Expect `instance_moving`.
5. Disconnect each computer in each phase. Restart both. Before confirmation, cancel and verify the original pause and schedule switches.
6. After confirmation, retry delivery twice. Expect one writable owner, one due check and no repeated queued work.
7. Compare memory, open reports, timers, follow-ups and daily and monthly usage. Reconnect the required accounts. Verify the new webhook address.
8. Verify that the old conversation remains readable. The archived session names the destination. Resume, unarchive and recreation return `instance_moved`.
9. Check the `agent_instance.moved` hook. Expect the move ID in `action_id` and the destination computer ID in `reason`.
10. Move again to the third computer. Attempt restoration on the first computer. Expect `move_superseded` and the current owner's name.
11. In separate runs, remove the lost destination after confirmation or the lost source after preparation. Check the local copy date.
12. Select **Restore here**. Reconnect the old computer. Verify that its older copy stops and that only one computer runs the agent.

Check the state of the same agent on a return trip.

1. Start a Swarm in the main session. Expect one blocker before and after the first member joins.
2. Close the Swarm. Edit a file in the project folder without a managed worktree.
3. Check the commit instruction in the dialog and CLI in both languages. Commit the change. Expect the push instruction.
4. Push the commit. Edit another file during freeze. Expect cancellation before export. A non-Git project must remain eligible.
5. Register a test secret after a discarded event contains it. Expect `move_discarded_event_secret` without the value.
6. After the event expires, start one automatic pick with a daily limit of one. Leave another manual pick queued.
7. Move the agent. Expect one manual input, a closed automatic proposal and no remaining automatic allowance.
8. Delete all dynamic jobs and triggers on the destination. Return the agent. Restart the scheduler.
9. Expect no deleted schedule to run. Keep unrelated local schedules. Repeat with a local edit and expect a conflict.

Check project boundaries and encoded secrets before the agent leaves the source.

1. Register a subdirectory of a Git repository on both computers. Edit a sibling file. Expect no blocker.
2. Edit a tracked file in the registered directory. Expect `uncommitted_work`. Commit the change.
3. Set the upstream to a local branch at the same commit. Expect `unpushed_work` until a remote contains the commit.
4. Repeat the edit and the local commit in separate moves after freeze. Expect both exports to stop.
5. Use a project that does not ignore `.compozy/`. Keep only `.compozy/workspace.toml` untracked. Expect no blocker.
6. Send a discarded JSON event with `\u0026` in a value. Register the decoded value as a test secret.
7. Expect `move_discarded_event_secret`. Verify the original event digest. Repeat with an escaped key.
8. Repeat with an escaped test secret in a report or a JSON skill file. Expect no transfer.

Check the move when Cloud or the destination cannot complete a step.

1. Use a Cloud version without the move routes. Expect `move_unsupported_version` before the agent pauses.
2. Repeat with a supported version. Disable the routes after the freeze and before preparation. Expect the original state.
3. Disable the routes after the import in a separate move. Restart the source. Check that the agent stays paused.
4. Enable the routes again. Check that Cloud records `released` before the source resumes.
5. Start another move. Prevent the destination from installing the agent files after the Cloud claim.
6. Check that the source stays archived. Expect **Try again** and the CLI retry command with phase `activate`.
7. Disconnect the destination. Restart the source. Check that the same retry remains available.
8. Restore write access. Reconnect the destination. Select **Try again**. Expect `completed` only after local activation.

Check a move that remains open after the phase deadline.

1. Run `compozy doctor --only runtime.agent_moves` as the operator. Compare the phase with the status command in the warning.
2. Repeat with `-o json`. Expect `agent_move_unfinished`, the move ID and the phase. Verify that neither report contains the decision token.
3. Reconnect both computers. After recovery and cleanup, repeat the command. Expect no warning for this move.

In the web app, also check:

1. Open the `…` menu of the main session. Expect **Move to another computer**. On a computer with an older release, expect no entry and no error.
2. Open each blocker from the plan. Expect the session, the panel, the Loop run or the schedules that hold the work. Return and select **Check again**.
3. During the move, close the dialog, reload and open a second window of the agent. Expect the same step in both. **Cancel move** shows only before the confirmation.
4. Stop the destination after the confirmation. Expect `{agent} is stopped` with **Try again**, and the help text in the panel.
5. After the move, read the main session, the panel, the Always-on shelf and the agent pages. Expect the name of the destination, no composer, no **Restore** in Archived and locked editors.
6. Select **Open there**. Expect the main session of the destination in the same window.
7. Move a paused agent and select **Open there**. Expect `{agent} is paused on {destination}` and no change on the destination.
8. Select **Resume and open**. Expect one resume, a pending state while the session starts, and then the main session in the same window.
9. Repeat step 7 and disconnect the destination before **Resume and open**. Expect the reason and **Try again**. Reconnect and try again. Expect the main session and no second resume.
10. Repeat step 7 without the settings permission on the link. Expect the reason and only **Close**. From the list of another computer, select **Open there** for a paused agent that moved to this computer. Expect its agent page.
11. On a prepared destination without its source, open the session list. Expect the copy with `{agent} is stopped here` and no **Start main session**. Its avatar and **Open** on its place in the agent page open the same dialog.
12. Select **Restore here** there, and on a source without its destination. Expect the date of the copy before the confirmation.
13. Move the agent again and select **Restore here** on the first computer. Expect the name of the present computer and no restore button.
14. Repeat steps 1, 4, 7 and 11 in Português (Brasil).

Record the move IDs, phase transitions and redacted results. The integration team runs this scenario after integration.
