---
id: ET-swarm
area: ET
title: Run and recover a swarm from the session panel, transcript and CLI
persona: Ada
journey: J-extension-kit-lifecycle
expected: An operator starts a swarm with a restricted lead, lands a member branch, and keeps a readable feed after finish. Stops, extension disable and daemon restart preserve the documented swarm state. The lead can restart a member with a fresh context, and the member keeps its name, working copy and files.
entry_points: /swarm in a session transcript; Swarm in a session header; compozy tool invoke ext__swarm__status -o json; compozy extension disable and enable
qa_status: partial
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: docs/qa/reports/2026-12-28-spec-cycle-on-swarm.md
last_report: docs/qa/reports/2026-12-28-spec-cycle-on-swarm.md
overlaps: ET-session-composer-skill-chip, ET-session-mention-queued-input, ET-web-extensions-manage
---

## Integrate a spec and recover a stopped member

1. Follow [the conductor journey](TA-spec-conductor-delivery.md) with a managed integration checkout. Confirm status retains its ID after recovery.
2. Stop a member during a tool call. Verify one terminal event and a closed turn in Activity.
3. Repeat with an interrupted restart and an archive refusal. Refresh status and verify the original operator or lead attribution.
   Cancel a retry before dispatch. Verify that the first request keeps its caller.
   If the lead and operator send overlapping requests, verify that Swarm does not guess the caller from a shared stop.
   Repeat while the session is `stopping`. A retry from the same caller must preserve the original role.
4. Interrupt the daemon. Resume the lead. Check that a single stopped session produces one notice across repeated catalog reads.
5. Resume that member by mention. Check that the next distinct stop can produce a new notice.
6. Interrupt another start after the lead receives its annotation. Remove the unused integration checkout. Confirm that a retry cannot open the Swarm.
7. From the original lead, call `finish` with a summary and `outcome: "cancelled"`. Confirm that a new Swarm can start.

## Interrupted Antigravity setup

1. Use an isolated workspace and an Antigravity lead. Start a new swarm with two groups.
2. Check that the start result directs the lead to wait for the plan before it adds members.
3. Interrupt generation after start and before the first member. Send the following ACP text chunk, then return `end_turn`.

   ```json
   {"type":"text","text":"\n⚠ Request contains an invalid argument.\n"}
   ```

4. Confirm one system entry in the feed and one automated notice before the normal stall timeout. Check the roster and plan through `ext__swarm__status`.
5. Save the missing plan. Add one member to a saved group. Verify one brief and the original swarm ID.
6. Repeat step 3 during recovery instead of adding a member. Restart the extension. Verify no second recovery notice.
7. Repeat with a quoted warning, a different provider, or an existing member. Verify the normal stall timer.
8. Delay the first delivery or fail admission. Start a new lead turn or admit a member. Verify that Swarm discards the setup reminder.
   If all sessions stay idle, verify that the ordinary reminder still arrives.
9. Open the feed in English and Brazilian Portuguese. Verify the translated system entry and the original lead messages.
   Search for `verificação` in Portuguese. Verify that the result includes the system entry.

## Lead notice and operator copy

While the lead is busy, trigger a failed member wake and let Swarm batch the notice.
Inspect the queued input, then let it dispatch. The notice beginning
`[swarm …] Updates for the lead` names Swarm and reads as an automated message on the left.
Its body remains readable. No **From the queue**, edit, rewind or fork action appears on it.
Queue the exact same body from the composer. Only this copy appears on the right with its
queue attribution and eligible actions. Reconnect, reload and confirm one row per admission.
An old unmarked prompt keeps its historical presentation even when its text matches.
Trigger a generated reminder with an operator post and resume a held notice from another
session. Both retain Swarm attribution. The original authored post still names its sender.

Queue another automated notice and an operator input while the lead is busy.
Finish the swarm before either dispatches. Verify the operator input remains
queued and the automated notice leaves the queue. An already running turn
continues. Confirm that the finished swarm sends no further notices.
Repeat with the extension interrupted after the daemon queues the notice
but before the extension saves the receipt. Finish after restart. Verify
that Swarm withdraws the original queued notice without sending it again.

1. In a Git-backed workspace, create a session on an agent whose tool list
   omits the Swarm tools. Send `/swarm Migrate the billing pages to the new
   table`. Verify that the first lead turn can call start, plan and add.
2. Add `invoices` and `receipts` with separate working copies. Record the
   session IDs, branch names and brief numbers. Verify that each member's
   first prompt contains its assignment brief. Have `invoices` commit one
   file. Have both members post progress.
3. Have `receipts` post a `blocked` message with `@invoices` before it reports
   done. Inspect `blocked_on` with the status tool and check that there is no
   new operator question. Resolve the dependency and have both members call done.
4. Verify the lead wakes to read the feed. Land the invoices branch in the
   lead's checkout. Retire both members and finish via the lead, then inspect
   status with the CLI. Expect `finished`, two finished assignments, zero
   outstanding wakes, archived member sessions, and no kept working copies.
   Verify the invoice file exists in the lead checkout and the invoices
   working copy path is gone.
5. Start another swarm. Stop its lead with `include_children: true`. Verify the swarm pauses.
   Verify all members and their helpers stop. Confirm the roster agrees with each session's status.
   Check that the lead and members record the same actor. No intentional stop should raise **Member stopped**.
   Repeat from the native tool with a caller outside the swarm. Expect `agent_session` on each session.
   Start another swarm. Stop only its lead with normal session controls. Verify
   the swarm pauses and holds a member mention. Prompt the lead and confirm
   the swarm stays paused until an explicit resume. Resume from the lead.
   Follow `next` to read the held mention and verify no duplicate turn starts.
   Repeat with an operator resume and verify one lead wake. Stop two members and mention
   them repeatedly from a peer. Expect each refusal in the post results and
   one lead warning per member for that stop. Restart a member, stop it again
   and verify a fresh warning. Archive the lead and verify the swarm pauses
   and its members stay available.
6. Start a new swarm and note its roster, latest message and read cursors.
   Disable Swarm and verify that the member sessions remain available and
   the command disappears. Re-enable the extension, verify the same swarm
   and feed, and send a fresh mention. Repeat the preservation check after
   a daemon restart.
7. Set `stall_minutes` to 1 with `ext__swarm__settings` before you create a
   new swarm. Leave the lead and members standing by. Verify one lead notice
   after one quiet interval, then verify `stalled: true` after another. Start a
   member turn and verify the flag clears.

