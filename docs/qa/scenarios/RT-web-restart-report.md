---
id: RT-web-restart-report
area: RT
title: See what a restart did and continue the work that needs a person
persona: Dora
journey: J-operate-desktop-shell
expected: Settings → General shows the last restart below Updates. Work that needs a person comes first, also from earlier restarts, with its reason and one action. Continue all sends each profile its own request and keeps a failed item open. A restart notice opens this list at its restart.
entry_points: Settings → General → Last restart; restart notice in the bell; its toast and system notification
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-daemon-restart-continuation; RT-web-restart-when-idle; RT-web-attention-bell-jump
---

Test ids: `restart-report-section.test.tsx` owns the list, its actions and the focus of a notice.
`use-menubar-attention-selection.test.tsx` and `use-attention-notifier.test.ts` own the destination of
the notice. `use-os-attention.test.tsx` owns its text. IT-050 and IT-051 own the daemon.

Walk, in an isolated home with two profiles:

1. Open **Settings → General** in a new home. Expect the sentence that CompozyOS has not restarted yet.
   Run `compozy daemon restarts -o json`. Expect an empty `restarts` array.
2. Start one turn in each profile, a marked server, a build and a question. Make both turns fail to
   start after the restart, then restart. Expect one notice for each profile, with the counts.
   Run the same command. Expect one restart in the array.
   With a user hook for `daemon.restart_settled` in both profiles, expect one event with their combined counts.
   Check that the event has no session names, commands, paths or output.
3. Select the notice in the bell. Expect Settings, General with the focus on **Last restart**. Repeat
   from the toast and from the system notification.
4. Compare the list with `compozy daemon restarts` for the same scope. The open turns are first, with a
   reason in words. Expect no ID and no reason code.
5. Show one profile. Expect a sentence that counts the items of the other profile, without their names.
6. Show all profiles. Repair one provider and select **Continue all**. Expect one turn with **Running**
   and the other one still open with its reason. The button then counts only what can continue.
7. Open the page in two windows. Continue a turn in the first one. In the second one, continue the same
   turn. Expect the current state and no error.
8. Restart again before you continue the last turn. Expect it in the new list, with its date.
9. Open a restart in **Earlier restarts** with the keyboard. Expect only its own items. Expect the page
   to fill the window, without an empty strip below it.
10. Select **Run again** on the build. Expect **Running**, then the command in its terminal.
    Do the same for a command that ended in a terminal of User scope, without a project.
11. Mark a server to start again after a restart. Put a different process on its port during the restart.
    Expect the server in the open list, with the port as the reason and **Run again**. **Continue all**
    does not count it. Without other open work, expect no notice. Stop the other process and select
    **Run again**. Expect **Running**, and no row in the open list after you load the page again.
12. Kill the supervised lab daemon twice. After each kill, wait for the daemon to start.
    Start an eligible turn. Kill the daemon while the turn runs, within five minutes of the first kill.
    Select **Automatic continuation paused**. Expect the same list.
    Run `compozy doctor --only daemon -o json`. Expect one `daemon_restart_paused` warning.
    Check the instructions to continue a turn in English and Brazilian Portuguese with `-o human`.
    After a planned restart, expect no pause warning and no duplicate event for the previous restart.
13. Change a setting without saving, then select a restart notice. Expect the change to stay.
14. Repeat steps 3, 6 and 11 with the keyboard only, at 390 px, in Brazilian Portuguese, and in the light
    and dark themes.
15. Leave an open turn in two profiles, with one restart. Open **Settings → General** in the first
    profile, then select all profiles. Continue the turn of the second profile, open an earlier restart
    and return to the first profile at once. Expect only the work of the first profile, and each earlier
    restart closed.
