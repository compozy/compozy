---
id: ET-session-labels
area: ET
title: Classify a thread across the CLI and two windows
persona: Lea
journey: J-15
expected: A label applied to one displayed root follows its eligible thread across live updates, reconnect and restart.
entry_points: Settings → Labels, session list, session board, compozy session label, compozy session labels, compozy session list
qa_status: verified
bug_ids:
fix_status:
retest_status: passed
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-labels-s5-i6aoq-20261215-203508-204695-lab/qa-artifacts/qa/
last_report: /Users/pedronauck/dev/qa-labs/compozy-labels-s5-i6aoq-20261215-203508-204695-lab/qa-artifacts/qa/verification-report.md
overlaps: RT-session-catalog-server-scope; RT-sessions-by-computer-states; RT-session-archive-catalog; RT-session-later
---

Use an isolated runtime with an empty profile. Open the same project in two windows. Start
two top-level sessions. Set `SESSION_ID` to the first session's actual ID.

1. Run the first label journey in that project.

   ```sh
   compozy session label list -o json
   label=$(compozy session label create Release -o json | jq -r '.label.id')
   compozy session labels get "$SESSION_ID" -o json
   compozy session labels update "$SESSION_ID" --add "$label" -o json
   compozy session list --label "$label" --label-view threads --limit 1 -o json
   ```

2. Verify an initially empty catalog, one new definition, a changed root revision, one
   matching thread and no second page. Check both windows without reloading.
3. Spawn a child and search only its title. Check the root as context, one matching child,
   one thread and no child editor. A CLI update on the child exits 1 with
   `session_label_root_required`. The root's revision stays unchanged.
4. Rename Release in the second window. The selected filter follows its ID. Add a Single
   Priority group with High and Urgent. Set different priorities on the two roots and
   reorder them. Confirm the first result at limit one and the board totals. Move a card
   to No Priority and verify that Release, runtime status and folder stay intact.
5. Disconnect the second window. Edit in the first, restore connectivity and compare both
   windows with a fresh list. Restart the isolated daemon, reopen the project and repeat
   the reads. Capture the before/after revisions, owner IDs, order, counts and screenshots.

The [computer states scenario](RT-sessions-by-computer-states.md) covers differences
between peers. The [scope scenario](RT-session-catalog-server-scope.md) covers denial
and replay.

## Fold label groups in the session list

1. Group by Priority. Include Urgent and No Priority sections.
2. Choose **Collapse all**. Check that both sections hide their rows.
3. Open Urgent with one click. Check that No Priority stays closed.
4. Choose **Expand groups**. Check that both sections open and child lists stay closed.
5. Close Urgent. Choose **Expand all**. Check that both sections and their child lists open.
6. Repeat with one profile, multiple profiles, Together and cached offline rows.
7. Check that the second window and the Kanban column folds keep their previous state.
8. Close Sessions, change tabs and reopen it. Check the same group layout and filters.
9. Verify that reopening at the same catalog revision reuses the archived labels.

## Multiple groups in List and Kanban

1. Create a Multiple group named Needs me with Approve, Decide, Feedback and Test.
2. Create a Multiple group named Flags with Reference, Dogfood and Focus.
3. Give one root Approve, Decide and Focus. Leave another root without a Needs me label.
4. Group the List by Needs me. Select Attention first. Verify one copy in Approve and one in Decide.
5. Select the second copy. Check that the first stays clear. Check the same behavior in Kanban swimlanes and columns.
6. Compare both section counts with the CLI thread totals at limit one. Count the shared root once per label.
7. Use Move to lane to replace Decide with Feedback. Verify keyboard focus on Feedback. Drag the card back to Decide.
8. In Columns, drag Decide to No Needs me. Confirm that Approve and Focus remain.
9. Restore Decide. Drag Decide to Test, then Test to Approve. Confirm one Approve card and no Test card.
10. Drag Approve to No Needs me. Confirm the root appears there with Focus. Drag it back to Approve.

