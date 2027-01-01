---
id: ET-profile-scoped-work-reads
area: ET
title: Keep ordinary work reads inside the resolved profile
persona: Ada
journey: J-scope-work-by-profile
expected: CLI, HTTP, UDS, and native reads only return work owned by the resolved or session-bound profile, and a foreign-profile detail read returns not found.
entry_points: root --profile; compozy session|task|automation; HTTP/UDS work routes; compozy__session_list
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-profile-aggregate-owner-labels; ET-profile-deep-link-owner; ET-profile-stream-isolation
---

Flagged by Profiles task 06. The final QA tasks own the real-user walk, evidence, and verdict.

Walk:

1. Create equivalent work under two profiles, including sessions, tasks, and automation records.
2. Read each surface through CLI, HTTP, and UDS under one profile and prove foreign rows are absent.
3. Read from a managed session and prove native results follow the session's immutable profile.
4. Request a known foreign item through a scoped detail route and verify the not-found contract.

Expected evidence: paired structured CLI responses, HTTP and UDS payloads, native-tool results, and the
foreign-detail error body.

Session route regression #1193: in one project, create sessions in profiles X and Y. Read X's
events and owner projection with `profile=X` (200), then `profile=Y` (404). Rename X with
`profile=X` (200), then `profile=Y` (404). `all_profiles=true` permits the events read but
returns `400 profile_selection_conflict` for rename and pull-request refresh. A request carrying
Y's agent-session identity without a selector must return 404 for X's events. An operator runtime
read without a selector still follows the identified session; existing detail/lifecycle defaults
remain profile scoped. Verify HTTP/UDS parity in the owning transport suite. Also read the session Goal and derive
preview under each profile, reject aggregate continue/fork writes, and retry a recorded continue
or fork after deleting its source: only its owner may replay the receipt. An explicit
`all_profiles=false` must behave like omission on owner-context runtime routes.

2026-11-03: this regression passed 12 real API/CLI checks in a fresh two-profile lab using the
branch binary; HTTP/UDS parity passed in `TestWorkspaceSessionProfileFenceHTTPUDSTransportParity`.
See [the targeted report](../reports/2026-11-03-issue-1193-session-profile-routes.md). This evidence
covers the session regression only; the broader scenario retains its existing status.

Regression #573: open a Loop run owned by a non-default Profile and verify its detail, briefing,
roster, timeline, requests, and event stream load. Switch to another Profile and confirm the run
and cached content disappear; direct reads of the three projections must return not found.
From All Profiles, invoke a run control and verify it targets the run owner.

Loop regression verified 2026-09-09 in the daemon-served browser suite:
`web/e2e/__tests__/loop-run.spec.ts`, “Profile-scoped Loop reads and owner-bound controls survive
reload and aggregate view”. The owning Profile can read detail, briefing, roster, and timeline;
default-Profile requests return 404. The run remains readable after reload. Reopening it from
All Profiles and confirming cancellation sends `profile=marketing` and reaches the canceled state.
The paired CLI journey `TestDaemonE2ELoopRunReadCLIJourneys` also passes with race detection.
This verifies the Loop regression; the broader non-Loop scenario above retains its own QA status.

Follow-up #1737: with the shell's active profile resolved, open and close a Loop run's
event stream under a selected profile, All Profiles, and a window pinned to another
profile. Each subscription uses that scope without starting independent profile-selection
or profile-catalog HTTP reads. Switching the shell profile replaces an unpinned stream;
a pinned stream keeps its own profile. Accepted Loop refreshes still reconcile after
the stream closes. The canonical `use-loop-stream.test.tsx` suite owns these scope and
disposal regressions. CI run `43731065255` on `e14cc99e1` passed all 42 hook tests,
including the seven original pending-refresh boundaries and three new scope cases.
The same run passed profile selection (13), profile switcher (13), aggregate composites
(7), Loop run-page (114), and session goal-header (11) tests. This is automated hook
and component coverage; no local or manual daemon/browser QA walk is claimed.

2026-09-27 scope update: retired product surfaces were removed from this active scenario. Historical evidence remains in the dated reports; this revised contract requires a fresh walk.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

CI1 regression coverage (2026-10-21): task reads in the same project still consult the authenticated
session policy when it is configured; cross-profile denial and grant remain authoritative. Same-profile
User task fixtures preserve lease, audit, blocking, and wake invariants. Session JSON/JSONL listings
preserve profile frames without fetching display-only workspace labels. Owning race suites pass;
see [the CI1 report](../reports/2026-10-21-all-projects-ci1.md). The broader walkthrough remains outstanding.

## Agent deliveries

1. Link the same numbered pull request from two projects. Give the second session a distinct title.
2. Confirm the pull request through the forge in the second project only.
3. Read `GET /api/agents/{name}/deliveries?limit=1` through HTTP and UDS. Expect one item with two sources.
4. Restrict access to the first project. Check that the second title, proof, session and count disappear.
5. Compare `compozy agent deliveries <name> --workspace <project> -o json` with `compozy__agent_deliveries` for that project.
6. Change profiles. Check that the prior cursor cannot expose another profile's deliveries.
7. Ask a subagent to save a report. Check the root agent's list and the source agent.
8. Change the report, then remove it. Check `changed` and `missing` on successive reads.
9. Delete the session. Check that the source remains without a session link.
10. Remove the last project. Check that its delivery disappears.
11. Save a file larger than 64 MiB in All projects. Expect `unavailable` and a translated `labels.unavailable`.
12. Change its size. Expect `changed`. A project-only reader must see neither the source nor its count.
