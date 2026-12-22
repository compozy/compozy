---
id: ET-swarm
area: ET
title: Run and recover a swarm from the session panel, transcript and CLI
persona: Ada
journey: J-extension-kit-lifecycle
expected: An operator starts a swarm with a restricted lead, lands a member branch, and keeps a readable feed after finish. Stops, extension disable and daemon restart preserve the documented swarm state.
entry_points: /swarm in a session transcript; Swarm in a session header; compozy tool invoke ext__swarm__status -o json; compozy extension disable and enable
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: ET-session-composer-skill-chip, ET-session-mention-queued-input, ET-web-extensions-manage
---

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
5. Start another swarm. Stop its lead with normal session controls. Verify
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
   the header and Overview counts with `status.counts.needs_operator`, and
   answer the member in Overview. Verify the count clears. Resize the panel
   from 720 to 360 px. Use the keyboard to reach all five tabs, including
   **Progress**. Check that the selected tab scrolls into view, focus stays
   visible and the panel body fits without horizontal scrolling.
   Repeat in a right-to-left layout. Open the panel at 320 px with **Progress**
   selected, then widen it to 720 px and narrow it again. Check that **Progress**
   stays visible. Use the keyboard to return to **Overview**. Only edges with
   hidden tabs should fade. With reduced motion enabled, the tab strip should
   move immediately.
   In steps 9 to 12, switch between light and dark themes while a member
   works. At both widths, check that you can read the member's state,
   wait links, unread divider, cited numbers and active turn count. Check
   that the selected tab and keyboard focus remain distinct in each theme.
9. In this fresh swarm, use an objective that fits at 720 px but wraps beyond
   two lines at 360 px. Repeat the dependency in step 3 and let a third
   member's turn fail. In **Overview**, check that **Show full text** appears
   only when the objective is cut off. Expand the text and check that all
   tabs remain reachable. Distinguish the waiting member from the failed
   turn that needs operator attention.
   Select the failed member and check that the inspector opens over the
   panel. Verify that the current session and tab count stay unchanged.
   Close the inspector and check focus returns to the original control.
   Have a member ask a question. Select its name above the question and
   confirm the inspector shows that member. Return to the question. Use a
   reduced frame that keeps the question but omits the member's roster row.
   Check that the question remains answerable and its author no longer
   offers **Inspect**. Repeat with a different session under the same name.
   Have a third member also report waiting on `invoices`. Have `invoices`
   report waiting on `receipts`. In **Reported waits**, follow the path
   from the third member to `invoices`. Verify both incoming reports,
   the outgoing link to `receipts` and a cycle containing only `invoices`
   and `receipts`. Compare with `blocked_on`. The lead's automatic wake
   creates no dependency. Check the source time and message number after
   an unrelated note. Use the arrow keys to reach a neighbor, follow it
   and use **Back** to return. Activate the source number and confirm the
   exact report opens in **Messages**. Replace the third member's report,
   then have `receipts` finish. Verify the old target and cycle disappear
   on refresh. In a size-limited frame, confirm the plain list still names
   the correct targets when the extra evidence is omitted.
   Focus **Open** in the assignment summary and pin it with the keyboard.
   Move focus away and
   check that the share stays selected. Fold a contributing group. Verify
   the breakdown still counts that group's open assignments and the counts
   reflect new completions. Use the **Members** shortcut and confirm the
   full roster opens. Return to **Overview**, pin **Failed**, then select it
   again to clear the breakdown. Check the **Activity** shortcut too.
   Pause and resume from the header. Check the menu order and confirmation
   copy. Cancel **Stop swarm** and verify the running turn continues. Set and
   remove a token limit from **Limits**. Keep the swarm open through step 13.
