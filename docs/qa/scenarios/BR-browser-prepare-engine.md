---
id: BR-browser-prepare-engine
area: BR
title: Prepare Chromium and enforce workspace limits
persona: Dora
journey: J-integrated-browser
expected: The operator sees one installation and the workspace respects the daemon limit.
entry_points: compozy browser status; Settings → Browser
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: reports/2026-12-19-integrated-browser.md
overlaps:
---

Integrated Browser · S1 · US-003 · IT-003 · UT-048

1. Start with a disposable host that has no browser engine or custom executable.
2. Request two headless tabs concurrently. Check `compozy browser status` for one installation and progress.
3. On a Linux fixture with missing libraries, confirm `browser_host_setup_required` identifies `compozy browser setup`.
4. Set the daemon limit below the workspace limit. Open tabs until `browser_tab_limit_reached` appears.
5. Try to override `browser.sandbox` from the profile and workspace. Confirm both reject the change.
6. Close one tab. Confirm another tab can open without a new installation.
7. Enter an address during installation. Verify the byte count and one automatic open after installation.
8. Copy the Linux setup command. Compare it with the daemon response.
9. Retry a failed installation. Verify that the tab limit alert gives the count and a close action.
10. Open a headless tab in each of two browser profiles. Close the tab of the first profile.
    Suspend its Chromium with `kill -STOP` before the idle timeout. At the timeout, open another tab in the second profile.
    Verify that this tab opens at once. Open a tab in the first profile. Verify that it opens after the old process ends.
11. End the daemon with `kill -9` during an engine download. Start it again within one hour.
    Verify that the `.install-*` folder of the engine cache is still there.
    Set its modification time to three hours ago and restart the daemon. Verify that the folder is gone.
12. Open an Incognito tab in headless mode. End the daemon and its Chromium with `kill -9`. Start the daemon again.
    Verify that the temporary folder has no `compozy-chromium-<process ID>-*` folder of the earlier daemon.

2026-12-19 · Local scope. Two concurrent tabs used Chromium on macOS. The runtime suite checked limits. No missing-library Linux host or sandbox override walk.
