---
id: MS-web-activity-nobody-watching
area: MS
title: The Activity page shows what ran with nobody watching and who started it
persona: Dora
journey: J-31
expected: From Dashboard, See everything opens Activity. Nobody watching shows only automation, check-in and extension work; Everything adds yours. Totals and daily bars come from the rollups, and the log names who started each action. Rows from before the upgrade read Unknown, never a guess. With nothing unattended the page says so.
entry_points: web Dashboard → Activity → See everything; `/activity`
qa_status: partial
bug_ids:
fix_status:
retest_status: pending
fix_commits:
evidence:
last_report: docs/qa/reports/2026-12-24-case-tracking.md
overlaps: ET-native-tool-approval-grants
---

Decide a permission by hand, then let an automation trigger one. Compare the page's totals with
`GET /api/permissions/rollup?days=14&unattended=true&tz=<zone of the browser>`, and search the log by
agent and by file. `compozy observe activity` counts UTC days, so its first and last day can differ.
The log is the newest 1,000 decisions; past that the section says Latest 1,000 and the totals stay
exact.

QA impact 2026-11-01 (always-on F3): Focused suites own the states. Not walked.

### Activity days

Set the computer to America/Sao_Paulo. Decide a permission after 21:00 and reload the page. The last
bar has the date of today, and the log shows the same decision under Today at the local time.

QA impact 2026-12-24 (automation times): the page sends the zone of the browser. Not walked.

QA impact 2026-12-25: not walked. **No answer** is amber in its figure, in the chart and in the log.
**Declined** is neutral in the same three places. No outcome is red. With one action, the sentence reads
"1 action ran with nobody in the conversation."

### Activity in a tiled window

Find an entry with a long file path and automation ID. Copy the complete command from What and
check the source under Started by. At 360 px, scroll the log to Result without shifting the page
or charts. Check the search field and both filters, including a search with no matches.

## Case tracking

2026-12-23 impact flag: reset to untested. Activity now has a switch with Actions, Cases and Quiet heartbeats.
Confirm that Actions is unchanged, that each view has its own address, and that the switch works at 360 px and in
pt-BR. See `RT-web-case-path` and `RT-web-quiet-heartbeats`.

2026-12-24 isolated-lab walk (synthetic provider): only the switch between Actions, Cases and Quiet heartbeats, with
the address of each view. See `docs/qa/reports/2026-12-24-case-tracking.md`.