8. In a fresh lead session, start a swarm with the right region empty. Verify
   that Swarm opens automatically once. Close it, trigger a member question,
   and verify the count appears without reopening the panel. Open Swarm, compare
   the header count and **Needs you** with `status.counts.needs_operator`, and
   answer the member in **Overview**. Verify the count clears. Without an item,
   verify that **Overview** says "Nothing needs your input right now."
   Check **Overview**, **Activity**, **Conversation** and **Team** at 360, 560 and
   1,180 px. Verify that no tab scrolls horizontally, that the longest member
   name is complete, and that a second column appears only in the wide panel.
   Reach all four tabs with the keyboard and check that focus stays visible.
   Repeat in a right-to-left layout, in light and dark themes, and with reduced
   motion. Change the language and verify that the tab titles change while the
   open view stays.
   Open a session whose stored panel tab is `progress`. Verify that the panel
   opens **Overview** and shows no Progress tab.
   Ask another question with `@operator`. Select **Dismiss**. Reopen the panel.
   Verify that the count decreases and the question still accepts a reply in Messages.
   Dismiss a pause alert. Verify that the swarm stays paused. Repeat the cause after resume.
   Verify a new alert. Retire an `add_failed` member and verify that its alert disappears.
   Mark a failed member as seen from its card. Repeat from the member header after another failure.
   Verify that the stopped member leaves **Needs you** on the lead and each member.
   Select **Mark all seen** in the header. Verify that pending requests still accept answers.
9. In this fresh swarm, repeat the dependency in step 3 and let a third member's
   turn fail. In **Overview**, verify one bar for each group, with one segment
   for each task. Distinguish the waiting member from the failed turn in **Needs
   you**. Verify that each item has a cause and only the actions that can work now.
   Verify that the stopped member has **Try again** beside **Open session**. Choose it, and
   verify that the member starts a new turn and its item goes away. Pause the swarm with a
   stopped member, and verify that its item has no **Try again**. When a notification is lost
   or refused, verify that a quiet note below **Needs
   you** opens **Conversation**.
   Have the third member also wait for `invoices`, and have `invoices` wait for
   `receipts`. Open the **Waiting** tile. Verify both waits on `invoices` and a loop
   that names only `invoices` and `receipts`. Compare with `blocked_on`. The lead's
   automatic wake creates no wait. Reply to the blocked message and verify that
   the wait ends. Then have `receipts` finish and verify that its wait ends too.
   Retire a member before it reports. Verify that its task is **Closed without a
   report** and is not in the finished count. Compare with `status.counts`.
   Pause and resume from the header. Open **Limits**, change the live-member
   limit, then set and remove a token limit. Choose **Finish the swarm** and then
   **Keep working**. Verify that the running turn continues.
   Archive the lead of an open swarm. Verify "The lead session is archived." and
   **Bring the lead back**. Restore the lead with it. Keep the swarm open through step 13.
10. Open **Conversation** while members post. Verify that it starts with the
    highlights and that other messages fold into one row with their count. Open
    that row, then show all messages. Verify one line for each message, with kind,
    author, readers and headline. Send a message without `headline` and verify that
    the row uses its first sentence.
    Post a `question`, a `decision` and a `handoff`. Filter by each kind, by a
    member, and by a phrase. Compare the results with
    `ext__swarm__read` and `{"highlights":true}`.
    Open a message. Verify its full text, images and thread. Reply with
    `reply_to` and verify the new message in the same thread. Cite a message
    without `reply_to` and verify that the first citation makes the thread.
    Open a message over the frame limit and verify that its complete text loads.
    Load earlier messages to the start and check that the control disappears.
    Mark the feed read, reopen it, and verify that the unread count includes only
    later messages. Pause, send a message to a group, and verify **Waiting for
    resume**. Resume and verify that the state changes to **Read** after the member
    reads it. Interrupt a delivery as in step 17 and verify that the message never
    shows **Read** for that member.
11. Add a member with a helper and retire a different member. In **Team**, verify
    the lead, the groups and the helper below its parent. Switch to **Timeline**
    before you open **Activity** and verify that each member has its lane.
    Open a member from **Overview**, **Activity**, **Conversation** and **Team**. Each time,
    use **Back** and verify the same tab, view and scroll position. Verify that the
    session in the window does not change.
    In the member view, check the task, state, result, images, turns, tool calls,
    last messages and brief. Expand one turn and compare its tool calls with
    `compozy session trace <member-id>`. Use **Open session** and verify that only
    this action navigates away.
    Send a message with **Message** and verify that it wakes only that member.
    Change the model and verify that the next turn uses it. Choose **Stop the turn**,
    cancel, and verify that the turn runs. Confirm it and verify that the member
    stays in the team. Choose **Remove from the swarm** and confirm it. Verify that
    the actions disappear and the report stays.
    Delete the session of a test member. Verify that its report and turns stay and
    that the tool calls are not available. Switch profiles during a trace read
    and verify that no content of the old profile appears.
12. In an open swarm, have one member complete two turns and mention another
    member in each turn. Have the recipient reply. In **Activity**, open **Timeline**,
    **Trace**, **Map**, **Messages** and **Tokens** at each width.
    Verify the two turns, with the lead first. Select a turn and verify its tool
    calls. In **Trace**, verify that a failed call is marked. In **Map**, select the
    pair and verify two messages in one direction and one in the other. Switch to
    **Table** and verify the same counts and selection. In **Tokens**, compare the
    totals with `ext__swarm__status`.
    With the keyboard only, reach a turn, a message and a member.
    Play the run from the start, change the speed and move the clock between the
    two mentions. Verify that all five views show the same time and that the pair
    has one message. Retire a member, move the clock to before that time, and
    verify that its lane returns. Select **Back to now**.
    In a run with more than one page, verify that the view starts with the newest
    part and that **Load the earlier part** adds the rest without a gap.
13. Post two captures of different sizes in one series and one capture in a second
    series. Verify them in **Overview** and in the view of the author. Compare the two
    images with the pointer and the arrow keys. Verify that the single capture has
    no comparison. Open an image at full size and step to the next one.
    Call `ext__swarm__panel_read` with `tab: "progress"`. Verify the series,
    thumbnails, original images and message numbers. Verify the Progress warning
    in `warnings` and as the first line of the text.
    Finish the swarm as in **Close a swarm with a result**. Verify that the
    conversation stays readable and that the composer and the member actions
    disappear. Start a new swarm in the same lead session. Use the keyboard to open
    the title menu and select the finished swarm. Verify its result, tasks and
    images. Verify that its members show no action and no live activity.
