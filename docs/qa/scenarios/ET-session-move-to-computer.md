---
id: ET-session-move-to-computer
area: ET
title: Continue a session on another computer and back
persona: Iris
journey: J-operate-remote-computers
expected: "A live top-level user session moves from a laptop to a linked devbox from the session menu (Move ▸ Continue on another computer… → devbox → Move to devbox), the command palette, the CLI (`compozy session move-to-computer <session> --to devbox`), HTTP/UDS (`POST /api/session-moves`), or the operator tool `compozy__session_computer_move_start`. On the devbox a new top-level session with lineage `move` runs on the same branch with the same unpushed commits and byte-identical staged, unstaged, and new non-ignored files; its first turn starts with the arrival notice and the divider `Session moved · {laptop} → devbox`. The laptop copy is archived and read-only with the banner `This session moved to devbox.`, `Open on devbox`, and `Fork`, refuses writes with 409 `session_moved`, and its worktree is removed when identical or kept with a reason and `Remove worktree`. Processes stop only after confirmation and never restart. A cancel or failure before the commit leaves the session writable on the laptop; after the commit, the move completes on the devbox and cancel returns `move_committed`. An agent can only propose a move (`compozy__session_computer_move_propose`); start, confirm, cancel, dismiss, and release return `move_operator_only` to an agent."
entry_points: web session menu Move ▸ Continue on another computer, command palette, move dialog, status line, moved banner, agent move card, Remove worktree dialog; compozy session move-to-computer (status, list, confirm, dismiss, cancel); compozy session release-checkout; HTTP/UDS /api/session-moves* and /api/sessions/{id}/release-checkout*; native compozy__session_computer_move_*
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-computers-operator; ET-session-move-to-profile; ET-web-session-fork-from-here; RT-sessions-by-computer-states
---

Preconditions:

- **Cloud release:** the Compozy Cloud deployment must publish `signing_jwk` and `signing_kid` for
  every linked computer in the account computer list. Without them, every preflight refuses with
  `move_source_key_unavailable`. Record the deployed `cloud-v*` tag in the report before you start.
  The multi-daemon integration suite (IT-001–IT-016) reads these fields from the real Cloud
  handler. The web E2E (E2E-001–E2E-006) uses a Cloud stub. Neither result claims this walk.
- Two real computers on one Compozy Pro account. Use a signed-in laptop as the controller.
  Start with the laptop unlinked and add a linked Linux devbox over SSH. Both run the release under test and report
  `session_move/1` and, for extra-directory token moves, `session_move/2` in `GET /api/status/identity` `capabilities`.
  The devbox has **Run agents here**
  on and the provider signed in. A target that reports only `session_move/1` refuses a move whose policy contains
  `add-dir:` tokens with `move_unsupported_version` and an update prompt, while ordinary root-only moves still work.
- A git project with an `https` or `ssh` `origin` registered on both computers, and a second
  project registered only on the laptop. An agent that can run a long command (acpmock or a real
  provider).

Walk:

1. On the laptop, start a session in a managed worktree on a new branch. Make two commits that are
   not pushed, stage one file, change three files without staging, add one new file, add a `.env`
   and a `node_modules/` folder (both ignored), and start a dev server through the agent.
2. Select **Move ▸ Continue on another computer…** from the session menu.
   In a fixture, make the link request fail. Select **Link this computer**.
   Verify that the dialog displays the error and offers **Open Computers**.
   Check that **Open Computers** opens Settings → Computers.
   Restore Cloud access. Reopen the move and select **Link this computer**.
   Confirm the dialog states that linking turns on remote access before you select **Link this computer**.
   Return one 503 for the preflight after the link completes.
   Confirm the dialog shows the preflight error. Select **Try again**.
   Confirm the app repeats preflight for the same session and shows the destination picker.
   The dialog lists devbox with its status
   and project path, **Profile on devbox**, **What moves**, **Stops before copy** with the dev
   server, and the ignored-files warning that counts `.env` but not `node_modules`. An offline
   computer in the list cannot be selected. Open the command palette on the focused session: the
   same action is there.
3. **Move to devbox**. The steps appear with progress (copying x of y MB, preparing, running setup,
   starting). The window switches to the devbox session. Check: same branch and commits, `git diff
   --cached` and `git diff` match the laptop byte for byte, the new file exists, `.env` does not,
   the project setup ran once, the divider reads `Session moved · {laptop} → devbox`, and the agent
   starts a turn with the arrival notice. The dev server on the laptop has exited and did not start
   on devbox.
4. Open the laptop copy (archived shelf, `Moved to devbox` mark). It shows the banner `This session
   moved to devbox.` with **Open on devbox** and **Fork** and no composer. `compozy session prompt`
   on it returns 409 `session_moved`. `compozy session status <id> -o json` shows `computer_move`
   with `role: source`, `phase: moved`, and `worktree.disposition`.
5. Running turn: start a long turn and confirm a move. The status line reads `Moves to devbox after
   this turn`. Send a message before the turn ends: the move is cancelled
   (`move_cancelled_by_input`) and the message runs on the laptop. Repeat without the message: the
   move runs after the turn.
