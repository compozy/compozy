---
id: RT-home-zero-inventory-first-run
area: RT
title: Home offers one honest start when nothing has run
persona: Lea
journey: J-operate-home-dashboard
expected: When `GET /api/observe/overview` reports no work at all — every counter zero, `has_live_work` false, no pulse bucket, busiest and longest_session absent — Home replaces the seven zones with one heading ("No agent work yet", or "No agent work yet in <project>" in a project scope), one support line without Task references, and only surviving actions (Start a session opening the session-create dialog in place, plus Loops/Automations/Marketplace — never a dead `/tasks/new` Create a task link); no zero-filled panels — neither the KPI strip nor an empty Needs you zone renders above it, and the seven zones return as soon as any counter, live work, or pulse bucket is non-zero.
entry_points: web `/` (dashboard OS window) on a fresh install or an empty project workspace; `GET /api/observe/overview` (HTTP+UDS)
qa_status: untested
bug_ids: BUG-20260820-global-home-deleted-onboarding; BUG-20260826-onboarding-pulse-hides-empty-home
fix_status: fixed
retest_status: pending
fix_commits: e520f3fe; 21d420d9dd
evidence: docs/qa/evidence/2026-08-26-pr-484-global-desktop/CH-home-zero-inventory-first-start-no-empty-state.png; /Users/pedronauck/dev/qa-labs/compozy-pr-484-global-home-canary-20260826-120414-672594-lab/qa-artifacts/qa/api-overview-first-home.json
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: RT-home-dashboard-zones
---

story: As someone opening Compozy for the first time I see one thing I can do, in my own words, instead of ten panels reporting zero.

New behavior introduced by the normie-friendly UI foundation pass (2026-08-20,
`docs/prompts/normie-friendly-ui-pass.md` D3): `home-first-run.tsx` renders through
`CatalogEmptyState` and `home-overview-empty.ts` owns the predicate.

The predicate is deliberately stricter than "today's counters are zero" — `has_live_work` and the
pulse window are part of it, so a fresh install with an agent already working, or with activity
outside the today/outcomes windows, keeps the seven zones. Telling that person nothing has happened
would be untrue. Walk both sides: the honest zero state, and each of the four ways it must NOT
appear (live work, a pending approval, a run closed today, a pulse bucket outside today).

The three actions are the walk's real subject — each must land somewhere that exists and accepts
work, not a dead route. `RT-home-dashboard-zones` owns the populated read (as Cora); this file owns
the zero read and the transition between them, under Lea, because a workspace with nothing in it is
by definition a first-run surface and New User is the persona that owns first-run.

## First task without a prompt

1. Use a new profile. Open Home in English and Brazilian Portuguese. Skip the first task and verify the existing actions.
2. Register a project with a tracked README, an untracked file and a symlink. Select the project overview.
3. Confirm that the preview lists only tracked regular files, the model, provider and credit notice. Verify zero model calls.
4. Replace the README with a link to an unlisted file. Confirm the old preview. Expect rejection before a model call.
5. Restore the regular file and request a new preview. Include instructions to write, run a command and fetch a URL.
6. Confirm once. Verify the result names the preview files and model. Check for zero writes, commands and web requests.
7. Repeat the request key. Expect the same run ID. A new key during execution must identify the active run.
8. Select the home directory. Verify that only text tasks remain. Try 20,000 and 20,001 characters. Expect no file access.
9. Try a provider without verified isolation. Expect `read_only_unsupported` and zero model calls. Select another configured provider.
    Configure a wrapper with `@agentclientprotocol/claude-agent-acp` as an argument. Verify the same refusal and its absence from alternatives.
10. Cancel one run. Restart the daemon during another run. Verify `canceled` and `interrupted` respectively. Neither run can resume automatically.
11. Preview `project-open-notes` with no notes. Check that the task cannot start.
12. Add a tracked note after byte 4,096 in a nested file. Confirm its line number in the result.
13. Add 24 more files with notes. Check that the preview and result report 24 of 25 files.
14. Try each first-task route with agent credentials. Expect refusal. Confirm that another profile cannot retrieve a result.
15. Run `compozy first-task list --workspace @user` without a registered project. Expect six text tasks.
16. Submit `project-overview` with `workspace: "@user"`. Expect `invalid_first_task` and zero provider calls.
17. Run `compozy first-task run text-to-summary --workspace @user`. Check the empty private folder and zero file reads.
18. Repeat the same key. Check the same run ID, an empty `workspace_id` and no new project.
19. Repeat cancellation and restart in User scope. Check that the original key still identifies the interrupted run.