14. With a child-create fixture, write a staged change in a new checkout and
    fail session acceptance. Verify the checkout and change remain and the
    host reports the path. After clearing the change, verify that the owner
    can remove the abandoned checkout by ID and a different extension cannot.
15. Open two panels for the same swarm and change a member's state. Verify
    both update and that each keeps its own selection. With enough data to
    exceed the panel budget, verify that the panel and the CLI read return a smaller
    tree and that the text prints a `More:` line. Read the rest with `--part`.
    Drop a patch response and verify the next successful update sends
    a full tree. Disconnect one panel with a member view open. Reconnect and
    verify that the same member view returns with its content. Repeat with a
    member that is no longer in the team. Verify that no cached details appear.
    While the panel reconnects, select a tab that is not loaded. Verify a loading
    state, then the content of that tab.
16. Move a lead out of the original workspace or profile and verify the
    swarm pauses with its roster intact. Verify the message explains the
    absent lead. Archive a lead and verify `lead_archived`, with no member
    or working copy removed. Unarchive it and resume the same swarm.
    Confirm that a scoped deletion of the lead also preserves the roster
    until the operator finishes the swarm explicitly.
17. Interrupt a wake batch after its message commits. Verify each delivered
    wake still has its receipt and the next reconciliation retries the abandoned
    reservations with that same identity. Verify the lead is notified when
    delivery remains lost. Post a new mention to retry a lost wake. Read a
    message while its wake is queued, then post a second mention. Verify
    that the queued wake or a successor still covers the unread mention.
    Let a member report completion between a lost wake and a lost follow-up
    from a peer. Confirm that the batch lists both message numbers and the
    intervening completion without implying that the peer's request is done.
    Repeat with a follow-up from the lead. Verify that the notice retains
    the earlier completion and says the assignment reopened. A batch covering
    only the new request must omit the older completion.
    Have the lead post a blocked note without mentions and stand by. Verify
    no reminder about its own note. Have a member mention the lead. Verify
    the pointer names the first unread author other than the lead. Read an
    exact message and a filtered page without advancing. Confirm a normal
    read still returns the note and mention in order. Read a member report
    before its reminder is batched and verify no stale reminder arrives.
    Interrupt a member's `done` notification. Check `seq`, the saved report,
    the finished assignment and the per-recipient `not_woken` reason.
    Reuse the request ID after recovery and verify a single saved report.
    Compare an earlier lost wake with a later completion. Verify the notice
    identifies the affected message and reports delivery as unknown.
18. Start stopping a roster while a member is admitting its first turn.
    Run `ext__swarm__stop` with starting, idle, working and failed members that still have live sessions.
    Include pending permissions, questions and credential requests. Verify each live session stops and the swarm pauses.
    Verify no stopped member receives another stop. Check that no intentional stop raises a recovery need.
    Verify Stop includes that member. When a member is missing from the
    catalog, verify Stop returns a warning. If one member fails to stop
    during Finish, verify the remaining members stop and retire and that
    the failed member remains visible as retiring until a retry succeeds.
19. Post an image from a member's working copy while another member reads
    the feed. Verify the read completes and that a rejected post leaves no
    accessible capture. Open an older message that exceeds the read budget
    and verify the returned sequence can be passed as `after`.
20. Reconcile an orphan member with an owned checkout whose commits are
    integrated. Verify guarded removal uses the parent's landing checkout.
    Repeat with a shared or unmerged checkout and verify it is retained.
21. Queue several refreshes for two open panels while a member works.
    Verify the panels catch up without losing their own selection, and that
    Status reports the persisted snapshot without changing the swarm.
22. Start a swarm from a lead with earlier token usage. Verify the limit
    counts usage from the moment each session joined. If one provider gives
    no usage data, verify Status reports incomplete usage and the feed warns
    once. Wakes pause when known usage reaches the limit. Finish the swarm,
    use the lead session for unrelated work, and verify those later tokens
    are excluded when rebuilding finished history.

23. Finish one swarm, leave another open, and pause a third in a disposable
    profile. Verify finished history survives with default settings. Set
    `finished_retention_days` and advance the clock past the grace period.
    Verify that disabling retention or increasing its duration after a
    sweep finds a candidate preserves that history. Re-enable the original
    period and let the grace period elapse. Verify only the finished swarm expires, its unshared captures are removed, and shared
    captures stay readable. Page through the list and try adding a new
    member when the lifetime cap has been reached.
24. Simulate a failed integrity check in a disposable Swarm store. Verify
    status, list, and the panel report read-only. Use Stop and confirm it
    stops annotated members without trying to update the damaged store.
25. Restart with a Swarm store owned by a non-default profile. Verify its
    pending recovery runs before calling any tools in that profile, even
    with the default profile's extension disabled. Verify a crash in one
    profile leaves the other profile's panel stream open.
26. Search for an old message using a phrase, then select older and newer
    pages in the lead's history selector. Verify a large first feed item
    remains selectable within the frame budget. When Finish is interrupted,
    verify **Stop sessions** can still stop a member in retirement.
27. Queue a wake for a stopped or Later session and resume the swarm.
    Verify Resume completes without duplicating the queued wake. Verify a
    different member's stable refusal still reaches the lead. Stop an
    idle-released member as the operator and confirm another member's
    mention leaves it stopped. Run more than 8 lead-and-member exchange rounds
    and verify lead → member wakes continue without hitting `message_hop_limit`.
    When a `message_hop_limit` refusal does occur (for example from a peer chain
    or an external input at the configured limit), verify the lead receives one actionable notice
    instead of repeated per-minute notices while the refusal persists.
28. Open a session-owned terminal from a member, record its process and
    retire the member after landing its work. Verify the process stops
    before the checkout is removed and the merged Swarm branch disappears.
    Repeat with an unmerged checkout and verify the checkout and branch stay.

The `swarm-ui` E2E tests in `web/e2e/__tests__/session-panels.spec.ts` cover the
result, the replay, the member view, the widths and the keyboard. E2E-002 there covers automatic opening,
question counts and answers, Pause, Resume, operator messages, Stop the turn
and Remove from the swarm. Check themes, keyboard navigation and recovery in the
live walk.

## Close a swarm with a result

QA impact 2026-12-23 (`swarm-ui`): steps 8 to 13 and 15 above, this section and the upgrade section
changed. The changed steps are **not walked**.

1. Finish a swarm as the lead with `summary`, `outcome: "delivered"`, `result`, two `links`, `proof` and two
   `left` items. Verify the same fields in `ext__swarm__status` and in **Overview**.