6. Writers changed: confirm a move during a turn in which the agent starts a second process. Keep
   the dialog open as the turn ends. The dialog switches from progress to review and marks the
   new process as New. The status line reads `Move to devbox needs your review`, and nothing has
   stopped. **Stop and move** completes the move. Repeat and do not answer: after
   `session.move.phase_timeout` the transcript shows `Move to devbox cancelled: the running processes
   changed.`
7. Kept worktree and return: during a move, write a file in the laptop worktree after the copy and
   before the move completes. The banner shows `Worktree kept on {laptop}` with **Remove worktree**; the dialog lists
   the file and the ignored items. Change the worktree again while the dialog is open: confirm
   returns `The worktree changed. Review it again.` Then, from the devbox session, move it back to
   **This computer**: the dialog offers **Release and move** with the file list. After the move, the
   kept worktree is deleted and the session runs on the laptop.
8. Add project: move a session of the laptop-only project to devbox. The row shows `No project yet`
   and the clone URL; the button reads **Add project and move**. The devbox clones into
   `session.move.clone_root` and the move completes.
9. Fork: on a moved laptop copy, **Fork** shows the divergence warning and the code-source line
   (`Code: changes as of the move`). The fork runs on the laptop with the earlier conversation.
10. Failure before commit: start a move and stop the devbox daemon during the copy. The transcript
    shows `Move to devbox failed: {reason}` with the stopped processes, and the laptop session
    accepts a prompt. Failure after commit: quit the laptop app after `committed` is reported. From
    the devbox, `compozy session move-to-computer list --open` shows the move with `controller:
    none`. Start the laptop app again: the recovery worker finishes the move, and the devbox session
    activates once.
11. CLI parity: `compozy session move-to-computer <id> --to devbox --json` prints the preflight
    facts, asks once, and exits 0 with the move record. A refused preflight exits 2; a cancel exits
    3. `status`, `list --open`, `cancel` (`move_committed` after the commit), `confirm`, `dismiss`,
    and `compozy session release-checkout <id> --preview` give the same data as the web.
12. Agent proposal: ask the agent to "move this to the devbox and run the e2e suite". It calls
    `compozy__session_computer_move_propose`; the card `{agent} suggests moving to devbox` appears and
    the turn ends. **Move to devbox** runs the move with the agent's continuation prompt as the first
    prompt. A second card dismissed with **Dismiss** leaves a `Dismissed` receipt. The agent's own
    attempts at `_start`, `_confirm`, `_cancel`, and `_release_checkout` return `move_operator_only`.
    Repeat with a cached link refusal. Return a 503 during a background preflight.
    Confirm the proposal shows the error and **Try again**.
    Select **Try again**. Confirm the proposal becomes actionable after preflight succeeds.
13. Hosted route: open the laptop's session list from a phone browser on the hosted route. The move
    status line and moved banner show, and no start, confirm, cancel, or release action is offered.
14. Profile isolation: move to devbox with **Profile on devbox** set to a non-default profile. The
    arrived session belongs to that profile, the devbox's other profiles show no new session, and the
    laptop copy stays in its own profile.
    Repeat with another destination available. Start a child session after opening the dialog,
    then select a different profile on devbox. Confirm the child controls appear. Stop the child
    and retry. The selected profile should remain selected until you confirm the move.
    If only that profile is unavailable, confirm the other computer remains selectable.
15. Inherited conversation: fork or continue a laptop session with an attachment, add a message in
    the child, and move the child. On devbox, expand **Earlier conversation**. The inherited turns
    appear before the child's message, the attachment opens offline, and messages added to the
    parent after the fork or continue stay on the laptop.
16. Replace the agent on devbox and move the replacement to another computer. The original
    attachment still opens from **Earlier conversation** on the new computer while devbox is offline.
17. On a signed-out fixture, delay the initial link response and select **Not now**.
    Release the response. Confirm the move dialog stays closed and Cloud rejects the returned code.
18. Extra directories (`compozy workspace edit --add-dir`): register an extra directory for the
    project on the laptop and make sure the session's permission policy includes it, then move to
    devbox. Verify both the warning and the directories the moved agent can actually access.
    - Matched: register a directory with the same base name under a different path on devbox. The
      target row shows no warning, the stored move policy resolves the grant to the devbox path,
      and the moved agent can read and write that directory from a terminal or file tool.
    - Missing: do not register a matching base name on devbox. The row shows a non-blocking warning
      naming the directory; the move stays eligible and completes, and the moved agent's launch
      roots contain only the project root, so the unmatched directory is not accessible (a request
      outside the roots is blocked or asks for approval per the session mode).
    - Ambiguous: register two different directories with the same base name on devbox. The row
      warns that the name is ambiguous; neither candidate is added to the stored policy or the
      launch roots, and the agent cannot access either.
    - Stale: remove the extra directory on the laptop after the session lineage already recorded
      its absolute path, then move. The stale grant is carried and resolved like any other; it
      does not refuse the move and is reported unavailable when devbox has no matching name.
    - Add project: for a laptop-only project that has extra directories, choose **Add project and
      move**. The missing-project row lists each unavailable extra directory as a warning before
      submit; after the clone registers only the repository root, the move completes with just that
      root in the launch roots.

