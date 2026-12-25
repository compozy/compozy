---
id: LP-web-run-default-read-briefing
area: LP
title: Absorb a run's state from the default read without opening anything
persona: Lea
journey: J-supervise-loop-steady-state
expected: The run page's default read is exactly four elements in order — briefing strip (served verdict tone, plain headline, detail), needs-you cards, "step N of M" progress with fan-out rollups and attempts as metadata, and the narrated durable story — plus the Usage rail (tokens · cost · budget · rounds · duration) and About. Failure and needs-you never collapse. The briefing strip carries no decision buttons: the needs-you card owns Approve/Reject as the page's only primary, and the strip's quiet "Review the request" only leads to it. No `loop.` or `looprun-` id appears anywhere in the main column; the run id renders only as the About rail's labelled Run row. A terminal run leads with its outcome and produced artifacts, a pruned artifact keeps its name with a "Content no longer stored" note, and a no-op run says plainly that it produced nothing.
entry_points: web /loop-runs/:id; GET /loop-runs/:id/briefing; GET /loop-runs/:id/nodes; GET /loop-runs/:id/timeline
qa_status: untested
bug_ids: BUG-20260719-autonomous-progress-unobservable;BUG-20261005-loop-usage-counts-human-wait
fix_status: fixed
retest_status: pass
fix_commits: acbeed2ec31a6d7c2f97fc82d00e0271d904ad70
evidence: /Users/pedronauck/dev/qa-labs/compozy-loop-task-legibility-task07-final-web-20260822-131622-550786-lab/qa-artifacts/qa/task07-scenario-walks.md; .compozy/tasks/loop-task-legibility/evidence/visual/task_05/VC-01; .compozy/tasks/loop-task-legibility/evidence/visual/task_05/VC-16;docs/qa/evidence/2026-10-02-untested/loops-human-review-usage-fixed.png;docs/qa/evidence/2026-10-02-untested/loops-human-review-done-uds.json
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: LP-run-detail-story-redesign; LP-web-run-page-section-grammar; LP-fanout-progress-naming; LP-web-runs-roster-rerank; LP-web-strategy-progress
---

story: As a supervisor I open any run and understand what is running, what needs me, how far along it is, what it has spent, and what it produced — in under thirty seconds, in plain words, without runtime literacy and without opening a single disclosure.

QA dependency update 2026-08-21: BUG-20260719-autonomous-progress-unobservable is verified through
a fresh public-read observer replay. This Web row remains `untested` because the focused closure did
not walk its rendered briefing, needs-you, progress, story, Usage, or About contracts.

steps:
1. Start a loop run that reaches a human approval gate and open `/loop-runs/<run-id>` with every disclosure collapsed.
2. Read the briefing strip, the needs-you card, the progress line and the story without expanding anything.
3. Expand About and confirm the run id appears only there, never in the main column. With About closed, confirm a recorded Last woke timestamp and daemon-selected Best result link remain visible when present.
4. Confirm the briefing offers no Approve/Reject — only the quiet pointer to the card.
5. Let the run finish, reload, and confirm the outcome and artifacts lead the page.
6. Repeat against a failed run and confirm the failure signal is visible with everything collapsed.

QA result 2026-09-04: a real two-round built-in review/fix run exposed a 2,644-character JSON
headline and false retention warnings. The corrected default read has a 19-character outcome
headline and three previews of five actual action results, with latest-round results first.
Content and remaining results expand on demand; partial/pruned counts remain visible while folded.
About metadata starts collapsed and preserves its links, inputs, identity, and copy control when
opened. The final empty review and the earlier finding were both opened in Chrome after a daemon
restart. CLI and HTTP returned matching result identity, availability, and headline.
Evidence: `docs/qa/reports/2026-09-04-loop-stability.md`, cycle 2.