2. Open **Overview**. Verify the outcome, the result, the first link as a button, the proof, **Left for you**, the
   images, how the work ran, the full summary, each task and the unmerged work.
3. Verify the row of the lead in the session list: "Delivered · 2 left for you".
4. Select **Mark as handled** on one item. Verify the count in the panel, in `status` and in the session list.
   Clear the mark and verify that the item opens again. Restart the daemon and verify the same state.
5. Call `ext__swarm__mark_handled` from the shell with the item `id`. Verify the change in the open panel.
   Call it from an agent session. Expect `tool_denied` with the reason `visibility_denied`, and no change.
   Verify that the tool list of the agent does not have it.
6. Call it for an open swarm. Expect `swarm_state`.
7. Repeat `finish` with a different result. Verify that the first saved result stays.
8. Try a `result` of 201 characters, a `result` with a line break, and a link with the `file:` scheme.
   Expect `too_large` or `invalid_input` that names the field. Verify that the swarm stays open.
9. Finish a second swarm with `summary` only. Verify **Finished**, the open summary and no invented outcome.
10. Use **Finish the swarm** in the panel for three swarms: some tasks finished, none finished, all finished.
    Expect **Partly delivered**, **Cancelled** and **Finished**. Verify the standard summary.
11. Send `derive_outcome` from an agent session. Expect `invalid_input`.
12. Open a swarm that finished before the upgrade. Verify **Finished** and its complete summary.
13. Set `finished_retention_days` and let the finished swarm expire. Verify that the left items and the outcome
    on the row of the lead go away with it.

## Recover a mention and inspect the roster

1. List an older open swarm and newer finished swarms with `limit: 1`. Follow each cursor.
2. Verify the open swarm appears first and every swarm appears once. Check the same order in panel history.
   Resume a paused swarm between pages. Expect a cursor error. Restart the list and verify each swarm appears once.
3. Change a member's runtime. Verify the group title loses the previous model suffix and retains its descriptive text.
4. Retire a working member. Verify status omits current activity for that member.
5. Delay a mention receipt beyond the host timeout. Verify the original admission survives several unknown status checks.
   Expect one lead notice with a direct retry option. Confirm the original receipt without a second send.
   Read the feed before a delayed queue receipt arrives. Verify the host cancels the queued prompt.
   Repeat with Pause. Verify the lead receives no stale notice for the canceled prompt.
   Simulate a timeout without admission. With a live invocation and `receipt_missing: true`, verify bounded retries with the same key.
   Interrupt a member mention, a blocked report and a lead mention before the host records a receipt.
   Restart the isolated daemon. Expect no new target prompt, one lost wake per message and a lead notice.
   Verify each feed message remains readable and each target can receive a new mention.
   Retry a rate refusal without the invocation and with `require_sender_reservation: true`.
   Expect `session_prompt_idempotency_conflict`, no new admission and no provider call.
   Post an operator mention while the swarm is paused. Resume as the lead.
   Interrupt delivery before the first claim and again after the claim, before the host creates a receipt.
   Restart the isolated daemon for each case. Expect no new member turn and one lost wake.
   Repeat with a sender reservation. Expect one delivery under the original key with the lead's limits.
   Recover an unsent system notice without a session sender after restart and after extension reactivation.
   Expect one prompt with `extension:swarm` provenance in each run.
   Interrupt the daemon after it reserves an operator notice and before dispatch. Restart the isolated daemon.
   Expect `reservation_retryable: true` and one delivery under the original key.
   Repeat with a member mention and a blocked report. Verify the original sender, hop count, and stop policy.
   Change the extension instance or remove the stop policy. Verify the host rejects both retries.
   Repeat with a live request and a committed dispatch. Verify neither permits a second delivery.
   Send the same key from another extension instance during the lookup. Verify both retry flags retain their previous values.
6. If a retry conflicts, check the original receipt. A confirmed queue entry must keep its identity.
7. Fail the member turn before it reads the feed. Return a provider rate limit with a retry delay.
8. Verify the lead notice includes the member, feed number, delay, and retry instructions without raw provider details.
9. Check `wakes.failed` and the member's `rate_limit`. After the delay, post a new mention and let the member reply.
10. Check that a later successful turn clears the current rate limit.
11. Return the rate-limit event before the catalog identifies its turn. Verify one notice after the catalog catches up.
12. Mention a member while the isolated daemon drains. Expect `daemon_draining` in `not_woken`.
    Start the daemon again. Expect one wake without a new post, and no lost wake.
13. Post a note that mentions nobody, then mention the member. Verify the wake names the first unread message and the message that addresses the member.
14. Read as that member with `view: "focus"`. Verify the note has `excerpt: true` only when it exceeds 500 bytes. Read it in full with `seq`.
15. Mention a working member, then let it call `ext__swarm__done` before it reads. Verify `unread_mentions` in the result and in the status roster.
16. Let a member end its turn without a post. Expect one lead notice for that instruction after about one minute.
17. Leave the swarm quiet for several stall intervals. Verify the lead receives one notice until a member or the operator acts.
18. Call `ext__swarm__add` with `runtime: null` and an assignment over 120 characters. Verify a live member and a warning.
19. Call `ext__swarm__done` from the CLI with `--session` set to a live member. Verify `reported_by: "operator"` on the feed message and the finished assignment.

## Restart a member with a fresh context

QA impact 2026-12-28 (`swarm-member-restart`): this section, the panel section and the next section are new.
Each **Result 2026-12-28** names the head of its results. The front matter stays `untested`, because some steps of this
file have no result on the final head.

Use an isolated lab, a Git-backed workspace and a live provider. Swarm is open, and `stream` has its own working copy.

1. Let `stream` make one commit, change to a branch with another name, and save one tracked change and one
   untracked file without a commit. Record its session ID, path, branch, HEAD and `git status`.
2. Start a long turn of `stream` with a background process. Post one message that mentions `@stream`. Do not let it read.
3. Give the lead this fact without the name of a tool: "`stream` tried four small variants and the requirement is
   still not met." Verify that the lead calls `ext__swarm__restart`. Verify that the brief has the requirement, the
   present state, what failed, what to try and the done bar. Verify that it does not paste earlier reasoning.
4. Verify that the running turn and the background process stop. Verify that the result has a new `session_id`, the old
   ID in `previous_session_id`, `restarts: 1`, `message_sent: true`, and the path and branch of step 1.
