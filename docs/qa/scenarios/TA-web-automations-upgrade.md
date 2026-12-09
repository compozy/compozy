---
id: TA-web-automations-upgrade
area: TA
title: Upgrading from Jobs and Triggers keeps links, desktops and palette pins
persona: Bruno
journey: J-administer-window-manager
expected: "On a CompozyOS home upgraded from v0.3.x: old links redirect with history replace (Back does not bounce) — `/jobs?enabled=true&q=nightly` → `/automations?start=schedule&enabled=true&q=nightly`, `/jobs/<id>` → `/automations/jobs/<id>`, `/triggers?event=session.stopped` → `/automations?start=event&q=session.stopped`, `/triggers/<id>` → `/automations/triggers/<id>`, and the `create=loop` handoffs keep their Loop with the matching `start`. A saved desktop with Jobs and/or Triggers windows (tiled, tabbed in one deck, floating, and recently closed) reopens every one as an Automations window on the rewritten path in the same place; nothing is closed, and the next save stores `automations` only (snapshot v5). Pinned Open Jobs / Open Triggers become one pinned Open Automations with summed usage. During v0.4.0, `compozy window open --app jobs --pathname /jobs/<id>` succeeds on Automations and prints `warning: app \"jobs\" is deprecated and will be removed in v0.5.0; use \"automations\"`; palette routes for `app.open.jobs` and `palette.view.triggers` resolve to the automations ids with one WARN log per id per process."
entry_points: web `/jobs*` and `/triggers*` links; a saved desktop from v0.3.x; command palette pins; `compozy window open --app jobs|triggers`; `POST /api/cmd-palette/commands/app.open.jobs/invoke`
qa_status: pass
bug_ids: Q1-F2 fixed; Q1-F1 fixed (round 3); Q1-F7 pre-existing on main, out of scope
fix_status: fixed
retest_status: pass
fix_commits: f31174acc; 1d03efe86; b0339e65e
evidence: .compozy/tasks/automations/screens/; .compozy/tasks/automations/reports/q1-qa-walk.md (Round 3)
last_report: .compozy/tasks/automations/reports/q1-qa-walk.md
overlaps: TA-web-automations-listing; ET-palette-domain-views
---

New in the Automations spec (task 07; US-032, US-033, US-035.AC-3; ADR-002, ADR-004). Bootstrap the lab from a v0.3.x home (or seed a v4 window-manager snapshot and palette rows naming `jobs`/`triggers`), then upgrade in place; a fresh home cannot prove the migration.

Release regression walk (2026-11-15): when seeding retired windows through clientless commands,
select the Triggers tab in the attached browser before restarting the daemon. Verify that this
selection survives restart, both window records remain unchanged, and visiting Jobs and Triggers
renders the corresponding Automations detail and listing. Clientless opens preserve each attached
browser's selection, so the setup must establish the selection it expects to restore.

Verify the daemon side through structured reads, not only the browser: `compozy layout get -o json` shows `automations` windows after the first save, the INFO `windowmanager.snapshot_migrated` log appears once, and the palette personalization read shows one Open Automations pin. The v0.5.0 removal is out of scope for this release's walk; the release note names it.

QA impact 2026-10-08 (fix round 1): include `/triggers?event=session.stopped&q=deploy`
→ `/automations?start=event&q=deploy` and `/jobs/` → `/automations?start=schedule`.
`/jobs/x/runs` is not a legacy detail redirect; stored routes keep that pathname unchanged.
These edge vectors are covered by the shared UT-126 Go/Web fixture; the full upgrade walk
remains untested until the controller runs the integration QA slice.


All-projects A4 backend coverage (2026-10-21): Upgrade a database with live project and global sources plus deleted sources. Verify runs retain their IDs and status; source-backed history has `derived` attribution and deleted-source history stays `unknown` even if an execution target survives. New scheduled, webhook, and manually dispatched runs use `recorded`; deleting or retargeting the source does not change them.
Targeted evidence: `docs/qa/reports/2026-10-21-all-projects-user-scope.md`. The integrated Web walk remains owned by the orchestration QA slice.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): Upgrading a home containing saved `job.task` definitions (in `config.toml` or SQLite) keeps them loaded in a `retired_target` disabled state without rewriting config files, records no new runs on schedule ticks, and keeps their historical runs readable. Saved `tasks` or `scheduler` windows fall back to `session` at load without rewriting layout files. See `RT-upgrade-loop-substrate-retirement`.
