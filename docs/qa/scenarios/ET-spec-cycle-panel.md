---
id: ET-spec-cycle-panel
area: ET
title: Follow a spec run in the Spec Cycle session panel
persona: Bruno
journey: J-deliver-through-agents
expected: A spec_conductor session that attaches its spec directory shows the read-only Spec Cycle panel. Each of the six tabs shows facts from real files, Git, session state and the forge. Only the three operator stops raise a badge. A missing forge or a malformed checkpoint gives a partial panel, not a failure. The headless read returns the same facts.
entry_points: ext__spec_cycle__attach, ext__spec_cycle__panel_read, compozy session panel list|read, compozy__session_panel_list, compozy__session_panel_read, web session head Spec Cycle toggle
qa_status: untested
bug_ids:
fix_status:
retest_status:
---

## Fixture

Use an isolated lab with the bundled `spec-cycle` extension enabled. Register a Git workspace and
write an untracked spec directory under `.compozy/tasks/` with `_spec.md` and a three-slice
`_slices.md`. Make S2 and S3 depend on S1. Start a `spec_conductor` session with the prompt
`Deliver <spec directory>`. Keep a second workspace for the scope checks.

For the forge steps, push the integration branch to a test repository and sign in `gh`. For the
no-forge step, run the daemon with `gh` absent from `PATH` or signed out.

## Walk

1. **Attach.** Before the conductor attaches, list panels for the conductor session. Verify the
   list has no `ext.spec-cycle.spec-cycle`. Let the conductor take ownership and call
   `ext__spec_cycle__attach` with the absolute spec directory. List again. Verify the panel shows
   as healthy, and that the web session head shows the **Spec Cycle** toggle with the
   `list-checks` icon. Call the tool again with the same directory and verify it succeeds. Call it
   with a relative path and with a path outside the workspace. Verify each call fails and the
   first attachment stays. Call it with a second spec directory in the workspace. Verify the call
   succeeds and the panel shows the second spec. Attach the first directory again.
2. **Child sessions.** Verify that each `code_implementer` and `reviewer` session calls the attach
   tool in its own session. Verify that a child session has no **Spec Cycle** toggle. Verify that
   an attach call from a `general` session fails with "A spec-cycle agent session is required".
3. **Overview.** Open the panel. Verify the header shows the `_spec.md` title, the phase word and
   `N of 3 parts done`. Verify the stage track, the path to finish and the usage meter. Verify the
   usage total is the sum of the token usage of the run sessions. Run one child on a provider that
   reports no token usage, and verify the meter reads `Partial`.
4. **Parts.** Verify one node per row of `_slices.md`, with edges from S1 to S2 and S3. Open the
   table view and verify it lists the same parts. Select a part and verify its technical details
   show its slice ID, worktree and source head from `_run.md`.
5. **Activity.** Verify one lane per session that `_run.md` names, plus the conductor. Verify the
   activity log entries match the session events. Verify the replay control stays live until you
   press Play.
6. **Integration.** After S1 lands, verify the branch graph shows one landed commit whose
   `Spec-Slice` trailer names S1. At 320 px, expand a commit with a multiline trailer. Check that every
   line and long identifier can be read and selected without hovering. Compare it with
   `git log --grep "Spec-Slice: <spec>/"` on the integration branch. Add an `Overlap:` line with
   the state `open` to `_run.md`. Verify the Integration conflict matrix shows the file and its
   line range. Verify the **Handled by conductor** card shows on Overview, with a **View
   integration** link and no button. Leave an unmerged file in the integration worktree and verify
   the Integration tab adds its own **Handled by conductor** card.
7. **Review.** When reviewers run, verify the reviewer rows and the findings by severity from each
   findings file. Write the same `Location:` range in two reviewer files and verify the panel
   marks the two findings as an agreement. Verify an open blocker gives a **Handled by
   conductor** card on Overview and Review.
8. **Delivery with a forge.** Add `- PR: <number>` to `_run.md`. Verify the transit bar, the
   **Open pull request** link and the check rows from `gh pr view`. Make a check fail. Verify the
   **Handled by conductor** card "A check failed" and no attention badge.
9. **Plan stop.** In a new run without `_slices.md`, let the conductor propose a plan and write
   `- Plan: proposed`. Verify a **Needs your input** card that lists the proposed parts and ends
   with "Reply in the chat to continue." Verify the toggle badge shows 1 with the needs-you mark,
   and that the panel does not open by itself. Accept the plan in chat and verify the card and
   the badge clear.