5. Compare HEAD, the branch and `git status` with step 1. Verify that the commit and the two local files stay.
6. Open the new session. Verify that its first message says that an earlier session of `stream` worked on this. Verify the
   path, the branch, the count of uncommitted files, the number of the unread message and the full brief.
   Verify that the session has no text of the earlier one, and that it inspects the working copy before it edits.
7. Open the earlier session. Verify that it is archived and that its full transcript is readable. Open its
   Swarm panel and verify the same swarm.
8. Verify that the brief is a public message of the lead in **Conversation**. Verify that the live-member count did not change.
   Mention `@stream` and verify that only the new session wakes. Let it call `done` and verify the report of `stream`.
9. Call `ext__swarm__status`. Verify `restarts` and `previous_session_ids`. Repeat with `compact: true` and verify
   that only `restarts` stays. Verify that a member without a restart has none of these fields.
10. Give the lead an unrelated slice while `stream` stands by. Verify that the lead restarts `stream` and does not add a member.
    Send an `assignment` and a `runtime` in this call. Verify the new title, the open task and the new runtime.
    Then ask for one more change in the same slice. Verify that the lead mentions `@stream` and does not restart it.
11. Let `stream` add a helper. Restart `stream` and expect `member_has_helpers` with the name of the helper. Let `stream`
    restart the helper and verify a new session. Retire the helper and verify that the restart of `stream` succeeds.
12. Restart a member with a `shared` working copy. Verify the same checkout. Verify that the first message says that
    uncommitted files can belong to other members.
13. Repeat a finished call with the same `request_id`. Verify the same result and no new session. Try an empty brief, `lead`,
    a retired member, a paused swarm, and calls from a peer and from the operator. Verify one refusal for each call.
    Verify that no session changed.
14. Request a runtime that is not available. Expect `runtime_unavailable`. Verify that the member continues in its session.
15. Land the work of `stream` and retire it. Verify that a merged and clean working copy is removed. Repeat with an
    uncommitted file and verify that the working copy stays.

### See the earlier sessions in the panel

1. Restart one member two times, and keep another member without a restart. Use the Web in English.
2. Open the member with two restarts. Verify **Earlier sessions** after the brief, with **Restarts: 2** and two rows.
   Verify that the newest is first, and that each row has its end time, its tokens and **Open session**.
3. Reach each **Open session** with the keyboard and verify a visible focus. Open each session and verify the correct transcript.
4. Open the member without a restart. Verify that its view has no **Earlier sessions**.
5. Hold a restart before it finishes. Verify the status text **Restarting** on the row of the member. Release it and verify
   that the text goes away.
6. Delete one earlier session. Verify that its row goes away and that **Restarts: 2** stays.
7. Finish the swarm. Verify that the block and the remaining row stay, and that the session opens.
8. Change the language to Brazilian Portuguese. Repeat steps 2 to 7. Verify **Sessões anteriores**, **Reinícios: 2**,
   **Reiniciando** and **Abrir sessão**, and no English text in the block.
9. Repeat step 2 at 360, 560 and 1,180 px in the light and dark themes. Verify that the block does not scroll horizontally.

### Result 2026-12-28

The walk ran at head `a7c5ca9ef7` in an isolated lab on macOS with the Web in Chromium. "Live" is provider `claude` with
a lead on `claude-sonnet-5-6` (low effort) and `stream` on `claude-haiku-5-5`. "Mock" is the mock ACP provider with a
scripted lead that calls the same native tools.

| Restart step | Method | Result | Evidence |
| --- | --- | --- | --- |
| 1 to 3 | live | pass | The lead got only the fact and called `ext__swarm__restart` itself, in two swarms. The brief had the requirement, the state, the failures, a new direction and the done bar. |
| 4, 5 | live | pass | The running turn and a background `http.server` stopped. The commit, the branch and the local files did not change. |
| 6 | live | pass | The first message had the path, the branch, 3 uncommitted files, `#6` and the full brief. The first tool call read Git. |
| 7 | live, mock | pass | The earlier session was archived before the first turn of the new one. Its panel showed the same swarm. |
| 8, 9 | live | pass | The mention woke only the new session. `compact: true` kept only `restarts`. |
| 10 | live, mock | pass | The live lead restarted `stream` for an unrelated slice and used a mention for one more change. The mock lead sent `assignment` and `runtime` together. |
| 11 to 14 | mock | pass | Each refused call gave the code of the contract, and no session changed. |
| 15 | live, mock | pass | Retire removed the merged and clean copy, and kept the copy with an uncommitted file. |

| Panel step | Method | Result | Evidence |
| --- | --- | --- | --- |
| 1 to 7 | mock | pass | The block, the keyboard focus, **Restarting** in **Team** and in the member view, the deleted session and the finished swarm agree with the steps. |
| 8 | mock | **fail** | The block and **Restarting** keep the earlier language after a language change. They are correct after a reload of the page. |
| 9 | mock | pass | No horizontal scroll at 360, 560 and 1,180 px in the two themes. |

During a held restart, **Overview** showed "1 in an unknown state" and no row for the member.

Head `3f38d95ca8` repairs the two failures. This is the second walk:

| Step | Method | Result | Evidence |
| --- | --- | --- | --- |
| Restart 1 to 7 | live | pass | The lead called the restart itself. The commit, the branch and 3 local files stayed, and a background server stopped. The archive of the earlier session came before the first message. The member had no unread mention in this run. |
| Panel 8 | mock | pass | The block and **Restarting** changed in the two directions without a reload of the page. |
| Restarting state | mock | pass | **Overview** showed "1 restarting" and "1 reiniciando". **Team** and the member view showed **Restarting** and **Reiniciando**. |

Head `e31441b392` has one more mock restart with the panel open, in the two languages. **Overview**, **Team** and the member view
showed **Restarting** and **Reiniciando** during the restart. After it, the member view showed one earlier session and **Restarts: 1**.

Head `262a1ca2f5` has a short recheck with the mock ACP provider. The commit, the branch and the local files did not change:

| Case | Result | Evidence |
| --- | --- | --- |
| Runtime of the present session | pass | `compozy session runtime set` changed the model of the member session. A restart without `runtime` used the changed model, and an explicit `runtime` replaced it. The Web picker has no result. |
| Removal of the working copy while the host accepts the new session | pass | `compozy worktree remove --force` gave `worktree_operation_in_progress`. The working copy stayed, the restart ended with one first message, and a mention started a turn. |
| Turn that the restart stops | pass | The history has the turn with its end time. The provider gave no tokens for it. |
| Turn of the earlier session between the switch and its archive | **fail** | The history has the turn with its end time, and the open swarm counted its 3,150 tokens. `finish` removed them: the total changed from 17,350 to 14,200 with `complete: true`. **Activity → Tokens** showed them as **Not assigned to a turn**. Commit `3a7a958e37` repairs this: the total was 17,350 before and after `finish`. |