10. Open Messages while members post. At 520 px wide with a short panel,
    scroll a long feed. Verify that the toolbar and composer stay accessible
    while messages scroll. Check the unread divider, dates and message
    numbers. Select `receipts`, choose **Blocked** and search for a phrase
    in that message. Check the count and matches against the numbered feed.
    Press Escape in search and verify that both filters remain selected and
    focus returns to Search. Switch to **Done**, then clear the filters.
    At 320 px in both text directions, scroll the filter rows to each end
    while members join and post. Check that the fades follow the hidden
    filters and disappear when the row fits.
    Have two replies cite the same post. Cite one of those replies from a
    later post. Choose **Trace** on the intermediate reply. Follow **Cites**
    and **Cited by** in both directions. Verify only loaded replies appear.
    Compare each number with the original feed. Use **Back** and Escape
    to retrace one step at a time. Close the trace and check that focus,
    scroll position, filters and unsent draft survive. Previewing a citation
    must not mark the feed read. Verify an unloaded reference in the trace
    requests its page only after **Jump to**. In the feed, click a citation
    number directly. Check that it jumps to and highlights the target
    without opening the trace. Load earlier messages to the start and check
    that **Load earlier** disappears when the earliest message arrives.
    Return to the newest message. Change filters and select a
    range in quick succession and verify the feed and navigation reflect the
    final selection without a reload. Navigate the position rail by pointer
    and keyboard, including the unread tick and a preview tooltip. Mark the
    feed read, reopen it, and verify the unread count only includes later
    messages. Pause, send a message to a group, and verify the composer explains that
    wakes are held. Resume and check delivery.
11. Add a member with a helper and retire a different member. In **Members**,
    verify the urgency sections and their shared filter legend.
    Expand a member's helpers. Select **Waiting**, switch to **Grid view**
    and check the same group is selected. Choose **All**. Use the arrow keys
    to preview members. Click a live member and check that the inspector
    opens immediately. Choose **Back** and check that the cell regains
    focus. Repeat with Enter and Escape. Open from the preview's **Inspect**
    button and verify focus returns to that button on close.
    For a live member, select **Tools**, expand a group
    and check each outcome in **Recent activity**. Choose **Errors** and
    use **Show context** on a failed call. Check that the original call
    regains focus alongside its neighboring messages. Compare the member
    and call with the full session using **Open full session**. Only this
    explicit action should navigate away. At both 360 and 720 px, reopen
    the inspector, press Escape and verify the original grid filter survives.
    With two panels open, inspect different members and switch one panel
    to an earlier swarm. Check that neither panel shows the other member's
    activity. Delete a test member's session while the inspector is open
    and the roster still contains its report. Verify the deletion notice,
    saved report and links to the original Swarm posts remain. Check that
    the session state, runtime, actions, composer, **Recent activity** and
    **Open full session** disappear, even after a late response. Repeat
    with a refused read or a response for another workspace, profile or
    session. Expect **Member details unavailable.** with no report or
    session details. Switch profiles during the read and verify the old
    transcript stays hidden when the response arrives.
    For a live member, open the brief, check the worktree
    and usage details, and send a message to the member.
    Cancel **Stop turn** first and verify the same turn keeps running.
    Confirm **Stop turn** and verify the member stands by and remains in the
    roster. Change its runtime and verify the next turn uses the selection
    and that Messages records the change. Retire the member while its
    inspector is open. Verify that **Recent activity**, **Open full session**
    and the targeted composer disappear, including after any in-flight
    response arrives. Reopen the member from **Previous members** and
    confirm the saved brief and Swarm posts remain available.

12. In an open swarm, have one member complete two turns between reconciliation
    checks and mention another member in each turn. Have the recipient reply
    with a mention in the opposite direction. In **Activity**, check **Lanes**
    at 360 and 720 px. Verify that the lead is first and both turns appear.
    Use Tab and Shift+Tab to traverse the lanes in both directions. Count
    exactly one stop among all turn bars and message diamonds. Member
    shortcuts remain separate. Start on the earliest visible event.
    Press End and Home to reach the last and first visible events. Use the
    left and right arrow keys to move in time order across lanes, including
    events with identical timestamps. Press Enter on a bar to pin it, then
    hover another event. Verify the pinned member, status and duration stay
    visible. Move the pin with an arrow key and check that the replay
    cursor stays put. Use **Previous event** and **Next event** to reach a
    diamond. Check its number against the feed. Pin a turn, inspect its
    member and return. Verify the replay cursor, pin and original keyboard
    focus survive.
    Choose **Jump here** and verify the replay cursor
    moves to that event. Press Escape in the chart to clear the pin.
    Use the keyboard to move the cursor across two overlapping turns. Count
    the turns at the cursor on the lanes shown and compare the peak with
    the largest overlap on those lanes up to that point in the visible
    window. Adjacent turns that share an end and start time count once.
    Return to **Live** and select the pair in **Top links** under **Graph**.
    Verify the sheet shows the two original message numbers and excludes
    the reply. Inspect a participant and return to the same link and
    message sheet. Switch to **Table** and verify the same selection and sheet,
    with two mentions in that direction and one in reverse. Close the sheet.
    Scrub between the mentions and pause. Check the replay time in both
    views and verify the link count drops to one with only the first message
    in the sheet. Return to **Live**.
    Retire a member that exchanged mentions. Scrub to before retirement and
    verify its lane and edges return. Scrub past retirement and check that it
    leaves the active lanes and graph.