10. **Blocked stop.** Change one slice line to `blocked <reason>`. Verify the card names the part
    and the reason, has an **Open session** link and has a collapsed **Technical details**
    section. Verify the badge count. Remove the blocked state and verify the card and the badge
    clear.
11. **Merge stop.** With every part landed and the PR checks passed, let the conductor write
    `- Delivery: ready | head <integration head>`. Verify the **Ready for you to merge** card on
    Overview and Delivery, and the badge. Push one more commit to the integration branch. Verify
    the card clears because the head no longer matches.
12. **No forge.** Repeat step 8 without a usable `gh`. Verify the Delivery tab shows no checks and
    the rest of the panel stays live. Write `- Delivery: local-ready | head <integration head>`
    with no `PR:` line. Verify the merge card asks you to merge the local branch.
13. **Malformed checkpoint.** Save a copy of `_run.md`. Add a line with an unknown key, a slice
    line with a bad session ID and a `Repair:` line without a time. Verify the panel still opens
    and keeps the other facts. Remove the `Owner:` line and verify **Technical details** lists
    `Unavailable · Run ownership`. Write another session ID as owner and verify the panel lists
    `Run ownership changed` and drops the run facts. Delete `_slices.md` and verify the Parts tab
    shows its empty state. Restore the files.
14. **Read-only.** On every tab, verify the panel has no control that changes the run. Verify every
    control is a link to a session, a tab, a file or the pull request. Verify the panel tree has no
    `action`, `form`, `menu` or `composer` block.
15. **Headless read.** Read the panel with `compozy session panel read <conductor>
    ext.spec-cycle.spec-cycle -o json` and with `compozy__session_panel_read`. Verify six tabs and
    a text rendering that matches the web panel. Read with `--tab activity` and a small `limit`.
    Verify `more: true` and that `after` returns the next entries. Read a child session and verify
    the panel is not listed. Call `ext__spec_cycle__panel_read` for an implementer session and
    verify it fails with "An attached spec conductor session is required". Read the panel from the
    second workspace and verify it is not found.
16. **Live updates.** With the panel open, let a part land. Verify the panel updates without a
    reload. Hide the panel, change `_run.md` and show it again. Verify it shows the change.
    Restart the daemon and verify the panel opens again with the same attachment.

At narrow and wide widths, compare the overview, parts and activity tabs. Inspect long runtime and branch names, the last activity time and any blocked action reason. Check that keyboard focus stays visible at the edge of a horizontal filter strip.

Render the approval page from the bundled slice example. Confirm that each slice displays its assigned tests.
Remove one assignment and confirm that the tool identifies the affected slice and test IDs.

Disable GitHub access after a successful read. Confirm the panel keeps the last state with its timestamp in English and Portuguese.
Verify that the panel keeps cached checks and reviews. Confirm that it hides the merge badge and merge instructions.
Restore access. Confirm that a fresh result with passing checks restores the merge instructions and removes the warning.

Let the cached checks expire. Cancel a refresh while GitHub is still reading the pull request.
Verify that the panel keeps the check names and the last successful timestamp. It must withhold merge instructions.
Confirm that another open view can refresh immediately and restore the merge prompt after a successful read.

Stop the provider during a scheduled badge refresh. Confirm that its Git and GitHub CLI processes exit before shutdown completes.

## Result 2026-12-28

Steps 1 and 2 passed at head `a7c5ca9ef7` in an isolated lab. The provider was `claude`: the conductor used
`claude-sonnet-5-6`, and the three `code_implementer` sessions and the `reviewer` session used `claude-haiku-5-5`.
The list had no panel before the attach. The failed calls kept the first attachment. Each child session called the attach
tool and had no toggle. Steps 3 to 16 have no new result, and the front matter stays `untested`.

Steps 1 and 2 passed again at head `e31441b392` with the same models and a new spec. The conductor, three `code_implementer`
sessions and one `reviewer` session attached. The two failed calls gave the reason, and a `general` session got "A spec-cycle agent
session is required". In this run, most reads with `compozy session panel read` failed with "Rate limited", because the panel reads
each session of the run and the Host API permits a burst of 20 calls. The Web showed the panel in English and in Portuguese.