## Interrupt a member restart

Use a disposable swarm and a host fixture that can hold a reply. Before each step, give `stream` one commit and one
uncommitted file. After each step, verify that the commit, the branch and the file did not change.

The final point is the moment when Swarm saves the decision to stop the earlier session. A new session that exists
while the earlier one still runs is before that point. A stop request of the earlier session is after it.
To keep a restart unfinished after that point, refuse the archive of the earlier session. Permit it immediately before the next action,
because Swarm tries again every 30 seconds.

1. **Daemon restart before the final point.** Hold the reply of the child creation and stop the lab daemon. Start it again.
   Do not repeat the call. Verify that `stream` stays live with its earlier session. After 2 minutes, verify that the new child
   is archived. Verify one notice to the lead: "Swarm canceled the restart of stream, because it was interrupted.
   stream keeps its present session."
   Repeat the call with the same `request_id`. Expect `restart_interrupted`. Use a new ID and verify that the restart succeeds.
2. **Daemon restart after the final point.** Hold the stop reply of the earlier session and stop the lab daemon. Start it again.
   Do not repeat the call. Verify that Swarm archives the earlier session, and then sends one first message to the new one.
   Verify one notice to the lead: "Swarm finished the restart of stream after an interruption." It has the number of the brief.
   Verify that the roster has the new session and `restarts: 1`.
3. Repeat step 2, but let the lead repeat the call with the same `request_id`. Verify one new session, one brief and one first message.
4. While a restart is not finished, call it with another `request_id`. Expect `restart_in_progress` with the first ID.
   Call `ext__swarm__set_runtime` for `stream` and `ext__swarm__add` from `stream`. Expect the same error.
   Verify `restarting: true` in the status.
5. Refuse the archive of the earlier session. Expect `restart_incomplete`, and no first message in the new session.
   Permit the archive and repeat the call with the same `request_id`. Verify one first message.
6. **Pause.** Interrupt a restart after the final point and pause the swarm. Verify that the earlier session closes and that the new one
   gets no message. Resume. Verify one first message.
7. **Retire.** Interrupt a restart before the final point, and then retire `stream`. Verify that both sessions are stopped and archived.
   Repeat after the final point. In both cases, verify that the new session gets no first message, also after a daemon restart.
   Verify that the working copy stays because of the uncommitted file.
8. **Finish.** Interrupt the restarts of two members, one on each side of the final point. Finish the swarm. Verify that no session of the
   two members is active, that none of them got a first message, and that the feed stays readable.
9. **Stop.** Interrupt a restart after the final point and call `ext__swarm__stop_member`. Verify that no session of `stream` works.
   Repeat the restart call with the same `request_id`. Expect `message_sent: false` and no first message.
   Verify that the brief is unread. Mention `@stream` and verify that its new session starts and reads the brief.
   Repeat with `ext__swarm__stop` and resume the swarm before the mention.
10. Repeat step 9 before the final point, while the earlier session works. Verify that the new child is archived. Verify that `stream` keeps
    its earlier session, and that its turn stopped.
11. Stop `stream` or the swarm after the host accepted the first message. Verify `message_sent: true` and a stopped new session.
12. Stop the lab daemon with SIGKILL after the roster has the new session, and before its first message. Start it again.
    Verify one first message and one notice.
13. Refuse the archive of the earlier session and stop the swarm. Expect `restart_incomplete`. Verify that the swarm is paused and
    that neither session works.
14. Delete the new session before its first message. Verify that the lead gets the instruction to assign the work to another member.
    Verify it in the result of the call and in the notice.
15. Repeat step 1, but refuse the archive of the canceled child. Prompt the child and the earlier session, so that the two work.
    Call `ext__swarm__stop_member`. Verify that the two sessions stop. Repeat with `ext__swarm__stop` and with `ext__swarm__finish`.
    Permit the archive and verify that Swarm archives the child.
16. Keep the canceled child of step 15. Stop `stream` as the lead, and prompt only the child. Stop the swarm as the operator.
    Verify that the child stops, and that the panel still shows that the lead stopped `stream`.

### Result 2026-12-28

The walks used the mock ACP provider in an isolated lab. Hooks held the replies of the host, a SQLite trigger refused an
archive, and SIGKILL ended the lab daemon in steps 1, 2, 3, 7, 12, 15 and 16. The commit, the branch and the local files did not
change in any walked step. A dash means that the step was not walked on that head.

| Step | `a7c5ca9ef7` | `3f38d95ca8` | `90529b4338` | `e31441b392` | `262a1ca2f5` | Evidence |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | **fail** | pass | pass | pass | pass | On the first head, SIGKILL left the child active. Then Swarm canceled the restart and archived the child after 2 minutes, with one notice. The same ID gave `restart_interrupted`, and a new ID succeeded. |
| 2 | **fail** | pass | - | pass | pass | On the first head, SIGKILL caused `session_not_active` and no first message. Then the new session got one first message, the lead got one notice with the brief number, and a mention started a turn. On `90529b4338`, the earlier session had already stopped, so the restart had no interruption and this step has no result. |
| 3 | - | pass | - | - | - | One new session, one brief and one first message. |
| 4 | pass | pass | - | - | - | The calls gave `restart_in_progress` with the first ID. The status had `restarting: true`. |
| 5 | - | pass | - | - | - | `restart_incomplete` and no first message, then one first message after the archive. |
| 6 | - | pass | - | - | - | The earlier session closed during the pause. The first message came after the resume. |
| 7 | - | pass | - | - | - | The two sessions stopped and were archived. No first message came, also after a daemon restart. The working copy stayed. |
| 8 | - | pass | pass | pass | - | No session was active, and no new session got a first message. |
| 9 | - | pass | pass | pass | - | The repeat gave `message_sent: false`. A mention started the new session, and it read the feed. |
| 10 | - | pass | pass | pass | - | The child was archived. The member kept its earlier session, and its turn stopped. |
| 11 | - | pass | - | - | - | The repeat gave `message_sent: true`, and the new session stopped. |
| 12 | - | pass | - | - | - | One first message and one notice. |
| 13 | - | pass | - | - | - | `restart_incomplete`, a paused swarm and two stopped sessions. |
| 14 | - | pass | - | - | - | The result and the notice told the lead to assign the work to another member. |
| 15 | - | - | **fail** | pass | - | `finish` and `stop` stopped the two sessions. On `90529b4338`, `stop_member` stopped only the child, and the member still worked 12 seconds later. On `e31441b392`, the two sessions stopped in less than 1 second, for a call of the operator and of the lead. The call gave the archive error, and the repeat succeeded. |
| 16 | - | - | - | pass | - | The status and the panel said that the lead stopped `stream`, also after a stop of the member and of the swarm by the operator. The child stopped. |

