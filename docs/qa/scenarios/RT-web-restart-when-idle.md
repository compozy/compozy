---
id: RT-web-restart-when-idle
area: RT
title: See what a restart does and let CompozyOS restart when idle
persona: Dora
journey: J-operate-desktop-shell
expected: Every restart or runtime update opens one dialog that lists what ends, continues, comes back and waits as before. Restart when idle shows the wait in the menubar with the sessions that cause it. CompozyOS restarts when the last one ends, asks after each interval, and never forces the restart.
entry_points: Settings → Restart CompozyOS; runtime restart notice; menubar Update; Settings → Computers → Update
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: RT-daemon-restart-continuation; APP-web-update-indicator; APP-desktop-settings-restart-in-place
---

Test ids: `restart-dialog.test.tsx` owns UT-046, the dialog states and the notices.
`desktop-menubar.test.tsx` owns the menubar control. E2E-004 in `settings.spec.ts` owns the browser
journey. `RT-daemon-restart-continuation` owns the schedule rules of the daemon.

Walk, in an isolated home:

1. Start a turn that stays active, a build in an unmarked terminal and a question. Change a setting
   that needs a restart, then select **Restart CompozyOS**. Expect the turn under **Continues**, the
   build under **Ends** and the question under **Waits as before**.
2. Start a second build while the dialog is open. Expect the **New** label on it and a notice that
   the list changed.
3. Select **Restart when idle**. Expect no notice above the windows. Focus moves to **Restarts when
   idle** in the menubar.
4. Open the control. Select the session and expect its window. Open the control again and select
   **Cancel**. The control disappears, and this window shows no cancel notice.
5. Schedule it again in two windows. Cancel in one window and expect a notice in the other one.
6. Set `daemon.restart.ask_after` to `"5m"`, restart and schedule again. After five minutes, expect
   the question with **Keep waiting**, **Restart now** and **Cancel the restart**. Answer it in two
   windows. The second answer shows the new state and no error.
7. End the turn. Expect **Restarting CompozyOS**, then the same page on the replacement daemon.
8. With no work, open the dialog again. Expect one sentence and only **Restart now**.
9. Repeat steps 1 and 3 with a runtime update from the menubar. Expect **Updates when idle** with the
   version.
10. In **Settings → Computers**, update a linked computer on an older version. Expect the explanation
    that it cannot show its work, and only **Update now**.
11. Repeat steps 1 to 4 with the keyboard only, at 390 px, in Brazilian Portuguese, and in the light
    and dark themes.
12. Schedule an update of the desktop app alone through `POST /api/daemon/scheduled-restarts`, while the
    runtime also has an update. Open the update dialog and select **Update when idle**. Expect the dialog
    to stay open with the reason, and the app update to keep its place in the menubar.
13. Set `session.restart.auto_continue` to `false` and repeat step 1. Expect the turn under **Ends**. Open
    the help of that group and expect the instruction to select **Continue** in the session.