19. Start from a depth-one clone with a local commit, a staged file with further unstaged edits,
    an untracked file and an ignored file. With the boundary commit available on devbox, move
    the session. Compare HEAD, the index and working files and confirm the ignored file stayed
    behind. The source remains shallow. Repeat with an offline origin and a target missing the
    base commit. Only that target is unavailable. Restore Git access and select **Try again**.
    Verify the picker refreshes without starting a move or stopping a process. When every
    destination is unavailable, verify each reason is visible before opening the picker.
    Repeat with only an intermediate commit shared. Advance the source remote-tracking
    branch after preflight and verify the negotiated commit still permits the move. Then switch
    to a branch with a different, missing shallow base during a pending turn. Confirm the
    source and its processes stay running and the transfer reports missing Git history.
20. In a managed worktree, leave a side chat open with a stopped provider and a delegated
    subagent idle after delivering its result. Open the dialog. Verify both names and that
    opening the dialog changes neither child. Close the side chat, confirm, then stop the
    subagent and confirm. The picker returns without a move starting. Repeat with a spawned
    child and a grandchild whose stop failed verification. Send input during the preview and
    verify it reaches the child. Interrupt a child list request and select **Try again**.
     Confirm **Stop session** and **Remove orphaned session** individually; the latter must issue
     a DELETE for the orphaned row rather than retry a stop that cannot change it. Leave a terminal
     running from
    the stopped child and verify it appears in the process review. Cancel and confirm it
    stays running. Start again and confirm only reviewed processes stop. A separate session
    bound to the same checkout still blocks the move. Once that session releases the
    checkout, start a move. While exporting, try resuming and prompting a stopped child.
    Both actions must fail before the child starts. Cancel the move and verify that the
    child can resume. Stop it again and repeat the transfer. After moving, the stopped child's
    binding keeps the source worktree. Repeat from a remote source and check the local
    computer's side chats and subagents are unchanged.
21. Register the same project through a symlink and its real path. Verify that the root
    requires no extra-directory capability and never grants a different directory with the
    alias's name on the target. Retry a refusal after correcting the settings. Confirm that
    the destination and process list refresh before the move starts.
22. Queue a message during a running turn. Open the move dialog and select **Try again**
    while the queue is still blocked. Let the turn end. Confirm the message runs and the
    dialog shows the destination picker without another click. No move should start.
    Repeat with a queued message and close the dialog while blocked. Confirm the periodic
    preview requests stop. Once the queue drains, reopen and confirm the picker is available.
23. Set the display language to Português (Brasil). Open the move dialog with an active goal, then with a
    computer that lacks the agent of the session, and make one move fail before the commit. Each reason is
    in Portuguese in the dialog, in the computer list and in the failed step. A dirty nested repository also
    shows its path after `Detalhes:`. In English, each reason keeps the text of the daemon.
24. In the source checkout, stop a merge before its commit. Verify every surface refuses the move with
    `move_operation_in_progress` and tells to finish or abort it. Repeat with a cherry-pick, a revert
    and a rebase that stop at a conflict. Abort the operation and verify the move is available. Start
    a merge during a pending turn. Verify the move ends and the session keeps running on the source.
25. Move a session whose bundle is near `session.move.max_bundle_bytes` from a computer with a slow
    disk. Verify one Git command can run longer than 30 seconds. Then set `session.move.phase_timeout`
    to `1m` and repeat. Verify the failure names the Git command and the setting.
26. Sign the provider out on devbox, then move a session with a message and a pull request
    monitor. After the commit, the devbox session stops and shows the reason. The message waits
    in its queue with only the words you wrote and no **Edit** action. Restart the devbox daemon
    and wait more than two minutes. The queue still holds one copy. Resume while signed out:
    the reason shows again and the message stays. Sign in, or select another provider, and
    resume. The agent receives the message once, with the arrival notice and
    `Couldn't watch PR #N on devbox`. Before the resume, a second move is refused with
    `move_queued_input`.

In a narrow pane, expand unavailable destinations in the move dialog and in an agent suggestion. Read each reason without hovering. Inspect long project paths, the derived branch and each running command. Before releasing a checkout, compare two changed files with the same basename in different directories, then scroll to the last row with the keyboard and cancel. Repeat with ignored files. Tab should reach each overflowing list once and skip lists that fit. Check that assistive technology still announces each list and its items.

## Session labels

Give the source a Priority value. Create an identically named value on the destination.
After transfer, inspect the destination root with `session labels get`. It starts empty.
Verify that the archived source retains its label and that editing the destination never
changes the source. Repeat the read using a device without `sessions:operate` and verify denial.

## Destination and watch details

1. Select a profile on a computer with two profiles. Submit the move.
2. Confirm that the destination and profile selectors stay disabled during submission.
3. Move a session with two watched pull requests and a monitor.
4. Check each watch result and the canceled monitor name in the destination notice.
5. Disconnect the destination. Confirm that the source banner reports the offline state once.