On `e31441b392`, two of three operator calls of `stop_member` in step 15 lost the cause of the stop: the status said `unknown`,
not `stopped_by_you`. The calls of the lead and 11 operator calls without a refused archive kept the cause. In step 16, the turn
of the stopped member had no end time, so the panel showed it as **Live** 12 minutes later. This occurred in 2 swarms
of the lab, and both had a restart. One swarm without a restart had stops, and its turn closed. The session event logs show the
cause: the host escalated the stop during a tool call and stored no end event for the turn, so Swarm had no end to read.

On `262a1ca2f5`, the notice of step 1 ended with "stream keeps its present session." The error for the same ID had the same sentence.

## Upgrade a Swarm store with existing turns

1. In an isolated workspace, use a schema 17 binary (the last release before this change) to record a failed turn, a feed message and a pending notice.
2. Post a capture. Stop the lab daemon. Copy the workspace and profile store with the daemon backup.
3. Verify the copy contains `swarm.db`, all existing SQLite sidecars and the capture in `assets/`.
4. Open that workspace and profile with the current extension. Verify the feed, capture, read position and pending notice survive.
   Verify that an older finished swarm has no outcome, and that an old message has the headline of its first sentence.
5. Verify the earlier failure has no inferred `rate_limit`. Trigger a new provider limit and verify its retry delay.
6. Post another message. Stop the lab daemon and copy the upgraded store separately.
7. Open the upgraded copy with an earlier release (schema 22 or 23). Expect a schema version error.
8. Reopen the copy with a compatible binary. Verify the latest message, capture and notice state remain intact.
9. Inspect the pre-upgrade copy in isolation. Verify the capture opens and the later message is absent.

### Result 2026-12-28

Step 7 passed in part. The Swarm process of the released CLI v0.8.20 (tag commit `a508f6bbd8`, Swarm schema 22)
refused a schema 24 store and did not change it. The store was not the copy of step 6, and the daemon and Web path has
no result. The other steps have no new result.

| Check | Method | Result | Evidence |
| --- | --- | --- | --- |
| Refusal of a newer store | Swarm process, test host | pass | The process opened a copy of the lab store of the restart walks (schema 24, 422 messages, 98 restarts). The reconciliation at the start and the `ext__swarm__list` and `ext__swarm__limits` calls from the test host gave "swarm database schema_ahead: found 24, supported 22". |
| Store stays unchanged | Swarm process, test host | pass | After the process ended, the store had the same SHA-256, size, schema version and message count. SQLite added an empty `-wal` file and a `-shm` file. |
| Control with an empty store | Swarm process, test host | pass | The same process opened an empty store in a second workspace. It applied schema 22, and `ext__swarm__list` succeeded. |
| Error text in the daemon and the Web | daemon | no result | The v0.8.20 daemon started with its own profile store. A release build starts no extension before the sign-in. The lab has no account. |

An earlier walk used a different copy: the complete data directory from head `3f38d95ca8`, with 167 Swarm messages.
The v0.8.20 daemon did not start: "database schema is ahead of this binary". The profile store caused that refusal
before the Swarm check. The Swarm store kept schema 24 and its 167 messages.

## Share unchanged files with member working copies

QA impact 2027-01-01 (`worktree-cow-checkouts`, QA-001): the key and the log event have new names, the event has more
fields, and shared files no longer keep the time of the caller's file. Steps 1, 3 and 4 **passed** on 2027-01-01 for one
`own` member. Step 2 was **partly walked**: one member, and no helper. Step 6 with the new key name is **pending**.
`MS-worktree-config-bootstrap` has the walk for the other origins.

QA impact 2026-12-21 (`swarm-cow-checkouts`, QA-001): steps 1 to 7 passed on 2026-12-21. Step 8 is **not walked**.
The front matter stays `untested`, because step 8 and the other sections of this file have no new result.

Use macOS with APFS, an isolated lab and a Git repository with at least 25,000 tracked files. Keep the
repository and the worktrees root on the same volume. Do not use `du` to measure sharing, because it
does not detect shared blocks.

1. Leave `worktrees.clone_checkouts` unset. In the lead's checkout, edit one tracked file and create one
   untracked file. Do not commit them.
2. Record the volume's free space. Start a swarm and add four `own` members. Let one member add an `own` helper.
   Record each add time and the free space after the last add.
3. Expect one `worktree checkout ready` event per checkout with `method=clone`, `donor=caller` and no
   `donor_changed_files`. Expect a much smaller drop in free space than five full checkouts.
   Expect one modification time for all shared files of a checkout, not earlier than the start of the add.
   Expect no `.compozy-clone-probe-*` directory next to the checkouts.
4. In each checkout, expect an empty `git status --porcelain` and the committed content of the edited file.
   Expect the untracked file to be absent. Verify that `uncommitted_in_caller` reports the lead's changes.
   Verify that the lead's edit and untracked file are unchanged.
5. Edit and commit one file in one member. Verify that the file does not change in the lead or in another member.
   Merge the branch into the lead's checkout and retire the member. Expect the working copy to be removed.
6. Set `worktrees.clone_checkouts` to `false` in the workspace. Repeat steps 2 to 4 with a new swarm.
   Expect `method=git` and `reason=disabled`, the same content, and a drop in free space close to five full checkouts.
   Record the times next to the first set, with the machine load. Unset the key.
7. Follow the interrupted add in `RT-worktree-reconcile-branch-safety`. Then add the member with a new name and a new
   `request_id`. Expect a complete checkout.
8. Finish the swarm. Move the lead session to a second computer, start a swarm there and add an `own` member.
   Expect a complete checkout and one event in that computer's log. The method depends on that computer.
9. In a second repository, commit the index paths `A/one` and `a/two` with `git update-index --cacheinfo`. Add one
   `own` member. On a volume that ignores case, expect `method=git` and `reason=path_collision`.
   Expect the same names, bytes and status as a plain `git worktree add` of that commit.

