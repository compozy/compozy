---
id: TA-web-automations-upgrade
area: TA
title: An upgrade preserves saved Jobs and Triggers windows and palette pins
persona: Bruno
journey: J-administer-window-manager
expected: Saved windows keep their positions and reopen in Automations. The palette combines the old pins. New requests must use the current routes and app ID.
entry_points: Saved desktop, command palette, /automations, compozy window open
qa_status: pending
bug_ids: Q1-F2 fixed; Q1-F1 fixed (round 3); Q1-F7 pre-existing on main, out of scope
fix_status: fixed
retest_status: pending
fix_commits: f31174acc; 1d03efe86; b0339e65e
evidence: .compozy/tasks/automations/screens/; .compozy/tasks/automations/reports/q1-qa-walk.md (Round 3)
last_report: .compozy/tasks/automations/reports/q1-qa-walk.md
overlaps: TA-web-automations-listing; ET-palette-domain-views
---

1. Use a test home from v0.3.x with saved Jobs and Triggers windows and both palette pins.
2. Upgrade the home. Verify that both windows keep their positions and open in Automations.
3. Check the job detail path `/automations/jobs/<id>` and the event filter `/automations?start=event&q=session.stopped`.
4. Check that `compozy layout get -o json` lists the app ID `automations` for both windows.
5. Check that the palette has one Open Automations pin and retains the combined usage.
6. Select the event tab. Restart the daemon. Verify the selection and both window IDs.
7. Open `/automations/jobs/<id>` directly. Verify that Back returns to the previous page.
8. Open `/automations?start=event&q=session.stopped&view=unknown`. Verify that only the invalid view disappears.
9. Confirm that new commands with app ID `jobs` or `triggers` fail. Use `automations` instead.
10. Reopen a saved Jobs or Triggers window. Check its previous route with Back, Undo and Redo.
11. Load saved shortcuts for both commands. Confirm that each shortcut opens Automations.
12. If both commands had global shortcuts, verify one globally and the other inside the app.
13. Assign the Triggers global shortcut to a different local command. Restart the daemon.
14. Check that Triggers keeps the global slot for Automations. Confirm that the Jobs shortcut works inside the app.
15. Repeat with an explicit global Automations shortcut. Verify that it and the local command keep their bindings.
16. Assign both old global shortcuts to other local commands. Remove the explicit global Automations shortcut.
17. Restart the daemon. Confirm that Jobs keeps the global slot and the warning identifies the inactive Triggers shortcut.
18. Set the local Automations binding to `[""]`. Keep the old Jobs shortcut. Verify that Automations stays unbound locally.
19. Repeat with `[]` and `""`. Change the history limit. Verify that the settings file retains both old global shortcuts.
20. Restore an open and a closed Automations window with old navigation paths. Check both app IDs after Undo and Redo.
21. Import saved Jobs and Triggers tabs into an empty desktop. Set the Jobs tab as active in the document.
22. Verify that both tab IDs and the active tab survive import. Repeat with an existing active tab.

The daemon migrates saved routes during an upgrade or layout import. Its migration fixtures cover old filters and nested paths.

All-projects A4 backend coverage (2026-10-21): Upgrade a database with live project and global sources plus deleted sources. Verify runs retain their IDs and status; source-backed history has `derived` attribution and deleted-source history stays `unknown` even if an execution target survives. New scheduled, webhook, and manually dispatched runs use `recorded`; deleting or retargeting the source does not change them.
Targeted evidence: `docs/qa/reports/2026-10-21-all-projects-user-scope.md`. The integrated Web walk remains owned by the orchestration QA slice.

QA impact 2026-12-09 (v0.8.5 loop-substrate / Tasks removal): Upgrading a home containing saved `job.task` definitions (in `config.toml` or SQLite) keeps them loaded in a `retired_target` disabled state without rewriting config files, records no new runs on schedule ticks, and keeps their historical runs readable. Saved `tasks` or `scheduler` windows fall back to `session` at load without rewriting layout files. See `RT-upgrade-loop-substrate-retirement`.