[Targeted verification on 2026-12-17](../reports/2026-12-17-multiple-session-labels.md) covers the CLI, List and both Kanban layouts.

## Picker stays next to a regrouped row

Group the session list by a Single label group. Right-click a root, select **Labels**
and pick a value from that group. The row moves to its new section. The picker stays
next to the row and keeps its selection. It never moves to the window corner (#2337).
Pick the original value again and check the same result.

## Last activity after a rename

Finish a turn in the first root, then in the second. Rename the first root. Read
`compozy session list --label-view threads --sort last_activity --limit 1 -o json`
and follow the cursor. The second root comes first even though its `updated_at` is
earlier. Search for the first root's child alone and verify the same
`label_last_activity_at` on its owner in `ancestors`. In row view the matching child
carries its own timestamp.

## Live verification log (2026-12-15)

All five steps passed on `a8dbd3eafe973965ee6b397795d5e3a9dc6eadc5`. The walk used the
compiled CLI, a daemon serving the production Web bundle, two Chromium windows with
independent network controls, and the ACP test driver. Both windows opened the same
project before the first label edit.

- The catalog started at `c0`. Assigning Release changed the first root from `r0` to
  `r1`. Both windows showed the edit without reloading. The CLI returned one thread
  at limit one with no next page.
- Searching for Independent audit showed one matching child under Release checklist.
  Its menu had no label editor. The CLI refused the child edit with exit 1 and
  `session_label_root_required`. The root stayed at `r1`.
- Renaming Release to Launch in the second window kept the filter selected in the
  first. Reordering Priority put Urgent ahead of High at limit one. Moving Release
  checklist to No Priority kept Launch, its Review folder, active state and Done status.
- The second window failed an uncached request while offline and kept showing Launch
  while the first renamed it to Shipped. Reconnecting updated the second window
  without reloading.
- After a same-home daemon restart, the CLI and both reopened windows agreed on catalog
  `c7`, root revisions `r3` and `r1`, the child's owner, the assignments and the order.
  Urgent, High and No Priority counted 1, 0 and 1 threads respectively, across three
  sessions. The normalized snapshots matched except for the process ID.

After rebuilding Web at `84fe008ad84e982bb0d613d304bc9b5a3e459bed`, both windows
reopened the same project. List, Kanban and fresh CLI reads still matched the saved
assignments, owner IDs, order, revisions and counts. See `after-84fe008ad.json`.

The evidence directory contains `verification-report.md`, `journey-log.jsonl`,
`before-restart.json`, `after-restart.json`, screenshots and the repeatable
`setup.sh` and `walk.cjs` scripts. The report records the isolated setup and the
commands for repeating the walk.

## Regrouped row check (2026-12-17)

Fixed by #2337. A dev Web bundle ran against a live daemon in headless Chromium. The
list was grouped by Type. A root moved from Fix to Build and back to Fix. On `main`
the picker jumped to `(8, 0)` after the first change. With the fix it stayed at
`(413, 296)`, next to the row's `…` button, for both changes.

## Recover from a catalog denial

1. Open List with two pages and group sessions by a label. Deny access to the catalog.
2. Check that the client clears protected rows and stops the canceled requests.
3. Restore access. Load another page from the old result, then disconnect.
4. Check that offline counts exclude rows from before the denial.
5. Reconnect and refresh the full list. Open another group while its first page loads.
6. Check that List, Together, and Kanban show loading until that request completes.
7. Fail that request once. Check that the group shows one Retry action without a stream warning.
8. At 320 pixels, check that the full action stays inside the sidebar in both themes.
9. Retry the request. A new denial must hide the rows again.
10. Repeat with **All profiles** and separate computers. A 503 after recovery must show one Retry action.
11. Return a 403 on retry. Verify that the affected profile shows the access note and no Retry action.
12. Let one source finish without matches. Keep another request open in Separate and Together.
13. Verify that the list shows loading until the last response. Only a complete empty result can show the empty message.