QA result 2026-09-05 (Progress disclosure): the same runs, read in Chrome, showed the Progress
list contradicting its own heading — "Step 1 of 1" over seven rows (five "not taken"), and
"Step 7 of 7" over thirteen identical "succeeded" rows with an eight-segment bar, because control
and source nodes rendered exactly like the counted steps. The default read now lists only the
counted steps and anything parked, failed, running, or still ahead; control and source rows that
succeeded and branches the route declined fold behind "N more steps · X succeeded · Y not taken",
and one click brings them back in graph order. Fan-out bands, quarantined and pending rows never
fold; nothing folds when fewer than two rows are quiet or when nothing would remain. The bar now
draws one segment per counted step, matching the heading. On a terminal run, the quarantine row
in Needs you reads "Set aside after N attempts. This run has ended." and keeps "Open entry"; the
entry sheet keeps the hint, facts and attempt chain but offers neither Requeue nor Cancel, and its
foot says the run has ended. Live runs keep the requeue instruction and both verbs. Observed on
`looprun-61ec517447b2aae9` (done, review-and-fix), `looprun-bcd2b1ad861f8a46` (done,
orchestrated), and `looprun-c494117598fe2188` (failed, quarantined `orchestrate`). VC-20
(`RegisterRoutedGraph`) recaptured at 1440×900 through the eng-ui-screenshot helper.

2026-10-05 functional replay: Targeted Usage regression replay on the completed human review displays 0m00s / 10m, matching the daemon's adjusted active span. Evidence: loops-human-review-usage-fixed.png and loops-human-review-done-uds.json. This is a focused retest; unchanged briefing contracts retain their prior provenance. Delivery gate passed; fix commit: acbeed2ec31a6d7c2f97fc82d00e0271d904ad70.

QA impact 2026-11-01 (responsiveness audit): complete briefing/progress rosters now
project all node items once, independently of the public page limit. The existing
briefing and roster contract suites pass under the race detector, including a
1,200-item, two-generation fixture with state filtering and stable order. Recheck
large-run progress and the public paginated roster together in the isolated runtime
walk. Focused evidence: `docs/qa/reports/2026-11-01-performance/loop-loops.md`.
Runtime/browser and current-head CI verification remain with the enclosing audit.

QA impact 2026-11-02 (stream freshness review): a lifecycle event now restarts an
older active cached briefing read even while an initial or disabled roster read
is pending under the same run prefix. Initial and disabled reads retain trailing
invalidation; a disabled read refreshes only on activation. The canonical hook
suite passes 31 cases and the eight existing lifecycle controls pass. The enclosing
audit owns runtime/CI verification; the focused evidence and remaining dependence
on read settlement are recorded in `docs/qa/reports/2026-11-01-performance/loop-loops.md`.

QA follow-up 2026-11-02 (independent queries): emit a second lifecycle event while
the roster read is still pending. The healthy briefing and catalog must advance
before that roster request settles, then the roster must consume the accepted
events without an extra redundant read. The strengthened canonical suite passes
32 cases and the eight lifecycle controls still pass. The enclosing runtime/CI
walk remains pending; evidence: `docs/qa/reports/2026-11-01-performance/loop-loops.md`.

QA follow-up 2026-11-02 (pending-read recovery): keep an active cached briefing
request pending and deliver another lifecycle event. It coalesces normally before
the existing 15-second live refresh budget, then may cancel only that still-current
request and read the latest revision. Initial/disabled/static reads keep their
existing deferred behavior. The owning suite passes 39 cases; runtime/CI evidence
remains with the enclosing audit. See `docs/qa/reports/2026-11-01-performance/loop-loops.md`.

QA impact 2026-12-24: the signal colors changed. Not walked. The amber frame of the briefing strip
shows only while the run waits for a person. A run that retries on its own keeps the calm strip and
its headline. The segment of an active step is orange. A run that succeeds in its last permitted round
keeps the Rounds value neutral, and an exhausted run keeps it red. A Usage row with no limit text shows
no gap after the value.