### First task on Home

QA impact 2027-01-01 (always-on parity S28). Not walked.

1. Open Home with a new profile and a project. Select each goal with the keyboard. Expect three tasks for each goal.
2. Open a task. Check the files, provider, model, time limit and credit notice. Expect zero model calls before **Run**.
3. Select **Run**. Leave Home, then return. Expect the same run and its result on the same page.
4. Change a file between the preview and **Run**. Expect "The preview changed after you opened this task" and zero model calls.
5. Use a provider without read-only mode. Expect the reason and a button for another configured provider.
6. Restart the daemon during a run. Expect "The task was interrupted" and **Try again**. Expect no automatic run.
7. Switch to User scope. Expect only tasks with pasted text. Switch projects and expect no result of the earlier project.
8. Select **Skip**. Reload Home. Expect the usual start screen.
9. Put a proxy between the page and CompozyOS. Let it drop the answer of **Run**, then return an HTML 504.
   Select **Run** again each time. Expect the same key and one run.
10. Repeat steps 1 to 3 at 390px in Brazilian Portuguese, in the light and dark themes.

Success criterion SC-001 uses steps 1 to 3 on five clean installs. Measure from the end of setup to the result.
Each install must finish in less than five minutes with no change in `git status` of the project.

**Cycle notes — taxonomy sweep (branch cycle 2026-08-20, normie-friendly UI foundation pass).**

2026-08-20 retry: skipped by explicit user instruction after the onboarding defect was fixed and
scoped checks passed. No behavioral pass is claimed; same-persona retest remains pending.

2026-08-26 walk: failed. A fresh isolated Global first run with no workspace or agent work rendered
all seven dashboard zones before and after refresh. The public overview read showed no attention,
runs, tasks, or live work, but two onboarding-created pulse events prevented the zero state.
Tracked as `BUG-20260826-onboarding-pulse-hides-empty-home`.
Seven journeys in scope: J-operate-home-dashboard, J-operate-desktop-shell, J-19,
J-administer-runtime-settings, J-14, J-answer-agent-requests, plus J-start-from-empty-catalogs as
the adjacent canary. Dimensions 1–4 ride the charters listed below. Deliberate skips, recorded so
they do not read as covered:

- **Continuity (cross-device / cross-session)** — skipped on all seven. Compozy promises no
  cross-device continuity; `personas.md` already records mobile as a device lens on Marina and the
  desktop shell as desktop-only.
- **Responsiveness** — covered on J-operate-desktop-shell and J-operate-home-dashboard, the two
  layout-dense surfaces the 13.5px→15px baseline reflows. Skipped on J-14 and
  J-answer-agent-requests: full-bleed single-column transcript, no breakpoint logic touched.
- **The `daemon` → `CompozyOS` word sweep** across gateway, vault, and marketplace
  surfaces did not reset those scenarios. It is a COPY.md §6 surface-alias swap; the canonical noun
  is unchanged in code, wire, CLI, and API, and no scenario's `expected:` asserts the word.
- **The docs site** (`packages/site` eyebrow 11→12px, micro, icon-well radius, and the Fumadocs dark
  ramp now derived from runtime tokens) is out of this cycle's persona walks.
  `ET-site-docs-typography-opendesign` asserts site type, which is unchanged; no scenario asserts the
  ramp. `--audit-site` wired into `codegen-check` is the mechanical gate. Recorded as a follow-up.
- No `automation-backlog/` entry — this cycle changes presentation, not a journey's stability
  profile.


2026-09-27 scope update: current coverage follows the surviving product surfaces; a fresh walk is required.

QA impact 2026-09-28 (ui-normie-pass): the KPI strip now renders only once work exists, the Needs you
zone hides when nothing is waiting (the menubar bell stays the entry point), the first-run state gains
the Empty-state support line, and Start a session is the primary action. Not walked.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): Removed the retired `Create a task` (`/tasks/new`) action and Task reference from the zero-inventory Home state; verify all rendered first-run actions land on live routes. Reset to `untested`.

QA impact 2026-12-24 (telemetry reads): Home now shows its zones before the overview answers, but only
after another read reports work (a live session or Loop, an item that needs you, an outcome, or an agent
with sessions). On a fresh install, hold the response of `GET /api/observe/overview`: Home must keep one
loading shape, and must not show empty zones that then give way to the start screen. CI owns regression
verification. No local runtime walk was run.
