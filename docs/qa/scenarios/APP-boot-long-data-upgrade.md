---
id: APP-boot-long-data-upgrade
area: APP
title: A long data upgrade shows real progress instead of a frozen window
persona: Bruno
journey: J-desktop-update-moment
expected: Upgrading the app over a home with thousands of retained sessions at an older schema or transcript projection keeps the boot window visibly alive. It reads "Updating CompozyOS" with the from → to version, marks Upgrade data as the current step, counts "N of M sessions" with a percentage and an estimate, explains that the upgrade runs once, and surfaces logs and diagnostics if progress stops. It ends in the product window with every session intact.
entry_points: Desktop app update or first launch of a newer app build over an existing home; desktop-bootstrap.jsonl; ~/.compozy/restarts/<operation>.json
qa_status: untested
bug_ids:
fix_status: 
retest_status: 
fix_commits: 
evidence:
last_report:
overlaps: APP-runtime-update-app-owned; APP-update-recovery-state
---

Origin: #1549. Upgrading a real workstation from v0.5.x to v0.6.0 left the window on "Preparing
CompozyOS · Installing runtime" for about 30 minutes. The replacement daemon was upgrading the
transcript projection of about 2,550 session databases (`upgradeBootSessionDatabases`), and none of
that progress reached the screen.

Lab setup: an isolated home (`eng-qa-bootstrap`) seeded with at least 1,500 sessions written by the
previous release, so each session database is at the older schema and projection version. Copying a
real long-running home also works. The lab needs the desktop app built from the previous release
and the app built from this change, both pointing at the lab home.

Include both sessions interrupted during shutdown and completed sessions with settled files.
Use enough interrupted sessions to exercise the long upgrade and the stall case.
The fixed total counts verified histories, reused proofs, and histories assigned to the background worker.
Confirm that the daemon reports nonzero `deferred_sessions` and `opened_sessions` in separate categories.
Read a deferred session before the worker processes it. Compare its events and transcript with the previous release.
After background maintenance, install a different build with the same migration heads and verification rules.
Confirm that unchanged, settled histories need no database open. Change one session and repeat the restart.

For a separate run, use a telemetry database at schema 00005 with enough history to rebuild its indexes.
Confirm the desktop shows the data upgrade stage without a row count while SQLite rebuilds the indexes.
After a successful upgrade, restart again and confirm that the same stage does not repeat for telemetry.

Walk:

1. Launch the new app over the seeded home. The boot window opens at 880 × 540. It reads
   "Updating CompozyOS" with the `<old> → <new>` pill, and the steps Verify, Install, Upgrade data,
   Start and Connect.
2. While the replacement upgrades sessions, `desktop-bootstrap.jsonl` records `provision` events
   with `stage: "migrate"`, `migration: "session_history_upgrade"`, a fixed `total` equal to the
   retained session count, and a rising `completed`. The window shows the same counts with "Upgrading
   sessions", fills the point field in step, and shows an estimate after about 10 seconds. Before that,
   the detail line reads "Closing the previous runtime." and then "Starting the runtime with your data."
   After it, events with `migration: "session_recovery"` count the interrupted sessions and the window
   reads "Checking sessions". Its last count stays on the screen for a few seconds at most, while
   extensions start.
3. After 30 seconds the panel explains "You have a lot of history" with Open logs. Open logs opens
   the logs folder.
4. "What's new" opens the target release's GitHub notes in the browser and nothing else.
5. The waiting game runs by itself in the left column. Space takes control, a miss shows the Failed
   face and the next agent takes over, and reduced motion leaves it still.
6. Stall check (separate run): suspend the replacement daemon during the upgrade. After two
   minutes the window turns amber with "No progress for 2 minutes", Open logs and Diagnostics.
   The status line reads "Waiting" beside the total boot clock. Diagnostics loads the report in the
   panel without an error, and Back to progress returns to the counts and the notice. Resume the
   daemon and the notice clears once counts advance. Left suspended past the CLI's 5-minute window, the boot ends in the
   error layout with the Upgrade data step failed.
