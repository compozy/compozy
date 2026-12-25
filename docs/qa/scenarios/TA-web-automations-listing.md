---
id: TA-web-automations-listing
area: TA
title: One Automations listing shows every job and trigger as a sentence with its last run
persona: Cora
journey: J-24
expected: "`/automations` lists jobs and triggers together, sorted by name (schedules first on ties); the head reads Automations with the total `jobs.page.total + triggers.page.total` and one secondary New automation. Start views All · Scheduled · On events (webhooks count as events) carry per-list counts and `?start=`; search `q` and the Does · Status · Source · Loop filters (plus the shared multi-select Project filter, only under All projects) are server-side and round-trip through the URL; Clear filters resets `q`, every facet and `start`; an unknown `start` normalizes away. Each row is the shared sentence with Off / From config / From package badges only, the time stat (jobs: next run; triggers: last ran; faint — when Off or never ran), the last-run truth (Last run failed in danger; skipped, missed, canceled, running, handed off, completed neutral; nothing when never ran), a non-optimistic On/Off switch (dimmed while pending, previous state + toast on failure), and an overflow with only supported actions, the same menu as the detail page's ⋯ (Run now for schedules, Edit/Delete for dynamic, disabled Edit in config.toml for config, Inspect opening the inspect sheet over the listing, Copy automation ID, and for a webhook whose public link is live Copy ▸ holding Copy link — the published public address — and Copy automation ID). Rows|Cards toggle keeps the same content. The footer reads N automations · M on · next run in X. Load more appears when either list has more. Loading skeletons, the unavailable alert with Open Settings, the both-failed load error with Try again, and the one-list-failed inline alert (that Start view count reads —) are explicit. Breadth follows the destination: a focused project lists only that project's automations (`scope=workspace&workspace_id`, decision 8A), User lists only automations without a project (`scope=global`), and All projects lists every project's plus User's (`all_workspaces=true`, Project filter → `workspace_ids`, User = `@user`) with a project badge (User for no project) on every row and card; the filter resets when the mode changes. An empty unfiltered All projects listing offers every project's suggestions from the aggregate, each naming its project. No surface says Global."
entry_points: web `/automations`; dock Automations launcher
qa_status: untested
bug_ids: Q1-F5 fixed; Q1-F6 fixed; Q1-F8 fixed; Q1-F9 pre-existing on main, out of scope
fix_status: none
retest_status: untested
fix_commits: 99910ca2b
evidence: .compozy/tasks/automations/screens/; .compozy/tasks/automations/reports/q1-qa-walk.md (Round 2)
last_report: .compozy/tasks/automations/reports/q1-qa-walk.md
overlaps: TA-web-automations-first-run; TA-web-automation-detail; TA-automation-last-run-agent; ET-web-route-chrome-topbar; ET-web-page-content-gutter
---

Replaces `ET-web-jobs-triggers-catalog` (Automations spec, `.compozy/tasks/automations/`, task 07; US-001–US-007, US-009). The Jobs and Triggers catalogs merged into one listing; the predecessor's history lives in its dated reports (`docs/qa/reports/2026-10-02-untested.md` and earlier).

Fixture: the board's seven automations (`morning-digest`, `nightly-delivery`, `dependency-review`, `release-checklist`, `rerun-delivery`, `summarize-failures`, `deploy-webhook`) with at least one failed, one skipped (`self_overlap`), one config-sourced and one Off. Visual contract: `docs/design/opendesign/automations/automations-list.html` (list VC-01…06).

Regression obligations carried over from the predecessor and still owned here:

- a next page that fails (daemon out of reach, or 503) keeps the loaded rows, shows an alert, and Load more works again after the connection returns (BUG-20261004-automation-offline-pagination-silent). With the internet off and the daemon on the same computer, Load more loads the next page;
- User scope (formerly Global) survives retained scoped Loop windows and a failed User job (BUG-20261003-background-windows-forget-global);
- concurrent Run now on different rows keeps each disabled only until its own request settles; runtime-off disables every Run now;
- workspace-scoped rows, details and mutations are withheld unless `workspace_id` matches the active project.

Walk includes aggregate mode (owner tag in row meta), a job and a trigger sharing one name (both rows, distinct detail routes), a single-kind inventory (On events count 0), and keyboard operation of the Start views (pressed state) and row switch ("Turn <name> on or off").

All-projects AW4 (2026-10-21): reset to untested. The Location facet (This project / Global) is retired: breadth comes from the destination and, under All projects, the Project filter. New walk: (1) project mode lists only that project's jobs and triggers; (2) User lists only automations without a project; (3) All projects lists both projects plus User with badges, the Project filter narrows to one project + User and shows the filtered-empty state with Clear when nothing matches, and leaving All projects drops the filter; (4) a zero-inventory All projects listing shows suggestions from `/api/automation/suggestions?all_workspaces=true`, each badged, and Create automation lands in that suggestion's own project. PR screenshots: All projects listing with badges; Project filter applied; filtered-empty.

## 2026-11-13 qa-impact (grouped automation menu)

The row `…` and the detail `⋯` now render one menu: Run now, Edit (or Edit in config.toml), Inspect,
Copy automation ID (a webhook's Copy ▸ holds Copy link and Copy automation ID), then Delete
automation…. Inspect is new on the row and opens the inspect sheet without leaving the listing;
Copy link moved behind Copy ▸ and now copies the published public address (the rail's Public
address), offered only while the public link is live; a webhook whose link is off shows Copy
automation ID alone. Walk the overflow on a schedule, an event, a live webhook, a webhook with its
public link off and a config row. Status stays `untested`.

## 2026-12-24 qa-impact (the open listing stays current)

The next run and the last run advance while the window stays open, in Rows and in Cards. A list of one
page rereads each minute while the document is visible. A list with more loaded pages rereads on focus
or after an action, so that it never polls all its pages.

Open Automations and do not touch the window. From the CLI, turn an automation off and create a new
one. Both changes must show within a minute, with no focus change. Leave the window open for an hour
and compare the next run with the clock. Then do the same with the Runs list of a Loop, the Agents
page and the start page of the Browser: no "ago" or "in" time stays behind. A screen reader hears the
exact time of the last change on a card of the sessions board. Status stays `untested`.

QA impact 2026-12-24: not walked. At 390px the toolbar scrolls to the side, and it fades at each end
that hides a control. Change the start view and a filter: the fade goes away when all controls fit.
Compare the loading rows with the loaded rows at 390px: they have the same height. The banner for a
failed load starts at the same left edge as the list.
