---
id: RT-always-on-daily-spend
area: RT
title: Daily and monthly limits pause unattended work in the correct scope
persona: Operator
journey: J-bound-runaway-work
expected: Each daily instance limit and each monthly instance or profile limit counts completed work once. Each scope warns once at 80%. At 100%, automatic work waits for an eligible operator resume. Operator turns and other profiles remain available.
entry_points: Settings → Automation, companion panel, compozy agent instance budget resume --all-agents; compozy agent instance budget; compozy agent instance show; compozy agent instance resume; PATCH /api/agent-instances/{id}; GET /api/agent-instances/{id}; POST /api/agent-instances/{id}/check (mode=read_preview); Agents -> Heartbeat & Schedules editor (Paired Daily Budget, Preview read, Schedules & watches); always-on autonomous prompt; instance attention bell
qa_status: needs-visual-validation
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: internal/daemon/daemon_daily_budget_integration_test.go (TestDaemonDailyBudgetRealDriverJourney), internal/store/globaldb/global_db_daily_budget_backfill_receipts_test.go, internal/store/globaldb/global_db_daily_budget_backfill_retention_test.go, TestDailyBudgetQueueClaimKeepsAutonomousInputQueued, web/src/systems/agent/components/__tests__/agent-editors.test.tsx (IT-008), web/src/systems/agent/lib/__tests__/agent-check-in-form.test.ts
last_report:
overlaps: MS-always-on-check-in-sources; RT-spawn-budget-context; RT-always-on-day-away
---

1. In an isolated home, create an always-on instance in profile A, configure a
   100-token daily limit and leave a peer in profile B unrestricted.
2. Record one 85-token completed turn using the controlled ACP provider.
   Confirm one bell for A, exact 85-token status, no bell for B.
3. Complete another 20-token turn already admitted; verify the subtotal is 105
   (in-flight overshoot) and replay the same Done. No duplicate receipt or bell.
4. Attempt the next automatic prompt or managed Goal claim. Verify it does not
   reach the driver, the pause reason is `daily_budget`, the queued input survives,
   and authenticated operator prompts remain claimable even behind a prepared
   Goal during a budget pause or a latched recovery hold. Submit app-origin
   steering during the hold and verify that it queues for after-turn delivery.
   Newer guidance from the same sender replaces the held steer.
5. Restart the real daemon and repeat admission, then try operator resume on the
   same local day. The pause and exhausted cap remain, and resume is rejected.
6. Advance the injected clock past local midnight. Confirm it stays paused until
   an operator resumes, then verify the retained steer runs after the active
   turn without another restart. Confirm profile B and an independently bound
   instance were never charged or held.
7. With unknown provider price, verify a positive token limit still trips while
   the USD subtotal marks unpriced usage. Verify optional caps remain absent
   and behavior unchanged when disabled.
8. In the Web UI (`Agents -> <agent> -> Heartbeat`), verify the Paired Daily Budget
   card and right-rail meter:
   - With no cap configured and `daily_budget_usage` omitted, confirm the UI shows
     `Unlimited` and never fabricates `$0.00` or invented prices.
   - Set both a USD preset (e.g. `$5/day`) and a Token limit (e.g. `250000`), then
     change only the USD preset to `$10/day` and save; verify the `PATCH` sends
     both caps together and preserves the token limit. Repeat changing only the
     token limit and verify the USD cap is preserved; use `Remove all caps` to
     clear both.
   - With unpriced model usage under a USD cap or while paused on `daily_budget` /
     `daily_budget_recovery`, confirm exactly one canonical `@compozy/ui` `<Alert>`
     is rendered in the primary column (no duplicate alert in the right rail) and
     that a `409` uncertain-history conflict renders a clear recovery alert with
     `Keep unlimited today`.
   - Set the language to Portuguese and save a USD cap. The confirmation reads
     `US$ 10,00/dia`, with the same currency format as the preset button.
   - Open the companion panel of the main session. The budget says `Resets 00:00`,
     the same local time as the Heartbeat card. The pause text says to wait until
     midnight. No budget text names UTC.
9. In the same Heartbeat & Schedules editor, verify:
   - `ActiveDaysPicker` + `TimePicker` (zero `<input type="time">`) update active
     days and active hours cleanly, advance `Next heartbeat` across off days, and
     round-trip `active_days` in `HEARTBEAT.md`.
   - `Schedules & watches` lists scheduled `agent_instance` jobs with `last_read_status`
     pills (`Verified clean`, `Incomplete read`, `Tool error`) and opens the
     `SchedulePicker` + `DateTimePicker` (`expires_at`) + `required_reads` modal.
   - Open a new schedule. Confirm that **Do the work** requires an instruction.
     Switch to **Check quietly**, then **Always send a report**. Save and reopen each mode.
     Confirm that existing schedules keep their mode. Find an event for this agent.
     Confirm that the editor explains why the event cannot start autonomous work.
   - Compare the routine model with the account catalog. Remove its price and confirm that the saving disappears.
     Select **Change** and confirm that the Roles settings open. Remove the economy model and check the fallback.
   - Open a slower proposal kind. Check the pick rate, the reason and the end time, select **Return to normal pace**, and reopen the editor.
     Confirm that the hold ended only for the selected kind and agent.
   - `Preview read` runs an isolated `mode: "read_preview"` check (honoring an active
     daily budget hold, never mixing with live `Run check`), displaying `Zero writes`,
     `read_evidence`, `unsatisfied_reads`, `preview_summary`, and `preview_proposals`.
   - When `triage_remediation` is returned, the canonical warning `<Alert>` names
     `current_provider` and `suggested_providers` and links directly to runtime settings.