7. The upgrade ends in the product window. `compozy app status -o json` validates against the
   schema, and every seeded session opens with its transcript.
8. Let the worker finish the queued histories and save its proofs. Restart once to refresh changed catalog rows.
   Restart the same build again without changing a session. `daemon: retained session databases
   ready` in the daemon log reports `unchanged_sessions` equal to the retained session count and
   `opened_sessions` 0, and `observe: session reconcile complete` reports `read_sessions` 0. Prompt
   one session, restart again, and only that session is opened and read. Pin and archive a session,
   restart again, and `read_sessions` stays 0. Restart the operating system, open the app, and the
   counts are the same as after a restart of the daemon alone.
9. In a separate isolated home, archive a stopped session, remove only its session directory, and
   restart the same build twice. Both starts reach readiness and log a structured warning with
   the session ID and reason `archived_session_missing`. The archived catalog row retains its
   state, archive timestamp and metadata, stays readable with archived sessions included, and can
   be deleted explicitly through the session menu or CLI. Repeat with archived history cleanup:
   its deleted count advances once, and the next preview no longer includes the session. A missing
   unarchived session still follows the existing orphan policy.

Owning suites: `TestBootSessionRepair` (per-session progress, cleared on exit, unchanged sessions
skipped, bounded passes after the upgrade), `TestSessionFileStampAfterRemount` (proofs after a new
mount), `TestReconciliationReadsOnlyChangedSessions` (reconcile reads only changed sessions),
`TestGlobalDBUsageCostRepair` (usage cost repair progress), `TestDesktopRuntimeBootstrapReplacement`
(counts, stage name and version transition on bootstrap events), desktop `bootstrap-state`,
`bootstrap-event`, `boot-journey`, `boot-runner-engine` and `boot-control`.

Archived missing-directory coverage: `TestGlobalDBReconcileSessionsWithArchivedMissingFolder`
exercises both full and incremental reconciliation against real SQLite.

Missing-history deletion coverage: `TestManagerDelete` exercises plain and archived-only manager
deletes against real SQLite with a missing meta file or directory, scope refusal and already-gone
cleanup. `TestServiceStart` refuses to count an unverified not-found failure as deleted. Release
mode leaves the manual walk and all test execution to CI.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): For the v0.8.x → v0.9.0 atomic
copy-then-swap `compozy.db` upgrade (staging in `upgrade/compozy.db` and pre-upgrade backup in
`backups/compozy-<schema>-<ts>.db` + `.ok`), the desktop bootstrap window stays alive in its
starting/upgrading state while `GET /api/status` reports `database_upgrade_pending` or
`database_upgrade_in_progress`, then reaches ready with zero data loss. See
`RT-upgrade-loop-substrate-retirement`.

QA impact 2026-12-21 (faster session history upgrade): boot upgrades sessions with half of the
available processors, from 4 to 12 workers. The counts, stage name and estimate do not change. On
a home with tool-heavy sessions, compare `duration_ms` of `daemon: retained session databases ready`
with the previous release, and confirm that upgraded transcripts keep redacted values redacted.

QA impact 2026-12-24 (shorter boot with a long history): the boot proofs survive an operating system
restart and a schema upgrade. The passes after the database upgrade open only the sessions that need
recovery. The daemon log has one line with `duration_ms` for each pass: `daemon: boot restart capture
complete`, `daemon: boot interaction recovery complete`, `daemon: derived session event reconciliation
complete`, `daemon: boot session history repair complete` and `daemon: session health recovery complete`.
Walk steps 2 and 8 again. Validation for this change is CI-only.

QA impact 2026-12-25 (one damaged session): a session database that cannot be upgraded no longer stops the
boot window with an error. The upgrade continues with the other sessions, the count reaches its total, and
`daemon: retained session databases ready` reports `refused_sessions`. `RT-boot-broken-items` owns the steps.