### Result 2027-01-01

The walk ran at head `72103db49c` in an isolated lab with a mock lead and a mock member. Setup: macOS 27.3.1, Git 2.56.0,
an APFS disk image and a repository with 33,092 tracked files. It did not walk steps 5 to 9.

| Step | Result | Evidence |
| --- | --- | --- |
| 1 | pass | The key was unset. The lead had one edited tracked file and one new untracked file. |
| 2 | partly walked | One member joined, without a helper. Free space fell by 18.4 MB. `duration_ms` was 16,505 at a load of 36 to 39, so the time is not conclusive. |
| 3 | pass, one member | One event had `method=clone`, `donor=caller`, `cloned_files` 33,078 and `git_files` 1, without `donor_changed_files`. All 33,078 shared files had one modification time, not earlier than the start of the add. No probe directory remained. |
| 4 | pass, one member | The status was empty, the edited file had its committed content, and the untracked file was absent. `uncommitted_in_caller` was 2. The lead's two files did not change. |

### Result 2026-12-21

This result is for `swarm-cow-checkouts`, with the earlier key and event names.

The full walk ran at head `2be88ee4d`. One short check ran at head `efafb2ffd`, which adds the check for
colliding index paths. Setup: macOS 27.2.1, Git 2.56.1, one APFS volume and an isolated lab. The sessions used a
mock ACP provider, not a live one. The repository had 30,011 index entries: 30,000 regular files, 10 symlinks and
1 gitlink, with about 1,045 MB of content.

| Step | Head | Result | Evidence |
| --- | --- | --- | --- |
| 1 | `2be88ee4d` | pass | The lead had one edited tracked file and one new untracked file. |
| 2 | `2be88ee4d` | pass | Four members and one helper of a member joined. The table below gives the times. |
| 3 | `2be88ee4d` | pass | Each checkout had one event with `method=clone`. `cloned_files` was 29,999 and `git_files` was 1. For the helper, the counts were 30,000 and 0. No probe directory remained. |
| 4 | `2be88ee4d` | pass | Status was empty and each regular file matched its index blob in 5 of 5 checkouts. All 60 executable files kept their mode. The lead did not change. `uncommitted_in_caller` was 4: one edited file and three untracked files. |
| 5 | `2be88ee4d` | pass | The edit did not appear in the lead or in another member. The branch merged and the retire removed the checkout and its registration. |
| 6 | `2be88ee4d` | pass | Each event had `method=git` and `reason=disabled`. The content checks of step 4 passed in 5 of 5 checkouts. |
| 7 | `2be88ee4d` | pass | The new member had a complete checkout with `method=clone`. |
| 8 | none | **not walked** | The operator did not approve a second computer for this walk. |
| 9 | `efafb2ffd` | pass | The event had `method=git`, `reason=path_collision` and `duration_ms` 275. Names, modes, bytes, commit and status matched a plain `git worktree add`. |

Times and free space at `2be88ee4d`, in run order. Session checkpoints were off for these sets. Each cell lists the
four members and then the helper.

| Set | Key | Add time (s) | `duration_ms` | Drop in free space | Load, start to end |
| --- | --- | --- | --- | --- | --- |
| offD | `false` | 12.57, 9.91, 8.33, 8.28, 8.41 | 11781, 9121, 7574, 7532, 6944 | 4,768 MB | 24.2 to 17.6 |
| onD | unset | 5.08, 4.44, 4.78, 3.89, 4.81 | 4433, 3930, 4249, 3351, 4243 | none (244 MB gain) | 17.6 to 15.4 |
| onE | unset | 7.09, 5.94, 6.12, 5.71, 5.21 | 6388, 5154, 5279, 5032, 4417 | 91 MB | 14.5 to 16.2 |
| offE | `false` | 7.04, 6.34, 6.96, 6.71, 10.31 | 6379, 5690, 6234, 6043, 8404 | 5,467 MB | 16.2 to 14.3 |

- During offD, the daemon still deleted about 2.1 GB of older lab checkouts. The offD drop is too low for that
  reason, and its times include that work. Use offE for the comparison of free space.
- The free space of the idle volume changed by up to 143 MB between readings.
- The volume reported about 0 MB of private data in each measured clone, and 1,122 MB in each measured full checkout.
- The disk result is clear. The time result is not: onE and offE are close, and the load changed between sets.

At `efafb2ffd`, two `own` members with the key unset had `method=clone`, the same counts and an empty status.
`duration_ms` was 5999 and 4689, with load 13.1 to 17.7. These values are in the range of onD and onE, so this check
shows no measurable cost for the new path check.

Existing behavior outside this change:

- With session checkpoints on, which is the default, each member start stored about 457 MB. The baseline capture
  also reached its 5-second limit for each member. The add times were 10.08 s to 10.60 s with clones and 10.69 s to
  13.81 s without clones. The daemon deleted older lab checkouts during those two sets, so they are not a clean comparison.
- After a daemon restart, an interrupted member stays in the roster as `adding`.

## Interrupted member checkout

1. Stop the daemon during creation of a member checkout. Start the daemon again.
2. Commit on the lead branch and retry the same member. Verify the original base commit.
3. Repeat without a retry. Verify that recovery releases the slot after a safe rollback.
4. Repeat with a new commit on the member branch. Verify that recovery keeps the branch and reports the incomplete rollback.
5. Initialize a submodule in a failed member checkout. Retry creation, then request removal. Verify both operations preserve the checkout.
6. Commit locally in that submodule. Restore the recorded submodule commit and deinitialize the submodule. Repeat both operations.
7. Verify recovery preserves the unpublished commit, the member branch and the original reservation.

## Lead from an always-on agent

1. Remove one Swarm tool from the agent ceiling. Verify that start returns `instance_child_tools_denied` without a member.
2. Permit all Swarm tools. Start from the active main session. Set the agent limit to one.
3. Request a shared checkout. Verify `instance_child_needs_worktree` and no new session or checkout.
4. Submit two concurrent adds with separate worktrees. Verify one child and one `instance_child_limit` with `live: 1` and `limit: 1`.
5. Repeat the accepted request. Verify the same session and checkout. Compare the child's tools and paths with the parent policy.
6. Request a helper from the member. Verify `instance_child_depth`. In **Settings → Automation**, turn off **Agent teams** and verify `instance_children_disabled` from the lead.
7. Inspect `team` in the agent and Swarm status. Verify `open_swarm` blocks rotation until the lead finishes the Swarm.
