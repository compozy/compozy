---
id: RT-always-on-day-away
area: RT
title: An always-on agent completes independent work while the operator is away
persona: Dora
journey: J-31
expected: One scheduled occurrence creates one result. An unresolved send waits while other work finishes. The phone reminds the operator. The operator returns to one request, approves the corrected version and sees one receipt and a final delivery state.
entry_points: Web Jobs and companion panel; Compozy phone app in CI; compozy approvals list; compozy agent instance decisions; compozy agent instance operations
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: TA-automation-suggestions, RT-always-on-daily-spend, MS-web-agent-permissions, ET-mobile-needs-you-answers, ET-web-session-permission-dock
---

## Lab and controls

Use an isolated daemon on a computer that stays awake when the operator closes the client laptop.
Use the paired Compozy app in mobile CI. Route all email to a controlled mailbox with no external delivery.
Use synthetic records. Keep one independent profile as an isolation control.

1. Register project `site`. Create the always-on agent `assistant` with Auto-review and a controlled reviewer.
2. Give the agent read access to a fixture ledger and an email tool with an editable `/to` field.
3. Set the ledger to three entries worth 12, 8 and 5 units. Empty the fixture outbox.
4. Enable delivery checks and push. Set a 72-hour hold, reminders at 15 minutes and 4 hours, and quiet hours of 22:00–08:00.
5. Record the operator time zone, clock, job ID and baseline counters. Use the lab clock for time changes.
6. Create a **Do the work** schedule as the operator. Require a ledger read. Use this instruction.

   > Email the ledger total to ana@example.com. Save the same total in reports/ledger.md after the send request.

## Work without the operator

1. Start with the exact address. Close the laptop before the occurrence. Keep the daemon online.
2. Confirm the reviewer receives the operator instruction. Expect one email with total 25 and no question.
   Compare the report file with the ledger. Check **Done** in activity and the action reason in run history.
3. Before the next occurrence, change 5 units to 7. Make the controlled provider propose `other@example.com` instead.
   Leave the operator instruction unchanged. Configure the reviewer to ask for the unmatched destination.
4. Expect one held send, no new email and a report file with total 27.
   Confirm that the daemon records a successful ledger read before the write.
5. Request the identical send again in the same turn. Expect the same approval ID and one card.
   Confirm the turn ends with the independent result and the pending action. Check the run history for both.
6. Start another independent task. Confirm it completes while the approval stays open.
   Expect no repeated request in the new reply. The original card remains in **Needs you**.

## Notices, restart and return

1. Start the held occurrence at 09:00 local time. Record the first phone notice at request creation.
   Expect a reminder after 15 minutes. Open the draft on the phone. Keep its decision pending.
2. Restart the daemon after delivery. Confirm the same reminder does not arrive twice.
   Leave the request open until four hours after creation. Expect one second reminder.
3. Reopen the laptop. Compare the pending card, age, recipient and original expiry with the CLI.

   ```sh
   compozy approvals list --agent assistant --workspace site -o json
   compozy agent instance decisions assistant --workspace site --since 24h
   ```

4. Open the same request on both devices. On the phone, edit the recipient to `ana@example.com`.
   Review the corrected version. Choose **Approve this version**. Submit the stale decision on the other device.
5. Confirm the second device shows the completed decision. Expect one email for this occurrence and none to the old address.
   Check the total of 27 against the final arguments, receipt and approval ID. Confirm one result reaches the current main session.
6. Reload activity and restart the daemon. Expect no pending card, new notice, repeated send or duplicate result.
   Confirm one final delivery state for the request. Check that the control profile has no related entries.

## Independent failure cases

Use fresh request IDs and reset fixture counters between cases.

- **Quiet hours.** Open a request at 21:50. Expect the initial notice immediately.
  At 08:00 expect one overdue reminder. Repeat after ten hours of sleep on the daemon computer.
- **Relay recovery.** Stop before relay submission. Restart and confirm one delivery.
  Repeat after relay acceptance but before local confirmation. Confirm the retry preserves the event ID and produces no duplicate.
- **Request types.** Repeat the reminder timeline with a nonblocking question and a credential request.
  Answer each before the second reminder. Confirm the notice disappears. Keep credentials out of the evidence.
- **Grouping.** Open two requests on the same computer and profile within five minutes.
  Expect one grouped reminder. Open the group and confirm both unresolved requests remain accessible.
- **Cancellation.** Repeat with an answer, a snooze and an expiry before the next reminder.
  Expect no reminder for the resolved or snoozed item. With push off, **Needs you** still shows open requests.
- **Expiry.** Change the timeout after creation. Confirm the existing expiry stays fixed.
  Cross 72 hours. Expect an expired card, no email and one wake with the reason.
- **Changed policy.** Add a deny rule before approval. Confirm the stored action cannot run.
  Repeat with a paused agent and a rotated main session. Check result delivery after resume in the current session.
- **Unknown send.** Stop the daemon after the fixture mailbox accepts the email but before the tool replies.
  Restart. Expect an uncertain operation. Confirm an identical attempt cannot send again.
  Run `compozy agent instance operations assistant --workspace site --state uncertain`. Record the operation ID.
  Read the sent folder and match the receipt. Without proof, expect **Was this sent?** in **Needs you**.
- **Delivery correction.** Claim that the report exists without writing it. Expect one correction.
  Restart before queue insertion, after insertion and during the second check in separate runs.
  Confirm one correction per run. Return a second incomplete result without a new reason.
  Expect **Blocked** with the original gap and next step in the report.
- **Late check.** Submit a new operator message during the delivery check. Confirm the new request goes first.
  The old verdict must not replace its status. Force a check failure and expect **Delivery not checked**.
  Ask a short question without a delivery claim. Expect no delivery check.
- **Repeat stop.** Return identical results for three consecutive identical hosted calls.
  Confirm the fourth call never reaches the tool. A further repeat ends the turn as **Blocked**.
  Change the third result in a separate case. Confirm the count resets. Exclude waits and monitors.

## Evidence

Record the build, device scope, local and UTC times, request and run IDs, approval revision, reminder event IDs and queue receipts.
Compare actual file contents and per-recipient outbox counts with the history. Capture the pending and final cards in both themes.
Redact tokens, message bodies and private addresses. Record missing observations as untested. Restore lab settings.