13. Post two different-sized captures in one series and a single capture in a
    second series. In **Progress**, verify oldest-to-newest order and the
    newest preview. Use **Previous capture** and **Next capture** to check
    the caption, author and message number against the selected image.
    Compare the two images with the pointer and arrow keys, check the size
    notice, then swap **Before** and **After**. Add another capture during
    comparison and verify the pair stays on the same images while both
    remain in the window.
    Verify the single capture has no Compare control. Open **Full size**,
    step to the earlier image, and follow its message number into **Messages**.
    With history spanning several windows, open **Overview** and switch to
    **Activity** and **Progress**. Use **Earlier** and **Later** in both tabs
    and verify that adjacent windows remain accessible. In **Lanes**, pin
    a turn and press Tab to leave the events. After a refresh that keeps
    the turn visible, use Shift+Tab to return to it. Switch to a window
    without that turn and verify Tab now reaches the first visible event.
    In an older Activity window, choose **End** on the replay controls.
    Confirm the cursor stays at the end of that window and **History**
    remains visible. Pause replay
    before the second mention and compare the graph and table with the
    messages through that point. Return to the latest window and **Live**.
    On a partial graph page, check the link range and verify **Top links**
    ranks only that page. In **Progress**, page past an image being compared
    or viewed full size. Verify the comparison or viewer closes when the
    image leaves the window and the preview selects the newest remaining
    image if the selection is gone.
    Finish with a summary. Verify the feed stays readable and the composer
    disappears. Start a new swarm in the same lead session. Give the lead
    a distinctive second-swarm update and confirm it appears in its current
    activity. Use the keyboard to open the title menu and select the
    finished swarm. Verify focus returns to the new title button. If the
    updated panel has no title menu, expect focus on the selected tab.
    Switch back, then select the finished swarm again with a delayed
    response. Move focus to the session composer before the panel updates
    and check that it keeps focus. Confirm the summary, assignments and
    captures remain readable. Inspect the original lead.
    Check that the saved posts belong to the first swarm and the new update,
    **Recent activity**, **Open full session** and composer are absent.
    Verify that this inspection requests no live transcript, even with a
    cached response for the same session, workspace and profile.
14. With a child-create fixture, write a staged change in a new checkout and
    fail session acceptance. Verify the checkout and change remain and the
    host reports the path. After clearing the change, verify that the owner
    can remove the abandoned checkout by ID and a different extension cannot.
15. Open two panels for the same swarm and change a member's state. Verify
    both update and that each keeps its own selection. With enough data to
    exceed the panel budget, verify the panel and CLI read return a smaller
    tree with a size notice. Open a reduced tab and verify it receives
    priority for the available space. With **Overview** selected and a
    size notice in place of the **Members** list, activate a failed
    member's session link. Verify the panel switches to **Members** and
    gives the roster priority. Check that no session opens and no
    transcript loads. Once the roster appears,
    select the member again to inspect it. Repeat with the inspector
    already open when the roster exceeds the limit. Verify the member's
    details disappear and **View members** returns to the roster in the
    same panel. If a complete roster drops the selected member, verify
    the inspector hides the details and offers no **View members** action.
    Drop a patch response and verify the next successful update sends
    a full tree. Disconnect one panel with a member inspector open.
    Reconnect and check that the new view sends one `focus` event for
    the same member and session. Verify the member's
    recent posts return without reopening the inspector. Ordinary updates
    must not resend the event. Repeat with a missing or replaced member and
    check that no focus event or cached details appear for that selection.
    In a panel without an open inspector, activate a session link during
    reconnection. Verify navigation stays in the panel and the member can
    be inspected once the roster returns.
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
    or an external hop-8 input), verify the lead receives one actionable notice
    instead of repeated per-minute notices while the refusal persists.
