---
id: ET-session-labels
area: ET
title: Classify a thread across the CLI and two windows
persona: Lea
journey: J-15
expected: A label applied to one displayed root follows its eligible thread across live updates, reconnect and restart.
entry_points: Settings → Labels, session list, session board, compozy session label, compozy session labels, compozy session list
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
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