10. Manually inspect HTTP/UDS, CLI `show -o json`, compact native-tool instance
    status and the profile-scoped bell. Complete the product visual QA before
    changing `qa_status` to `pass`.
11. In the same profile, create a Global instance and a project instance for the same agent.
    - Run `compozy agent instance budget <agent> --global --tokens 20000000 --usd off`.
    - Read the Global instance with `compozy agent instance show <agent> --global -o json`.
      Confirm the 20,000,000-token cap and that the USD cap is absent.
    - Record different token usage in each main session. Confirm each instance reports only its own usage.
    - Reach the Global token cap. Confirm the next automatic turn is held and the project usage is unchanged.
    - Advance past local midnight and resume the Global instance. Confirm it reports zero tokens for the new day.

## Cost of linked work

1. Start one Goal and one Swarm member from the main chat. Use a controlled provider with a known price.
2. Complete one turn in each session. Include a spawned child and record each turn ID, token count and USD amount.
3. Compare the receipts with the daily and monthly totals. Each turn must count once for the agent and its profile.
4. Check the activity and usage views. Find the member’s cost under the agent and project that ran the turn.
5. Delete a parent whose spawned child survives. Restart the daemon and replay the last completion.
6. Confirm that totals stay unchanged. Complete another child turn and confirm that the same agent pays for it.
7. Reach the daily limit. Check that automatic work waits in the linked sessions until the operator resumes the agent.
8. Repeat with an older, unrelated provenance session. Confirm that its turns do not affect the agent's limits.

## Monthly limits and operator access

Use a fresh month in the controlled lab. Keep the local time zone fixed across restarts.
Create `assistant` and `peer` in project `site` under profile A. Keep one instance in profile B.
Record the original configuration for cleanup. Remove daily limits for this part.
In **Settings → Automation**, set the monthly limit for all agents to 50,000 tokens. Leave the USD limit off.

```sh
compozy agent instance budget assistant --workspace site --monthly-tokens 10000 --monthly-usd 0
compozy agent instance show assistant --workspace site -o json
```

1. Compare `monthly_budget` with `global_monthly_budget`. Confirm limits of 10,000 and 50,000 tokens.
2. Complete 7,900 tokens on `assistant`. Expect no warning. Add 100 tokens and expect one instance warning.
3. Replay the last completion and restart the daemon. Expect 8,000 tokens and one warning in profile A.
4. Reach 10,000 tokens. Restart again. Attempt a check-in, an Act job and a background extraction.
   Expect no automatic work. Confirm the paused meter and reason in the job history.
5. Send an operator request that requires review and claims a delivery. Confirm the reviewer and delivery check run.
   Compare the usage increase with their recorded token counts. Confirm the automatic queue still waits.
6. Run a job on `peer` and another in profile B. Only the first affects the shared total in A.
7. Cross local midnight within the month. Expect a new daily subtotal and the same monthly subtotal.
8. Cross the next local month boundary. Expect zero monthly usage. Restart and confirm work still waits.
9. Select **Resume** for `assistant`. Check that the next admitted work runs once.

## Shared limit and incomplete prices

1. Use a fresh month. Clear the instance limit with `--monthly-tokens 0 --monthly-usd 0`.
2. Set the shared limit to 10,000 tokens in **Settings → Automation**.
3. Spend 4,000 tokens on each agent in A. Expect one shared warning. Reach 10,000 across both agents.
4. Confirm both agents pause. Restart the daemon. Verify that the same shared pause survives.
5. Select **Resume** for one agent. Confirm only that agent can work. Keep the other agent paused.
6. Run `compozy agent instance budget resume --all-agents` in A. Confirm that the shared hold ends in A.
7. Repeat with one separate manual pause. Confirm that a shared resume preserves that pause and profile B.
8. Replace the shared token limit with a USD limit. Record priced usage below the limit, then unpriced usage.
   Expect **at least** and the known subtotal. Missing prices alone must not pause work.
9. Reach the USD limit with known charges. Expect a pause. Repeat with an instance USD limit.
10. Remove both monthly limits. Expect **Today** to remain and **This month** to disappear when no monthly limit applies.
11. Restore the initial limits. Capture redacted usage, warning counts, local boundaries, resume scope and history before and after restart.

The automated journey boots the actual daemon and ACP test provider. It uses
HTTP to configure the limit, read the pause and resume. On systems with Unix
socket support, it also checks the status payload over UDS. Run the remaining
CLI, native-tool and visual checks before updating the scenario verdict.

## Reach the daily limit during a Swarm

1. Start two members from the main session. Reach the daily limit while both members have active turns.
2. Let both turns finish. Replay a usage receipt. Compare the agent total with the sum of distinct turns.
3. Verify that no new member turn starts. Check the panel and `team.reason` for the daily pause.
4. Request another member. Verify `instance_budget_exhausted` and no new session or worktree.
5. Resume the eligible agent. Verify each held wake starts at most once. Check that profile B remains independent.

In the companion panel, confirm **Team** with the count and the limit, the pause reason at step 3, and **Open team**.