28. Open a session-owned terminal from a member, record its process and
    retire the member after landing its work. Verify the process stops
    before the checkout is removed and the merged Swarm branch disappears.
    Repeat with an unmerged checkout and verify the checkout and branch stay.

S26 owns the integrated walk and evidence. E2E-002 in
`web/e2e/__tests__/session-panels.spec.ts` covers automatic opening,
question counts and answers, Pause, Resume, operator messages, Stop turn
and Retire. Check themes, keyboard navigation and recovery in the live walk.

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

## Upgrade a Swarm store with existing turns

1. In an isolated workspace, use schema 16 to record a failed turn, a feed message and a pending notice.
2. Post a capture. Stop the lab daemon. Copy the workspace and profile store with the daemon backup.
3. Verify the copy contains `swarm.db`, all existing SQLite sidecars and the capture in `assets/`.
4. Open that workspace and profile with the current extension. Verify the feed, capture, read position and pending notice survive.
5. Verify the earlier failure has no inferred `rate_limit`. Trigger a new provider limit and verify its retry delay.
6. Post another message. Stop the lab daemon and copy the upgraded store separately.
7. Open the upgraded copy with a schema 16 binary. Expect a schema version error.
8. Reopen the copy with a compatible binary. Verify the latest message, capture and notice state remain intact.
9. Inspect the pre-upgrade copy in isolation. Verify the capture opens and the later message is absent.

## Share unchanged files with member working copies

QA impact 2026-12-21 (`swarm-cow-checkouts`, QA-001): steps 1 to 7 passed on 2026-12-21. Step 8 is **not walked**.
The front matter stays `untested`, because step 8 and the other sections of this file have no new result.

Use macOS with APFS, an isolated lab and a Git repository with at least 25,000 tracked files. Keep the
repository and the worktrees root on the same volume. Do not use `du` to measure sharing, because it
does not detect shared blocks.

1. Leave `worktrees.clone_child_checkouts` unset. In the lead's checkout, edit one tracked file and create one
   untracked file. Do not commit them.
2. Record the volume's free space. Start a swarm and add four `own` members. Let one member add an `own` helper.
   Record each add time and the free space after the last add.
3. Expect one `worktree child checkout ready` event per checkout with `method=clone`. Expect a much smaller drop in
   free space than five full checkouts. Expect no `.compozy-clone-probe-*` directory next to the checkouts.
4. In each checkout, expect an empty `git status --porcelain` and the committed content of the edited file.
   Expect the untracked file to be absent. Verify that `uncommitted_in_caller` reports the lead's changes.
   Verify that the lead's edit and untracked file are unchanged.
5. Edit and commit one file in one member. Verify that the file does not change in the lead or in another member.
   Merge the branch into the lead's checkout and retire the member. Expect the working copy to be removed.
6. Set the key to `false` in the workspace. Repeat steps 2 to 4 with a new swarm. Expect `method=git` and
   `reason=disabled`, the same content, and a drop in free space close to five full checkouts.
   Record the times next to the first set, with the machine load. Unset the key.
7. Follow the interrupted add in `RT-worktree-reconcile-branch-safety`. Then add the member with a new name and a new
   `request_id`. Expect a complete checkout.
8. Finish the swarm. Move the lead session to a second computer, start a swarm there and add an `own` member.
   Expect a complete checkout and one event in that computer's log. The method depends on that computer.
9. In a second repository, commit the index paths `A/one` and `a/two` with `git update-index --cacheinfo`. Add one
   `own` member. On a volume that ignores case, expect `method=git` and `reason=path_collision`.
   Expect the same names, bytes and status as a plain `git worktree add` of that commit.

### Result 2026-12-21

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
